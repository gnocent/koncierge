package clusters

import (
	"cmp"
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
	// A rate of a broker, measured or estimated (brokerRates): already a rate.
	KindBrokerRate: false,
}

// heldKinds are the kinds that are not written at each slice of their step: a size once an hour, a count of readers
// when it changes and once an hour in any case. A measure holds for what follows it until the next one, up to
// the time it is given to hold: a curve or a cell of a grid reads it at every slice of 5 min.
var heldKinds = map[string]bool{collector.KindPartBytes: true, collector.KindPartReaders: true}

// fold is how the points of a slice or of a column of a series become one.
type fold uint8

const (
	// foldPeak keeps the highest value: a lag, an age, a queue, a p99, a share of the processor, a count.
	foldPeak fold = iota
	// foldLow keeps the lowest value: what is worse when it falls (free threads, the readers of a partition), where a
	// minute of trouble that a peak would hide is a trough.
	foldLow
	// foldMean is the mean of the values, each weighing the time it covers: a rate that an agent reads (bytes per
	// second), whose peaks of different minutes add up to the rate of no moment.
	foldMean
	// foldRate is the speed of a counter, the rise of the slice over its seconds.
	foldRate
)

// foldOf says how a column of the series of a kind and a key becomes one value: the speed of a counter, the lowest of
// what is worse when it falls, the mean of a rate of an agent, the peak of the rest. The metric of an agent is read in
// the key ("<broker>|<metric>", "<host>|<metric>|<item>").
func foldOf(kind, key string) fold {
	switch {
	case curveKinds[kind]:
		return foldRate
	case kind == collector.KindPartReaders:
		return foldLow
	case kind == collector.KindBrokerMetric || kind == collector.KindHostMetric:
		switch collector.AgentFoldOf(kind, key) {
		case collector.AgentLow:
			return foldLow
		case collector.AgentMean:
			return foldMean
		}
	}
	return foldPeak
}

// stockKinds are the kinds that tell a stock (a size, a count of replicas or of leaders), which a sum over members gives
// only when all are there.
var stockKinds = map[string]bool{collector.KindBrokerDisk: true, collector.KindTopicBytes: true, collector.KindPartBytes: true, collector.KindBrokerReplicas: true, collector.KindBrokerLeaders: true}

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

// slicesThatRose are the slices where a counter rose.
func slicesThatRose(points []series.Point) map[int64]bool {
	rose := map[int64]bool{}
	for i := 1; i < len(points); i++ {
		if points[i].V > points[i-1].V {
			rose[points[i].T] = true
		}
	}
	return rose
}

// splitUnsized reads the byte rates of a counter against the slices where messages of unknown size were counted (rose):
// a rate of 0 there is not measured and leaves the points; left are the slices whose bytes leave messages out.
func splitUnsized(points []CurvePoint, rose map[int64]bool) (kept []CurvePoint, left []int64) {
	kept = points[:0]
	for _, p := range points {
		if rose[p.T] {
			left = append(left, p.T)
			if p.V == 0 {
				continue
			}
		}
		kept = append(kept, p)
	}
	return kept, left
}

// partialPoints are the dates of the points that leave messages out, a point standing for the slices since the one before.
func partialPoints(points []CurvePoint, left []int64) []int64 {
	var out []int64
	i := 0
	for _, p := range points {
		in := false
		for ; i < len(left) && left[i] <= p.T; i++ {
			in = true
		}
		if in {
			out = append(out, p.T)
		}
	}
	return out
}

// curve turns the points of a series into at most width points: the speed of a
// counter, averaged by slice, or the peak of a value, which a mean would hide.
// A counter that goes back was reset or partly read: the slice has no speed,
// which is not a speed of zero.
func curve(points []series.Point, counter bool, width int) []CurvePoint {
	f := foldPeak
	if counter {
		f = foldRate
	}
	return curveOf(points, f, 0, width)
}

// curveValues are the values of a curve before it is cut to a width: the speeds of a
// counter (none where it went back, nor over a hole of more than two periods of the readings: a mean of the time that
// a hole spans is no measure of it, and what a partition that came back adds to the hole is no speed), or the values of
// a gauge.
func curveValues(points []series.Point, counter bool) []CurvePoint {
	values := make([]CurvePoint, 0, len(points))
	if counter {
		tolerated := noHole(points, 0)
		for i := 1; i < len(points); i++ {
			a, b := points[i-1], points[i]
			if b.T > a.T && b.V >= a.V && b.T-a.T <= tolerated {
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

// curveOf is curve for a series that a fold says how to cut; step (seconds, 0 when unknown) is that of its points, over
// which a speed covers nothing (speedCovers).
func curveOf(points []series.Point, f fold, step int64, width int) []CurvePoint {
	var covers func(int64) int64
	if f == foldRate {
		covers = speedCovers(points, step)
	}
	return cutCurve(curveValues(points, f == foldRate), covers, f, width)
}

// speedCovers says how long the speed dated t of the points covers: the time since the point before it, or nothing over
// a hole (noHole), which is no measure of the time it spans.
func speedCovers(pts []series.Point, step int64) func(int64) int64 {
	tolerated := noHole(pts, step)
	return func(t int64) int64 {
		if k, found := slices.BinarySearchFunc(pts, t, func(p series.Point, t int64) int { return cmp.Compare(p.T, t) }); found && k > 0 {
			if gap := t - pts[k-1].T; gap <= tolerated {
				return gap
			}
			return 0
		}
		return 1
	}
}

// noHole is the longest time between two points of a series that a speed may be measured over, two periods; longer is a hole of the
// collection. The period is the greater of step (that the series is read at, 0 when not known) and the one the points have in
// fact: readings that come every 60 s into a series read at 15 s are not holes. The one rule for every reader of a speed.
func noHole(pts []series.Point, step int64) int64 { return 2 * max(step, usualGap(pts)) }

// usualGap is the period the points of a series come at: the first quartile of the gaps between them, which neither a short last gap
// (a slice that has just begun) nor the holes of a series of a few points move; 0 with fewer than two points.
func usualGap(pts []series.Point) int64 {
	if len(pts) < 2 {
		return 0
	}
	gaps := make([]int64, 0, len(pts)-1)
	for i := 1; i < len(pts); i++ {
		gaps = append(gaps, pts[i].T-pts[i-1].T)
	}
	slices.Sort(gaps)
	return gaps[(len(gaps)-1)/4]
}

// cutCurve cuts the values of a curve to width points, each the fold of the values of its slice (gridCellsOver, the one
// way that a column is made), dated at the last of them. covers is as in gridCellsOver.
func cutCurve(values []CurvePoint, covers func(int64) int64, f fold, width int) []CurvePoint {
	if len(values) <= width {
		return values
	}
	from, to := values[0].T, values[len(values)-1].T+1
	cells := gridCellsOver(values, covers, from, to, width, f)
	last := make([]int64, width)
	for _, v := range values {
		last[int((v.T-from)*int64(width)/(to-from))] = v.T
	}
	out := make([]CurvePoint, 0, width)
	for i, c := range cells {
		if c != nil {
			out = append(out, CurvePoint{last[i], *c})
		}
	}
	return out
}

// curveSeries is the curve of one series over [from, to] (seconds), as the route gives it: past is true for a date
// that is past (the route's at), which reads what was known at it. It reads the collection only.
func (h *handlers) curveSeries(ctx context.Context, c *Cluster, kind, key string, from, to int64, past bool) ([]CurvePoint, error) {
	points, _, _, err := h.curveRaw(ctx, c, kind, key, from, to, past)
	return points, err
}

// curveRaw is curveSeries with the points of the series it rests on (held, cut at the date, the slice in progress
// of a counter taken out), which the spread of the route reads.
func (h *handlers) curveRaw(ctx context.Context, c *Cluster, kind, key string, from, to int64, past bool) ([]CurvePoint, []series.Point, []int64, error) {
	if kind == KindBrokerRate {
		points, _, partial, err := h.rateCurve(ctx, c, key, from, to, past)
		return points, nil, partial, err
	}
	counter, f := curveKinds[kind], foldOf(kind, key)
	step := h.gridStep(c, kind, from)
	read := from
	if heldKinds[kind] {
		read -= heldFor
	}
	b, err := c.coll.Series(ctx, kind, key, step, read, to)
	if err != nil {
		return nil, nil, nil, err
	}
	pts := h.framePoints(b, kind, step, from, to, past)
	var rose map[int64]bool
	if unsized := collector.UnsizedKey(key); kind == collector.KindBrokerEst && unsized != "" {
		u, err := c.coll.Series(ctx, kind, unsized, step, read, to)
		if err != nil {
			return nil, nil, nil, err
		}
		rose = slicesThatRose(h.framePoints(u, kind, step, from, to, past))
	}
	// The slice in progress of a series of 5 min holds the last measure taken in it, a few cycles perhaps: its
	// speed is that of the time it has lasted, which the dates of the captures give.
	var open *CurvePoint
	if counter && step == collector.StepAgg && !past && len(pts) >= 2 && pts[len(pts)-1].T+int64(step) > h.reg.clk.Now().Unix() {
		if open, err = c.openSliceSpeed(ctx, pts[len(pts)-2], pts[len(pts)-1]); err != nil {
			return nil, nil, nil, err
		}
		pts = pts[:len(pts)-1]
	}
	values, left := splitUnsized(curveValues(pts, counter), rose)
	var covers func(int64) int64
	if counter {
		covers = speedCovers(pts, int64(step))
	}
	points := cutCurve(values, covers, f, curveWidth)
	if open != nil {
		last, out := splitUnsized([]CurvePoint{*open}, rose)
		points, left = append(points, last...), append(left, out...)
	}
	if scale := curveScale(kind); scale != 1 {
		for i := range points {
			points[i].V /= scale
		}
	}
	return points, pts, left, nil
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
	var points []CurvePoint
	var pts []series.Point
	var left []int64
	var estimated []int64
	var err error
	if kind == KindBrokerRate {
		points, estimated, left, err = h.rateCurve(r.Context(), c, key, from/1000, to/1000, q.Get("at") != "")
	} else {
		points, pts, left, err = h.curveRaw(r.Context(), c, kind, key, from/1000, to/1000, q.Get("at") != "")
	}
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	out := struct {
		Speed  bool         `json:"speed"`
		Points []CurvePoint `json:"points"`
		Spread []SpreadCol  `json:"spread,omitempty"`
		// Partial dates the points of a byte rate that leave out messages of unknown size.
		Partial []int64 `json:"partial,omitempty"`
		// Estimated dates the points of a broker_rate taken from the estimate, the agent saying nothing then.
		Estimated []int64 `json:"estimated,omitempty"`
	}{Speed: counter, Points: points, Partial: partialPoints(points, left)}
	if kind == KindBrokerRate {
		out.Estimated, out.Partial = estimated, partialPoints(points, left)
	}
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
	if d < openMin || last.V < prev.V || last.T-prev.T > 2*int64(collector.StepAgg) {
		return nil
	}
	return &CurvePoint{last.T, float64(last.V-prev.V) / float64(d)}
}
