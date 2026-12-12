package decode_test

import (
	"strings"
	"testing"

	"koncierge/internal/registry/decode"
	"koncierge/internal/registry/fake"
)

// A refusal to encode says the value that was refused, for its author; Redacted says where it is and
// what was expected, and not the value: what an approver reads of a message that is not theirs.
func TestARefusalToEncodeIsToldWithoutTheValue(t *testing.T) {
	const unionSchema = `{"type":"record","name":"U","fields":[{"name":"v","type":["null",
	  {"type":"int","logicalType":"date"},{"type":"string","logicalType":"uuid"}]}]}`
	r := fake.New()
	logical, _ := r.Add("order-value", fake.Avro, logicalSchema)
	union, _ := r.Add("u-value", fake.Avro, unionSchema)
	uuid, _ := r.Add("id-value", fake.Avro, `{"type":"record","name":"I","fields":[{"name":"id","type":{"type":"string","logicalType":"uuid"}}]}`)
	proto, _ := r.Add("p-value", fake.Protobuf, `syntax = "proto3"; package p; message M { int32 n = 1; }`)
	dec, _ := served(t, r, nil)

	cases := map[string]struct {
		id         int
		data       string
		leak, keep string
	}{
		"a date":           {logical, `{"day":"29/02/1984-s3cr3t"}`, "s3cr3t", "day: (value hidden) is not a date"},
		"a number":         {logical, `{"day":99999999999}`, "99999999999", "day: (value hidden) days do not fit an int"},
		"a uuid":           {uuid, `{"id":"card-4111-s3cr3t"}`, "s3cr3t", "id: (value hidden) is not a uuid"},
		"a union":          {union, `{"v":"pan-4111-s3cr3t"}`, "s3cr3t", "v: (value hidden) fits no branch of the union (date: "},
		"not JSON":         {logical, `{"day": s3cr3t}`, "'s'", "the data is not JSON"},
		"a protobuf field": {proto, `{"n":"s3cr3t"}`, "s3cr3t", "the data does not fit the message of the schema"},
	}
	for name, c := range cases {
		_, err := dec.Encode(bg, c.id, []byte(c.data))
		if err == nil {
			t.Errorf("%s: no error", name)
			continue
		}
		if !strings.Contains(err.Error(), c.leak) {
			t.Errorf("%s: the author does not read the value: %v", name, err)
		}
		if strings.ContainsAny(err.Error(), "\x1e\x1f") {
			t.Errorf("%s: the marks of a value are in the text: %q", name, err.Error())
		}
		hidden := decode.Redacted(err)
		if strings.Contains(hidden, c.leak) || strings.ContainsAny(hidden, "\x1e\x1f") || !strings.Contains(hidden, c.keep) {
			t.Errorf("%s: redacted %q, want it without %q and with %q", name, hidden, c.leak, c.keep)
		}
	}
}
