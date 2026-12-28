package rules

import (
	"cmp"
	"slices"
	"time"
)

// ReplayStep is the pace of a replay: the series that a replay reads are kept at 5 minutes, so a
// rule is stepped once for each slice of 5 minutes.
const ReplayStep = 5 * time.Minute

// Point is what an object measured in one slice of 5 minutes. At is the date (ms) at which the rule
// would have read it, and a replay steps the rule on the slice that holds it: two points in the same
// slice are one, the last winning. A slice without a point is a slice without a measure. Ref is the
// reference of a relative rule, when HasRef; an absolute rule does not look at it.
type Point struct {
	At     int64
	Value  float64
	Ref    float64
	HasRef bool
	// Added are the values of the conditions added to the rule at that slice, in the order of Rule.And; nil for one that
	// has no measure in it.
	Added []*float64
	// Hold is how many slices the point stands for, from its own: a point of 5 minutes in a replay by the minute. 0 is 1.
	Hold int64
}

// Episode is a stretch of time during which a rule had at least one object in its problem: it
// begins when the first object enters (the rule having held for its duration) and ends when the last
// one leaves, as the problem of the rule in the live view does.
type Episode struct {
	Start int64 // ms
	// End is when the last object left (ms); 0 while Open.
	End int64
	// Open is an episode that is not over at the last slice replayed.
	Open bool
	// Duration is End - Start, or the time to the last slice replayed for an open episode (ms).
	Duration int64
	// Objects is how many distinct objects were in during the episode.
	Objects int
	// Top is the object that stayed in the longest, the one that crossed by the most on a tie.
	Top string
	// Worst is how far Top went beyond the threshold: its variation in % for a relative rule that has a
	// reference, else its value (in the unit of the metric), at its furthest during the episode.
	Worst float64
}

// Replayed is what a rule would have done over the points that a replay was given.
type Replayed struct {
	Episodes []Episode // oldest first
	Count    int
	// Total is the sum of the durations of the episodes (ms).
	Total int64
	// From and To are the first and the last slice that had a point (ms), 0 and 0 without any.
	From, To int64
	// Coarse says that the rule asks for less than the 5 minutes of a slice (its duration is shorter,
	// or it holds at once): it was replayed at 5 minutes, so that it may have sounded more often than
	// this says, on a crossing of less than a slice.
	Coarse bool
	// Top is the series of the object that was in the problem the most, nil when none was.
	Top *TopSeries
}

// TopSeries is the object of a replay that stayed in the problem the longest over all the episodes (the one that went the furthest on
// a tie): its measure at each slice of 5 minutes (the variation in % for a relative rule that has a reference, else the value) and the
// stretches during which it was in the problem. It comes from the same calculation as the episodes.
type TopSeries struct {
	Object string
	// Relative says that the values are variations in %.
	Relative bool
	Points   []SeriesPoint
	Spans    []Span
}

// SeriesPoint is the measure of an object in a slice: the date at which the rule reads it (ms) and the value.
type SeriesPoint struct {
	At    int64
	Value float64
}

// Span is a stretch during which an object was in the problem: from the slice that began it to the last one it was in (ms).
type Span struct {
	Start, End int64
	// Open: the object was still in at the last slice replayed.
	Open bool
}

// cursor walks the points of an object, slice by slice.
type cursor struct {
	object string
	points []Point
	next   int
}

// at is the point that stands for the slice, nil when none does; the slices are asked in order.
func (c *cursor) at(slot, step int64) *Point {
	for c.next < len(c.points) && c.points[c.next].At/step <= slot {
		c.next++
	}
	if c.next == 0 {
		return nil
	}
	if p := &c.points[c.next-1]; slot-p.At/step < max(p.Hold, 1) {
		return p
	}
	return nil
}

// Replay plays a rule on what the objects measured, a slice of 5 minutes at a time, from the first
// slice that has a point to the last, on a tracker of its own: what the rule would have said had it
// been followed during those days. Each slice calls Tracker.Step, with the objects that have a point
// in it; a slice that has none for an object is a value that was not measured, which is no crossing
// and which the tracker treats as it does live: an object that is in stays in, not measured, while it has later
// points, and leaves, after the duration of the rule and with the last value it had, once past its last point (it
// is gone: nothing says otherwise of a series that stopped). A rule is relative when it says so (Vs): a point without a
// reference then crosses nothing.
func Replay(r *Rule, objects map[string][]Point) Replayed {
	return ReplayAt(r, objects, ReplayStep)
}

// ReplayAt is Replay at another pace: a slice of `pace`, which is how often the points were measured. A rule is
// stepped once for each slice, so that it sees what it would have seen live, one measure of that length at a time.
func ReplayAt(r *Rule, objects map[string][]Point, pace time.Duration) Replayed {
	step := pace.Milliseconds()
	out := Replayed{Coarse: r.For < pace}
	var curs []*cursor
	var first, last int64
	byDate := func(a, b Point) int { return cmp.Compare(a.At, b.At) }
	for name, pts := range objects {
		if len(pts) == 0 {
			continue
		}
		if !slices.IsSortedFunc(pts, byDate) {
			pts = slices.Clone(pts)
			slices.SortFunc(pts, byDate)
		}
		lo, hi := pts[0].At/step, pts[len(pts)-1].At/step
		if len(curs) == 0 || lo < first {
			first = lo
		}
		if len(curs) == 0 || hi > last {
			last = hi
		}
		curs = append(curs, &cursor{object: name, points: pts})
	}
	if len(curs) == 0 {
		return out
	}
	out.From, out.To = first*step, last*step
	slices.SortFunc(curs, func(a, b *cursor) int { return cmp.Compare(a.object, b.object) })
	// ends is the first slice after the last point of each object, held: past it the object is gone.
	ends := make(map[string]int64, len(curs))
	for _, c := range curs {
		p := c.points[len(c.points)-1]
		ends[c.object] = p.At/step + max(p.Hold, 1)
	}

	var (
		tr      = Tracker{replay: true}
		open    bool
		start   int64
		dwell   map[string]int
		worst   map[string]float64
		readout []Reading
		// whole: the slices spent in the problem and the furthest point reached by each object over the whole replay; spans: its stretches.
		whole      = map[string]int{}
		wholeWorst = map[string]float64{}
		spans      = map[string][]Span{}
		lastIn     = map[string]int64{}
	)
	closeEpisode := func(end int64, still bool) {
		ep := Episode{Start: start, Objects: len(dwell), Open: still}
		if still {
			ep.Duration = end - start
		} else {
			ep.End, ep.Duration = end, end-start
		}
		best, bestN := "", -1
		for obj, n := range dwell {
			switch {
			case n > bestN, n == bestN && r.moreSevere(worst[obj], worst[best]),
				n == bestN && worst[obj] == worst[best] && obj < best:
				best, bestN = obj, n
			}
		}
		ep.Top, ep.Worst = best, worst[best]
		out.Episodes = append(out.Episodes, ep)
		out.Total += ep.Duration
		open = false
	}
	for slot := first; slot <= last; slot++ {
		at := slot * step
		readout = readout[:0]
		for _, c := range curs {
			got := c.at(slot, step)
			if got == nil {
				continue
			}
			rd := Reading{Object: c.object, Value: got.Value, Added: got.Added}
			if got.HasRef {
				ref := got.Ref
				rd.Ref = &ref
			}
			readout = append(readout, rd)
		}
		hits := tr.StepExisting(r, at, readout, func(obj string) bool { return slot >= ends[obj] })
		switch {
		case len(hits) > 0 && !open:
			open, start = true, at
			dwell, worst = map[string]int{}, map[string]float64{}
		case len(hits) == 0 && open:
			closeEpisode(at, false)
			continue
		}
		for _, h := range hits {
			k := r.key(h)
			if _, seen := worst[h.Object]; !seen || r.moreSevere(k, worst[h.Object]) {
				worst[h.Object] = k
			}
			dwell[h.Object]++
			if _, seen := wholeWorst[h.Object]; !seen || r.moreSevere(k, wholeWorst[h.Object]) {
				wholeWorst[h.Object] = k
			}
			whole[h.Object]++
			if prev, ok := lastIn[h.Object]; ok && prev == slot-1 {
				sp := spans[h.Object]
				sp[len(sp)-1].End = at
			} else {
				spans[h.Object] = append(spans[h.Object], Span{Start: at, End: at})
			}
			lastIn[h.Object] = slot
		}
	}
	if open {
		closeEpisode(last*step, true)
	}
	out.Count = len(out.Episodes)
	out.Top = topSeries(r, curs, whole, wholeWorst, spans, lastIn, last)
	return out
}

// topSeries builds the series of the object that stayed in the problem the most.
func topSeries(r *Rule, curs []*cursor, whole map[string]int, worst map[string]float64, spans map[string][]Span, lastIn map[string]int64, last int64) *TopSeries {
	best, bestN := "", 0
	for obj, n := range whole {
		switch {
		case n > bestN, n == bestN && r.moreSevere(worst[obj], worst[best]), n == bestN && worst[obj] == worst[best] && obj < best:
			best, bestN = obj, n
		}
	}
	if bestN == 0 {
		return nil
	}
	top := &TopSeries{Object: best, Relative: r.Relative(), Spans: spans[best]}
	if lastIn[best] == last {
		top.Spans[len(top.Spans)-1].Open = true
	}
	for _, c := range curs {
		if c.object != best {
			continue
		}
		for _, p := range c.points {
			v := p.Value
			if r.Relative() {
				if !p.HasRef {
					continue
				}
				ref := p.Ref
				var ok bool
				if v, ok = r.Change(p.Value, &ref); !ok {
					continue
				}
			}
			top.Points = append(top.Points, SeriesPoint{At: p.At, Value: v})
		}
	}
	return top
}

// moreSevere says whether a is further than b on the wrong side of the threshold: a higher value for
// a rule that watches for a rise, a lower one for a rule that watches for a fall.
func (r *Rule) moreSevere(a, b float64) bool {
	if r.Op == ">" || r.Op == ">=" {
		return a > b
	}
	return a < b
}
