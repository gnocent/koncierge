package semdiff

import (
	"slices"
	"strings"
	"testing"
)

// What a part of allOf says of a property is said of it: a change there is not "no change".
func TestJSONAllOfPartsAreRead(t *testing.T) {
	wrap := func(a string) string {
		return `{"type":"object","properties":{"a":` + a + `},"$defs":{"s":{"type":"string","enum":["x","y"]}}}`
	}
	for _, c := range []struct{ older, newer, want string }{
		{`{"allOf":[{"type":"string"}]}`, `{"type":"integer"}`, "type_changed:a"},
		{`{"allOf":[{"allOf":[{"type":"string"}]}]}`, `{"allOf":[{"allOf":[{"type":"integer"}]}]}`, "type_changed:a"},
		{`{"allOf":[{"$ref":"#/$defs/s"}],"default":"x"}`, `{"type":"string","enum":["x"],"default":"x"}`, "symbols_removed:a"},
		{`{"type":"array","allOf":[{"items":{"type":"string"}}]}`, `{"type":"array","allOf":[{"items":{"type":"integer"}}]}`, "type_changed:a[]"},
		{`{"type":"string","allOf":[{"type":"string"}]}`, `{"type":"string","allOf":[{"type":"integer"}]}`, "constraints_changed:a"},
	} {
		if r := diffJ(t, wrap(c.older), wrap(c.newer)); kinds(r) != c.want {
			t.Errorf("%s -> %s: %q, want %q", c.older, c.newer, kinds(r), c.want)
		}
	}
}

// An enumeration put on a free property narrows it: it is not a widening by new symbols.
func TestJSONEnumAppearsOrIsLifted(t *testing.T) {
	free := `{"type":"object","properties":{"a":{"type":"string"}}}`
	listed := `{"type":"object","properties":{"a":{"type":"string","enum":["A","B"]}}}`
	for _, r := range []*Result{diffJ(t, free, listed), diffJ(t, listed, free)} {
		if kinds(r) != "constraints_changed:a" || r.Changes[0].New != "enum" || !slices.Contains(r.General, "read:"+WhyConstraints) {
			t.Errorf("%s %+v %v", kinds(r), r.Changes, r.General)
		}
	}
}

// What the wire and the generated code depend on is compared, or said not to be.
func TestProtobufWireChangesAreSaid(t *testing.T) {
	p2 := func(body string) string {
		return "syntax = \"proto2\";\npackage s;\nmessage M { " + body + " }\n"
	}
	diff := func(older, newer string, oldRefs, newRefs Refs) string {
		r, err := DiffRefs("PROTOBUF", older, newer, oldRefs, newRefs)
		if err != nil {
			t.Fatal(err)
		}
		var said []string
		for _, c := range r.Changes {
			said = append(said, c.Kind+":"+c.Path+":"+c.New)
		}
		if r.Summary.Changed == 0 {
			said = append(said, "unsummed")
		}
		return strings.Join(said, " ")
	}
	enum := func(n string) string { return p2("enum E { NEW = 0; PAID = " + n + "; } optional E e = 1;") }
	for _, c := range []struct{ older, newer, want string }{
		{enum("1"), enum("2"), "constraints_changed:M.E:number PAID = 1 -> 2"},
		{p2("optional int32 a = 1;"), p2("required int32 a = 1;"), "required_added:M.a:"},
		{p2("optional int32 a = 1;"), p2("oneof o { int32 a = 1; }"), "constraints_changed:M.a:oneof"},
	} {
		if got := diff(c.older, c.newer, nil, nil); got != c.want {
			t.Errorf("%q, want %q", got, c.want)
		}
	}
	main := "syntax = \"proto3\";\nimport \"m.proto\";\nmessage P { common.Money amount = 1; }\n"
	money := func(units string) Refs {
		return Refs{"m.proto": "syntax = \"proto3\";\npackage common;\nmessage Money { " + units + " units = 1; }\n"}
	}
	r, err := DiffRefs("PROTOBUF", main, main, money("int64"), money("string"))
	if err != nil {
		t.Fatal(err)
	}
	if kinds(r) != "type_changed:common.Money.units" || len(r.Fields) != 1 || r.Fields[0].State != Changed || r.Summary.Changed != 1 {
		t.Errorf("%s %+v %+v", kinds(r), r.Fields, r.Summary)
	}
}

// One count for a version, that of the lines: an array of strings is one field, an added record counts with its fields.
func TestCountsAreThoseOfTheLines(t *testing.T) {
	r := diffJ(t, `{"properties":{"id":{"type":"string"}}}`, `{"properties":{"id":{"type":"string"},"tags":{"type":"array","items":{"type":"string"}}}}`)
	if r.FieldsNew != 2 || r.Summary.Fields != 2 || r.Summary.Added != 1 {
		t.Errorf("%d %+v", r.FieldsNew, r.Summary)
	}
	added := rec(f("id", `"string"`), f("who", `{"type":"record","name":"Who","fields":[{"name":"a","type":"string"},{"name":"b","type":"string"},{"name":"c","type":"string"}]}`))
	a := mustDiff(t, rec(f("id", `"string"`)), added)
	if a.FieldsOld != 1 || a.FieldsNew != 5 || a.Summary.Added != 4 {
		t.Errorf("%d %d %+v", a.FieldsOld, a.FieldsNew, a.Summary)
	}
}
