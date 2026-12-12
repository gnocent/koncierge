package masking

import (
	"koncierge/internal/config"
	"testing"
)

func TestCoverNameWithADot(t *testing.T) {
	p := plan(t, "t", mr("r", "all", []string{"t"}, "value.*.iban"))
	c := p.ValueCover()
	if c.HidesObject() || c.Key("a.b").HidesObject() {
		t.Fatal("an object on the way is not replaced")
	}
	if !c.Key("a.b").Key("iban").HidesScalar() || c.Key("a.b").Key("n").HidesScalar() {
		t.Fatal("iban under any name, one name with a dot")
	}
	// A path is never read as text: "a.b" is not a then b.
	q := plan(t, "t", mr("r", "all", []string{"t"}, "value.a.b"))
	if q.ValueCover().Key("a.b").HidesScalar() || !q.ValueCover().Key("a").Key("b").HidesScalar() {
		t.Fatal("a name with a dot is not a path")
	}
	in := `{"a.b":{"iban":"FR","n":1}}`
	if got, _ := maskedValue(t, p, in); got != `{"a.b":{"iban":"••••••","n":1}}` {
		t.Fatal(got)
	}
}

func TestCoverNoneDeeper(t *testing.T) {
	p := plan(t, "t", mr("r", "all", []string{"t"}, "value.a"), mr("s", "none", []string{"t"}, "value.a.b"))
	a := p.ValueCover().Key("a")
	if a.HidesObject() {
		t.Fatal("a path goes inside a: the members decide")
	}
	if a.Key("b").HidesScalar() || a.Key("b").HidesObject() {
		t.Fatal("none leaves b")
	}
	if !a.Key("c").HidesScalar() || !a.Key("c").HidesObject() {
		t.Fatal("c is under the rule of a")
	}
	if got, _ := maskedValue(t, p, `{"a":{"b":1,"c":{"d":2}},"z":3}`); got != `{"a":{"b":1,"c":"••••••"},"z":3}` {
		t.Fatal(got)
	}
	// none alone hides nothing.
	if q := plan(t, "t", mr("r", "none", []string{"t"}, "value")); q.ValueCover().HidesScalar() || q.ValueCover().HidesObject() {
		t.Fatal("none covers nothing")
	}
}

func TestCoverArrayUnderAnyMethod(t *testing.T) {
	p := New([]config.MaskRule{mr("h", "hash", []string{"t"}, "value.l")}, HashKey(hashKey)).For("t")
	if !p.ValueCover().Key("l").HidesArray() {
		t.Fatal("hash hides an array whole")
	}
	// With a path inside, the elements decide.
	q := New([]config.MaskRule{mr("h", "hash", []string{"t"}, "value.l"), mr("x", "all", []string{"t"}, "value.l.x")}, HashKey(hashKey)).For("t")
	l := q.ValueCover().Key("l")
	if l.HidesArray() || !l.Element().Key("x").HidesScalar() {
		t.Fatal("a path inside an array under hash")
	}
	// Any other method hides the array whole too: what the structure shows of a list is not told by the method.
	r := plan(t, "t", mr("a", "all", []string{"t"}, "value.l"))
	l = r.ValueCover().Key("l")
	if !l.HidesArray() || !l.Element().HidesScalar() || !l.Element().HidesObject() {
		t.Fatal("all hides the array whole")
	}
	if n := plan(t, "t", mr("n", "none", []string{"t"}, "value.l")); n.ValueCover().Key("l").HidesArray() {
		t.Fatal("none hides nothing")
	}
}

func TestCoverRuleOnAnObject(t *testing.T) {
	p := plan(t, "t", mr("r", "all", []string{"t"}, "value.o"))
	o := p.ValueCover().Key("o")
	if !o.HidesObject() || !o.HidesScalar() || !o.Key("any").HidesScalar() || !o.Key("any").Key("deeper").HidesObject() {
		t.Fatal("an object under a rule is hidden whole")
	}
	if p.ValueCover().Key("other").HidesScalar() {
		t.Fatal("other is free")
	}
	if (Cover{}).HidesScalar() || (Cover{}).Key("x").HidesObject() || (*Plan)(nil).ValueCover().HidesArray() {
		t.Fatal("no rule: nothing is covered")
	}
	if got := plan(t, "t", mr("r", "all", []string{"t"}, "key.id")).ValueCover(); got.HidesScalar() {
		t.Fatal("a rule on the key does not cover the value")
	}
}

// checkCover walks the value before and after the masking: whatever the masking
// changed must be covered, at the place it was changed.
func checkCover(t *testing.T, where string, orig, masked any, c Cover) {
	t.Helper()
	switch o := orig.(type) {
	case Object:
		if m, ok := masked.(Object); ok && len(m) == len(o) {
			for i := range o {
				checkCover(t, where+"."+o[i].Key, o[i].Value, m[i].Value, c.Key(o[i].Key))
			}
			return
		}
		if js(t, orig) != js(t, masked) && !c.HidesObject() {
			t.Errorf("%s: an object replaced by %s but not covered", where, js(t, masked))
		}
	case []any:
		if m, ok := masked.([]any); ok && len(m) == len(o) {
			for i := range o {
				checkCover(t, where+"[]", o[i], m[i], c.Element())
			}
			return
		}
		if js(t, orig) != js(t, masked) && !c.HidesArray() {
			t.Errorf("%s: an array replaced by %s but not covered", where, js(t, masked))
		}
	default:
		if js(t, orig) != js(t, masked) && !c.HidesScalar() {
			t.Errorf("%s: %s changed to %s but not covered", where, js(t, orig), js(t, masked))
		}
	}
}

func TestCoverProperty(t *testing.T) {
	docs := []string{
		`{"a.b":{"iban":"FR76","n":1,"o":{"iban":2}},"l":[{"x":"a@b.c","y":[1,"z"]},{"x":3}],"o":{"p":{"q":"k"},"r":[["s"],{"t":1}]},"e":null,"m":[[{"k":"v"}]]}`,
		`{"a":{"b":"first","c":5,"d":[1,2]},"l":["u@v.w",4,{"x":1}],"o":[],"n":{"n":{"n":{"iban":"x"}}}}`,
		`[{"l":[1]},{"o":{"x":1}}]`,
	}
	sets := [][]string{
		{"value.*.iban"}, {"value.a"}, {"value.l"}, {"value.l.x"}, {"value.o"}, {"value.o.p"}, {"value.*.*.iban"},
		{"value.m.k"}, {"value.a.b", "value.a.c"}, {"value.n.n.n.iban"}, {"value.l.y"}, {"value"}, {"value.*"},
	}
	methods := []string{"all", "email", "first-2", "last-2", "initials", "number-to-zero", "number-to-null", "hash"}
	for _, m := range methods {
		for _, fields := range sets {
			for _, extra := range []string{"", "value.o.p.q"} {
				rules := []config.MaskRule{mr("r", m, []string{"t"}, fields...)}
				if extra != "" {
					// none deeper, and a second rule of another method on a longer path.
					rules = append(rules, mr("s", "none", []string{"t"}, extra), mr("u", "all", []string{"t"}, "value.o.r"))
				}
				p := New(rules, HashKey(hashKey)).For("t")
				for _, d := range docs {
					in := tree(t, d)
					res := p.MaskValue([]byte(d), in, true)
					masked := in
					if res.Changed {
						masked = res.Value
					}
					checkCover(t, m+" "+fields[0], in, masked, p.ValueCover())
				}
			}
		}
	}
}
