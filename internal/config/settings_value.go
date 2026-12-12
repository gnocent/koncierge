package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// A section of the settings is also served and taken as a JSON value, for the forms of the screen: the
// value is what the key of the section holds (for auth.ldap, what is under auth.ldap), with the keys of
// the YAML. It is read from the text of the section in force and applied back on that text, working on
// the tree of the YAML (yaml.Node), not on a text: a scalar that does not change is not touched, the keys
// keep their order, the new ones go to the end of their table, the ones that the value does not have are
// removed; the tables of a list that all hold an id (else a name) that is unique are matched by it, not by
// position. The comments of what changes are lost, the others stay. The text that results goes the way a
// text goes (ReplaceSection, then the checks of the write): the database still keeps text.
//
// A scalar is shown as the configuration reads it. When the field of the configuration struct that it
// fills is known, that decides: a string field always gives a string (id: 007 is "007", id: 7 is "7"), a
// number or bool field gives its number or bool. Else the YAML tag decides, but only for the canonical text
// of the number, bool or null: 007, 0x10, 1e3, +1, True, ~ are shown as the strings they are written as.
// Scalars are compared by value, never by text, so a line that keeps its value keeps its text.

// ErrBadValue is wrapped by the errors of a JSON value that cannot be taken (a key twice, too deep).
var ErrBadValue = errors.New("invalid value")

// maxValueDepth bounds the depth of a value: no form goes near it.
const maxValueDepth = 64

// jval is a JSON value that keeps the order of the keys of its objects.
type jval struct {
	kind  byte // 'o' object, 'a' array, 's' string, 'n' number, 'b' bool, 'z' null
	keys  []string
	vals  []*jval // the values of an object, in the order of keys
	items []*jval
	s     string // the string, or the text of the number
	b     bool
}

func parseJSONValue(raw []byte) (*jval, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	v, err := readJSON(dec, 0)
	if err != nil {
		return nil, err
	}
	return v, nil
}

func readJSON(dec *json.Decoder, depth int) (*jval, error) {
	if depth > maxValueDepth {
		return nil, fmt.Errorf("%w: nested more than %d levels", ErrBadValue, maxValueDepth)
	}
	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadValue, err)
	}
	switch t := tok.(type) {
	case json.Delim:
		if t == '{' {
			o := &jval{kind: 'o'}
			for dec.More() {
				k, err := dec.Token()
				if err != nil {
					return nil, fmt.Errorf("%w: %v", ErrBadValue, err)
				}
				name, _ := k.(string)
				for _, seen := range o.keys {
					if seen == name {
						return nil, fmt.Errorf("%w: the key %q is written twice", ErrBadValue, name)
					}
				}
				v, err := readJSON(dec, depth+1)
				if err != nil {
					return nil, err
				}
				o.keys, o.vals = append(o.keys, name), append(o.vals, v)
			}
			if _, err := dec.Token(); err != nil { // }
				return nil, fmt.Errorf("%w: %v", ErrBadValue, err)
			}
			return o, nil
		}
		a := &jval{kind: 'a', items: []*jval{}}
		for dec.More() {
			v, err := readJSON(dec, depth+1)
			if err != nil {
				return nil, err
			}
			a.items = append(a.items, v)
		}
		if _, err := dec.Token(); err != nil { // ]
			return nil, fmt.Errorf("%w: %v", ErrBadValue, err)
		}
		return a, nil
	case string:
		return &jval{kind: 's', s: t}, nil
	case json.Number:
		if _, err := numberValue(t.String()); err != nil {
			return nil, fmt.Errorf("%w: the number %s is not a finite number", ErrBadValue, t)
		}
		return &jval{kind: 'n', s: t.String()}, nil
	case bool:
		return &jval{kind: 'b', b: t}, nil
	}
	return &jval{kind: 'z'}, nil
}

// numberValue is an int64 when the text is one, else a float64.
func numberValue(s string) (any, error) {
	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		return i, nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
		return nil, errors.New("not a finite number")
	}
	return f, nil
}

// plain is the value as Go values: objects as map[string]any, arrays as []any.
func (j *jval) plain() any {
	switch j.kind {
	case 'o':
		m := make(map[string]any, len(j.keys))
		for i, k := range j.keys {
			m[k] = j.vals[i].plain()
		}
		return m
	case 'a':
		l := make([]any, len(j.items))
		for i, it := range j.items {
			l[i] = it.plain()
		}
		return l
	case 's':
		return j.s
	case 'n':
		n, _ := numberValue(j.s)
		return n
	case 'b':
		return j.b
	}
	return nil
}

// plainDecimal is the text of a float that is shown as a number: digits, a point, digits.
var plainDecimal = regexp.MustCompile(`^-?(0|[1-9][0-9]*)\.[0-9]+$`)

// deref is t without its pointers (nil stays nil).
func deref(t reflect.Type) reflect.Type {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}

// childType is the type of the field name of the table of type t (nil when it is not known).
func childType(t reflect.Type, name string) reflect.Type {
	t = deref(t)
	if t == nil {
		return nil
	}
	switch t.Kind() {
	case reflect.Map:
		return t.Elem()
	case reflect.Struct:
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			tag, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
			if tag == "-" {
				continue
			}
			if strings.Contains(f.Tag.Get("yaml"), ",inline") {
				if ct := childType(f.Type, name); ct != nil {
					return ct
				}
				continue
			}
			if tag == "" {
				tag = strings.ToLower(f.Name)
			}
			if tag == name {
				return f.Type
			}
		}
	}
	return nil
}

// elemType is the type of the elements of the list of type t (nil when it is not known).
func elemType(t reflect.Type) reflect.Type {
	if t = deref(t); t != nil && (t.Kind() == reflect.Slice || t.Kind() == reflect.Array) {
		return t.Elem()
	}
	return nil
}

// sectionType is the type of the configuration that a section holds (auth.ldap: the directory).
func sectionType(key string) reflect.Type {
	t := reflect.TypeOf(Config{})
	for _, part := range strings.Split(key, ".") {
		t = childType(t, part)
	}
	return t
}

// scalarOf is the value of a scalar of the YAML, as the configuration reads it (see the top of this file).
// t is the type of the field it fills, nil when not known.
func scalarOf(n *yaml.Node, t reflect.Type) any {
	tag := n.ShortTag()
	if t = deref(t); t != nil {
		switch k := t.Kind(); {
		case k == reflect.String:
			if tag == "!!null" {
				return "" // what the configuration reads there
			}
			return n.Value
		case k == reflect.Bool:
			var b bool
			if n.Decode(&b) == nil {
				return b
			}
		case k >= reflect.Int && k <= reflect.Int64:
			var i int64
			if n.Decode(&i) == nil {
				return i
			}
		case k >= reflect.Uint && k <= reflect.Uint64:
			var u uint64
			if n.Decode(&u) == nil {
				if u <= math.MaxInt64 {
					return int64(u)
				}
				return float64(u)
			}
		case k == reflect.Float32 || k == reflect.Float64:
			var f float64
			if n.Decode(&f) == nil && !math.IsInf(f, 0) && !math.IsNaN(f) {
				return f
			}
		}
	}
	switch tag {
	case "!!null":
		if n.Value == "" || n.Value == "null" {
			return nil
		}
	case "!!bool":
		if n.Value == "true" || n.Value == "false" {
			return n.Value == "true"
		}
	case "!!int":
		var i int64
		if n.Decode(&i) == nil && strconv.FormatInt(i, 10) == n.Value {
			return i
		}
		var u uint64
		if n.Decode(&u) == nil && strconv.FormatUint(u, 10) == n.Value {
			return float64(u)
		}
	case "!!float":
		var f float64
		if plainDecimal.MatchString(n.Value) && n.Decode(&f) == nil && !math.IsInf(f, 0) && !math.IsNaN(f) {
			return f
		}
	}
	return n.Value
}

// nodeValue is a node as Go values, as scalarOf does for its scalars; t is its type, nil when not known.
func nodeValue(n *yaml.Node, t reflect.Type) any {
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) == 1 {
			return nodeValue(n.Content[0], t)
		}
		return nil
	case yaml.AliasNode:
		return nodeValue(n.Alias, t)
	case yaml.MappingNode:
		m := make(map[string]any, len(n.Content)/2)
		for i := 0; i+1 < len(n.Content); i += 2 {
			m[n.Content[i].Value] = nodeValue(n.Content[i+1], childType(t, n.Content[i].Value))
		}
		return m
	case yaml.SequenceNode:
		l := make([]any, len(n.Content))
		for i, c := range n.Content {
			l[i] = nodeValue(c, elemType(t))
		}
		return l
	}
	return scalarOf(n, t)
}

// sameValue compares two values of those above: numbers by their value (5 and 5.0 are one).
func sameValue(a, b any) bool {
	switch x := a.(type) {
	case nil:
		return b == nil
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	case int64:
		switch y := b.(type) {
		case int64:
			return x == y
		case float64:
			return float64(x) == y
		}
	case float64:
		switch y := b.(type) {
		case int64:
			return x == float64(y)
		case float64:
			return x == y
		}
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !sameValue(x[i], y[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, v := range x {
			w, ok := y[k]
			if !ok || !sameValue(v, w) {
				return false
			}
		}
		return true
	}
	return false
}

// sectionTree finds a section of the settings and reads its text as a tree: the document, the node of
// the key that holds the value and the node of the value (nil, nil, nil when the section has no text).
// For auth.ldap the key is `ldap` under `auth`.
func sectionTree(settings, key string) (text string, doc, keyNode, valNode *yaml.Node, err error) {
	parts, err := SplitSettings(settings)
	if err != nil {
		return "", nil, nil, nil, err
	}
	for _, p := range parts {
		if p.Key != key {
			continue
		}
		var root yaml.Node
		if err := yaml.Unmarshal([]byte(p.Text), &root); err != nil {
			return "", nil, nil, nil, err
		}
		if root.Kind != yaml.DocumentNode || len(root.Content) != 1 || root.Content[0].Kind != yaml.MappingNode || len(root.Content[0].Content) != 2 {
			return "", nil, nil, nil, fmt.Errorf("the text of %s is not a section", key)
		}
		m := root.Content[0]
		if key == ldapKey {
			if m.Content[1].Kind != yaml.MappingNode || len(m.Content[1].Content) != 2 {
				return "", nil, nil, nil, fmt.Errorf("the text of %s is not a section", key)
			}
			m = m.Content[1]
		}
		return p.Text, &root, m.Content[0], m.Content[1], nil
	}
	return "", nil, nil, nil, nil
}

// SectionValue is the value of a section in a document of settings, as Go values ready for JSON: nil when
// the document has no such section, or when the section is empty.
func SectionValue(settings, key string) (any, error) {
	if !isKey(SettingsKeys, key) {
		return nil, fmt.Errorf("%q is not a section of the settings", key)
	}
	_, _, _, val, err := sectionTree(settings, key)
	if err != nil || val == nil {
		return nil, err
	}
	return nodeValue(val, sectionType(key)), nil
}

// SectionFromValue is the text of a section that holds the JSON value, worked out from the text it has in
// the document of settings (see the top of this file). A value that is the one the section has gives the
// text of the section as it is, comments included; null removes the section (an empty text). The text is
// then checked and put in the document like any other text of a section (ReplaceSection).
func SectionFromValue(settings, key string, raw json.RawMessage) (string, error) {
	if !isKey(SettingsKeys, key) {
		return "", fmt.Errorf("%q is not a section of the settings", key)
	}
	want, err := parseJSONValue(raw)
	if err != nil {
		return "", err
	}
	text, doc, keyNode, val, err := sectionTree(settings, key)
	if err != nil {
		return "", err
	}
	var have any
	if val != nil {
		have = nodeValue(val, sectionType(key))
	}
	if sameValue(have, want.plain()) {
		return text, nil
	}
	if want.kind == 'z' {
		return "", nil
	}
	if val == nil { // no text yet: a new one
		keyNode = strNode(key)
		if key == ldapKey {
			keyNode = strNode("ldap")
		}
	}
	newVal := apply(val, want, sectionType(key))
	top := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	switch {
	case key != ldapKey:
		top.Content = []*yaml.Node{keyNode, newVal}
	default:
		inner := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{keyNode, newVal}}
		auth := strNode("auth")
		if doc != nil {
			auth = doc.Content[0].Content[0]
		}
		top.Content = []*yaml.Node{auth, inner}
	}
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(&yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{top}}); err != nil {
		return "", err
	}
	if err := enc.Close(); err != nil {
		return "", err
	}
	return plainFlowLists(out.String(), top), nil
}

// plainWord is a text that a list in flow style may hold with no quotes at all, and that YAML reads back as it is.
var plainWord = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.:/-]*$`)

// plainFlowLists gives back to the lists in flow style their plain words. The emitter of the YAML library
// quotes in a flow list every word that holds a colon (`[127.0.0.1:9092]` comes out `['127.0.0.1:9092']`), which
// would show in the diff a line that has not changed. A list whose words are all plain and safe is written
// as it was (`[a:1, b:2]`); the others, quoted in the text as they were, stay so.
func plainFlowLists(text string, n *yaml.Node) string {
	if n.Kind == yaml.SequenceNode && n.Style&yaml.FlowStyle != 0 && len(n.Content) > 0 {
		quoted, plain := make([]string, 0, len(n.Content)), make([]string, 0, len(n.Content))
		for _, e := range n.Content {
			if e.Kind != yaml.ScalarNode || e.Style != 0 || e.ShortTag() != "!!str" || !plainWord.MatchString(e.Value) || strings.HasSuffix(e.Value, ":") {
				quoted = nil
				break
			}
			quoted, plain = append(quoted, "'"+e.Value+"'"), append(plain, e.Value)
		}
		if quoted != nil {
			text = strings.ReplaceAll(text, ": ["+strings.Join(quoted, ", ")+"]", ": ["+strings.Join(plain, ", ")+"]")
		}
	}
	for _, c := range n.Content {
		text = plainFlowLists(text, c)
	}
	return text
}

// apply puts a value on a node of the tree and gives the node to use (n itself, changed, or a new one);
// t is the type of the configuration that the node fills, nil when not known.
func apply(n *yaml.Node, j *jval, t reflect.Type) *yaml.Node {
	switch j.kind {
	case 'o':
		if n == nil || n.Kind != yaml.MappingNode {
			return build(j)
		}
		var content []*yaml.Node
		used := make([]bool, len(j.keys))
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			at := -1
			for x, name := range j.keys {
				if name == k.Value && !used[x] {
					at = x
					break
				}
			}
			if at < 0 || k.Kind != yaml.ScalarNode {
				continue // the value does not have this key: it goes
			}
			used[at] = true
			content = append(content, k, apply(v, j.vals[at], childType(t, k.Value)))
		}
		for x, name := range j.keys {
			if !used[x] {
				content = append(content, strNode(name), build(j.vals[x]))
			}
		}
		n.Content = content
		return n
	case 'a':
		if n == nil || n.Kind != yaml.SequenceNode {
			return build(j)
		}
		content := make([]*yaml.Node, 0, len(j.items))
		et := elemType(t)
		if key := identityKey(n, j, et); key != "" { // the elements are matched by their identity, not by position
			old := make(map[string]*yaml.Node, len(n.Content))
			for _, e := range n.Content {
				old[identityOf(e, key, et)] = e
			}
			for _, it := range j.items {
				if e, ok := old[identityValue(it, key)]; ok {
					content = append(content, apply(e, it, et))
				} else {
					content = append(content, build(it))
				}
			}
			n.Content = content
			return n
		}
		for i, it := range j.items {
			if i < len(n.Content) {
				content = append(content, apply(n.Content[i], it, elemType(t)))
			} else {
				content = append(content, build(it))
			}
		}
		n.Content = content
		return n
	}
	if n != nil && n.Kind == yaml.ScalarNode && sameValue(scalarOf(n, t), j.plain()) {
		return n
	}
	return build(j)
}

// identityKeys are tried in this order to match the elements of a list of tables, whatever the section.
var identityKeys = []string{"id", "name"}

// identityKey is the first of identityKeys that every table of the list, the ones in the tree and the ones
// of the value, holds as a scalar, with a value that no other table of its list has. It is "" when there
// is none (scalars in the list, no such key, a duplicate): the elements are then matched by position.
func identityKey(n *yaml.Node, j *jval, et reflect.Type) string {
	if len(n.Content) == 0 || len(j.items) == 0 {
		return ""
	}
	for _, key := range identityKeys {
		ok := true
		seen := make(map[string]bool, len(n.Content))
		for _, e := range n.Content {
			id := identityOf(e, key, et)
			if id == "" || seen[id] {
				ok = false
				break
			}
			seen[id] = true
		}
		seen = make(map[string]bool, len(j.items))
		for _, it := range j.items {
			id := identityValue(it, key)
			if !ok || id == "" || seen[id] {
				ok = false
				break
			}
			seen[id] = true
		}
		if ok {
			return key
		}
	}
	return ""
}

// identityOf is the text of the value of the scalar that a table of the tree holds under key, as scalarOf
// shows it ("" when it is not a table, has no such key or the value is not a string or a number); et is
// the type of the tables of the list. Two values that are equal have one identity (5 and 5.0).
func identityOf(e *yaml.Node, key string, et reflect.Type) string {
	if e.Kind != yaml.MappingNode {
		return ""
	}
	for i := 0; i+1 < len(e.Content); i += 2 {
		if e.Content[i].Kind == yaml.ScalarNode && e.Content[i].Value == key {
			v := e.Content[i+1]
			if v.Kind == yaml.ScalarNode {
				return identityText(scalarOf(v, childType(et, key)))
			}
			return ""
		}
	}
	return ""
}

// identityText is the identity of a string or a number ("" for anything else, and for an empty string).
func identityText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	}
	return ""
}

// identityValue is identityOf for a table of the value.
func identityValue(it *jval, key string) string {
	if it.kind != 'o' {
		return ""
	}
	for i, k := range it.keys {
		if k == key && (it.vals[i].kind == 's' || it.vals[i].kind == 'n') {
			return it.vals[i].s
		}
	}
	return ""
}

// strNode is a string scalar, between double quotes when YAML would read its text as anything else than a
// string: null, a bool, a number, a date, the empty string, or yes and no, which YAML 1.1 reads as bools.
func strNode(s string) *yaml.Node {
	n := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s}
	probe := yaml.Node{Kind: yaml.ScalarNode, Value: s}
	switch strings.ToLower(s) {
	case "y", "yes", "n", "no", "on", "off":
		n.Style = yaml.DoubleQuotedStyle
	default:
		if probe.ShortTag() != "!!str" {
			n.Style = yaml.DoubleQuotedStyle
		}
	}
	return n
}

// build makes the nodes of a value that has nothing to be compared with.
func build(j *jval) *yaml.Node {
	switch j.kind {
	case 'o':
		n := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		for i, k := range j.keys {
			n.Content = append(n.Content, strNode(k), build(j.vals[i]))
		}
		return n
	case 'a':
		n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, it := range j.items {
			n.Content = append(n.Content, build(it))
		}
		return n
	case 's':
		return strNode(j.s)
	case 'n':
		if _, err := strconv.ParseInt(j.s, 10, 64); err == nil {
			return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: j.s}
		}
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: j.s}
	case 'b':
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(j.b)}
	}
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
}
