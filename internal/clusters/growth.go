package clusters

import (
	"cmp"
	"slices"

	"koncierge/internal/series"
)

// Growth: what a topic, a family or a broker has gained (or lost) in each column of a period. The value is signed: the last value
// of the column minus the last value known before it (the first of the column when there is none), so that the columns added up
// give the growth of the period. A column with no measure is absent, not zero. It does not go through orgKeyRun, which keeps the
// peaks of the gauges and the means of the counters.

// Rows of the growth grid: the 36 greatest growths and the 12 greatest falls, the places left free by one side going to the other.
const (
	growthUp   = 36
	growthDown = orgHeatRows - growthUp
)

// growthRun takes the points of one series block by block (time order, the first ones may be before from) and keeps what the columns
// need of them: the first and the last value of each, and the last value known before the period.
type growthRun struct {
	from, to    int64
	cols        int
	first, last []float64
	has         []bool
	before      float64
	known       bool
	lastT       int64
	n           int
	done        bool // a point at or after the end was met: the others do not count
}

func newGrowthRun(from, to int64, cols int) *growthRun {
	if cols <= 0 || to <= from {
		return &growthRun{}
	}
	return &growthRun{from: from, to: to, cols: cols, first: make([]float64, cols), last: make([]float64, cols), has: make([]bool, cols)}
}

func (g *growthRun) feed(pts []series.Point) {
	if g.cols == 0 {
		return
	}
	for _, p := range pts {
		if g.done {
			return
		}
		g.n++
		if g.n > 1 && p.T <= g.lastT {
			continue
		}
		g.lastT = p.T
		if p.T >= g.to {
			g.done = true
			return
		}
		if p.T < g.from {
			g.before, g.known = float64(p.V), true
			continue
		}
		c := int((p.T - g.from) * int64(g.cols) / (g.to - g.from))
		if c >= g.cols {
			continue
		}
		if !g.has[c] {
			g.first[c], g.has[c] = float64(p.V), true
		}
		g.last[c] = float64(p.V)
	}
}

// cells gives the growth of each column: its last value minus the last one known before it.
func (g *growthRun) cells() ([]float64, []bool) {
	if g.cols == 0 {
		return nil, nil
	}
	out := make([]float64, g.cols)
	before, known := g.before, g.known
	for c := range out {
		if !g.has[c] {
			continue
		}
		base := g.first[c]
		if known {
			base = before
		}
		out[c], before, known = g.last[c]-base, g.last[c], true
	}
	return out, g.has
}

// growthCells cuts the points of one series (time order, the first ones may be before from) into cols columns of [from, to).
func growthCells(pts []series.Point, from, to int64, cols int) ([]float64, []bool) {
	g := newGrowthRun(from, to, cols)
	g.feed(pts)
	return g.cells()
}

// total is the growth of the period: the columns added up.
func (o *orgCells) total() float64 {
	sum := 0.0
	for i, ok := range o.has {
		if ok {
			sum += o.sum[i]
		}
	}
	return sum
}

// growthItem is a row of the growth grid before it is drawn.
type growthItem struct {
	name string
	o    *orgCells
}

// rankGrowth sorts the rows from the greatest growth to the greatest fall, keeps the 36 greatest growths and the 12 greatest falls
// (the places one side leaves free go to the other) and gives the others in rest. after is how many drawn rows stand before the
// folded one: those that grew. positive is the growth of all the rows that grew, folded ones included.
func rankGrowth(list []growthItem) (drawn, rest []growthItem, after int, positive float64) {
	slices.SortFunc(list, func(a, b growthItem) int {
		return cmp.Or(cmp.Compare(b.o.total(), a.o.total()), cmp.Compare(a.name, b.name))
	})
	for _, it := range list {
		positive += max(it.o.total(), 0)
	}
	if len(list) <= orgHeatRows {
		for _, it := range list {
			if it.o.total() > 0 {
				after++
			}
		}
		return list, nil, after, positive
	}
	ups := 0
	for _, it := range list {
		if it.o.total() > 0 {
			ups++
		}
	}
	downs := len(list) - ups
	up, down := min(ups, growthUp), min(downs, growthDown)
	// The places one side leaves free go to the other.
	if up < growthUp {
		down = min(downs, orgHeatRows-up)
	} else if down < growthDown {
		up = min(ups, orgHeatRows-down)
	}
	drawn = append(slices.Clone(list[:up]), list[len(list)-down:]...)
	return drawn, list[up : len(list)-down], up, positive
}

// foldGrowth adds up the folded rows column by column, signed (a fall takes from a growth), and tells the part of the growth of
// the folded rows in the growth of all the rows that grew.
func foldGrowth(rest []growthItem, cols int, positive float64) (*orgCells, *float64) {
	sum, grew := newOrgCells(cols), 0.0
	for _, it := range rest {
		sum.add(it.o.sum, it.o.has, 1)
		grew += max(it.o.total(), 0)
	}
	return sum, shareOf(grew, positive)
}

// shareOf is the part of positive that growth makes; nil when nothing grew.
func shareOf(growth, positive float64) *float64 {
	if positive <= 0 {
		return nil
	}
	s := max(growth, 0) / positive
	return &s
}

// growthOut gives the columns as the grids do: nil where there is no measure.
func growthOut(cells []float64, has []bool) []*float64 {
	out := make([]*float64, len(cells))
	for i, ok := range has {
		if ok {
			out[i] = &cells[i]
		}
	}
	return out
}
