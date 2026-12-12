package clusters

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A filter on the key or the value, like the filter on a field, does not drop a message that the
// registry cannot decode for now: it keeps it, shown undecoded with the reason, and drops the
// messages that it can judge.
func TestKeyAndValueFiltersKeepWhatARegistryThatDoesNotAnswerCannotDecode(t *testing.T) {
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	r := rigWith(t, fmt.Sprintf("clusters:\n  - id: demo\n    sim: small\n    schema_registry: {urls: ['%s']}\n", down.URL))
	r.run(2)
	enc, reg := encoder(t)
	good, err := enc.Encode(r.ctx, reg.ID("orders-value", 2), []byte(`{"id":"O1","customer":"C1","amount":1,"currency":"EUR"}`))
	if err != nil {
		t.Fatal(err)
	}
	r.produce("orders", 1, "a", []byte(`{"plain":true}`))
	first := r.produce("orders", 1, "b", good)
	r.produce("orders", 1, "c", []byte(`{"other":1}`))
	r.produce("orders", 1, string(good), []byte(`{"plain":true}`))

	for name, filter := range map[string]string{"value": "value=nothing-like-it", "key": "key=nothing-like-it"} {
		p := r.page("orders", 1, fmt.Sprintf("offset=%d&limit=10&%s", first-1, filter))
		kept := 0
		for _, m := range p.Items {
			kept++
			shown := m.Value
			if name == "key" {
				shown = m.Key
			}
			if !strings.Contains(shown.Undecoded, "cannot be had") {
				t.Errorf("%s filter: offset %d kept with no reason: %+v", name, m.Offset, shown)
			}
		}
		if kept != 1 {
			t.Errorf("%s filter: %d messages kept, want the one that the registry could not decode: %+v", name, kept, p.Items)
		}
	}
}
