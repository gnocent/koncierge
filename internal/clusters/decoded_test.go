package clusters

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/registry"
	"koncierge/internal/registry/decode"
	"koncierge/internal/registry/fake"
	"koncierge/internal/source"
)

// decodedSim is a simulated cluster whose registry is the simulated one: its
// orders, payments and clickstream are written in the wire format of it.
const decodedSim = "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    schema_registry: {sim: true}\n"

// encoder writes messages as a serializer of the registry of Demo would.
func encoder(t *testing.T) (*decode.Decoder, *fake.Registry) {
	t.Helper()
	reg := fake.Demo()
	c, err := registry.New(config.SchemaRegistry{URLs: []string{fake.SimURL}}, reg.Transport())
	if err != nil {
		t.Fatal(err)
	}
	return decode.New(c, nil), reg
}

// produce writes a message by hand on a partition of the simulator, and gives
// its offset.
func (r *rig) produce(topic string, partition int32, key string, value []byte) int64 {
	r.t.Helper()
	_, offset, err := r.sim.Produce(r.ctx, topic, source.Record{Partition: partition, Key: []byte(key), Value: value})
	if err != nil {
		r.t.Fatal(err)
	}
	return offset
}

// page reads messages of a partition.
func (r *rig) page(topic string, partition int32, query string) pageOut {
	r.t.Helper()
	var p pageOut
	path := fmt.Sprintf("/api/v1/clusters/demo/topics/%s/messages?partition=%d&%s", topic, partition, query)
	if status := r.get(path, &p); status != 200 {
		r.t.Fatalf("GET %s: %d", path, status)
	}
	return p
}

func TestEncodedMessagesAreShownDecoded(t *testing.T) {
	r := rigWith(t, decodedSim)
	r.run(2)

	orders := r.page("orders", 2, "offset=100&limit=100")
	if len(orders.Items) != 100 {
		t.Fatalf("orders: %d messages", len(orders.Items))
	}
	versions := map[int]int{}
	for _, m := range orders.Items {
		v := m.Value
		if v.Schema == nil || v.Format != "json" || v.Undecoded != "" {
			t.Fatalf("offset %d: %+v", m.Offset, v)
		}
		if v.Schema.Type != "AVRO" || v.Schema.Subject != "orders-value" || v.Schema.ID == 0 {
			t.Fatalf("offset %d schema: %+v", m.Offset, v.Schema)
		}
		versions[v.Schema.Version]++
		var body map[string]any
		if err := json.Unmarshal([]byte(v.Text), &body); err != nil {
			t.Fatalf("offset %d is not JSON: %v\n%s", m.Offset, err, v.Text)
		}
		// What the simulator wrote, read back: the identifier follows the offset, the customer the key.
		if body["id"] != fmt.Sprintf("O%d", 100000+m.Offset) || body["customer"] != m.Key.Text || body["currency"] != "EUR" {
			t.Fatalf("offset %d: %s", m.Offset, v.Text)
		}
		if _, has := body["channel"]; has != (v.Schema.Version == 2) {
			t.Fatalf("offset %d: version %d and channel %v", m.Offset, v.Schema.Version, has)
		}
		// The key is the plain string it was, and the message is smaller than its JSON is long.
		if m.Key.Format != "text" || m.Key.Schema != nil {
			t.Fatalf("key: %+v", m.Key)
		}
		if !strings.HasPrefix(v.Text, "{\n  \"id\": ") || v.Size >= len(v.Text) {
			t.Fatalf("offset %d: size %d, text %q", m.Offset, v.Size, v.Text)
		}
	}
	if versions[1] == 0 || versions[2] == 0 || versions[1]+versions[2] != 100 {
		t.Errorf("versions: %v", versions)
	}

	pay := r.page("payments", 0, "limit=3").Items[0].Value
	if pay.Schema == nil || pay.Schema.Type != "PROTOBUF" || pay.Schema.Subject != "payments-value" || pay.Schema.Version != 1 ||
		!strings.Contains(pay.Text, "\"order_id\": \"O") || !strings.Contains(pay.Text, "\"amount\": {\n    \"currency\": \"EUR\"") {
		t.Errorf("payments: %+v\n%s", pay.Schema, pay.Text)
	}
	click := r.page("clickstream", 0, "limit=3").Items[0].Value
	if click.Schema == nil || click.Schema.Type != "JSON" || click.Schema.Subject != "clickstream-value" ||
		!strings.Contains(click.Text, "\"session\": \"s-") || !strings.Contains(click.Text, "\"page\": \"/") {
		t.Errorf("clickstream: %+v\n%s", click.Schema, click.Text)
	}
	// The other topics are not written for a registry.
	for _, topic := range []string{"audit-log", "hot-events", "legacy-events"} {
		for _, m := range r.page(topic, 0, "limit=3").Items {
			if m.Value.Schema != nil || m.Value.Undecoded != "" || m.Key.Schema != nil {
				t.Errorf("%s offset %d: %+v", topic, m.Offset, m.Value)
			}
		}
	}
}

func TestTheSearchLooksAtTheDecodedText(t *testing.T) {
	r := rigWith(t, decodedSim)
	r.run(2)
	// The bytes of an Avro value hold its data and none of its field names.
	raw := r.page("orders", 2, "offset=100&limit=1").Items[0]
	var held bytes.Buffer
	_ = r.sim.Scan(r.ctx, "orders", 2, raw.Offset, func(rec source.Record) bool { held.Write(rec.Value); return false })
	if bytes.Contains(held.Bytes(), []byte("customer")) {
		t.Fatal("the field names are in the bytes")
	}

	byField := r.page("orders", 2, "offset=100&limit=5&value=CUSTOMER")
	if len(byField.Items) != 5 || byField.Scanned != 5 {
		t.Errorf("a field name: %d found, %d scanned", len(byField.Items), byField.Scanned)
	}
	// What is typed is looked for in the text that is shown, indentation included.
	byValue := r.page("orders", 2, `offset=0&limit=200&value=`+url.QueryEscape(`"channel": "app"`))
	if len(byValue.Items) == 0 || byValue.Scanned <= len(byValue.Items) {
		t.Fatalf("a field value: %d found of %d", len(byValue.Items), byValue.Scanned)
	}
	for _, m := range byValue.Items {
		if !strings.Contains(m.Value.Text, `"channel": "app"`) {
			t.Errorf("kept: %s", m.Value.Text)
		}
	}
	// A key that is plain is looked for in its bytes, as it was.
	if byKey := r.page("orders", 2, "limit=3&key=c0"); len(byKey.Items) != 3 {
		t.Errorf("by key: %+v", byKey)
	}
	// Protobuf: a number the wire holds as a varint, found as the digits shown.
	pay := r.page("payments", 0, "limit=1").Items[0]
	var body struct {
		Order string `json:"order_id"`
	}
	_ = json.Unmarshal([]byte(pay.Value.Text), &body)
	if found := r.page("payments", 0, "limit=200&value="+body.Order); len(found.Items) == 0 {
		t.Errorf("by the order of a payment: %+v", found)
	}
	if found := r.page("payments", 0, "limit=5&value="+url.QueryEscape(`"units"`)); len(found.Items) != 5 {
		t.Errorf("by a name of the .proto: %+v", found)
	}
}

func TestWhatCannotBeDecodedIsShownInHexadecimalWithItsReason(t *testing.T) {
	r := rigWith(t, decodedSim)
	r.run(2)
	enc, reg := encoder(t)
	v2 := reg.ID("orders-value", 2)
	good, err := enc.Encode(r.ctx, v2, []byte(`{"id":"O1","customer":"C1","amount":1,"currency":"EUR"}`))
	if err != nil {
		t.Fatal(err)
	}
	unknown := r.produce("orders", 0, "k-unknown", []byte{0, 0, 0, 3, 231, 'z', 'e', 'b', 'r', 'a'})
	corrupt := r.produce("orders", 0, "k-corrupt", append(append([]byte{}, good[:5]...), 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff))
	alien := r.produce("orders", 0, "k-alien", []byte(`{"id":"plain json, no header"}`))
	cut := r.produce("orders", 0, "k-cut", good[:len(good)-3])
	ok := r.produce("orders", 0, "k-ok", good)

	items := map[int64]messageOut{}
	for _, m := range r.page("orders", 0, fmt.Sprintf("offset=%d&limit=10", unknown)).Items {
		items[m.Offset] = m
	}
	if len(items) != 5 {
		t.Fatalf("%d messages", len(items))
	}
	u := items[unknown].Value
	if u.Schema != nil || u.Format != "binary" || u.Undecoded != "schema 999 is not in the Schema Registry" || !strings.Contains(u.Text, "00 00 00 03 e7 7a 65 62") || u.Size != 10 {
		t.Errorf("unknown identifier: %+v", u)
	}
	if c := items[corrupt].Value; c.Schema != nil || c.Format != "binary" || !strings.Contains(c.Undecoded, "do not fit schema") || !strings.Contains(c.Undecoded, "(Avro)") {
		t.Errorf("corrupt bytes: %+v", c)
	}
	if c := items[cut].Value; c.Format != "binary" || !strings.Contains(c.Undecoded, "do not fit schema") {
		t.Errorf("cut bytes: %+v", c)
	}
	// Without the header it is what it always was.
	if a := items[alien].Value; a.Schema != nil || a.Undecoded != "" || a.Format != "json" || !strings.Contains(a.Text, "plain json") {
		t.Errorf("no header: %+v", a)
	}
	if g := items[ok].Value; g.Schema == nil || g.Schema.Version != 2 || g.Undecoded != "" {
		t.Errorf("a good one among them: %+v", g)
	}

	// A search that decoding cannot help looks at the bytes, as it did.
	found := r.page("orders", 0, fmt.Sprintf("offset=%d&limit=10&value=zebra", unknown))
	if len(found.Items) != 1 || found.Items[0].Offset != unknown || found.Items[0].Value.Undecoded == "" {
		t.Errorf("search in undecodable bytes: %+v", found.Items)
	}
}

// Without a registry nothing is decoded: the bytes of the wire format are what
// they have always been, hexadecimal.
func TestWithoutARegistryTheWireFormatIsLeftAlone(t *testing.T) {
	r := newRig(t)
	r.run(2)
	enc, reg := encoder(t)
	good, err := enc.Encode(r.ctx, reg.ID("orders-value", 2), []byte(`{"id":"O1","customer":"C1","amount":1,"currency":"EUR"}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range [][]byte{good, {0, 0, 0, 3, 231, 1}, {0, 'h', 'i', 0, 1, 2}} {
		offset := r.produce("orders", 0, "k", raw)
		m := r.page("orders", 0, fmt.Sprintf("offset=%d&limit=1", offset)).Items[0]
		if want := show(raw); !reflect.DeepEqual(m.Value, want) {
			t.Errorf("%v: %+v, want %+v", raw, m.Value, want)
		}
	}
}

func TestARegistryThatDoesNotAnswerGivesTheReasonAndTheHexadecimal(t *testing.T) {
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	r := rigWith(t, fmt.Sprintf("clusters:\n  - id: demo\n    sim: small\n    schema_registry: {urls: ['%s']}\n", down.URL))
	r.run(2)
	enc, reg := encoder(t)
	good, err := enc.Encode(r.ctx, reg.ID("orders-value", 2), []byte(`{"id":"O1","customer":"C1","amount":1,"currency":"EUR"}`))
	if err != nil {
		t.Fatal(err)
	}
	first := r.produce("orders", 1, "a", good)
	r.produce("orders", 1, "b", []byte(`{"plain":true}`))
	r.produce("orders", 1, "c", good)
	p := r.page("orders", 1, fmt.Sprintf("offset=%d&limit=10", first))
	if len(p.Items) != 3 {
		t.Fatalf("%d messages", len(p.Items))
	}
	for _, i := range []int{0, 2} {
		v := p.Items[i].Value
		if v.Format != "binary" || v.Schema != nil || !strings.Contains(v.Undecoded, "cannot be had") || !strings.Contains(v.Undecoded, down.URL) {
			t.Errorf("message %d: %+v", i, v)
		}
	}
	if v := p.Items[1].Value; v.Format != "json" || v.Undecoded != "" {
		t.Errorf("the plain message: %+v", v)
	}
	// The key is a key; the page did not fail, the registry being down.
	if p.Items[0].Key.Text != "a" {
		t.Errorf("key: %+v", p.Items[0].Key)
	}
}

func TestASlowRegistryDoesNotHoldAPageBack(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the delay of the decoder")
	}
	reg := fake.Demo()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasPrefix(req.URL.Path, "/schemas/ids/") {
			select {
			case <-time.After(30 * time.Second):
			case <-req.Context().Done():
				return
			}
		}
		reg.ServeHTTP(w, req)
	}))
	t.Cleanup(srv.Close)
	r := rigWith(t, fmt.Sprintf("clusters:\n  - id: demo\n    sim: small\n    schema_registry: {urls: ['%s']}\n", srv.URL))
	r.run(2)
	enc, _ := encoder(t)
	good, _ := enc.Encode(r.ctx, reg.ID("orders-value", 2), []byte(`{"id":"O1","customer":"C1","amount":1,"currency":"EUR"}`))
	first := r.produce("orders", 1, "a", good)
	for range 4 {
		r.produce("orders", 1, "a", good)
	}
	start := time.Now()
	p := r.page("orders", 1, fmt.Sprintf("offset=%d&limit=10", first))
	took := time.Since(start)
	if len(p.Items) != 5 || took > scanBudget {
		t.Fatalf("%d messages in %s", len(p.Items), took)
	}
	for _, m := range p.Items {
		if !strings.Contains(m.Value.Undecoded, "did not answer") {
			t.Errorf("offset %d: %+v", m.Offset, m.Value)
		}
	}
	// The failure is kept: the second page does not wait again.
	start = time.Now()
	r.page("orders", 1, fmt.Sprintf("offset=%d&limit=10", first))
	if took = time.Since(start); took > time.Second {
		t.Errorf("the second page took %s", took)
	}
}

// A schema is asked of the registry once, however many messages carry it.
func TestASchemaIsAskedOnceForManyMessages(t *testing.T) {
	var (
		mu    sync.Mutex
		paths []string
	)
	r, _ := httpRegistry(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			mu.Lock()
			paths = append(paths, req.URL.Path)
			mu.Unlock()
			next.ServeHTTP(w, req)
		})
	}, "")
	enc, reg := encoder(t)
	id := reg.ID("orders-value", 2)
	good, err := enc.Encode(r.ctx, id, []byte(`{"id":"O1","customer":"C1","amount":1,"currency":"EUR"}`))
	if err != nil {
		t.Fatal(err)
	}
	first := r.produce("orders", 3, "a", good)
	for range 29 {
		r.produce("orders", 3, "a", good)
	}
	for range 2 { // and a second page
		p := r.page("orders", 3, fmt.Sprintf("offset=%d&limit=100", first))
		if len(p.Items) != 30 {
			t.Fatalf("%d messages", len(p.Items))
		}
		for _, m := range p.Items {
			if m.Value.Schema == nil || m.Value.Schema.Subject != "orders-value" || m.Value.Schema.Version != 2 {
				t.Fatalf("offset %d: %+v", m.Offset, m.Value)
			}
		}
	}
	mu.Lock()
	defer mu.Unlock()
	var asked []string
	for _, p := range paths {
		if strings.HasPrefix(p, "/schemas/ids/") {
			asked = append(asked, p)
		}
	}
	want := fmt.Sprintf("/schemas/ids/%d", id)
	if len(asked) != 2 || asked[0] != want || asked[1] != want+"/versions" {
		t.Errorf("the registry was asked %v for 60 messages, want %s and its subjects", asked, want)
	}
}

// openTail opens the live tail of a topic; cancel ends it.
func (r *rig) openTail(ctx context.Context, query string) *http.Response {
	r.t.Helper()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, r.http.URL+"/api/v1/clusters/demo/topics/"+query, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != 200 {
		r.t.Fatalf("tail %s: %d", query, resp.StatusCode)
	}
	return resp
}

func TestTheTailShowsMessagesDecoded(t *testing.T) {
	r := rigWith(t, decodedSim)
	r.run(2)
	ctx, cancel := context.WithTimeout(r.ctx, 15*time.Second)
	defer cancel()
	resp := r.openTail(ctx, "clickstream/tail")
	r.advanceWhile(ctx, 100*time.Millisecond)
	var got messageOut
	readTail(t, resp, func(e tailEvent) bool {
		if e.name != "" {
			return false
		}
		if err := json.Unmarshal([]byte(e.data), &got); err != nil {
			t.Fatal(err)
		}
		return true
	})
	if got.Value.Schema == nil || got.Value.Schema.Type != "JSON" || got.Value.Schema.Subject != "clickstream-value" || got.Value.Format != "json" {
		t.Errorf("tail: %+v", got.Value)
	}
}

func TestTheTailSearchesTheDecodedText(t *testing.T) {
	r := rigWith(t, decodedSim)
	r.run(2)
	enc, reg := encoder(t)
	ctx, cancel := context.WithTimeout(r.ctx, 15*time.Second)
	defer cancel()
	resp := r.openTail(ctx, "orders/tail?value=customer")
	r.advanceWhile(ctx, 100*time.Millisecond)

	// The tail starts from the end: write after it has begun, which its first count tells.
	wrote := false
	var got []messageOut
	readTail(t, resp, func(e tailEvent) bool {
		switch e.name {
		case "stats":
			if !wrote {
				wrote = true
				// The first does not hold the text asked for in any form, the second holds it only once decoded.
				r.produce("orders", 4, "plain", []byte(`{"note":"nothing to see"}`))
				good, err := enc.Encode(r.ctx, reg.ID("orders-value", 2), []byte(`{"id":"O7","customer":"C7","amount":3,"currency":"EUR","channel":"app"}`))
				if err != nil {
					t.Error(err)
				}
				r.produce("orders", 4, "C7", good)
			}
		case "":
			var m messageOut
			if err := json.Unmarshal([]byte(e.data), &m); err != nil {
				t.Error(err)
			}
			got = append(got, m)
			return true
		}
		return false
	})
	if len(got) != 1 {
		t.Fatalf("%d messages kept: %+v", len(got), got)
	}
	m := got[0]
	if m.Key.Text != "C7" || m.Value.Schema == nil || m.Value.Schema.Type != "AVRO" || !strings.Contains(m.Value.Text, `"customer": "C7"`) {
		t.Errorf("kept: %+v %+v", m.Key, m.Value)
	}
}

// A field filter reads the JSON that the registry decodes to: the field that a version
// of the schema has (channel, in the second only) finds the messages of that version,
// a text is looked for in the value of the field, and what is not JSON is counted apart.
func TestFieldFilterOnDecodedMessages(t *testing.T) {
	r := rigWith(t, decodedSim)
	r.run(2)
	type fieldPage struct {
		pageOut
		NotJSON *int `json:"not_json"`
	}
	read := func(topic string, partition int32, query string) fieldPage {
		t.Helper()
		var p fieldPage
		path := fmt.Sprintf("/api/v1/clusters/demo/topics/%s/messages?partition=%d&%s", topic, partition, query)
		if status := r.get(path, &p); status != 200 {
			t.Fatalf("GET %s: %d", path, status)
		}
		return p
	}
	all := read("orders", 2, "offset=100&limit=100")
	if len(all.Items) != 100 || all.NotJSON != nil {
		t.Fatalf("orders: %d messages, not_json %v", len(all.Items), all.NotJSON)
	}
	versions := map[int]int{}
	for _, m := range all.Items {
		versions[m.Value.Schema.Version]++
	}
	if versions[1] == 0 || versions[2] == 0 {
		t.Fatalf("versions: %v", versions)
	}
	// Only the second version has a channel: the page goes on reading to fill itself.
	byField := read("orders", 2, "offset=100&limit=100&field=channel")
	if len(byField.Items) != 100 || byField.Scanned <= 100 || byField.NotJSON == nil || *byField.NotJSON != 0 {
		t.Errorf("a field of version 2: %d messages, %d scanned, not_json %v", len(byField.Items), byField.Scanned, byField.NotJSON)
	}
	for _, m := range byField.Items {
		if m.Value.Schema.Version != 2 {
			t.Errorf("offset %d is version %d", m.Offset, m.Value.Schema.Version)
		}
	}
	byText := read("orders", 2, "offset=100&limit=100&field=channel=APP")
	for _, m := range byText.Items {
		if !strings.Contains(m.Value.Text, `"channel": "app"`) {
			t.Errorf("kept: %s", m.Value.Text)
		}
	}
	if len(byText.Items) == 0 {
		t.Error("channel=app: no message")
	}
	// The text of a field and not any text of the message: "EUR" is in the currency.
	if n := len(read("orders", 2, "offset=100&limit=100&field=channel=eur").Items); n != 0 {
		t.Errorf("channel=eur: %d messages, want 0", n)
	}
	if n := len(read("orders", 2, "offset=100&limit=100&field=currency=eur").Items); n != 100 {
		t.Errorf("currency=eur: %d messages, want 100", n)
	}

	// A message that is not JSON, among others that are, is counted and not shown.
	r.produce("orders", 3, "plain", []byte("just text"))
	r.produce("orders", 3, "json", []byte(`{"channel":"app"}`))
	page := read("orders", 3, "offset=0&limit=200&field=channel=app&key=plain")
	if len(page.Items) != 0 || page.NotJSON == nil || *page.NotJSON != 1 {
		t.Errorf("not JSON: %+v", page)
	}
	page = read("orders", 3, "offset=0&limit=200&field=channel=app&key=json")
	if len(page.Items) != 1 || page.Items[0].Key.Text != "json" || page.Items[0].Value.Schema != nil || *page.NotJSON != 0 {
		t.Errorf("raw JSON: %+v", page)
	}
}

// BenchmarkFieldFilter200k is the cost of the filter on a field on the 200,000 messages
// of a whole budget of a reading: JSON values of about 1 KiB (an order with a customer, an
// address, lines), the field being at the end of the object, so that the whole of it is
// read. The same reading with the filter on a text of the value is the point of
// comparison.
func BenchmarkFieldFilter200k(b *testing.B) {
	const n = 200000
	values := make([][]byte, 4)
	for i := range values {
		var lines strings.Builder
		for l := 0; l < 8; l++ {
			fmt.Fprintf(&lines, `{"sku":"SKU-%d-%d","label":"Article number %d of the order","qty":%d,"unit_price":%d.99,"tags":["a","b","c"]},`, i, l, l, l+1, 10+l)
		}
		values[i] = []byte(fmt.Sprintf(`{"id":"O%d","created":"2026-11-16T10:%02d:00Z","customer":{"id":"C%d","email":"user%d@example.com","name":"Customer %d","address":{"street":"12 rue de la Paix","city":"Paris","zip":"75002","country":"%s"}},"lines":[%s{"sku":"LAST","qty":1,"unit_price":1.00,"tags":[]}],"comment":"%s","status":"%s"}`,
			i, i, i, i, i, []string{"FR", "DE", "ES", "IT"}[i], lines.String(), strings.Repeat("free text of the customer ", 8), []string{"new", "paid", "sent", "done"}[i]))
	}
	recs := make([]source.Record, n)
	for i := range recs {
		recs[i] = source.Record{Offset: int64(i), Key: []byte("k"), Value: values[i%len(values)]}
	}
	c := &Cluster{}
	for name, f := range map[string]filters{
		"field":      {field: &fieldFilter{path: []string{"status"}, text: "paid"}},
		"field-deep": {field: &fieldFilter{path: []string{"customer", "address", "country"}, text: "fr"}},
		"value":      {value: `"status":"paid"`},
	} {
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(len(values[0])) * n)
			for b.Loop() {
				kept := 0
				for _, rec := range recs {
					if _, _, ok, _ := c.passes(context.Background(), "orders", rec, f, nil); ok {
						kept++
					}
				}
				if kept == 0 {
					b.Fatal("nothing kept")
				}
			}
		})
	}
}
