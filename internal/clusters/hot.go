package clusters

import "strings"

// hotShare is the share of a machine's processor or memory from which it is saturated; hotMinimum how long, in seconds, it must
// stay there for it to be a stretch and not a spike.
const (
	hotShare   = 0.85
	hotMinimum = int64(5 * 60)
	// hotGap is how long nothing may be measured inside a stretch: past it nothing says that the machine stayed saturated.
	hotGap = int64(15 * 60)
)

// HotSpan is a stretch over which the processor or the memory of a machine stayed saturated, in seconds since the Unix epoch.
type HotSpan struct {
	From int64 `json:"from"`
	// To is the end of the last measure over the share; absent while it goes on.
	To   *int64  `json:"to,omitempty"`
	Peak float64 `json:"peak"`
}

// hotKey says whether the key of a series of a host (`host|metric|item`) is the processor or the memory of the machine.
func hotKey(key string) bool {
	parts := strings.SplitN(key, "|", 3)
	return len(parts) == 3 && parts[2] == "" && (parts[1] == "cpu_busy" || parts[1] == "memory_used_ratio")
}

// hotSpanOf is the last stretch of [from, to) over hotShare in the points (shares, a point per step seconds), lasting
// hotMinimum at least by its measures: a gap of hotGap at most between two points over the share neither closes the stretch nor
// adds to its length, a longer one ends it. A point that stands for hotMinimum alone (a series read at 5 minutes, each point the
// highest of its slice) needs a second one, so that a spike of a minute is not a stretch of five. It goes on while its last point is
// less than hotGap before the present: only then does nothing say that it has ended. Nil when there is none.
func hotSpanOf(points []CurvePoint, step, from, to, present int64) *HotSpan {
	var out *HotSpan
	var run *HotSpan
	var last, measured int64
	closeRun := func(ongoing bool) {
		if run != nil && measured*step >= hotMinimum && (step < hotMinimum || measured >= 2) {
			s := *run
			if !ongoing {
				end := last + step
				s.To = &end
			}
			out = &s
		}
		run, measured = nil, 0
	}
	for _, p := range points {
		if p.T < from || p.T >= to {
			continue
		}
		if run != nil && p.T-last > hotGap {
			closeRun(false)
		}
		if p.V < hotShare {
			closeRun(false)
			continue
		}
		if run == nil {
			run = &HotSpan{From: p.T}
		}
		run.Peak = max(run.Peak, p.V)
		last = p.T
		measured++
	}
	closeRun(run != nil && present-last <= hotGap)
	return out
}
