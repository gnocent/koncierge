package clusters

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestWhereParses(t *testing.T) {
	w, err := parseWhere(`{"and":[{"on":"key","op":"contains","value":"ABC"},{"on":"field","name":"Customer.Country","op":"eq","value":"FR"},{"on":"message","op":"size_ge","value":"2048"},{"on":"message","op":"schema_id","value":"none"}],"or":[{"on":"header","name":"trace","op":"present"},{"on":"message","op":"tombstone"}]}`)
	if err != nil || w == nil {
		t.Fatalf("parse: %v", err)
	}
	if len(w.And) != 4 || len(w.Or) != 2 {
		t.Fatalf("blocks: %+v", w)
	}
	if c := w.And[0]; c.text != "abc" {
		t.Errorf("text in lower case: %+v", c)
	}
	if c := w.And[1]; len(c.path) != 2 || c.path[0] != "customer" || c.path[1] != "country" {
		t.Errorf("path: %+v", c)
	}
	if w.And[2].size != 2048 || w.And[3].id != -1 {
		t.Errorf("size or schema: %+v %+v", w.And[2], w.And[3])
	}
	if w, err := parseWhere("  "); w != nil || err != nil {
		t.Errorf("empty: %+v %v", w, err)
	}
	if w, err := parseWhere(`{"and":[]}`); w != nil || err != nil {
		t.Errorf("no block is no filter: %+v %v", w, err)
	}
	if !w0(t, `{"or":[{"on":"field","name":"a","op":"present"}]}`).reachesJSON() {
		t.Error("a field block reaches the JSON")
	}
	if w0(t, `{"and":[{"on":"key","op":"null"}]}`).reachesJSON() {
		t.Error("a key block does not")
	}
}

func w0(t *testing.T, raw string) *whereSpec {
	t.Helper()
	w, err := parseWhere(raw)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestWhereIsRefusedStrictly(t *testing.T) {
	nine := strings.TrimSuffix(strings.Repeat(`{"on":"key","op":"null"},`, 9), ",")
	five := strings.TrimSuffix(strings.Repeat(`{"on":"key","op":"null"},`, 5), ",")
	for name, raw := range map[string]string{
		"not an object":          `[1]`,
		"not JSON":               `{"and":`,
		"two objects":            `{"and":[]} {}`,
		"unknown member":         `{"and":[],"not":[]}`,
		"unknown block member":   `{"and":[{"on":"key","op":"null","expr":"1"}]}`,
		"unknown on":             `{"and":[{"on":"topic","op":"eq","value":"a"}]}`,
		"operator of another on": `{"and":[{"on":"key","op":"gt","value":"1"}]}`,
		"field without a name":   `{"and":[{"on":"field","op":"present"}]}`,
		"name on a key":          `{"and":[{"on":"key","name":"a","op":"null"}]}`,
		"empty path name":        `{"and":[{"on":"field","name":"a..b","op":"present"}]}`,
		"no value where needed":  `{"and":[{"on":"key","op":"eq"}]}`,
		"a value not wanted":     `{"and":[{"on":"key","op":"null","value":"x"}]}`,
		"gt needs a number":      `{"and":[{"on":"field","name":"a","op":"gt","value":"x"}]}`,
		"size needs a number":    `{"and":[{"on":"message","op":"size_ge","value":"-1"}]}`,
		"schema needs a number":  `{"and":[{"on":"message","op":"schema_id","value":"abc"}]}`,
		"nine in and":            `{"and":[` + nine + `]}`,
		"five in or":             `{"or":[` + five + `]}`,
		"a value too long":       `{"and":[{"on":"key","op":"eq","value":"` + strings.Repeat("a", maxWhereValue+1) + `"}]}`,
		"a path too long":        `{"and":[{"on":"field","name":"` + strings.Repeat("a", maxWherePath+1) + `","op":"present"}]}`,
		"too big":                `{"and":[{"on":"key","op":"eq","value":"a"}],"or":[` + strings.Repeat(`{"on":"key","op":"null"},`, 3) + `{"on":"key","op":"null"}]}` + strings.Repeat(" ", maxWhereBytes),
	} {
		if _, err := parseWhere(raw); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// At the bounds: 8 and 4 blocks, values and paths of the greatest length.
	eight := strings.TrimSuffix(strings.Repeat(`{"on":"key","op":"null"},`, 8), ",")
	four := strings.TrimSuffix(strings.Repeat(`{"on":"key","op":"null"},`, 4), ",")
	long := `{"on":"key","op":"eq","value":"` + strings.Repeat("a", maxWhereValue) + `"}`
	path := `{"on":"field","name":"` + strings.Repeat("a", maxWherePath) + `","op":"present"}`
	if _, err := parseWhere(`{"and":[` + eight + `],"or":[` + four + `]}`); err != nil {
		t.Errorf("8 and 4: %v", err)
	}
	if _, err := parseWhere(`{"and":[` + long + `,` + path + `]}`); err != nil {
		t.Errorf("greatest value and path: %v", err)
	}
}

// A request with a where that does not fit is a 400 on the three routes that read, and the refusal says which block.
func TestWhereIsA400OnTheRoutes(t *testing.T) {
	r := newRig(t)
	r.run(2)
	bad := `{"and":[{"on":"key","op":"gt","value":"1"}]}`
	for _, path := range []string{
		"/api/v1/clusters/demo/topics/orders/messages?partition=2",
		"/api/v1/clusters/demo/topics/orders/messages?from=0",
		"/api/v1/clusters/demo/topics/orders/messages/export?partition=2",
	} {
		status, body := r.rawGet(path + "&where=" + url.QueryEscape(bad))
		if status != http.StatusBadRequest || !strings.Contains(string(body), "and[0]") {
			t.Errorf("%s: %d %s", path, status, body)
		}
	}
	if status := r.get("/api/v1/clusters/demo/topics/orders/messages?partition=2&limit=3&where="+url.QueryEscape(`{"and":[{"on":"key","op":"contains","value":"c"}]}`), nil); status != 200 {
		t.Errorf("a good where: %d", status)
	}
}

// The five old parameters and the blocks that say the same keep the same messages, and they go together:
// every one must hold.
func TestPassesWhereAgreesWithTheOldParameters(t *testing.T) {
	r := newRig(t)
	r.run(2)
	base := "/api/v1/clusters/demo/topics/orders/messages?partition=2&offset=100&until_offset=400&limit=1000"
	offsets := func(query string) []int64 {
		var p pageOut
		if status := r.get(base+query, &p); status != 200 {
			t.Fatalf("%s: %d", query, status)
		}
		var out []int64
		for _, m := range p.Items {
			out = append(out, m.Offset)
		}
		return out
	}
	w := func(s string) string { return "&where=" + url.QueryEscape(s) }
	for name, tc := range map[string][2]string{
		"value":      {"&value=PAID", w(`{"and":[{"on":"value","op":"contains","value":"PAID"}]}`)},
		"key":        {"&key=c0", w(`{"and":[{"on":"key","op":"contains","value":"c0"}]}`)},
		"decoded":    {"&decoded=paid", w(`{"and":[{"on":"value","op":"fields_contain","value":"paid"}]}`)},
		"field text": {"&field=currency=eur", w(`{"and":[{"on":"field","name":"currency","op":"eq","value":"eur"}]}`)},
		"field only": {"&field=currency", w(`{"and":[{"on":"field","name":"currency","op":"present"}]}`)},
	} {
		old, typed := offsets(tc[0]), offsets(tc[1])
		if len(old) == 0 || fmt.Sprint(old) != fmt.Sprint(typed) {
			t.Errorf("%s: old %v, blocks %v", name, old, typed)
		}
	}
	// Together: the old parameter and the blocks both hold.
	both := offsets("&value=PAID" + w(`{"and":[{"on":"key","op":"contains","value":"c0"}]}`))
	onlyKey := offsets("&key=c0")
	onlyValue := offsets("&value=PAID")
	for _, o := range both {
		if !slices.Contains(onlyKey, o) || !slices.Contains(onlyValue, o) {
			t.Errorf("offset %d is not in both", o)
		}
	}
	// A group in or: one of them.
	either := offsets(w(`{"or":[{"on":"key","op":"contains","value":"c0"},{"on":"value","op":"contains","value":"PAID"}]}`))
	if len(either) < len(onlyKey) || len(either) < len(onlyValue) {
		t.Errorf("or: %d, key %d, value %d", len(either), len(onlyKey), len(onlyValue))
	}
}
