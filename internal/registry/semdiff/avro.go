package semdiff

import (
	"bytes"
	"cmp"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"sort"
	"strings"
)

// avroSchema is a schema read as JSON, with the named types it defines (records, enumerations, fixed) by full name.
type avroSchema struct {
	root       any
	named      map[string]map[string]any
	names      map[uintptr]string // the full name of each definition, by identity of the map
	unresolved map[string]bool    // names used and defined nowhere in the text (a reference of the registry)
}

var avroPrimitives = map[string]bool{"null": true, "boolean": true, "int": true, "long": true, "float": true, "double": true, "bytes": true, "string": true}

// parseAvro reads a schema; refs are the schemas it takes types from, whose named types are defined first.
func parseAvro(text string, refs ...Refs) (*avroSchema, error) {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var root any
	if err := dec.Decode(&root); err != nil {
		return nil, ErrUnreadable
	}
	s := &avroSchema{root: root, named: map[string]map[string]any{}, names: map[uintptr]string{}, unresolved: map[string]bool{}}
	for _, r := range refs {
		for _, name := range slices.Sorted(maps.Keys(r)) {
			var def any
			dec := json.NewDecoder(strings.NewReader(r[name]))
			dec.UseNumber()
			if dec.Decode(&def) == nil {
				s.collect(def, "", 0)
			}
		}
	}
	s.collect(root, "", 0)
	return s, nil
}

const maxDepth = 64

// fullName gives the full name of a named type and the namespace its content lives in.
func fullName(m map[string]any, ns string) (string, string) {
	name, _ := m["name"].(string)
	if i := strings.LastIndex(name, "."); i >= 0 {
		return name, name[:i]
	}
	if n, ok := m["namespace"].(string); ok {
		ns = n
	}
	if ns == "" {
		return name, ns
	}
	return ns + "." + name, ns
}

func (s *avroSchema) collect(node any, ns string, depth int) {
	if depth > maxDepth {
		return
	}
	switch v := node.(type) {
	case []any:
		for _, b := range v {
			s.collect(b, ns, depth+1)
		}
	case map[string]any:
		switch t, _ := v["type"].(string); t {
		case "record", "error":
			name, inner := fullName(v, ns)
			s.define(name, v)
			fields, _ := v["fields"].([]any)
			for _, f := range fields {
				if fm, ok := f.(map[string]any); ok {
					s.collect(fm["type"], inner, depth+1)
				}
			}
		case "enum", "fixed":
			name, _ := fullName(v, ns)
			s.define(name, v)
		case "array":
			s.collect(v["items"], ns, depth+1)
		case "map":
			s.collect(v["values"], ns, depth+1)
		default:
			s.collect(v["type"], ns, depth+1)
		}
	}
}

func (s *avroSchema) define(name string, m map[string]any) {
	s.named[name] = m
	s.names[reflect.ValueOf(m).Pointer()] = name
}

// deref gives the definition a name points to, with the namespace that its content is read in.
func (s *avroSchema) deref(node any, ns string) (any, string) {
	name, ok := node.(string)
	if !ok || avroPrimitives[name] {
		return node, ns
	}
	for _, cand := range []string{ns + "." + name, name} {
		if m, ok := s.named[cand]; ok {
			inner := ""
			if i := strings.LastIndex(cand, "."); i >= 0 {
				inner = cand[:i]
			}
			return m, inner
		}
	}
	s.unresolved[name] = true
	return node, ns
}

// typeString writes a type in a few words.
func (s *avroSchema) typeString(node any, ns string) string {
	switch v := node.(type) {
	case string:
		if avroPrimitives[v] {
			return v
		}
		if m, _ := s.deref(v, ns); m != nil {
			if mm, ok := m.(map[string]any); ok {
				return s.nameOf(mm)
			}
		}
		return v
	case []any:
		parts := make([]string, len(v))
		for i, b := range v {
			parts[i] = s.typeString(b, ns)
		}
		return strings.Join(parts, " | ")
	case map[string]any:
		switch t, _ := v["type"].(string); t {
		case "record", "error", "enum", "fixed":
			return s.nameOf(v)
		case "array":
			return "array<" + s.typeString(v["items"], ns) + ">"
		case "map":
			return "map<" + s.typeString(v["values"], ns) + ">"
		default:
			base := s.typeString(v["type"], ns)
			if lt, ok := v["logicalType"].(string); ok {
				extra := ""
				if p, ok := v["precision"]; ok {
					extra = " " + jsonText(p)
					if sc, ok := v["scale"]; ok {
						extra += "," + jsonText(sc)
					}
				}
				return base + " (" + lt + extra + ")"
			}
			if sz, ok := v["size"]; ok {
				return base + "(" + jsonText(sz) + ")"
			}
			return base
		}
	}
	return jsonText(node)
}

// nameOf gives the full name of a definition.
func (s *avroSchema) nameOf(m map[string]any) string {
	if n, ok := s.names[reflect.ValueOf(m).Pointer()]; ok {
		return n
	}
	n, _ := m["name"].(string)
	return n
}

func jsonText(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return ""
	}
	return strings.TrimSpace(buf.String())
}

type avroField struct {
	name       string
	typ        any
	def        any
	hasDefault bool
	aliases    []string
}

func fieldsOf(rec map[string]any) []avroField {
	list, _ := rec["fields"].([]any)
	out := make([]avroField, 0, len(list))
	for _, f := range list {
		m, ok := f.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		af := avroField{name: name, typ: m["type"]}
		af.def, af.hasDefault = m["default"]
		if al, ok := m["aliases"].([]any); ok {
			for _, a := range al {
				if as, ok := a.(string); ok {
					af.aliases = append(af.aliases, as)
				}
			}
		}
		out = append(out, af)
	}
	return out
}

type avroDiffer struct {
	o, n    *avroSchema
	changes []Change
	seen    map[string]bool
}

func diffAvro(older, newer string, oldRefs, newRefs Refs) (*Result, error) {
	o, err := parseAvro(older, oldRefs)
	if err != nil {
		return nil, err
	}
	n, err := parseAvro(newer, newRefs)
	if err != nil {
		return nil, err
	}
	d := &avroDiffer{o: o, n: n, seen: map[string]bool{}}
	d.diffType("", o.root, "", n.root, "", 0)
	sort.SliceStable(d.changes, func(i, j int) bool { return d.changes[i].Path < d.changes[j].Path })
	r := &Result{Format: "AVRO", Changes: d.changes}
	if r.Changes == nil {
		r.Changes = []Change{}
	}
	r.Verdict = judge(o, n)
	of := o.lister(nil, nil)
	// a record used twice is expanded in the newer version where the diff reads it: under a field both versions have
	shared := n.lister(nil, of.at)
	breaks := slices.Concat(r.Verdict.Breaks, r.Verdict.Risks)
	if r.Verdict.Partial {
		breaks = nil // a cause found beside a type that was not read may be none
	}
	r.Fields, r.General = Sequence(of.out, n.fields(shared.home, nil), r.Changes, breaks)
	r.count()
	return r, nil
}

func join(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

func (d *avroDiffer) add(path, kind, old, new string) {
	d.changes = append(d.changes, Change{Path: path, Kind: kind, Old: old, New: new})
}

// diffType compares two types at a path and goes into what they have in common.
func (d *avroDiffer) diffType(path string, ot any, ons string, nt any, nns string, depth int) {
	if depth > maxDepth {
		return
	}
	os, ns := d.o.typeString(ot, ons), d.n.typeString(nt, nns)
	odef, oin := d.o.deref(ot, ons)
	ndef, nin := d.n.deref(nt, nns)
	om, ok1 := odef.(map[string]any)
	nm, ok2 := ndef.(map[string]any)
	if ok1 && ok2 && os != ns {
		// the same container of another element: the change is the element's
		for _, c := range []struct{ kind, key, suffix string }{{"array", "items", "[]"}, {"map", "values", "{}"}} {
			if om["type"] == c.kind && nm["type"] == c.kind {
				d.diffType(path+c.suffix, om[c.key], oin, nm[c.key], nin, depth+1)
				return
			}
		}
	}
	if os != ns {
		if path == "" {
			path = "(schema)"
		}
		d.add(path, TypeChanged, os, ns)
	}
	switch {
	case ok1 && ok2 && (os == ns || om["type"] == nm["type"] && om["name"] != nil && shortName(os) == shortName(ns)):
		d.diffNamed(path, om, oin, nm, nin, depth)
	case isList(odef) && isList(ndef):
		// the branches that both have and that are named are compared in depth
		for _, ob := range odef.([]any) {
			for _, nb := range ndef.([]any) {
				if d.o.typeString(ob, ons) == d.n.typeString(nb, nns) {
					d.diffType(path, ob, ons, nb, nns, depth+1)
				}
			}
		}
	}
}

func isList(v any) bool { _, ok := v.([]any); return ok }

func (d *avroDiffer) diffNamed(path string, om map[string]any, oin string, nm map[string]any, nin string, depth int) {
	switch t, _ := nm["type"].(string); t {
	case "record", "error":
		key := d.n.nameOf(nm)
		if d.seen[key] {
			return
		}
		d.seen[key] = true
		oin, nin = nsOfName(d.o.nameOf(om)), nsOfName(d.n.nameOf(nm))
		of, nf := fieldsOf(om), fieldsOf(nm)
		byOld := map[string]avroField{}
		for _, f := range of {
			byOld[f.name] = f
		}
		byNew := map[string]avroField{}
		for _, f := range nf {
			byNew[f.name] = f
		}
		for _, f := range of {
			if _, ok := byNew[f.name]; !ok {
				d.add(join(path, f.name), FieldRemoved, d.o.typeString(f.typ, oin), "")
			}
		}
		for _, f := range nf {
			of, ok := byOld[f.name]
			if !ok {
				d.add(join(path, f.name), FieldAdded, "", d.n.typeString(f.typ, nin))
				continue
			}
			p := join(path, f.name)
			d.diffType(p, of.typ, oin, f.typ, nin, depth+1)
			switch {
			case f.hasDefault && !of.hasDefault:
				d.add(p, DefaultAdded, "", jsonText(f.def))
			case !f.hasDefault && of.hasDefault:
				d.add(p, DefaultRemoved, jsonText(of.def), "")
			case f.hasDefault && jsonText(of.def) != jsonText(f.def):
				d.add(p, DefaultChanged, jsonText(of.def), jsonText(f.def))
			}
		}
	case "fixed":
		if a, b := jsonText(om["size"]), jsonText(nm["size"]); a != b {
			d.add(cmp.Or(path, "(schema)"), TypeChanged, "fixed("+a+")", "fixed("+b+")")
		}
	case "enum":
		oldSyms, newSyms := symbols(om), symbols(nm)
		if added := minus(newSyms, oldSyms); len(added) > 0 {
			d.add(path, SymbolsAdded, "", strings.Join(added, ", "))
		}
		if gone := minus(oldSyms, newSyms); len(gone) > 0 {
			d.add(path, SymbolsRemoved, strings.Join(gone, ", "), "")
		}
	case "array":
		d.diffType(path+"[]", om["items"], oin, nm["items"], nin, depth+1)
	case "map":
		d.diffType(path+"{}", om["values"], oin, nm["values"], nin, depth+1)
	}
}

func symbols(m map[string]any) []string {
	list, _ := m["symbols"].([]any)
	out := make([]string, 0, len(list))
	for _, s := range list {
		if str, ok := s.(string); ok {
			out = append(out, str)
		}
	}
	return out
}

func minus(a, b []string) []string {
	in := map[string]bool{}
	for _, x := range b {
		in[x] = true
	}
	var out []string
	for _, x := range a {
		if !in[x] {
			out = append(out, x)
		}
	}
	return out
}

// nsOfName is the namespace of a full name: what its content is read in.
func nsOfName(name string) string {
	if i := strings.LastIndex(name, "."); i >= 0 {
		return name[:i]
	}
	return ""
}
