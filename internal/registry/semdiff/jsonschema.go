package semdiff

import (
	"encoding/json"
	"sort"
	"strings"
)

// A JSON Schema is compared by what each of its properties is, at its path: the type, the format, the values of an
// enumeration, whether it is required. Local references ($defs, definitions, #/...) and those that the registry gives
// are followed; the result carries no verdict, because the rules of the levels are not written in a specification that
// this package can follow (the registry's "Test" judges).

type jsonProp struct {
	typ      string
	required bool
	enum     []string
}

type jsonWalker struct {
	root  any
	refs  Refs
	props map[string]jsonProp
	n     int
}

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
	for path, op := range o {
		np, ok := n[path]
		if !ok {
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
		if added := minus(np.enum, op.enum); len(added) > 0 {
			changes = append(changes, Change{Path: path, Kind: SymbolsAdded, New: strings.Join(added, ", ")})
		}
		if gone := minus(op.enum, np.enum); len(gone) > 0 {
			changes = append(changes, Change{Path: path, Kind: SymbolsRemoved, Old: strings.Join(gone, ", ")})
		}
	}
	for path, np := range n {
		if _, ok := o[path]; !ok {
			changes = append(changes, Change{Path: path, Kind: FieldAdded, New: np.typ})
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
	return &Result{Format: "JSON", Changes: changes, FieldsOld: len(o), FieldsNew: len(n), Summary: summarize(changes, len(n))}, nil
}

func flattenJSON(text string, refs Refs) (map[string]jsonProp, error) {
	var root any
	if err := json.Unmarshal([]byte(text), &root); err != nil {
		return nil, ErrUnreadable
	}
	w := &jsonWalker{root: root, refs: refs, props: map[string]jsonProp{}}
	w.walk("", root, root, false, map[string]bool{}, 0)
	return w.props, nil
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
	if !ok || depth > maxDepth || w.n > maxJSONPaths {
		return
	}
	if ref, ok := m["$ref"].(string); ok {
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
		if path != "" {
			w.put(path, jsonProp{typ: "$ref " + ref, required: required})
		}
		return
	}
	// allOf merges: what each part says is said of the same object
	props := map[string]any{}
	req := map[string]bool{}
	merge := func(s map[string]any) {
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
	}
	merge(m)
	if all, ok := m["allOf"].([]any); ok {
		for _, part := range all {
			pm, ok := part.(map[string]any)
			if !ok {
				continue
			}
			if ref, ok := pm["$ref"].(string); ok {
				if t, tdoc, _, ok := w.follow(ref, doc); ok && !seen[ref] {
					seen[ref] = true
					w.walk(path, t, tdoc, required, seen, depth+1) // read in its own document, with its own required
					delete(seen, ref)
				}
				continue
			}
			merge(pm)
		}
	}
	if path != "" {
		p := jsonProp{typ: typeOf(m), required: required}
		if e, ok := m["enum"].([]any); ok {
			for _, x := range e {
				p.enum = append(p.enum, jsonText(x))
			}
		}
		w.put(path, p)
	}
	for _, name := range sortedKeys(props) {
		w.walk(join(path, name), props[name], doc, req[name], seen, depth+1)
	}
	if items, ok := m["items"]; ok {
		w.walk(path+"[]", items, doc, false, seen, depth+1)
	}
}

func (w *jsonWalker) put(path string, p jsonProp) {
	w.n++
	if old, ok := w.props[path]; ok && p.typ == "" {
		p.typ = old.typ // a part that says nothing of the type leaves what another said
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
