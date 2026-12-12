package clusters

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"koncierge/internal/masking"
	kshape "koncierge/internal/shape"
)

// declaredPaths runs the structure of messages built from a wire message and the tree of its JSON, and says which paths are named.
func declaredPaths(t *testing.T, m *maskRig, items []messageOut) map[string]bool {
	t.Helper()
	st := structureOf(items)
	out := map[string]bool{}
	for i, f := range st.Fields {
		out[pathText(f.Path)] = st.named[i]
	}
	return out
}

func wire(t *testing.T, m *maskRig, topic, js string, hidden bool) messageOut {
	t.Helper()
	b := m.encode(topic, js)
	v := m.c.see(context.Background(), b, topic+"-value")
	if v.schema == nil {
		t.Fatalf("not decoded: %s", v.why)
	}
	v.hidden = hidden
	tree, _ := masking.ParseJSON([]byte(v.text))
	f := kshape.Of(tree, nil)
	return messageOut{form: &f, declared: m.c.schemaDeclares(context.Background(), v, nil)}
}

// A field the schema declares is named; a key of a map or a field of a message without schema is not.
func TestNamesAreTheOnesTheSchemaDeclares(t *testing.T) {
	m := newMaskRig(t)
	got := declaredPaths(t, m, []messageOut{wire(t, m, "orders", customerJSON, false)})
	for _, p := range [][]string{{"id"}, {"customer"}, {"customer", "email"}, {"customer", "name"}} {
		if !got[pathText(p)] {
			t.Errorf("%v should be named: %v", p, got)
		}
	}
	// JSON with no schema: {"alice":12} names nothing.
	var f kshape.Form
	var tree any
	_ = json.Unmarshal([]byte(`{"alice":12}`), &tree)
	f = kshape.Of(tree, nil)
	got = declaredPaths(t, m, []messageOut{{form: &f}})
	if named, seen := got["alice"]; !seen || named {
		t.Errorf("a name without schema: %v", got)
	}
}

// A value that the masking changed names nothing, even the fields it kept; and one message that does not declare a path is enough.
func TestNamesNoneWhenTheMaskingChangedTheValue(t *testing.T) {
	m := newMaskRig(t)
	h := wire(t, m, "orders", customerJSON, true)
	if h.declared != nil {
		t.Fatal("a value changed by the masking has no declared names")
	}
	got := declaredPaths(t, m, []messageOut{h})
	for p, named := range got {
		if named {
			t.Errorf("%q named under masking", p)
		}
	}
	// One message that does not declare it keeps a path unnamed for the whole reading.
	both := declaredPaths(t, m, []messageOut{wire(t, m, "orders", customerJSON, false), h})
	if both["id"] || !slices.Contains(pathsOf(both), "id") {
		t.Errorf("a path hidden in one message stays data: %v", both)
	}
}

// Under a rule on the value, nothing is named, even for a value that the rule left as it was (a null field): the names would tell it from a
// masked one.
func TestNamesNoneUnderARuleOnTheValue(t *testing.T) {
	m := newMaskRig(t)
	b := m.encode("orders", customerJSON)
	v := m.c.see(context.Background(), b, "orders-value")
	if v.schema == nil {
		t.Fatalf("not decoded: %s", v.why)
	}
	if m.c.schemaDeclares(context.Background(), v, nil) == nil {
		t.Fatal("control: without a rule the names are given")
	}
	if m.c.schemaDeclares(context.Background(), v, &maskView{value: true}) != nil {
		t.Error("names given under a rule on the value")
	}
}

func pathsOf(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
