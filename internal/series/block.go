// Package series encodes fixed-step time series of int64 measures into
// compact, self-describing blocks and buffers the block in progress for tens
// of thousands of keys at once.
//
// A block covers one slice of time (an hour of per-partition detail, a day of
// aggregates) for one key, with one slot per step; a slot without a measure
// holds Missing. Blocks are opaque to the storage layer, which keeps one blob
// per (key, slice) and never looks inside.
//
// The package is pure: standard library only, no I/O.
package series

import (
	"fmt"
	"math"
	"slices"
)

// Missing marks a slot without a measure. It is reserved: a measure equal to
// Missing cannot be stored.
const Missing int64 = math.MinInt64

// Point is one present measure: value V observed at Unix second T.
type Point struct {
	T, V int64
}

// Block is a decoded series: Vals[i] is the measure at Start+i*Step seconds
// (Unix), or Missing. The zero Block is empty and safe to query.
type Block struct {
	Start int64   // Unix seconds of slot 0
	Step  int32   // seconds per slot, > 0 for a non-empty block
	Vals  []int64 // one entry per slot
}

// Len returns the number of slots.
func (b Block) Len() int { return len(b.Vals) }

// End returns the exclusive end of the block: the first second not covered.
func (b Block) End() int64 { return b.Start + int64(b.Step)*int64(len(b.Vals)) }

// Present returns the number of slots holding a measure.
func (b Block) Present() int {
	n := 0
	for _, v := range b.Vals {
		if v != Missing {
			n++
		}
	}
	return n
}

// slot returns the index of the slot containing t, or -1 when t is outside
// the block.
func (b Block) slot(t int64) int {
	if b.Step <= 0 || t < b.Start || t >= b.End() {
		return -1
	}
	return int((t - b.Start) / int64(b.Step))
}

// At returns the measure of the slot containing t, if present.
func (b Block) At(t int64) (int64, bool) {
	i := b.slot(t)
	if i < 0 || b.Vals[i] == Missing {
		return 0, false
	}
	return b.Vals[i], true
}

// LastAtOrBefore returns the most recent present measure whose timestamp is
// at or before t.
func (b Block) LastAtOrBefore(t int64) (ts, v int64, ok bool) {
	if b.Step <= 0 || len(b.Vals) == 0 || t < b.Start {
		return 0, 0, false
	}
	i := len(b.Vals) - 1
	if t < b.End() {
		i = int((t - b.Start) / int64(b.Step))
	}
	for ; i >= 0; i-- {
		if b.Vals[i] != Missing {
			return b.Start + int64(i)*int64(b.Step), b.Vals[i], true
		}
	}
	return 0, 0, false
}

// Points returns the present measures with from <= T < to, in time order.
// It returns nil when there are none.
func (b Block) Points(from, to int64) []Point {
	if pts := b.AppendPoints(nil, from, to); len(pts) > 0 {
		return pts
	}
	return nil
}

// AppendPoints appends to dst what Points returns: a reader of thousands of series reuses one buffer.
func (b Block) AppendPoints(dst []Point, from, to int64) []Point {
	if b.Step <= 0 || len(b.Vals) == 0 || to <= from || to <= b.Start || from >= b.End() {
		return dst
	}
	step := int64(b.Step)
	first := 0
	if from > b.Start {
		first = int(ceilDiv(from-b.Start, step))
	}
	last := len(b.Vals) - 1
	if to < b.End() {
		last = int(ceilDiv(to-b.Start, step)) - 1
	}
	// Grown once, to the number of slots: growing as it goes copies a long series several times.
	dst = slices.Grow(dst, max(last-first+1, 0))
	for i := first; i <= last; i++ {
		if b.Vals[i] != Missing {
			dst = append(dst, Point{T: b.Start + int64(i)*step, V: b.Vals[i]})
		}
	}
	return dst
}

// Downsample re-grids b to a larger step, a multiple of b.Step, keeping the
// last present measure of each new slot (the right choice for counters). The
// result starts on a multiple of step at or before b.Start. It panics when
// step is not a positive multiple of b.Step.
func Downsample(b Block, step int32) Block {
	if step <= 0 || b.Step <= 0 || step < b.Step || step%b.Step != 0 {
		panic(fmt.Sprintf("series: Downsample: step %d is not a multiple of %d", step, b.Step))
	}
	start := SpanStart(b.Start, int64(step))
	out := Block{Start: start, Step: step}
	if len(b.Vals) == 0 {
		return out
	}
	out.Vals = missingSlice(int(ceilDiv(b.End()-start, int64(step))))
	for i, v := range b.Vals {
		if v == Missing {
			continue
		}
		ts := b.Start + int64(i)*int64(b.Step)
		out.Vals[(ts-start)/int64(step)] = v
	}
	return out
}

// Merge combines blocks of the same step, contiguous or not, into one block
// covering their union; slots not covered by any block hold Missing. When
// blocks overlap, the later argument wins. Empty blocks are ignored; with no
// non-empty block the result is the zero Block. It panics when two non-empty
// blocks have different steps.
//
// The result spans from the earliest start to the latest end, so the caller
// should only merge blocks of one bounded query.
func Merge(blocks ...Block) Block {
	var out Block
	var end int64
	first := true
	for _, b := range blocks {
		if len(b.Vals) == 0 {
			continue
		}
		if first {
			out.Step, out.Start, end = b.Step, b.Start, b.End()
			first = false
			continue
		}
		if b.Step != out.Step {
			panic(fmt.Sprintf("series: Merge: step %d differs from %d", b.Step, out.Step))
		}
		out.Start = min(out.Start, b.Start)
		end = max(end, b.End())
	}
	if first || out.Step <= 0 {
		return Block{}
	}
	step := int64(out.Step)
	out.Vals = missingSlice(int(ceilDiv(end-out.Start, step)))
	for _, b := range blocks {
		for i, v := range b.Vals {
			if v == Missing {
				continue
			}
			ts := b.Start + int64(i)*int64(b.Step)
			out.Vals[(ts-out.Start)/step] = v
		}
	}
	return out
}

// SpanStart returns the start of the slice of length span (seconds) that
// contains t: the largest multiple of span at or before t.
func SpanStart(t, span int64) int64 {
	r := t % span
	if r < 0 {
		r += span
	}
	return t - r
}

// HourStart returns the start of the hour containing t.
func HourStart(t int64) int64 { return SpanStart(t, 3600) }

// DayStart returns the start of the UTC day containing t.
func DayStart(t int64) int64 { return SpanStart(t, 86400) }

// SlotsPerHour returns the number of slots of step seconds in an hour.
func SlotsPerHour(step int32) int { return int(3600 / step) }

func missingSlice(n int) []int64 {
	vals := make([]int64, n)
	for i := range vals {
		vals[i] = Missing
	}
	return vals
}

// ceilDiv returns ceil(a/b) for a >= 0 and b > 0.
func ceilDiv(a, b int64) int64 { return (a + b - 1) / b }
