package masking

import (
	"regexp"
	"testing"

	"koncierge/internal/config"
)

var (
	hashKey   = []byte("0123456789abcdef0123456789abcdef")
	fprint    = regexp.MustCompile(`^h:[0-9a-f]{16}$`)
	hashRules = []config.MaskRule{mr("h", "hash", []string{"a", "b"}, "value.v", "key", "headers.h")}
)

func hashed(t *testing.T, topic, in string, key []byte) string {
	t.Helper()
	p := New(hashRules, HashKey(key)).For(topic)
	out, res := maskedValue(t, p, in)
	if !res.Changed {
		t.Fatalf("not masked: %s", in)
	}
	return out
}

// The same value gives the same fingerprint, in two topics and in two maskers made from the same key (a restart); another key
// gives another one.
func TestHashIsStable(t *testing.T) {
	in := `{"v":"jean.dupont@exemple.fr","w":1}`
	a := hashed(t, "a", in, hashKey)
	if want := hashed(t, "b", in, hashKey); a != want {
		t.Errorf("topic b: %s, topic a: %s", want, a)
	}
	if !regexp.MustCompile(`^\{"v":"h:[0-9a-f]{16}","w":1\}$`).MatchString(a) {
		t.Errorf("shape: %s", a)
	}
	if other := hashed(t, "a", in, []byte("fedcba9876543210fedcba9876543210")); other == a {
		t.Errorf("another key gave the same fingerprint: %s", a)
	}
	if other := hashed(t, "a", `{"v":"jean.dupont@exemple.org"}`, hashKey); other == a {
		t.Errorf("another value gave the same fingerprint")
	}
	// A fixed value: HMAC-SHA256 of the text, so that a change of the computation is noticed.
	if got, want := hashed(t, "a", `{"v":"abc"}`, hashKey), `{"v":"h:a60c859a6827c5ea"}`; got != want {
		t.Errorf("fixed: %s, want %s", got, want)
	}
}

// A number or a bool is hashed on its JSON text and the result is a string; a map and an array are hidden whole, null stays.
func TestHashKinds(t *testing.T) {
	p := New(hashRules, HashKey(hashKey)).For("a")
	fp := func(in string) string {
		out, _ := maskedValue(t, p, in)
		return out
	}
	str := func(in string) string { // the hash of a JSON string "12" is that of the number 12
		return fp(`{"v":` + in + `}`)
	}
	if n, s := str(`12`), str(`"12"`); n != s || !fprint.MatchString(trim(n)) {
		t.Errorf("number %s, string %s", n, s)
	}
	if b, s := str(`true`), str(`"true"`); b != s {
		t.Errorf("bool %s, string %s", b, s)
	}
	if a, b := str(`12.5`), str(`12.50`); a == b {
		t.Errorf("12.5 and 12.50 are different texts")
	}
	if got := str(`[ "a", "b" ]`); got != `{"v":"••••••"}` {
		t.Errorf("array: %s", got)
	}
	if got := str(`{"x":"a"}`); got != `{"v":"••••••"}` {
		t.Errorf("object: %s", got)
	}
	if got := str(`null`); got != `{"v":null}` {
		t.Errorf("null: %s", got)
	}
	res := p.MaskValue(nil, tree(t, `{"v":null}`), true)
	if res.Changed || res.Count != 0 {
		t.Errorf("null counted: %+v", res)
	}
}

func trim(s string) string { return s[len(`{"v":"`) : len(s)-len(`"}`)] }

// An array under a rule on a longer path is crossed as before, and the rule hash hides an array it covers whole.
func TestHashArrayOfObjects(t *testing.T) {
	p := New([]config.MaskRule{mr("h", "hash", []string{"a"}, "value.items.id", "value.tags")}, HashKey(hashKey)).For("a")
	out, res := maskedValue(t, p, `{"items":[{"id":"x"},{"id":"y"}],"tags":["p","q"]}`)
	want := regexp.MustCompile(`^\{"items":\[\{"id":"h:[0-9a-f]{16}"\},\{"id":"h:[0-9a-f]{16}"\}\],"tags":"••••••"\}$`)
	if !want.MatchString(out) || res.Count != 3 {
		t.Errorf("%s %+v", out, res)
	}
}

// A key of the message and a header are hashed on their bytes, text or not.
func TestHashKeyAndHeader(t *testing.T) {
	p := New(hashRules, HashKey(hashKey)).For("a")
	res := p.MaskKey([]byte("customer-1"), nil, false)
	if !res.Changed || !fprint.MatchString(res.Value.(string)) {
		t.Fatalf("key: %+v", res)
	}
	if again := New(hashRules, HashKey(hashKey)).For("b").MaskKey([]byte("customer-1"), nil, false); again.Value != res.Value {
		t.Errorf("key in another topic: %v, %v", again.Value, res.Value)
	}
	bin := p.MaskKey([]byte{0xff, 0xfe, 0x01}, nil, false)
	if !bin.Changed || !fprint.MatchString(bin.Value.(string)) || bin.Reason != "" {
		t.Errorf("binary key: %+v", bin)
	}
	out, f, hit := p.MaskHeader("h", []byte("trace-9"))
	if !hit || !fprint.MatchString(string(out)) || f.Method != "hash" {
		t.Errorf("header: %q %+v", out, f)
	}
	out2, _, _ := p.MaskHeader("h", []byte{0xff, 0xfe})
	if !fprint.MatchString(string(out2)) {
		t.Errorf("binary header: %q", out2)
	}
}

// Without a key nothing gives a fingerprint: everything the rule aims at is hidden as by all.
func TestHashWithoutKeyHidesAll(t *testing.T) {
	p := New(hashRules).For("a")
	if out, _ := maskedValue(t, p, `{"v":"abc"}`); out != `{"v":"••••••"}` {
		t.Errorf("value: %s", out)
	}
	if res := p.MaskKey([]byte{0xff}, nil, false); res.Value != Mark {
		t.Errorf("key: %+v", res)
	}
	if out, _, _ := p.MaskHeader("h", []byte{0xff}); string(out) != Mark {
		t.Errorf("header: %q", out)
	}
	if out, _, _ := p.MaskHeader("h", []byte("abc")); string(out) != Mark {
		t.Errorf("header: %q", out)
	}
}
