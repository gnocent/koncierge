package decode

import (
	"context"
	"encoding/binary"
	"errors"

	"github.com/iskorotkov/avro/v2"
	"google.golang.org/protobuf/reflect/protoreflect"

	"koncierge/internal/registry"
)

// Declared says which names of a decoded message its schema declares: the fields of an Avro record, the fields of a Protobuf message.
// What the schema does not declare is a key of data (a key of an Avro or Protobuf map, whatever a Struct holds) and is no name. A JSON
// Schema declares none here. It holds the schema and walks it along the path asked: nothing is built from a message, and a schema that
// refers to itself is no matter.
type Declared struct {
	avro  []avro.Schema
	proto []protoreflect.MessageDescriptor
}

// Declared gives what the schema of a message declares. It reads the header and, for Protobuf, the index of the message; not the data.
// The error says in a sentence why it cannot be known; the caller then names nothing.
func (d *Decoder) Declared(ctx context.Context, b []byte) (*Declared, error) {
	if !HasHeader(b) {
		return nil, errors.New("the bytes do not begin with the header of the Schema Registry")
	}
	c, err := d.lookup(ctx, int(binary.BigEndian.Uint32(b[1:headerLen])))
	if err != nil {
		return nil, err
	}
	switch c.typ {
	case registry.Avro:
		return &Declared{avro: []avro.Schema{c.avro}}, nil
	case registry.Protobuf:
		path, _, err := readIndexes(b[headerLen:])
		if err != nil {
			return nil, err
		}
		md, err := message(c.file, path)
		if err != nil {
			return nil, err
		}
		return &Declared{proto: []protoreflect.MessageDescriptor{md}}, nil
	}
	return &Declared{}, nil
}

// Named says whether the last segment of a path is a name that the schema declares, every segment before it leading there: a name of a
// field, or "[]" for the elements of a list. A key of a map is not a name, nor is anything below it.
func (dc *Declared) Named(path []string) (named bool) {
	defer func() {
		if recover() != nil {
			named = false
		}
	}()
	if dc == nil || len(path) == 0 {
		return false
	}
	switch {
	case dc.avro != nil:
		cur := dc.avro
		for _, seg := range path {
			cur = avroStep(cur, seg)
			if len(cur) == 0 {
				return false
			}
		}
		return true
	case dc.proto != nil:
		return protoNamed(dc.proto[0], path)
	}
	return false
}

// avroUnfold gives the schemas that a schema may be: a reference is what it refers to, a union is its branches (the decoded JSON does not
// say the branch).
func avroUnfold(s avro.Schema, out []avro.Schema, depth int) []avro.Schema {
	if depth > 64 {
		return out
	}
	switch s.Type() {
	case avro.Ref:
		return avroUnfold(s.(*avro.RefSchema).Schema(), out, depth+1)
	case avro.Union:
		for _, t := range s.(*avro.UnionSchema).Types() {
			out = avroUnfold(t, out, depth+1)
		}
		return out
	}
	return append(out, s)
}

// avroStep goes one segment down from schemas: into a record by the name of a field, into an array by "[]". A map leads nowhere.
func avroStep(cur []avro.Schema, seg string) []avro.Schema {
	var next []avro.Schema
	for _, s := range cur {
		for _, u := range avroUnfold(s, nil, 0) {
			switch u.Type() {
			case avro.Record:
				for _, f := range u.(*avro.RecordSchema).Fields() {
					if f.Name() == seg {
						next = append(next, f.Type())
					}
				}
			case avro.Array:
				if seg == "[]" {
					next = append(next, u.(*avro.ArraySchema).Items())
				}
			}
		}
	}
	return next
}

// freeForm are the messages of Protobuf whose content is data, not declared fields.
var freeForm = map[protoreflect.FullName]bool{
	"google.protobuf.Struct": true, "google.protobuf.Value": true, "google.protobuf.ListValue": true, "google.protobuf.Any": true,
}

func protoNamed(md protoreflect.MessageDescriptor, path []string) bool {
	for i := 0; i < len(path); i++ {
		if md == nil || freeForm[md.FullName()] {
			return false
		}
		f := md.Fields().ByName(protoreflect.Name(path[i]))
		if f == nil {
			return false
		}
		if f.IsMap() { // the field is a name; the keys of its entries are data
			return i+1 == len(path)
		}
		if f.IsList() { // a list is an array in the JSON: its elements come next
			if i+1 == len(path) {
				return true
			}
			i++
			if path[i] != "[]" {
				return false
			}
		}
		if i+1 == len(path) {
			return true
		}
		md = f.Message()
	}
	return true
}
