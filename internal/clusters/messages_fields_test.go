package clusters

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"koncierge/internal/source"
)

// A message says its size (the whole record, decompressed), whether its key or its value is null, the identifier of the
// schema of its value, and where its value stops being JSON. A masked value gives no identifier and no faulty character.
func TestMessageFields(t *testing.T) {
	m := newMaskRig(t)
	ctx := context.Background()
	produce := func(topic string, rec source.Record) int64 {
		t.Helper()
		_, off, err := m.sim.Produce(ctx, topic, rec)
		if err != nil {
			t.Fatal(err)
		}
		return off
	}
	big := produce("audit-log", source.Record{Key: []byte("k"), Value: []byte(`{"id":"X1"}`), Headers: []source.Header{{Key: "h", Value: []byte("vv")}}})
	nulls := produce("audit-log", source.Record{})
	bad := produce("audit-log", source.Record{Key: []byte("kb"), Value: []byte(`{"id": oops`)})
	lines := produce("audit-log", source.Record{Key: []byte("kl"), Value: []byte("{\n  \"a\": 1,\n}")})
	short := produce("audit-log", source.Record{Key: []byte("ks"), Value: []byte(`{"a": [1, 2`)})
	wide := produce("audit-log", source.Record{Key: []byte("kw"), Value: []byte("{\"é\": é}")})
	text := produce("audit-log", source.Record{Key: []byte("kt"), Value: []byte("plain text")})
	avro := produce("orders", source.Record{Key: []byte("ka"), Value: m.encode("orders", `{"id":"X1","customer":{"email":"a@b.c","name":"Dupont"}}`)})

	one := func(p *person, topic string, off int64) messageOut { return m.one(p, topic, off) }

	if g := one(m.carol, "audit-log", big); g.Size != 1+11+1+2 || g.KeyNull || g.ValueNull || g.SchemaID != nil || g.InvalidJSON != nil {
		t.Errorf("a whole message: %+v", g)
	}
	if g := one(m.carol, "audit-log", nulls); g.Size != 0 || !g.KeyNull || !g.ValueNull {
		t.Errorf("a tombstone with no key: %+v", g)
	}
	if g := one(m.carol, "audit-log", text); g.InvalidJSON != nil || g.KeyNull || g.ValueNull {
		t.Errorf("a text is no faulty JSON: %+v", g)
	}

	fault := func(p *person, off int64) jsonFault {
		t.Helper()
		g := one(p, "audit-log", off)
		if g.InvalidJSON == nil {
			t.Fatalf("offset %d: no fault: %+v", off, g)
		}
		return *g.InvalidJSON
	}
	for _, tc := range []struct {
		name string
		off  int64
		want jsonFault
	}{
		{"a word that is no value", bad, jsonFault{Line: 1, Column: 8, Char: "o"}},
		{"a comma too many, on the third line", lines, jsonFault{Line: 3, Column: 1, Char: "}"}},
		{"an end too soon", short, jsonFault{Line: 1, Column: 12}},
		{"a column in characters, not in bytes", wide, jsonFault{Line: 1, Column: 7, Char: "é"}},
	} {
		if got := fault(m.carol, tc.off); got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
	}
	// Masked: where it is wrong, not what is there.
	for _, tc := range []struct {
		off  int64
		want jsonFault
	}{{bad, jsonFault{Line: 1, Column: 8}}, {lines, jsonFault{Line: 3, Column: 1}}, {wide, jsonFault{Line: 1, Column: 7}}} {
		if got := fault(m.alice, tc.off); got != tc.want {
			t.Errorf("masked, offset %d: %+v, want %+v", tc.off, got, tc.want)
		}
	}

	// The identifier of the schema.
	a := one(m.carol, "orders", avro)
	if a.SchemaID == nil || *a.SchemaID <= 0 || a.Size != 2+len(m.encode("orders", `{"id":"X1","customer":{"email":"a@b.c","name":"Dupont"}}`)) {
		t.Errorf("avro, in the clear: %+v", a)
	}
	// Masked (a rule aims at the email of the value): no identifier.
	if g := one(m.alice, "orders", avro); g.SchemaID != nil {
		t.Errorf("avro, masked: schema_id %d", *g.SchemaID)
	}
	raw, _ := json.Marshal(one(m.alice, "orders", avro))
	if jsonHas(raw, "schema_id") {
		t.Errorf("a masked value carries the identifier of its schema: %s", raw)
	}
	// Nor the schema it was decoded with (subject, version, identifier): the mark « ancien schéma » has nothing to stand on. The one in the clear has it.
	if g := one(m.alice, "orders", avro); g.Value.Schema != nil || len(g.Masked) == 0 {
		t.Errorf("avro, masked field by field: schema %+v, masked %d", g.Value.Schema, len(g.Masked))
	}
	var shape struct {
		Value map[string]json.RawMessage `json:"value"`
	}
	_ = json.Unmarshal(raw, &shape)
	if _, ok := shape.Value["schema"]; ok {
		t.Errorf("a masked value carries its schema: %s", raw)
	}
	if g := one(m.carol, "orders", avro); g.Value.Schema == nil || g.Value.Schema.ID != *a.SchemaID {
		t.Errorf("avro, in the clear: no schema, %+v", g.Value.Schema)
	}
}

func jsonHas(raw []byte, key string) bool {
	var m map[string]json.RawMessage
	_ = json.Unmarshal(raw, &m)
	_, ok := m[key]
	return ok
}

// A bare reading is an allowlist: the offset, the partition, the date, the key and the value reduced to its size, its format and its
// cut. Nothing else, not even a field added later (the size of the message, its schema, its metadata).
func TestBareHasOnlyTheseFields(t *testing.T) {
	full := messageOut{
		Partition: 1, Offset: 2, Timestamp: 3, Key: shownValue{Text: "k", Size: 1, Format: "text"},
		Value:   shownValue{Text: "v", Format: "json", Size: 7, Truncated: true, Schema: &shownSchema{ID: 4}, Undecoded: "u", Reason: "r"},
		Headers: map[string]string{"h": "v"}, Size: 9, KeyNull: true, ValueNull: true, SchemaID: new(int), InvalidJSON: &jsonFault{Line: 1, Column: 1, Char: "x"},
		Meta: &metaOut{Compression: "zstd"}, Masked: []maskedOut{{Path: "p"}}, Cells: map[string]cellOut{"a": {}}, cellOrder: []string{"a"}, Raw: &rawOut{},
	}
	got := bareOf([]messageOut{full})[0]
	want := messageOut{
		Partition: 1, Offset: 2, Timestamp: 3, Key: full.Key,
		Value: shownValue{Format: "json", Size: 7, Truncated: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("bare:\n got  %+v\n want %+v", got, want)
	}
	b, _ := json.Marshal(got)
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(b, &fields)
	var names []string
	for k := range fields {
		names = append(names, k)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"key", "offset", "partition", "timestamp", "value"}) {
		t.Errorf("the fields of a bare message: %v", names)
	}
	var v map[string]json.RawMessage
	_ = json.Unmarshal(fields["value"], &v)
	var vnames []string
	for k := range v {
		vnames = append(vnames, k)
	}
	slices.Sort(vnames)
	if !slices.Equal(vnames, []string{"format", "size", "text", "truncated"}) {
		t.Errorf("the fields of a bare value: %v", vnames)
	}
}
