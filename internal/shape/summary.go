package shape

import (
	"slices"
	"strconv"
	"strings"
)

// MaxChanges is how many changes a structure lists.
const MaxChanges = 1000

// Summary is the forms of the messages of a reading, kept as a dictionary: the
// fields met, the distinct shapes (a shape is a set of fields), and for each
// partition where the shape changed from one message to the next. It keeps no
// form per message and no text.
type Summary struct {
	fields   []Field
	fieldIdx map[string]int
	shapes   []Shape
	shapeIdx map[string]int
	last     map[int32]int
	trans    []Transition
}

// Shape is a set of fields, as indexes in the dictionary, ascending. A cut form is
// a shape of its own each time it is met, and says so.
type Shape struct {
	Fields []int
	Cut    bool
}

// Transition is a message whose shape is not the one of the message before it in
// its partition.
type Transition struct {
	Partition int32
	Offset    int64
	From, To  int
}

func NewSummary() *Summary {
	return &Summary{fieldIdx: map[string]int{}, shapeIdx: map[string]int{}, last: map[int32]int{}}
}

func (s *Summary) field(f Field) int {
	k := fieldKey(f.Path, f.Genre)
	i, ok := s.fieldIdx[k]
	if !ok {
		i = len(s.fields)
		s.fields = append(s.fields, f)
		s.fieldIdx[k] = i
	}
	return i
}

func (s *Summary) shape(fields []int, cut bool) int {
	var k strings.Builder
	for _, f := range fields {
		k.WriteString(strconv.Itoa(f))
		k.WriteByte(',')
	}
	if !cut {
		if i, ok := s.shapeIdx[k.String()]; ok {
			return i
		}
	}
	i := len(s.shapes)
	s.shapes = append(s.shapes, Shape{Fields: fields, Cut: cut})
	if !cut {
		s.shapeIdx[k.String()] = i
	}
	return i
}

// Add notes the form of the message at offset of partition, in the order the
// partition is read, and gives its shape.
func (s *Summary) Add(partition int32, offset int64, f Form) int {
	ids := make([]int, len(f.Fields))
	for i, x := range f.Fields {
		ids[i] = s.field(x)
	}
	slices.Sort(ids)
	sh := s.shape(ids, f.Cut)
	if prev, ok := s.last[partition]; ok && prev != sh {
		s.trans = append(s.trans, Transition{partition, offset, prev, sh})
	}
	s.last[partition] = sh
	return sh
}

// Merge adds what o noted. The partitions of o are not the ones of s (a partition
// is read in one go): if they were, the change between the last message of s and
// the first of o would not be seen.
func (s *Summary) Merge(o *Summary) {
	fmap := make([]int, len(o.fields))
	for i, f := range o.fields {
		fmap[i] = s.field(f)
	}
	smap := make([]int, len(o.shapes))
	for i, sh := range o.shapes {
		ids := make([]int, len(sh.Fields))
		for j, f := range sh.Fields {
			ids[j] = fmap[f]
		}
		slices.Sort(ids)
		smap[i] = s.shape(ids, sh.Cut)
	}
	for _, t := range o.trans {
		s.trans = append(s.trans, Transition{t.Partition, t.Offset, smap[t.From], smap[t.To]})
	}
	for p, sh := range o.last {
		if _, ok := s.last[p]; !ok {
			s.last[p] = smap[sh]
		}
	}
}

// Retype is a path that is in both shapes with other genres.
type Retype struct {
	Path     []string
	From, To []Genre
}

// Change is what differs between the two shapes of a Transition: the fields of
// the paths that only one has, and the paths whose genres differ.
type Change struct {
	Partition int32
	Offset    int64
	From, To  int
	Added     []int
	Removed   []int
	Retyped   []Retype
}

// Structure is what a reading says of the forms of its messages.
type Structure struct {
	Fields  []Field
	Shapes  []Shape
	Changes []Change
	// ChangesMore is how many changes were left out past MaxChanges.
	ChangesMore int
}

// Structure gives the dictionary and the changes, in the order they were met.
func (s *Summary) Structure() Structure {
	st, _ := s.StructureMap()
	return st
}

// StructureMap is Structure with where each shape that Add gave went in it: the
// names of a variable object are folded, and shapes that become the same are one.
func (s *Summary) StructureMap() (Structure, []int) { return s.StructureMapKeeping(nil) }

// StructureMapKeeping is StructureMap that does not fold an object whose children keep says are all declared by a schema.
func (s *Summary) StructureMapKeeping(keep func(path []string) bool) (Structure, []int) {
	s, smap := s.collapsed(keep)
	if smap == nil {
		smap = make([]int, len(s.shapes))
		for i := range smap {
			smap[i] = i
		}
	}
	st := Structure{Fields: slices.Clone(s.fields), Shapes: slices.Clone(s.shapes)}
	for _, t := range s.trans {
		if len(st.Changes) >= MaxChanges {
			st.ChangesMore++
			continue
		}
		st.Changes = append(st.Changes, s.change(t))
	}
	return st, smap
}

func pathKey(p []string) string { return fieldKey(p, 0) }

// byPath groups the fields of a shape by path.
func (s *Summary) byPath(sh Shape) (map[string][]int, []string) {
	m := map[string][]int{}
	var order []string
	for _, f := range sh.Fields {
		k := pathKey(s.fields[f].Path)
		if _, ok := m[k]; !ok {
			order = append(order, k)
		}
		m[k] = append(m[k], f)
	}
	return m, order
}

func (s *Summary) genres(ids []int) []Genre {
	var g []Genre
	for _, i := range ids {
		g = append(g, s.fields[i].Genre)
	}
	slices.Sort(g)
	return g
}

func (s *Summary) change(t Transition) Change {
	c := Change{Partition: t.Partition, Offset: t.Offset, From: t.From, To: t.To}
	from, fo := s.byPath(s.shapes[t.From])
	to, to2 := s.byPath(s.shapes[t.To])
	for _, k := range fo {
		if _, ok := to[k]; !ok {
			c.Removed = append(c.Removed, from[k]...)
		}
	}
	for _, k := range to2 {
		a, ok := from[k]
		if !ok {
			c.Added = append(c.Added, to[k]...)
			continue
		}
		if ga, gb := s.genres(a), s.genres(to[k]); !slices.Equal(ga, gb) {
			c.Retyped = append(c.Retyped, Retype{Path: s.fields[a[0]].Path, From: ga, To: gb})
		}
	}
	return c
}
