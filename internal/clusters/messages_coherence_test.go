package clusters

import (
	"encoding/json"
	"strings"
	"testing"
)

// The screen and the export read the same messages: the same offsets and values; the forms are the screen's alone (the export gives none),
// and each message of the page names a shape of the structure that holds its fields.
func TestCoherenceOfThePageAndTheExport(t *testing.T) {
	m := newMaskRig(t)
	at := m.produce("hot-events", "k", []byte(`{"id":1,"date":"2026-01-01"}`))
	m.produce("hot-events", "k", []byte(`{"id":2,"date":{"day":"x"}}`))
	m.produce("hot-events", "k", []byte(`{"id":3,"date":{"day":"x"},"extra":null}`))
	s, _ := m.structure(m.alice, "hot-events", at, "")
	if s.Structure == nil || len(s.Items) != 3 {
		t.Fatalf("no structure: %+v", s)
	}
	for _, it := range s.Items {
		if it.Shape == nil || *it.Shape >= len(s.Structure.Shapes) {
			t.Fatalf("shape of %d: %v of %d", it.Offset, it.Shape, len(s.Structure.Shapes))
		}
	}
	if n := len(s.Structure.Shapes[*s.Items[2].Shape]); n < 3 {
		t.Errorf("the third message has %d fields in its shape, want 3 at least", n)
	}
	status, body := m.alice.do("GET", "/api/v1/clusters/demo/topics/hot-events/messages/export?partition=0&offset="+itoa(at), nil)
	if status != 200 {
		t.Fatalf("export: %d %s", status, body)
	}
	var ex struct {
		Items []struct {
			Offset int64 `json:"offset"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(body), &ex); err != nil || len(ex.Items) != len(s.Items) {
		t.Fatalf("export %d items, page %d: %v", len(ex.Items), len(s.Items), err)
	}
	for i, it := range ex.Items {
		if it.Offset != s.Items[i].Offset {
			t.Errorf("item %d: export offset %d, page %d", i, it.Offset, s.Items[i].Offset)
		}
	}
	for _, w := range []string{`"structure"`, `"shape"`, `"shape_masked"`} {
		if strings.Contains(body, w) {
			t.Errorf("the export gives %s", w)
		}
	}
}

// A path under a rule is of the genre masked for who the rule hides it from, never its real genre or its content; for the person who is
// exempted it is what it is.
func TestCoherenceStructureOfAMaskedPathIsMasked(t *testing.T) {
	m := newMaskRig(t)
	at := m.produce("audit-log", "k", []byte(customerJSON))
	genre := func(p *person) (string, string) {
		s, body := m.structure(p, "audit-log", at, "")
		if s.Structure == nil {
			t.Fatalf("no structure: %s", body)
		}
		for _, f := range s.Structure.Fields {
			if strings.Join(f.Path, ".") == "customer.email" {
				return f.Genre, body
			}
		}
		t.Fatalf("customer.email not in the structure: %s", body)
		return "", ""
	}
	g, body := genre(m.alice)
	if g != "masked" || strings.Contains(body, "zorglub") {
		t.Errorf("alice: genre %q, %s", g, body)
	}
	if g, _ := genre(m.carol); g != "text" {
		t.Errorf("carol (exempted): genre %q", g)
	}
}
