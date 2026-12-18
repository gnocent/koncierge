package masking

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/config"
)

// plan builds the plan of a topic from rules.
func plan(t testing.TB, topic string, rules ...config.MaskRule) *Plan {
	t.Helper()
	return New(rules).For(topic)
}

func mr(name, method string, topics []string, fields ...string) config.MaskRule {
	return config.MaskRule{Name: name, Topics: topics, Fields: fields, Method: method, Category: "pii"}
}

func tree(t testing.TB, s string) any {
	t.Helper()
	v, ok := ParseJSON([]byte(s))
	if !ok {
		t.Fatalf("not JSON: %s", s)
	}
	return v
}

func js(t testing.TB, v any) string {
	t.Helper()
	b, err := Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// maskedValue masks the JSON text as a decoded value and gives the JSON of the
// result.
func maskedValue(t testing.TB, p *Plan, in string) (string, Result) {
	t.Helper()
	res := p.MaskValue([]byte(in), tree(t, in), true)
	if !res.Changed {
		return in, res
	}
	return js(t, res.Value), res
}

func TestMethods(t *testing.T) {
	cases := []struct {
		method string
		in     string // JSON of the field
		want   string
	}{
		{"all", `"Jean Dupont"`, `"••••••"`},
		{"all", `42`, `"••••••"`},
		{"all", `{"a":1}`, `"••••••"`},
		{"email", `"jean.dupont@example.com"`, `"j•••@example.com"`},
		{"email", `"not an email"`, `"••••••"`},
		{"email", `"@example.com"`, `"••••••"`},
		{"email", `12`, `"••••••"`},
		{"first-2", `"abcdef"`, `"ab••••"`},
		{"first-2", `"ab"`, `"••••••"`},
		{"first-4", `"éàüö-12"`, `"éàüö•••"`},
		{"last-4", `"4111111111111111"`, `"••••••••••••1111"`},
		{"last-4", `4111111111111111`, `"••••••••••••1111"`},
		{"last-1", `"abc"`, `"••c"`},
		{"last-3", `"abc"`, `"••••••"`},
		{"first-1", `true`, `"t•••"`},
		{"initials", `"Jean Dupont"`, `"J. D."`},
		{"initials", `"  jean-pierre   de la Fontaine "`, `"j. d. l. F."`},
		{"initials", `""`, `"••••••"`},
		{"initials", `7`, `"••••••"`},
		{"number-to-zero", `1234.5`, `0`},
		{"number-to-negative-one", `1234`, `-1`},
		{"number-to-null", `99`, `null`},
		{"number-to-zero", `"123"`, `"0"`},
		{"number-to-zero", `"-12.50"`, `"0"`},
		{"number-to-negative-one", `"9223372036854775807"`, `"-1"`},
		{"number-to-null", `"42"`, `null`},
		{"number-to-zero", `"12a"`, `"••••••"`},
		{"number-to-zero", `"1e5"`, `"••••••"`},
		{"number-to-zero", `""`, `"••••••"`},
		{"number-to-zero", `"."`, `"••••••"`},
		{"number-to-zero", `"1."`, `"••••••"`},
		{"number-to-null", `true`, `"••••••"`},
	}
	for _, c := range cases {
		t.Run(c.method+" "+c.in, func(t *testing.T) {
			p := plan(t, "t", mr("r", c.method, []string{"t"}, "value.f"))
			got, res := maskedValue(t, p, `{"f":`+c.in+`,"other":1}`)
			want := `{"f":` + c.want + `,"other":1}`
			if got != want {
				t.Fatalf("got %s, want %s", got, want)
			}
			if !res.Changed || res.Count != 1 || len(res.Fields) != 1 || res.Fields[0].Path != "value.f" {
				t.Fatalf("result: %+v", res)
			}
		})
	}
}

func TestNone(t *testing.T) {
	p := plan(t, "t", mr("watch", "none", []string{"t"}, "value.f"))
	got, res := maskedValue(t, p, `{"f":"secret"}`)
	if got != `{"f":"secret"}` || res.Changed {
		t.Fatalf("none changes nothing: %s %+v", got, res)
	}
	if res.Count != 1 || len(res.Fields) != 1 || res.Fields[0].Method != "none" || res.Fields[0].Rule != "watch" {
		t.Fatalf("none is followed: %+v", res)
	}
}

func TestNullFieldNotCounted(t *testing.T) {
	p := plan(t, "t", mr("r", "all", []string{"t"}, "value.f", "value.g"))
	got, res := maskedValue(t, p, `{"f":null}`)
	if got != `{"f":null}` || res.Changed || res.Count != 0 {
		t.Fatalf("a null or absent field has nothing to hide: %s %+v", got, res)
	}
}

func TestTopicResolution(t *testing.T) {
	rules := []config.MaskRule{
		mr("wide", "all", []string{"*"}, "value.f"),
		mr("pattern", "first-1", []string{"orders.*"}, "value.f"),
		mr("longer", "last-1", []string{"orders.eu.*"}, "value.f"),
		mr("exact", "email", []string{"orders.eu.fr"}, "value.f"),
		mr("twin", "last-2", []string{"orders.eu.*"}, "value.f"), // same length as "longer": the YAML order decides
	}
	m := New(rules)
	cases := []struct{ topic, rule string }{
		{"payments", "wide"},
		{"orders.us", "pattern"},
		{"orders.eu.de", "longer"},
		{"orders.eu.fr", "exact"},
	}
	for _, c := range cases {
		p := m.For(c.topic)
		got := p.Rules()
		if len(got) != 1 || got[0].Rule != c.rule || got[0].Field != "value.f" {
			t.Errorf("%s: got %+v, want the rule %s", c.topic, got, c.rule)
		}
		// The rule that wins is the one that masks.
		_, res := maskedValue(t, p, `{"f":"x@y.z"}`)
		if len(res.Fields) != 1 || res.Fields[0].Rule != c.rule {
			t.Errorf("%s: masked by %+v", c.topic, res.Fields)
		}
	}
	if got := m.For("orders.eu.de").Rules(); got[0].Pattern != "orders.eu.*" || got[0].Method != "last-1" || got[0].Category != "pii" {
		t.Errorf("applied: %+v", got)
	}
}

func TestTopicResolutionPerField(t *testing.T) {
	m := New([]config.MaskRule{
		mr("a", "all", []string{"*"}, "value.x", "key"),
		mr("b", "first-1", []string{"t"}, "value.x"),
	})
	got := m.For("t").Rules()
	if len(got) != 2 || got[0].Rule != "b" && got[1].Rule != "b" {
		t.Fatalf("%+v", got)
	}
	byField := map[string]string{}
	for _, a := range got {
		byField[a.Field] = a.Rule
	}
	if byField["value.x"] != "b" || byField["key"] != "a" {
		t.Fatalf("each field has its own winner: %+v", byField)
	}
}

func TestYAMLOrderTie(t *testing.T) {
	m := New([]config.MaskRule{
		mr("first", "all", []string{"a*"}, "value"),
		mr("second", "none", []string{"a*"}, "value"),
	})
	if got := m.For("abc").Rules(); len(got) != 1 || got[0].Rule != "first" {
		t.Fatalf("%+v", got)
	}
}

func TestGlob(t *testing.T) {
	cases := []struct {
		pat, s string
		want   bool
	}{
		{"*", "", true}, {"*", "abc", true}, {"a*", "abc", true}, {"a*", "bac", false},
		{"*c", "abc", true}, {"a*c", "abbbc", true}, {"a*c", "ac", true}, {"a*c", "acd", false},
		{"a*b*c", "aXbYc", true}, {"a*b*c", "aXcYb", false}, {"**a", "a", true}, {"a.b", "a.b", true},
		{"orders.*.eu", "orders.x.y.eu", true}, {"orders.*.eu", "orders.eu", false},
	}
	for _, c := range cases {
		if got := globMatch(c.pat, c.s); got != c.want {
			t.Errorf("globMatch(%q, %q) = %v", c.pat, c.s, got)
		}
	}
}

func TestNoEffectOnOtherTopic(t *testing.T) {
	m := New([]config.MaskRule{mr("r", "all", []string{"orders"}, "key", "value", "headers.h")})
	p := m.For("payments")
	if !p.Empty() || len(p.Rules()) != 0 {
		t.Fatalf("plan: %+v", p)
	}
	in := `{"a":"b"}`
	if res := p.MaskValue([]byte(in), tree(t, in), true); res.Changed || res.Count != 0 {
		t.Fatalf("value: %+v", res)
	}
	if res := p.MaskKey([]byte("k"), nil, false); res.Changed || res.Count != 0 {
		t.Fatalf("key: %+v", res)
	}
	if out, _, hit := p.MaskHeader("h", []byte("v")); hit || string(out) != "v" {
		t.Fatalf("header hit")
	}
	var nilMasker *Masker
	if nilMasker.For("orders") != nil || New(nil).For("orders") != nil {
		t.Fatal("no rule, no plan")
	}
}

func TestNestedPathsAndWildcard(t *testing.T) {
	in := `{"customer":{"email":"a@b.c","name":"Jean Dupont","phone":"0102030405"},"other":{"email":"x@y.z"},"n":1}`
	t.Run("path", func(t *testing.T) {
		p := plan(t, "t", mr("r", "email", []string{"t"}, "value.customer.email"))
		got, res := maskedValue(t, p, in)
		want := `{"customer":{"email":"a•••@b.c","name":"Jean Dupont","phone":"0102030405"},"other":{"email":"x@y.z"},"n":1}`
		if got != want || res.Fields[0].Path != "value.customer.email" {
			t.Fatalf("%s\n%+v", got, res)
		}
	})
	t.Run("wildcard segment", func(t *testing.T) {
		p := plan(t, "t", mr("r", "all", []string{"t"}, "value.*.email"))
		got, res := maskedValue(t, p, in)
		want := `{"customer":{"email":"••••••","name":"Jean Dupont","phone":"0102030405"},"other":{"email":"••••••"},"n":1}`
		if got != want || res.Count != 2 || len(res.Fields) != 2 {
			t.Fatalf("%s\n%+v", got, res)
		}
	})
	t.Run("wildcard at the end", func(t *testing.T) {
		p := plan(t, "t", mr("r", "all", []string{"t"}, "value.customer.*"))
		got, _ := maskedValue(t, p, in)
		want := `{"customer":{"email":"••••••","name":"••••••","phone":"••••••"},"other":{"email":"x@y.z"},"n":1}`
		if got != want {
			t.Fatal(got)
		}
	})
	t.Run("a path that does not exist", func(t *testing.T) {
		p := plan(t, "t", mr("r", "all", []string{"t"}, "value.customer.email.deeper", "value.nothing.here"))
		got, res := maskedValue(t, p, in)
		if got != in || res.Changed || res.Count != 0 {
			t.Fatalf("%s %+v", got, res)
		}
	})
	t.Run("a container under the path", func(t *testing.T) {
		p := plan(t, "t", mr("r", "first-1", []string{"t"}, "value.customer"))
		got, _ := maskedValue(t, p, in)
		want := `{"customer":"••••••","other":{"email":"x@y.z"},"n":1}`
		if got != want {
			t.Fatal(got)
		}
	})
	t.Run("the whole value", func(t *testing.T) {
		p := plan(t, "t", mr("r", "all", []string{"t"}, "value"))
		res := p.MaskValue([]byte(in), tree(t, in), true)
		if !res.Changed || res.Value != Mark {
			t.Fatalf("%+v", res)
		}
	})
}

func TestArrays(t *testing.T) {
	in := `{"items":[{"card":"4111111111111111","qty":1},{"card":"5500000000000004","qty":2}],"tags":["a@b.c","d@e.f"],"matrix":[[{"k":"v"}],[{"k":"w"}]]}`
	p := plan(t, "t", mr("r", "last-4", []string{"t"}, "value.items.card"),
		mr("s", "email", []string{"t"}, "value.tags"),
		mr("m", "all", []string{"t"}, "value.matrix.k"))
	got, res := maskedValue(t, p, in)
	want := `{"items":[{"card":"••••••••••••1111","qty":1},{"card":"••••••••••••0004","qty":2}],"tags":["a•••@b.c","d•••@e.f"],"matrix":[[{"k":"••••••"}],[{"k":"••••••"}]]}`
	if got != want {
		t.Fatalf("%s", got)
	}
	// An array adds no index to the path; the count says how many values.
	counts := map[string]int{}
	for _, f := range res.Fields {
		counts[f.Path] = f.Count
	}
	if counts["value.items.card"] != 2 || counts["value.tags"] != 2 || counts["value.matrix.k"] != 2 || res.Count != 6 {
		t.Fatalf("%+v", res)
	}
	// An array at the root.
	p = plan(t, "t", mr("r", "all", []string{"t"}, "value.id"))
	got, _ = maskedValue(t, p, `[{"id":1},{"id":2},3]`)
	if got != `[{"id":"••••••"},{"id":"••••••"},3]` {
		t.Fatal(got)
	}
}

func TestLongestPathWins(t *testing.T) {
	in := `{"a":{"b":"jean@x.y","c":"keep me"},"d":"other"}`
	t.Run("short covers the rest, long wins for its field", func(t *testing.T) {
		p := plan(t, "t", mr("short", "all", []string{"t"}, "value.a"),
			mr("long", "email", []string{"t"}, "value.a.b"))
		got, res := maskedValue(t, p, in)
		want := `{"a":{"b":"j•••@x.y","c":"••••••"},"d":"other"}`
		if got != want {
			t.Fatal(got)
		}
		byPath := map[string]string{}
		for _, f := range res.Fields {
			byPath[f.Path] = f.Rule
		}
		if byPath["value.a.b"] != "long" || byPath["value.a.c"] != "short" || len(byPath) != 2 {
			t.Fatalf("%+v", res.Fields)
		}
	})
	t.Run("root rule and a path", func(t *testing.T) {
		p := plan(t, "t", mr("whole", "all", []string{"t"}, "value"),
			mr("one", "none", []string{"t"}, "value.d"))
		got, _ := maskedValue(t, p, in)
		if got != `{"a":"••••••","d":"other"}` {
			t.Fatal(got)
		}
	})
	t.Run("named segment over wildcard", func(t *testing.T) {
		p := plan(t, "t", mr("star", "all", []string{"t"}, "value.a.*"),
			mr("named", "none", []string{"t"}, "value.a.b"))
		got, _ := maskedValue(t, p, in)
		if got != `{"a":{"b":"jean@x.y","c":"••••••"},"d":"other"}` {
			t.Fatal(got)
		}
	})
	t.Run("wildcard and a deeper named path", func(t *testing.T) {
		p := plan(t, "t", mr("star", "all", []string{"t"}, "value.*"),
			mr("deep", "email", []string{"t"}, "value.a.b"))
		got, _ := maskedValue(t, p, in)
		if got != `{"a":{"b":"j•••@x.y","c":"••••••"},"d":"••••••"}` {
			t.Fatal(got)
		}
	})
}

func TestUndecodable(t *testing.T) {
	sub := plan(t, "t", mr("r", "email", []string{"t"}, "value.x"))
	res := sub.MaskValue([]byte("plain text"), nil, false)
	if !res.Changed || res.Value != Mark || res.Reason != ReasonUndecodable || res.Count != 1 ||
		res.Fields[0].Path != "value" || res.Fields[0].Method != "all" || res.Fields[0].Rule != "r" {
		t.Fatalf("%+v", res)
	}
	res = sub.MaskValue([]byte{0xff, 0xfe, 0x00}, nil, false)
	if !res.Changed || res.Value != Mark || res.Reason != ReasonUndecodable {
		t.Fatalf("binary: %+v", res)
	}
	// A tombstone has nothing to hide.
	if res = sub.MaskValue(nil, nil, false); res.Changed || res.Count != 0 {
		t.Fatalf("tombstone: %+v", res)
	}
	// A rule that only follows does not hide what it cannot reach.
	watch := plan(t, "t", mr("r", "none", []string{"t"}, "value.x"))
	if res = watch.MaskValue([]byte("plain"), nil, false); res.Changed || res.Count != 1 {
		t.Fatalf("none: %+v", res)
	}
	// A rule on the whole value reads plain text as a string.
	whole := plan(t, "t", mr("r", "first-2", []string{"t"}, "value"))
	res = whole.MaskValue([]byte("secret"), nil, false)
	if !res.Changed || res.Value != "se••••" || res.Reason != "" {
		t.Fatalf("text: %+v", res)
	}
	res = whole.MaskValue([]byte{0xff, 0xfe, 0x00}, nil, false)
	if !res.Changed || res.Value != Mark || res.Reason != ReasonUndecodable {
		t.Fatalf("binary under a rule on the whole value: %+v", res)
	}
	// With a rule on the whole value and one inside, the one inside hides all.
	both := plan(t, "t", mr("r", "first-2", []string{"t"}, "value"), mr("s", "last-1", []string{"t"}, "value.x"))
	res = both.MaskValue([]byte("secret"), nil, false)
	if res.Value != Mark || res.Fields[0].Rule != "s" {
		t.Fatalf("%+v", res)
	}
}

func TestKey(t *testing.T) {
	p := plan(t, "t", mr("r", "last-4", []string{"t"}, "key"))
	res := p.MaskKey([]byte("customer-12345678"), nil, false)
	if !res.Changed || res.Value != "•••••••••••••5678" || res.Fields[0].Path != "key" {
		t.Fatalf("%+v", res)
	}
	// A decoded key, a record: all of it is hidden, a scalar is masked by the method.
	res = p.MaskKey([]byte("{}"), tree(t, `{"id":1}`), true)
	if !res.Changed || res.Value != Mark {
		t.Fatalf("%+v", res)
	}
	res = p.MaskKey([]byte(`"abcdefgh"`), tree(t, `"abcdefgh"`), true)
	if res.Value != "••••efgh" {
		t.Fatalf("%+v", res)
	}
	if res = p.MaskKey(nil, nil, false); res.Changed {
		t.Fatalf("null key: %+v", res)
	}
	// A rule on the value alone leaves the key.
	v := plan(t, "t", mr("r", "all", []string{"t"}, "value"))
	if res = v.MaskKey([]byte("k"), nil, false); res.Changed || res.Count != 0 {
		t.Fatalf("%+v", res)
	}
}

func TestHeader(t *testing.T) {
	p := plan(t, "t", mr("r", "first-2", []string{"t"}, "headers.token"), mr("w", "none", []string{"t"}, "headers.trace"))
	orig := []byte("abcdef")
	out, f, hit := p.MaskHeader("token", orig)
	if !hit || string(out) != "ab••••" || f.Path != "headers.token" || f.Rule != "r" || f.Method != "first-2" || f.Category != "pii" || f.Count != 1 {
		t.Fatalf("%s %+v %v", out, f, hit)
	}
	if string(orig) != "abcdef" {
		t.Fatal("the header was modified in place")
	}
	if out, f, hit = p.MaskHeader("trace", []byte("t-1")); !hit || string(out) != "t-1" || f.Method != "none" {
		t.Fatalf("%s %+v %v", out, f, hit)
	}
	if out, _, hit = p.MaskHeader("other", []byte("v")); hit || string(out) != "v" {
		t.Fatal("other header")
	}
	// Binary: hidden whole.
	if out, _, hit = p.MaskHeader("token", []byte{0xff, 0xfe}); !hit || string(out) != Mark {
		t.Fatalf("binary: %q", out)
	}
	// Header names do not take the dots as a path.
	d := plan(t, "t", mr("r", "all", []string{"t"}, "headers.x.y"))
	if _, _, hit = d.MaskHeader("x.y", []byte("v")); !hit {
		t.Fatal("dotted header name")
	}
}

func TestNoMutation(t *testing.T) {
	in := `{"customer":{"email":"a@b.c","tags":["x@y.z"]},"items":[{"card":"4111111111111111"}],"keep":{"deep":[1,2]}}`
	shared := tree(t, in)
	before := js(t, shared)
	p := plan(t, "t", mr("a", "email", []string{"t"}, "value.customer.email", "value.customer.tags"),
		mr("b", "last-4", []string{"t"}, "value.items.card"))
	res := p.MaskValue([]byte(in), shared, true)
	if !res.Changed {
		t.Fatal("not masked")
	}
	if js(t, shared) != before {
		t.Fatalf("the input tree was modified:\n%s\n%s", before, js(t, shared))
	}
	// What is not touched is shared, not copied.
	out := res.Value.(Object)
	if !reflect.DeepEqual(out[2], shared.(Object)[2]) {
		t.Fatal("untouched part differs")
	}
	if &out[2].Value.(Object)[0] != &shared.(Object)[2].Value.(Object)[0] {
		t.Fatal("untouched part is copied, not shared")
	}
	// The masked tree is a different one from the input.
	if strings.Contains(js(t, res.Value), "4111111111111111") {
		t.Fatal("not masked")
	}
}

func TestJSONNumbersAndGoNumbers(t *testing.T) {
	p := plan(t, "t", mr("r", "last-2", []string{"t"}, "value.n"))
	for _, n := range []any{json.Number("12345"), float64(12345), 12345, int64(12345), uint32(12345), float32(12345)} {
		res := p.MaskValue(nil, map[string]any{"n": n}, true)
		if got := res.Value.(map[string]any)["n"]; got != "•••45" {
			t.Errorf("%T: %v", n, got)
		}
	}
	z := plan(t, "t", mr("r", "number-to-zero", []string{"t"}, "value.n"))
	for _, n := range []any{json.Number("1.5"), 1.5, 2, int64(3), uint8(4)} {
		res := z.MaskValue(nil, map[string]any{"n": n}, true)
		if got := res.Value.(map[string]any)["n"]; got != float64(0) {
			t.Errorf("%T: %v", n, got)
		}
	}
}

func TestParseJSON(t *testing.T) {
	if v, ok := ParseJSON([]byte(` {"a":12345678901234567890} `)); !ok || js(t, v) != `{"a":12345678901234567890}` {
		t.Fatalf("%v %v", v, ok)
	}
	// Round trip: the order of the keys, the numbers as written, the escapes.
	for _, in := range []string{
		`{"z":1,"a":{"y":[1,2.50,-3e2,{"b":null,"a":true}],"x":false},"m":[]}`,
		`{"s":"a\"b\\c\n\t<>&é\u0001","e":{}}`,
		`[9007199254740993,18446744073709551615,0.1000000000000000055511151231257827]`,
		`"plain"`, `12`, `null`, `[]`,
	} {
		v, ok := ParseJSON([]byte(in))
		if !ok {
			t.Fatalf("%s: not parsed", in)
		}
		if got := js(t, v); got != in {
			t.Errorf("round trip:\n got %s\nwant %s", got, in)
		}
	}
	if out, err := MarshalIndent(tree(t, `{"a":[1,{"b":2}]}`)); err != nil || string(out) != "{\n  \"a\": [\n    1,\n    {\n      \"b\": 2\n    }\n  ]\n}" {
		t.Fatalf("%s %v", out, err)
	}
	for _, bad := range []string{``, `{"a":`, `{} {}`, `plain`} {
		if _, ok := ParseJSON([]byte(bad)); ok {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestOrderAndBigIntegersKept(t *testing.T) {
	in := `{"z":1,"id":9007199254740993,"card":"4111111111111111","a":{"big":18446744073709551615,"n":7}}`
	p := plan(t, "t", mr("r", "last-4", []string{"t"}, "value.card"), mr("s", "last-3", []string{"t"}, "value.a.big"))
	got, _ := maskedValue(t, p, in)
	want := `{"z":1,"id":9007199254740993,"card":"••••••••••••1111","a":{"big":"•••••••••••••••••615","n":7}}`
	if got != want {
		t.Fatalf("%s", got)
	}
}

func TestWhole(t *testing.T) {
	p := plan(t, "t", mr("r", "all", []string{"t"}, "value"))
	if res := p.MaskValue([]byte("x"), nil, false); !res.Whole || !res.Changed {
		t.Fatalf("%+v", res)
	}
	if res := p.MaskValue(nil, tree(t, `{"a":1}`), true); !res.Whole || res.Value != Mark {
		t.Fatalf("%+v", res)
	}
	sub := plan(t, "t", mr("r", "all", []string{"t"}, "value.a"))
	if res := sub.MaskValue(nil, tree(t, `{"a":1}`), true); res.Whole || !res.Changed {
		t.Fatalf("a part is not whole: %+v", res)
	}
	if res := sub.MaskValue([]byte("not json"), nil, false); !res.Whole || res.Reason != ReasonUndecodable {
		t.Fatalf("%+v", res)
	}
}

// A value hidden whole says which fields the rules aim at, so that a reader is
// told what the rule was after (and none that only follows).
func TestUndecodableTargets(t *testing.T) {
	p := plan(t, "t", mr("mail", "email", []string{"t"}, "value.customer.email"),
		mr("watch", "none", []string{"t"}, "value.watched"),
		mr("card", "last-4", []string{"t"}, "value.payment.card"))
	res := p.MaskValue([]byte("plain text"), nil, false)
	want := []Target{{Path: "value.customer.email", Rule: "mail"}, {Path: "value.payment.card", Rule: "card"}}
	if len(res.Fields) != 1 || !slices.Equal(res.Fields[0].Targets, want) {
		t.Fatalf("%+v", res.Fields)
	}
	whole := plan(t, "t", mr("w", "first-2", []string{"t"}, "value"))
	res = whole.MaskValue([]byte{0xff, 0xfe, 0x00}, nil, false)
	if want := []Target{{Path: "value", Rule: "w"}}; !slices.Equal(res.Fields[0].Targets, want) {
		t.Fatalf("%+v", res.Fields)
	}
	// What is decoded names no target: the fields are listed as they are.
	res = p.MaskValue(nil, tree(t, `{"customer":{"email":"a@b.c"}}`), true)
	if res.Fields[0].Targets != nil {
		t.Fatalf("%+v", res.Fields)
	}
}

func TestHandMadeMaps(t *testing.T) {
	p := plan(t, "t", mr("r", "all", []string{"t"}, "value.b", "value.a"))
	in := map[string]any{"b": "x", "a": "y", "c": "z"}
	res := p.MaskValue(nil, in, true)
	out := res.Value.(map[string]any)
	if out["a"] != Mark || out["b"] != Mark || out["c"] != "z" || in["a"] != "y" {
		t.Fatalf("%v %v", out, in)
	}
	if res.Fields[0].Path != "value.a" || res.Fields[1].Path != "value.b" {
		t.Fatalf("the report does not depend on the map: %+v", res.Fields)
	}
}

// A masked tree that nests deep (20 KB of JSON nested to 10,000 levels) weighs about 200 MB once
// indented: past 32 levels it is written compact, as the page of messages shows such a JSON.
func TestMarshalIndentOfATreeNestedToTheLimitStaysSmall(t *testing.T) {
	deepJSON := strings.Repeat("[", 10_000) + strings.Repeat("]", 10_000)
	out, err := MarshalIndent(tree(t, deepJSON))
	if err != nil || string(out) != deepJSON {
		t.Errorf("%v, %d bytes", err, len(out))
	}
}

// Header names are kept and looked up in lower case.
func TestHeaderNameCase(t *testing.T) {
	p := plan(t, "t", mr("r", "all", []string{"t"}, "headers.token"), mr("u", "all", []string{"t"}, "headers.X-Trace"))
	if out, _, hit := p.MaskHeader("TOKEN", []byte("abc")); !hit || string(out) != Mark {
		t.Fatalf("TOKEN not masked by headers.token: %q %v", out, hit)
	}
	if out, _, hit := p.MaskHeader("x-trace", []byte("abc")); !hit || string(out) != Mark {
		t.Fatalf("x-trace not masked by headers.X-Trace: %q %v", out, hit)
	}
}

// A header is found whatever its case, and the field is named as the message has it (the page reads
// headers.<name> as it is in the message); two rules that name the header in two cases are one key, and the
// priority (the topic by name, then the longest pattern) is kept.
func TestHeaderNamesHaveNoCaseAndTheFieldKeepsTheNameOfTheMessage(t *testing.T) {
	m := New([]config.MaskRule{
		mr("wide", "all", []string{"*"}, "headers.Token"),
		mr("exact", "email", []string{"orders"}, "headers.token"),
	})
	p := m.For("orders")
	out, f, hit := p.MaskHeader("X-Token", []byte("v"))
	if hit {
		t.Fatalf("another header: %q %+v", out, f)
	}
	_, f, hit = p.MaskHeader("TOKEN", []byte("abc@x.org"))
	if !hit || f.Path != "headers.TOKEN" || f.Rule != "exact" {
		t.Errorf("TOKEN: %+v %v", f, hit)
	}
	_, f, hit = p.MaskHeader("Token", []byte("abc@x.org"))
	if !hit || f.Path != "headers.Token" || f.Rule != "exact" {
		t.Errorf("Token: %+v %v", f, hit)
	}
	if n := len(p.Rules()); n != 1 {
		t.Errorf("%d rules for one header: %+v", n, p.Rules())
	}
	// The topic that has only the wide rule.
	if _, f, hit := m.For("other").MaskHeader("token", []byte("v")); !hit || f.Rule != "wide" {
		t.Errorf("other: %+v %v", f, hit)
	}
}
