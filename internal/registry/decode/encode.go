package decode

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/iskorotkov/avro/v2"
	"google.golang.org/protobuf/reflect/protoreflect"

	"koncierge/internal/registry"
)

// Encode writes a JSON value in the wire format, with the schema of an
// identifier: the opposite of Decode. msg is the path of the Protobuf message
// in its file (the first one by default). The simulated clusters and the tests
// write messages this way, to have what the serializers of the registry would
// have written, and so does a message produced with a schema. Avro takes
// records, primitives, enums, arrays, maps, unions and logical types (see
// avro_logical.go); a refused value is named by its path in the JSON
// (customer.birth: ...). A JSON Schema message is validated against the schema
// (see jsonschema.go) and refused the same way.
func (d *Decoder) Encode(ctx context.Context, id int, js []byte, msg ...int) ([]byte, error) {
	c, err := d.lookup(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := d.checkMessage(ctx, id, c, js); err != nil {
		return nil, err
	}
	return c.write(id, js, msg)
}

// EncodeMessage is Encode with the Protobuf message named as Messages names it
// (empty: the first one of the file). Another type takes no name.
func (d *Decoder) EncodeMessage(ctx context.Context, id int, js []byte, name string) ([]byte, error) {
	c, err := d.lookup(ctx, id)
	if err != nil {
		return nil, err
	}
	var path []int
	if name != "" {
		if c.typ != registry.Protobuf {
			return nil, fmt.Errorf("the message %q is for a Protobuf schema, and schema %d is %s", name, id, typeName(c.typ))
		}
		for _, m := range protoMessages(c.file) {
			if m.name == name {
				path = m.path
				break
			}
		}
		if path == nil {
			return nil, fmt.Errorf("schema %d has no message named %s", id, name)
		}
	}
	if err := d.checkMessage(ctx, id, c, js); err != nil {
		return nil, err
	}
	return c.write(id, js, path)
}

// Messages lists the messages of a Protobuf schema by their qualified names
// (example.Order, example.Order.Line), the first of the file first. It is
// empty for the other types.
func (d *Decoder) Messages(ctx context.Context, id int) ([]string, error) {
	c, err := d.lookup(ctx, id)
	if err != nil {
		return nil, err
	}
	if c.typ != registry.Protobuf {
		return nil, nil
	}
	var names []string
	for _, m := range protoMessages(c.file) {
		names = append(names, m.name)
	}
	return names, nil
}

// protoMessage is a message of a file, with its path (the index among the messages of the
// file, then among those nested in it).
type protoMessage struct {
	name string
	path []int
}

// protoMessages lists the messages of a file and those nested in them, each one before
// what it holds. The entries that stand for the maps are not messages of the schema.
func protoMessages(file protoreflect.FileDescriptor) []protoMessage {
	var out []protoMessage
	var walk func(msgs protoreflect.MessageDescriptors, path []int)
	walk = func(msgs protoreflect.MessageDescriptors, path []int) {
		if len(path) >= maxIndexes {
			return
		}
		for i := range msgs.Len() {
			md := msgs.Get(i)
			if md.IsMapEntry() {
				continue
			}
			p := append(append([]int(nil), path...), i)
			out = append(out, protoMessage{string(md.FullName()), p})
			walk(md.Messages(), p)
		}
	}
	walk(file.Messages(), nil)
	return out
}

// checkMessage refuses a message that the schema does not take, before it is written: only a JSON
// Schema checks the value on its own (the others refuse it as they write it).
func (d *Decoder) checkMessage(ctx context.Context, id int, c *codec, js []byte) error {
	if c.typ != registry.JSONSchema {
		return nil
	}
	return d.checkJSON(ctx, id, c, js)
}

// write is the encoding by a codec, behind a recover: the schema comes from any writer of the registry.
func (c *codec) write(id int, js []byte, msg []int) (out []byte, err error) {
	defer func() {
		if p := recover(); p != nil {
			out, err = nil, fmt.Errorf("writing it failed (%v)", p)
		}
	}()
	out = binary.BigEndian.AppendUint32([]byte{magic}, uint32(id))
	switch c.typ {
	case registry.Avro:
		dec := json.NewDecoder(bytes.NewReader(js))
		dec.UseNumber()
		var v any
		if err := dec.Decode(&v); err != nil {
			// A syntax error says the character that it found, which is the data.
			return nil, &valueError{fmt.Errorf("the data is not JSON: %w", err), "the data is not JSON"}
		}
		if _, err := dec.Token(); !errors.Is(err, io.EOF) {
			return nil, errors.New("the data is not JSON: there is text after the value")
		}
		w := avro.NewWriter(nil, 256)
		if err := writeAvro(w, c.avro, v, ""); err != nil {
			return nil, err
		}
		return append(out, w.Buffer()...), nil
	case registry.Protobuf:
		body, err := writeProtobuf(c.file, js, msg)
		if err != nil {
			return nil, err
		}
		return append(out, body...), nil
	case registry.JSONSchema:
		if !json.Valid(js) {
			return nil, errors.New("the data is not JSON")
		}
		return append(out, js...), nil
	}
	return nil, fmt.Errorf("the type %s is not written", c.typ)
}
