package semdiff

import (
	"context"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bufbuild/protocompile"
	"google.golang.org/protobuf/reflect/protoreflect"

	"koncierge/internal/registry/decode"
)

// A Protobuf schema is compared by its messages (by qualified name) and, in each, its fields by number: what the wire
// carries is the number, so a field is the same field when it has the same number, whatever its name. No verdict: the
// rules of the levels for Protobuf are not taken from a specification here.

type protoField struct {
	name string
	typ  string
}

type protoFile struct {
	messages map[string]map[int]protoField // message path -> number -> field
	enums    map[string][]string           // enum path -> value names
}

const protoMain = "schema.proto"

func compileProto(text string, refs Refs) (protoreflect.FileDescriptor, error) {
	files := map[string]string{protoMain: decode.FoldMapEntries(text)}
	for name, t := range refs {
		files[name] = decode.FoldMapEntries(t)
	}
	comp := protocompile.Compiler{
		MaxParallelism: 1,
		Resolver: protocompile.WithStandardImports(protocompile.ResolverFunc(func(name string) (protocompile.SearchResult, error) {
			t, ok := files[name]
			if !ok {
				return protocompile.SearchResult{}, fs.ErrNotExist
			}
			return protocompile.SearchResult{Source: strings.NewReader(t)}, nil
		})),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := comp.Compile(ctx, protoMain)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnreadable, err)
	}
	return out[0], nil
}

func relative(file protoreflect.FileDescriptor, full protoreflect.FullName) string {
	return strings.TrimPrefix(string(full), string(file.Package())+".")
}

func typeName(file protoreflect.FileDescriptor, fd protoreflect.FieldDescriptor) string {
	var t string
	switch {
	case fd.IsMap():
		t = "map<" + fd.MapKey().Kind().String() + ", " + valueName(file, fd.MapValue()) + ">"
		return t
	default:
		t = valueName(file, fd)
	}
	if fd.IsList() {
		t = "repeated " + t
	}
	return t
}

func valueName(file protoreflect.FileDescriptor, fd protoreflect.FieldDescriptor) string {
	switch fd.Kind() {
	case protoreflect.MessageKind, protoreflect.GroupKind:
		return relative(file, fd.Message().FullName())
	case protoreflect.EnumKind:
		return relative(file, fd.Enum().FullName())
	}
	return fd.Kind().String()
}

func flattenProto(text string, refs Refs) (*protoFile, error) {
	file, err := compileProto(text, refs)
	if err != nil {
		return nil, err
	}
	pf := &protoFile{messages: map[string]map[int]protoField{}, enums: map[string][]string{}}
	var walkMsgs func(msgs protoreflect.MessageDescriptors)
	var walkEnums func(enums protoreflect.EnumDescriptors)
	walkEnums = func(enums protoreflect.EnumDescriptors) {
		for i := 0; i < enums.Len(); i++ {
			e := enums.Get(i)
			var names []string
			for j := 0; j < e.Values().Len(); j++ {
				names = append(names, string(e.Values().Get(j).Name()))
			}
			pf.enums[relative(file, e.FullName())] = names
		}
	}
	walkMsgs = func(msgs protoreflect.MessageDescriptors) {
		for i := 0; i < msgs.Len(); i++ {
			m := msgs.Get(i)
			if m.IsMapEntry() {
				continue
			}
			fields := map[int]protoField{}
			for j := 0; j < m.Fields().Len(); j++ {
				fd := m.Fields().Get(j)
				fields[int(fd.Number())] = protoField{name: string(fd.Name()), typ: typeName(file, fd)}
			}
			pf.messages[relative(file, m.FullName())] = fields
			walkMsgs(m.Messages())
			walkEnums(m.Enums())
		}
	}
	walkMsgs(file.Messages())
	walkEnums(file.Enums())
	return pf, nil
}

func (p *protoFile) count() int {
	n := 0
	for _, f := range p.messages {
		n += len(f)
	}
	return n
}

func diffProtobuf(older, newer string, oldRefs, newRefs Refs) (*Result, error) {
	o, err := flattenProto(older, oldRefs)
	if err != nil {
		return nil, err
	}
	n, err := flattenProto(newer, newRefs)
	if err != nil {
		return nil, err
	}
	var changes []Change
	for msg, of := range o.messages {
		nf := n.messages[msg] // a message that is gone: every field is removed
		for num, f := range of {
			path := msg + "." + f.name
			g, ok := nf[num]
			switch {
			case !ok:
				changes = append(changes, Change{Path: path, Kind: FieldRemoved, Old: f.typ})
			case g.name != f.name && g.typ == f.typ:
				changes = append(changes, Change{Path: msg + "." + g.name, Kind: NameChanged, Old: f.name, New: g.name})
			case g.name != f.name:
				changes = append(changes, Change{Path: msg + "." + g.name, Kind: NumberReused, Old: f.name + ": " + f.typ + " = " + strconv.Itoa(num), New: g.name + ": " + g.typ})
			case g.typ != f.typ:
				changes = append(changes, Change{Path: path, Kind: TypeChanged, Old: f.typ, New: g.typ})
			}
		}
	}
	for msg, nf := range n.messages {
		of := o.messages[msg]
		for num, g := range nf {
			if _, ok := of[num]; !ok {
				changes = append(changes, Change{Path: msg + "." + g.name, Kind: FieldAdded, New: g.typ})
			}
		}
	}
	for name, ov := range o.enums {
		nv, ok := n.enums[name]
		if !ok {
			continue
		}
		if added := minus(nv, ov); len(added) > 0 {
			changes = append(changes, Change{Path: name, Kind: SymbolsAdded, New: strings.Join(added, ", ")})
		}
		if gone := minus(ov, nv); len(gone) > 0 {
			changes = append(changes, Change{Path: name, Kind: SymbolsRemoved, Old: strings.Join(gone, ", ")})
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
	return &Result{Format: "PROTOBUF", Changes: changes, FieldsOld: o.count(), FieldsNew: n.count(), Summary: summarize(changes, n.count())}, nil
}
