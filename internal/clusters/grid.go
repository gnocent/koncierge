package clusters

import (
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
// speeds of a counter, the peak of the values otherwise (the lowest for the kinds of lowKinds), nil where a column has none. Points before from
// (the one a speed rests on) and from to on give no cell.
func gridCells(points []CurvePoint, from, to int64, cols int, counter, low bool) []*float64 {
	sum, n := make([]float64, cols), make([]int, cols)
	for _, p := range points {
		i := int((p.T - from) * int64(cols) / (to - from))
		if p.T < from || i >= cols {
			continue
		}
		if counter {
			sum[i] += p.V
		} else if n[i] == 0 || (low && p.V < sum[i]) || (!low && p.V > sum[i]) {
			sum[i] = p.V
		}
		n[i]++
	}
	cells := make([]*float64, cols)
	for i := range cells {
		if n[i] == 0 {
			continue
		}
		if counter {
			sum[i] /= float64(n[i])
		}
		cells[i] = &sum[i]
	}
	return cells
}

// grid answers one kind of series for many keys at once, cut into the same columns: the cells of a heatmap or
// of a row of micro-curves. The keys are those of the partitions of a topic (topic=) or named (key=, repeated).
func (h *handlers) grid(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	kind, topic, keys, by := q.Get("kind"), q.Get("topic"), q["key"], q.Get("by")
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
	blocks, err := c.coll.SeriesOf(r.Context(), kind, keys, step, read, to)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	end := frozenEnd(to, int64(step), past, h.reg.clk.Now())
	scale := curveScale(kind)
	rows := make([]GridRow, len(keys))
	dates := map[[2]int64]*relTimes{}
	for i, key := range keys {
		var pts []series.Point
		if b, ok := blocks[key]; ok {
			pts = b.Points(read, end)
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
		// As in curve, the slice in progress of a counter of 5 min is read as the speed of the time it has lasted.
		var open *CurvePoint
		if counter && step == collector.StepAgg && !past && len(pts) >= 2 && pts[len(pts)-1].T+int64(step) > h.reg.clk.Now().Unix() {
			prev, last := pts[len(pts)-2], pts[len(pts)-1]
			// The dates of the captures are those of the two slices, the same for every key: read once, kept for the others.
			slots := [2]int64{prev.T, last.T}
			times, known := dates[slots]
			if !known {
				if times, err = c.readTimes(r.Context(), slots[:]); err != nil {
					h.s.Fail(w, r, err)
					return
				}
				dates[slots] = times
			}
			open = openSpeed(prev, last, times)
			pts = pts[:len(pts)-1]
		}
		points := curveOf(pts, counter, lowKinds[kind], len(pts))
		if open != nil {
			points = append(points, *open)
		}
		if scale != 1 {
			for j := range points {
				points[j].V /= scale
			}
		}
		rows[i] = GridRow{Key: key, Cells: gridCells(points, from, to, cols, counter, lowKinds[kind])}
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
