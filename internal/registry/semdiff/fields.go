package semdiff

import (
	"slices"
	"strings"
)

// Field is one field of a schema, at its path. The element of an array or of a map has no line of its own, only its
// fields have one: items, then items[].sku; labels, then labels{}.value.
type Field struct {
	Path     string `json:"path"`
	Type     string `json:"type"`
	Kind     string `json:"kind,omitempty"` // a primitive, enum, record, array, map, fixed, union, or a logical type
	Nullable bool   `json:"nullable"`
	Default  string `json:"default,omitempty"` // as JSON text; absent: none
}

// The states of a line of two versions laid side by side.
const (
	Same    = "same"
	Added   = "added"
	Removed = "removed"
	Changed = "changed"
)

// Row is one field in one version, the other or both, with what changed in it and why a direction does not hold.
type Row struct {
	State   string   `json:"state"`
	Old     *Field   `json:"old,omitempty"`
	New     *Field   `json:"new,omitempty"`
	Changes []Change `json:"changes,omitempty"`
	Why     []string `json:"why,omitempty"`
}

// Fields gives the fields of a schema in the order of its text.
func Fields(format, text string, refs Refs) ([]Field, error) {
	switch strings.ToUpper(format) {
	case "AVRO", "":
		s, err := parseAvro(text, refs)
		if err != nil {
			return nil, err
		}
		return s.fields(nil, nil), nil
	case "JSON":
		w, err := flattenJSON(text, refs)
		if err != nil {
			return nil, err
		}
		return jsonFields(w.props), nil
	case "PROTOBUF":
		pf, err := flattenProto(text, refs)
		if err != nil {
			return nil, err
		}
		return pf.fields(), nil
	}
	return nil, ErrFormat
}

type avroLister struct {
	s    *avroSchema
	out  []Field
	at   map[string]bool   // paths listed
	seen map[string]bool   // records expanded: each once, as diffNamed does
	home map[string]string // where each record is expanded
	only map[string]bool   // when set, the paths that may be gone into
}

// fields lists the fields of the schema. home says where a record must be expanded, only restricts the walk.
func (s *avroSchema) fields(home map[string]string, only map[string]bool) []Field {
	l := s.lister(home, only)
	return l.out
}

func (s *avroSchema) lister(home map[string]string, only map[string]bool) *avroLister {
	l := &avroLister{s: s, out: []Field{}, at: map[string]bool{}, seen: map[string]bool{}, home: map[string]string{}, only: only}
	for k, v := range home {
		l.home[k] = v
	}
	l.walk("", s.root, "", 0)
	return l
}

func (l *avroLister) walk(path string, node any, ns string, depth int) {
	if depth > maxDepth {
		return
	}
	def, inner := l.s.deref(node, ns)
	switch v := def.(type) {
	case []any:
		for _, b := range v {
			l.walk(path, b, ns, depth+1)
		}
	case map[string]any:
		switch t, _ := v["type"].(string); t {
		case "array":
			l.walk(path+"[]", v["items"], inner, depth+1)
		case "map":
			l.walk(path+"{}", v["values"], inner, depth+1)
		case "record", "error":
			name := l.s.nameOf(v)
			if h, ok := l.home[name]; l.seen[name] || (ok && h != path) {
				return
			}
			l.seen[name], l.home[name] = true, path
			inner = nsOfName(name)
			for _, f := range fieldsOf(v) {
				p := join(path, f.name)
				if !l.at[p] {
					l.at[p] = true
					out := Field{Path: p, Type: l.s.typeString(f.typ, inner)}
					out.Kind, out.Nullable = l.s.kindOf(f.typ, inner)
					if f.hasDefault {
						out.Default = jsonText(f.def)
					}
					l.out = append(l.out, out)
				}
				if l.only == nil || l.only[p] {
					l.walk(p, f.typ, inner, depth+1)
				}
			}
		}
	}
}

// kindOf says what sort of type a field holds, and whether it may be null.
func (s *avroSchema) kindOf(node any, ns string) (string, bool) {
	def, _ := s.deref(node, ns)
	switch v := def.(type) {
	case string:
		if avroPrimitives[v] {
			return v, v == "null"
		}
	case []any:
		var others []any
		nullable := false
		for _, b := range v {
			if k, _ := s.kindOf(b, ns); k == "null" {
				nullable = true
			} else {
				others = append(others, b)
			}
		}
		if len(others) != 1 {
			return "union", nullable
		}
		k, _ := s.kindOf(others[0], ns)
		return k, nullable
	case map[string]any:
		if lt, ok := v["logicalType"].(string); ok {
			return lt, false
		}
		switch t, _ := v["type"].(string); t {
		case "error":
			return "record", false
		case "record", "enum", "fixed", "array", "map":
			return t, false
		default:
			return s.kindOf(v["type"], ns)
		}
	}
	return "", false
}

// parentPath is the path one step up: without the last name, or without the element mark.
func parentPath(path string) string {
	if p, ok := strings.CutSuffix(path, "[]"); ok {
		return p
	}
	if p, ok := strings.CutSuffix(path, "{}"); ok {
		return p
	}
	if i := strings.LastIndex(path, "."); i >= 0 {
		return path[:i]
	}
	return ""
}

// lineOf is the path itself when it has a line, else its nearest ancestor that has one, else "".
func lineOf(path string, has map[string]bool) string {
	for path != "" && !has[path] {
		path = parentPath(path)
	}
	return path
}

// Sequence lays two versions side by side: the order of the newer one, a field that went out at the place it had. A
// change or a cause whose path has no line falls on the nearest ancestor that has one; the causes that have none are
// returned apart.
func Sequence(older, newer []Field, changes []Change, breaks []Problem) ([]Row, []string) {
	// a field under another name is one line: the one that held its number is read at the new path
	renamed := map[string]string{}
	for _, c := range changes {
		if c.Kind == NameChanged || c.Kind == NumberReused {
			was, _, _ := strings.Cut(c.Old, ":")
			renamed[join(parentPath(c.Path), was)] = c.Path
		}
	}
	rows, has := map[string]*Row{}, map[string]bool{}
	for i := range newer {
		rows[newer[i].Path], has[newer[i].Path] = &Row{State: Added, New: &newer[i]}, true
	}
	oldKeys := make([]string, len(older))
	for i := range older {
		key, ok := renamed[older[i].Path]
		if !ok {
			key = older[i].Path
			for _, to := range renamed {
				if to == key { // its name went to another field: it is not the one that has it now
					key += "\x00"
					break
				}
			}
		}
		oldKeys[i], has[key] = key, true
		if r, ok := rows[key]; ok {
			r.Old, r.State = &older[i], Same
			if a, b := older[i], *r.New; a.Path != b.Path || a.Type != b.Type || a.Default != b.Default {
				r.State = Changed
			}
		} else {
			rows[key] = &Row{State: Removed, Old: &older[i]}
		}
	}

	// the lines of each parent, in order
	kids := map[string][]string{}
	up := func(key string) string { return lineOf(parentPath(key), has) }
	for _, f := range newer {
		kids[up(f.Path)] = append(kids[up(f.Path)], f.Path)
	}
	prev := map[string]string{} // the line before, among those of the same parent, in the older version
	for _, key := range oldKeys {
		p := up(key)
		if rows[key].New == nil {
			at := 0
			if before, ok := prev[p]; ok {
				at = slices.Index(kids[p], before) + 1
			}
			kids[p] = slices.Insert(kids[p], at, key)
		}
		prev[p] = key
	}

	var general []string
	for _, c := range changes {
		if key := lineOf(c.Path, has); key != "" && rows[key] != nil {
			r := rows[key]
			r.Changes = append(r.Changes, c)
			if r.State == Same {
				r.State = Changed
			}
		}
	}
	for _, b := range breaks {
		if key := lineOf(b.Path, has); key != "" && rows[key] != nil {
			if !slices.Contains(rows[key].Why, b.Why) {
				rows[key].Why = append(rows[key].Why, b.Why)
			}
			if rows[key].State == Same {
				rows[key].State = Changed
			}
		} else if !slices.Contains(general, b.Why) {
			general = append(general, b.Why)
		}
	}

	out := make([]Row, 0, len(rows))
	var emit func(parent string)
	emit = func(parent string) {
		for _, key := range kids[parent] {
			out = append(out, *rows[key])
			emit(key)
		}
	}
	emit("")
	return out, general
}
