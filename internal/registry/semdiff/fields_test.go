package semdiff

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func paths(fields []Field) string {
	var out []string
	for _, f := range fields {
		out = append(out, f.Path)
	}
	return strings.Join(out, " ")
}

func rowsOf(rows []Row) string {
	var out []string
	for _, r := range rows {
		f := r.New
		if f == nil {
			f = r.Old
		}
		out = append(out, r.State+":"+f.Path)
	}
	return strings.Join(out, " ")
}

const address = `{"type":"record","name":"Address","fields":[{"name":"street","type":"string"},{"name":"city","type":"string"}]}`

func TestFieldsKeepTheOrderOfTheSchema(t *testing.T) {
	text := rec(f("zeta", `"string"`),
		fd("amount", `["null",{"type":"bytes","logicalType":"decimal","precision":9,"scale":2}]`, `null`),
		f("address", address),
		f("items", `{"type":"array","items":{"type":"record","name":"Item","fields":[{"name":"sku","type":"string"}]}}`),
		f("labels", `{"type":"map","values":{"type":"record","name":"Label","fields":[{"name":"value","type":"string","default":""}]}}`),
		f("billing", `"Address"`),
		f("state", `{"type":"enum","name":"State","symbols":["A"]}`))
	got, err := Fields("AVRO", text, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := "zeta amount address address.street address.city items items[].sku labels labels{}.value billing state"
	if paths(got) != want {
		t.Fatalf("%s", paths(got))
	}
	if a := got[1]; a.Kind != "decimal" || !a.Nullable || a.Default != "null" || a.Type != "null | bytes (decimal 9,2)" {
		t.Errorf("%+v", a)
	}
	if got[2].Kind != "record" || got[5].Kind != "array" || got[7].Kind != "map" || got[10].Kind != "enum" {
		t.Errorf("%+v", got)
	}
	if v := got[8]; v.Default != `""` || v.Nullable || got[0].Default != "" {
		t.Errorf("%+v", v)
	}
	if _, err := Fields("AVRO", "{", nil); err == nil {
		t.Error("an unreadable text was listed")
	}
}

func TestSequenceOfTwoVersions(t *testing.T) {
	sub := func(fields ...string) string {
		return f("address", `{"type":"record","name":"Address","fields":[`+strings.Join(fields, ",")+`]}`)
	}
	older := rec(f("id", `"string"`), sub(f("street", `"string"`)), f("gone", `"int"`), f("qty", `"int"`), fd("via", `"string"`, `"web"`))
	newer := rec(f("id", `"string"`), sub(f("street", `"string"`), f("city", `"string"`)), f("qty", `"long"`), fd("via", `"string"`, `"app"`), f("added", `"int"`))
	r := mustDiff(t, older, newer)
	want := "same:id same:address same:address.street added:address.city removed:gone changed:qty changed:via added:added"
	if rowsOf(r.Fields) != want {
		t.Fatalf("%s", rowsOf(r.Fields))
	}
	qty := r.Fields[5]
	if qty.Old.Type != "int" || qty.New.Type != "long" || len(qty.Changes) != 1 || !reflect.DeepEqual(qty.Why, []string{"forward:" + WhyType}) {
		t.Errorf("%+v", qty)
	}

	// a record used twice stays under the field that had it, though a new field of its type comes before
	r = mustDiff(t, rec(f("shipping", address)), rec(f("billing", address), f("shipping", `"Address"`)))
	if got := rowsOf(r.Fields); got != "added:billing same:shipping same:shipping.street same:shipping.city" {
		t.Errorf("%s", got)
	}
}

func TestAChangeInsideAnArrayFallsOnItsField(t *testing.T) {
	array := func(of string) string { return rec(f("items", `{"type":"array","items":"`+of+`"}`)) }
	for _, c := range []struct{ older, newer, path string }{
		{array("string"), array("int"), "items[]"},
		{array("string"), rec(f("items", `"string"`)), "items"},
	} {
		r := mustDiff(t, c.older, c.newer)
		row := r.Fields[0]
		if len(r.Fields) != 1 || row.State != Changed || row.Changes[0].Path != c.path || len(row.Why) != 2 || r.General != nil {
			t.Errorf("%s", fmt.Sprintf("%+v %v", r.Fields, r.General))
		}
	}
	r := mustDiff(t, rec(), `"string"`)
	if !reflect.DeepEqual(r.General, []string{"backward:" + WhyType, "forward:" + WhyType}) {
		t.Errorf("%v", r.General)
	}
}

func TestFieldsOfJSONAndProtobuf(t *testing.T) {
	got, err := Fields("JSON", `{"type":"object","properties":{"z":{"type":["null","string"],"format":"uuid","default":null},
	 "a2":{"type":"integer"},"a":{"type":"object","properties":{"b":{"enum":["x"]}}},
	 "items":{"type":"array","items":{"type":"object","properties":{"sku":{"type":"string"}}}}}}`, nil)
	if err != nil {
		t.Fatal(err)
	}
	if paths(got) != "a a.b a2 items items[].sku z" {
		t.Fatalf("%s", paths(got))
	}
	if z := got[5]; z.Kind != "uuid" || !z.Nullable || z.Default != "null" || got[0].Kind != "record" || got[1].Kind != "enum" || got[3].Kind != "array" {
		t.Errorf("%+v", got)
	}

	got, err = Fields("PROTOBUF", `syntax = "proto3"; package p;
message B { map<string, int32> tags = 2; repeated A list = 1; message A { string s = 1; } }`, nil)
	if err != nil {
		t.Fatal(err)
	}
	if paths(got) != "B.list B.tags B.A.s" || got[0].Kind != "array" || got[1].Kind != "map" || got[2].Kind != "string" {
		t.Errorf("%s %+v", paths(got), got)
	}
}

func TestSequenceOfJSONAndProtobuf(t *testing.T) {
	array := func(of string) string {
		return `{"type":"object","properties":{"items":{"type":"array","items":{"type":"` + of + `"}}}}`
	}
	r := diffJ(t, array("string"), array("integer"))
	if rowsOf(r.Fields) != "changed:items" || r.Fields[0].Changes[0].Path != "items[]" {
		t.Errorf("%s %+v", rowsOf(r.Fields), r.Fields)
	}

	r = diffP(t, payment("string id = 1; string order_id = 2; int32 qty = 3; string method = 4;"),
		payment("string id = 1; string order = 2; string note = 3; string method = 4;"))
	if got := rowsOf(r.Fields); got != "same:Payment.id changed:Payment.order changed:Payment.note same:Payment.method" {
		t.Fatalf("%s", got)
	}
	if r.Fields[1].Old.Path != "Payment.order_id" || r.Fields[2].Old.Path != "Payment.qty" {
		t.Errorf("%+v", r.Fields)
	}
	// two names swapped, and a name that goes to another number
	r = diffP(t, payment("string a = 1; string b = 2;"), payment("string b = 1; string a = 2;"))
	if got := rowsOf(r.Fields); got != "changed:Payment.b changed:Payment.a" {
		t.Errorf("%s", got)
	}
	r = diffP(t, payment("string a = 1; string b = 2;"), payment("string b = 1;"))
	if got := rowsOf(r.Fields); got != "changed:Payment.b removed:Payment.b" {
		t.Errorf("%s", got)
	}

	enum := func(more string) string {
		return `syntax = "proto3"; message O { Status status = 1; enum Status { NEW = 0; ` + more + ` } }`
	}
	res, err := Diff("PROTOBUF", enum(""), enum("PAID = 1;"))
	if err != nil {
		t.Fatal(err)
	}
	if rowsOf(res.Fields) != "changed:O.status" || res.Fields[0].Changes[0].Kind != SymbolsAdded {
		t.Errorf("%s %+v", rowsOf(res.Fields), res.Fields)
	}
}
