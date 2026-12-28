package collector

import "slices"

// paceGapIntervals is how many intervals a pause between two samples may last before they are no longer joined: a collection that stopped for hours must not leave a rate that is the mean of the hole.
const paceGapIntervals = 4

// paceSilence is how many mean intervals between steps a counter may stand still at the end of its window before the
// silence counts in its speed.
const paceSilence = 2

// pace is the speed of a counter, per second, with what is known of it.
type pace struct {
	rate  float64
	known bool // measured: a 0 is then a counter that stands still, not one that is not known
	// rough: the counter moved once only in the window, so that its speed is that of the whole span of the window and the
	// moment of its steps is not known.
	rough bool
	// since and until are the two instants (ms) it was measured between, set when known: the counters that make a sum
	// are measured between the same two, so that their speeds add up to that of the sum.
	since, until int64
}

// counterPace is the one speed of a counter kept over the live window, for every rate "now" of the product.
//   - It starts again after the last fall of the counter (a reset, a topic created again) and after the last pause
//     longer than paceGapIntervals times the median interval of the window, or times every, the interval of the readings
//     (ms), when that is longer: each action reads the cluster again, and a dozen of these readings in a few seconds do
//     not make a hole of the pause before the next regular one.
//   - It is measured from the first to the last step seen: a counter that moves once a minute is then neither
//     over nor under estimated according to the moment of the window it was read at. With one step only the whole
//     span is taken and the result is rough; with none the counter stands still (0, measured).
//   - The silence after the last step counts when it lasts more than paceSilence times the mean interval of the steps.
//   - Fewer than two samples after that, or samples that span less than half of every: not known. Steps closer than that to each other
//     are one step: what came in a fraction of a second is not a speed.
func counterPace(points []counter, every int64) pace {
	start := 0
	if n := len(points); n >= 3 {
		gaps := make([]int64, n-1)
		for i := 1; i < n; i++ {
			gaps[i-1] = points[i].at - points[i-1].at
		}
		sorted := slices.Clone(gaps)
		slices.Sort(sorted)
		if usual := max(sorted[len(sorted)/2], every); usual > 0 {
			for i, g := range gaps {
				if g > paceGapIntervals*usual {
					start = i + 1
				}
			}
		}
	}
	for i := max(start, 1); i < len(points); i++ {
		if points[i].v < points[i-1].v {
			start = i
		}
	}
	seg := points[start:]
	if len(seg) < 2 || seg[len(seg)-1].at <= seg[0].at || tooClose(seg[0].at, seg[len(seg)-1].at, every) {
		return pace{}
	}
	first, last, steps := -1, -1, 0
	for i := 1; i < len(seg); i++ {
		if seg[i].v > seg[i-1].v {
			steps++
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	per := func(a, b counter) float64 { return float64(b.v-a.v) * 1000 / float64(b.at-a.at) }
	switch {
	case first < 0:
		return pace{known: true, since: seg[0].at, until: seg[len(seg)-1].at}
	case first == last || tooClose(seg[first].at, seg[last].at, every):
		return pace{rate: per(seg[0], seg[len(seg)-1]), known: true, rough: true, since: seg[0].at, until: seg[len(seg)-1].at}
	}
	// A counter that has been still for longer than paceSilence times the mean interval of its steps is slowing down or
	// stopped: the silence since its last step counts then, else a group that stopped would keep its speed all the window.
	end := seg[last]
	if mean := (seg[last].at - seg[first].at) / int64(steps-1); seg[len(seg)-1].at-end.at > paceSilence*mean {
		end = seg[len(seg)-1]
	}
	return pace{rate: per(seg[first], end), known: true, since: seg[first].at, until: end.at}
}

// readEvery is the interval between two regular readings of the offsets, ms: that of the configuration, or the wait in force when the
// collection slowed down.
func (c *Cluster) readEvery() int64 {
	return max(c.cfg.Collect.OffsetsInterval.Milliseconds(), c.offsetsWait.Load())
}
