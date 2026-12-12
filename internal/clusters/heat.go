package clusters

import (
	"cmp"
	"context"
	"math"
	"net/http"
	"slices"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/source"
)

// registerHeat adds the grids of the heatmaps, hour by hour over 72 hours: the lag of the partitions that a
// group has on a topic, and the bytes in of the brokers (heat_brokers.go).
func registerHeat(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/groups/{name}/lag-grid", api.Reader, h.lagGrid)
	s.Handle("GET /api/v1/clusters/{id}/brokers/bytes-in-grid", api.Reader, h.bytesInGrid)
}

// The grids have one column per hour over heatHours hours, the last one being the hour in progress.
// An hour is a slot of 3600 s aligned on the Unix epoch.
const (
	heatHours = 72
	heatStep  = 3600
	// heatRows is how many partitions a grid of lag draws, the most late first; the others are folded
	// into one row, the maximum of each hour.
	heatRows = 48
	// The thresholds of the lag of a partition are those of a group (diag: a delay of 60 s warns, 300 s is
	// bad) at the speed the group reads it.
	heatWarnDelay = 60
	heatBadDelay  = 300
)

// heatMaxRead is how many partitions of a topic are read, at most: a partition is two series of 4,320
// points to decode, and a topic may hold thousands. Past it the ones read are those with the greatest
// lag now (live) or the lowest numbers (a past date), and the answer says that it is not whole. A variable
// so that a test can lower it.
var heatMaxRead = 2000

// heatFirst is the start (Unix seconds) of the first hour of a grid that ends at to.
func heatFirst(to int64) int64 { return to/heatStep*heatStep - (heatHours-1)*heatStep }

// LagRow is the lag of one partition, the maximum of each hour, null where the hour has no measure. With rates=1 it
// carries the speed at which the partition was written (Produced) and read (Read), msg/s, the mean of each column.
type LagRow struct {
	Partition int32      `json:"partition"`
	Max       int64      `json:"max"`
	Cells     []*int64   `json:"cells"`
	Produced  []*float64 `json:"produced,omitempty"`
	Read      []*float64 `json:"read,omitempty"`
}

// LagRest is the row that folds the partitions that are not drawn: their maximum, hour by hour.
type LagRest struct {
	Count int      `json:"count"`
	Cells []*int64 `json:"cells"`
}

// LagThresholds are the lag, in messages, from which a partition is to watch and is bad.
type LagThresholds struct {
	Warn int64 `json:"warn"`
	Bad  int64 `json:"bad"`
}

// noCell marks an hour without a measure while the cells are computed.
const noCell int64 = -1

// lagCells is the lag of a partition (end less commit, never under 0) in each of the heatHours hours
// from first, the greatest of the points of the hour. Both series are read at the same instants.
func lagCells(end, commit series.Block, first, to int64) []int64 {
	return lagCellsIn(end, commit, first, to, heatStep, heatHours)
}

// lagCellsIn is the same lag in cols columns of step seconds from first: the greatest of the points of the column. A point
// of the last seconds that the division of the window left over falls in the last column.
func lagCellsIn(end, commit series.Block, first, to, step int64, cols int) []int64 {
	cells := make([]int64, cols)
	for i := range cells {
		cells[i] = noCell
	}
	for _, p := range end.Points(first, to) {
		c, ok := commit.At(p.T)
		if !ok || p.T < first {
			continue
		}
		i := min(int((p.T-first)/step), cols-1)
		cells[i] = max(cells[i], p.V-c, 0)
	}
	return cells
}

// rateCellsIn is the speed of a counter, msg/s, in each of the cols columns of step seconds from first: the mean of the
// speeds between two consecutive points, put in the column of the later one; nil where a column has none. A counter that
// went back gives no speed.
func rateCellsIn(b series.Block, first, to, step int64, cols int) []*float64 {
	sum, n := make([]float64, cols), make([]int, cols)
	pts := b.Points(first-int64(collector.StepCoarse), to)
	for i := 1; i < len(pts); i++ {
		a, c := pts[i-1], pts[i]
		if c.V < a.V || c.T <= a.T || c.T < first {
			continue
		}
		k := min(int((c.T-first)/step), cols-1)
		sum[k] += float64(c.V-a.V) / float64(c.T-a.T)
		n[k]++
	}
	cells := make([]*float64, cols)
	for i := range cells {
		if n[i] > 0 {
			v := sum[i] / float64(n[i])
			cells[i] = &v
		}
	}
	return cells
}

// readRate is the speed, in messages per second, at which a series of commits rose over [from, to): the
// last measure less the first, over the time between them; false when there are fewer than two or when
// the counter went back.
func readRate(commit series.Block, from, to int64) (float64, bool) {
	pts := commit.Points(from, to)
	if len(pts) < 2 {
		return 0, false
	}
	a, b := pts[0], pts[len(pts)-1]
	if b.V < a.V || b.T <= a.T {
		return 0, false
	}
	return float64(b.V-a.V) / float64(b.T-a.T), true
}

// lagThresholds says, in messages, what a lag of heatWarnDelay and of heatBadDelay seconds is for a
// partition that is read at rate (the share of a partition in what the group reads of the topic); nil
// when the group reads nothing, which gives no scale.
func lagThresholds(rate float64) *LagThresholds {
	if rate <= 0 || math.IsNaN(rate) {
		return nil
	}
	warn := max(1, int64(math.Ceil(heatWarnDelay*rate)))
	return &LagThresholds{Warn: warn, Bad: max(warn+1, int64(math.Ceil(heatBadDelay*rate)))}
}

// heatRanked sorts the partitions by the greatest lag they had over the grid, then by the sum of their
// hours, then by number: the first are the ones that the grid draws.
type heatRanked struct {
	id    int32
	peak  int64
	sum   int64
	cells []int64
	// The speeds written and read, only with rates=1.
	produced, read []*float64
}

func peakOf(cells []int64) (peak, sum int64) {
	peak = noCell
	for _, v := range cells {
		if v != noCell {
			peak = max(peak, v)
			sum += v
		}
	}
	return peak, sum
}

func cellsOut(cells []int64) []*int64 {
	out := make([]*int64, len(cells))
	for i := range cells {
		if cells[i] != noCell {
			out[i] = &cells[i]
		}
	}
	return out
}

// heatCandidates names the partitions of a topic to read: all of them up to heatMaxRead, and past it the
// ones that lag most now when the view is the latest reading, the lowest numbers otherwise.
func (h *handlers) heatCandidates(v *view, group string, tp *source.Topic) []int32 {
	ids := make([]int32, len(tp.Partitions))
	for i, p := range tp.Partitions {
		ids[i] = p.ID
	}
	if len(ids) <= heatMaxRead {
		return ids
	}
	slices.Sort(ids)
	if v.Live {
		lag := func(id int32) int64 { l, _ := v.Snapshot.Lag(group, tp.Name, id); return l }
		slices.SortStableFunc(ids, func(a, b int32) int { return cmp.Compare(lag(b), lag(a)) })
	}
	return ids[:heatMaxRead]
}

// partitionSeries reads the two series of each of the partitions ids of a topic over [first, to): the end of its log and the commit of
// the group, with the keys of each (the grid of the lag and the trend of a crossing read them the same way).
func partitionSeries(ctx context.Context, c *Cluster, group, topic string, ids []int32, step int32, first, to int64) (endKeys, commitKeys []string, ends, commits map[string]series.Block, err error) {
	endKeys, commitKeys = make([]string, len(ids)), make([]string, len(ids))
	for i, id := range ids {
		endKeys[i], commitKeys[i] = source.PartitionKey(topic, id), source.CommitKey(group, topic, id)
	}
	if ends, err = c.coll.SeriesOf(ctx, collector.KindEnd, endKeys, step, first, to); err != nil {
		return
	}
	commits, err = c.coll.SeriesOf(ctx, collector.KindCommit, commitKeys, step, first, to)
	return
}

// lagGrid answers the lag of the partitions of one topic that a group reads, hour by hour over 72 hours:
// the maximum of the hour, for the heatRows partitions that were most late, the others folded in one row.
func (h *handlers) lagGrid(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	group, topic := r.PathValue("name"), r.URL.Query().Get("topic")
	if topic == "" {
		h.s.Fail(w, r, api.BadRequest("a topic is required"))
		return
	}
	if v.Topology.Group(group) == nil {
		h.s.Fail(w, r, api.NotFound("unknown group"))
		return
	}
	tp := v.Topology.Topic(topic)
	if tp == nil {
		h.s.Fail(w, r, api.NotFound("unknown topic"))
		return
	}
	to := v.At / 1000
	if v.Live {
		to = h.reg.clk.Now().Unix()
	}
	// The grid of a period (cols, from and to together) or the 72 hours of the history, hour by hour.
	first, colStep, cols := heatFirst(to), int64(heatStep), heatHours
	// rates=1 gives the speeds of each row and the rate of the topic; rates=read only the rate of the topic, which is all a grid
	// that converts its lag to time needs (no row carries a series of speeds then).
	rateMode := r.URL.Query().Get("rates")
	rates, perRow := rateMode == "1" || rateMode == "true" || rateMode == "read", rateMode != "read"
	if r.URL.Query().Get("cols") != "" || r.URL.Query().Get("from") != "" || r.URL.Query().Get("to") != "" {
		var ok bool
		if first, to, colStep, cols, ok = h.heatColumns(w, r); !ok {
			return
		}
	}
	step := collector.StepCoarse
	end := frozenEnd(to, int64(step), !v.Live, h.reg.clk.Now())
	ids := h.heatCandidates(v, group, tp)
	endKeys, commitKeys, ends, commits, err := partitionSeries(r.Context(), c, group, topic, ids, step, first, to)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	var ranked []heatRanked
	rateSum, rated := 0.0, 0
	// With rates=1: what the topic was read at over the period, column by column (the sum of its partitions).
	var topicRead []float64
	var topicSeen []bool
	if rates {
		topicRead, topicSeen = make([]float64, cols), make([]bool, cols)
	}
	for i, id := range ids {
		e, cm := ends[endKeys[i]], commits[commitKeys[i]]
		if rt, ok := readRate(cm, max(first, end-heatStep), end); ok {
			rateSum += rt
			rated++
		}
		cells := lagCellsIn(e, cm, first, end, colStep, cols)
		peak, sum := peakOf(cells)
		if peak == noCell {
			continue
		}
		hr := heatRanked{id: id, peak: peak, sum: sum, cells: cells}
		if rates {
			read := rateCellsIn(cm, first, end, colStep, cols)
			if perRow {
				hr.produced, hr.read = rateCellsIn(e, first, end, colStep, cols), read
			}
			for k, v := range read {
				if v != nil {
					topicRead[k] += *v
					topicSeen[k] = true
				}
			}
		}
		ranked = append(ranked, hr)
	}
	slices.SortFunc(ranked, func(a, b heatRanked) int {
		return cmp.Or(cmp.Compare(b.peak, a.peak), cmp.Compare(b.sum, a.sum), cmp.Compare(a.id, b.id))
	})
	drawn, rest := ranked, []heatRanked(nil)
	if len(ranked) > heatRows {
		drawn, rest = ranked[:heatRows], ranked[heatRows:]
	}
	rows := make([]LagRow, len(drawn))
	for i, p := range drawn {
		rows[i] = LagRow{Partition: p.id, Max: p.peak, Cells: cellsOut(p.cells), Produced: p.produced, Read: p.read}
	}
	var fold *LagRest
	if len(rest) > 0 {
		maxes := make([]int64, cols)
		for i := range maxes {
			maxes[i] = noCell
		}
		for _, p := range rest {
			for i, x := range p.cells {
				maxes[i] = max(maxes[i], x)
			}
		}
		fold = &LagRest{Count: len(rest), Cells: cellsOut(maxes)}
	}
	// The scale: a delay of a minute or five at the speed of a fair share of what the group reads.
	var thresholds *LagThresholds
	if rated > 0 {
		thresholds = lagThresholds(rateSum / float64(rated))
	}
	var readRateOut *float64
	if rates {
		sum, n := 0.0, 0
		for k, seen := range topicSeen {
			if seen {
				sum += topicRead[k]
				n++
			}
		}
		if n > 0 {
			m := sum / float64(n)
			readRateOut = &m
		}
	}
	api.WriteJSON(w, http.StatusOK, struct {
		At    int64  `json:"at"`
		Live  bool   `json:"live"`
		Group string `json:"group"`
		Topic string `json:"topic"`
		// From is the start of the first column (Unix seconds), Step the length of a column, Hours their number:
		// hours of 3600 s over 72 hours, or the columns asked for.
		From  int64 `json:"from"`
		Step  int   `json:"step"`
		Hours int   `json:"hours"`
		// Partitions counts those of the topic, Read those whose series were read (at most heatMaxRead),
		// Measured those with a lag in some hour. Complete says that all were read: only then do the
		// folded partitions say what none of the others exceeds.
		Partitions int            `json:"partitions"`
		Read       int            `json:"read"`
		Measured   int            `json:"measured"`
		Complete   bool           `json:"complete"`
		Thresholds *LagThresholds `json:"thresholds"`
		Rows       []LagRow       `json:"rows"`
		Rest       *LagRest       `json:"rest,omitempty"`
		// ReadRate, with rates=1, is what the group read of the whole topic over the period, msg/s: the mean of the
		// columns that have a measure, left out when none has.
		ReadRate *float64 `json:"read_rate,omitempty"`
	}{v.At, v.Live, group, topic, first, int(colStep), cols, len(tp.Partitions), len(ids), len(ranked), len(ids) == len(tp.Partitions), thresholds, rows, fold, readRateOut})
}

// heatColumns reads the period of a grid of the columns of a window: from and to (ms) and cols come together. The columns
// are of (to - from) / cols seconds, the first at from; to is a date of the view (the one that at gives), so a date that is
// past is a window that ends there.
func (h *handlers) heatColumns(w http.ResponseWriter, r *http.Request) (first, to, step int64, cols int, ok bool) {
	q := r.URL.Query()
	if q.Get("cols") == "" || q.Get("from") == "" || q.Get("to") == "" {
		h.s.Fail(w, r, api.BadRequest("from, to and cols come together"))
		return
	}
	n, err := api.IntParam(r, "cols", 0, 1, gridMaxCols)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	fromMs, toMs, ok := h.window(w, r, 0)
	if !ok {
		return
	}
	first, to = fromMs/1000, toMs/1000
	if step = (to - first) / int64(n); step < 1 {
		h.s.Fail(w, r, api.BadRequest("the window must last a second a column at least"))
		return 0, 0, 0, 0, false
	}
	return first, to, step, n, true
}
