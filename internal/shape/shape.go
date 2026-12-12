// Package shape gives the form of a decoded message: which fields it has and of
// which kind, never what they hold. It is pure: the tree comes from the caller,
// and so does the cursor that says what the masking hides.
//
// A form is a set of (path, genre). The path is a list of segments (a name, or
// "[]" for the elements of a list: the genres of all the elements are united and
// the length of the list is not part of the form). A path that the masking covers
// has the genre Masked whatever it holds, and nothing below it: a null and a
// number that are masked have the same form. A form that goes past MaxFields or
// MaxDepth is cut, and a cut form is never equal to another.
package shape

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/masking"
)

// Genre is the kind of a field.
type Genre uint8

const (
	Text Genre = iota + 1
	Number
	Bool
	Null
	Object
	List
	Masked
)

var genreNames = [...]string{Text: "text", Number: "number", Bool: "boolean", Null: "null", Object: "object", List: "list", Masked: "masked"}

func (g Genre) String() string {
	if int(g) < len(genreNames) && genreNames[g] != "" {
		return genreNames[g]
	}
	return "masked"
}

// Elements is the segment of the elements of a list.
const Elements = "[]"

const (
	// MaxFields is the number of (path, genre) of a form.
	MaxFields = 200
	// MaxDepth is the number of levels of a form: below it, the form is cut.
	MaxDepth = 32
)

// Field is a path and the genre it has.
type Field struct {
	Path  []string
	Genre Genre
}

// Form is the form of one message: its fields in a canonical order (by path, then
// genre), and whether it was cut.
type Form struct {
	Fields []Field
	Cut    bool
}

// Cover is the cursor of the masking on a value, following the tree: Key goes to a
// member of an object, Element to the elements of a list. The three Hides say
// whether a value of that kind, here, is replaced whole (what Plan.ValueCover
// gives follows the real masking, see package masking).
type Cover interface {
	Key(name string) Cover
	Element() Cover
	HidesScalar() bool
	HidesObject() bool
	HidesArray() bool
}

// Equal says whether two forms are the same. A cut form is never equal.
func (f Form) Equal(g Form) bool {
	if f.Cut || g.Cut || len(f.Fields) != len(g.Fields) {
		return false
	}
	for i, a := range f.Fields {
		b := g.Fields[i]
		if a.Genre != b.Genre || !slices.Equal(a.Path, b.Path) {
			return false
		}
	}
	return true
}

// Of gives the form of a decoded tree (what masking.ParseJSON gives). c is the
// masking of the side, nil when nothing is masked.
func Of(v any, c Cover) Form {
	b := &builder{seen: map[string]bool{}}
	b.visit(nil, 0, v, c)
	slices.SortFunc(b.fields, compareFields)
	return Form{Fields: b.fields, Cut: b.cut}
}

func compareFields(a, b Field) int {
	if c := slices.Compare(a.Path, b.Path); c != 0 {
		return c
	}
	return int(a.Genre) - int(b.Genre)
}

type builder struct {
	fields []Field
	seen   map[string]bool
	cut    bool
}

func fieldKey(path []string, g Genre) string {
	var s strings.Builder
	s.WriteByte(byte(g))
	for _, seg := range path {
		s.WriteByte(1)
		s.WriteString(strconv.Itoa(len(seg)))
		s.WriteByte(':')
		s.WriteString(seg)
	}
	return s.String()
}

// add notes a field once. It says whether the form can take more.
func (b *builder) add(path []string, g Genre) bool {
	k := fieldKey(path, g)
	if b.seen[k] {
		return true
	}
	if len(b.fields) >= MaxFields {
		b.cut = true
		return false
	}
	b.seen[k] = true
	b.fields = append(b.fields, Field{Path: slices.Clone(path), Genre: g})
	return true
}

func (b *builder) visit(path []string, depth int, v any, c Cover) {
	if b.cut {
		return
	}
	hidden := func(f func(Cover) bool) bool { return c != nil && f(c) }
	switch t := v.(type) {
	case string:
		b.scalar(path, Text, hidden(Cover.HidesScalar))
	case bool:
		b.scalar(path, Bool, hidden(Cover.HidesScalar))
	case nil:
		b.scalar(path, Null, hidden(Cover.HidesScalar))
	case json.Number, float64, float32, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		b.scalar(path, Number, hidden(Cover.HidesScalar))
	case masking.Object:
		if hidden(Cover.HidesObject) {
			b.add(path, Masked)
			return
		}
		if !b.add(path, Object) {
			return
		}
		if len(t) > 0 && depth >= MaxDepth {
			b.cut = true
			return
		}
		for _, m := range t {
			b.visit(append(path, m.Key), depth+1, m.Value, child(c, m.Key))
		}
	case map[string]any:
		o := make(masking.Object, 0, len(t))
		for k, e := range t {
			o = append(o, masking.Member{Key: k, Value: e})
		}
		slices.SortFunc(o, func(x, y masking.Member) int { return strings.Compare(x.Key, y.Key) })
		b.visit(path, depth, o, c)
	case []any:
		if hidden(Cover.HidesArray) {
			b.add(path, Masked)
			return
		}
		if !b.add(path, List) {
			return
		}
		if len(t) > 0 && depth >= MaxDepth {
			b.cut = true
			return
		}
		var ec Cover
		if c != nil {
			ec = c.Element()
		}
		for _, e := range t {
			b.visit(append(path, Elements), depth+1, e, ec)
		}
	default:
		// A type that the decoders do not give: nothing is said of it.
		b.add(path, Masked)
	}
}

func child(c Cover, name string) Cover {
	if c == nil {
		return nil
	}
	return c.Key(name)
}

func (b *builder) scalar(path []string, g Genre, hidden bool) {
	if hidden {
		g = Masked
	}
	b.add(path, g)
}
