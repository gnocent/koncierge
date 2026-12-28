package semdiff

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
)

// A JSON Schema is compared by what each of its properties is, at its path: the type, the format, the values of an
// enumeration, whether it is required. Local references ($defs, definitions, #/...) and those that the registry gives
// are followed; the result carries no verdict, because the rules of the levels are not written in a specification that
// this package can follow (the registry's "Test" judges).

type jsonProp struct {
	typ      string
	kind     string
	nullable bool
	def      string // as JSON text
	required bool
	enum     []string
}

type jsonWalker struct {
	root  any
	refs  Refs
	props map[string]jsonProp
	rest  map[string]map[string]bool // by path, the keywords that are not compared, each with its value
	n     int                        // the calls of walk and the references read through
	// unfollowed: a reference that leads nowhere
	unfollowed bool
}

// compared are the keywords the walk reads, and those that say nothing of the data.
var compared = map[string]bool{"type": true, "format": true, "enum": true, "required": true, "default": true, "properties": true,
	"items": true, "allOf": true, "$ref": true, "$defs": true, "definitions": true, "$id": true, "$schema": true, "$comment": true,
	"title": true, "description": true, "examples": true}

// ConstraintsChanged says that keywords that are not compared differ; WhyConstraints says it of the schema, after "read:".
const (
	ConstraintsChanged = "constraints_changed"
	WhyConstraints     = "constraints_differ"
)

const maxJSONPaths = 5000

func diffJSON(older, newer string, oldRefs, newRefs Refs) (*Result, error) {
	o, err := flattenJSON(older, oldRefs)
	if err != nil {
		return nil, err
	}
	n, err := flattenJSON(newer, newRefs)
	if err != nil {
		return nil, err
	}
	var changes []Change
	differ := false
	// an enumeration that appears or is lifted narrows or frees the values: a constraint, not symbols added or removed
	for path, op := range o.props {
		if np, ok := n.props[path]; ok && (op.enum == nil) != (np.enum == nil) {
			side, enum := o, op.enum
			if np.enum != nil {
				side, enum = n, np.enum
			}
			side.keep(path, "enum="+strings.Join(enum, ","))
		}
	}
	for path := range union(o.rest, n.rest) {
		_, was := o.props[path]
		_, is := n.props[path]
		if names := keywordsApart(o.rest[path], n.rest[path]); len(names) > 0 && (path == "" || was && is) {
			changes = append(changes, Change{Path: cmp.Or(path, "(schema)"), Kind: ConstraintsChanged, New: strings.Join(names, ", ")})
			differ = true
		}
	}
	for path, op := range o.props {
		np, ok := n.props[path]
		if !ok {
			if path == "" {
				continue // the root is a reference that leads nowhere on one side
			}
			changes = append(changes, Change{Path: path, Kind: FieldRemoved, Old: op.typ})
			continue
		}
		if op.typ != np.typ {
			changes = append(changes, Change{Path: path, Kind: TypeChanged, Old: op.typ, New: np.typ})
		}
		switch {
		case np.required && !op.required:
			changes = append(changes, Change{Path: path, Kind: RequiredAdded})
		case !np.required && op.required:
			changes = append(changes, Change{Path: path, Kind: RequiredLifted})
		}
		if op.def != "" && np.def != "" && op.def != np.def {
			changes = append(changes, Change{Path: path, Kind: DefaultChanged, Old: op.def, New: np.def})
		}
		listed := op.enum != nil && np.enum != nil
		if added := minus(np.enum, op.enum); listed && len(added) > 0 {
			changes = append(changes, Change{Path: path, Kind: SymbolsAdded, New: strings.Join(added, ", ")})
		}
		if gone := minus(op.enum, np.enum); listed && len(gone) > 0 {
			changes = append(changes, Change{Path: path, Kind: SymbolsRemoved, Old: strings.Join(gone, ", ")})
		}
	}
	for path, np := range n.props {
		if _, ok := o.props[path]; !ok && path != "" {
			changes = append(changes, Change{Path: path, Kind: FieldAdded, New: np.typ})
		}
	}
	// the root is no field: what changed of it is said of the schema, among the causes too, no line would show it
	for i := range changes {
		if changes[i].Path == "" {
			changes[i].Path, differ = "(schema)", true
		}
	}
	sort.SliceStable(changes, func(i, j int) bool {
		if changes[i].Path != changes[j].Path {
			return changes[i].Path < changes[j].Path
		}
		return changes[i].Kind < changes[j].Kind
	})
	if changes == nil {
		changes = []Change{}
	}
	r := &Result{Format: "JSON", Changes: changes, Unfollowed: o.unfollowed || n.unfollowed}
	r.Fields, r.General = Sequence(jsonFields(o.props), jsonFields(n.props), changes, nil)
	r.count()
	if differ {
		r.General = append(r.General, "read:"+WhyConstraints)
	}
	return r, nil
}

func union(a, b map[string]map[string]bool) map[string]bool {
	out := map[string]bool{}
	for k := range a {
		out[k] = true
	}
	for k := range b {
		out[k] = true
	}
	return out
}

// keywordsApart names the keywords that one side has and not the other, with their values.
func keywordsApart(a, b map[string]bool) []string {
	names := map[string]bool{}
	for _, pair := range [2][2]map[string]bool{{a, b}, {b, a}} {
		for kv := range pair[0] {
			if !pair[1][kv] {
				name, _, _ := strings.Cut(kv, "=")
				names[name] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(names))
}

// flattenJSON reads a schema; one that passes the limit is not read in part.
func flattenJSON(text string, refs Refs) (*jsonWalker, error) {
	var root any
	if err := json.Unmarshal([]byte(text), &root); err != nil {
		return nil, ErrUnreadable
	}
	w := &jsonWalker{root: root, refs: refs, props: map[string]jsonProp{}, rest: map[string]map[string]bool{}}
	w.walk("", root, root, false, map[string]bool{}, 0)
	if w.n > maxJSONPaths {
		return nil, fmt.Errorf("%w: more than %d paths", ErrUnreadable, maxJSONPaths)
	}
	return w, nil
}

// follow gives the schema that a $ref points to, and the document it lives in.
func (w *jsonWalker) follow(ref string, doc any) (any, any, string, bool) {
	name, frag, _ := strings.Cut(ref, "#")
	target := doc
	if name != "" {
		text, ok := w.refs[name]
		if !ok {
			return nil, nil, "", false
		}
		var d any
		if json.Unmarshal([]byte(text), &d) != nil {
			return nil, nil, "", false
		}
		target = d
	} else {
		target = w.root
		if doc != nil && name == "" {
			target = doc
		}
	}
	doc = target
	for _, part := range strings.Split(strings.TrimPrefix(frag, "/"), "/") {
		if part == "" {
			continue
		}
		part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
		switch t := target.(type) {
		case map[string]any:
			target = t[part]
		default:
			return nil, nil, "", false
		}
	}
	if target == nil {
		return nil, nil, "", false
	}
	return target, doc, ref, true
}

func typeOf(m map[string]any) string {
	var t string
	switch v := m["type"].(type) {
	case string:
		t = v
	case []any:
		var parts []string
		for _, x := range v {
			if s, ok := x.(string); ok {
				parts = append(parts, s)
			}
		}
		sort.Strings(parts)
		t = strings.Join(parts, " | ")
	}
	if t == "" {
		switch {
		case m["properties"] != nil:
			t = "object"
		case m["items"] != nil:
			t = "array"
		case m["oneOf"] != nil:
			t = "oneOf"
		case m["anyOf"] != nil:
			t = "anyOf"
		}
	}
	if f, ok := m["format"].(string); ok && t != "" {
		t += " (" + f + ")"
	}
	return t
}

// walk records the properties of a schema at path. doc is the document the schema is read in (a reference of the
// registry is another one); seen holds the references being followed, so that a cycle stops.
func (w *jsonWalker) walk(path string, node, doc any, required bool, seen map[string]bool, depth int) {
	m, ok := node.(map[string]any)
	if !ok || depth > maxDepth {
		return
	}
	if w.n++; w.n > maxJSONPaths {
		return
	}
	if ref, ok := m["$ref"].(string); ok {
		w.beside(path, m, doc)
		key := ref
		if seen[key] {
			return
		}
		if target, tdoc, _, ok := w.follow(ref, doc); ok {
			seen[key] = true
			w.walk(path, target, tdoc, required, seen, depth+1)
			delete(seen, key)
			return
		}
		w.unfollowed = true
		if path != "" {
			w.put(path, jsonProp{typ: "$ref " + ref, required: required})
		}
		return
	}
	// allOf merges: what each part says, at any depth, is said of the same object
	props := map[string]any{}
	req := map[string]bool{}
	eff := map[string]any{} // the keywords of the property itself, the first part that says one
	var elements []any
	var merge func(s map[string]any, depth int)
	merge = func(s map[string]any, depth int) {
		w.note(path, s, doc)
		if p, ok := s["properties"].(map[string]any); ok {
			for k, v := range p {
				props[k] = v
			}
		}
		if r, ok := s["required"].([]any); ok {
			for _, x := range r {
				if name, ok := x.(string); ok {
					req[name] = true
				}
			}
		}
		if items, ok := s["items"]; ok {
			elements = append(elements, items)
		}
		for _, k := range []string{"type", "format", "enum", "default", "properties", "items", "oneOf", "anyOf"} {
			v, ok := s[k]
			if !ok {
				continue
			}
			if first, has := eff[k]; !has {
				eff[k] = v
			} else if (k == "type" || k == "format" || k == "enum" || k == "default") && jsonText(first) != jsonText(v) {
				w.keep(path, "allOf."+k+"="+jsonText(v)) // two parts that differ: not merged, but not left unsaid
			}
		}
		all, _ := s["allOf"].([]any)
		for _, part := range all {
			if w.n > maxJSONPaths || depth > maxDepth {
				return
			}
			pm, ok := part.(map[string]any)
			if !ok {
				continue
			}
			if ref, ok := pm["$ref"].(string); ok {
				t, tdoc, _, ok := w.follow(ref, doc)
				w.unfollowed = w.unfollowed || !ok
				w.beside(path, pm, doc)
				if ok && !seen[ref] {
					seen[ref] = true
					w.walk(path, t, tdoc, required, seen, depth+1) // read in its own document, with its own required
					delete(seen, ref)
				}
				continue
			}
			merge(pm, depth+1)
		}
	}
	merge(m, depth)
	p := jsonProp{typ: typeOf(eff), required: required}
	p.kind, p.nullable = kindOfJSON(eff)
	if d, ok := eff["default"]; ok {
		p.def = jsonText(d)
	}
	if e, ok := eff["enum"].([]any); ok {
		for _, x := range e {
			p.enum = append(p.enum, jsonText(x))
		}
	}
	w.put(path, p)
	for _, name := range sortedKeys(props) {
		w.walk(join(path, name), props[name], doc, req[name], seen, depth+1)
	}
	for _, items := range elements {
		w.walk(path+"[]", items, doc, false, seen, depth+1)
	}
}

// besideRef are the keywords that say nothing of the data wherever a $ref stands.
var besideRef = map[string]bool{"$ref": true, "$defs": true, "definitions": true, "$id": true, "$schema": true, "$comment": true,
	"title": true, "description": true, "examples": true}

// beside keeps what stands next to a $ref: only the reference is followed, the rest is not read.
func (w *jsonWalker) beside(path string, m map[string]any, doc any) {
	for k, v := range m {
		if !besideRef[k] {
			w.keep(path, k+"="+jsonText(w.expand(v, doc, map[string]bool{}, 0)))
		}
	}
}

// note keeps the keywords of a schema that are not compared; items that is a list is one of them.
func (w *jsonWalker) note(path string, m map[string]any, doc any) {
	for k, v := range m {
		if _, one := v.(map[string]any); compared[k] && (k != "items" || one) {
			continue
		}
		w.keep(path, k+"="+jsonText(w.expand(v, doc, map[string]bool{}, 0)))
	}
}

func (w *jsonWalker) keep(path, keyword string) {
	if w.rest[path] == nil {
		w.rest[path] = map[string]bool{}
	}
	w.rest[path][keyword] = true
}

// expand is a value with what its references point to beside them, so that a definition that changes changes the value.
func (w *jsonWalker) expand(v, doc any, seen map[string]bool, depth int) any {
	if depth > maxDepth || w.n > maxJSONPaths {
		return v
	}
	switch t := v.(type) {
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = w.expand(x, doc, seen, depth+1)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[k] = w.expand(x, doc, seen, depth+1)
		}
		if ref, ok := t["$ref"].(string); ok && !seen[ref] {
			target, tdoc, _, ok := w.follow(ref, doc)
			if !ok {
				w.unfollowed = true
			} else {
				w.n++
				seen[ref] = true
				out["$target"] = w.expand(target, tdoc, seen, depth+1)
				delete(seen, ref)
			}
		}
		return out
	}
	return v
}

func (w *jsonWalker) put(path string, p jsonProp) {
	if old, ok := w.props[path]; ok {
		// a part leaves what it says nothing of as another part said it
		if p.typ == "" {
			p.typ = old.typ
		}
		if p.kind == "" {
			p.kind = old.kind
		}
		if p.def == "" {
			p.def = old.def
		}
		if p.enum == nil {
			p.enum = old.enum
		}
		p.nullable, p.required = p.nullable || old.nullable, p.required || old.required
	}
	w.props[path] = p
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// kindOfJSON says what sort of value a property holds, and whether it may be null.
func kindOfJSON(m map[string]any) (string, bool) {
	var types []string
	nullable := false
	note := func(t any) {
		if s, ok := t.(string); ok {
			if s == "null" {
				nullable = true
			} else {
				types = append(types, s)
			}
		}
	}
	if list, ok := m["type"].([]any); ok {
		for _, t := range list {
			note(t)
		}
	} else {
		note(m["type"])
	}
	branches := 0
	for _, key := range []string{"oneOf", "anyOf"} {
		list, _ := m[key].([]any)
		for _, b := range list {
			if bm, ok := b.(map[string]any); ok && bm["type"] == "null" {
				nullable = true
			} else {
				branches++
			}
		}
	}
	switch {
	case m["enum"] != nil:
		return "enum", nullable
	case len(types) > 1 || (len(types) == 0 && branches > 0):
		return "union", nullable
	}
	if f, ok := m["format"].(string); ok {
		return f, nullable
	}
	t := ""
	if len(types) == 1 {
		t = types[0]
	}
	switch {
	case t == "" && m["properties"] != nil:
		return "record", nullable
	case t == "" && m["items"] != nil:
		return "array", nullable
	case t == "object" && m["properties"] == nil && m["additionalProperties"] != nil && m["additionalProperties"] != false:
		return "map", nullable
	case t == "object":
		return "record", nullable
	case t == "" && nullable:
		return "null", nullable
	}
	return t, nullable
}

// jsonFields lists the properties by name, those of an object after it; the element of an array has no line. The values of
// a map (additionalProperties) are not walked, here or by the diff: a map is one line, with no x{} lines under it.
func jsonFields(props map[string]jsonProp) []Field {
	apart := strings.NewReplacer("[]", "\x00", ".", "\x00")
	out := []Field{}
	for path, p := range props {
		if path != "" && !strings.HasSuffix(path, "[]") {
			out = append(out, Field{Path: path, Type: p.typ, Kind: p.kind, Nullable: p.nullable, Default: p.def})
		}
	}
	sort.Slice(out, func(i, j int) bool { return apart.Replace(out[i].Path) < apart.Replace(out[j].Path) })
	return out
}
