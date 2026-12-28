package clusters

import (
	"cmp"
	"context"
	"maps"
	"math"
	"net/http"
	"runtime"
	"slices"
	"sort"
	"sync"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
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
	Partition int32    `json:"partition"`
	Max       int64    `json:"max"`
	Cells     []*int64 `json:"cells"`
	// Now is the lag of the last measure (lagNow), in messages; null when it is older than 15 minutes.
	Now *int64 `json:"now"`
	// Behind is, column by column, the worst age in seconds of the position of the group (behindCells), null where the
	// column has no measure; Open says that an age is only a lower bound.
	Behind   []*int64   `json:"behind"`
	Open     bool       `json:"open,omitempty"`
	Produced []*float64 `json:"produced,omitempty"`
	Read     []*float64 `json:"read,omitempty"`
	// Lost is, with lost=1, the messages of the lag that the retention had deleted (lostCellsIn); left out when the
	// start of the log is in no column.
	Lost []*int64 `json:"lost,omitempty"`
}

// LagRest is the row that folds the partitions that are not drawn: their maximum, hour by hour, of their Now and of their
// Behind; Open when one of them has it.
type LagRest struct {
	Count  int      `json:"count"`
	Cells  []*int64 `json:"cells"`
	Now    *int64   `json:"now"`
	Behind []*int64 `json:"behind"`
	Open   bool     `json:"open,omitempty"`
	Lost   []*int64 `json:"lost,omitempty"`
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
	return lagCellsOf(end.Points(first, to), commit, first, step, cols)
}

// lagCellsOf is lagCellsIn over the points of the end already laid out; those before first are passed over.
func lagCellsOf(end []series.Point, commit series.Block, first, step int64, cols int) []int64 {
	cells := make([]int64, cols)
	for i := range cells {
		cells[i] = noCell
	}
	for _, p := range end {
		c, ok := commit.At(p.T)
		if !ok || p.T < first {
			continue
		}
		i := min(int((p.T-first)/step), cols-1)
		cells[i] = max(cells[i], p.V-c, 0)
	}
	return cells
}

// behindCells is how long the message at the position of the group has been waiting, in seconds, in each of the cols
// columns of step seconds from first: the greatest of the points of the column, noCell where there is none. end holds the
// points of the end of the log, those before first included. The message dates from when the end passed the position,
// interpolated between two points (the estimate of collector's marks); a position at the end has nothing to read: 0. open
// says that the end had passed a position before its first point (or since it went back): that age is a lower bound.
func behindCells(end []series.Point, commit series.Block, first, to, step int64, cols int) (cells []int64, open bool) {
	cells = make([]int64, cols)
	for i := range cells {
		cells[i] = noCell
	}
	start := 0 // the first point of the log as it is: an end that goes back is another log
	for i, p := range end {
		if i > 0 && p.V < end[i-1].V {
			start = i
		}
		if p.T < first || p.T > to {
			continue
		}
		c, ok := commit.At(p.T)
		if !ok {
			continue
		}
		var age int64
		if c < p.V {
			k := start + sort.Search(i-start, func(n int) bool { return end[start+n].V > c })
			if k == start {
				age, open = p.T-end[k].T, true
			} else {
				prev, next := end[k-1], end[k]
				age = p.T - collector.InterpolatedDate(prev.T, prev.V, next.T, next.V, c)
			}
			age = max(age, 1)
		}
		j := min(int((p.T-first)/step), cols-1)
		cells[j] = max(cells[j], age)
	}
	return cells, open
}

// lostCellsIn is, in each of the cols columns, the greatest number of messages between the position of the group and the
// start of the log (diag.LostBefore, as the positions of the group say it), read at the same instants; noCell where
// the three were never read together.
func lostCellsIn(start, end, commit series.Block, first, to, step int64, cols int) []int64 {
	cells := make([]int64, cols)
	for i := range cells {
		cells[i] = noCell
	}
	for _, p := range start.Points(first, to) {
		c, ok := commit.At(p.T)
		e, found := end.At(p.T)
		if !ok || !found || p.T < first {
			continue
		}
		i := min(int((p.T-first)/step), cols-1)
		cells[i] = max(cells[i], diag.LostBefore(p.V, c, e))
	}
	return cells
}

// lagNow is the lag of the last point where both series were read, in the 15 minutes before to (presentPoint); nil when
// there is none.
func lagNow(end, commit series.Block, to int64) *int64 {
	var pts []CurvePoint
	for _, p := range end.Points(to-3*speedWindow, to+1) {
		if c, ok := commit.At(p.T); ok {
			pts = append(pts, CurvePoint{T: p.T, V: float64(max(p.V-c, 0))})
		}
	}
	v := presentPoint(pts, to)
	if v == nil {
		return nil
	}
	n := int64(*v)
	return &n
}

// greatest is the greater of two values that may be absent.
func greatest(a, b *int64) *int64 {
	if a == nil || (b != nil && *b > *a) {
		return b
	}
	return a
}

// rateCellsIn is the speed of a counter, msg/s, in each of the cols columns of step seconds from first: the speeds between
// two consecutive points, put in the column of the later one and weighed by the time they cover (gridCellsOver); nil
// where a column has none. A counter that went back gives no speed.
func rateCellsIn(b series.Block, first, to, step int64, cols int) []*float64 {
	return rateCellsOf(b.Points(first-int64(collector.StepCoarse), to), first, step, cols)
}

// rateCellsOf is rateCellsIn over points already laid out, up to the end of the window; those long before first are
// passed over.
func rateCellsOf(pts []series.Point, first, step int64, cols int) []*float64 {
	from, _ := slices.BinarySearchFunc(pts, first-int64(collector.StepCoarse), func(p series.Point, t int64) int { return cmp.Compare(p.T, t) })
	pts = pts[from:]
	return gridCellsOver(curveValues(pts, true), speedCovers(pts, 0), first, first+step*int64(cols), cols, foldRate)
}

// heatRanked sorts the partitions by the greatest lag they had over the grid, then by the sum of their
// hours, then by number: the first are the ones that the grid draws.
type heatRanked struct {
	topic string
	id    int32
	peak  int64
	sum   int64
	// of is how many partitions this one stands for, when it is a topic (a share group); 0 is itself.
	of    int
	cells []int64
	now   *int64
	// age is how old the message at the position is at the last measure, seconds; noCell when unknown (by= only).
	age int64
	// The ages of the positions (behindCells).
	behind []int64
	open   bool
	// openAt says, column by column, which ages are a lower bound; nil says all of them are when open is (completeBehind).
	openAt []bool
	// settled says that age is the greatest of its topic and as the list says it, whatever open says (completeBehind).
	settled bool
	// lost is what the retention took (lostCellsIn), only with lost=1.
	lost []int64
	// The speeds written and read, only with rates=1.
	produced, read []*float64
	// mean is the mean size of a message of the topic, bytes; 0 when it is not known, and at a date.
	mean int64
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

// measuredOut is cellsOut, nil when no cell has a measure.
func measuredOut(cells []int64) []*int64 {
	if peak, _ := peakOf(cells); peak == noCell {
		return nil
	}
	return cellsOut(cells)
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

// lagGrid is lagGridNow; the sum of a whole group (by=all with its period), which reads thousands of series, is kept a minute.
func (h *handlers) lagGrid(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("by") == byAll && q.Get("cols") != "" && q.Get("from") != "" && q.Get("to") != "" {
		h.keptLive(w, r, h.lagGridNow)
		return
	}
	h.lagGridNow(w, r)
}

// lagGridNow answers the lag of the partitions of one topic that a group reads, hour by hour over 72 hours:
// the maximum of the hour, for the heatRows partitions that were most late, the others folded in one row.
func (h *handlers) lagGridNow(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	group, topic, by := r.PathValue("name"), r.URL.Query().Get("topic"), r.URL.Query().Get("by")
	switch by {
	case "", byMember, byHost, byTopic, byFamily, byAll:
	default:
		h.s.Fail(w, r, api.BadRequest("by is member, host, topic, family or all"))
		return
	}
	if by != byAll && r.URL.Query().Has("lines") {
		h.s.Fail(w, r, api.BadRequest("lines is for by=all"))
		return
	}
	line := r.URL.Query().Get("line")
	if line != "" && (by != byAll || line != "partition") {
		h.s.Fail(w, r, api.BadRequest("line is partition, for by=all"))
		return
	}
	fine := line != ""
	lines, err := api.IntParam(r, "lines", lagLinesDefault, lagLinesMin, lagLinesMax)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if topic == "" && by == "" {
		h.s.Fail(w, r, api.BadRequest("a topic is required"))
		return
	}
	filter := r.URL.Query().Get("q")
	if by == "" && filter != "" {
		h.s.Fail(w, r, api.BadRequest("q comes with by"))
		return
	}
	g := v.Topology.Group(group)
	if g == nil {
		h.s.Fail(w, r, api.NotFound("unknown group"))
		return
	}
	tp := v.Topology.Topic(topic)
	if tp == nil && topic != "" {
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
	lost := r.URL.Query().Get("lost") == "1"
	if by != "" {
		h.lagGridBy(w, r, c, v, g, lagByQuery{by: by, topic: topic, first: first, to: to, end: end, past: !v.Live, colStep: colStep, cols: cols, lost: lost, lines: lines, filter: filter, fine: fine})
		return
	}
	ids := h.heatCandidates(v, group, tp)
	endKeys, commitKeys, ends, commits, err := partitionSeries(r.Context(), c, group, topic, ids, step, first, to)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	var starts map[string]series.Block
	if lost {
		if starts, err = c.coll.SeriesOf(r.Context(), collector.KindStart, endKeys, step, first, to); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	var ranked []heatRanked
	// With rates=1: what the topic was read at over the period, column by column (the sum of its partitions).
	var topicRead []float64
	var topicSeen []bool
	if rates {
		topicRead, topicSeen = make([]float64, cols), make([]bool, cols)
	}
	for i, id := range ids {
		e, cm := ends[endKeys[i]], commits[commitKeys[i]]
		cells := lagCellsIn(e, cm, first, end, colStep, cols)
		peak, sum := peakOf(cells)
		if peak == noCell {
			continue
		}
		// `end` excludes its second, so the present of the window is at most the one before.
		hr := heatRanked{topic: topic, id: id, peak: peak, sum: sum, cells: cells, now: lagNow(e, cm, min(to, end-1))}
		hr.behind, hr.open = behindCells(e.Points(0, end), cm, first, end, colStep, cols)
		if lost {
			hr.lost = lostCellsIn(starts[endKeys[i]], e, cm, first, end, colStep, cols)
		}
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
	if err := cmp.Or(h.deepenBehind(r.Context(), c, group, ranked, ends, commits, step, first, end, colStep, cols), h.completeBehind(r.Context(), c, group, ranked, first, min(end-1, h.agesEnd(to, !v.Live)), colStep, cols)); err != nil {
		h.s.Fail(w, r, err)
		return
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
		rows[i] = LagRow{Partition: p.id, Max: p.peak, Cells: cellsOut(p.cells), Now: p.now, Behind: cellsOut(p.behind), Open: p.open, Produced: p.produced, Read: p.read, Lost: measuredOut(p.lost)}
	}
	var fold *LagRest
	if len(rest) > 0 {
		maxes, behind := make([]int64, cols), make([]int64, cols)
		for i := range maxes {
			maxes[i], behind[i] = noCell, noCell
		}
		gone := slices.Repeat([]int64{noCell}, cols)
		open := false
		var now *int64
		for _, p := range rest {
			now, open = greatest(now, p.now), open || p.open
			for i, x := range p.cells {
				maxes[i], behind[i] = max(maxes[i], x), max(behind[i], p.behind[i])
			}
			for i, x := range p.lost {
				gone[i] = max(gone[i], x)
			}
		}
		fold = &LagRest{Count: len(rest), Cells: cellsOut(maxes), Now: now, Behind: cellsOut(behind), Open: open, Lost: measuredOut(gone)}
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
		Partitions int      `json:"partitions"`
		Read       int      `json:"read"`
		Measured   int      `json:"measured"`
		Complete   bool     `json:"complete"`
		Rows       []LagRow `json:"rows"`
		Rest       *LagRest `json:"rest,omitempty"`
		// ReadRate, with rates=1, is what the group read of the whole topic over the period, msg/s: the mean of the
		// columns that have a measure, left out when none has.
		ReadRate *float64 `json:"read_rate,omitempty"`
	}{v.At, v.Live, group, topic, first, int(colStep), cols, len(tp.Partitions), len(ids), len(ranked), len(ids) == len(tp.Partitions), rows, fold, readRateOut})
}

// deepenBehind computes again the ages that the points of the window do not date, with the end of the log read further
// back. ends are those the window read. Only what can date a position is read: the partitions whose log had already passed
// it at their first point, and only until an earlier point is not past it any more.
func (h *handlers) deepenBehind(ctx context.Context, c *Cluster, group string, ranked []heatRanked, ends, commits map[string]series.Block, step int32, first, to, colStep int64, cols int) error {
	span := int64(3600) // the slices of the raw series
	type seek struct {
		from, oldest int64 // the first date read by the window, and the lowest position it has to date
	}
	all, pending := map[string]series.Block{}, map[string]seek{}
	var open []int
	for i := range ranked {
		p := &ranked[i]
		if !p.open {
			continue
		}
		open = append(open, i)
		key := source.PartitionKey(p.topic, p.id)
		all[key] = ends[key]
		b, commit := ends[key], commits[source.CommitKey(group, p.topic, p.id)]
		// Straight from the block: the points of thousands of long series are not copied twice.
		lowest, oldest, start := int64(math.MaxInt64), int64(0), int64(0)
		for n, v := range b.Vals {
			t := b.Start + int64(n)*int64(b.Step)
			if v == series.Missing || t > to {
				continue
			}
			if start == 0 {
				oldest, start = v, t
			}
			if c, ok := commit.At(t); ok {
				lowest = min(lowest, c)
			}
		}
		if start != 0 && oldest > lowest {
			pending[key] = seek{start, lowest}
		}
	}
	if len(open) == 0 {
		return nil
	}
	// A window further back, then seven, then all that is left.
	width := max(to-first, 86400)
	before := series.SpanStart(first, span)
	for _, back := range []int64{width, 7 * width, before} {
		if len(pending) == 0 || before <= 0 {
			break
		}
		since := max(series.SpanStart(before-back, span), 0)
		got, err := c.coll.SeriesOf(ctx, collector.KindEnd, slices.Sorted(maps.Keys(pending)), step, since, before-1)
		if err != nil {
			return err
		}
		for key, s := range pending {
			earlier, ok := got[key]
			if !ok {
				continue
			}
			all[key] = series.Merge(earlier, all[key])
			if datesBack(all[key], s.from, s.oldest) {
				delete(pending, key)
			}
		}
		before = since
	}
	// Long series take time to go through: the partitions are shared between the processors, each writing its own.
	var wg sync.WaitGroup
	workers := min(runtime.GOMAXPROCS(0), len(open))
	for w := range workers {
		wg.Go(func() {
			for n := w; n < len(open); n += workers {
				p := &ranked[open[n]]
				points, commit := all[source.PartitionKey(p.topic, p.id)].Points(0, to), commits[source.CommitKey(group, p.topic, p.id)]
				p.behind, p.open = behindCells(points, commit, first, to, colStep, cols)
				p.age = ageNow(points, commit, to-1)
			}
		})
	}
	wg.Wait()
	return nil
}

// datesBack says that the end of the log read back to the start of b is enough to date a position: its first point is not
// past it, or the log went back before from, the first date of the window, and another log dates nothing.
func datesBack(b series.Block, from, position int64) bool {
	last := int64(-1)
	for n, v := range b.Vals {
		if v == series.Missing {
			continue
		}
		if last < 0 && v <= position || v < last {
			return true
		}
		if b.Start+int64(n)*int64(b.Step) >= from {
			break
		}
		last = v
	}
	return false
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
