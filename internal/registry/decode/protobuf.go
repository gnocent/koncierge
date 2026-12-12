package decode

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/bufbuild/protocompile"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"koncierge/internal/registry"
)

// mainFile is the name of the schema being read among the files it imports.
const mainFile = "schema.proto"

// maxIndexes bounds the depth of the path of a message in its file.
const maxIndexes = 16

// compileProtobuf compiles a definition and the files it imports, which the
// registry holds as references named by their import path, all in memory. The
// standard files (google/protobuf/...) come with the compiler unless the
// registry has its own.
func (d *Decoder) compileProtobuf(ctx context.Context, s registry.Schema) (protoreflect.FileDescriptor, error) {
	files := map[string]string{mainFile: foldMapEntries(s.Schema)}
	if err := d.loadProtoRefs(ctx, files, s.References, map[ref]bool{}); err != nil {
		return nil, err
	}
	comp := protocompile.Compiler{
		MaxParallelism: 1,
		Resolver: protocompile.WithStandardImports(protocompile.ResolverFunc(func(name string) (protocompile.SearchResult, error) {
			text, ok := files[name]
			if !ok {
				return protocompile.SearchResult{}, fs.ErrNotExist
			}
			return protocompile.SearchResult{Source: strings.NewReader(text)}, nil
		})),
	}
	out, err := comp.Compile(ctx, mainFile)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &invalid{err}
	}
	return out[0], nil
}

// loadProtoRefs reads the files that a schema imports, and theirs.
func (d *Decoder) loadProtoRefs(ctx context.Context, files map[string]string, refs []registry.Reference, seen map[ref]bool) error {
	for _, r := range refs {
		key := ref{Subject: r.Subject, Version: r.Version}
		if seen[key] {
			continue
		}
		if seen[key] = true; len(seen) > maxFiles {
			return &invalid{fmt.Errorf("more than %d referenced schemas", maxFiles)}
		}
		rs, err := d.reg.Version(ctx, qualified(ctx, r.Subject), r.Version)
		if err != nil {
			return err
		}
		files[r.Name] = foldMapEntries(rs.Schema)
		if err := d.loadProtoRefs(ctx, files, rs.References, seen); err != nil {
			return err
		}
	}
	return nil
}

// message finds a message of a file by its path: the index among the messages
// of the file, then among the messages nested in it, and so on.
func message(file protoreflect.FileDescriptor, path []int) (protoreflect.MessageDescriptor, error) {
	msgs := file.Messages()
	var md protoreflect.MessageDescriptor
	for depth, i := range path {
		if i < 0 || i >= msgs.Len() {
			return nil, fmt.Errorf("the schema has no message at index %d (path %v, level %d)", i, path, depth)
		}
		md = msgs.Get(i)
		msgs = md.Messages()
	}
	if md == nil {
		return nil, errors.New("the path of the message is empty")
	}
	return md, nil
}

// readIndexes reads the path of the message that Confluent puts before the
// data, and gives what follows it. A lone 0 is the first message of the file.
func readIndexes(data []byte) ([]int, []byte, error) {
	n, k := binary.Varint(data)
	if k <= 0 {
		return nil, nil, errors.New("the path of the message is cut")
	}
	data = data[k:]
	if n == 0 {
		return []int{0}, data, nil
	}
	if n < 0 || n > maxIndexes {
		return nil, nil, fmt.Errorf("the path of the message has %d levels", n)
	}
	path := make([]int, n)
	for i := range path {
		v, k := binary.Varint(data)
		if k <= 0 {
			return nil, nil, errors.New("the path of the message is cut")
		}
		path[i], data = int(v), data[k:]
	}
	return path, data, nil
}

// appendIndexes writes the path of a message the way readIndexes reads it.
func appendIndexes(dst []byte, path []int) []byte {
	if len(path) == 1 && path[0] == 0 {
		return append(dst, 0)
	}
	dst = binary.AppendVarint(dst, int64(len(path)))
	for _, i := range path {
		dst = binary.AppendVarint(dst, int64(i))
	}
	return dst
}

func readProtobuf(file protoreflect.FileDescriptor, data []byte) (string, error) {
	path, data, err := readIndexes(data)
	if err != nil {
		return "", err
	}
	md, err := message(file, path)
	if err != nil {
		return "", err
	}
	msg := dynamicpb.NewMessage(md)
	if err := (proto.UnmarshalOptions{AllowPartial: true}).Unmarshal(data, msg); err != nil {
		return "", err
	}
	// A field the schema does not know is what bytes of another schema look like
	// here: they would read as an empty message, which is a lie.
	if n, ok := unknown(msg); ok {
		return "", fmt.Errorf("the message holds fields that the schema does not know (field %d)", n)
	}
	raw, err := (protojson.MarshalOptions{UseProtoNames: true, AllowPartial: true}).Marshal(msg)
	if err != nil {
		return "", err
	}
	return indent(raw)
}

// unknown finds a field number that the schema does not know, in a message or
// in the ones it holds.
func unknown(m protoreflect.Message) (protoreflect.FieldNumber, bool) {
	if raw := m.GetUnknown(); len(raw) > 0 {
		n, _, _ := protowire.ConsumeTag(raw)
		return n, true
	}
	var found protoreflect.FieldNumber
	var ok bool
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case fd.IsMap():
			if fd.MapValue().Message() != nil {
				v.Map().Range(func(_ protoreflect.MapKey, mv protoreflect.Value) bool {
					found, ok = unknown(mv.Message())
					return !ok
				})
			}
		case fd.IsList():
			if fd.Message() != nil {
				for i := 0; i < v.List().Len() && !ok; i++ {
					found, ok = unknown(v.List().Get(i).Message())
				}
			}
		case fd.Message() != nil:
			found, ok = unknown(v.Message())
		}
		return !ok
	})
	return found, ok
}

// writeProtobuf is the opposite of readProtobuf: JSON in, the path of the
// message and its bytes out.
func writeProtobuf(file protoreflect.FileDescriptor, js []byte, path []int) ([]byte, error) {
	if len(path) == 0 {
		path = []int{0}
	}
	md, err := message(file, path)
	if err != nil {
		return nil, err
	}
	msg := dynamicpb.NewMessage(md)
	if err := (protojson.UnmarshalOptions{AllowPartial: true}).Unmarshal(js, msg); err != nil {
		// The text of protojson cites the value that it refused.
		return nil, &valueError{err, "the data does not fit the message of the schema"}
	}
	body, err := (proto.MarshalOptions{Deterministic: true, AllowPartial: true}).Marshal(msg)
	if err != nil {
		return nil, err
	}
	return append(appendIndexes(nil, path), body...), nil
}
