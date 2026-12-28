package clusters

import (
	"context"
	"net/http"
	"slices"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/source"
)

// gridMaxKeys and gridMaxCols bound a grid: the keys that key= may name, the columns it may cut the window into.
const (
	gridMaxKeys = 200
	gridMaxCols = 1000
)

// gridTopicKinds are the kinds whose series are kept per partition, which topic= may name.
var gridTopicKinds = map[string]bool{collector.KindEnd: true, collector.KindPartBytes: true, collector.KindPartReaders: true}

// GridRow is one series cut into the columns of a grid: null where a column has no measure.
type GridRow struct {
	Key   string     `json:"key"`
	Cells []*float64 `json:"cells"`
	// Now is the last measure of the series (presentPoint), in the unit of the cells; null when there is none, and for a growth.
	Now *float64 `json:"now"`
	// Partial lists the columns of a byte rate that leave out messages of unknown size; NowPartial says it of Now.
	Partial    []int `json:"partial,omitempty"`
	NowPartial bool  `json:"now_partial,omitempty"`
	// Hot is the last stretch of the window over 85 % of the processor or the memory of a machine, read on its series of a minute
	// (of five minutes beyond retention.coarse); host_metric only.
	Hot *HotSpan `json:"hot,omitempty"`
}

// presentPoint is the value of the last point of a series in ]to-15 min, to] (seconds): what a row says of "now", the rule of
// latestOf. points are in time order; nil when the last one is older, a column of the grid being no measure of the present.
func presentPoint(points []CurvePoint, to int64) *float64 {
	v, _ := presentRate(points, nil, to)
	return v
}

// presentRate is presentPoint, saying also that messages of unknown size are left out of it or of a later slice (left).
func presentRate(points []CurvePoint, left []int64, to int64) (value *float64, partial bool) {
	return presentRateWithin(points, left, to, 3*speedWindow)
}

// presentRateWithin is presentRate where the last point may be within secs of the date.
func presentRateWithin(points []CurvePoint, left []int64, to, secs int64) (value *float64, partial bool) {
	for i := len(points) - 1; i >= 0; i-- {
		if p := points[i]; p.T <= to {
			if p.T <= to-secs {
				return nil, false
			}
			return &p.V, slices.ContainsFunc(left, func(t int64) bool { return t >= p.T && t <= to })
		}
	}
	return nil, false
}

// partialCols are the columns of cells that hold a value and leave out messages of unknown size, in the slices left.
func partialCols(left []int64, cells []*float64, from, to int64) []int {
	var out []int
	for _, t := range left {
		if t < from {
			continue
		}
		i := int((t - from) * int64(len(cells)) / (to - from))
		if i < len(cells) && cells[i] != nil && (len(out) == 0 || out[len(out)-1] != i) {
			out = append(out, i)
		}
	}
	return out
}

// gridStep is the step at which a kind of series is read over a window that starts at from (seconds).
func (h *handlers) gridStep(c *Cluster, kind string, from int64) int32 {
	switch kind {
	case collector.KindEnd:
		return h.partitionStep(c, from)
	case collector.KindBrokerMetric, collector.KindHostMetric:
		return h.metricStep(c, from)
	case collector.KindGroupCommits:
		return h.commitsStep(c, from)
	case collector.KindPartBytes:
		return collector.StepHour
	}
	return collector.StepAgg
}

// gridCells spreads the points of a series over cols equal columns of [from, to] (seconds): the mean of the
// speeds of a counter and the values of a mean (foldMean), the lowest or the peak of the values otherwise, nil where a column
// has none. Points before from (the one a speed rests on) and from to on give no cell.
func gridCells(points []CurvePoint, from, to int64, cols int, f fold) []*float64 {
	return gridCellsOver(points, nil, from, to, cols, f)
}

// addSpeed counts in column i a speed that covers secs seconds: the column is messages over seconds, so that a slice
// that has just begun does not weigh as much as a whole one.
func addSpeed(sum []float64, seconds []int64, i int, v float64, secs int64) {
	sum[i] += v * float64(secs)
	seconds[i] += secs
}

// gridCellsOver is gridCells where covers says how long the value dated t covers (0: a hole, which counts for
// nothing); nil, they all weigh the same. It is the one place where a column of a mean or of a speed is made: the mean
// weighs by time, never by the number of points.
func gridCellsOver(points []CurvePoint, covers func(t int64) int64, from, to int64, cols int, f fold) []*float64 {
	mean := f == foldMean || f == foldRate
	low := f == foldLow
	sum, n := make([]float64, cols), make([]int64, cols)
	for _, p := range points {
		i := int((p.T - from) * int64(cols) / (to - from))
		if p.T < from || i >= cols {
			continue
		}
		if mean {
			secs := int64(1)
			if covers != nil {
				secs = covers(p.T)
			}
			if secs > 0 {
				addSpeed(sum, n, i, p.V, secs)
			}
			continue
		}
		if n[i] == 0 || (low && p.V < sum[i]) || (!low && p.V > sum[i]) {
			sum[i] = p.V
		}
		n[i]++
	}
	cells := make([]*float64, cols)
	for i := range cells {
		if n[i] == 0 {
			continue
		}
		if mean {
			sum[i] /= float64(n[i])
		}
		cells[i] = &sum[i]
	}
	return cells
}

// curveCutter gives what turns the points read of a series of a kind into the curve that a grid cuts, one series after the
// other: as in curve, the slice in progress of a counter of 5 min is read as the speed of the time it has lasted.
func (h *handlers) curveCutter(ctx context.Context, c *Cluster, kind string, step int32, past bool) func(string, []series.Point) ([]CurvePoint, func(int64) int64, error) {
	return c.curveCutter(ctx, kind, step, past, h.reg.clk.Now().Unix())
}

// curveCutter is the handlers' one, for a present given: what the fleet reads of the counters of its clusters has no handler.
func (c *Cluster) curveCutter(ctx context.Context, kind string, step int32, past bool, now int64) func(string, []series.Point) ([]CurvePoint, func(int64) int64, error) {
	counter, scale := curveKinds[kind], curveScale(kind)
	// The dates of the captures are those of the two slices, the same for every key: read once, kept for the others.
	dates := map[[2]int64]*relTimes{}
	return func(key string, pts []series.Point) ([]CurvePoint, func(int64) int64, error) {
		var open *CurvePoint
		var lasted int64 // the time the open slice has lasted
		if counter && step == collector.StepAgg && !past && len(pts) >= 2 && pts[len(pts)-1].T+int64(step) > now {
			prev, last := pts[len(pts)-2], pts[len(pts)-1]
			slots := [2]int64{prev.T, last.T}
			times, known := dates[slots]
			if !known {
				var err error
				if times, err = c.readTimes(ctx, slots[:]); err != nil {
					return nil, nil, err
				}
				dates[slots] = times
			}
			if open = openSpeed(prev, last, times); open != nil {
				lasted = times.at[1] - times.at[0]
			}
			pts = pts[:len(pts)-1]
		}
		points := curveOf(pts, foldOf(kind, key), int64(step), len(pts))
		if open != nil {
			points = append(points, *open)
		}
		if scale != 1 {
			for j := range points {
				points[j].V /= scale
			}
		}
		speed := speedCovers(pts, int64(step))
		return points, func(t int64) int64 {
			if open != nil && t == open.T {
				return lasted
			}
			if !counter {
				return 1
			}
			return speed(t)
		}, nil
	}
}

// minuteValues are the values of a series of a minute up to the date (seconds), in the unit of the cells.
func minuteValues(b series.Block, to int64, scale float64) []CurvePoint {
	values := curveValues(b.Points(to-4*speedWindow, to+1), false)
	for i := range values {
		values[i].V /= scale
	}
	return values
}

// grid answers one kind of series for many keys at once, cut into the same columns: the cells of a heatmap or
// of a row of micro-curves. The keys are those of the partitions of a topic (topic=) or named (key=, repeated).
func (h *handlers) grid(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	kind, topic, keys, by, per := q.Get("kind"), q.Get("topic"), q["key"], q.Get("by"), q.Get("per")
	counter, known := curveKinds[kind]
	switch {
	case !known:
		h.s.Fail(w, r, api.BadRequest("a known kind of series is required"))
		return
	case (topic == "") == (len(keys) == 0):
		h.s.Fail(w, r, api.BadRequest("one of topic and key is required"))
		return
	case len(keys) > gridMaxKeys:
		h.s.Fail(w, r, api.BadRequest("at most 200 keys can be read at once"))
		return
	case slices.Contains(keys, ""):
		h.s.Fail(w, r, api.BadRequest("a key is empty"))
		return
	case topic != "" && !gridTopicKinds[kind]:
		h.s.Fail(w, r, api.BadRequest("the series of this kind are not kept per partition: name their keys"))
		return
	case by != "" && by != "growth":
		h.s.Fail(w, r, api.BadRequest("by must be growth"))
		return
	case by == "growth" && kind != collector.KindBrokerDisk:
		h.s.Fail(w, r, api.BadRequest("the growth is told of broker_disk only"))
		return
	case per != "" && (per != "replica" || kind != collector.KindPartBytes):
		h.s.Fail(w, r, api.BadRequest("per must be replica, with kind part_bytes only"))
		return
	case q.Get("cols") == "":
		h.s.Fail(w, r, api.BadRequest("cols is required"))
		return
	}
	cols, err := api.IntParam(r, "cols", 0, 1, gridMaxCols)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	fromMs, toMs, ok := h.window(w, r, 24*3600*1000)
	if !ok {
		return
	}
	from, to := fromMs/1000, toMs/1000
	if to <= from {
		h.s.Fail(w, r, api.BadRequest("the window must last a second at least"))
		return
	}
	past := q.Get("at") != ""
	date, err := h.s.TimeParam(r, "at")
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// The map asks for whole columns, the last one still going on: now is the present, or the date, not the end of that column.
	present := min(to, date.Unix())
	if kind == KindBrokerRate {
		v, ok := h.resolve(w, r, c)
		if !ok {
			return
		}
		h.brokerRateGrid(w, r, c, keys, from, to, cols, past, present, silentOf(v))
		return
	}
	if topic != "" {
		v, ok := h.resolve(w, r, c)
		if !ok {
			return
		}
		tp := v.Topology.Topic(topic)
		if tp == nil {
			h.s.Fail(w, r, api.NotFound("unknown topic"))
			return
		}
		keys = make([]string, len(tp.Partitions))
		for i, p := range tp.Partitions {
			keys[i] = source.PartitionKey(tp.Name, p.ID)
		}
	}
	step := h.gridStep(c, kind, from)
	// A speed rests on the point before it: the first column is read from one step earlier.
	read := from
	if counter {
		read -= int64(step)
	}
	if heldKinds[kind] {
		read -= heldFor
	}
	if by == "growth" {
		// A growth rests on the last value before the column: the first column is read from one step earlier.
		read -= int64(step)
	}
	wanted := keys
	if kind == collector.KindBrokerEst {
		for _, key := range keys {
			if unsized := collector.UnsizedKey(key); unsized != "" {
				wanted = append(slices.Clip(wanted), unsized)
			}
		}
	}
	blocks, err := c.coll.SeriesOf(r.Context(), kind, wanted, step, read, to)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	var count func(string, int64) (int, bool)
	if per != "" {
		v, ok := h.resolve(w, r, c)
		if !ok {
			return
		}
		if count, err = c.replicaCounts(r.Context(), v.Topology, keys, (read-int64(step))*1000, v.At); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	end := frozenEnd(to, int64(step), past, h.reg.clk.Now())
	curve := h.curveCutter(r.Context(), c, kind, step, past)
	// Where a window reaches the present, "now" of a delay is its last measure, not the highest of the open slice.
	var behindNow map[string]int64
	if !past && present > h.reg.clk.Now().Unix()-int64(collector.StepAgg) {
		behindNow = c.coll.BehindNow(kind, keys)
	}
	// The "now" of an agent in the present is read on its series of a minute, whatever the window is cut from.
	agent := kind == collector.KindBrokerMetric || kind == collector.KindHostMetric
	var minute map[string]series.Block
	if agent && !past && step != collector.StepCoarse {
		if minute, err = c.coll.SeriesOf(r.Context(), kind, keys, collector.StepCoarse, present-4*speedWindow, present+1); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	rows := make([]GridRow, len(keys))
	for i, key := range keys {
		var pts []series.Point
		if b, ok := blocks[key]; ok {
			pts = b.Points(read, end)
			if count != nil {
				pts = perReplica(pts, key, count)
			}
			if heldKinds[kind] {
				// The points of the slice in progress are cut at end, what stands for what follows goes on to the 5 min that are done.
				pts = hold(pts, from, frozenEnd(to, int64(collector.StepAgg), past, h.reg.clk.Now()), holdTime(int64(step), to, end))
			}
		}
		if by == "growth" {
			cells, has := growthCells(pts, from, to, cols)
			rows[i] = GridRow{Key: key, Cells: growthOut(cells, has)}
			continue
		}
		points, covers, err := curve(key, pts)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		var left []int64
		if unsized := collector.UnsizedKey(key); kind == collector.KindBrokerEst && unsized != "" {
			if b, ok := blocks[unsized]; ok {
				points, left = splitUnsized(points, slicesThatRose(b.Points(read, end)))
			}
		}
		cells := gridCellsOver(points, covers, from, to, cols, foldOf(kind, key))
		within, nowPoints := int64(3*speedWindow), points
		if agent {
			// An agent that says nothing for two minutes is not saying the present.
			within = presentAgentWithin(int64(step))
			if minute != nil {
				nowPoints, within = minuteValues(minute[key], present, curveScale(kind)), presentSecs
			}
		}
		now, nowPartial := presentRateWithin(nowPoints, left, present, within)
		if v, ok := behindNow[key]; ok && now != nil {
			last := float64(v)
			now = &last
		}
		rows[i] = GridRow{Key: key, Cells: cells, Now: now, Partial: partialCols(left, cells, from, to), NowPartial: nowPartial}
		if kind == collector.KindHostMetric && hotKey(key) {
			rows[i].Hot = hotSpanOf(points, int64(step), from, to, present)
		}
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Kind  string    `json:"kind"`
		By    string    `json:"by,omitempty"`
		From  int64     `json:"from"`
		Step  float64   `json:"step"`
		Cols  int       `json:"cols"`
		Speed bool      `json:"speed"`
		Rows  []GridRow `json:"rows"`
	}{kind, by, from, float64(to-from) / float64(cols), cols, counter, rows})
}
