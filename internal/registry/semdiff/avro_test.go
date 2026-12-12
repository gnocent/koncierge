package semdiff

import (
	"errors"
	"strings"
	"testing"
)

func rec(fields ...string) string {
	return `{"type":"record","name":"Order","namespace":"shop","fields":[` + strings.Join(fields, ",") + `]}`
}

func f(name, typ string) string { return `{"name":"` + name + `","type":` + typ + `}` }
func fd(name, typ, def string) string {
	return `{"name":"` + name + `","type":` + typ + `,"default":` + def + `}`
}

func mustDiff(t *testing.T, older, newer string) *Result {
	t.Helper()
	r, err := Diff("AVRO", older, newer)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func kinds(r *Result) string {
	var parts []string
	for _, c := range r.Changes {
		parts = append(parts, c.Kind+":"+c.Path)
	}
	return strings.Join(parts, " ")
}

// A field added with a default is read by both sides; without a default, the newer cannot read the older's data.
func TestAvroFieldAddedLevels(t *testing.T) {
	base := f("id", `"string"`)
	with := mustDiff(t, rec(base), rec(base, fd("channel", `"string"`, `"web"`)))
	if kinds(with) != "field_added:channel" || !with.Verdict.Full || with.Summary.Added != 1 || with.FieldsOld != 1 || with.FieldsNew != 2 {
		t.Errorf("%s %+v %+v", kinds(with), with.Verdict, with.Summary)
	}
	without := mustDiff(t, rec(base), rec(base, f("channel", `"string"`)))
	v := without.Verdict
	if v.Backward || !v.Forward || v.Full || len(v.Breaks) != 1 || v.Breaks[0].Why != "backward:"+WhyNoDefault || v.Breaks[0].Path != "channel" {
		t.Errorf("%+v", v)
	}
}

// A field removed: the newer ignores what the older wrote (BACKWARD holds); the older needs a default to read the newer's data.
func TestAvroFieldRemovedLevels(t *testing.T) {
	base := f("id", `"string"`)
	withDef := mustDiff(t, rec(base, fd("channel", `"string"`, `"web"`)), rec(base))
	if kinds(withDef) != "field_removed:channel" || !withDef.Verdict.Full {
		t.Errorf("%s %+v", kinds(withDef), withDef.Verdict)
	}
	noDef := mustDiff(t, rec(base, f("channel", `"string"`)), rec(base))
	if !noDef.Verdict.Backward || noDef.Verdict.Forward || noDef.Verdict.Breaks[0].Why != "forward:"+WhyNoDefault {
		t.Errorf("%+v", noDef.Verdict)
	}
}

// The promotions of the specification go one way.
func TestAvroPromotions(t *testing.T) {
	r := mustDiff(t, rec(f("n", `"int"`)), rec(f("n", `"long"`)))
	if kinds(r) != "type_changed:n" || r.Changes[0].Old != "int" || r.Changes[0].New != "long" || !r.Verdict.Backward || r.Verdict.Forward {
		t.Errorf("%s %+v", kinds(r), r.Verdict)
	}
	r = mustDiff(t, rec(f("s", `"string"`)), rec(f("s", `"bytes"`)))
	if !r.Verdict.Full {
		t.Errorf("string and bytes read each other: %+v", r.Verdict)
	}
	r = mustDiff(t, rec(f("n", `"long"`)), rec(f("n", `"string"`)))
	if r.Verdict.Backward || r.Verdict.Forward {
		t.Errorf("%+v", r.Verdict)
	}
}

func TestAvroDefaultsAndSymbols(t *testing.T) {
	r := mustDiff(t, rec(f("a", `"string"`)), rec(fd("a", `"string"`, `"x"`)))
	if kinds(r) != "default_added:a" || r.Changes[0].New != `"x"` {
		t.Error(kinds(r))
	}
	r = mustDiff(t, rec(fd("a", `"string"`, `"x"`)), rec(f("a", `"string"`)))
	if kinds(r) != "default_removed:a" {
		t.Error(kinds(r))
	}
	enum := func(syms, extra string) string {
		return rec(f("kind", `{"type":"enum","name":"Kind","symbols":[`+syms+`]`+extra+`}`))
	}
	r = mustDiff(t, enum(`"A","B"`, ""), enum(`"A","B","C"`, ""))
	if kinds(r) != "symbols_added:kind" || r.Changes[0].New != "C" || !r.Verdict.Backward || r.Verdict.Forward {
		t.Errorf("%s %+v", kinds(r), r.Verdict)
	}
	r = mustDiff(t, enum(`"A","B"`, `,"default":"A"`), enum(`"A","B","C"`, `,"default":"A"`))
	if !r.Verdict.Full {
		t.Errorf("an enumeration with a default reads symbols it does not know: %+v", r.Verdict)
	}
	r = mustDiff(t, enum(`"A","B"`, ""), enum(`"A"`, ""))
	if kinds(r) != "symbols_removed:kind" || r.Verdict.Backward || !r.Verdict.Forward {
		t.Errorf("%s %+v", kinds(r), r.Verdict)
	}
}

// A nested record is followed with its path, a union of null and a record too, and a name used again is one definition.
func TestAvroNestedPaths(t *testing.T) {
	addr := func(extra string) string {
		fs := f("street", `"string"`)
		if extra != "" {
			fs += "," + extra
		}
		return `{"type":"record","name":"Address","fields":[` + fs + `]}`
	}
	mk := func(extra string) string {
		return rec(f("home", addr(extra)), f("work", `"Address"`), f("old", `["null","Address"]`), f("all", `{"type":"array","items":"Address"}`))
	}
	r := mustDiff(t, mk(""), mk(f("zip", `"string"`)))
	if kinds(r) != "field_added:home.zip" {
		t.Errorf("a record defined once is reported once: %s", kinds(r))
	}
	if r.FieldsNew != 6 || r.FieldsOld != 5 {
		t.Errorf("fields %d %d", r.FieldsOld, r.FieldsNew)
	}
	r = mustDiff(t, rec(f("a", `{"type":"array","items":"int"}`)), rec(f("a", `{"type":"array","items":"long"}`)))
	if len(r.Changes) != 1 || r.Changes[0].Path != "a[]" || r.Changes[0].Kind != TypeChanged {
		t.Errorf("%+v", r.Changes)
	}
}

// A hyphen in a namespace: the parser of the decoder refuses it (avro: invalid name my-shop, noted on 27/11 with
// github.com/iskorotkov/avro/v2 v2.33.0), the comparison reads the JSON and analyses it, and the namespace separates two records.
func TestAvroNamespaceWithAHyphen(t *testing.T) {
	mk := func(ns string) string {
		return `{"type":"record","name":"Order","namespace":"` + ns + `","fields":[{"name":"id","type":"string"}]}`
	}
	r := mustDiff(t, mk("com.my-shop"), mk("com.my-shop"))
	if len(r.Changes) != 0 || !r.Verdict.Full {
		t.Errorf("%+v", r)
	}
	r = mustDiff(t, mk("com.my-shop"), mk("com.shop"))
	if r.Verdict.Backward || r.Verdict.Forward {
		t.Errorf("two different names read each other: %+v", r.Verdict)
	}
	if r.Verdict.Breaks[0].Why != "backward:"+WhyName {
		t.Errorf("%+v", r.Verdict.Breaks)
	}
}

func TestAvroLogicalTypeAndUnreadable(t *testing.T) {
	r := mustDiff(t, rec(f("t", `"long"`)), rec(f("t", `{"type":"long","logicalType":"timestamp-millis"}`)))
	if len(r.Changes) != 1 || r.Changes[0].New != "long (timestamp-millis)" {
		t.Errorf("%+v", r.Changes)
	}
	if _, err := Diff("AVRO", "not json", rec()); !errors.Is(err, ErrUnreadable) {
		t.Error(err)
	}
	if _, err := Diff("THRIFT", "{}", "{}"); !errors.Is(err, ErrFormat) {
		t.Error(err)
	}
}

func TestAvroSummaryNamesAreFive(t *testing.T) {
	var many []string
	for _, n := range []string{"a", "b", "c", "d", "e", "g", "h"} {
		many = append(many, f(n, `"string"`))
	}
	r := mustDiff(t, rec(), rec(many...))
	if r.Summary.Added != 7 || len(r.Summary.AddedN) != 5 || r.Summary.Fields != 7 {
		t.Errorf("%+v", r.Summary)
	}
}

func whys(v *Verdict) string {
	var out []string
	for _, b := range v.Breaks {
		out = append(out, b.Why+"@"+b.Path)
	}
	return strings.Join(out, " ")
}

// A union that gains a branch is read by the newer schema and not by the older, which does not know the branch; one that loses a
// branch is the other way round. Making a field optional is the first case: the reader must hold the branch of what was written.
func TestAvroUnionBranches(t *testing.T) {
	r := mustDiff(t, rec(f("v", `["null","string"]`)), rec(f("v", `["null","string","int"]`)))
	if !r.Verdict.Backward || r.Verdict.Forward || whys(r.Verdict) != "forward:"+WhyBranch+"@v" {
		t.Errorf("a branch added: %+v (%s)", r.Verdict, whys(r.Verdict))
	}
	r = mustDiff(t, rec(f("v", `["null","string","int"]`)), rec(f("v", `["null","string"]`)))
	if r.Verdict.Backward || !r.Verdict.Forward || whys(r.Verdict) != "backward:"+WhyBranch+"@v" {
		t.Errorf("a branch removed: %+v (%s)", r.Verdict, whys(r.Verdict))
	}
	r = mustDiff(t, rec(f("v", `"string"`)), rec(f("v", `["null","string"]`)))
	if !r.Verdict.Backward || r.Verdict.Forward {
		t.Errorf("a field made optional: the null that the older cannot read: %+v (%s)", r.Verdict, whys(r.Verdict))
	}
	// a branch of the writer is read by a branch of the reader that promotes it
	r = mustDiff(t, rec(f("n", `["null","int"]`)), rec(f("n", `["null","long"]`)))
	if !r.Verdict.Backward || r.Verdict.Forward {
		t.Errorf("a promotion inside a union: %+v (%s)", r.Verdict, whys(r.Verdict))
	}
	// no branch of the reader reads what was written
	r = mustDiff(t, rec(f("n", `"long"`)), rec(f("n", `["null","string"]`)))
	if r.Verdict.Backward || whys(r.Verdict) != "backward:"+WhyType+"@n forward:"+WhyBranch+"@n" {
		t.Errorf("a union that reads nothing of the type written: %+v (%s)", r.Verdict, whys(r.Verdict))
	}
}

// A reader reads the field of the writer under its name or under one of its aliases, and a record that it knows under another name
// by an alias. The other way round, the older schema does not know the new names.
func TestAvroAliases(t *testing.T) {
	renamed := rec(f("id", `"string"`), `{"name":"ref","type":"string","aliases":["reference"]}`)
	r := mustDiff(t, rec(f("id", `"string"`), f("reference", `"string"`)), renamed)
	if !r.Verdict.Backward || r.Verdict.Forward || whys(r.Verdict) != "forward:"+WhyNoDefault+"@reference" {
		t.Errorf("a field renamed with an alias: %+v (%s)", r.Verdict, whys(r.Verdict))
	}
	// without the alias neither reads the other: the field is a new one, with no default, and the old one a lost one
	r = mustDiff(t, rec(f("id", `"string"`), f("reference", `"string"`)), rec(f("id", `"string"`), f("ref", `"string"`)))
	if r.Verdict.Backward || r.Verdict.Forward {
		t.Errorf("a field renamed with no alias: %+v (%s)", r.Verdict, whys(r.Verdict))
	}
	// a record renamed, the newer one knowing the older name
	mk := func(name, aliases string) string {
		return `{"type":"record","name":"` + name + `","namespace":"shop",` + aliases + `"fields":[{"name":"id","type":"string"}]}`
	}
	r = mustDiff(t, mk("Order", ""), mk("Purchase", `"aliases":["Order"],`))
	if !r.Verdict.Backward || r.Verdict.Forward || whys(r.Verdict) != "forward:"+WhyName+"@(schema)" {
		t.Errorf("a record renamed with an alias: %+v (%s)", r.Verdict, whys(r.Verdict))
	}
	r = mustDiff(t, mk("Order", ""), mk("Purchase", ""))
	if r.Verdict.Backward || r.Verdict.Forward {
		t.Errorf("a record renamed with no alias: %+v", r.Verdict)
	}
	// an alias that is a full name, and a nested record
	nested := func(name, aliases string) string {
		return rec(f("buyer", `{"type":"record","name":"`+name+`",`+aliases+`"fields":[{"name":"id","type":"string"}]}`))
	}
	r = mustDiff(t, nested("Person", ""), nested("Customer", `"aliases":["shop.Person"],`))
	if !r.Verdict.Backward {
		t.Errorf("a nested record renamed with its full name as an alias: %+v (%s)", r.Verdict, whys(r.Verdict))
	}
}

// A named type that the schema uses and defines nowhere is a reference of the registry that this reading cannot follow: the verdict
// goes on without it and says so (partial). A schema that defines everything it uses is not partial.
func TestAvroAReferencedTypeDefinedElsewhereIsPartial(t *testing.T) {
	money := f("price", `"common.Money"`)
	r := mustDiff(t, rec(f("id", `"string"`), money), rec(f("id", `"string"`), money, fd("note", `"string"`, `""`)))
	if !r.Verdict.Partial || !r.Verdict.Full || kinds(r) != "field_added:note" {
		t.Errorf("%+v %s", r.Verdict, kinds(r))
	}
	r = mustDiff(t, rec(f("id", `"string"`), money), rec(f("id", `"string"`), money, f("note", `"string"`)))
	if !r.Verdict.Partial || r.Verdict.Backward || !r.Verdict.Forward {
		t.Errorf("the rest of the verdict is given all the same: %+v (%s)", r.Verdict, whys(r.Verdict))
	}
	r = mustDiff(t, rec(f("id", `"string"`)), rec(f("id", `"string"`), fd("note", `"string"`, `""`)))
	if r.Verdict.Partial {
		t.Errorf("nothing is missing: %+v", r.Verdict)
	}
	// a type defined in the other schema of the pair counts as defined where it is, and is unresolved where it is not
	def := `{"type":"record","name":"Money","namespace":"common","fields":[{"name":"units","type":"long"}]}`
	r = mustDiff(t, rec(f("id", `"string"`), f("price", def)), rec(f("id", `"string"`), money))
	if !r.Verdict.Partial {
		t.Errorf("a type defined on one side only: %+v", r.Verdict)
	}
}
