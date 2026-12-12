package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// decodedPage reads the page of a partition 0 and gives its messages and its not_json.
func (m *maskRig) decodedPage(p *person, topic string, offset int64, query string) ([]messageOut, *int) {
	m.t.Helper()
	status, out := p.do("GET", fmt.Sprintf("/api/v1/clusters/demo/topics/%s/messages?partition=0&offset=%d%s", topic, offset, query), nil)
	if status != 200 {
		m.t.Fatalf("%s: %d %.200s", query, status, out)
	}
	var page struct {
		Items   []messageOut `json:"items"`
		NotJSON *int         `json:"not_json"`
	}
	if err := json.Unmarshal([]byte(out), &page); err != nil {
		m.t.Fatal(err)
	}
	return page.Items, page.NotJSON
}

// "A decoded field holds": the text is looked for in the values of the fields of the decoded value (the
// arrays crossed, the numbers as JSON writes them), never in the names, whatever the format it was
// decoded from; where "the value holds" looks at the text as shown, names and punctuation included.
func TestDecodedFieldsHoldTheText(t *testing.T) {
	m := newMaskRig(t)
	js := `{"customer":{"email":"zorglub@example.com","name":"Dupont"},"tags":["alpha","Beta"],"n":42,"ok":true}`
	at := m.produce("hot-events", "k", []byte(js))
	avro := m.produce("orders", "k", m.encode("orders", customerJSON))
	count := func(p *person, topic string, offset int64, filter string) int {
		items, _ := m.decodedPage(p, topic, offset, "&limit=1&"+filter)
		return len(items)
	}
	for filter, want := range map[string]int{
		"decoded=dupont": 1, "decoded=BETA": 1, "decoded=42": 1, "decoded=true": 1, "decoded=zorglub": 1,
		"decoded=customer": 0, "decoded=name": 0, "decoded=tags": 0, // names are not values
		"decoded=nothing": 0, "decoded=": 1, // no text, no filter
	} {
		if got := count(m.alice, "hot-events", at, filter); got != want {
			t.Errorf("hot-events %s: %d, want %d", filter, got, want)
		}
	}
	if n := count(m.alice, "hot-events", at, "value=customer"); n != 1 {
		t.Errorf("the value holds a name: %d", n)
	}
	// Avro, decoded by the registry: the values of its fields, not its names.
	if n := count(m.carol, "orders", avro, "decoded=dupont"); n != 1 {
		t.Errorf("avro: %d", n)
	}
	if n := count(m.carol, "orders", avro, "decoded=email"); n != 0 {
		t.Errorf("avro, a name: %d", n)
	}
}

// What is masked is searched as the caller reads it: the clear value never matches, for anyone but the exempted.
func TestDecodedFieldsAreSearchedAfterTheMasking(t *testing.T) {
	m := newMaskRig(t)
	avro := m.produce("orders", "k", m.encode("orders", customerJSON))
	plain := m.produce("audit-log", "k", []byte(customerJSON))
	for _, c := range []struct {
		topic  string
		offset int64
	}{{"orders", avro}, {"audit-log", plain}} {
		if items, _ := m.decodedPage(m.alice, c.topic, c.offset, "&limit=1&decoded=zorglub"); len(items) != 0 {
			t.Errorf("%s: the masked value is found in the clear", c.topic)
		}
		if items, _ := m.decodedPage(m.alice, c.topic, c.offset, "&limit=1&decoded=example.com"); len(items) != 1 {
			t.Errorf("%s: the visible end of the masked value is not found", c.topic)
		}
		if items, _ := m.decodedPage(m.carol, c.topic, c.offset, "&limit=1&decoded=zorglub"); len(items) != 1 {
			t.Errorf("%s: the exempted do not find the clear value", c.topic)
		}
	}
}

// A value that is not JSON holds no field: it is left out and counted, as the filter on a field does.
func TestDecodedFieldsCountWhatIsNotJSON(t *testing.T) {
	m := newMaskRig(t)
	at := m.produce("hot-events", "k", []byte("hello world"))
	m.produce("hot-events", "k", []byte(`{"a":"hello"}`))
	items, notJSON := m.decodedPage(m.alice, "hot-events", at, "&limit=2&decoded=hello")
	if len(items) != 1 || notJSON == nil || *notJSON != 1 {
		t.Errorf("%d messages, not_json %v", len(items), notJSON)
	}
	if _, notJSON := m.decodedPage(m.alice, "hot-events", at, "&limit=2"); notJSON != nil {
		t.Errorf("not_json with no filter: %d", *notJSON)
	}
	entries, err := m.server.Store().Audits(context.Background(), 5, 0)
	if err != nil || len(entries) == 0 {
		t.Fatal(err)
	}
	found := false
	for _, e := range entries {
		found = found || (e.Action == "messages.read" && strings.Contains(string(e.Details), `"decoded":"hello"`) && strings.Contains(string(e.Details), `"not_json":1`))
	}
	if !found {
		t.Errorf("audit: %s", entries[0].Details)
	}
}
