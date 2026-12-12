package decode_test

import (
	"strings"
	"testing"

	"koncierge/internal/registry/fake"
)

const logicalSchema = `{"type":"record","name":"Order","fields":[
 {"name":"day","type":{"type":"int","logicalType":"date"}},
 {"name":"at_ms","type":{"type":"int","logicalType":"time-millis"}},
 {"name":"at_us","type":{"type":"long","logicalType":"time-micros"}},
 {"name":"ts_ms","type":{"type":"long","logicalType":"timestamp-millis"}},
 {"name":"ts_us","type":{"type":"long","logicalType":"timestamp-micros"}},
 {"name":"local","type":{"type":"long","logicalType":"local-timestamp-millis"}},
 {"name":"price","type":{"type":"bytes","logicalType":"decimal","precision":10,"scale":2}},
 {"name":"fx","type":{"type":"fixed","name":"Fx","size":4,"logicalType":"decimal","precision":8,"scale":3}},
 {"name":"id","type":{"type":"string","logicalType":"uuid"}}]}`

// The value of every logical type is written from the form that its reading gives, and
// from the plainer forms; the reading of what was written is the same.
func TestLogicalTypesGoThereAndBack(t *testing.T) {
	r := fake.New()
	id, _ := r.Add("order-value", fake.Avro, logicalSchema)
	dec, _ := served(t, r, nil)

	const read = `{
  "day": "2026-11-13T00:00:00Z",
  "at_ms": "13h4m5.123s",
  "at_us": "13h4m5.123456s",
  "ts_ms": "2026-11-13T10:20:30.123Z",
  "ts_us": "2026-11-13T10:20:30.123456Z",
  "local": 1794565230123,
  "price": "12.50",
  "fx": "-0.001",
  "id": "123e4567-e89b-12d3-a456-426614174000"
}`
	forms := map[string]string{
		"the reading": `{"day":"2026-11-13T00:00:00Z","at_ms":"13h4m5.123s","at_us":"13h4m5.123456s","ts_ms":"2026-11-13T10:20:30.123Z","ts_us":"2026-11-13T10:20:30.123456Z","local":1794565230123,"price":"12.50","fx":"-0.001","id":"123e4567-e89b-12d3-a456-426614174000"}`,
		"plain":       `{"day":"2026-11-13","at_ms":"13:04:05.123","at_us":"13:04:05.123456","ts_ms":"2026-11-13T12:20:30.123+02:00","ts_us":"2026-11-13T10:20:30.123456Z","local":"2026-11-13T10:20:30.123","price":12.5,"fx":-0.001,"id":"123E4567-e89b-12d3-a456-426614174000"}`,
		"numbers":     `{"day":20770,"at_ms":47045123,"at_us":47045123456,"ts_ms":1794565230123,"ts_us":1794565230123456,"local":1794565230123,"price":"12.5","fx":"-0.00100","id":"123e4567-e89b-12d3-a456-426614174000"}`,
	}
	for name, in := range forms {
		got := must(dec.Decode(bg, must(dec.Encode(bg, id, []byte(in))), "order-value"))
		want := read
		if name == "plain" {
			want = strings.Replace(want, "123e4567", "123E4567", 1) // a uuid is kept as it is typed
		}
		if got.Text != want {
			t.Errorf("%s:\n got %s\nwant %s", name, got.Text, want)
		}
		// What is read goes back in as it is, and reads the same.
		again := must(dec.Decode(bg, must(dec.Encode(bg, id, []byte(got.Text))), "order-value"))
		if again.Text != got.Text {
			t.Errorf("%s, the reading sent back:\n got %s\nwant %s", name, again.Text, got.Text)
		}
	}
}

func TestAnUnionOfNullAndALogicalTypeSaysWhyTheBranchRefuses(t *testing.T) {
	r := fake.New()
	id, _ := r.Add("c-value", fake.Avro, `{"type":"record","name":"C","fields":[
 {"name":"customer","type":{"type":"record","name":"Cu","fields":[
   {"name":"birth","type":["null",{"type":"int","logicalType":"date"}]},
   {"name":"balance","type":["null",{"type":"bytes","logicalType":"decimal","precision":5,"scale":2}]},
   {"name":"tags","type":{"type":"array","items":{"type":"record","name":"Tag","fields":[{"name":"n","type":"int"}]}}}]}}]}`)
	dec, _ := served(t, r, nil)

	// The null branch, and the branch that takes the value.
	got := must(dec.Decode(bg, must(dec.Encode(bg, id, []byte(`{"customer":{"birth":null,"balance":"1.5","tags":[]}}`))), ""))
	if !strings.Contains(got.Text, `"birth": null`) || !strings.Contains(got.Text, `"balance": "1.50"`) {
		t.Errorf("got %s", got.Text)
	}
	cases := map[string]string{
		`{"customer":{"birth":"13/11/2026","balance":null,"tags":[]}}`:          `customer.birth: "13/11/2026" is not a date`,
		`{"customer":{"birth":null,"balance":"1.234","tags":[]}}`:               `customer.balance: "1.234" has more digits after the point than the scale of 2`,
		`{"customer":{"birth":null,"balance":"12345.67","tags":[]}}`:            `customer.balance: "12345.67" has 7 digits`,
		`{"customer":{"birth":null,"balance":null,"tags":[{"n":1},{"n":"x"}]}}`: `customer.tags[1].n: "x" is not a whole number`,
		`{"customer":{"birth":null,"balance":null}}`:                            `customer.tags: missing`,
		`{"customer":{"birth":null,"balance":null,"tags":[],"brith":1}}`:        `customer.brith: not a field of the schema`,
		`{"customer":{"birth":null,"balance":null,"tags":[{"n":5000000000}]}}`:  `customer.tags[0].n: 5000000000 does not fit an int`,
		`{"customer":3}`: `customer: 3 is not an object`,
		`{"customer":`:   `the data is not JSON`,
		`{} {}`:          `the data is not JSON`,
	}
	for in, want := range cases {
		_, err := dec.Encode(bg, id, []byte(in))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error %v, want one with %q", in, err, want)
		}
	}
}

func TestAStringPrefersTheLogicalBranchOfAnUnion(t *testing.T) {
	r := fake.New()
	id, _ := r.Add("u-value", fake.Avro, `{"type":"record","name":"U","fields":[
 {"name":"when","type":["string",{"type":"int","logicalType":"date"}]},
 {"name":"n","type":["int","string"]}]}`)
	dec, _ := served(t, r, nil)
	got := must(dec.Decode(bg, must(dec.Encode(bg, id, []byte(`{"when":"2026-11-13","n":"x"}`))), ""))
	// The date branch took the string: it reads as a date, and not as the text typed.
	if !strings.Contains(got.Text, `"when": "2026-11-13T00:00:00Z"`) || !strings.Contains(got.Text, `"n": "x"`) {
		t.Errorf("got %s", got.Text)
	}
	got = must(dec.Decode(bg, must(dec.Encode(bg, id, []byte(`{"when":"tomorrow","n":3}`))), ""))
	if !strings.Contains(got.Text, `"when": "tomorrow"`) || !strings.Contains(got.Text, `"n": 3`) {
		t.Errorf("got %s", got.Text)
	}
	_, err := dec.Encode(bg, id, []byte(`{"when":"tomorrow","n":true}`))
	if err == nil || !strings.Contains(err.Error(), "n: true fits no branch of the union (int: ") {
		t.Errorf("error: %v", err)
	}
}

func TestTheValuesOfLogicalTypesThatDoNotFitAreRefused(t *testing.T) {
	r := fake.New()
	id, _ := r.Add("order-value", fake.Avro, logicalSchema)
	dec, _ := served(t, r, nil)
	ok := map[string]string{
		"day": `"2026-11-13"`, "at_ms": `"13:04:05"`, "at_us": `"13:04:05"`, "ts_ms": `"2026-11-13T10:00:00Z"`,
		"ts_us": `"2026-11-13T10:00:00Z"`, "local": `"2026-11-13T10:00:00"`, "price": `"1"`, "fx": `"1"`,
		"id": `"123e4567-e89b-12d3-a456-426614174000"`,
	}
	order := []string{"day", "at_ms", "at_us", "ts_ms", "ts_us", "local", "price", "fx", "id"}
	build := func(field, value string) []byte {
		var parts []string
		for _, k := range order {
			v := ok[k]
			if k == field {
				v = value
			}
			parts = append(parts, `"`+k+`":`+v)
		}
		return []byte("{" + strings.Join(parts, ",") + "}")
	}
	if _, err := dec.Encode(bg, id, build("day", ok["day"])); err != nil {
		t.Fatalf("the base value is refused: %v", err)
	}
	cases := []struct{ field, value, want string }{
		{"day", `"2026-11-13T10:00:00Z"`, "has a time of day"},
		{"day", `true`, "is not a date"},
		{"at_ms", `"13:04:05.1234"`, "finer than a millisecond"},
		{"at_ms", `"24:00:00"`, "is not a time of day"},
		{"at_ms", `"26h"`, "under 24 hours"},
		{"at_ms", `86400000`, "is not a time of day"},
		{"at_ms", `"-1h"`, "is not a time of day"},
		{"at_us", `"13:04:05.1234567"`, "finer than a microsecond"},
		{"ts_ms", `"2026-11-13T10:00:00.0005Z"`, "finer than a millisecond"},
		{"ts_ms", `"yesterday"`, "is not a timestamp"},
		{"ts_ms", `1.5`, "is not a timestamp"},
		{"local", `"2026-11-13T10:00:00+02:00"`, "has a zone"},
		{"price", `"1.005"`, "more digits after the point than the scale of 2"},
		{"price", `"1e400"`, "has 403 digits"},
		{"price", `"abc"`, "is not a decimal"},
		{"price", `"1/3"`, "is not a decimal"},
		{"price", `true`, "is not a decimal"},
		{"fx", `"100000"`, "has 9 digits with the scale of 3, the precision is 8"},
		{"id", `"not-a-uuid"`, "is not a uuid"},
		{"id", `5`, "is not a uuid"},
	}
	for _, c := range cases {
		_, err := dec.Encode(bg, id, build(c.field, c.value))
		if err == nil || !strings.HasPrefix(err.Error(), c.field+": ") || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s = %s: error %v, want %s: ... %s", c.field, c.value, err, c.field, c.want)
		}
	}
}

func TestADecimalOfEveryLengthGoesThereAndBack(t *testing.T) {
	r := fake.New()
	id, _ := r.Add("d-value", fake.Avro, `{"type":"record","name":"D","fields":[
 {"name":"a","type":{"type":"bytes","logicalType":"decimal","precision":30,"scale":0}},
 {"name":"b","type":{"type":"fixed","name":"F8","size":8,"logicalType":"decimal","precision":18,"scale":4}}]}`)
	dec, _ := served(t, r, nil)
	for _, a := range []string{"0", "1", "-1", "127", "128", "-128", "-129", "255", "256", "32767", "-32768", "-32769", "123456789012345678901234567890", "-123456789012345678901234567890"} {
		in := `{"a":"` + a + `","b":"-12.3400"}`
		got := must(dec.Decode(bg, must(dec.Encode(bg, id, []byte(in))), ""))
		if !strings.Contains(got.Text, `"a": "`+a+`"`) || !strings.Contains(got.Text, `"b": "-12.3400"`) {
			t.Errorf("%s: read %s", a, got.Text)
		}
	}
}

func TestAProtobufFileListsItsMessagesByQualifiedName(t *testing.T) {
	r := fake.New()
	id, _ := r.Add("p-value", fake.Protobuf, `syntax = "proto3";
package shop;
message Order { string id = 1; message Line { int32 n = 1; } map<string,int32> tags = 2; }
message Refund { string id = 1; }`)
	aid, _ := r.Add("a-value", fake.Avro, `"string"`)
	dec, _ := served(t, r, nil)
	got := must(dec.Messages(bg, id))
	if strings.Join(got, ",") != "shop.Order,shop.Order.Line,shop.Refund" {
		t.Errorf("messages: %v", got)
	}
	if got := must(dec.Messages(bg, aid)); len(got) != 0 {
		t.Errorf("an Avro schema has no messages: %v", got)
	}
	for name, want := range map[string]string{"": `"id": "x"`, "shop.Refund": `"id": "r"`, "shop.Order.Line": `"n": 3`} {
		js := `{"id":"x"}`
		if name == "shop.Refund" {
			js = `{"id":"r"}`
		} else if name == "shop.Order.Line" {
			js = `{"n":3}`
		}
		back := must(dec.Decode(bg, must(dec.EncodeMessage(bg, id, []byte(js), name)), ""))
		if !strings.Contains(back.Text, want) {
			t.Errorf("message %q reads %s", name, back.Text)
		}
	}
	if _, err := dec.EncodeMessage(bg, id, []byte(`{}`), "shop.Nothing"); err == nil || !strings.Contains(err.Error(), "no message named shop.Nothing") {
		t.Errorf("an unknown message: %v", err)
	}
	if _, err := dec.EncodeMessage(bg, aid, []byte(`"x"`), "shop.Order"); err == nil || !strings.Contains(err.Error(), "Protobuf") {
		t.Errorf("a message for an Avro schema: %v", err)
	}
}
