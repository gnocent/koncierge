package semdiff

import (
	"cmp"
	"slices"
	"strings"
)

// The reasons why a direction does not hold, after the prefix "backward:" or "forward:". They follow the section
// "Schema Resolution" of the Avro specification (avro.apache.org/docs/1.11.1/specification).
const (
	WhyNoDefault = "field_without_default" // the reader has a field the writer lacks, and no default for it
	WhyType      = "type_not_readable"     // the type that was written is not one the reader accepts
	WhySymbol    = "symbol_unknown"        // a symbol that was written is unknown to the reader, which has no default symbol
	WhyName      = "name_differs"          // a record, an enumeration or a fixed that do not have the same name
	WhySize      = "size_differs"          // a fixed that does not have the same size
	WhyBranch    = "union_branch_unreadable"
)

// WhyLogical, after the prefix "read:": the logical type is another one, so the values written are misread. The registry
// does not refuse it.
const WhyLogical = "logical_type_differs"

// promotions: what a reader of the second type accepts from a writer of the first (and the same type, always).
var promotions = map[string][]string{
	"int":    {"long", "float", "double"},
	"long":   {"float", "double"},
	"float":  {"double"},
	"string": {"bytes"},
	"bytes":  {"string"},
}

// judge says what the change from older to newer means for the levels: BACKWARD is the newer schema reading the data
// the older wrote, FORWARD the older reading the newer's. Both are judged on the specification only; the registry
// itself, on "Test", has the last word.
func judge(older, newer *avroSchema) *Verdict {
	v := &Verdict{}
	back := &resolver{reader: newer, writer: older, seen: map[string]bool{}}
	back.resolve("", newer.root, "", older.root, "", 0)
	fwd := &resolver{reader: older, writer: newer, seen: map[string]bool{}}
	fwd.resolve("", older.root, "", newer.root, "", 0)
	v.Backward, v.Forward = len(back.problems) == 0, len(fwd.problems) == 0
	v.Full = v.Backward && v.Forward
	for _, p := range back.problems {
		v.Breaks = append(v.Breaks, Problem{Path: p.Path, Why: "backward:" + p.Why})
	}
	for _, p := range fwd.problems {
		v.Breaks = append(v.Breaks, Problem{Path: p.Path, Why: "forward:" + p.Why})
	}
	for _, p := range append(back.risks, fwd.risks...) {
		if p.Why = "read:" + p.Why; !slices.Contains(v.Risks, p) {
			v.Risks = append(v.Risks, p)
		}
	}
	v.Partial = len(older.unresolved)+len(newer.unresolved) > 0
	return v
}

type resolver struct {
	reader, writer *avroSchema
	problems       []Problem
	risks          []Problem
	seen           map[string]bool
}

func (r *resolver) fail(path, why string) {
	if path == "" {
		path = "(schema)"
	}
	p := Problem{Path: path, Why: why}
	if !slices.Contains(r.problems, p) { // each branch of a union that is not read says the same thing once
		r.problems = append(r.problems, p)
	}
}

// resolve checks that the reader's type accepts what the writer's wrote.
func (r *resolver) resolve(path string, rt any, rns string, wt any, wns string, depth int) {
	if depth > maxDepth {
		return
	}
	rd, rin := r.reader.deref(rt, rns)
	wd, win := r.writer.deref(wt, wns)
	if a, b := logical(rd), logical(wd); !isList(rd) && !isList(wd) && a != b && (a != "" && b != "" || strings.HasPrefix(a+b, "decimal")) {
		at := cmp.Or(path, "(schema)")
		r.risks = append(r.risks, Problem{Path: at, Why: WhyLogical})
	}
	rdef, wdef := rd, wd // a branch is matched against the whole definition, which says its logical type
	rd, wd = simple(rd), simple(wd)

	// a union written: every branch must be readable; a union read: the branch of the writer's type must be there
	if wl, ok := wd.([]any); ok {
		for _, b := range wl {
			if !r.accepts(path, rdef, rin, b, win, depth) {
				r.fail(path, WhyBranch)
			}
		}
		return
	}
	if rl, ok := rd.([]any); ok {
		for _, b := range rl {
			if r.accepts(path, b, rin, wdef, win, depth) {
				return
			}
		}
		r.fail(path, WhyType)
		return
	}
	switch rv := rd.(type) {
	case string: // a primitive (or a name that nothing defines)
		wv, ok := wd.(string)
		if !ok {
			r.fail(path, WhyType)
			return
		}
		if rv == wv {
			return
		}
		for _, to := range promotions[wv] {
			if to == rv {
				return
			}
		}
		r.fail(path, WhyType)
	case map[string]any:
		wm, ok := wd.(map[string]any)
		if !ok {
			r.fail(path, WhyType)
			return
		}
		r.resolveNamed(path, rv, rin, wm, win, depth)
	}
}

// simple turns {"type": "string"} into "string": a definition with nothing of its own.
func simple(v any) any {
	if m, ok := v.(map[string]any); ok {
		switch t, _ := m["type"].(string); t {
		case "record", "error", "enum", "fixed", "array", "map", "":
		default:
			return t
		}
	}
	return v
}

// logical is the logical type of a definition, with the size of a decimal; "" when it declares none.
func logical(def any) string {
	m, _ := def.(map[string]any)
	t, _ := m["logicalType"].(string)
	if t == "decimal" {
		scale := jsonText(m["scale"])
		if m["scale"] == nil {
			scale = "0"
		}
		t += " " + jsonText(m["precision"]) + "," + scale
	}
	return t
}

// accepts is resolve without the report; the risks of a branch that is read are kept.
func (r *resolver) accepts(path string, rt any, rns string, wt any, wns string, depth int) bool {
	sub := &resolver{reader: r.reader, writer: r.writer, seen: r.seen}
	sub.resolve(path, rt, rns, wt, wns, depth+1)
	if len(sub.problems) > 0 {
		return false
	}
	r.risks = append(r.risks, sub.risks...)
	return true
}

func (r *resolver) resolveNamed(path string, rm map[string]any, rns string, wm map[string]any, wns string, depth int) {
	rkind, _ := rm["type"].(string)
	wkind, _ := wm["type"].(string)
	if rkind == "error" {
		rkind = "record"
	}
	if wkind == "error" {
		wkind = "record"
	}
	if rkind != wkind {
		r.fail(path, WhyType)
		return
	}
	switch rkind {
	case "array":
		r.resolve(path+"[]", rm["items"], rns, wm["items"], wns, depth+1)
	case "map":
		r.resolve(path+"{}", rm["values"], rns, wm["values"], wns, depth+1)
	case "fixed":
		if !r.sameName(rm, wm) {
			r.fail(path, WhyName)
		} else if jsonText(rm["size"]) != jsonText(wm["size"]) {
			r.fail(path, WhySize)
		}
	case "enum":
		if !r.sameName(rm, wm) {
			r.fail(path, WhyName)
			return
		}
		if _, ok := rm["default"]; ok {
			return
		}
		if len(minus(symbols(wm), symbols(rm))) > 0 {
			r.fail(path, WhySymbol)
		}
	case "record":
		if !r.sameName(rm, wm) {
			r.fail(path, WhyName)
			return
		}
		key := r.reader.nameOf(rm) + "<-" + r.writer.nameOf(wm)
		if r.seen[key] {
			return
		}
		r.seen[key] = true
		rns, wns = nsOfName(r.reader.nameOf(rm)), nsOfName(r.writer.nameOf(wm))
		wf := fieldsOf(wm)
		for _, f := range fieldsOf(rm) {
			var match *avroField
			for i := range wf {
				if wf[i].name == f.name || contains(f.aliases, wf[i].name) {
					match = &wf[i]
					break
				}
			}
			p := join(path, f.name)
			if match == nil {
				if !f.hasDefault {
					r.fail(p, WhyNoDefault)
				}
				continue
			}
			r.resolve(p, f.typ, rns, match.typ, wns, depth+1)
		}
	}
}

// sameName: the unqualified names are the same, or an alias of the reader has that of the writer.
func (r *resolver) sameName(rm, wm map[string]any) bool {
	wn := shortName(r.writer.nameOf(wm))
	if shortName(r.reader.nameOf(rm)) == wn {
		return true
	}
	al, _ := rm["aliases"].([]any)
	return slices.ContainsFunc(al, func(a any) bool { s, ok := a.(string); return ok && shortName(s) == wn })
}

// shortName is a name without its namespace.
func shortName(name string) string { return name[strings.LastIndex(name, ".")+1:] }

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
