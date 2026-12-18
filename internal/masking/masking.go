// Package masking hides fields of the messages that Koncierge shows. The rules
// come from the configuration (masking.rules); For picks, for a topic, the ones
// that apply, and the Plan it returns masks the key, the value and the headers
// of the messages of that topic.
//
// The package does not know who reads: the caller asks for a masked message only
// for the accounts that are not exempted.
//
// How a caller uses it, per message:
//  1. get the plan of the topic once (Masker.For), and skip all of this when it
//     is nil or Empty;
//  2. for the key and for the value, ParseJSON the whole decoded text (or the
//     plain JSON of the bytes) before it is cut for display, call MaskKey or
//     MaskValue with the bytes, the tree and whether it was parsed;
//  3. when Changed, show MarshalIndent(Value) (or Value itself when Whole,
//     as text); otherwise show what it had;
//  4. for the headers, call MaskHeader with each name and value;
//  5. list the Fields of each Result (and of the headers) as the masked fields
//     of the message, and judge the filters of the reader on what is shown.
//
// When Whole is set on a value that was not decoded, the hexadecimal dump of
// its bytes and the Undecoded reason that goes with it (the error of the
// registry may quote the bytes) would give it away: the caller then builds the
// shown value from Value alone, format text, and puts Reason in the place of
// Undecoded; the size of the message can stay.
package masking

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/config"
)

// Mark is what the method all puts in place of a value, whatever the value:
// a fixed length, so that the mask does not tell how long the value was.
const Mark = "••••••"

// ReasonUndecodable is the reason given when a whole content is hidden because a
// rule aims at a field in it that cannot be reached (plain text, binary, a
// schema that is not available).
const ReasonUndecodable = "undecodable"

// Masker holds the rules of the configuration.
type Masker struct {
	rules   []crule
	hashKey []byte
}

// Option tunes New.
type Option func(*Masker)

// HashKey gives the secret key of the method hash. Without it, hash hides what it
// aims at as all does: there is no fingerprint without a key.
func HashKey(key []byte) Option {
	return func(m *Masker) { m.hashKey = slices.Clone(key) }
}

// crule is a rule of the configuration with its method parsed.
type crule struct {
	idx      int // position in the YAML, for the last tie-break
	name     string
	topics   []string
	fields   []string
	method   string
	category string
	kind     kind
	n        int // N of first-N and last-N
	hashKey  []byte
}

// New prepares the rules. The configuration has validated them; a method that
// is unknown anyway hides the whole field, as all does.
func New(rules []config.MaskRule, opts ...Option) *Masker {
	m := &Masker{rules: make([]crule, len(rules))}
	for _, o := range opts {
		o(m)
	}
	for i, r := range rules {
		k, n := parseMethod(r.Method)
		m.rules[i] = crule{
			idx: i, name: r.Name, topics: r.Topics, fields: r.Fields,
			method: r.Method, category: r.Category, kind: k, n: n, hashKey: m.hashKey,
		}
	}
	return m
}

// Applied is a rule as it applies to one field of one topic, for the tab that
// lists them.
type Applied struct {
	// Field is key, value, value.<path> or headers.<name>.
	Field    string `json:"field"`
	Method   string `json:"method"`
	Category string `json:"category"`
	// Rule is the name of the rule, Pattern the topic pattern of that rule that
	// matched the topic.
	Rule    string `json:"rule"`
	Pattern string `json:"pattern"`
}

// Plan is what applies to one topic. A nil Plan masks nothing, so the caller
// does not have to test what For returns.
type Plan struct {
	applied []Applied
	key     *node
	value   *node
	// valueSub lists the rules on a field inside the value, in the order of
	// applied: they hide the whole value when it cannot be read.
	valueSub []sub
	headers  map[string]*rule
}

// For gives the plan of a topic, nil when no rule aims at it. When several rules
// aim at the same field, the one that names the topic exactly wins over the ones
// that have a pattern, then the longest pattern (the most specific), then the
// first in the YAML. A pattern is a name where * stands for any run of
// characters.
func (m *Masker) For(topic string) *Plan {
	if m == nil {
		return nil
	}
	type cand struct {
		r       *crule
		pattern string
		exact   bool
		field   int
		fieldAt string
	}
	best := map[string]cand{}
	for i := range m.rules {
		r := &m.rules[i]
		pat, exact, ok := r.match(topic)
		if !ok {
			continue
		}
		for j, f := range r.fields {
			c := cand{r: r, pattern: pat, exact: exact, field: j, fieldAt: f}
			// Header names are one key whatever their case.
			k := f
			if strings.HasPrefix(f, "headers.") {
				k = strings.ToLower(f)
			}
			old, has := best[k]
			if !has || c.exact && !old.exact || c.exact == old.exact && len(c.pattern) > len(old.pattern) {
				best[k] = c
			}
		}
	}
	if len(best) == 0 {
		return nil
	}
	won := make([]cand, 0, len(best))
	for _, c := range best {
		won = append(won, c)
	}
	slices.SortFunc(won, func(a, b cand) int {
		if a.r.idx != b.r.idx {
			return a.r.idx - b.r.idx
		}
		return a.field - b.field
	})
	p := &Plan{}
	for _, c := range won {
		r := &rule{crule: c.r}
		p.applied = append(p.applied, Applied{
			Field: c.fieldAt, Method: c.r.method, Category: c.r.category, Rule: c.r.name, Pattern: c.pattern,
		})
		switch {
		case c.fieldAt == "key":
			p.key = &node{rule: r}
		case c.fieldAt == "value":
			p.value = orNode(p.value)
			p.value.rule = r
		case strings.HasPrefix(c.fieldAt, "value."):
			p.value = orNode(p.value)
			p.value.insert(strings.Split(strings.TrimPrefix(c.fieldAt, "value."), "."), r)
			p.valueSub = append(p.valueSub, sub{path: c.fieldAt, r: r})
		case strings.HasPrefix(c.fieldAt, "headers."):
			if p.headers == nil {
				p.headers = map[string]*rule{}
			}
			p.headers[strings.ToLower(strings.TrimPrefix(c.fieldAt, "headers."))] = r
		}
	}
	if p.value != nil {
		p.value.finalize()
	}
	return p
}

// match says whether one of the topic patterns of the rule fits the topic, and
// gives the best one: a name before a pattern, then the longest.
func (r *crule) match(topic string) (pattern string, exact, ok bool) {
	for _, t := range r.topics {
		isExact := !strings.Contains(t, "*")
		if isExact && t != topic || !isExact && !globMatch(t, topic) {
			continue
		}
		if !ok || isExact && !exact || isExact == exact && len(t) > len(pattern) {
			pattern, exact, ok = t, isExact, true
		}
	}
	return
}

// globMatch matches s against a pattern where * stands for any run of
// characters, the empty one included.
func globMatch(pat, s string) bool {
	star, mark := -1, 0
	p, i := 0, 0
	for i < len(s) {
		switch {
		case p < len(pat) && pat[p] == '*':
			star, mark = p, i
			p++
		case p < len(pat) && pat[p] == s[i]:
			p++
			i++
		case star >= 0:
			p = star + 1
			mark++
			i = mark
		default:
			return false
		}
	}
	for p < len(pat) && pat[p] == '*' {
		p++
	}
	return p == len(pat)
}

// Rules lists the rules that apply to the topic, one per field, in the order of
// the YAML.
func (p *Plan) Rules() []Applied {
	if p == nil {
		return nil
	}
	return slices.Clone(p.applied)
}

// Empty says whether nothing is masked in the topic.
func (p *Plan) Empty() bool { return p == nil || len(p.applied) == 0 }

// sub is a rule on a field inside the value, with the path it aims at.
type sub struct {
	path string
	r    *rule
}

// Target is a field that a rule aims at: the one that made a whole content
// hidden for want of a way to reach it.
type Target struct {
	// Path is key, value or value.<path>.
	Path string `json:"path"`
	Rule string `json:"rule"`
}

// Field is a field that was masked, or only followed (method none).
type Field struct {
	// Path is key, value.<path> or headers.<name>. An array on the way adds
	// nothing to the path: the field of every element is the same field.
	Path     string `json:"path"`
	Rule     string `json:"rule"`
	Method   string `json:"method"`
	Category string `json:"category"`
	// Count is how many values that field had in the message (more than one
	// through an array).
	Count int `json:"count"`
	// Targets is set when the whole content was hidden for want of a way to
	// reach the fields that rules aim at (ReasonUndecodable): the fields the
	// reader may be told about. Path is then the whole side, method all.
	Targets []Target `json:"targets,omitempty"`
}

// Result is a key or a value after the masking.
type Result struct {
	// Changed says that Value replaces the original. With nothing changed
	// (no rule aims at the content, or only the method none), the caller keeps
	// what it had.
	Changed bool
	// Value is the masked content when Changed: the decoded tree, rebuilt where
	// it is masked and shared with the input elsewhere; or, when the content was
	// not decoded, the masked text or Mark.
	Value any
	// Whole says that nothing of the original is left at the root: Value is the
	// whole content, a scalar. A caller that shows bytes next to the text (the
	// hexadecimal dump of a binary value, the Undecoded reason of the registry,
	// which may quote the bytes) must drop them and show Value, with Reason, as
	// text: see the package comment.
	Whole bool
	// Reason is set when the whole content was hidden for lack of a way to
	// reach the field a rule aims at: ReasonUndecodable.
	Reason string
	// Fields are the fields hit, in the order they were met, the ones the
	// method none leaves as they are included. Count is the sum of their counts.
	Fields []Field
	Count  int
}

// MaskKey masks the key of a message. raw is its bytes and decoded what they say
// when they could be decoded (ok), with the shapes of encoding/json used with
// UseNumber: map[string]any, []any, json.Number (or float64 or an integer),
// string, bool, nil. A key that is not decoded is masked as the text it is, or
// as Mark when it is binary.
func (p *Plan) MaskKey(raw []byte, decoded any, ok bool) Result {
	if p == nil {
		return Result{}
	}
	return maskSide("key", p.key, nil, raw, decoded, ok)
}

// MaskValue masks the value of a message, as MaskKey does the key. A rule that
// aims at a field inside the value, when the value is not decoded, hides all of
// it: hiding too much is better than hiding nothing. A nil raw, the tombstone,
// has nothing to hide.
func (p *Plan) MaskValue(raw []byte, decoded any, ok bool) Result {
	if p == nil {
		return Result{}
	}
	return maskSide("value", p.value, p.valueSub, raw, decoded, ok)
}

// MaskHeader masks the value of the header name (case ignored: the plan keeps
// the names in lower case, but the field is named as the message has it). out is v itself when nothing is
// changed. hit says that a rule aims at that header, even the method none; f
// tells which.
func (p *Plan) MaskHeader(name string, v []byte) (out []byte, f Field, hit bool) {
	if p == nil || v == nil {
		return v, Field{}, false
	}
	r := p.headers[strings.ToLower(name)]
	if r == nil {
		return v, Field{}, false
	}
	f = Field{Path: "headers." + name, Rule: r.name, Method: r.method, Category: r.category, Count: 1}
	if r.kind == kNone {
		return v, f, true
	}
	if s, ok := bytesText(v); ok {
		if masked, _ := r.mask(s); masked != nil {
			return []byte(masked.(string)), f, true
		}
	}
	if r.kind == kHash && len(r.hashKey) > 0 {
		return []byte(r.hashBytes(v)), f, true
	}
	return []byte(Mark), f, true
}

// numberText writes a number the way it reads.
func numberText(v any) (string, bool) {
	switch n := v.(type) {
	case json.Number:
		return n.String(), true
	case float64:
		return strconv.FormatFloat(n, 'f', -1, 64), true
	case float32:
		return strconv.FormatFloat(float64(n), 'f', -1, 32), true
	case int:
		return strconv.Itoa(n), true
	case int8, int16, int32, int64:
		return strconv.FormatInt(toInt64(n), 10), true
	case uint, uint8, uint16, uint32, uint64:
		return strconv.FormatUint(toUint64(n), 10), true
	}
	return "", false
}

func toInt64(v any) int64 {
	switch n := v.(type) {
	case int8:
		return int64(n)
	case int16:
		return int64(n)
	case int32:
		return int64(n)
	}
	return v.(int64)
}

func toUint64(v any) uint64 {
	switch n := v.(type) {
	case uint:
		return uint64(n)
	case uint8:
		return uint64(n)
	case uint16:
		return uint64(n)
	case uint32:
		return uint64(n)
	}
	return v.(uint64)
}
