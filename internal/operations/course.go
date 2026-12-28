package operations

import (
	"cmp"
	"slices"

	"koncierge/internal/store"
)

// courseColumns bounds the points of a course.
const courseColumns = 240

// LeaderStop is a stop that took the leaders of a unit away, and when they were led again.
type LeaderStop struct {
	Down    int64
	LedAt   int64 // 0: not seen led again
	Leaders int   // the leaders of the unit before the operation
}

// CourseInput is what a course is made of.
type CourseInput struct {
	Captures []store.Capture // by date
	From, To int64
	EveryMs  int64 // the interval of the captures
	Gone     bool  // From is the departure of a broker: the capture of that date already lacks it
	Stops    []LeaderStop
	Away     *int // the leaders away as measured at the latest capture; nil: not known
}

// Course is how what a stop troubles went over a window, for the whole cluster.
type Course struct {
	StepMs int64      `json:"step_ms"`
	Points [][4]int64 `json:"points"`            // [at, under_replicated, under_min_isr, offline], the worst of each column
	Lead   [][2]int64 `json:"leaders,omitempty"` // [at, leaders away], in steps
	Before *int       `json:"before,omitempty"`  // partitions under replicated before the window
	Most   *int       `json:"most,omitempty"`    // most partitions under replicated; absent: nothing measured
	Gaps   [][2]int64 `json:"gaps,omitempty"`    // [from, to] with nothing measured
}

// CourseOf makes the course of a window (pure); nil when no capture is in it. A failed capture measured nothing (its counts are
// 0): it is a hole, as is a silence of more than three intervals.
func CourseOf(in CourseInput) *Course {
	c := &Course{StepMs: max(in.EveryMs, (in.To-in.From)/courseColumns+1), Points: [][4]int64{}}
	seen, failed := false, false
	last := in.From // the latest moment measured
	hole := func(to int64) {
		if failed || (in.EveryMs > 0 && to-last > staleIntervals*in.EveryMs) {
			c.Gaps = append(c.Gaps, [2]int64{last, to})
		}
	}
	for _, x := range in.Captures {
		if x.TS > in.To {
			continue
		}
		if x.Status != store.CaptureFailed && (x.TS < in.From || x.TS == in.From && !in.Gone) {
			n := x.UnderReplicated
			c.Before = &n
		}
		if x.TS < in.From {
			continue
		}
		seen = true
		if x.Status == store.CaptureFailed {
			failed = true
			continue
		}
		hole(x.TS)
		last, failed = x.TS, false
		if c.Most == nil || x.UnderReplicated > *c.Most {
			n := x.UnderReplicated
			c.Most = &n
		}
		at := in.From + (x.TS-in.From)/c.StepMs*c.StepMs
		if n := len(c.Points); n == 0 || c.Points[n-1][0] != at {
			c.Points = append(c.Points, [4]int64{at})
		}
		p := &c.Points[len(c.Points)-1]
		p[1], p[2], p[3] = max(p[1], int64(x.UnderReplicated)), max(p[2], int64(x.UnderMinISR)), max(p[3], int64(x.Offline))
	}
	if !seen {
		return nil
	}
	measured := last
	hole(in.To)
	c.Lead = leadersAway(in, measured)
	return c
}

// leadersAway is the leaders away in steps: up at each stop, down when they are led again, ending on what was measured.
func leadersAway(in CourseInput, measured int64) [][2]int64 {
	var moves [][2]int64 // [at, change]
	for _, s := range in.Stops {
		if s.Down == 0 {
			continue
		}
		moves = append(moves, [2]int64{s.Down, int64(s.Leaders)})
		if s.LedAt > 0 {
			moves = append(moves, [2]int64{s.LedAt, -int64(s.Leaders)})
		}
	}
	if len(moves) == 0 {
		return nil
	}
	slices.SortStableFunc(moves, func(a, b [2]int64) int { return cmp.Compare(a[0], b[0]) })
	out := [][2]int64{{in.From, 0}}
	put := func(at, n int64) {
		if out[len(out)-1][0] == at {
			out[len(out)-1][1] = n
		} else {
			out = append(out, [2]int64{at, n})
		}
	}
	var n int64
	for _, m := range moves {
		n += m[1]
		if m[0] <= in.To {
			put(max(m[0], in.From), n)
		}
	}
	if in.Away != nil && measured >= out[len(out)-1][0] {
		put(measured, int64(*in.Away))
	}
	return out
}
