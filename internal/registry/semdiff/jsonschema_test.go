package semdiff

import (
	"strings"
	"testing"
)

func diffJ(t *testing.T, older, newer string, refs ...Refs) *Result {
	t.Helper()
	var or, nr Refs
	if len(refs) > 0 {
		or, nr = refs[0], refs[len(refs)-1]
	}
	r, err := DiffRefs("JSON", older, newer, or, nr)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

const jsonOrder = `{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object",
 "properties":{"id":{"type":"string"},"amount":{"type":"integer"},"address":{"$ref":"#/$defs/Address"},"billing":{"$ref":"#/$defs/Address"}},
 "required":["id"],
 "$defs":{"Address":{"type":"object","properties":{"street":{"type":"string"}ZIP},"required":["street"]}}}`

func order(zip string) string { return strings.Replace(jsonOrder, "ZIP", zip, 1) }

// A $ref to $defs (2020-12) is followed at each place it is used, and no verdict is given.
func TestJSONRefToDefsIsFollowed(t *testing.T) {
	r := diffJ(t, order(""), order(`,"zip":{"type":"string"}`))
	if kinds(r) != "field_added:address.zip field_added:billing.zip" {
		t.Errorf("%s", kinds(r))
	}
	if r.Verdict != nil || r.Format != "JSON" {
		t.Errorf("a verdict for JSON Schema: %+v", r.Verdict)
	}
	if r.FieldsOld != 6 || r.FieldsNew != 8 {
		t.Errorf("%d %d", r.FieldsOld, r.FieldsNew)
	}
}

func TestJSONTypeRequiredAndEnum(t *testing.T) {
	older := `{"type":"object","properties":{"a":{"type":"string"},"b":{"type":"integer"},"k":{"enum":["x","y"]}},"required":["a"]}`
	newer := `{"type":"object","properties":{"a":{"type":"string"},"b":{"type":"number"},"k":{"enum":["y","z"]}},"required":["a","b"]}`
	r := diffJ(t, older, newer)
	want := "required_added:b type_changed:b symbols_added:k symbols_removed:k"
	if kinds(r) != want {
		t.Errorf("%s", kinds(r))
	}
	lifted := diffJ(t, newer, older)
	if !strings.Contains(kinds(lifted), "required_removed:b") {
		t.Errorf("%s", kinds(lifted))
	}
}

// A reference of the registry: the text of the other schema is given by its name; a cycle stops.
func TestJSONRegistryReferenceAndCycle(t *testing.T) {
	main := `{"type":"object","properties":{"money":{"$ref":"money.json"},"child":{"$ref":"#"}}}`
	money := func(extra string) Refs {
		return Refs{"money.json": `{"type":"object","properties":{"value":{"type":"number"}` + extra + `}}`}
	}
	r := diffJ(t, main, main, money(""), money(`,"currency":{"type":"string"}`))
	if kinds(r) != "field_added:child.money.currency field_added:money.currency" { // the root, once, as "child"
		t.Errorf("%s", kinds(r))
	}
	if r.FieldsNew == 0 || r.FieldsNew > 20 {
		t.Errorf("the cycle did not stop: %d", r.FieldsNew)
	}
	// without the reference, the property says so and nothing is invented
	r = diffJ(t, main, main)
	if kinds(r) != "" {
		t.Errorf("%s", kinds(r))
	}
}

func TestJSONAllOfAndArrays(t *testing.T) {
	older := `{"allOf":[{"type":"object","properties":{"a":{"type":"string"}}},{"properties":{"b":{"type":"array","items":{"type":"object","properties":{"c":{"type":"string"}}}}}}]}`
	newer := strings.Replace(older, `"c":{"type":"string"}`, `"c":{"type":"integer"}`, 1)
	r := diffJ(t, older, newer)
	if kinds(r) != "type_changed:b[].c" {
		t.Errorf("%s", kinds(r))
	}
	if _, err := DiffRefs("JSON", "{", "{}", nil, nil); err == nil {
		t.Error("an unreadable text was compared")
	}
}

// The root has no line of its own: a change of its type or of its values is said of the schema, and so is what stands beside a $ref.
func TestJSONRootAndSiblingsOfARefAreSaid(t *testing.T) {
	for name, c := range map[string]struct{ older, newer, kind string }{
		"type":            {`{"type":"string"}`, `{"type":"integer"}`, TypeChanged},
		"enum":            {`{"type":"string","enum":["a","b"]}`, `{"type":"string","enum":["a"]}`, SymbolsRemoved},
		"enum appears":    {`{"type":"string"}`, `{"type":"string","enum":["a"]}`, ConstraintsChanged},
		"beside a ref":    {`{"type":"object","properties":{"a":{"$ref":"#/$defs/A"}},"$defs":{"A":{"type":"string"}}}`, `{"type":"object","properties":{"a":{"$ref":"#/$defs/A","maxLength":3}},"$defs":{"A":{"type":"string"}}}`, ConstraintsChanged},
		"beside in allOf": {`{"allOf":[{"$ref":"#/$defs/A"}],"$defs":{"A":{"type":"object"}}}`, `{"allOf":[{"$ref":"#/$defs/A","minProperties":1}],"$defs":{"A":{"type":"object"}}}`, ConstraintsChanged},
	} {
		r := diffJ(t, c.older, c.newer)
		if len(r.Changes) != 1 || r.Changes[0].Kind != c.kind || len(r.General) == 0 {
			t.Errorf("%s: changes %+v, general %v", name, r.Changes, r.General)
		}
		for _, f := range r.Fields {
			if f.Old != nil && f.Old.Path == "" || f.New != nil && f.New.Path == "" {
				t.Errorf("%s: the root has a line", name)
			}
		}
	}
}
