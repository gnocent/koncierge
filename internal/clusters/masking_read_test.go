package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/masking"
	"koncierge/internal/registry"
	"koncierge/internal/registry/decode"
	"koncierge/internal/registry/fake"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// maskYAML hides value.customer.email, for every caller but carol, in the topics
// that carry a customer (Avro, Protobuf and JSON Schema through the registry, plain
// JSON, plain text), and the key and a header of legacy-events. hot-events has no rule.
const maskYAML = `
auth:
  mode: local
masking:
  rules:
    - {name: pii-email, topics: [orders, payments, clickstream, audit-log, legacy-events], fields: [value.customer.email], method: email, category: pii}
    - {name: secret-key, topics: [legacy-events], fields: [key, "headers.x-token"], method: all, category: secret}
  exempt:
    users: [carol]
clusters:
  - {id: demo, sim: small, schema_registry: {sim: true}}
`

const (
	avroCustomer = `{"type":"record","name":"Order","fields":[{"name":"id","type":"string"},{"name":"customer","type":{"type":"record","name":"Customer","fields":[{"name":"email","type":"string"},{"name":"name","type":"string"}]}}]}`
	protoPayment = `syntax = "proto3";
package shop.payments;

message Payment {
  string id = 1;
  Customer customer = 2;
}

message Customer {
  string email = 1;
  string name = 2;
}
`
	customerJSON = `{"id":"X1","customer":{"email":"zorglub@example.com","name":"Dupont"}}`
)

// maskRig serves a simulated cluster whose registry holds a customer with an e-mail
// in three formats, behind the real authentication: alice is masked, carol is
// exempted, both operate the cluster.
type maskRig struct {
	t            *testing.T
	srv          *httptest.Server
	server       *api.Server
	clk          *clock.Manual
	c            *Cluster
	sim          *sim.Cluster
	enc          *decode.Decoder
	reg          *fake.Registry
	st           *store.Store
	clusters     *Registry // the registry of the clusters, whose masking a test changes
	alice, carol *person
	rita         *person // a reader of the cluster: it may not read the messages
}

func newMaskRig(t *testing.T) *maskRig { return newMaskRigYAML(t, maskYAML) }

// newMaskRigYAML is newMaskRig on another configuration (the key of the method hash, when it has one, is passed on).
func newMaskRigYAML(t *testing.T, yaml string) *maskRig {
	t.Helper()
	ctx := context.Background()
	cfg, err := config.Parse([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	clk := clock.NewManual(t0)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	reg := New(cfg.Clusters)
	reg.SetMasking(cfg.Masking.Rules, masking.HashKey([]byte(cfg.Masking.HashKey)))
	if err := reg.Open(ctx, t.TempDir(), clk, log); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.Close)
	c, _ := reg.Get("demo")
	c.coll.CollectTopology(ctx)
	c.coll.CollectOffsets(ctx)
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	svc := auth.New(cfg.Auth, st, clk, log, false)
	svc.SetClusters(cfg.Clusters)
	svc.SetMasking(cfg.Masking)
	s := api.New(api.Options{Log: log, Clock: clk, Store: st, Auth: svc})
	Register(s, reg)
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)

	// The registry has the same subjects as the simulated one, with a customer.
	fr := fake.New()
	fr.Add("orders-value", fake.Avro, avroCustomer)
	fr.Add("payments-value", fake.Protobuf, protoPayment)
	fr.Add("clickstream-value", fake.JSONSchema, `{"type":"object"}`)
	client, err := registry.New(config.SchemaRegistry{URLs: []string{fake.SimURL}}, fr.Transport())
	if err != nil {
		t.Fatal(err)
	}
	dec := decode.New(client, nil)
	c.decoder = dec

	rr := &rolesRig{t: t, srv: srv, server: s, st: st, svc: svc, reg: reg}
	rr.addLocal("alice", auth.RoleNone, map[string]auth.Role{"demo": auth.RoleOperator})
	rr.addLocal("carol", auth.RoleNone, map[string]auth.Role{"demo": auth.RoleOperator})
	rr.addLocal("rita", auth.RoleNone, map[string]auth.Role{"demo": auth.RoleReader})
	sc, _ := c.src.(*sim.Cluster)
	return &maskRig{t: t, st: st, srv: srv, server: s, clk: clk, c: c, sim: sc, enc: dec, reg: fr, clusters: reg,
		alice: rr.must("alice", localPassword), carol: rr.must("carol", localPassword), rita: rr.must("rita", localPassword)}
}

// produce writes a message by hand on the partition 0 and gives its offset.
func (m *maskRig) produce(topic, key string, value []byte, headers ...source.Header) int64 {
	m.t.Helper()
	_, offset, err := m.sim.Produce(context.Background(), topic, source.Record{Partition: 0, Key: []byte(key), Value: value, Headers: headers})
	if err != nil {
		m.t.Fatal(err)
	}
	return offset
}

// encode writes a JSON value in the wire format of the subject of a topic.
func (m *maskRig) encode(topic string, js string) []byte {
	m.t.Helper()
	b, err := m.enc.Encode(context.Background(), m.reg.ID(topic+"-value", 1), []byte(js))
	if err != nil {
		m.t.Fatal(err)
	}
	return b
}

// page reads from an offset of the partition 0, as the person.
func (m *maskRig) page(p *person, topic string, offset int64, query string) []messageOut {
	m.t.Helper()
	status, out := p.do("GET", fmt.Sprintf("/api/v1/clusters/demo/topics/%s/messages?partition=0&offset=%d&limit=50%s", topic, offset, query), nil)
	if status != 200 {
		m.t.Fatalf("messages %s: %d %s", topic, status, out)
	}
	var page pageOut
	if err := json.Unmarshal([]byte(out), &page); err != nil {
		m.t.Fatal(err)
	}
	return page.Items
}

// one reads the only message at an offset.
func (m *maskRig) one(p *person, topic string, offset int64) messageOut {
	m.t.Helper()
	items := m.page(p, topic, offset, "")
	if len(items) == 0 || items[0].Offset != offset {
		m.t.Fatalf("%s/%d: %+v", topic, offset, items)
	}
	return items[0]
}

// A customer's e-mail is masked for whoever is not exempted, in JSON, Avro,
// Protobuf and JSON Schema, and the rest of the message is left as it is; the
// exempted account reads it in the clear.
func TestMaskedFieldInEveryFormat(t *testing.T) {
	m := newMaskRig(t)
	cases := map[string]struct {
		value []byte
		kind  string
	}{
		"orders":      {m.encode("orders", customerJSON), "AVRO"},
		"payments":    {m.encode("payments", customerJSON), "PROTOBUF"},
		"clickstream": {m.encode("clickstream", customerJSON), "JSON"},
		"audit-log":   {[]byte(customerJSON), ""},
	}
	for topic, tc := range cases {
		offset := m.produce(topic, "k", tc.value)
		masked := m.one(m.alice, topic, offset)
		v := masked.Value
		if strings.Contains(v.Text, "zorglub") || !strings.Contains(v.Text, `"email": "z•••@example.com"`) || !strings.Contains(v.Text, `"name": "Dupont"`) {
			t.Errorf("%s, masked: %s", topic, v.Text)
		}
		if v.Format != "json" || v.Undecoded != "" || v.Reason != "" || v.Size != len(tc.value) {
			t.Errorf("%s, masked: %+v", topic, v)
		}
		// A value that the masking changed, field by field, says nothing of its schema (v30 C1b fix): the exempted account has it.
		if v.Schema != nil {
			t.Errorf("%s, schema of a masked value: %+v", topic, v.Schema)
		}
		if len(masked.Masked) != 1 || !reflect.DeepEqual(masked.Masked[0], maskedOut{Path: "value.customer.email", Rule: "pii-email", Method: "email", Category: "pii"}) {
			t.Errorf("%s, masked list: %+v", topic, masked.Masked)
		}
		clear := m.one(m.carol, topic, offset)
		if !strings.Contains(clear.Value.Text, `"email": "zorglub@example.com"`) || len(clear.Masked) != 0 {
			t.Errorf("%s, exempted: %+v", topic, clear)
		}
		if (clear.Value.Schema != nil && clear.Value.Schema.Type != tc.kind) || (clear.Value.Schema == nil) != (tc.kind == "") {
			t.Errorf("%s, schema of the exempted: %+v", topic, clear.Value.Schema)
		}
	}

	// A topic that no rule aims at is left as it is, for everyone.
	offset := m.produce("hot-events", "k", []byte(customerJSON))
	if h := m.one(m.alice, "hot-events", offset); !strings.Contains(h.Value.Text, "zorglub@example.com") || len(h.Masked) != 0 {
		t.Errorf("hot-events: %+v", h)
	}
}

// A value that is not decoded, under a rule on a field inside, is hidden whole,
// with the reason, and neither the hexadecimal dump nor the reason of the registry
// (which may quote the bytes) is left; the exempted account still reads both.
func TestMaskedUndecodableValueIsHiddenWhole(t *testing.T) {
	m := newMaskRig(t)
	text := m.produce("audit-log", "k1", []byte("zorglub@example.com, plain text"))
	binary := m.produce("audit-log", "k2", []byte{0xff, 0xfe, 'z', 'o', 'r', 'g'})
	unknown := m.produce("orders", "k3", []byte{0, 0, 0, 3, 231, 'z', 'e', 'b', 'r', 'a'})
	for _, tc := range []struct {
		topic  string
		offset int64
		size   int
	}{{"audit-log", text, 31}, {"audit-log", binary, 6}, {"orders", unknown, 10}} {
		v := m.one(m.alice, tc.topic, tc.offset).Value
		if v.Text != "••••••" || v.Format != "text" || v.Reason != "undecodable" || v.Undecoded != "" || v.Schema != nil || v.Size != tc.size {
			t.Errorf("%s/%d: %+v", tc.topic, tc.offset, v)
		}
		// The package hides the whole value as the method all does: it is what the field says.
		// And it says which field the rule aims at, for the reader to be told.
		want := maskedOut{Path: "value", Rule: "pii-email", Method: "all", Category: "pii",
			Targets: []masking.Target{{Path: "value.customer.email", Rule: "pii-email"}}}
		if got := m.one(m.alice, tc.topic, tc.offset); len(got.Masked) != 1 || !reflect.DeepEqual(got.Masked[0], want) {
			t.Errorf("%s/%d, masked list: %+v", tc.topic, tc.offset, got.Masked)
		}
	}
	if v := m.one(m.carol, "audit-log", binary).Value; v.Format != "binary" || !strings.Contains(v.Text, "ff fe") || v.Reason != "" {
		t.Errorf("exempted, binary: %+v", v)
	}
	if v := m.one(m.carol, "orders", unknown).Value; v.Undecoded != "schema 999 is not in the Schema Registry" || !strings.Contains(v.Text, "00 00 00 03") {
		t.Errorf("exempted, unknown schema: %+v", v)
	}
}

// The key and a header are masked by their rules, the other headers are not.
func TestMaskedKeyAndHeader(t *testing.T) {
	m := newMaskRig(t)
	offset := m.produce("legacy-events", "secret-key", []byte(customerJSON),
		source.Header{Key: "x-token", Value: []byte("abc123")}, source.Header{Key: "x-trace", Value: []byte("t-9")})
	got := m.one(m.alice, "legacy-events", offset)
	if got.Key.Text != "••••••" || got.Headers["x-token"] != "••••••" || got.Headers["x-trace"] != "t-9" {
		t.Errorf("masked: key %+v, headers %v", got.Key, got.Headers)
	}
	paths := map[string]string{}
	for _, f := range got.Masked {
		paths[f.Path] = f.Rule
	}
	if len(got.Masked) != 3 || paths["key"] != "secret-key" || paths["headers.x-token"] != "secret-key" || paths["value.customer.email"] != "pii-email" {
		t.Errorf("masked list: %+v", got.Masked)
	}
	if strings.Contains(got.Value.Text, "zorglub") {
		t.Errorf("value: %+v", got.Value)
	}
	clear := m.one(m.carol, "legacy-events", offset)
	if clear.Key.Text != "secret-key" || clear.Headers["x-token"] != "abc123" || len(clear.Masked) != 0 || !strings.Contains(clear.Value.Text, "zorglub@example.com") {
		t.Errorf("exempted: %+v", clear)
	}
}

// A filter judges what the caller reads: the clear text of a masked field finds
// nothing for a masked account, its masked text does; the exempted account finds
// the clear text and not the masked one.
func TestMaskedFiltersLookAtTheMaskedMessage(t *testing.T) {
	m := newMaskRig(t)
	offset := m.produce("orders", "k", m.encode("orders", customerJSON))
	m.produce("orders", "k", m.encode("orders", `{"id":"X2","customer":{"email":"a@b.c","name":"zorglub"}}`))
	legacy := m.produce("legacy-events", "secret-key", []byte("x"))
	count := func(p *person, topic, query string) int {
		return len(m.page(p, topic, offset, query))
	}
	if n := count(m.alice, "orders", "&value=zorglub"); n != 1 { // only the one whose name is zorglub
		t.Errorf("alice, clear e-mail: %d messages, want 1", n)
	}
	if n := count(m.carol, "orders", "&value=zorglub"); n != 2 {
		t.Errorf("carol, clear e-mail: %d messages, want 2", n)
	}
	if n := count(m.alice, "orders", "&value=z•••@example"); n != 1 {
		t.Errorf("alice, masked e-mail: %d messages, want 1", n)
	}
	if n := count(m.carol, "orders", "&value=z•••@example"); n != 0 {
		t.Errorf("carol, masked e-mail: %d messages, want 0", n)
	}
	// The key, too.
	if n := len(m.page(m.alice, "legacy-events", legacy, "&key=secret")); n != 0 {
		t.Errorf("alice, clear key: %d messages, want 0", n)
	}
	if n := len(m.page(m.carol, "legacy-events", legacy, "&key=secret")); n != 1 {
		t.Errorf("carol, clear key: %d messages, want 1", n)
	}
}

// Every reading goes to the audit trail with whether it was masked.
func TestMaskedReadingIsAudited(t *testing.T) {
	m := newMaskRig(t)
	offset := m.produce("audit-log", "k", []byte(customerJSON))
	hot := m.produce("hot-events", "k", []byte(customerJSON))
	m.page(m.alice, "audit-log", offset, "")
	m.page(m.carol, "audit-log", offset, "")
	m.page(m.alice, "hot-events", hot, "")
	entries, err := m.server.Store().Audits(context.Background(), 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, e := range entries {
		if e.Action != "messages.read" {
			continue
		}
		var d struct {
			Masked *bool `json:"masked"`
		}
		if err := json.Unmarshal(e.Details, &d); err != nil || d.Masked == nil {
			t.Fatalf("details of %s: %s", e.Target, e.Details)
		}
		got[e.Actor+" "+e.Target] = *d.Masked
	}
	want := map[string]bool{"alice demo/audit-log/0": true, "carol demo/audit-log/0": false, "alice demo/hot-events/0": false}
	for k, v := range want {
		if g, ok := got[k]; !ok || g != v {
			t.Errorf("audit %q: masked %v (%v), want %v: %v", k, g, ok, v, got)
		}
	}
}

// tail opens the live tail of a topic as the person.
func (m *maskRig) tail(ctx context.Context, p *person, path string) *http.Response {
	m.t.Helper()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, m.srv.URL+"/api/v1/clusters/demo/topics/"+path, nil)
	resp, err := p.http.Do(req)
	if err != nil {
		m.t.Fatal(err)
	}
	m.t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != 200 {
		m.t.Fatalf("tail %s: %d", path, resp.StatusCode)
	}
	return resp
}

// tailed writes the messages once the tail has begun (its first count says so) and
// gives what the tail sent, up to the second count after the writes.
func (m *maskRig) tailed(p *person, query string, write func()) []messageOut {
	m.t.Helper()
	return m.tailedOn(p, "audit-log", query, write)
}

// tailedOn is tailed on a topic.
func (m *maskRig) tailedOn(p *person, topic, query string, write func()) []messageOut {
	m.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	resp := m.tail(ctx, p, topic+"/tail"+query)
	go func() {
		for ctx.Err() == nil {
			m.clk.Advance(100 * time.Millisecond)
			time.Sleep(5 * time.Millisecond)
		}
	}()
	var got []messageOut
	stats := 0
	readTail(m.t, resp, func(e tailEvent) bool {
		switch e.name {
		case "stats":
			stats++
			if stats == 1 {
				write()
			}
			return stats == 4
		case "":
			var out messageOut
			if err := json.Unmarshal([]byte(e.data), &out); err != nil {
				m.t.Error(err)
			}
			got = append(got, out)
		}
		return false
	})
	if stats < 4 {
		m.t.Fatalf("the tail ended after %d counts", stats)
	}
	return got
}

// The live tail masks as the reading does, with and without a filter (its two
// ways of sending a message), and the filter looks at the masked message.
func TestMaskedTail(t *testing.T) {
	m := newMaskRig(t)
	write := func() {
		m.produce("audit-log", "T1", []byte(`{"customer":{"email":"zorglub@example.com","name":"Dupont"},"n":1}`))
		m.produce("audit-log", "T2", []byte(`{"customer":{"email":"a@b.c","name":"x"},"note":"zorglub"}`))
	}
	byKey := func(items []messageOut) map[string]messageOut {
		out := map[string]messageOut{}
		for _, it := range items {
			out[it.Key.Text] = it
		}
		return out
	}

	// Without a filter: what is sent is decoded and masked at the screen.
	alice := byKey(m.tailed(m.alice, "", write))
	if len(alice) != 2 {
		t.Fatalf("alice: %+v", alice)
	}
	for key, it := range alice {
		if strings.Contains(it.Value.Text, "zorglub@") || !strings.Contains(it.Value.Text, "•••@") || len(it.Masked) != 1 || it.Masked[0].Path != "value.customer.email" {
			t.Errorf("alice, %s: %+v", key, it)
		}
	}
	carol := byKey(m.tailed(m.carol, "", write))
	if len(carol) != 2 || !strings.Contains(carol["T1"].Value.Text, "zorglub@example.com") || len(carol["T1"].Masked) != 0 {
		t.Errorf("carol: %+v", carol)
	}

	// With a filter: made where it is read.
	alice = byKey(m.tailed(m.alice, "?value=zorglub", write))
	if len(alice) != 1 || alice["T2"].Value.Text == "" {
		t.Errorf("alice, filter on the clear e-mail: %+v", alice)
	}
	if t2 := alice["T2"]; len(t2.Masked) != 1 || strings.Contains(t2.Value.Text, "a@b.c") {
		t.Errorf("alice, filtered message: %+v", t2)
	}
	carol = byKey(m.tailed(m.carol, "?value=zorglub", write))
	if len(carol) != 2 || len(carol["T1"].Masked) != 0 {
		t.Errorf("carol, filter on the clear e-mail: %+v", carol)
	}
}

// What follows the 64 KiB cut is masked too: the masking comes first.
func TestMaskedBeforeTheCut(t *testing.T) {
	m := newMaskRig(t)
	pad := strings.Repeat("x", maxShown)
	offset := m.produce("audit-log", "k", []byte(`{"pad":"`+pad+`","customer":{"email":"zorglub@example.com"}}`))
	v := m.one(m.alice, "audit-log", offset).Value
	if !v.Truncated || strings.Contains(v.Text, "zorglub") || len(v.Text) > maxShown {
		t.Errorf("masked: truncated %v, %d bytes", v.Truncated, len(v.Text))
	}
	// The e-mail would be in the part cut off: that part is masked as well, and the
	// count of the fields hidden says so.
	if got := m.one(m.alice, "audit-log", offset); len(got.Masked) != 1 {
		t.Errorf("masked list: %+v", got.Masked)
	}
}

// The tab of the rules lists what aims at the topic, the method none included,
// and tells whether the caller is exempted and why; the caller who may not read
// the messages does not see it.
func TestTopicMaskingRoute(t *testing.T) {
	m := newMaskRig(t)
	get := func(p *person, topic string) (int, topicMaskingOut) {
		status, out := p.do("GET", "/api/v1/clusters/demo/topics/"+topic+"/masking", nil)
		var got topicMaskingOut
		if status == 200 {
			if err := json.Unmarshal([]byte(out), &got); err != nil {
				t.Fatal(err, out)
			}
		}
		return status, got
	}
	status, got := get(m.alice, "legacy-events")
	want := []masking.Applied{
		{Field: "value.customer.email", Method: "email", Category: "pii", Rule: "pii-email", Pattern: "legacy-events"},
		{Field: "key", Method: "all", Category: "secret", Rule: "secret-key", Pattern: "legacy-events"},
		{Field: "headers.x-token", Method: "all", Category: "secret", Rule: "secret-key", Pattern: "legacy-events"},
	}
	if status != 200 || !reflect.DeepEqual(got.Rules, want) || got.Unmasked || got.ExemptBy != nil {
		t.Errorf("alice: %d %+v", status, got)
	}
	// The exempted account sees the same rules, and why it is exempted.
	status, got = get(m.carol, "legacy-events")
	if status != 200 || !reflect.DeepEqual(got.Rules, want) || !got.Unmasked || got.ExemptBy == nil || *got.ExemptBy != "user" {
		t.Errorf("carol: %d %+v", status, got)
	}
	// No rule on the topic: an empty list, not null.
	status, out := m.alice.do("GET", "/api/v1/clusters/demo/topics/hot-events/masking", nil)
	if status != 200 || !strings.Contains(out, `"rules":[]`) || !strings.Contains(out, `"exempt_by":null`) {
		t.Errorf("hot-events: %d %s", status, out)
	}
	if status, _ = get(m.rita, "legacy-events"); status != 403 {
		t.Errorf("reader: %d", status)
	}
	if status, _ = get(m.alice, "no-such-topic"); status != 404 {
		t.Errorf("unknown topic: %d", status)
	}
}

// A header filter judges the headers as the caller reads them: the name or name=text
// (cut at the first =), case ignored, a header that comes twice kept if one of the two
// fits, a masked header on its masked text; an empty name is a 400.
func TestHeaderFilter(t *testing.T) {
	m := newMaskRig(t)
	hdr := func(k, v string) source.Header { return source.Header{Key: k, Value: []byte(v)} }
	first := m.produce("legacy-events", "k1", []byte("a"), hdr("x-trace", "7f3a-01"), hdr("x-token", "abc123"))
	m.produce("legacy-events", "k2", []byte("b"), hdr("x-trace", "zzz"), hdr("x-trace", "7f3a-02"))
	m.produce("legacy-events", "k3", []byte("c"), hdr("x-other", "x-trace=7f3a"))
	m.produce("legacy-events", "k4", []byte("d"))
	keys := func(p *person, query string) string {
		var out []string
		for _, it := range m.page(p, "legacy-events", first, query) {
			out = append(out, it.Key.Text)
		}
		return strings.Join(out, ",")
	}
	for query, want := range map[string]string{
		"&header=x-trace":          "k1,k2",
		"&header=X-Trace":          "k1,k2",
		"&header=x-trace=7f3a":     "k1,k2", // k2: the second of its two x-trace
		"&header=x-trace=7F3A-02":  "k2",
		"&header=x-trace=zzz":      "k2",
		"&header=x-trace=nowhere":  "",
		"&header=x-nothing":        "",
		"&header=x-trace=":         "k1,k2", // the name alone, written with its =
		"&header=x-other=x-trace=": "k3",    // cut at the first =
		"&header=x-token=abc":      "k1",
		"&header=x-token=•••":      "",
		"&header=x-trace&value=b":  "k2", // with the others
		"&header=x-trace&value=a":  "k1",
		"&header=x-trace&value=c":  "",
	} {
		if got := keys(m.carol, query); got != want {
			t.Errorf("carol %s: %q, want %q", query, got, want)
		}
	}
	// Alice does not read the token, so her filter does not find it.
	if got := len(m.page(m.alice, "legacy-events", first, "&header=x-token=abc")); got != 0 {
		t.Errorf("alice, clear token: %d messages, want 0", got)
	}
	if got := len(m.page(m.alice, "legacy-events", first, "&header=x-token=••••")); got != 1 {
		t.Errorf("alice, masked token: %d messages, want 1", got)
	}
	if got := len(m.page(m.alice, "legacy-events", first, "&header=x-token")); got != 1 {
		t.Errorf("alice, token present: %d messages, want 1", got)
	}
	for _, query := range []string{"&header=", "&header==x"} {
		status, out := m.alice.do("GET", fmt.Sprintf("/api/v1/clusters/demo/topics/legacy-events/messages?partition=0&offset=%d%s", first, query), nil)
		if status != 400 {
			t.Errorf("%s: %d %s, want 400", query, status, out)
		}
	}
	status, out := m.alice.do("GET", "/api/v1/clusters/demo/topics/legacy-events/tail?header=", nil)
	if status != 400 {
		t.Errorf("tail with no header name: %d %s, want 400", status, out)
	}
	// The filter goes to the audit trail.
	m.page(m.carol, "legacy-events", first, "&header=x-trace=7f3a")
	entries, _ := m.server.Store().AuditsOf(context.Background(), "demo/legacy-events", 5, 0)
	found := false
	for _, e := range entries {
		var d struct {
			Header string `json:"header"`
		}
		json.Unmarshal(e.Details, &d)
		found = found || d.Header == "x-trace=7f3a"
	}
	if !found {
		t.Errorf("audit: %+v", entries)
	}
}

// The live tail filters on a header as the reading does, on the masked text.
func TestHeaderFilterTail(t *testing.T) {
	m := newMaskRig(t)
	hdr := func(k, v string) source.Header { return source.Header{Key: k, Value: []byte(v)} }
	write := func() {
		m.produce("legacy-events", "k1", []byte("a"), hdr("x-trace", "7f3a"), hdr("x-token", "abc123"))
		m.produce("legacy-events", "k2", []byte("b"), hdr("x-trace", "zzz"))
		m.produce("legacy-events", "k3", []byte("c"))
	}
	count := func(p *person, query string) int {
		return len(m.tailedOn(p, "legacy-events", query, write))
	}
	if n := count(m.carol, "?header=x-trace"); n != 2 {
		t.Errorf("name: %d messages, want 2", n)
	}
	if n := count(m.carol, "?header=x-trace=7f3a"); n != 1 {
		t.Errorf("name and text: %d messages, want 1", n)
	}
	if n := count(m.carol, "?header=x-token=abc"); n != 1 {
		t.Errorf("carol, clear token: %d messages, want 1", n)
	}
	if n := count(m.alice, "?header=x-token=abc"); n != 0 {
		t.Errorf("alice, clear token: %d messages, want 0", n)
	}
	if n := count(m.alice, "?header=x-token=•••"); n != 1 {
		t.Errorf("alice, masked token: %d messages, want 1", n)
	}
}

// fieldPage is a page of a reading with the count of values that are not JSON, which only
// a field filter tells (nil when it does not).
type fieldPage struct {
	Items   []messageOut `json:"items"`
	NotJSON *int         `json:"not_json"`
}

func (m *maskRig) fieldPage(p *person, topic string, offset int64, query string) fieldPage {
	m.t.Helper()
	status, out := p.do("GET", fmt.Sprintf("/api/v1/clusters/demo/topics/%s/messages?partition=0&offset=%d&limit=50%s", topic, offset, query), nil)
	if status != 200 {
		m.t.Fatalf("messages %s%s: %d %s", topic, query, status, out)
	}
	var page fieldPage
	if err := json.Unmarshal([]byte(out), &page); err != nil {
		m.t.Fatal(err)
	}
	return page
}

// A field filter judges the JSON that the caller reads: path and text, case ignored,
// arrays crossed, the masked text for a masked account (the clear text of a masked
// field finds nothing), and a value that is not JSON, or that the masking hid whole,
// does not pass and is counted in not_json.
func TestFieldFilter(t *testing.T) {
	m := newMaskRig(t)
	first := m.produce("audit-log", "k1", []byte(`{"id":"X1","qty":3,"vip":true,"note":null,"customer":{"email":"zorglub@example.com","name":"Dupont","country":"FR"},"items":[{"sku":"A1"},{"sku":"B2"}]}`))
	m.produce("audit-log", "k2", []byte(`{"id":"X2","qty":30,"customer":{"email":"a@b.c","name":"Martin","country":"DE"},"items":[]}`))
	m.produce("audit-log", "k3", []byte(`[{"customer":{"name":"Root"}}]`))
	m.produce("audit-log", "k4", []byte(`{"id":"X4"}`))
	m.produce("audit-log", "k5", []byte("plain text, customer"))
	m.produce("audit-log", "k6", []byte(`{"id": oops`))
	m.produce("audit-log", "k7", []byte(`"customer"`))
	keys := func(p *person, query string) string {
		var out []string
		for _, it := range m.fieldPage(p, "audit-log", first, query).Items {
			out = append(out, it.Key.Text)
		}
		return strings.Join(out, ",")
	}
	for query, want := range map[string]string{
		"&field=customer.country=fr":               "k1",
		"&field=Customer.Country=FR":               "k1",
		"&field=customer.country=de":               "k2",
		"&field=customer.country=":                 "k1,k2",
		"&field=customer.country":                  "k1,k2",
		"&field=customer.name=ont":                 "k1",
		"&field=customer.name":                     "k1,k2,k3", // the root array is crossed
		"&field=customer":                          "k1,k2,k3", // an object is a field that is there
		"&field=customer=fr":                       "",         // an object holds no text
		"&field=items.sku=b2":                      "k1",       // one element is enough
		"&field=items.sku":                         "k1",       // k2 has no element
		"&field=items":                             "k1,k2",    // an empty array is a field that is there
		"&field=qty=3":                             "k1,k2",    // a number, as it is written
		"&field=qty=30":                            "k2",
		"&field=vip=true":                          "k1",
		"&field=note=null":                         "k1",
		"&field=note":                              "k1", // null is there
		"&field=nothing":                           "",
		"&field=customer.country.x":                "",
		"&field=customer.country=fr&value=zorglub": "k1", // with the others
		"&field=customer.country=fr&value=martin":  "",
		"&field=id=x&key=k4":                       "k4",
	} {
		if got := keys(m.carol, query); got != want {
			t.Errorf("carol %s: %q, want %q", query, got, want)
		}
	}
	// The e-mail is masked for alice: she finds the mask and not the clear text.
	for query, want := range map[string]string{
		"&field=customer.email=zorglub": "",
		"&field=customer.email=z•••@":   "k1",
		"&field=customer.email":         "k1,k2",
		"&field=customer.country=fr":    "k1",
	} {
		if got := keys(m.alice, query); got != want {
			t.Errorf("alice %s: %q, want %q", query, got, want)
		}
	}
	if got := keys(m.carol, "&field=customer.email=zorglub"); got != "k1" {
		t.Errorf("carol, clear e-mail: %q", got)
	}

	// Seven messages, three of them not JSON objects or arrays (plain text, cut JSON, a
	// JSON string): they do not pass, and are counted. k7 is no object or array, so it is
	// not read as JSON, as hide does. Exempted or not, the same.
	for _, p := range []*person{m.alice, m.carol} {
		page := m.fieldPage(p, "audit-log", first, "&field=customer")
		if page.NotJSON == nil || *page.NotJSON != 3 {
			t.Errorf("not_json: %v, want 3", page.NotJSON)
		}
	}
	// Left out by another filter first, a message is not counted.
	if page := m.fieldPage(m.carol, "audit-log", first, "&field=customer&key=k1"); page.NotJSON == nil || *page.NotJSON != 0 || len(page.Items) != 1 {
		t.Errorf("not_json with a key: %+v", page)
	}
	// Without a field filter, not_json is not in the answer at all.
	_, out := m.carol.do("GET", fmt.Sprintf("/api/v1/clusters/demo/topics/audit-log/messages?partition=0&offset=%d&value=customer", first), nil)
	if strings.Contains(out, "not_json") {
		t.Errorf("not_json without a field filter: %s", out)
	}

	// A value the masking hides whole (a rule aims at a field in a content that cannot be
	// decoded) is no JSON for the filter, for the masked account; the exempted account
	// sees the bytes, which are no JSON either.
	bin := m.produce("audit-log", "kb", []byte{0xff, 0xfe, 'z', 'o', 'r', 'g'})
	page := m.fieldPage(m.alice, "audit-log", bin, "&field=customer")
	if len(page.Items) != 0 || page.NotJSON == nil || *page.NotJSON != 1 {
		t.Errorf("alice, hidden whole: %+v", page)
	}
	// ... and a value that is no JSON but not hidden, on a topic that no rule aims at.
	plain := m.produce("hot-events", "kp", []byte("not json at all"))
	if page := m.fieldPage(m.alice, "hot-events", plain, "&field=customer"); len(page.Items) != 0 || page.NotJSON == nil || *page.NotJSON != 1 {
		t.Errorf("plain text: %+v", page)
	}

	// An empty path is a 400, on the reading and on the tail.
	for _, query := range []string{"&field=", "&field==fr"} {
		if status, out := m.alice.do("GET", fmt.Sprintf("/api/v1/clusters/demo/topics/audit-log/messages?partition=0&offset=%d%s", first, query), nil); status != 400 {
			t.Errorf("%s: %d %s, want 400", query, status, out)
		}
	}
	if status, out := m.alice.do("GET", "/api/v1/clusters/demo/topics/audit-log/tail?field=", nil); status != 400 {
		t.Errorf("tail with no path: %d %s, want 400", status, out)
	}

	// The filter and the count go to the audit trail.
	m.fieldPage(m.carol, "audit-log", first, "&field=customer.country=fr")
	entries, _ := m.server.Store().AuditsOf(context.Background(), "demo/audit-log", 5, 0)
	found := false
	for _, e := range entries {
		var d struct {
			Field   string `json:"field"`
			NotJSON *int   `json:"not_json"`
		}
		json.Unmarshal(e.Details, &d)
		found = found || (d.Field == "customer.country=fr" && d.NotJSON != nil && *d.NotJSON == 4) // the three, and the bytes of kb
	}
	if !found {
		t.Errorf("audit: %+v", entries)
	}
}

// The live tail filters on a field as the reading does: on the masked JSON.
func TestFieldFilterTail(t *testing.T) {
	m := newMaskRig(t)
	write := func() {
		m.produce("audit-log", "T1", []byte(`{"customer":{"email":"zorglub@example.com","country":"FR"}}`))
		m.produce("audit-log", "T2", []byte(`{"customer":{"email":"a@b.c","country":"DE"}}`))
		m.produce("audit-log", "T3", []byte("plain text"))
	}
	count := func(p *person, query string) int {
		return len(m.tailed(p, query, write))
	}
	if n := count(m.carol, "?field=customer.country=fr"); n != 1 {
		t.Errorf("path and text: %d messages, want 1", n)
	}
	if n := count(m.carol, "?field=customer.email"); n != 2 {
		t.Errorf("path: %d messages, want 2", n)
	}
	if n := count(m.carol, "?field=customer.email=zorglub"); n != 1 {
		t.Errorf("carol, clear e-mail: %d messages, want 1", n)
	}
	if n := count(m.alice, "?field=customer.email=zorglub"); n != 0 {
		t.Errorf("alice, clear e-mail: %d messages, want 0", n)
	}
	if n := count(m.alice, "?field=customer.email=z•••@"); n != 1 {
		t.Errorf("alice, masked e-mail: %d messages, want 1", n)
	}
}
