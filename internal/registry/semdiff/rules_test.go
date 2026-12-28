package semdiff

import (
	"slices"
	"testing"
)

// Named types match on their unqualified name (Schema Resolution).
func TestAvroNamesAreReadWithoutNamespace(t *testing.T) {
	mk := func(ns, syms string) string {
		return `{"type":"record","name":"Order","namespace":"` + ns + `","fields":[{"name":"s","type":{"type":"enum","name":"S","symbols":[` + syms + `]}}]}`
	}
	r := mustDiff(t, mk("com.shop", `"A"`), mk("com.shop.v2", `"A","B"`))
	if !r.Verdict.Backward || !slices.ContainsFunc(r.Changes, func(c Change) bool { return c.Kind == SymbolsAdded }) {
		t.Errorf("%+v %+v", r.Verdict, r.Changes)
	}
}

// A line that holds a cause is a changed one.
func TestAvroAFixedOfAnotherSizeIsAChange(t *testing.T) {
	mk := func(n string) string { return rec(f("h", `{"type":"fixed","name":"H","size":`+n+`}`)) }
	r := mustDiff(t, mk("16"), mk("32"))
	if r.Summary.Changed != 1 || r.Changes[0].Old != "fixed(16)" || r.Changes[0].New != "fixed(32)" || r.Fields[0].State != Changed {
		t.Errorf("%+v %+v", r.Changes, r.Fields)
	}
}

// The registry takes such a change; the values written are misread all the same.
func TestAvroAChangedLogicalTypeIsAReadingRisk(t *testing.T) {
	dec := func(scale string) string {
		return rec(f("amount", `["null",{"type":"bytes","logicalType":"decimal","precision":10,"scale":`+scale+`}]`))
	}
	r := mustDiff(t, dec("2"), dec("4"))
	want := Problem{Path: "amount", Why: "read:" + WhyLogical}
	if !r.Verdict.Full || !slices.Equal(r.Verdict.Risks, []Problem{want}) || !slices.Contains(r.Fields[0].Why, want.Why) {
		t.Errorf("%+v %+v", r.Verdict, r.Fields)
	}
	if r = mustDiff(t, dec("2"), dec("2")); len(r.Verdict.Risks) != 0 {
		t.Errorf("%+v", r.Verdict.Risks)
	}
}

func TestAChangedDefaultIsAChange(t *testing.T) {
	r := mustDiff(t, rec(fd("a", `"int"`, "1")), rec(fd("a", `"int"`, "2")))
	if r.Summary.Changed != 1 || r.Changes[0].Kind != DefaultChanged {
		t.Errorf("avro %+v", r.Changes)
	}
	j := diffJ(t, `{"properties":{"a":{"type":"integer","default":1}}}`, `{"properties":{"a":{"type":"integer","default":2}}}`)
	if j.Summary.Changed != 1 || j.Changes[0].Kind != DefaultChanged {
		t.Errorf("json %+v", j.Changes)
	}
}
