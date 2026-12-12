package clusters

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"koncierge/internal/source"
)

// The blocks of where judge what the caller reads: for a masked account the clear text of a masked
// field, key or header finds nothing, with each operator; the exempted account finds it.
func TestWhereMasked(t *testing.T) {
	m := newMaskRig(t)
	first := m.produce("audit-log", "k1", []byte(`{"id":"X1","customer":{"email":"zorglub@example.com","country":"FR"}}`))
	m.produce("audit-log", "k2", []byte(`{"id":"X2","customer":{"email":"a@b.c","country":"DE"}}`))
	m.produce("audit-log", "k3", []byte(`{"id":"X3","qty":5}`))
	keys := func(p *person, where string) string {
		var out []string
		for _, it := range m.fieldPage(p, "audit-log", first, "&where="+url.QueryEscape(where)).Items {
			out = append(out, it.Key.Text)
		}
		return strings.Join(out, ",")
	}
	and := func(on, name, op, value string) string {
		b, _ := json.Marshal(map[string]any{"and": []whereCond{{On: on, Name: name, Op: op, Value: value}}})
		return string(b)
	}
	for _, tc := range []struct {
		name, where        string
		alice, carol, want string
	}{
		{"field eq the clear e-mail", and("field", "customer.email", "eq", "zorglub@example.com"), "", "k1", ""},
		{"field eq the masked e-mail", and("field", "customer.email", "eq", "z•••@example.com"), "k1", "", ""},
		{"field contains the clear text", and("field", "customer.email", "contains", "zorglub"), "", "k1", ""},
		{"field contains the mask", and("field", "customer.email", "contains", "z•••@"), "k1", "", ""},
		{"field ne the clear e-mail holds for the mask", and("field", "customer.email", "ne", "zorglub@example.com"), "k1,k2,k3", "k2,k3", ""},
		{"field present", and("field", "customer.email", "present", ""), "k1,k2", "k1,k2", ""},
		{"value contains the clear text", and("value", "", "contains", "zorglub"), "", "k1", ""},
		{"value fields contain the clear text", and("value", "", "fields_contain", "zorglub"), "", "k1", ""},
		{"value fields contain a field that is not masked", and("value", "", "fields_contain", "fr"), "k1", "k1", ""},
		{"size is the size of the original", and("message", "", "size_ge", "1"), "k1,k2,k3", "k1,k2,k3", ""},
	} {
		if got := keys(m.alice, tc.where); got != tc.alice {
			t.Errorf("alice, %s: %q, want %q", tc.name, got, tc.alice)
		}
		if got := keys(m.carol, tc.where); got != tc.carol {
			t.Errorf("carol, %s: %q, want %q", tc.name, got, tc.carol)
		}
	}

	// The key and a header that a rule hides (legacy-events): the clear text finds nothing, the mask does.
	hdr := func(k, v string) source.Header { return source.Header{Key: k, Value: []byte(v)} }
	lfirst := m.produce("legacy-events", "secret-key", []byte("a"), hdr("x-token", "abc123"), hdr("x-trace", "t-9"))
	count := func(p *person, where string) int {
		return len(m.fieldPage(p, "legacy-events", lfirst, "&where="+url.QueryEscape(where)).Items)
	}
	for _, tc := range []struct {
		name, where  string
		alice, carol int
	}{
		{"key eq the clear key", and("key", "", "eq", "secret-key"), 0, 1},
		{"key contains the clear key", and("key", "", "contains", "secret"), 0, 1},
		{"key eq the mask", and("key", "", "eq", "••••••"), 1, 0},
		{"key ne the clear key", and("key", "", "ne", "secret-key"), 1, 0},
		{"header eq the clear token", and("header", "x-token", "eq", "abc123"), 0, 1},
		{"header contains the clear token", and("header", "x-token", "contains", "abc"), 0, 1},
		{"header eq the masked token", and("header", "x-token", "eq", "••••••"), 1, 0},
		{"header ne the clear token", and("header", "x-token", "ne", "abc123"), 1, 0},
		{"header that is not masked", and("header", "x-trace", "eq", "t-9"), 1, 1},
	} {
		if got := count(m.alice, tc.where); got != tc.alice {
			t.Errorf("alice, %s: %d, want %d", tc.name, got, tc.alice)
		}
		if got := count(m.carol, tc.where); got != tc.carol {
			t.Errorf("carol, %s: %d, want %d", tc.name, got, tc.carol)
		}
	}

	// A value hidden whole is no JSON, for the blocks on a field as for the field filter.
	bin := m.produce("audit-log", "kb", []byte{0xff, 0xfe, 'z'})
	page := m.fieldPage(m.alice, "audit-log", bin, "&where="+url.QueryEscape(and("field", "customer", "present", "")))
	if len(page.Items) != 0 || page.NotJSON == nil || *page.NotJSON != 1 {
		t.Errorf("hidden whole: %+v", page)
	}

	// The blocks go to the audit trail.
	m.fieldPage(m.carol, "audit-log", first, "&where="+url.QueryEscape(and("key", "", "null", "")))
	entries, _ := m.server.Store().AuditsOf(context.Background(), "demo/audit-log", 5, 0)
	found := false
	for _, e := range entries {
		found = found || strings.Contains(string(e.Details), `"where"`) && strings.Contains(string(e.Details), `null`)
	}
	if !found {
		t.Errorf("audit: %+v", entries)
	}
}

// The tail filters with the blocks as the reading does, on the masked text.
func TestWhereTail(t *testing.T) {
	m := newMaskRig(t)
	write := func() {
		m.produce("audit-log", "T1", []byte(`{"customer":{"email":"zorglub@example.com","country":"FR"}}`))
		m.produce("audit-log", "T2", []byte(`{"customer":{"email":"a@b.c","country":"DE"}}`))
		m.produce("audit-log", "T3", []byte("plain text"))
	}
	where := func(on, name, op, value string) string {
		b, _ := json.Marshal(map[string]any{"and": []whereCond{{On: on, Name: name, Op: op, Value: value}}})
		return "?where=" + url.QueryEscape(string(b))
	}
	count := func(p *person, query string) int { return len(m.tailed(p, query, write)) }
	if n := count(m.carol, where("field", "customer.country", "eq", "fr")); n != 1 {
		t.Errorf("field eq: %d messages, want 1", n)
	}
	if n := count(m.carol, where("field", "customer.email", "present", "")); n != 2 {
		t.Errorf("field present: %d messages, want 2", n)
	}
	if n := count(m.carol, where("field", "customer.email", "contains", "zorglub")); n != 1 {
		t.Errorf("carol, clear e-mail: %d messages, want 1", n)
	}
	if n := count(m.alice, where("field", "customer.email", "contains", "zorglub")); n != 0 {
		t.Errorf("alice, clear e-mail: %d messages, want 0", n)
	}
	if n := count(m.alice, where("field", "customer.email", "contains", "z•••@")); n != 1 {
		t.Errorf("alice, masked e-mail: %d messages, want 1", n)
	}
	if status, out := m.alice.do("GET", "/api/v1/clusters/demo/topics/audit-log/tail"+where("key", "", "gt", "1"), nil); status != 400 {
		t.Errorf("tail with a bad where: %d %s, want 400", status, out)
	}
}
