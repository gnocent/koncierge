package decode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/iskorotkov/avro/v2"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"

	"koncierge/internal/registry"
)

// The codes of a refusal.
const (
	RefusalMissing = "missing"
	RefusalUnknown = "unknown"
	RefusalValue   = "value"
)

// maxExpectedValues is the most values of a list that Expected gives.
const maxExpectedValues = 100

// MaxRefusals is the most refusals that Refusals gives: it only counts the others.
const MaxRefusals = 50

// refusals gathers what Refusals gives, and counts the rest without building it.
type refusals struct {
	ctx  context.Context
	out  []Refusal
	more int
}

func (w *refusals) full() bool { return len(w.out) >= MaxRefusals }

func (w *refusals) add(build func() Refusal) {
	if w.full() {
		w.more++
		return
	}
	w.out = append(w.out, build())
}

// member and item are the path of what is in an object or an array, not written once no refusal is kept.
func (w *refusals) member(at, name string) string {
	if w.full() {
		return ""
	}
	return sub(at, name)
}

func (w *refusals) item(at string, i int) string {
	if w.full() {
		return ""
	}
	return at + "[" + strconv.Itoa(i) + "]"
}

// Refusal is one field that a schema does not take.
type Refusal struct {
	// Path is where the field is in the JSON (a.b[2].c), empty for the value itself or when it is not known.
	// SafePath is Path without the names that the author wrote (map keys, properties unknown to the schema).
	Path, SafePath string
	Code           string
	// Expected is the type, or the values taken, each one written as JSON ("EUR", "GBP"); empty when not known.
	Expected string
	// Detail is the reason, which may cite the value that was written; Safe is the reason without it.
	Detail, Safe string
}

// Refusals lists every field that the schema does not take in a message that Encode refuses: Encode
// only names the first, which is the first here too. name is as for EncodeMessage. It gives the first
// MaxRefusals of them and how many more there are; none when the refusal is of no field (the data is not
// JSON, the registry does not answer) or when ctx ends before the walk does.
func (d *Decoder) Refusals(ctx context.Context, id int, js []byte, name string) (out []Refusal, more int) {
	c, err := d.lookup(ctx, id)
	if err != nil || (name != "" && c.typ != registry.Protobuf) {
		return nil, 0
	}
	// The schema comes from any writer of the registry, as for the encoding.
	defer func() {
		if recover() != nil {
			out, more = nil, 0
		}
	}()
	dec := json.NewDecoder(bytes.NewReader(js))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return nil, 0
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, 0
	}
	w := &refusals{ctx: ctx}
	switch c.typ {
	case registry.Avro:
		w.avro(c.avro, v, "")
	case registry.JSONSchema:
		d.jsonRefusals(ctx, id, c, v, w)
	case registry.Protobuf:
		// protojson stops at the first fault and does not say its path.
		var fault *valueError
		if _, err := d.EncodeMessage(ctx, id, js, name); errors.As(err, &fault) {
			w.add(func() Refusal { return Refusal{Code: RefusalValue, Detail: fault.Error(), Safe: fault.redacted} })
		}
	}
	if ctx.Err() != nil {
		return nil, 0
	}
	return w.out, w.more
}

func (d *Decoder) jsonRefusals(ctx context.Context, id int, c *codec, v any, w *refusals) {
	sch, err := d.jsonSchemaOf(ctx, id, c)
	if err != nil {
		return
	}
	var ve *jsonschema.ValidationError
	if !errors.As(sch.Validate(v), &ve) {
		return
	}
	names := c.json.names
	for _, l := range orderedLeaves(sch, v, ve) {
		if ctx.Err() != nil {
			return
		}
		// The library names all the missing or unwanted properties of an object in one error.
		switch k := l.ErrorKind.(type) {
		case *kind.Required:
			for _, m := range k.Missing {
				w.add(func() Refusal {
					at := sub(pathIn(v, l.InstanceLocation, names), m)
					return refusal(&fieldError{at, "missing, and the schema requires it"}, RefusalMissing, "")
				})
			}
		case *kind.AdditionalProperties:
			for _, p := range k.Properties {
				w.add(func() Refusal {
					at := sub(pathIn(v, l.InstanceLocation, names), names.path(p))
					return refusal(&fieldError{at, "additional property, which the schema does not allow"}, RefusalUnknown, "")
				})
			}
		default:
			w.add(func() Refusal {
				expected := ""
				switch k := k.(type) {
				case *kind.Type:
					expected = strings.Join(k.Want, ", ")
				case *kind.Enum:
					expected = expectedValues(k.Want)
				case *kind.Const:
					expected = expectedValues([]any{k.Want})
				case *kind.Format:
					expected = k.Want
				}
				return refusal(faultOf(l, v, names), RefusalValue, expected)
			})
		}
	}
}

func refusal(f *fieldError, code, expected string) Refusal {
	return Refusal{Path: marks.Replace(f.path), SafePath: hidden(f.path), Code: code, Expected: expected,
		Detail: marks.Replace(f.msg), Safe: hidden(f.msg)}
}

// avro walks the records, arrays, maps and the unions of one branch besides null; anything else is
// refused or taken as a whole, by writeAvro into a buffer that is thrown away.
func (w *refusals) avro(s avro.Schema, v any, at string) {
	if w.ctx.Err() != nil {
		return
	}
	if logicalOf(s) == nil {
		switch t := s.(type) {
		case *avro.RefSchema:
			w.avro(t.Schema(), v, at)
			return
		case *avro.RecordSchema:
			if m, ok := v.(map[string]any); ok {
				w.record(t, m, at)
				return
			}
		case *avro.ArraySchema:
			if items, ok := v.([]any); ok {
				for i, it := range items {
					w.avro(t.Items(), it, w.item(at, i))
				}
				return
			}
		case *avro.MapSchema:
			if m, ok := v.(map[string]any); ok {
				for _, k := range slices.Sorted(maps.Keys(m)) {
					w.avro(t.Values(), m[k], w.member(at, authored(k)))
				}
				return
			}
		case *avro.UnionSchema:
			if b := onlyBranch(t); b != nil && v != nil {
				w.avro(b, v, at)
				return
			}
		}
	}
	var f *fieldError
	if errors.As(writeAvro(avro.NewWriter(nil, 0), s, v, at), &f) {
		w.add(func() Refusal { return refusal(f, RefusalValue, avroExpected(s)) })
	}
}

func (w *refusals) record(s *avro.RecordSchema, m map[string]any, at string) {
	fields := s.Fields()
	for _, k := range slices.Sorted(maps.Keys(m)) {
		if !slices.ContainsFunc(fields, func(f *avro.Field) bool { return f.Name() == k }) {
			w.add(func() Refusal {
				return refusal(&fieldError{sub(at, authored(k)), "not a field of the schema"}, RefusalUnknown, "")
			})
		}
	}
	for _, f := range fields {
		v, set := m[f.Name()]
		if !set {
			if !f.HasDefault() {
				w.add(func() Refusal {
					return refusal(&fieldError{sub(at, f.Name()), "missing, and the schema gives no default"}, RefusalMissing, avroExpected(f.Type()))
				})
				continue
			}
			v = plain(f.Default(), f.Type())
		}
		w.avro(f.Type(), v, w.member(at, f.Name()))
	}
}

// onlyBranch is the branch of a union that has one besides null, or nil.
func onlyBranch(u *avro.UnionSchema) avro.Schema {
	var only avro.Schema
	for _, t := range u.Types() {
		if t.Type() == avro.Null {
			continue
		}
		if only != nil {
			return nil
		}
		only = t
	}
	return only
}

// avroExpected says what a schema takes: a type, or the symbols of an enum.
func avroExpected(s avro.Schema) string {
	// A duration has no form of its own: it is written as the fixed that it is.
	if l := logicalOf(s); l != nil && l.Type() != avro.Duration {
		return string(l.Type())
	}
	switch t := s.(type) {
	case *avro.RefSchema:
		return avroExpected(t.Schema())
	case *avro.EnumSchema:
		values := make([]any, len(t.Symbols()))
		for i, v := range t.Symbols() {
			values[i] = v
		}
		return expectedValues(values)
	case *avro.UnionSchema:
		if b := onlyBranch(t); b != nil {
			return avroExpected(b)
		}
		return branchNames(t.Types())
	}
	switch s.Type() {
	case avro.Record, avro.Map:
		return "object"
	case avro.Bytes, avro.Fixed:
		return "base64"
	}
	return string(s.Type())
}

// expectedValues writes the values of a list as JSON, which tells them apart from the name of a type.
func expectedValues(values []any) string {
	texts := make([]string, 0, min(len(values), maxExpectedValues))
	for _, v := range values[:cap(texts)] {
		b, err := marshal(v)
		if err != nil {
			return ""
		}
		texts = append(texts, string(b))
	}
	return strings.Join(texts, ", ")
}
