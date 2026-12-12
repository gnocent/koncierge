package decode_test

import (
	"testing"

	"koncierge/internal/registry/decode"
)

func named(t *testing.T, d *decode.Declared, path ...string) bool {
	t.Helper()
	return d.Named(path)
}

func TestDeclaredAvroNamesFieldsNotMapKeys(t *testing.T) {
	reg, ids := shop()
	dec, _ := served(t, reg, nil)
	b := must(dec.Encode(bg, ids["person"], []byte(`{"name":"A","home":{"city":"X","zip":null},"age":null,"nick":null,"tags":["a"],"scores":{"alice":12},"kind":"A","blob":"","ratio":1}`)))
	d := must(dec.Declared(bg, b))
	for _, p := range [][]string{{"name"}, {"home"}, {"home", "city"}, {"home", "zip"}, {"tags"}, {"tags", "[]"}, {"scores"}} {
		if !d.Named(p) {
			t.Errorf("%v should be named", p)
		}
	}
	for _, p := range [][]string{{"scores", "alice"}, {"scores", "alice", "x"}, {"nothing"}, {"home", "nothing"}, {"name", "x"}, {}} {
		if d.Named(p) {
			t.Errorf("%v must not be named", p)
		}
	}
	if (*decode.Declared)(nil).Named([]string{"name"}) {
		t.Error("no schema, no name")
	}
}

func TestDeclaredProtobufNamesFieldsNotMapEntries(t *testing.T) {
	reg, ids := shop()
	dec, _ := served(t, reg, nil)
	b := must(dec.Encode(bg, ids["multi"], []byte(`{"price":{"currency":"EUR","units":1},"tags":["n"],"counts":{"alice":3}}`), 1, 0))
	d := must(dec.Declared(bg, b)) // Second.Nested
	for _, p := range [][]string{{"price"}, {"price", "currency"}, {"tags"}, {"tags", "[]"}, {"counts"}} {
		if !d.Named(p) {
			t.Errorf("%v should be named", p)
		}
	}
	for _, p := range [][]string{{"counts", "alice"}, {"price", "nothing"}, {"tags", "x"}, {"title"}} {
		if d.Named(p) {
			t.Errorf("%v must not be named", p)
		}
	}
	// The message is the one of the header, not the first of the file.
	b = must(dec.Encode(bg, ids["multi"], []byte(`{"title":"T"}`), 1))
	if d = must(dec.Declared(bg, b)); !d.Named([]string{"title"}) || d.Named([]string{"a"}) {
		t.Error("Second declares title, not a")
	}
}

func TestDeclaredNothingForJSONSchemaOrUnknownBytes(t *testing.T) {
	reg, _ := shop()
	dec, _ := served(t, reg, nil)
	if _, err := dec.Declared(bg, []byte(`{"alice":12}`)); err == nil {
		t.Error("bytes without the header have no schema")
	}
}
