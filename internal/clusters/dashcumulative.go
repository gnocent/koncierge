package clusters

import (
	"cmp"
	"context"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/dashboard"
	"koncierge/internal/series"
	"koncierge/internal/store"
)

// dashCumulative answers a block of the form cumulative: what the group of the block wrote and read over its window,
// from the series of the collection alone. The window ends with the slot of 5 min in progress and holds as many slots as
// its length does.
func (h *handlers) dashCumulative(ctx context.Context, c *Cluster, b dashboard.Block, see bool, out blockData) (blockData, error) {
	ans := &cumulativeData{State: "empty", Topics: []string{}, Written: []*int64{}, Read: []*int64{}, Marks: []cumulativeMark{}}
	out.Cumulative = ans
	if c.coll == nil || len(b.Select.Names) == 0 {
		return out, nil
	}
	group := b.Select.Names[0]
	step := int64(collector.StepAgg)
	to := h.reg.clk.Now().Unix() / step * step
	from := to - int64(dashboard.WindowLen(b.Window)/time.Second) + step
	ans.From, ans.Step = from, step
	// A share group validates no position: there is nothing else to read.
	if t := c.coll.Latest().Topology; t != nil {
		if g := t.Group(group); g != nil && g.Type == "share" {
			ans.State = "share"
			return out, nil
		}
	}

	// The topics read now, and those with a series in the window: a topic the group left since must not pass for a
	// reader that stopped.
	current := groupTopics(c, []string{group})[group]
	topics := slices.Clone(current)
	// By prefix, in the index of the keys: the pairs of the other groups are not read.
	err := c.hist.EachSeriesBlockUnder(ctx, collector.KindGroupCommit, group+"|", collector.StepAgg,
		series.SpanStart(from, 86400), to, func(k store.SeriesBlock) error {
			// A topic name holds no "|": another one means a group whose ID starts with this one.
			if t := k.Key[len(group)+1:]; !strings.Contains(t, "|") {
				topics = append(topics, t)
			}
			return nil
		})
	if err != nil {
		return out, err
	}
	slices.Sort(topics)
	topics = slices.Compact(topics)
	keys := make([]string, len(topics))
	for i, t := range topics {
		keys[i] = group + "|" + t
	}

	points, err := c.cumulativePoints(ctx, collector.KindGroupCommit, keys, from, to)
	if err != nil {
		return out, err
	}
	commits := map[string][]series.Point{}
	for _, t := range topics {
		pts := points[group+"|"+t]
		if len(pts) > 0 {
			commits[t] = pts
		}
		if len(pts) > 0 || slices.Contains(current, t) {
			ans.Topics = append(ans.Topics, t)
		}
	}
	groupPoints := func(kind string) ([]series.Point, error) {
		got, err := c.cumulativePoints(ctx, kind, []string{group}, from, to)
		return got[group], err
	}
	total, err := groupPoints(collector.KindGroupTotal)
	if err != nil {
		return out, err
	}
	parts, err := groupPoints(collector.KindGroupParts)
	if err != nil {
		return out, err
	}
	var lagErr error
	samples, marks := cumulate(commits, total, parts, from, to, func(topic string) []series.Point {
		got, err := c.cumulativePoints(ctx, collector.KindGroupLag, []string{group + "|" + topic}, from, to)
		lagErr = cmp.Or(lagErr, err)
		return got[group+"|"+topic]
	})
	if lagErr != nil {
		return out, lagErr
	}

	present := 0
	for _, s := range samples {
		if s.Present {
			present++
		}
	}
	if present < 2 {
		return out, nil
	}
	ans.State, ans.Marks = "ok", recentMarks(marks)
	ans.Step = cumulativeStep(dashboard.WindowLen(b.Window))
	columns := cumulativeColumns(samples, from, ans.Step)
	for _, s := range columns {
		var written, read *int64
		if s.Present {
			written, read = &s.Written, &s.Read
		}
		ans.Written, ans.Read = append(ans.Written, written), append(ans.Read, read)
	}
	worst, _ := cumulativeLargest(columns, to+1) // there is one: two samples at least are present
	ans.Worst = &cumulativeWorst{T: worst.T, Lag: worst.Written - worst.Read,
		// On the samples: the columns do not keep the one where the writes reached what was read.
		Own: cumulativeOwn(samples, worst)}
	behind, err := groupPoints(collector.KindGroupBehind)
	if err != nil {
		return out, err
	}
	if v, ok := valuesByTime(behind)[worst.T]; ok {
		ans.Worst.Behind = &v
	}
	// On all the marks: a move back that the answer no longer shows still falsifies a speed.
	ans.Rates = cumulativeRatesOf(columns, marks, cumulativeChanges(parts, from, to), to)
	return out, nil
}

// cumulativeStep is the length in seconds of a column of the drawing, by the window.
func cumulativeStep(window time.Duration) int64 {
	switch {
	case window <= 24*time.Hour:
		return int64(collector.StepAgg)
	case window <= 72*time.Hour:
		return 900
	case window <= 7*24*time.Hour:
		return 1800
	}
	return 3600
}

// cumulativeColumns keeps one sample of 5 min per column of step seconds from from: that of the largest lag, so that a
// peak is not lost, and the most recent one in the last column, so that the drawing ends at what is now. A column
// without a point is not Present.
func cumulativeColumns(samples []cumulativeSample, from, step int64) []cumulativeSample {
	out := make([]cumulativeSample, (samples[len(samples)-1].T-from)/step+1)
	for _, s := range samples {
		i := (s.T - from) / step
		kept := &out[i]
		if s.Present && (!kept.Present || i == int64(len(out)-1) || s.Written-s.Read > kept.Written-kept.Read) {
			*kept = s
		}
	}
	return out
}

// cumulativeLargest is the sample of the largest lag dated before until, the first of them when several have it.
func cumulativeLargest(columns []cumulativeSample, until int64) (worst cumulativeSample, found bool) {
	for _, s := range columns {
		if s.Present && s.T < until && (!found || s.Written-s.Read > worst.Written-worst.Read) {
			worst, found = s, true
		}
	}
	return worst, found
}

// cumulativeOwn is the time in seconds between the moment the writes reached what the group had read at the sample
// worst and that sample: from the last present sample before it that had not written that much, in a straight line to the
// next present one. Zero without lag, nil when the writes were there already at the start of the window.
func cumulativeOwn(samples []cumulativeSample, worst cumulativeSample) *int64 {
	if worst.Written <= worst.Read {
		return new(int64)
	}
	next := worst
	for i := len(samples) - 1; i >= 0; i-- {
		s := samples[i]
		if !s.Present || s.T >= worst.T {
			continue
		}
		if s.Written <= worst.Read {
			// next has written more than worst.Read, or the walk would have stopped on it.
			at := float64(s.T) + float64(worst.Read-s.Written)/float64(next.Written-s.Written)*float64(next.T-s.T)
			own := int64(math.Round(float64(worst.T) - at))
			return &own
		}
		next = s
	}
	return nil
}

// cumulativeRatesOf is the speed of writing and of reading while the gap widened: from the last column under 5 % of the
// largest lag, or the first one, to that largest lag. current is the slot in progress, which has not lasted 5 min and so
// bounds nothing. Nil when there is no such stretch, or when the position went back or the partitions of the group
// changed in it: a move back is not a reading, and a move across a change is not counted.
func cumulativeRatesOf(columns []cumulativeSample, marks []cumulativeMark, changes []int64, current int64) *cumulativeRates {
	worst, ok := cumulativeLargest(columns, current)
	lag := worst.Written - worst.Read
	if !ok || lag <= 0 {
		return nil
	}
	var start cumulativeSample
	for _, s := range columns {
		if !s.Present || s.T >= worst.T {
			continue
		}
		if !start.Present || (s.Written-s.Read)*20 < lag {
			start = s
		}
	}
	if !start.Present {
		return nil
	}
	for _, m := range marks {
		if (m.Kind == "back" || m.Kind == "recreated") && m.To > start.T && m.T < worst.T {
			return nil
		}
	}
	// The first change after the start of the stretch.
	if i, _ := slices.BinarySearch(changes, start.T+1); i < len(changes) && changes[i] <= worst.T {
		return nil
	}
	seconds := float64(worst.T - start.T)
	return &cumulativeRates{From: start.T, To: worst.T,
		Written: float64(worst.Written-start.Written) / seconds, Read: float64(worst.Read-start.Read) / seconds}
}

// cumulativePoints reads the points of 5 min of each key from from to to, both included.
func (c *Cluster) cumulativePoints(ctx context.Context, kind string, keys []string, from, to int64) (map[string][]series.Point, error) {
	// SeriesOf merges the blocks of a key: each run of the server stores its own segment of a day.
	blocks, err := c.coll.SeriesOf(ctx, kind, keys, collector.StepAgg, from, to)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]series.Point, len(blocks))
	for key, b := range blocks {
		out[key] = b.Points(from, to+1)
	}
	return out, nil
}

const (
	cumulativeStopped = 900 // seconds without reading, while the writes move, that make a mark
	cumulativeMarks   = 20  // the most recent marks are kept
)

// cumulativeSample is one slot of 5 min. Without Present, the slot has no position or no lag, and Written and Read
// say nothing.
type cumulativeSample struct {
	T             int64
	Written, Read int64
	Present       bool
}

// cumulate adds up what a group read since from (Unix seconds, aligned on 5 min), one sample per slot up to to: commits
// are the points of group_commit of each topic, total and parts those of group_total and group_parts of the group, all
// in time order. Read is the sum of the moves of the positions, and written is read plus the lag, so that the gap drawn
// is the lag of the other screens. lagOf gives the points of group_lag of a topic: it is asked once at most, and only
// for a topic whose position falls, to tell a reader gone back from a topic created again.
func cumulate(commits map[string][]series.Point, total, parts []series.Point, from, to int64,
	lagOf func(topic string) []series.Point,
) ([]cumulativeSample, []cumulativeMark) {
	step := int64(collector.StepAgg)

	changes := cumulativeChanges(parts, from, to)

	moves := map[int64]int64{} // what the slot adds to read, all topics
	positions := map[int64]bool{}
	marks := []cumulativeMark{}
	recreated := map[int64]bool{}
	for _, topic := range slices.Sorted(maps.Keys(commits)) {
		var last series.Point
		known := false
		var topicLags map[int64]int64
		for _, p := range commits[topic] {
			if p.T < from || p.T > to {
				continue
			}
			positions[p.T] = true
			if known {
				// The first change after the last known point: the move runs over holes.
				i, _ := slices.BinarySearch(changes, last.T+1)
				if i == len(changes) || changes[i] > p.T {
					move := p.V - last.V
					if move < 0 {
						if topicLags == nil {
							topicLags = valuesByTime(lagOf(topic))
						}
						mark := cumulativeMark{T: last.T, To: p.T, Kind: "back", Topic: topic}
						was, ok1 := topicLags[last.T]
						is, ok2 := topicLags[p.T]
						// The end of the topic (position plus lag) only falls when the topic is new: nothing was read back.
						if ok1 && ok2 && move+is-was < 0 {
							mark.Kind, move, recreated[p.T] = "recreated", 0, true
						}
						marks = append(marks, mark)
					}
					moves[p.T] += move
				}
			}
			last, known = p, true
		}
	}

	lags := valuesByTime(total)
	var out []cumulativeSample
	var read int64
	// The stretch during which read does not move: since is its last sample before the writes moved, so that a reader
	// with nothing to read is not a stopped one. A hole, a change of partitions or a new topic ends it.
	var last cumulativeSample
	var since, until int64
	flush := func() {
		if since != 0 && until-since >= cumulativeStopped {
			marks = append(marks, cumulativeMark{T: since, To: until, Kind: "stopped"})
		}
		since = 0
	}
	for t := from; t <= to; t += step {
		read += moves[t] // kept even without a lag: the next sample carries it
		s := cumulativeSample{T: t}
		if lag, ok := lags[t]; ok && positions[t] {
			s.Written, s.Read, s.Present = read+lag, read, true
		}
		out = append(out, s)

		_, changed := slices.BinarySearch(changes, t)
		still := s.Present && last.Present && s.Read == last.Read && !changed && !recreated[t]
		switch {
		case !still:
			flush()
		case since == 0 && s.Written > last.Written:
			since, until = last.T, t
		case since != 0:
			until = t
		}
		last = s
	}
	flush()

	slices.SortStableFunc(marks, func(a, b cumulativeMark) int { return cmp.Or(cmp.Compare(a.To, b.To), cmp.Compare(a.T, b.T)) })
	return out, marks
}

// cumulativeChanges are the slots from from to to where the group gained or lost partitions, parts being the points of
// group_parts in time order: a move across one of them is not a reading.
func cumulativeChanges(parts []series.Point, from, to int64) []int64 {
	var changes []int64
	var before int64
	seen := false
	for _, p := range parts {
		if p.T < from || p.T > to {
			continue
		}
		if seen && p.V != before {
			changes = append(changes, p.T)
		}
		before, seen = p.V, true
	}
	return changes
}

// recentMarks keeps the last marks of a list in time order, those that the answer holds.
func recentMarks(marks []cumulativeMark) []cumulativeMark {
	return marks[max(len(marks)-cumulativeMarks, 0):]
}

func valuesByTime(points []series.Point) map[int64]int64 {
	out := make(map[int64]int64, len(points))
	for _, p := range points {
		out[p.T] = p.V
	}
	return out
}
