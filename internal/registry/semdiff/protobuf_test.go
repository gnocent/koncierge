package semdiff

import (
	"errors"
	"testing"
)

const protoMoney = `syntax = "proto3";
package common;
message Money { string currency = 1; int64 units = 2; int32 nanos = 3; }
`

func payment(body string) string {
	return `syntax = "proto3";
package shop.payments;
import "common/money.proto";
message Payment {
` + body + `
}
`
}

func diffP(t *testing.T, older, newer string) *Result {
	t.Helper()
	refs := Refs{"common/money.proto": protoMoney}
	r, err := DiffRefs("PROTOBUF", older, newer, refs, refs)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The payments-value of the simulator imports common/money.proto: the field is the number, and no verdict is given.
func TestProtobufFieldsByNumber(t *testing.T) {
	base := "string id = 1; string order_id = 2; common.Money amount = 3; string method = 4;"
	r := diffP(t, payment(base), payment(base+" string reference = 5;"))
	if kinds(r) != "field_added:Payment.reference" || r.Verdict != nil || r.FieldsNew != 5 || r.FieldsOld != 4 {
		t.Errorf("%s %+v", kinds(r), r)
	}
	r = diffP(t, payment(base), payment("string id = 1; string order_id = 2; common.Money amount = 3;"))
	if kinds(r) != "field_removed:Payment.method" {
		t.Error(kinds(r))
	}
	r = diffP(t, payment(base), payment("string id = 1; string order_id = 2; int64 amount = 3; string method = 4;"))
	if kinds(r) != "type_changed:Payment.amount" || r.Changes[0].Old != "common.Money" || r.Changes[0].New != "int64" {
		t.Errorf("%s %+v", kinds(r), r.Changes)
	}
	r = diffP(t, payment(base), payment("string id = 1; string order = 2; common.Money amount = 3; string method = 4;"))
	if kinds(r) != "name_changed:Payment.order" || r.Changes[0].Old != "order_id" {
		t.Errorf("%s %+v", kinds(r), r.Changes)
	}
}

// A number that held a field and now holds another of another type is told apart from a rename.
func TestProtobufNumberReusedAndRepeated(t *testing.T) {
	r := diffP(t, payment("string id = 1; int32 qty = 2;"), payment("string id = 1; string note = 2;"))
	if kinds(r) != "number_reused:Payment.note" {
		t.Errorf("%s", kinds(r))
	}
	r = diffP(t, payment("string id = 1; string tag = 2;"), payment("string id = 1; repeated string tag = 2;"))
	if kinds(r) != "type_changed:Payment.tag" || r.Changes[0].New != "repeated string" {
		t.Errorf("%s %+v", kinds(r), r.Changes)
	}
}

func TestProtobufNestedAndEnums(t *testing.T) {
	mk := func(extra, enum string) string {
		return `syntax = "proto3";
package shop;
message Order { message Item { string sku = 1; ` + extra + ` } repeated Item items = 1; Status status = 2; enum Status { NEW = 0; ` + enum + ` } map<string, int32> tags = 3; }
`
	}
	r, err := Diff("PROTOBUF", mk("", ""), mk("int32 qty = 2;", "PAID = 1;"))
	if err != nil {
		t.Fatal(err)
	}
	if kinds(r) != "field_added:Order.Item.qty symbols_added:Order.Status" || r.FieldsNew != 5 {
		t.Errorf("%s %d", kinds(r), r.FieldsNew)
	}
}

func TestProtobufUnreadable(t *testing.T) {
	if _, err := Diff("PROTOBUF", "message {", "message {"); !errors.Is(err, ErrUnreadable) {
		t.Error(err)
	}
	// an import that is not given cannot be followed: said, not guessed
	if _, err := Diff("PROTOBUF", payment("string id = 1;"), payment("string id = 1;")); !errors.Is(err, ErrUnreadable) {
		t.Error(err)
	}
}
