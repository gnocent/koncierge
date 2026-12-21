package dashboard

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite testdata/gestes.json and testdata/measures.json")

func cell(id, form string, w, h, col, row int) Block {
	return Block{ID: id, Form: form, W: w, H: h, Col: col, Row: row}
}

// ind is an indicator block of 4 by 1, the usual small block of these cases.
func ind(id string, col, row int) Block { return cell(id, "indicator", 4, 1, col, row) }

// cells prints the layout as "id@col,row" in the order of the slice.
func cells(l []Block) string {
	var s []string
	for _, b := range l {
		s = append(s, fmt.Sprintf("%s@%d,%d", b.ID, b.Col, b.Row))
	}
	return strings.Join(s, " ")
}

// invariants checks C1 and C3: inside the grid, no overlap, packed, in reading order.
func invariants(t *testing.T, l []Block) {
	t.Helper()
	for i, a := range l {
		if a.Col < 0 || a.Row < 0 || a.Col+a.W > Columns {
			t.Errorf("%s outside the grid: %s", a.ID, cells(l))
		}
		for _, b := range l[i+1:] {
			if hit(a, b) {
				t.Errorf("%s and %s overlap: %s", a.ID, b.ID, cells(l))
			}
		}
	}
	if Rows(l) > MaxRows {
		t.Errorf("%d rows", Rows(l))
	}
	if got, want := cells(Settle(l)), cells(l); got != want {
		t.Errorf("not packed or not in reading order: %s, packed %s", want, got)
	}
}

func TestUpgrade(t *testing.T) {
	t.Run("six varied blocks take the cells of Place", func(t *testing.T) {
		d := Doc{Schema: 1, Blocks: []Block{
			{ID: "a", Form: "line", W: 6, H: 3}, {ID: "b", Form: "bars", W: 6, H: 3}, {ID: "c", Form: "heat", W: 8, H: 3},
			{ID: "d", Form: "indicator", W: 4, H: 1}, {ID: "e", Form: "cluster_state", W: 4, H: 2}, {ID: "f", Form: "indicator", W: 2, H: 1},
		}}
		_, pos := Place(d.Blocks)
		Upgrade(&d)
		if d.Schema != SchemaCurrent {
			t.Errorf("schema %d", d.Schema)
		}
		for i, b := range d.Blocks {
			if (Pos{b.Col, b.Row}) != pos[i] {
				t.Errorf("%s: %d,%d, Place says %v", b.ID, b.Col, b.Row, pos[i])
			}
		}
		if got, want := cells(d.Blocks), "a@0,0 b@6,0 c@0,3 d@8,3 e@8,4 f@0,6"; got != want {
			t.Errorf("%s, want %s", got, want)
		}
		invariants(t, d.Blocks)
	})
	t.Run("a block that Place left under a hole rises", func(t *testing.T) {
		d := Doc{Schema: 1, Blocks: []Block{
			cell("a", "indicator", 2, 1, 0, 0), cell("b", "indicator", 4, 2, 0, 0), cell("c", "indicator", 4, 1, 0, 0),
			cell("d", "indicator", 2, 1, 0, 0), cell("e", "indicator", 4, 1, 0, 0), cell("f", "indicator", 2, 1, 0, 0),
			cell("g", "indicator", 2, 1, 0, 0),
		}}
		_, pos := Place(d.Blocks)
		if pos[6] != (Pos{0, 2}) {
			t.Fatalf("Place puts g at %v", pos[6])
		}
		Upgrade(&d)
		if got, want := cells(d.Blocks), "a@0,0 b@2,0 c@6,0 d@10,0 g@0,1 e@6,1 f@10,1"; got != want {
			t.Errorf("%s, want %s", got, want)
		}
		invariants(t, d.Blocks)
	})
	t.Run("schema 2 is not touched", func(t *testing.T) {
		d := Doc{Schema: 2, Blocks: []Block{ind("a", 8, 5), ind("b", 0, 9)}}
		Upgrade(&d)
		if got := cells(d.Blocks); got != "a@8,5 b@0,9" {
			t.Errorf("%s", got)
		}
	})
}

func TestSettleAndFirstFree(t *testing.T) {
	in := []Block{ind("c", 0, 6), ind("a", 0, 3), cell("b", "indicator", 4, 2, 4, 5)}
	before := cells(in)
	got := Settle(in)
	if cells(got) != "a@0,0 b@4,0 c@0,1" {
		t.Errorf("holes: %s", cells(got))
	}
	if cells(in) != before {
		t.Errorf("the input changed: %s", cells(in))
	}
	invariants(t, got)

	if p, ok := FirstFree([]Block{ind("a", 0, 0), ind("b", 4, 0)}, 4, 1); !ok || p != (Pos{8, 0}) {
		t.Errorf("hole at the end of the row: %v %v", p, ok)
	}
	if p, ok := FirstFree([]Block{ind("a", 0, 0), ind("b", 4, 0), ind("c", 8, 0)}, 4, 1); !ok || p != (Pos{0, 1}) {
		t.Errorf("next row: %v %v", p, ok)
	}
	if _, ok := FirstFree([]Block{cell("full", "line", 12, 16, 0, 0)}, 2, 1); ok {
		t.Errorf("16 full rows still have room")
	}
}

func TestGestures(t *testing.T) {
	stack := func() []Block { return []Block{ind("A", 0, 0), ind("B", 0, 1), ind("C", 0, 2)} }
	tall := func(id string, col, row int) Block { return cell(id, "indicator", 4, 2, col, row) }
	cases := []struct {
		name string
		do   func() ([]Block, error)
		want string
	}{
		{"a block put on another pushes it below", func() ([]Block, error) {
			return MoveTo([]Block{tall("A", 0, 0), tall("B", 4, 0)}, "B", 0, 0)
		}, "B@0,0 A@0,2"},
		{"a covered neighbour goes above when it fits", func() ([]Block, error) {
			return MoveTo([]Block{ind("m", 0, 0), ind("B", 0, 1)}, "m", 0, 1)
		}, "B@0,0 m@0,1"},
		{"a cascade of three ends below the moved block", func() ([]Block, error) {
			return MoveTo(append(stack(), ind("D", 4, 0)), "D", 0, 0)
		}, "D@0,0 A@0,1 B@0,2 C@0,3"},
		{"a move leaves a hole that is packed", func() ([]Block, error) {
			return MoveTo(stack(), "A", 4, 5)
		}, "B@0,0 A@4,0 C@0,1"},
		{"resizing pushes the blocks below", func() ([]Block, error) {
			return ResizeTo(append(stack(), ind("D", 4, 0)), "A", 4, 2)
		}, "A@0,0 D@4,0 B@0,2 C@0,3"},
		{"resizing smaller packs", func() ([]Block, error) {
			l, _ := ResizeTo(stack(), "A", 4, 2)
			return ResizeTo(l, "A", 4, 1)
		}, "A@0,0 B@0,1 C@0,2"},
		{"removing packs", func() ([]Block, error) { return Remove(stack(), "A") }, "B@0,0 C@0,1"},
		{"a size beyond the form and the right edge is brought back", func() ([]Block, error) {
			return ResizeTo([]Block{ind("A", 10, 0)}, "A", 9, 7)
		}, "A@10,0"},
		{"insert without a cell takes the first free one", func() ([]Block, error) {
			return Insert([]Block{ind("A", 0, 0), ind("B", 4, 0)}, ind("N", 0, 0), nil)
		}, "A@0,0 B@4,0 N@8,0"},
		{"insert at a cell pushes", func() ([]Block, error) {
			return Insert([]Block{ind("A", 0, 0)}, ind("N", 0, 0), &Pos{0, 0})
		}, "N@0,0 A@0,1"},
		{"replace keeps the cell", func() ([]Block, error) {
			b := ind("B", 9, 9)
			return Replace(stack(), b, nil)
		}, "A@0,0 B@0,1 C@0,2"},
		{"replace with a new size pushes", func() ([]Block, error) {
			return Replace(stack(), tall("A", 0, 0), nil)
		}, "A@0,0 B@0,2 C@0,3"},
		{"replace with a cell moves", func() ([]Block, error) {
			return Replace(stack(), ind("C", 0, 0), &Pos{4, 0})
		}, "A@0,0 C@4,0 B@0,1"},
		{"a pushed block that would fall back on the moved block goes under it", func() ([]Block, error) {
			return MoveTo([]Block{ind("X", 0, 0), ind("B", 0, 1), tall("m", 4, 0)}, "m", 0, 1)
		}, "X@0,0 m@0,1 B@0,3"},
		{"replace without a size keeps the size of the old block", func() ([]Block, error) {
			return Replace([]Block{tall("A", 0, 0), ind("B", 0, 2)}, Block{ID: "A", Form: "indicator"}, nil)
		}, "A@0,0 B@0,2"},
		{"replace with a size beyond the bounds brings it back", func() ([]Block, error) {
			return Replace([]Block{ind("A", 0, 0), ind("B", 0, 1)}, Block{ID: "A", Form: "indicator", W: 9, H: 9}, nil)
		}, "A@0,0 B@0,2"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := c.do()
			if err != nil {
				t.Fatal(err)
			}
			if cells(got) != c.want {
				t.Errorf("%s, want %s", cells(got), c.want)
			}
			invariants(t, got)
		})
	}

	t.Run("a size brought back", func(t *testing.T) {
		l, err := ResizeTo([]Block{ind("A", 10, 0)}, "A", 9, 7)
		if err != nil || l[0].W != 2 || l[0].H != 2 {
			t.Errorf("%v %+v", err, l)
		}
		l, err = ResizeTo([]Block{cell("L", "line", 6, 3, 0, 0)}, "L", 1, 1)
		if err != nil || l[0].W != 4 || l[0].H != 2 {
			t.Errorf("%v %+v", err, l)
		}
	})
	t.Run("a form change near the right edge keeps the minimum of the new form", func(t *testing.T) {
		l, err := Replace([]Block{ind("A", 10, 0)}, Block{ID: "A", Form: "heat", W: 8, H: 3}, nil)
		if err != nil || l[0].Form != "heat" || l[0].W != 8 || l[0].H != 3 || l[0].Col != 4 {
			t.Errorf("%v %+v", err, l)
		}
	})
	t.Run("a new size and a cell are taken together", func(t *testing.T) {
		l, err := Replace([]Block{ind("A", 8, 0)}, Block{ID: "A", Form: "heat", W: 8, H: 3}, &Pos{0, 0})
		if err != nil || l[0].W != 8 || l[0].Col != 0 || l[0].Row != 0 {
			t.Errorf("%v %+v", err, l)
		}
	})
	t.Run("a new size without a cell pulls the block left to fit", func(t *testing.T) {
		l, err := Replace([]Block{ind("A", 8, 0)}, Block{ID: "A", Form: "heat", W: 8, H: 3}, nil)
		if err != nil || l[0].W != 8 || l[0].Col != 4 {
			t.Errorf("%v %+v", err, l)
		}
	})
	t.Run("a form change without a size keeps the size inside the bounds of the new form", func(t *testing.T) {
		l, err := Replace([]Block{ind("A", 10, 0)}, Block{ID: "A", Form: "heat"}, nil)
		if err != nil || l[0].W != 6 || l[0].H != 2 || l[0].Col != 6 {
			t.Errorf("%v %+v", err, l)
		}
	})
	t.Run("a given cell where the block does not fit is refused with the bounds", func(t *testing.T) {
		_, err := Replace([]Block{ind("A", 0, 0)}, Block{ID: "A", Form: "heat", W: 8, H: 3}, &Pos{6, 0})
		if !errors.Is(err, ErrOutOfGrid) || !strings.Contains(err.Error(), "between column 0 and 4") {
			t.Errorf("%v", err)
		}
		if _, err := Replace([]Block{ind("A", 0, 0)}, ind("A", 0, 0), &Pos{0, 16}); !errors.Is(err, ErrOutOfGrid) {
			t.Errorf("%v", err)
		}
	})
	t.Run("the input is not modified", func(t *testing.T) {
		in := stack()
		before := cells(in)
		MoveTo(in, "C", 0, 0)
		ResizeTo(in, "A", 4, 2)
		Insert(in, ind("N", 0, 0), &Pos{0, 0})
		Replace(in, tall("A", 0, 0), &Pos{4, 4})
		Remove(in, "B")
		if cells(in) != before {
			t.Errorf("%s, was %s", cells(in), before)
		}
	})
}

func TestGestureRefusals(t *testing.T) {
	var twelve []Block
	for i := range 12 {
		twelve = append(twelve, cell(fmt.Sprintf("b%d", i), "indicator", 2, 1, (i%6)*2, i/6))
	}
	full := []Block{cell("a", "line", 12, 4, 0, 0), cell("b", "line", 12, 4, 0, 4), cell("c", "line", 12, 4, 0, 8), cell("d", "line", 12, 4, 0, 12)}
	var fullAtMin []Block // 8 lines of 12 by 2: every block at its minimum height, 16 rows
	for i := range 8 {
		fullAtMin = append(fullAtMin, cell(fmt.Sprintf("m%d", i), "line", 12, 2, 0, i*2))
	}
	one := []Block{ind("A", 0, 0)}
	cases := []struct {
		name string
		do   func() error
		want error
	}{
		{"column beyond the right edge", func() error { _, err := MoveTo(one, "A", 9, 0); return err }, ErrOutOfGrid},
		{"negative column", func() error { _, err := MoveTo(one, "A", -1, 0); return err }, ErrOutOfGrid},
		{"negative row", func() error { _, err := MoveTo(one, "A", 0, -1); return err }, ErrOutOfGrid},
		{"row beyond the grid", func() error { _, err := MoveTo(one, "A", 0, 16); return err }, ErrOutOfGrid},
		{"insert at a cell outside the grid", func() error { _, err := Insert(one, ind("N", 0, 0), &Pos{11, 0}); return err }, ErrOutOfGrid},
		{"push beyond 16 rows", func() error { _, err := Insert(full, cell("N", "line", 12, 2, 0, 0), &Pos{0, 0}); return err }, ErrTooTall},
		{"13th block", func() error { _, err := Insert(twelve, ind("N", 0, 0), nil); return err }, ErrTooManyBlocks},
		{"13th block at a cell", func() error { _, err := Insert(twelve, ind("N", 0, 0), &Pos{0, 3}); return err }, ErrTooManyBlocks},
		{"no room left", func() error { _, err := Insert(fullAtMin, ind("N", 0, 0), nil); return err }, ErrNoRoom},
		{"unknown block to move", func() error { _, err := MoveTo(one, "zz", 0, 0); return err }, ErrUnknownBlock},
		{"unknown block to resize", func() error { _, err := ResizeTo(one, "zz", 4, 1); return err }, ErrUnknownBlock},
		{"unknown block to remove", func() error { _, err := Remove(one, "zz"); return err }, ErrUnknownBlock},
		{"unknown block to replace", func() error { _, err := Replace(one, ind("zz", 0, 0), nil); return err }, ErrUnknownBlock},
		{"a second block with the same id", func() error { _, err := Insert(one, ind("A", 0, 0), nil); return err }, ErrDuplicateBlock},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.do(); !errors.Is(err, c.want) {
				t.Errorf("%v, want %v", err, c.want)
			}
		})
	}
}

// The same gestures as data, to be replayed by the page (web/unit) from testdata/gestes.json.

type jSize struct {
	W int `json:"w"`
	H int `json:"h"`
}
type jForm struct {
	Min     jSize `json:"min"`
	Max     jSize `json:"max"`
	Default jSize `json:"default"`
}
type jBlock struct {
	ID   string `json:"id"`
	Form string `json:"form"`
	W    int    `json:"w"`
	H    int    `json:"h"`
	Col  int    `json:"col"`
	Row  int    `json:"row"`
}
type jCell struct {
	ID  string `json:"id"`
	Col int    `json:"col"`
	Row int    `json:"row"`
	W   int    `json:"w"`
	H   int    `json:"h"`
}
type jGesture struct {
	Op   string `json:"op"`
	ID   string `json:"id"`
	Form string `json:"form,omitempty"`
	Col  *int   `json:"col,omitempty"`
	Row  *int   `json:"row,omitempty"`
	W    *int   `json:"w,omitempty"`
	H    *int   `json:"h,omitempty"`
}
type jCase struct {
	Name    string           `json:"name"`
	Forms   map[string]jForm `json:"forms"`
	Blocks  []jBlock         `json:"blocks"`
	Gesture jGesture         `json:"gesture"`
	Want    *[]jCell         `json:"want,omitempty"`
	Refuse  string           `json:"refuse,omitempty"`
}

func ip(n int) *int { return &n }

func jBlocks(l []Block) []jBlock {
	out := []jBlock{}
	for _, b := range l {
		out = append(out, jBlock{b.ID, b.Form, b.W, b.H, b.Col, b.Row})
	}
	return out
}

func applyGesture(l []Block, g jGesture) ([]Block, error) {
	switch g.Op {
	case "move":
		return MoveTo(l, g.ID, *g.Col, *g.Row)
	case "resize":
		return ResizeTo(l, g.ID, *g.W, *g.H)
	case "remove":
		return Remove(l, g.ID)
	case "insert":
		var pos *Pos
		if g.Col != nil && g.Row != nil {
			pos = &Pos{*g.Col, *g.Row}
		}
		return Insert(l, Block{ID: g.ID, Form: g.Form, W: *g.W, H: *g.H}, pos)
	}
	panic("unknown op " + g.Op)
}

var refusalNames = map[error]string{ErrOutOfGrid: "grid", ErrTooTall: "rows", ErrTooManyBlocks: "blocks", ErrNoRoom: "full"}

// refusalOf names the refusal an error is (wrapped or not), "" for any other error.
func refusalOf(err error) string {
	for e, n := range refusalNames {
		if errors.Is(err, e) {
			return n
		}
	}
	return ""
}

// newCase runs the gesture on the code and writes down what it gives.
func newCase(t *testing.T, name string, l []Block, g jGesture) jCase {
	t.Helper()
	c := jCase{Name: name, Forms: map[string]jForm{}, Blocks: jBlocks(l), Gesture: g}
	for _, b := range l {
		c.addForm(b.Form)
	}
	c.addForm(g.Form)
	got, err := applyGesture(l, g)
	if err != nil {
		r := refusalOf(err)
		if r == "" {
			t.Fatalf("%s: %v", name, err)
		}
		c.Refuse = r
		return c
	}
	want := []jCell{}
	for _, b := range got {
		want = append(want, jCell{b.ID, b.Col, b.Row, b.W, b.H})
	}
	c.Want = &want
	return c
}

func (c *jCase) addForm(name string) {
	if f, ok := FormByName(name); ok {
		c.Forms[name] = jForm{jSize(f.Min), jSize(f.Max), jSize(f.Default)}
	}
}

func namedCases(t *testing.T) []jCase {
	stack := []Block{ind("A", 0, 0), ind("B", 0, 1), ind("C", 0, 2)}
	tall := func(id string, col, row int) Block { return cell(id, "indicator", 4, 2, col, row) }
	var fullAtMin []Block // 8 lines of 12 by 2: 16 rows, every block at its minimum height
	for i := range 8 {
		fullAtMin = append(fullAtMin, cell(fmt.Sprintf("m%d", i), "line", 12, 2, 0, i*2))
	}
	var full []Block
	for i := range 4 {
		full = append(full, cell(fmt.Sprintf("f%d", i), "line", 12, 4, 0, i*4))
	}
	var twelve []Block
	for i := range 12 {
		twelve = append(twelve, cell(fmt.Sprintf("b%d", i), "indicator", 2, 1, (i%6)*2, i/6))
	}
	var threads []Block // 8 threads of 8 by 2, at their minimum height: 16 rows, four free columns on the right
	for i := range 8 {
		threads = append(threads, cell(fmt.Sprintf("t%d", i), "thread", 8, 2, 0, i*2))
	}
	move := func(id string, c, r int) jGesture { return jGesture{Op: "move", ID: id, Col: ip(c), Row: ip(r)} }
	resize := func(id string, w, h int) jGesture { return jGesture{Op: "resize", ID: id, W: ip(w), H: ip(h)} }
	insert := func(id, form string, w, h int, pos *Pos) jGesture {
		g := jGesture{Op: "insert", ID: id, Form: form, W: ip(w), H: ip(h)}
		if pos != nil {
			g.Col, g.Row = ip(pos.Col), ip(pos.Row)
		}
		return g
	}
	remove := func(id string) jGesture { return jGesture{Op: "remove", ID: id} }
	row := func(l ...Block) []Block { return l }
	in := []struct {
		name string
		l    []Block
		g    jGesture
	}{
		{"a block put on another pushes it below", row(tall("A", 0, 0), tall("B", 4, 0)), move("B", 0, 0)},
		{"a covered neighbour goes above when it fits", row(ind("m", 0, 0), ind("B", 0, 1)), move("m", 0, 1)},
		{"a cascade of three ends below the moved block", append(append([]Block{}, stack...), ind("D", 4, 0)), move("D", 0, 0)},
		{"a pushed block that would fall back on the moved block goes under it", row(ind("X", 0, 0), ind("B", 0, 1), tall("m", 4, 0)), move("m", 0, 1)},
		{"a move leaves a hole that is packed", stack, move("A", 4, 5)},
		{"a move to the same cell changes nothing", stack, move("B", 0, 1)},
		{"a move down in the middle of a stack", stack, move("A", 0, 1)},
		{"resizing pushes the blocks below", append(append([]Block{}, stack...), ind("D", 4, 0)), resize("A", 4, 2)},
		{"resizing smaller packs", row(tall("A", 0, 0), ind("B", 0, 2), ind("C", 0, 3)), resize("A", 4, 1)},
		{"a size beyond the form and the right edge is brought back", row(ind("A", 10, 0)), resize("A", 9, 7)},
		{"a size under the form is brought back", row(cell("L", "line", 6, 3, 0, 0), ind("B", 0, 3)), resize("L", 1, 1)},
		{"removing packs", stack, remove("A")},
		{"removing the middle of a row", row(ind("A", 0, 0), ind("B", 4, 0), ind("C", 0, 1)), remove("A")},
		{"insert without a cell takes the first free one", row(ind("A", 0, 0), ind("B", 4, 0)), insert("N", "indicator", 4, 1, nil)},
		{"insert without a cell goes to the next row", row(ind("A", 0, 0), ind("B", 4, 0), ind("C", 8, 0)), insert("N", "indicator", 4, 1, nil)},
		{"insert at a cell pushes", row(ind("A", 0, 0)), insert("N", "indicator", 4, 1, &Pos{0, 0})},
		{"insert with a size beyond the form is brought back", row(), insert("N", "indicator", 9, 9, nil)},
		{"insert at a cell that leaves a hole is packed", row(ind("A", 0, 0)), insert("N", "indicator", 4, 1, &Pos{4, 6})},
		{"refused: column beyond the right edge", row(ind("A", 0, 0)), move("A", 9, 0)},
		{"refused: negative column", row(ind("A", 0, 0)), move("A", -1, 0)},
		{"refused: row beyond the grid", row(ind("A", 0, 0)), move("A", 0, 16)},
		{"refused: insert at a cell outside the grid", row(ind("A", 0, 0)), insert("N", "indicator", 4, 1, &Pos{11, 0})},
		{"refused: pushed beyond 16 rows", full, insert("N", "line", 12, 2, &Pos{0, 0})},
		{"refused: 13th block", twelve, insert("N", "indicator", 2, 1, nil)},
		{"refused: 13th block at a cell", twelve, insert("N", "indicator", 2, 1, &Pos{0, 3})},
		{"refused: no room left, every block at its minimum height", fullAtMin, insert("N", "indicator", 4, 1, nil)},
		{"insert without a size takes a smaller one when the default does not fit", row(full[0], full[1], full[2], cell("d", "line", 12, 2, 0, 12)), insert("N", "bars", 0, 0, nil)},
		{"insert without a size shortens the other blocks", full, insert("N", "indicator", 0, 0, nil)},
		{"insert with a width only takes the default height", row(ind("A", 0, 0)), insert("N", "line", 12, 0, nil)},
		{"insert with a size keeps it, the other blocks shortened", full, insert("N", "line", 12, 3, nil)},
		{"insert with a size that cannot fit takes a smaller one", threads, insert("N", "line", 12, 3, nil)},
	}
	var out []jCase
	for _, c := range in {
		out = append(out, newCase(t, c.name, c.l, c.g))
	}
	return out
}

// randomRun draws 500 gestures from a fixed seed, one after another from an empty layout, checks every property
// after each of them, and returns a trace of the whole run and a sample of the steps as cases.
func randomRun(t *testing.T) (string, []jCase) {
	t.Helper()
	rng := rand.New(rand.NewSource(20261220))
	var l []Block
	var trace strings.Builder
	var sample []jCase
	refused := map[string]int{}
	next := 0
	for step := range 500 {
		var g jGesture
		switch k := rng.Intn(20); {
		case len(l) == 0 || k < 7:
			next++
			g = jGesture{Op: "insert", ID: fmt.Sprintf("n%d", next), Form: Forms[rng.Intn(len(Forms))].Name,
				W: ip(rng.Intn(15)), H: ip(rng.Intn(8))}
			if rng.Intn(3) > 0 {
				g.Col, g.Row = ip(rng.Intn(14)-1), ip(rng.Intn(18)-1)
			}
		case k < 13:
			g = jGesture{Op: "move", ID: l[rng.Intn(len(l))].ID, Col: ip(rng.Intn(14) - 1), Row: ip(rng.Intn(18) - 1)}
		case k < 17:
			g = jGesture{Op: "resize", ID: l[rng.Intn(len(l))].ID, W: ip(rng.Intn(15)), H: ip(rng.Intn(8))}
		default:
			g = jGesture{Op: "remove", ID: l[rng.Intn(len(l))].ID}
		}
		before := cells(l) + fmt.Sprint(jBlocks(l))
		recordable := g.Op != "insert" || (*g.W > 0 && *g.H > 0)
		if rn := refusalName(l, g); recordable && (step%12 == 0 || (rn != "" && refused[rn] < 2)) {
			c := newCase(t, fmt.Sprintf("random step %d: %s", step, g.Op), l, g)
			if c.Refuse != "" {
				refused[c.Refuse]++
			}
			sample = append(sample, c)
		}
		got, err := applyGesture(l, g)
		if cells(l)+fmt.Sprint(jBlocks(l)) != before {
			t.Fatalf("step %d: the input changed", step)
		}
		if err != nil {
			if refusalOf(err) == "" {
				t.Fatalf("step %d %s: %v", step, g.Op, err)
			}
			fmt.Fprintf(&trace, "%d %s refused %s\n", step, g.Op, refusalOf(err))
			continue
		}
		l = got
		invariants(t, l)
		if len(l) > MaxBlocks {
			t.Errorf("step %d: %d blocks", step, len(l))
		}
		for _, b := range l {
			if b.Row > 0 {
				up := b
				up.Row--
				for _, o := range l {
					if o.ID != b.ID && hit(up, o) {
						goto blocked
					}
				}
				t.Errorf("step %d: %s could rise: %s", step, b.ID, cells(l))
			blocked:
			}
		}
		if t.Failed() {
			t.Fatalf("step %d %+v", step, g)
		}
		fmt.Fprintf(&trace, "%d %s %s\n", step, g.Op, cells(l))
	}
	return trace.String(), sample
}

// refusalName is the refusal a gesture gets, or "" when it is accepted.
func refusalName(l []Block, g jGesture) string {
	_, err := applyGesture(l, g)
	return refusalOf(err)
}

func TestGestureProperty(t *testing.T) {
	a, _ := randomRun(t)
	b, _ := randomRun(t)
	if a != b {
		t.Errorf("the same suite does not give the same result")
	}
	if strings.Count(a, "refused") == 0 || strings.Count(a, "\n") != 500 {
		t.Errorf("the suite is not what it should be: %d steps", strings.Count(a, "\n"))
	}
}

// TestGestureFile checks that testdata/gestes.json is what the code gives; -update writes it.
func TestGestureFile(t *testing.T) {
	_, sample := randomRun(t)
	cases := append(namedCases(t), sample...)
	if len(cases) < 40 {
		t.Fatalf("%d cases", len(cases))
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", " ")
	if err := enc.Encode(cases); err != nil {
		t.Fatal(err)
	}
	const path = "testdata/gestes.json"
	if *update {
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	have, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(have, buf.Bytes()) {
		t.Errorf("%s is not what the code gives: run go test -run TestGestureFile -update", path)
	}
}

func TestInsertMakesRoom(t *testing.T) {
	heights := func(l []Block) map[string]int {
		m := map[string]int{}
		for _, b := range l {
			m[b.ID] = b.H
		}
		return m
	}
	t.Run("a smaller size when the default does not fit", func(t *testing.T) {
		in := []Block{cell("a", "line", 12, 4, 0, 0), cell("b", "line", 12, 4, 0, 4), cell("c", "line", 12, 4, 0, 8), cell("d", "line", 12, 2, 0, 12)}
		out, err := Insert(in, Block{ID: "N", Form: "bars"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		invariants(t, out)
		i := indexOf(out, "N")
		if out[i].W != 4 || out[i].H != 2 {
			// default 4x3 does not fit in 2 rows; 4x2 is the largest surface that does
			t.Errorf("N is %dx%d, want 4x2", out[i].W, out[i].H)
		}
		for _, id := range []string{"a", "b", "c", "d"} {
			if heights(out)[id] != heights(in)[id] {
				t.Errorf("%s changed height: %v", id, heights(out))
			}
		}
	})
	full := []Block{cell("a", "line", 12, 4, 0, 0), cell("b", "line", 12, 4, 0, 4), cell("c", "line", 12, 4, 0, 8), cell("d", "line", 12, 4, 0, 12)}
	t.Run("the others shorten by the smallest k that is enough", func(t *testing.T) {
		out, err := Insert(full, Block{ID: "N", Form: "indicator"}, nil) // 3x1 default
		if err != nil {
			t.Fatal(err)
		}
		invariants(t, out)
		for _, id := range []string{"a", "b", "c", "d"} {
			if h := heights(out)[id]; h != 3 {
				t.Errorf("%s is %d high, want 3 (k=1)", id, h)
			}
		}
		for _, b := range out {
			if b.ID != "N" && (b.W != 12 || b.Col != 0) {
				t.Errorf("%s moved sideways: %+v", b.ID, b)
			}
		}
		if indexOf(out, "N") < 0 {
			t.Error("N not placed")
		}
	})
	t.Run("a block with a size keeps it", func(t *testing.T) {
		out, err := Insert(full, Block{ID: "N", Form: "line", W: 12, H: 4}, nil)
		if err != nil {
			t.Fatal(err)
		}
		invariants(t, out)
		if n := out[indexOf(out, "N")]; n.W != 12 || n.H != 4 {
			t.Errorf("N is %dx%d", n.W, n.H)
		}
		for _, id := range []string{"a", "b", "c", "d"} {
			if h := heights(out)[id]; h != 3 {
				t.Errorf("%s is %d high, want 3", id, h)
			}
		}
	})
	t.Run("the forms of the catalogue, without a size, one after another, twelve at most on a fresh dashboard", func(t *testing.T) {
		for start := 0; start < len(Forms); start += MaxBlocks {
			var l []Block
			end := min(start+MaxBlocks, len(Forms))
			for i, f := range Forms[start:end] {
				var err error
				l, err = Insert(l, Block{ID: fmt.Sprintf("f%d", i), Form: f.Name}, nil)
				if err != nil {
					t.Fatalf("%s: %v", f.Name, err)
				}
				invariants(t, l)
			}
			if len(l) != end-start || Rows(l) > MaxRows {
				t.Errorf("%d blocks, %d rows", len(l), Rows(l))
			}
		}
	})
	t.Run("no room even at the minimum height", func(t *testing.T) {
		var l []Block
		for i := range 8 {
			l = append(l, cell(fmt.Sprintf("m%d", i), "line", 12, 2, 0, i*2))
		}
		if _, err := Insert(l, Block{ID: "N", Form: "indicator"}, nil); !errors.Is(err, ErrNoRoom) {
			t.Errorf("err = %v", err)
		}
	})
}

// A size asked is kept when shortening the others makes room for it; when it does not, the block takes the largest
// smaller size that fits, and the others keep their column and their width.
func TestInsertAskedSizeGivesWay(t *testing.T) {
	t.Run("kept, the others shortened", func(t *testing.T) {
		in := []Block{cell("a", "line", 12, 4, 0, 0), cell("b", "line", 12, 4, 0, 4), cell("c", "line", 12, 4, 0, 8), cell("d", "line", 12, 4, 0, 12)}
		out, err := Insert(in, Block{ID: "N", Form: "line", W: 12, H: 3}, nil)
		if err != nil {
			t.Fatal(err)
		}
		invariants(t, out)
		if n := out[indexOf(out, "N")]; n.W != 12 || n.H != 3 {
			t.Errorf("N is %dx%d, want the 12x3 asked", n.W, n.H)
		}
	})
	t.Run("reduced when every other block is at its minimum height", func(t *testing.T) {
		var in []Block
		for i := 0; i < 8; i++ { // eight threads 8x2, at their minimum height: 16 rows, four free columns on the right
			in = append(in, cell(string(rune('a'+i)), "thread", 8, 2, 0, 2*i))
		}
		out, err := Insert(in, Block{ID: "N", Form: "line", W: 12, H: 3}, nil)
		if err != nil {
			t.Fatal(err)
		}
		invariants(t, out)
		if n := out[indexOf(out, "N")]; n.W != 4 || n.H != 3 || n.Col != 8 || n.Row != 0 {
			t.Errorf("N is %dx%d at (%d,%d), want 4x3 at (8,0)", n.W, n.H, n.Col, n.Row)
		}
		for i, b := range in {
			if o := out[indexOf(out, b.ID)]; o.W != in[i].W || o.H != in[i].H || o.Col != in[i].Col || o.Row != in[i].Row {
				t.Errorf("%s changed: %+v", b.ID, o)
			}
		}
		if _, err := Insert(in, Block{ID: "N", Form: "events", W: 12, H: 3}, nil); err != ErrNoRoom {
			t.Errorf("events (6 wide at least) in four free columns: %v, want ErrNoRoom", err)
		}
	})
}
