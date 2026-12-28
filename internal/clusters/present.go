package clusters

import (
	"time"

	"koncierge/internal/collector"
)

// presentFor is how old the reading of an agent may be and still be said to be of now: two minutes, a missed reading
// tolerated. Past it the value is not of now ("not measured since hh:mm"), and the estimate stands where one exists. It
// is the one age that every value of an agent said to be current is judged on: the lot, the volumes, the traffic of the
// map, the ceilings, the rules, the grids and the dashboard.
const presentFor = 2 * time.Minute

// presentValue says whether an agent that answered (ok) and whose values are of that date (ms) speaks of now (ms).
func presentValue(ok bool, at, now int64) bool {
	return ok && at > 0 && now-at <= presentFor.Milliseconds()
}

// presentAt is presentValue as the usable of cpuOf wants it, for a given now.
func presentAt(now int64) func(ok bool, at int64) bool {
	return func(ok bool, at int64) bool { return presentValue(ok, at, now) }
}

// presentSecs is presentFor in seconds, for the points of a series of an agent.
const presentSecs = int64(presentFor / time.Second)

// presentAgentWithin is how old the last point of a series of an agent, of that step (seconds), may be and be said to be of
// the date asked: presentFor for the series of a minute (a point is dated at the minute it was read); for a series of
// five minutes, which dates a point at the start of its slice, the step more, whatever it was read at since.
func presentAgentWithin(step int64) int64 {
	if step > int64(collector.StepCoarse) {
		return presentSecs + step
	}
	return presentSecs
}

// presentAgentPoint is presentPoint for a series of an agent, read at step seconds: its last point counts as the value
// of the date within presentAgentWithin of it, not within the 15 minutes that suit a column of an estimate. In the
// present, "now" is read on the series of a minute, never on a coarser one (a past date has no other).
func presentAgentPoint(points []CurvePoint, to, step int64) *float64 {
	v, _ := presentRateWithin(points, nil, to, presentAgentWithin(step))
	return v
}
