package clusters

import (
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/masking"
	kshape "koncierge/internal/shape"
	"koncierge/internal/source"
)

func shapeView(rules ...config.MaskRule) *maskView {
	return maskViewOf(masking.New(rules, masking.HashKey([]byte("0123456789abcdef0123456789abcdef"))).For("t"))
}

func rule(name, method string, fields ...string) config.MaskRule {
	return config.MaskRule{Name: name, Method: method, Topics: []string{"t"}, Fields: fields}
}

func formText(f kshape.Form) string {
	var out []string
	for _, x := range f.Fields {
		out = append(out, fmt.Sprintf("%s:%s", strings.Join(x.Path, "."), x.Genre))
	}
	return strings.Join(out, " ")
}

func seenValue(mv *maskView, in string) seen { return mv.onValue(seen{raw: []byte(in)}) }

// The form is the one of the tree that the caller reads, with the genres of what the masking covers.
func TestShapeOfAValueWithoutMasking(t *testing.T) {
	f, ok := formOf(seenValue(nil, `{"a":1,"b":{"c":"x","d":[1,2]},"e":null,"f":true}`), nil)
	if !ok {
		t.Fatal("no form")
	}
	if got, want := formText(f), ":object a:number b:object b.c:text b.d:list b.d.[]:number e:null f:boolean"; got != want {
		t.Errorf("form %q, want %q", got, want)
	}
	if _, ok := formOf(seenValue(nil, `plain text`), nil); ok {
		t.Error("a text that is not JSON has no form")
	}
}

// A null and a number that are masked have the same form: the genre says nothing of what they held.
func TestShapeMaskedNullAndNumberAreEqual(t *testing.T) {
	mv := shapeView(rule("r", "all", "value.secret"))
	a, _ := formOf(seenValue(mv, `{"id":1,"secret":null}`), mv)
	b, _ := formOf(seenValue(mv, `{"id":2,"secret":42}`), mv)
	c, _ := formOf(seenValue(mv, `{"id":3,"secret":"text"}`), mv)
	d, _ := formOf(seenValue(mv, `{"id":4,"secret":{"deep":[1]}}`), mv)
	want := ":object id:number secret:masked"
	for i, f := range []kshape.Form{a, b, c, d} {
		if formText(f) != want {
			t.Errorf("message %d: %q, want %q", i, formText(f), want)
		}
	}
	if !a.Equal(b) || !b.Equal(d) {
		t.Error("the masked forms are the same")
	}
	// Without the masking the same messages differ.
	x, _ := formOf(seenValue(nil, `{"id":1,"secret":null}`), nil)
	y, _ := formOf(seenValue(nil, `{"id":2,"secret":42}`), nil)
	if x.Equal(y) {
		t.Error("a null and a number differ in the clear")
	}
}

// A value that the masking hides whole has no form, and says its side is hidden.
func TestShapeWholeValueIsNotCompared(t *testing.T) {
	mv := shapeView(rule("r", "all", "value"))
	v := seenValue(mv, `{"a":1}`)
	if f, ok := formOf(v, mv); ok {
		t.Errorf("a form %q of a value hidden whole", formText(f))
	}
	if s := sidesOf(seen{}, v, nil); !s.value || s.key {
		t.Errorf("sides %+v", s)
	}
}

// A key in last-4 is neither equal nor different: the side is hidden; so is a named header.
func TestShapeKeyAndHeaderSides(t *testing.T) {
	mv := shapeView(rule("k", "last-4", "key"), rule("h", "all", "headers.token"))
	k := mv.onKey(seen{raw: []byte("client-0123456789")})
	if !k.hidden {
		t.Fatal("the key is not changed")
	}
	_, hf := mv.headersOf(headerRecord("token", "abc"))
	s := sidesOf(k, seen{raw: []byte(`{"a":1}`)}, hf)
	if !s.key || s.value || fmt.Sprint(s.headers) != "[token]" || !s.any() {
		t.Errorf("sides %+v", s)
	}
	if (maskedSides{}).any() || sidesOf(seen{raw: []byte("k")}, seen{}, nil).any() {
		t.Error("nothing is hidden")
	}
}

// A path that the masking follows but does not change leaves the form as it is (none).
func TestShapeNoneIsNotMasked(t *testing.T) {
	mv := shapeView(rule("a", "all", "value.a"), rule("n", "none", "value.a.b"))
	f, _ := formOf(seenValue(mv, `{"a":{"b":1,"c":2}}`), mv)
	if got, want := formText(f), ":object a:object a.b:number a.c:masked"; got != want {
		t.Errorf("form %q, want %q", got, want)
	}
}

func headerRecord(name, value string) source.Record {
	return source.Record{Headers: []source.Header{{Key: name, Value: []byte(value)}}}
}
