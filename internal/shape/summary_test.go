package shape

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func add(t testing.TB, s *Summary, p int32, off int64, in string) int {
	t.Helper()
	return s.Add(p, off, Of(tree(t, in), nil))
}

func names(s *Summary, ids []int) string {
	var out []string
	for _, i := range ids {
		out = append(out, strings.Join(s.fields[i].Path, "/")+":"+s.fields[i].Genre.String())
	}
	return strings.Join(out, " ")
}

func TestSummaryChangesPerPartition(t *testing.T) {
	s := NewSummary()
	// Partition 0 and 1 interleaved: a change is seen against the message before it in its own partition.
	a := add(t, s, 0, 10, `{"id":1,"date":"2026-01-01"}`)
	b := add(t, s, 1, 5, `{"id":2,"date":{"y":2026}}`)
	if add(t, s, 0, 11, `{"date":"x","id":9}`) != a {
		t.Fatal("same shape, other order and values")
	}
	if len(s.trans) != 0 {
		t.Fatalf("no change yet: %v", s.trans)
	}
	c := add(t, s, 0, 12, `{"id":1,"date":{"y":1},"extra":null}`)
	add(t, s, 1, 6, `{"id":2}`)
	st := s.Structure()
	if len(st.Changes) != 2 || a == b || b == c {
		t.Fatalf("changes %+v", st.Changes)
	}
	c0 := st.Changes[0]
	if c0.Partition != 0 || c0.Offset != 12 || c0.From != a || c0.To != c {
		t.Fatalf("%+v", c0)
	}
	if got := names(s, c0.Added); got != "date/y:number extra:null" {
		t.Fatalf("added %q", got)
	}
	if len(c0.Removed) != 0 {
		t.Fatalf("removed %v", c0.Removed)
	}
	wantRe := []Retype{{Path: []string{"date"}, From: []Genre{Text}, To: []Genre{Object}}}
	if !reflect.DeepEqual(c0.Retyped, wantRe) {
		t.Fatalf("retyped %+v", c0.Retyped)
	}
	c1 := st.Changes[1]
	if c1.Partition != 1 || c1.Offset != 6 || names(s, c1.Removed) != "date/y:number date:object" && names(s, c1.Removed) != "date:object date/y:number" {
		t.Fatalf("%+v %s", c1, names(s, c1.Removed))
	}
}

func TestCutFormsAreEachTheirOwnShape(t *testing.T) {
	s := NewSummary()
	var in strings.Builder
	in.WriteString("{")
	for i := 0; i < 250; i++ {
		fmt.Fprintf(&in, `%s"f%d":1`, map[bool]string{true: ","}[i > 0], i)
	}
	in.WriteString("}")
	x := add(t, s, 0, 1, in.String())
	y := add(t, s, 0, 2, in.String())
	if x == y || len(s.Structure().Changes) != 1 || !s.shapes[x].Cut {
		t.Fatalf("x=%d y=%d %+v", x, y, s.Structure().Changes)
	}
}

func TestMergeEqualsOneSummary(t *testing.T) {
	msgs := []struct {
		p   int32
		off int64
		in  string
	}{
		{0, 1, `{"a":1}`}, {0, 2, `{"a":"x"}`}, {1, 1, `{"a":1,"b":2}`}, {1, 2, `{"a":1}`}, {2, 1, `{"a":1}`},
	}
	one, left, right := NewSummary(), NewSummary(), NewSummary()
	for _, m := range msgs {
		add(t, one, m.p, m.off, m.in)
		if m.p == 0 {
			add(t, left, m.p, m.off, m.in)
		} else {
			add(t, right, m.p, m.off, m.in)
		}
	}
	left.Merge(right)
	a, b := one.Structure(), left.Structure()
	if len(a.Changes) != 2 || len(a.Changes) != len(b.Changes) {
		t.Fatalf("%d vs %d changes", len(a.Changes), len(b.Changes))
	}
	for i := range a.Changes {
		x, y := a.Changes[i], b.Changes[i]
		if x.Partition != y.Partition || x.Offset != y.Offset || names(one, x.Added) != names(left, y.Added) ||
			names(one, x.Removed) != names(left, y.Removed) || !reflect.DeepEqual(x.Retyped, y.Retyped) {
			t.Fatalf("change %d: %+v vs %+v", i, x, y)
		}
	}
	if len(a.Fields) != len(b.Fields) || len(a.Shapes) != len(b.Shapes) {
		t.Fatalf("dictionary: %d/%d fields, %d/%d shapes", len(a.Fields), len(b.Fields), len(a.Shapes), len(b.Shapes))
	}
}

func TestChangesAreBounded(t *testing.T) {
	s := NewSummary()
	for i := 0; i < MaxChanges+5; i++ {
		in := `{"a":1}`
		if i%2 == 1 {
			in = `{"a":"x"}`
		}
		add(t, s, 0, int64(i), in)
	}
	st := s.Structure()
	if len(st.Changes) != MaxChanges || st.ChangesMore != 4 {
		t.Fatalf("%d changes, %d more", len(st.Changes), st.ChangesMore)
	}
}
