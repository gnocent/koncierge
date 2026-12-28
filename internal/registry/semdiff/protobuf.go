package semdiff

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"slices"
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
	kind string
	of   string // the enumeration it holds, if any
	def  string // as JSON text (proto2)
	msg  string // the message it holds, if any
	// what the wire or the generated code depends on beside the type
	required bool
	oneof    string
}

type protoFile struct {
	order    []string                      // message paths, as declared
	messages map[string]map[int]protoField // message path -> number -> field
	enums    map[string][]string           // enum path -> value names
	numbers  map[string]map[string]int     // enum path -> value name -> number
	// imported marks the messages of another file that a field reaches: compared, never listed nor counted
	imported map[string]bool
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
	pf := &protoFile{messages: map[string]map[int]protoField{}, enums: map[string][]string{}, numbers: map[string]map[string]int{}, imported: map[string]bool{}}
	addEnum := func(e protoreflect.EnumDescriptor) {
		name := relative(file, e.FullName())
		if _, ok := pf.enums[name]; ok {
			return
		}
		var names []string
		numbers := map[string]int{}
		for j := 0; j < e.Values().Len(); j++ {
			v := e.Values().Get(j)
			names = append(names, string(v.Name()))
			numbers[string(v.Name())] = int(v.Number())
		}
		pf.enums[name], pf.numbers[name] = names, numbers
	}
	var addMsg func(m protoreflect.MessageDescriptor)
	addMsg = func(m protoreflect.MessageDescriptor) {
		fields := map[int]protoField{}
		pf.messages[relative(file, m.FullName())] = fields
		for j := 0; j < m.Fields().Len(); j++ {
			fd := m.Fields().Get(j)
			f := protoField{name: string(fd.Name()), typ: typeName(file, fd), kind: kindOfProto(fd), required: fd.Cardinality() == protoreflect.Required}
			if o := fd.ContainingOneof(); o != nil && !o.IsSynthetic() {
				f.oneof = string(o.Name())
			}
			held := fd
			if fd.IsMap() {
				held = fd.MapValue()
			}
			switch held.Kind() {
			case protoreflect.EnumKind:
				f.of = relative(file, held.Enum().FullName())
				if held.Enum().ParentFile().Path() != protoMain {
					addEnum(held.Enum())
				}
			case protoreflect.MessageKind, protoreflect.GroupKind:
				sub := held.Message()
				f.msg = relative(file, sub.FullName())
				if _, ok := pf.messages[f.msg]; !ok && sub.ParentFile().Path() != protoMain {
					pf.imported[f.msg] = true
					addMsg(sub)
				}
			}
			if fd.HasDefault() {
				if e := fd.DefaultEnumValue(); e != nil {
					f.def = jsonText(string(e.Name()))
				} else {
					f.def = jsonText(fd.Default().Interface())
				}
			}
			fields[int(fd.Number())] = f
		}
	}
	var walkMsgs func(msgs protoreflect.MessageDescriptors)
	walkEnums := func(enums protoreflect.EnumDescriptors) {
		for i := 0; i < enums.Len(); i++ {
			addEnum(enums.Get(i))
		}
	}
	walkMsgs = func(msgs protoreflect.MessageDescriptors) {
		for i := 0; i < msgs.Len(); i++ {
			m := msgs.Get(i)
			if m.IsMapEntry() {
				continue
			}
			pf.order = append(pf.order, relative(file, m.FullName()))
			addMsg(m)
			walkMsgs(m.Messages())
			walkEnums(m.Enums())
		}
	}
	walkMsgs(file.Messages())
	walkEnums(file.Enums())
	return pf, nil
}

func kindOfProto(fd protoreflect.FieldDescriptor) string {
	switch {
	case fd.IsMap():
		return "map"
	case fd.IsList():
		return "array"
	case fd.Kind() == protoreflect.MessageKind || fd.Kind() == protoreflect.GroupKind:
		return "record"
	}
	return fd.Kind().String()
}

// fields lists the fields by message, as declared, then by number.
func (p *protoFile) fields() []Field {
	out := []Field{}
	for _, msg := range p.order {
		for _, num := range slices.Sorted(maps.Keys(p.messages[msg])) {
			f := p.messages[msg][num]
			out = append(out, Field{Path: msg + "." + f.name, Type: f.typ, Kind: f.kind, Default: f.def})
		}
	}
	return out
}

// onFields says the change of an enumeration, or of an imported message, on the lines that hold it: neither has a line
// of its own.
func (p *protoFile) onFields(changes []Change) []Change {
	// at are the paths under which the fields of each message are read
	at := map[string][]string{}
	var reach func(msg, path string, seen map[string]bool)
	reach = func(msg, path string, seen map[string]bool) {
		if !p.imported[msg] || seen[msg] {
			return
		}
		seen[msg] = true
		at[msg] = append(at[msg], path)
		for _, num := range slices.Sorted(maps.Keys(p.messages[msg])) {
			f := p.messages[msg][num]
			reach(f.msg, path+"."+f.name, seen)
		}
	}
	for _, msg := range p.order {
		at[msg] = []string{msg}
		for _, num := range slices.Sorted(maps.Keys(p.messages[msg])) {
			f := p.messages[msg][num]
			reach(f.msg, msg+"."+f.name, map[string]bool{})
		}
	}
	var out []Change
	put := func(c Change, path string) {
		c.Path = path
		out = append(out, c)
	}
	for _, c := range changes {
		if _, ok := p.enums[c.Path]; ok {
			for _, msg := range slices.Sorted(maps.Keys(at)) {
				for _, f := range p.messages[msg] {
					for _, path := range at[msg] {
						if f.of == c.Path {
							put(c, path+"."+f.name)
						}
					}
				}
			}
		} else if msg := parentPath(c.Path); p.imported[msg] {
			for _, path := range at[msg] {
				put(c, path+strings.TrimPrefix(c.Path, msg))
			}
		} else {
			out = append(out, c)
		}
	}
	return out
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
		nf, has := n.messages[msg] // a message that is gone: every field is removed
		if !has && o.imported[msg] {
			continue // no longer reached: the field that held it says so
		}
		for num, f := range of {
			path := msg + "." + f.name
			g, ok := nf[num]
			if ok {
				at := msg + "." + g.name
				switch {
				case g.required && !f.required:
					changes = append(changes, Change{Path: at, Kind: RequiredAdded})
				case !g.required && f.required:
					changes = append(changes, Change{Path: at, Kind: RequiredLifted})
				}
				if g.oneof != f.oneof {
					changes = append(changes, Change{Path: at, Kind: ConstraintsChanged, New: "oneof"})
				}
			}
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
		of, had := o.messages[msg]
		if !had && n.imported[msg] {
			continue
		}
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
		var moved []string
		for _, v := range ov {
			if num, kept := n.numbers[name][v]; kept && num != o.numbers[name][v] {
				moved = append(moved, fmt.Sprintf("%s = %d -> %d", v, o.numbers[name][v], num))
			}
		}
		if len(moved) > 0 {
			changes = append(changes, Change{Path: name, Kind: ConstraintsChanged, New: "number " + strings.Join(moved, ", ")})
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
	r := &Result{Format: "PROTOBUF", Changes: changes}
	r.Fields, r.General = Sequence(o.fields(), n.fields(), n.onFields(changes), nil)
	r.count()
	if slices.ContainsFunc(changes, func(c Change) bool { return c.Kind == ConstraintsChanged }) {
		r.General = append(r.General, "read:"+WhyConstraints)
	}
	return r, nil
}
