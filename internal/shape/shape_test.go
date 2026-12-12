package shape

import (
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/masking"
)

func tree(t testing.TB, s string) any {
	t.Helper()
	v, ok := masking.ParseJSON([]byte(s))
	if !ok {
		t.Fatalf("not JSON: %s", s)
	}
	return v
}

// show writes a form as "path:genre" lines, in order.
func show(f Form) string {
	var out []string
	for _, x := range f.Fields {
		out = append(out, strings.Join(x.Path, "/")+":"+x.Genre.String())
	}
	s := strings.Join(out, " ")
	if f.Cut {
		s += " CUT"
	}
	return s
}

// fake is a cover by paths: what is in hide is replaced whole, of any kind.
type fake struct {
	path string
	hide map[string]bool
}

func (f fake) Key(name string) Cover { return fake{f.path + "/" + name, f.hide} }
func (f fake) Element() Cover        { return fake{f.path + "/[]", f.hide} }
func (f fake) HidesScalar() bool     { return f.hide[f.path] }
func (f fake) HidesObject() bool     { return f.hide[f.path] }
func (f fake) HidesArray() bool      { return f.hide[f.path] }

func TestGenresAndLists(t *testing.T) {
	in := `{"b":1,"a":"x","c":true,"d":null,"e":{"f":1.5},"g":[1,"x",{"h":2}],"i":[],"j":{}}`
	got := show(Of(tree(t, in), nil))
	want := ":object a:text b:number c:boolean d:null e:object e/f:number g:list g/[]:text g/[]:number g/[]:object g/[]/h:number i:list j:object"
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestEqualityIgnoresOrderAndLength(t *testing.T) {
	a := Of(tree(t, `{"x":1,"y":[1]}`), nil)
	b := Of(tree(t, `{"y":[7,8,9],"x":42}`), nil)
	if !a.Equal(b) {
		t.Fatalf("%s != %s", show(a), show(b))
	}
	c := Of(tree(t, `{"x":"1","y":[1]}`), nil)
	if a.Equal(c) {
		t.Fatal("number and text must differ")
	}
	d := Of(tree(t, `{"x":1,"y":["a"]}`), nil)
	if a.Equal(d) {
		t.Fatal("elements of another genre must differ")
	}
}

func TestMaskedIsTheSameWhateverItHolds(t *testing.T) {
	c := fake{hide: map[string]bool{"/iban": true, "/tags": true}}
	var forms []Form
	for _, in := range []string{
		`{"iban":null,"n":1}`, `{"iban":12,"n":1}`, `{"iban":"FR76","n":1}`,
		`{"iban":{"a":{"b":1}},"n":1}`, `{"iban":[1,2],"n":1}`, `{"iban":true,"n":1,"tags":[{"z":1}]}`,
	} {
		forms = append(forms, Of(tree(t, in), c))
	}
	for i := 1; i < 5; i++ {
		if !forms[0].Equal(forms[i]) {
			t.Fatalf("form %d: %s, want %s", i, show(forms[i]), show(forms[0]))
		}
	}
	if got, want := show(forms[0]), ":object iban:masked n:number"; got != want {
		t.Fatalf("got %s want %s", got, want)
	}
	if got, want := show(forms[5]), ":object iban:masked n:number tags:masked"; got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestCoverFollowsElements(t *testing.T) {
	c := fake{hide: map[string]bool{"/l/[]/s": true}}
	got := show(Of(tree(t, `{"l":[{"s":1,"k":2},{"s":"x"}]}`), c))
	want := ":object l:list l/[]:object l/[]/k:number l/[]/s:masked"
	if got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestCutByFieldsNeverEqual(t *testing.T) {
	var s strings.Builder
	s.WriteString("{")
	for i := 0; i < MaxFields+1; i++ {
		if i > 0 {
			s.WriteString(",")
		}
		fmt.Fprintf(&s, `"f%03d":1`, i)
	}
	s.WriteString("}")
	f := Of(tree(t, s.String()), nil)
	if !f.Cut || len(f.Fields) != MaxFields {
		t.Fatalf("cut=%v fields=%d", f.Cut, len(f.Fields))
	}
	if f.Equal(f) {
		t.Fatal("a cut form must not equal itself")
	}
	// Exactly MaxFields (the root and 199 members) is whole.
	g := Of(tree(t, strings.NewReplacer(`,"f200":1`, "", `,"f199":1`, "").Replace(s.String())), nil)
	if g.Cut || len(g.Fields) != MaxFields {
		t.Fatalf("cut=%v fields=%d", g.Cut, len(g.Fields))
	}
}

func TestCutByDepth(t *testing.T) {
	nest := func(n int) string {
		return strings.Repeat(`{"a":`, n) + "1" + strings.Repeat("}", n)
	}
	// The root is level 0: 32 nested objects hold their leaf at level 32.
	if f := Of(tree(t, nest(MaxDepth)), nil); f.Cut {
		t.Fatalf("depth %d must be whole", MaxDepth)
	}
	f := Of(tree(t, nest(MaxDepth+1)), nil)
	if !f.Cut || f.Equal(f) {
		t.Fatalf("depth %d must be cut", MaxDepth+1)
	}
}

func TestHandMadeMapAndUnknownType(t *testing.T) {
	got := show(Of(map[string]any{"b": 1, "a": "x", "c": struct{}{}}, nil))
	if want := ":object a:text b:number c:masked"; got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}
