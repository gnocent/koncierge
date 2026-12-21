package dashboard

import (
	"errors"
	"fmt"
	"sort"
)

// Refusals of a gesture. They are the only errors the gestures return.
var (
	ErrOutOfGrid      = errors.New("the cell is outside the grid")
	ErrTooTall        = errors.New("the dashboard would be more than 16 rows high: make a block smaller or group several")
	ErrTooManyBlocks  = errors.New("the dashboard already has 12 blocks: replace or remove one")
	ErrNoRoom         = errors.New("there is no room left for this block, even with the other blocks at their smallest height: remove a block or make one narrower")
	ErrUnknownBlock   = errors.New("unknown block")
	ErrDuplicateBlock = errors.New("a block with this id already exists")
)

func hit(a, b Block) bool {
	return a.Col < b.Col+b.W && b.Col < a.Col+a.W && a.Row < b.Row+b.H && b.Row < a.Row+a.H
}

// Rows is the height of the layout, in rows.
func Rows(blocks []Block) int {
	n := 0
	for _, b := range blocks {
		n = max(n, b.Row+b.H)
	}
	return n
}

func clone(blocks []Block) []Block { return append([]Block(nil), blocks...) }

func byReading(l []Block) {
	sort.SliceStable(l, func(i, j int) bool {
		if l[i].Row != l[j].Row {
			return l[i].Row < l[j].Row
		}
		return l[i].Col < l[j].Col
	})
}

// Settle packs the blocks: each one, in reading order, rises while it overlaps none of the blocks already placed.
// It returns a new slice in reading order (row, then column).
func Settle(blocks []Block) []Block {
	l := clone(blocks)
	byReading(l)
	for i := range l {
		for l[i].Row > 0 {
			l[i].Row--
			clash := false
			for j := 0; j < i; j++ {
				if hit(l[i], l[j]) {
					clash = true
					break
				}
			}
			if clash {
				l[i].Row++
				break
			}
		}
	}
	byReading(l)
	return l
}

// FirstFree gives the first cell (row by row, then column) where a block of w by h overlaps nothing.
func FirstFree(blocks []Block, w, h int) (Pos, bool) {
	for r := 0; r+h <= MaxRows; r++ {
		for c := 0; c+w <= Columns; c++ {
			cand := Block{Col: c, Row: r, W: w, H: h}
			free := true
			for _, b := range blocks {
				if hit(cand, b) {
					free = false
					break
				}
			}
			if free {
				return Pos{Col: c, Row: r}, true
			}
		}
	}
	return Pos{}, false
}

// Upgrade brings a document to the current schema: one older than 2 has no cells, so it receives those of Place,
// packed. A document already in schema 2 is left as it is.
func Upgrade(d *Doc) {
	if d.Schema >= SchemaCurrent {
		return
	}
	_, pos := Place(d.Blocks)
	l := clone(d.Blocks)
	for i := range l {
		l[i].Col, l[i].Row = pos[i].Col, pos[i].Row
	}
	d.Blocks = Settle(l)
	d.Schema = SchemaCurrent
}

func indexOf(l []Block, id string) int {
	for i, b := range l {
		if b.ID == id {
			return i
		}
	}
	return -1
}

// overlapsAny tells whether l[i] placed as it is overlaps a block of l other than itself and skip.
func overlapsAny(l []Block, i int) bool {
	for j := range l {
		if j != i && hit(l[i], l[j]) {
			return true
		}
	}
	return false
}

// push makes room for the block l[mi], which has just taken its cell: the others only go down (or, for a block
// directly covered, above m when it fits there).
func push(l []Block, mi int) error {
	m := l[mi]
	order := make([]int, 0, len(l)-1) // others, in reading order from before the gesture
	for i := range l {
		if i != mi {
			order = append(order, i)
		}
	}
	sort.SliceStable(order, func(x, y int) bool {
		a, b := l[order[x]], l[order[y]]
		if a.Row != b.Row {
			return a.Row < b.Row
		}
		return a.Col < b.Col
	})
	for _, i := range order {
		if !hit(l[i], m) {
			continue
		}
		old := l[i].Row
		l[i].Row = max(m.Row-l[i].H, 0)
		if overlapsAny(l, i) { // overlaps m or another block: it stays where it was
			l[i].Row = old
		}
	}
	// The loop ends on its own (a block only goes down, and the height is bounded); the cap is a safety net that
	// keeps a transaction from staying open if that ever fails.
	budget := MaxBlocks * MaxRows * Columns
	queue := []int{mi}
	for len(queue) > 0 {
		if budget--; budget < 0 {
			return ErrNoRoom
		}
		a := queue[0]
		queue = queue[1:]
		for _, i := range order {
			if i == a || !hit(l[i], l[a]) {
				continue
			}
			l[i].Row = l[a].Row + l[a].H
			if hit(l[i], m) {
				l[i].Row = m.Row + m.H
			}
			queue = append(queue, i)
		}
	}
	return nil
}

func finish(l []Block) ([]Block, error) {
	l = Settle(l)
	if Rows(l) > MaxRows {
		return nil, ErrTooTall
	}
	return l, nil
}

// checkCell refuses a cell where a block of width w does not fit, with the real bounds.
func checkCell(w, col, row int) error {
	if col < 0 || row < 0 || col+w > Columns || row >= MaxRows {
		return fmt.Errorf("a block %d wide starts between column 0 and %d; rows go from 0 to %d: %w", w, Columns-w, MaxRows-1, ErrOutOfGrid)
	}
	return nil
}

// MoveTo puts the block at the cell (col, row); the blocks it covers are pushed down, then the layout is packed.
func MoveTo(blocks []Block, id string, col, row int) ([]Block, error) {
	l := clone(blocks)
	i := indexOf(l, id)
	if i < 0 {
		return nil, ErrUnknownBlock
	}
	if err := checkCell(l[i].W, col, row); err != nil {
		return nil, err
	}
	l[i].Col, l[i].Row = col, row
	if err := push(l, i); err != nil {
		return nil, err
	}
	return finish(l)
}

// formBounded brings a size inside the bounds of the form.
func formBounded(form string, w, h int) (int, int) {
	w, h = max(w, 1), max(h, 1)
	if f, ok := FormByName(form); ok {
		w = max(f.Min.W, min(f.Max.W, w))
		h = max(f.Min.H, min(f.Max.H, h))
	}
	return w, h
}

// bounded brings a size inside the bounds of the form and the right edge of the grid.
func bounded(b Block, w, h int) (int, int) {
	w, h = formBounded(b.Form, w, h)
	return min(w, Columns-b.Col), h
}

// ResizeTo gives the block a size, brought back inside the bounds of its form and the right edge of the grid;
// the blocks it now covers are pushed down, then the layout is packed.
func ResizeTo(blocks []Block, id string, w, h int) ([]Block, error) {
	l := clone(blocks)
	i := indexOf(l, id)
	if i < 0 {
		return nil, ErrUnknownBlock
	}
	l[i].W, l[i].H = bounded(l[i], w, h)
	if err := push(l, i); err != nil {
		return nil, err
	}
	return finish(l)
}

// Insert adds a new block, at pos when given (the blocks it covers are pushed down), else where there is room.
// Without pos, a block without a size tries every size from the default one down to the minimum of its form
// (largest surface first, the wider first on a tie). For each size, the first free cell is taken; if none fits, the
// other blocks are shortened by one row more (never below the minimum height of their form, never narrower) and the
// sizes are tried again. A block that arrives with a size keeps it as long as shortening the others makes room for
// it; when it does not, the smaller sizes are tried the same way, down to the minimum of its form.
// ErrNoRoom is returned when every other block is at its minimum height and the block still does not fit.
func Insert(blocks []Block, b Block, pos *Pos) ([]Block, error) {
	if indexOf(blocks, b.ID) >= 0 {
		return nil, ErrDuplicateBlock
	}
	if len(blocks) >= MaxBlocks {
		return nil, ErrTooManyBlocks
	}
	asked := b.W != 0 || b.H != 0
	f, known := FormByName(b.Form)
	if known { // a dimension left out is the default one of the form
		if b.W == 0 {
			b.W = f.Default.W
		}
		if b.H == 0 {
			b.H = f.Default.H
		}
	}
	b.Col = min(max(b.Col, 0), Columns-1)
	b.W, b.H = bounded(b, b.W, b.H)
	if pos == nil {
		passes := [][]Size{{{b.W, b.H}}}
		if known {
			var all []Size
			for w := b.W; w >= f.Min.W; w-- {
				for h := b.H; h >= f.Min.H; h-- {
					all = append(all, Size{w, h})
				}
			}
			sort.SliceStable(all, func(i, j int) bool {
				if a, c := all[i].W*all[i].H, all[j].W*all[j].H; a != c {
					return a > c
				}
				return all[i].W > all[j].W
			})
			if asked && len(all) > 1 {
				passes = append(passes, all[1:]) // the size asked first, with the others shortened; then the smaller ones
			} else if !asked && len(all) > 0 {
				passes = [][]Size{all}
			}
		}
		for _, cands := range passes {
			for k := 0; ; k++ {
				l, shortened := clone(blocks), false
				if k > 0 {
					for i := range l {
						mh := 1
						if bf, ok := FormByName(l[i].Form); ok {
							mh = bf.Min.H
						}
						if h := min(l[i].H, max(mh, l[i].H-k)); h != min(l[i].H, max(mh, l[i].H-k+1)) {
							shortened = true
						}
						l[i].H = min(l[i].H, max(mh, l[i].H-k))
					}
					l = Settle(l)
				}
				for _, c := range cands {
					if p, ok := FirstFree(l, c.W, c.H); ok {
						b.W, b.H, b.Col, b.Row = c.W, c.H, p.Col, p.Row
						return finish(append(l, b))
					}
				}
				if k > 0 && !shortened {
					break
				}
			}
		}
		return nil, ErrNoRoom
	}
	b.Col, b.Row = pos.Col, pos.Row
	l := append(clone(blocks), b)
	return MoveTo(l, b.ID, pos.Col, pos.Row)
}

// Replace puts b in place of the block of the same id. The size is the one asked (the old one when b gives none),
// brought inside the bounds of the form of b. The cell is the one given, else the old one pulled left to fit; a given
// cell where the block does not fit is refused. The blocks it covers are pushed down, then the layout is packed.
func Replace(blocks []Block, b Block, pos *Pos) ([]Block, error) {
	i := indexOf(blocks, b.ID)
	if i < 0 {
		return nil, ErrUnknownBlock
	}
	l := clone(blocks)
	w, h := b.W, b.H
	if w == 0 { // a dimension not asked: the block keeps its own
		w = l[i].W
	}
	if h == 0 {
		h = l[i].H
	}
	b.W, b.H = formBounded(b.Form, w, h)
	b.Col, b.Row = l[i].Col, l[i].Row
	if pos != nil {
		if err := checkCell(b.W, pos.Col, pos.Row); err != nil {
			return nil, err
		}
		b.Col, b.Row = pos.Col, pos.Row
	} else {
		b.Col = min(b.Col, Columns-b.W)
	}
	l[i] = b
	if err := push(l, i); err != nil {
		return nil, err
	}
	return finish(l)
}

// Remove takes the block out and packs the layout.
func Remove(blocks []Block, id string) ([]Block, error) {
	i := indexOf(blocks, id)
	if i < 0 {
		return nil, ErrUnknownBlock
	}
	l := append(clone(blocks[:i]), blocks[i+1:]...)
	return Settle(l), nil
}
