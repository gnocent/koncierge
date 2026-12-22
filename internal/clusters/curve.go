package clusters

import (
	"context"
	"net/http"
	"slices"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/series"
)

// curveKinds are the series a curve may read, every one kept at 5 min over
// the whole retention but the end of a partition (see partitionStep), the
// metrics of the agents (metricStep) and the commits of a group (commitsStep).
// A counter is drawn as its speed.
var curveKinds = map[string]bool{
	collector.KindTopicEnd: true, collector.KindGroupCommit: true, collector.KindEnd: true,
	collector.KindTopicBytes: false, collector.KindGroupLag: false, collector.KindGroupTotal: false, collector.KindGroupBehind: false, collector.KindGroupPairBehind: false,
	collector.KindBrokerReplicas: false, collector.KindBrokerLeaders: false, collector.KindBrokerOutOfISR: false, collector.KindBrokerDisk: false,
	// The share of the fullest disk of a broker, in thousandths like the metrics, at 5 min.
	collector.KindBrokerDiskRatio: false,
	// The metrics of the agents are kept as the values they have (a rate is already a
	// rate), in thousandths.
	collector.KindBrokerMetric: false, collector.KindHostMetric: false,
	// The commits a group makes in a slice of 30 s, as the stream of __consumer_offsets read them, in
	// thousandths too: a count at 30 s within retention.coarse, the mean of five minutes beyond.
	collector.KindGroupCommits: false,
	// The v28 series: the size and the readers of a partition (held: see heldKinds), the size of a group in
	// partitions, and the counters of a broker estimated from the partitions it leads.
	collector.KindPartBytes: false, collector.KindPartReaders: false, collector.KindGroupParts: false, collector.KindBrokerEst: true, collector.KindTopicEst: true,
}

// heldKinds are the kinds that are not written at each slice of their step: a size once an hour, a count of readers
// when it changes and once an hour in any case. A measure holds for what follows it until the next one, up to
// the time it is given to hold: a curve or a cell of a grid reads it at every slice of 5 min.
var heldKinds = map[string]bool{collector.KindPartBytes: true, collector.KindPartReaders: true}

// lowKinds are the kinds that keep the lowest value of a slice or of a column and not the peak: the readers of a
// partition, where a rebalance that lasts less than the slice is a trough, which a peak would hide.
var lowKinds = map[string]bool{collector.KindPartReaders: true}

// heldFor is how long a measure of a held kind stands for what follows it: the hour of the recall, and a slice.
const heldFor = int64(collector.StepHour) + int64(collector.StepAgg)

// holdTime is how long a measure stands for what follows it in a reading cut at end (the date to read up to, and a
// point of the slice in progress of the kind itself is not read: a measure of the slice that the cut leaves out
// stands as long as it was to).
func holdTime(step int64, to, end int64) int64 {
	if end < to+1 {
		return heldFor + step
	}
	return heldFor
}

// hold gives a point to each slice of 5 min that a measure of a held kind stands for, up to the date end (excluded) and
// for ttl seconds after it at most, and drops those before from (the measure the window rests on is read earlier). A
// measure that is not one (below 0: the readers were not known) stands for nothing and ends the one before it.
func hold(points []series.Point, from, end, ttl int64) []series.Point {
	step := int64(collector.StepAgg)
	out := make([]series.Point, 0, len(points))
	for i, p := range points {
		if p.V < 0 {
			continue
		}
		limit := min(p.T+ttl, end)
		if i+1 < len(points) {
			limit = min(limit, points[i+1].T)
		}
		for t := p.T; t < limit || t == p.T; t += step {
			if t >= from && t < end {
				out = append(out, series.Point{T: t, V: p.V})
			}
		}
	}
	return out
}

// curveScale is the factor between the integers of a kind of series and the values it
// shows, for the kinds that keep thousandths.
func curveScale(kind string) float64 {
	switch kind {
	case collector.KindBrokerMetric, collector.KindHostMetric, collector.KindBrokerDiskRatio, collector.KindGroupCommits:
		return collector.MetricScale
	}
	return 1
}

// commitsStep is the step at which the commits of a group are read over a window that starts at
// from (seconds): a point per slice of 30 s within the retention of the coarse series, the mean of
// five minutes beyond.
func (h *handlers) commitsStep(c *Cluster, from int64) int32 {
	if from >= h.reg.clk.Now().Add(-c.Cfg.Retention.Coarse).Unix() {
		return collector.StepCommits
	}
	return collector.StepAgg
}

// metricStep is the step at which the metrics of the agents are read over a window that
// starts at from (seconds): a minute within the retention of the coarse series, five
// minutes beyond.
func (h *handlers) metricStep(c *Cluster, from int64) int32 {
	if from >= h.reg.clk.Now().Add(-c.Cfg.Retention.Coarse).Unix() {
		return collector.StepCoarse
	}
	return collector.StepAgg
}

// partitionStep is the finest step at which the ends of a partition are kept
// over a window starting at from (seconds): every sample within the fine
// retention, one a minute beyond.
func (h *handlers) partitionStep(c *Cluster, from int64) int32 {
	if from >= h.reg.clk.Now().Add(-c.Cfg.Retention.Fine).Unix() {
		return collector.StepFine
	}
	return collector.StepCoarse
}

// frozenEnd is the end (seconds, excluded) of the points to read of a series of step seconds up to
// the date to (seconds). A date that is past reads what was known at it: the slot of a slice that
// is not finished holds the last measure taken in it, after the date perhaps, and moves at every
// cycle, so that only the slices finished before the one of the date are read, as the aggregates
// at a date do. The latest reading (not past), and a date whose slice is finished, read up to it.
func frozenEnd(to, step int64, past bool, now time.Time) int64 {
	if start := series.SpanStart(to, step); past && start+step > now.Unix() {
		return min(to+1, start)
	}
	return to + 1
}

// curveWidth bounds the points of a curve.
const curveWidth = 300

// CurvePoint is one point of a curve, at Unix second T.
type CurvePoint struct {
	T int64   `json:"t"`
	V float64 `json:"v"`
}

// curve turns the points of a series into at most width points: the speed of a
// counter, averaged by slice, or the peak of a value, which a mean would hide.
// A counter that goes back was reset or partly read: the slice has no speed,
// which is not a speed of zero.
func curve(points []series.Point, counter bool, width int) []CurvePoint {
	return curveOf(points, counter, false, width)
}

// curveValues are the values of a curve before it is cut to a width: the speeds of a
// counter (none where it went back), or the values of a gauge.
func curveValues(points []series.Point, counter bool) []CurvePoint {
	values := make([]CurvePoint, 0, len(points))
	if counter {
		for i := 1; i < len(points); i++ {
			a, b := points[i-1], points[i]
			if b.T > a.T && b.V >= a.V {
				values = append(values, CurvePoint{b.T, float64(b.V-a.V) / float64(b.T-a.T)})
			}
		}
	} else {
		for _, p := range points {
			values = append(values, CurvePoint{p.T, float64(p.V)})
		}
	}
	return values
}

// curveOf is curve, keeping the lowest value of a slice instead of the peak when low says so.
func curveOf(points []series.Point, counter, low bool, width int) []CurvePoint {
	values := curveValues(points, counter)
	if len(values) <= width {
		return values
	}
	span := values[len(values)-1].T - values[0].T + 1
	out := make([]CurvePoint, 0, width)
	cur, sum, n := 0, 0.0, 0
	flush := func(i int) {
		if n > 0 {
			if counter {
				out = append(out, CurvePoint{values[i].T, sum / float64(n)})
			} else {
				out = append(out, CurvePoint{values[i].T, sum})
			}
		}
		sum, n = 0, 0
	}
	for i, v := range values {
		if slot := int((v.T - values[0].T) * int64(width) / span); slot != cur {
			flush(i - 1)
			cur = slot
		}
		if counter {
			sum += v.V
		} else if low && n > 0 {
			sum = min(sum, v.V)
		} else if low {
			sum = v.V
		} else {
			sum = max(sum, v.V)
		}
		n++
	}
	flush(len(values) - 1)
	return out
}

// curveSeries is the curve of one series over [from, to] (seconds), as the route gives it: past is true for a date
// that is past (the route's at), which reads what was known at it. It reads the collection only.
func (h *handlers) curveSeries(ctx context.Context, c *Cluster, kind, key string, from, to int64, past bool) ([]CurvePoint, error) {
	points, _, err := h.curveRaw(ctx, c, kind, key, from, to, past)
	return points, err
}

// curveRaw is curveSeries with the points of the series it rests on (held, cut at the date, the slice in progress
// of a counter taken out), which the spread of the route reads.
func (h *handlers) curveRaw(ctx context.Context, c *Cluster, kind, key string, from, to int64, past bool) ([]CurvePoint, []series.Point, error) {
	counter := curveKinds[kind]
	step := h.gridStep(c, kind, from)
	read := from
	if heldKinds[kind] {
		read -= heldFor
	}
	b, err := c.coll.Series(ctx, kind, key, step, read, to)
	if err != nil {
		return nil, nil, err
	}
	pts := h.framePoints(b, kind, step, from, to, past)
	// The slice in progress of a series of 5 min holds the last measure taken in it, a few cycles perhaps: its
	// speed is that of the time it has lasted, which the dates of the captures give.
	var open *CurvePoint
	if counter && step == collector.StepAgg && !past && len(pts) >= 2 && pts[len(pts)-1].T+int64(step) > h.reg.clk.Now().Unix() {
		if open, err = c.openSliceSpeed(ctx, pts[len(pts)-2], pts[len(pts)-1]); err != nil {
			return nil, nil, err
		}
		pts = pts[:len(pts)-1]
	}
	points := curveOf(pts, counter, lowKinds[kind], curveWidth)
	if open != nil {
		points = append(points, *open)
	}
	if scale := curveScale(kind); scale != 1 {
		for i := range points {
			points[i].V /= scale
		}
	}
	return points, pts, nil
}

// framePoints are the points of a block of a kind read at step for the window [from, to] (seconds), cut at the date
// (frozenEnd) and held for the kinds that are.
func (h *handlers) framePoints(b series.Block, kind string, step int32, from, to int64, past bool) []series.Point {
	read := from
	if heldKinds[kind] {
		read -= heldFor
	}
	end := frozenEnd(to, int64(step), past, h.reg.clk.Now())
	pts := b.Points(read, end)
	if heldKinds[kind] {
		// The points of the slice in progress are cut at end, what stands for what follows goes on to the 5 min that are done.
		holdEnd := frozenEnd(to, int64(collector.StepAgg), past, h.reg.clk.Now())
		pts = hold(pts, from, holdEnd, holdTime(int64(step), to, end))
	}
	return pts
}

// curve answers one curve of a broker, a topic or a group.
func (h *handlers) curve(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	kind, key := q.Get("kind"), q.Get("key")
	counter, known := curveKinds[kind]
	if !known || key == "" {
		h.s.Fail(w, r, api.BadRequest("a kind of curve and a key are required"))
		return
	}
	spread := q.Get("spread") == "1"
	if spread && kind != collector.KindBrokerMetric && kind != collector.KindHostMetric {
		h.s.Fail(w, r, api.BadRequest("spread is for the metrics of the brokers and of the hosts (broker_metric, host_metric)"))
		return
	}
	from, to, ok := h.window(w, r, 24*3600*1000)
	if !ok {
		return
	}
	points, pts, err := h.curveRaw(r.Context(), c, kind, key, from/1000, to/1000, q.Get("at") != "")
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	out := struct {
		Speed  bool         `json:"speed"`
		Points []CurvePoint `json:"points"`
		Spread []SpreadCol  `json:"spread,omitempty"`
	}{Speed: counter, Points: points}
	if spread {
		scale := curveScale(kind)
		out.Spread = spreadOf(curveValues(pts, counter), from/1000, to/1000, spreadCols, scale)
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// spreadCols is the number of columns of the band of a curve, spreadMin the measures a
// column needs to have one.
const (
	spreadCols = 96
	spreadMin  = 3
)

// SpreadCol is the band of one column of the window: the lowest, the median and the highest
// of the measures that fall in it, at the start T of the column.
type SpreadCol struct {
	T   int64   `json:"t"`
	Lo  float64 `json:"lo"`
	Mid float64 `json:"mid"`
	Hi  float64 `json:"hi"`
}

// spreadOf cuts the window [from, to] in cols equal columns and gives the band of those
// that hold at least spreadMin measures; a column with fewer has none (never a flat band
// made of one or two points).
func spreadOf(values []CurvePoint, from, to int64, cols int, scale float64) []SpreadCol {
	if to <= from {
		return nil
	}
	span := to - from
	groups := make([][]float64, cols)
	for _, v := range values {
		if v.T < from || v.T >= to {
			continue
		}
		i := int((v.T - from) * int64(cols) / span)
		groups[i] = append(groups[i], v.V/scale)
	}
	var out []SpreadCol
	for i, g := range groups {
		if len(g) < spreadMin {
			continue
		}
		slices.Sort(g)
		mid := g[len(g)/2]
		if len(g)%2 == 0 {
			mid = (g[len(g)/2-1] + g[len(g)/2]) / 2
		}
		out = append(out, SpreadCol{from + int64(i)*span/int64(cols), g[0], mid, g[len(g)-1]})
	}
	return out
}

// openMin is the time a slice in progress must have lasted, past the last capture of the slice before it, for its speed
// to be drawn: under it the speed rests on a cycle or two.
const openMin = 60

// openSliceSpeed is the speed of the slice in progress last, over the slice before it prev: the rise of the counter
// over the time between the last captures of the two slices (series KindCaptureAt), not over the 300 s of a slice
// that is not over. It is nil when the series has no dates for them (the collection that did not write them kept no
// dates), when less than openMin seconds have passed, or when the counter went back.
func (c *Cluster) openSliceSpeed(ctx context.Context, prev, last series.Point) (*CurvePoint, error) {
	times, err := c.readTimes(ctx, []int64{prev.T, last.T})
	if err != nil {
		return nil, err
	}
	return openSpeed(prev, last, times), nil
}

// openSpeed is openSliceSpeed over dates already read (times is nil when the collection kept none), so that a grid reads
// them once for all its keys.
func openSpeed(prev, last series.Point, times *relTimes) *CurvePoint {
	if times == nil || times.at[0] == series.Missing || times.at[1] == series.Missing {
		return nil
	}
	d := times.at[1] - times.at[0]
	if d < openMin || last.V < prev.V {
		return nil
	}
	return &CurvePoint{last.T, float64(last.V-prev.V) / float64(d)}
}
