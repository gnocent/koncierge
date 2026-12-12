package masking

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// kind is a masking method, parsed.
type kind int

const (
	kAll kind = iota
	kEmail
	kFirst
	kLast
	kInitials
	kNumZero
	kNumNegOne
	kNumNull
	kNone
	kHash
)

// parseMethod reads a method of config.MaskMethods. An unknown one is all.
func parseMethod(m string) (kind, int) {
	switch m {
	case "all":
		return kAll, 0
	case "email":
		return kEmail, 0
	case "initials":
		return kInitials, 0
	case "number-to-zero":
		return kNumZero, 0
	case "number-to-negative-one":
		return kNumNegOne, 0
	case "number-to-null":
		return kNumNull, 0
	case "none":
		return kNone, 0
	case "hash":
		return kHash, 0
	}
	for _, p := range []struct {
		prefix string
		k      kind
	}{{"first-", kFirst}, {"last-", kLast}} {
		if rest, ok := strings.CutPrefix(m, p.prefix); ok {
			if n, err := strconv.Atoi(rest); err == nil && n > 0 {
				return p.k, n
			}
		}
	}
	return kAll, 0
}

// rule is a rule chosen for a field of a plan.
type rule struct{ *crule }

// allOf is the rule r turned into all, for what is hidden whole.
func (r *rule) allOf() *rule {
	c := *r.crule
	c.method, c.kind = "all", kAll
	return &rule{&c}
}

// mask applies the method to one value, a leaf of the tree or a whole map. The
// result is not nil, unless the method asks for null, and says whether it differs
// from v.
//
// The rules that keep it simple:
//   - all, and any method on a map, give Mark;
//   - the methods on text (email, first-N, last-N, initials) read a number or a
//     bool as the text it is written with (so last-4 on a card number kept as a
//     number works), except email and initials, which need a string and give
//     Mark for anything else; the result is always a string;
//   - the methods on numbers give a number (or null) for a number, and Mark for
//     anything else; a string that reads as an integer or a decimal counts as a
//     number and comes out as a string, "0" or "-1" (protojson writes the int64
//     that way), or null;
//   - hash gives the fingerprint of a string, a number or a bool (see hash), and
//     Mark for a map or an array, or when the masker has no key;
//   - none gives v.
func (r *rule) mask(v any) (any, bool) {
	switch r.kind {
	case kNone:
		return v, false
	case kHash:
		return r.hash(v), true
	case kAll:
		return Mark, true
	case kNumZero, kNumNegOne, kNumNull:
		_, isNum := numberText(v)
		str, isStr := v.(string)
		if !isNum && !(isStr && numericString(str)) {
			return Mark, true
		}
		// A string that reads as a number (protojson writes the int64 as such) is
		// one, and comes out in the same form.
		switch r.kind {
		case kNumZero:
			if isStr {
				return "0", true
			}
			return float64(0), true
		case kNumNegOne:
			if isStr {
				return "-1", true
			}
			return float64(-1), true
		}
		return nil, true
	}
	s, isStr := v.(string)
	if !isStr {
		if r.kind == kEmail || r.kind == kInitials {
			return Mark, true
		}
		switch t := v.(type) {
		case bool:
			s = strconv.FormatBool(t)
		default:
			var ok bool
			if s, ok = numberText(v); !ok {
				return Mark, true
			}
		}
	}
	switch r.kind {
	case kEmail:
		at := strings.LastIndexByte(s, '@')
		if at <= 0 || at == len(s)-1 {
			return Mark, true
		}
		first, _ := utf8.DecodeRuneInString(s)
		return string(first) + "•••" + s[at:], true
	case kFirst, kLast:
		return keepEnds(s, r.n, r.kind == kFirst), true
	case kInitials:
		words := strings.Fields(s)
		if len(words) == 0 {
			return Mark, true
		}
		var b strings.Builder
		for i, w := range words {
			if i > 0 {
				b.WriteByte(' ')
			}
			c, _ := utf8.DecodeRuneInString(w)
			b.WriteRune(c)
			b.WriteByte('.')
		}
		return b.String(), true
	}
	return Mark, true
}

// hash gives the fingerprint of a scalar: HMAC-SHA256 of the bytes of a string, or
// of the JSON text of a number or a bool, with the key of the masker, the first 16
// hexadecimal characters after "h:". The same value gives the same fingerprint
// wherever it is, for a given key. A map, an array, or no key at all: Mark.
func (r *rule) hash(v any) string {
	var b []byte
	switch t := v.(type) {
	case string:
		b = []byte(t)
	case bool:
		b = []byte(strconv.FormatBool(t))
	default:
		s, ok := numberText(v)
		if !ok {
			return Mark
		}
		b = []byte(s)
	}
	return r.hashBytes(b)
}

// hashBytes is the fingerprint of bytes, Mark when there is no key.
func (r *rule) hashBytes(b []byte) string {
	if len(r.hashKey) == 0 {
		return Mark
	}
	mac := hmac.New(sha256.New, r.hashKey)
	mac.Write(b)
	return "h:" + hex.EncodeToString(mac.Sum(nil)[:8])
}

// numericString says whether a string reads as an integer or a decimal: an
// optional sign, digits, and a fraction. No exponent, no space.
func numericString(s string) bool {
	if s != "" && (s[0] == '-' || s[0] == '+') {
		s = s[1:]
	}
	digits, dot := 0, false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c >= '0' && c <= '9':
			digits++
		case c == '.' && !dot && digits > 0:
			dot, digits = true, 0
		default:
			return false
		}
	}
	return digits > 0
}

// keepEnds keeps the n first (or last) characters, as runes, and turns the others
// into •. A text of n characters or fewer is hidden whole, with Mark.
func keepEnds(s string, n int, first bool) string {
	runes := []rune(s)
	if len(runes) <= n {
		return Mark
	}
	var b strings.Builder
	dots := len(runes) - n
	if first {
		b.WriteString(string(runes[:n]))
	}
	for range dots {
		b.WriteString("•")
	}
	if !first {
		b.WriteString(string(runes[len(runes)-n:]))
	}
	return b.String()
}

// bytesText reads the bytes of a key, a value or a header as the text they are.
func bytesText(b []byte) (string, bool) {
	if !utf8.Valid(b) {
		return "", false
	}
	return string(b), true
}

// node is a step of the paths of a value. A node with a rule masks what the path
// to it aims at; its children are the paths that go deeper, which win over it
// for what they aim at.
type node struct {
	rule *rule
	kids map[string]*node
	star *node
}

func orNode(n *node) *node {
	if n == nil {
		return &node{}
	}
	return n
}

// insert adds the path (the segments after "value") with its rule.
func (n *node) insert(path []string, r *rule) {
	for _, seg := range path {
		if seg == "*" {
			n.star = orNode(n.star)
			n = n.star
			continue
		}
		if n.kids == nil {
			n.kids = map[string]*node{}
		}
		k := n.kids[seg]
		if k == nil {
			k = &node{}
			n.kids[seg] = k
		}
		n = k
	}
	n.rule = r
}

// finalize merges the star into every named child, so that a key finds a single
// node to go to: the paths of the name and the ones of the star, the name first
// when both give a rule to the same place.
func (n *node) finalize() {
	if n == nil {
		return
	}
	for k, kid := range n.kids {
		n.kids[k] = merge(kid, n.star)
	}
	for _, kid := range n.kids {
		kid.finalize()
	}
	n.star.finalize()
}

// merge gives a node with the paths of both, a first.
func merge(a, b *node) *node {
	switch {
	case b == nil:
		return a
	case a == nil:
		return b
	}
	m := &node{rule: a.rule, star: merge(a.star, b.star)}
	if m.rule == nil {
		m.rule = b.rule
	}
	if len(a.kids)+len(b.kids) > 0 {
		m.kids = make(map[string]*node, len(a.kids)+len(b.kids))
		for k, kid := range a.kids {
			m.kids[k] = merge(kid, b.kids[k])
		}
		for k, kid := range b.kids {
			if _, ok := a.kids[k]; !ok {
				m.kids[k] = kid
			}
		}
	}
	return m
}

// walker masks one tree and keeps what it hid.
type walker struct {
	side   string
	path   []string
	fields []Field
	count  int
}

func (w *walker) record(r *rule) {
	p := w.side
	if len(w.path) > 0 {
		p += "." + strings.Join(w.path, ".")
	}
	w.count++
	for i := range w.fields {
		if f := &w.fields[i]; f.Path == p && f.Rule == r.name && f.Method == r.method {
			f.Count++
			return
		}
	}
	w.fields = append(w.fields, Field{Path: p, Rule: r.name, Method: r.method, Category: r.category, Count: 1})
}

// walk masks v, which sits at n in the paths. inh is the rule of the shorter path
// that covers v, for what no longer path aims at. It gives the new value and
// whether it differs; what it does not change is shared with v, never modified.
func (w *walker) walk(v any, n *node, inh *rule) (any, bool) {
	r := inh
	if n.rule != nil {
		r = n.rule
	}
	switch t := v.(type) {
	case nil:
		return nil, false
	case []any:
		if r != nil && r.kind == kHash && len(n.kids) == 0 && n.star == nil {
			// An array is hidden whole by hash, its elements are not hashed one by one.
			return w.leaf(v, r)
		}
		// An array on the way: the path goes on in each element.
		var out []any
		for i, e := range t {
			ne, ch := w.walk(e, n, r)
			if ch {
				if out == nil {
					out = append([]any(nil), t...)
				}
				out[i] = ne
			}
		}
		if out == nil {
			return v, false
		}
		return out, true
	case Object:
		if len(n.kids) > 0 || n.star != nil {
			var out Object
			for i, m := range t {
				ne, ch := w.entry(m.Key, m.Value, n, r)
				if ch {
					if out == nil {
						out = slices.Clone(t)
					}
					out[i].Value = ne
				}
			}
			if out == nil {
				return v, false
			}
			return out, true
		}
	case map[string]any:
		// Not what ParseJSON gives, but a tree can be made by hand: the keys in
		// order, so that what is reported does not depend on the map.
		if len(n.kids) > 0 || n.star != nil {
			var out map[string]any
			for _, m := range sortedObject(t) {
				ne, ch := w.entry(m.Key, m.Value, n, r)
				if ch {
					if out == nil {
						out = maps.Clone(t)
					}
					out[m.Key] = ne
				}
			}
			if out == nil {
				return v, false
			}
			return out, true
		}
	}
	return w.leaf(v, r)
}

// entry masks the member k of an object that sits at n: by the path that goes to
// it, else by the rule that covers the object, else not at all.
func (w *walker) entry(k string, e any, n *node, r *rule) (any, bool) {
	child := n.kids[k]
	if child == nil {
		child = n.star
	}
	if child == nil && r == nil {
		return e, false
	}
	w.path = append(w.path, k)
	var ne any
	var ch bool
	if child != nil {
		ne, ch = w.walk(e, child, r)
	} else {
		ne, ch = w.leaf(e, r)
	}
	w.path = w.path[:len(w.path)-1]
	return ne, ch
}

// leaf applies the rule to what it covers whole.
func (w *walker) leaf(v any, r *rule) (any, bool) {
	if r == nil {
		return v, false
	}
	if a, ok := v.([]any); ok && r.kind != kHash {
		// Arrays are crossed even under a rule (not by hash: it hides one whole).
		var out []any
		for i, e := range a {
			ne, ch := w.leaf(e, r)
			if ch {
				if out == nil {
					out = append([]any(nil), a...)
				}
				out[i] = ne
			}
		}
		if out == nil {
			return v, false
		}
		return out, true
	}
	if v == nil {
		return nil, false
	}
	w.record(r)
	return r.mask(v)
}

// maskSide masks the key or the value of a message. root is the paths of that
// side (nil: no rule), subs the rules on a field inside it.
func maskSide(side string, root *node, subs []sub, raw []byte, decoded any, ok bool) Result {
	if root == nil {
		return Result{}
	}
	w := &walker{side: side}
	if ok {
		v, ch := w.walk(decoded, root, nil)
		return w.result(v, ch, "")
	}
	if raw == nil {
		return Result{}
	}
	// Not decoded: nothing can be reached inside. A rule on a field inside hides
	// all, unless it only follows.
	var targets []Target
	for _, s := range subs {
		if s.r.kind != kNone {
			if targets == nil {
				w.record(s.r.allOf())
			}
			targets = append(targets, Target{Path: s.path, Rule: s.r.name})
		}
	}
	if targets != nil {
		w.fields[0].Targets = targets
		return w.result(Mark, true, ReasonUndecodable)
	}
	if root.rule != nil {
		if s, text := bytesText(raw); text {
			v, ch := root.rule.mask(s)
			w.record(root.rule)
			return w.result(v, ch, "")
		}
		if root.rule.kind == kHash && len(root.rule.hashKey) > 0 {
			// Bytes that are not text: the fingerprint of the bytes.
			w.record(root.rule)
			return w.result(root.rule.hashBytes(raw), true, "")
		}
		if root.rule.kind == kNone {
			w.record(root.rule)
			return w.result(nil, false, "")
		}
		w.record(root.rule.allOf())
		w.fields[0].Targets = []Target{{Path: side, Rule: root.rule.name}}
		return w.result(Mark, true, ReasonUndecodable)
	}
	if len(subs) > 0 {
		w.record(subs[0].r)
	}
	return w.result(nil, false, "")
}

func (w *walker) result(v any, changed bool, reason string) Result {
	whole := false
	if changed {
		switch v.(type) {
		case Object, map[string]any, []any:
		default:
			whole = true
		}
	}
	return Result{Changed: changed, Whole: whole, Value: v, Reason: reason, Fields: w.fields, Count: w.count}
}
