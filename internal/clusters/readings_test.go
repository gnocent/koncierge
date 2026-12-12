package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/store"
)

func readingsRig(t *testing.T) *maskRig {
	t.Helper()
	m := newMaskRig(t)
	return m
}

func readingsPath(topic string, id int64) string {
	p := "/api/v1/clusters/demo/topics/" + topic + "/messages/readings"
	if id != 0 {
		p += fmt.Sprintf("/%d", id)
	}
	return p
}

// keep makes a reading as the person, and gives the status and the answer.
func (m *maskRig) keep(p *person, topic, name string, shared bool, spec string) (int, readingOut, string) {
	m.t.Helper()
	body := map[string]any{"name": name, "shared": shared}
	if spec != "" {
		body["spec"] = json.RawMessage(spec)
	}
	status, out := p.do("POST", readingsPath(topic, 0), body)
	var ro readingOut
	json.Unmarshal([]byte(out), &ro)
	return status, ro, out
}

func (m *maskRig) readings(p *person, topic string) ([]readingOut, string) {
	m.t.Helper()
	status, out := p.do("GET", readingsPath(topic, 0), nil)
	if status != 200 {
		m.t.Fatalf("list: %d %s", status, out)
	}
	var page struct{ Items []readingOut }
	if err := json.Unmarshal([]byte(out), &page); err != nil {
		m.t.Fatal(err)
	}
	return page.Items, out
}

func (m *maskRig) storedReading(id int64) store.MessageReading {
	m.t.Helper()
	r, err := m.server.Store().MessageReading(context.Background(), id)
	if err != nil {
		m.t.Fatal(err)
	}
	return r
}

// Each side of a message has a text of its own that must never leave to a reader whom a rule hides that side from.
const (
	rdSecretKey    = "tok-secret-key"
	rdSecretHeader = "tok-secret-header"
	rdSecretEmail  = "zorglub@example.com"
)

func rdSecretSpec(extra string) string {
	return `{"mode":"last","partition":"all","filters":{"key":"` + rdSecretKey + `","header":"x-token=` + rdSecretHeader + `","field":"customer.email=` + rdSecretEmail + `"}` + extra + `}`
}

func noReadingSecret(t *testing.T, what, text string) {
	t.Helper()
	for _, s := range []string{rdSecretKey, rdSecretHeader, rdSecretEmail} {
		if strings.Contains(text, s) {
			t.Errorf("%s: %q leaked: %s", what, s, text)
		}
	}
}

// A private reading is for its author, a shared one for whoever may read the messages; the reader of the cluster who may not, gets 403.
func TestReadingsPrivateAndSharedAreListed(t *testing.T) {
	m := readingsRig(t)
	if st, _, body := m.keep(m.alice, "hot-events", "mine", false, `{"mode":"last","partition":3,"window":{"last":50},"filters":{"value":"abc"},"view":"table"}`); st != 201 {
		t.Fatalf("%d %s", st, body)
	}
	if st, _, body := m.keep(m.alice, "hot-events", "team", true, `{"mode":"date","window":{"from_span":"-PT15M"}}`); st != 201 {
		t.Fatalf("%d %s", st, body)
	}
	mine, _ := m.readings(m.alice, "hot-events")
	if len(mine) != 2 || !mine[0].Mine {
		t.Errorf("alice: %+v", mine)
	}
	theirs, _ := m.readings(m.carol, "hot-events")
	if len(theirs) != 1 || theirs[0].Name != "team" || theirs[0].Mine || theirs[0].Author != "alice" {
		t.Errorf("carol sees the shared one only: %+v", theirs)
	}
	if other, _ := m.readings(m.alice, "orders"); len(other) != 0 {
		t.Errorf("another topic: %+v", other)
	}
	if st, _ := m.rita.do("GET", readingsPath("hot-events", 0), nil); st != 403 {
		t.Errorf("rita: %d", st)
	}
}

// A filter on a side that a rule hides from the reader is not given to the reader, in the list or at the creation; whoever the rule does not
// hide it from is given it. The answer is cut as a whole: no filter at all, and it says so.
func TestReadingsFilterOnAHiddenSideNeverLeaves(t *testing.T) {
	m := readingsRig(t)
	st, made, body := m.keep(m.carol, "legacy-events", "secrets", true, rdSecretSpec(""))
	if st != 201 || made.FiltersWithheld {
		t.Fatalf("exempted creation: %d %s", st, body)
	}
	if !strings.Contains(body, rdSecretKey) {
		t.Errorf("the exempted author is given its own filters: %s", body)
	}
	items, list := m.readings(m.alice, "legacy-events")
	if len(items) != 1 || !items[0].FiltersWithheld {
		t.Fatalf("alice: %s", list)
	}
	noReadingSecret(t, "list of a masked reader", list)
	if strings.Contains(list, `"filters"`) || strings.Contains(list, `"formats"`) {
		t.Errorf("a filter or a format came with the reading: %s", list)
	}
	if !strings.Contains(list, `"mode":"last"`) {
		t.Errorf("the rest of the address stays: %s", list)
	}
	_, theirs := m.readings(m.carol, "legacy-events")
	if !strings.Contains(theirs, rdSecretKey) {
		t.Errorf("exempted reader: %s", theirs)
	}
	// The masked account makes one of its own: it is not told back, and the exempted account (shared) has it whole.
	st, _, body = m.keep(m.alice, "legacy-events", "alice-key", true, `{"filters":{"key":"`+rdSecretKey+`"},"formats":{"key_as":"text"}}`)
	if st != 201 {
		t.Fatalf("%d %s", st, body)
	}
	noReadingSecret(t, "creation by a masked account", body)
	if !strings.Contains(body, `"filters_withheld":true`) {
		t.Errorf("not said: %s", body)
	}
	if got := m.storedReading(2).Spec; !strings.Contains(string(got), rdSecretKey) {
		t.Errorf("stored whole: %s", got)
	}
}

// All or nothing, and only where a rule hides what the filter looks at: a filter on a side that is clear is given, and a block of where on
// a hidden side withholds the whole address.
func TestReadingsWithheldOnlyWhereTheRuleHides(t *testing.T) {
	m := readingsRig(t)
	m.keep(m.carol, "hot-events", "plain", true, `{"filters":{"key":"`+rdSecretKey+`","value":"x"}}`)                                                                                            // no rule on hot-events
	m.keep(m.carol, "orders", "key-only", true, `{"filters":{"key":"`+rdSecretKey+`"}}`)                                                                                                         // the rule hides the value of orders, not its key
	m.keep(m.carol, "orders", "value-block", true, `{"filters":{"key":"a","where":"{\"and\":[{\"on\":\"field\",\"name\":\"customer.email\",\"op\":\"eq\",\"value\":\"`+rdSecretEmail+`\"}]}"}}`) // key clear, a block on the value
	m.keep(m.carol, "orders", "size", true, `{"filters":{"where":"{\"and\":[{\"on\":\"message\",\"op\":\"size_ge\",\"value\":\"10\"}]}"}}`)
	if items, body := m.readings(m.alice, "hot-events"); len(items) != 1 || items[0].FiltersWithheld || !strings.Contains(body, rdSecretKey) {
		t.Errorf("clear topic: %s", body)
	}
	items, body := m.readings(m.alice, "orders")
	by := map[string]readingOut{}
	for _, it := range items {
		by[it.Name] = it
	}
	if len(items) != 3 || by["key-only"].FiltersWithheld || !strings.Contains(string(by["key-only"].Spec), rdSecretKey) {
		t.Errorf("a clear side is given: %s", body)
	}
	if !by["value-block"].FiltersWithheld || !by["size"].FiltersWithheld {
		t.Errorf("a block on a hidden side, or on the message, is held back: %s", body)
	}
	for _, n := range []string{"value-block", "size"} {
		noReadingSecret(t, n, string(by[n].Spec))
	}
	if strings.Contains(string(by["value-block"].Spec), `"key":"a"`) {
		t.Errorf("all or nothing: the key filter went with it: %s", body)
	}
}

// The journal says who kept what, never what they looked for.
func TestReadingsAuditHasNoFilter(t *testing.T) {
	m := readingsRig(t)
	_, made, body := m.keep(m.carol, "legacy-events", "secrets", true, rdSecretSpec(""))
	if made.ID == 0 {
		t.Fatal(body)
	}
	all, err := m.server.Store().AuditsOf(context.Background(), "demo/legacy-events", 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	var added bool
	for _, e := range all {
		b, _ := json.Marshal(e)
		noReadingSecret(t, "audit "+e.Action, string(b))
		added = added || e.Action == "messages.saved.add"
	}
	if !added {
		t.Errorf("no entry messages.saved.add: %d entries", len(all))
	}
}

// The same name twice is a 409, the fifty-first reading of an account on a topic is a 409, and an address that the allowlist does not know
// is a 400, one too big a 413.
func TestReadingsRefusals(t *testing.T) {
	m := readingsRig(t)
	if st, _, _ := m.keep(m.alice, "hot-events", "a", false, `{"mode":"last"}`); st != 201 {
		t.Fatal(st)
	}
	if st, _, _ := m.keep(m.alice, "hot-events", "a", true, `{"mode":"last"}`); st != 409 {
		t.Errorf("twice: %d", st)
	}
	if st, _, _ := m.keep(m.carol, "hot-events", "a", true, `{"mode":"last"}`); st != 201 {
		t.Errorf("same name, another author: %d", st)
	}
	for name, spec := range map[string]string{
		"unknown": `{"mode":"last","messages":["a"]}`, "mode": `{"mode":"sideways"}`, "window": `{"window":{"payload":1}}`, "where": `{"filters":{"where":"{\"and\":[{\"on\":\"x\"}]}"}}`,
		"partition": `{"partition":-1}`, "nested": `{"window":{"last":{"a":1}}}`, "empty": ``, "key_as": `{"formats":{"key_as":"nope"}}`,
	} {
		if st, _, body := m.keep(m.alice, "hot-events", "b-"+name, false, spec); st != 400 {
			t.Errorf("%s: %d %s", name, st, body)
		}
	}
	if st, _, _ := m.keep(m.alice, "hot-events", "", false, `{}`); st != 400 {
		t.Errorf("no name: %d", st)
	}
	if st, _, _ := m.keep(m.alice, "hot-events", strings.Repeat("n", 81), false, `{}`); st != 400 {
		t.Errorf("name of 81: %d", st)
	}
	if st, _, _ := m.keep(m.alice, "hot-events", "big", false, `{"filters":{"where":"`+strings.Repeat("x", 9000)+`"}}`); st != 413 {
		t.Errorf("big: %d", st)
	}
	for i := 0; i < store.MaxMessageReadings-1; i++ {
		if st, _, body := m.keep(m.alice, "hot-events", fmt.Sprintf("n%d", i), false, `{}`); st != 201 {
			t.Fatalf("%d: %d %s", i, st, body)
		}
	}
	if st, _, _ := m.keep(m.alice, "hot-events", "one-too-many", false, `{}`); st != 409 {
		t.Errorf("fifty-first: %d", st)
	}
	if st, _, _ := m.keep(m.alice, "orders", "elsewhere", false, `{}`); st != 201 {
		t.Errorf("the bound is by topic: %d", st)
	}
}

// Each way of looking at a hidden side is held back on its own: the key, a header, a field, the text of the value, the decoded text, a block
// of where on each, the formats.
func TestReadingsEachHiddenSideIsHeldBackAlone(t *testing.T) {
	m := readingsRig(t)
	blk := func(on, name, op, v string) string {
		b, _ := json.Marshal(map[string]any{"and": []map[string]string{{"on": on, "name": name, "op": op, "value": v}}})
		w, _ := json.Marshal(string(b))
		return `{"filters":{"where":` + string(w) + `}}`
	}
	specs := map[string]string{
		"key": `{"filters":{"key":"` + rdSecretKey + `"}}`, "header": `{"filters":{"header":"x-token=` + rdSecretHeader + `"}}`,
		"field": `{"filters":{"field":"customer.email=` + rdSecretEmail + `"}}`, "value": `{"filters":{"value":"` + rdSecretEmail + `"}}`,
		"decoded": `{"filters":{"decoded":"` + rdSecretEmail + `"}}`, "key_as": `{"formats":{"key_as":"uuid"}}`, "value_as": `{"formats":{"value_as":"json"}}`,
		"where key": blk("key", "", "eq", rdSecretKey), "where header": blk("header", "x-token", "eq", rdSecretHeader),
		"where field": blk("field", "customer.email", "eq", rdSecretEmail), "where value": blk("value", "", "contains", rdSecretEmail),
	}
	for name, spec := range specs {
		if st, _, body := m.keep(m.carol, "legacy-events", name, true, spec); st != 201 {
			t.Fatalf("%s: %d %s", name, st, body)
		}
	}
	items, body := m.readings(m.alice, "legacy-events")
	if len(items) != len(specs) {
		t.Fatalf("%d of %d: %s", len(items), len(specs), body)
	}
	for _, it := range items {
		if !it.FiltersWithheld || strings.Contains(string(it.Spec), "filters") || strings.Contains(string(it.Spec), "formats") {
			t.Errorf("%s: %s", it.Name, it.Spec)
		}
	}
	noReadingSecret(t, "list", body)
}
