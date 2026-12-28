package clusters

import (
	"context"
	"slices"

	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/streams"
)

const (
	// streamsLagWarn is the lag from which a lag that grows is said to rise.
	streamsLagWarn = int64(1000)
	// streamsLagStepMs is the step of the curve of a sub-topology: one point an hour over the 15 days.
	streamsLagStepMs = int64(3600_000)
	// streamsSlot is the step of the series read, in seconds; streamsSlots how many of them the 15 days hold.
	streamsSlot  = int64(collector.StepAgg)
	streamsSlots = int(streamsHistoryMs / 1000 / streamsSlot)
)

// streamsColumn is what the pass reads of a pair application-topic: the lag (messages) and the age of the oldest
// message not read (s) by slot, series.Missing where nothing was recorded; nil while no point is read.
type streamsColumn struct{ lag, behind []int64 }

// streamsSeries holds the columns of all the applications, by application then topic: a column by key and not a table
// by date, which would hold several times as much over 15 days.
type streamsSeries struct {
	start int64 // the date of slot 0 (s)
	apps  map[string]map[string]*streamsColumn
}

// of gives the columns of an application; nil when nothing was read.
func (s *streamsSeries) of(app string) map[string]*streamsColumn {
	if s == nil {
		return nil
	}
	return s.apps[app]
}

// add lays the points of a block of the key "application|topic" in its column: the application is the one whose name,
// followed by "|", opens the key (the longest one when two do).
func (s *streamsSeries) add(names map[string]bool, k string, b series.Block, behind bool) {
	app := ""
	for j := 0; j < len(k); j++ {
		if k[j] == '|' && names[k[:j]] {
			app = k[:j]
		}
	}
	if app == "" {
		return
	}
	t := k[len(app)+1:]
	if s.apps[app] == nil {
		s.apps[app] = map[string]*streamsColumn{}
	}
	col := s.apps[app][t]
	if col == nil {
		col = &streamsColumn{}
		s.apps[app][t] = col
	}
	eachPointFrom(b, s.start, func(at, v int64) {
		i := int((at - s.start) / streamsSlot)
		if i >= streamsSlots {
			return
		}
		if col.lag == nil {
			// both columns in one block: apart, each would be rounded up to whole pages, a fifth more
			both := streamsMissingOf(2 * streamsSlots)
			col.lag, col.behind = both[:streamsSlots:streamsSlots], both[streamsSlots:]
		}
		if behind {
			col.behind[i] = v
		} else {
			col.lag[i] = v
		}
	})
}

// streamsMissing is a column without any point.
func streamsMissing() []int64 { return streamsMissingOf(streamsSlots) }

func streamsMissingOf(n int) []int64 {
	out := make([]int64, n)
	for i := range out {
		out[i] = series.Missing
	}
	return out
}

// streamsAny says whether a column holds a point.
func streamsAny(col []int64) bool {
	return slices.ContainsFunc(col, func(v int64) bool { return v != series.Missing })
}

// streamsSubLag is the lag of one sub-topology in time. Rising says "le retard monte": at least streamsLagWarn and at
// least double the first value of the period; the screen writes both values, never a date. Known is false when a
// lag is missing on all the points (no curve, never 0).
type streamsSubLag struct {
	Index int   `json:"index"`
	Known bool  `json:"known"`
	First int64 `json:"first"`
	Now   int64 `json:"now"`
	// lastAt is the date (ms) of the reading that Now holds; 0 without one.
	lastAt int64
	// NowKnown is false when the last point is older than two steps of the collection: the lag "now" is then not known
	// (Now is 0, Rising false).
	NowKnown bool `json:"now_known"`
	Rising   bool `json:"rising"`
	// Day and Hours are the last 24 hours and the 15 days of the step, as the sheet draws them.
	Day   *streamsGrid `json:"day"`
	Hours *streamsGrid `json:"hours"`
}

// streamsGrid is a curve on a grid that ends with the slot of the pass: cell i starts at From + i*Step and holds the
// largest value recorded in it, null when none was. Lag is in messages, Behind (the age) in seconds.
type streamsGrid struct {
	From   int64    `json:"from"` // ms
	Step   int64    `json:"step"` // s
	Lag    []*int64 `json:"lag"`
	Behind []*int64 `json:"behind"`
}

// streamsGridShape is the step (s) and the number of cells of a grid.
type streamsGridShape struct {
	step  int64
	cells int
}

var (
	streamsSheetDay   = streamsGridShape{300, 288}  // 24 h
	streamsSheetHours = streamsGridShape{3600, 360} // 15 days
	streamsListDay    = streamsGridShape{900, 96}   // 24 h
	streamsListHours  = streamsGridShape{14400, 90} // 15 days
)

// streamsGridOf lays two columns, whose slot 0 is at start, on a grid that ends with the cell of the date at (s).
func streamsGridOf(lag, behind []int64, start, at int64, shape streamsGridShape) *streamsGrid {
	from := (at/shape.step+1)*shape.step - int64(shape.cells)*shape.step
	cells := func(col []int64) []*int64 {
		out := make([]*int64, shape.cells)
		for j, v := range col {
			t := start + int64(j)*streamsSlot
			if v == series.Missing || t < from {
				continue
			}
			if i := int((t - from) / shape.step); i < shape.cells && (out[i] == nil || v > *out[i]) {
				w := v // a copy by cell kept: taking the address of v would allocate at every slot
				out[i] = &w
			}
		}
		return out
	}
	return &streamsGrid{From: from * 1000, Step: shape.step, Lag: cells(lag), Behind: cells(behind)}
}

// streamsAppColumns sums the steps that have a lag into the columns of the application: a slot where one of them has
// none is left out, age included; the age is the worst of those steps.
func streamsAppColumns(lags, ages [][]int64) (lag, behind []int64) {
	lag, behind = streamsMissing(), streamsMissing()
	var known []int
	for i, col := range lags {
		if streamsAny(col) {
			known = append(known, i)
			streamsRaise(behind, ages[i])
		}
	}
	for j := 0; len(known) > 0 && j < streamsSlots; j++ {
		sum := int64(0)
		for _, i := range known {
			if lags[i][j] == series.Missing {
				sum, behind[j] = series.Missing, series.Missing
				break
			}
			sum += lags[i][j]
		}
		lag[j] = sum
	}
	return lag, behind
}

// streamsGrids are the curves of an application: those of its sheet and those of its line in the list.
type streamsGrids struct{ Day, Hours, ListDay, ListHours *streamsGrid }

// streamsGridsOf lays the curves of an application at the date of the pass (ms), and those of its steps in subs.
func streamsGridsOf(app *streams.Application, s *streamsSeries, now int64, subs []streamsSubLag) streamsGrids {
	at := now / 1000
	start := (at/streamsSlot - int64(streamsSlots) + 1) * streamsSlot
	if s != nil {
		start = s.start
	}
	lags, ages := streamsSubLagSums(app, s.of(app.Name)), streamsSubAges(app, s.of(app.Name))
	for i := range subs {
		subs[i].Day = streamsGridOf(lags[i], ages[i], start, at, streamsSheetDay)
		subs[i].Hours = streamsGridOf(lags[i], ages[i], start, at, streamsSheetHours)
	}
	lag, behind := streamsAppColumns(lags, ages)
	return streamsGrids{
		Day:       streamsGridOf(lag, behind, start, at, streamsSheetDay),
		Hours:     streamsGridOf(lag, behind, start, at, streamsSheetHours),
		ListDay:   streamsGridOf(lag, behind, start, at, streamsListDay),
		ListHours: streamsGridOf(lag, behind, start, at, streamsListHours),
	}
}

// streamsLagStaleMs is the age of the last point beyond which the lag is no longer "now": two steps of the collection.
const streamsLagStaleMs = 2 * int64(collector.StepAgg) * 1000

// streamsLagsAged says nothing of the present for a step whose last reading is older than two steps at the date of the
// reading (ms): a lag that is not read any more is neither the lag now nor a lag that rises.
func streamsLagsAged(subs []streamsSubLag, now int64) {
	for i := range subs {
		s := &subs[i]
		s.NowKnown = s.lastAt > 0 && now-s.lastAt <= streamsLagStaleMs
		if !s.NowKnown {
			s.Now, s.Rising = 0, false
		}
	}
}

// streamsRising is the rule of the rising lag.
func streamsRising(first, now int64) bool { return now >= streamsLagWarn && now >= 2*first }

// streamsSubTopics are the topics a sub-topology reads: its repartition, or the sources for the first.
func streamsSubTopics(app *streams.Application, i int) []string {
	if r := app.Subtopologies[i].Reads; r != "" {
		return []string{r}
	}
	var topics []string
	if i == 0 {
		for _, s := range app.Sources {
			topics = append(topics, s.Topic)
		}
	}
	return topics
}

// streamsSubLagsFrom says the lag of each sub-topology of an application from the lags of the topics it reads. A date
// where one of the topics read has no lag is left out (a sum with a hole is not the lag); First and Now are the last
// values of the first and of the last hour read.
func streamsSubLagsFrom(app *streams.Application, s *streamsSeries) []streamsSubLag {
	out := make([]streamsSubLag, len(app.Subtopologies))
	sums := streamsSubLagSums(app, s.of(app.Name))
	for i, sub := range app.Subtopologies {
		out[i].Index = sub.Index
		hours, hour := 0, int64(0)
		for j, v := range sums[i] {
			if v == series.Missing {
				continue
			}
			at := (s.start + int64(j)*streamsSlot) * 1000
			if h := at / streamsLagStepMs; hours == 0 || h != hour {
				hours, hour = hours+1, h
			}
			if hours == 1 {
				out[i].First = v
			}
			out[i].Now, out[i].lastAt = v, at
		}
		out[i].Known = hours > 0
		out[i].Rising = hours >= 2 && streamsRising(out[i].First, out[i].Now)
	}
	return out
}

// streamsSubLagSums is, for each sub-topology, the column of its lag: the sum of the topics it reads, a slot where one
// of them is missing left out. nil for a sub-topology that reads no topic.
func streamsSubLagSums(app *streams.Application, cols map[string]*streamsColumn) [][]int64 {
	out := make([][]int64, len(app.Subtopologies))
	for i := range app.Subtopologies {
		topics := streamsSubTopics(app, i)
		if len(topics) == 0 {
			continue
		}
		sum := make([]int64, streamsSlots)
		for _, t := range topics {
			col := cols[t]
			if col == nil || col.lag == nil {
				sum = streamsMissing()
				break
			}
			for j, v := range col.lag {
				if v == series.Missing || sum[j] == series.Missing {
					sum[j] = series.Missing
				} else {
					sum[j] += v
				}
			}
		}
		out[i] = sum
	}
	return out
}

// streamsSubAges is, for each sub-topology, the column of its age: the largest of the topics it reads that have one.
// nil for a sub-topology that reads no topic.
func streamsSubAges(app *streams.Application, cols map[string]*streamsColumn) [][]int64 {
	out := make([][]int64, len(app.Subtopologies))
	for i := range app.Subtopologies {
		topics := streamsSubTopics(app, i)
		if len(topics) == 0 {
			continue
		}
		worst := streamsMissing()
		for _, t := range topics {
			if col := cols[t]; col != nil && col.behind != nil {
				streamsRaise(worst, col.behind)
			}
		}
		out[i] = worst
	}
	return out
}

// streamsRaise keeps in dst the largest of both columns slot by slot (series.Missing is below every value).
func streamsRaise(dst, col []int64) {
	for j, v := range col {
		if v != series.Missing && (dst[j] == series.Missing || v > dst[j]) {
			dst[j] = v
		}
	}
}

// streamsLagsRead reads the lags of the groups of all the applications in one walk of the blocks, from a date (s).
func streamsLagsRead(each func(f func(key string, b series.Block)), apps []streams.Application, from int64) *streamsSeries {
	names := streamsAppNames(apps)
	out := &streamsSeries{start: from, apps: map[string]map[string]*streamsColumn{}}
	each(func(k string, b series.Block) { out.add(names, k, b, false) })
	return out
}

func streamsAppNames(apps []streams.Application) map[string]bool {
	names := map[string]bool{}
	for i := range apps {
		names[apps[i].Name] = true
	}
	return names
}

// streamsLagsAll reads the lags and the ages of all the applications once for the pass, block by block. nil when the
// lags cannot be read; without the ages when those alone cannot. Nothing is asked of the cluster.
func (c *Cluster) streamsLagsAll(ctx context.Context, apps []streams.Application, now int64) *streamsSeries {
	if c.coll == nil {
		return nil
	}
	keys := streamsLagKeys(apps)
	if len(keys) == 0 {
		return nil
	}
	to := now / 1000
	// The first slot of the grid, so that the slot of to is the last one.
	from := (to/streamsSlot - int64(streamsSlots) + 1) * streamsSlot
	var err error
	out := streamsLagsRead(func(f func(string, series.Block)) {
		err = c.coll.FoldSeries(ctx, collector.KindGroupLag, keys, collector.StepAgg, from, to, f)
	}, apps, from)
	if err != nil {
		return nil
	}
	names := streamsAppNames(apps)
	if err := c.coll.FoldSeries(ctx, collector.KindGroupPairBehind, keys, collector.StepAgg, from, to, func(k string, b series.Block) {
		out.add(names, k, b, true)
	}); err != nil {
		for _, m := range out.apps {
			for _, col := range m {
				col.behind = nil
			}
		}
	}
	return out
}

// streamsLagKeys are the keys "application|topic" of the lags the sub-topologies of the applications read: the series
// asked for, no more.
func streamsLagKeys(apps []streams.Application) []string {
	var keys []string
	seen := map[string]bool{}
	for i := range apps {
		app := &apps[i]
		for j := range app.Subtopologies {
			for _, t := range streamsSubTopics(app, j) {
				if k := app.Name + "|" + t; !seen[k] {
					seen[k] = true
					keys = append(keys, k)
				}
			}
		}
	}
	return keys
}

// streamsLagsOf says the lags of the group of an application over the 15 days, by topic, from what the pass read; what
// is not read leaves the curves unknown.
func (c *Cluster) streamsLagsOf(app *streams.Application, all *streamsSeries, now int64) ([]streamsSubLag, streamsGrids) {
	subs := streamsSubLagsFrom(app, all)
	streamsLagsAged(subs, now)
	return subs, streamsGridsOf(app, all, now, subs)
}
