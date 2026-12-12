package clusters

import (
	"cmp"
	"net/http"
	"slices"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/series"
)

// registerOrgHeat adds the grid of the lists of families, topics and groups in their view « Temporel » (v28).
func registerOrgHeat(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/org-heat", api.Reader, h.orgHeat)
}

// orgHeatRows is how many rows the grid draws, the others being folded in one; as the other heatmaps.
const orgHeatRows = 48

// orgHeatKinds are the series that read each measure: the sizes of the topics, what is produced into them, what the groups read
// of them (key group|topic), and the lag of the groups on them (key group|topic).
var orgHeatKinds = map[string]string{
	"size":     collector.KindTopicBytes,
	"produced": collector.KindTopicEnd,
	"read":     collector.KindGroupCommit,
	"lag":      collector.KindGroupLag,
	// growth reads the sizes too, but as what each column gained (growth.go).
	"growth": collector.KindTopicBytes,
}

// orgCells is a row being added up: the sum of the cells of its topics, in each column, and where one has a measure.
type orgCells struct {
	sum []float64
	has []bool
	// rate is the sum of the mean read rates of its keys (msg/s), for the lag.
	rate float64
	// topics counts those of a family that have a measure.
	topics int
}

func newOrgCells(cols int) *orgCells {
	return &orgCells{sum: make([]float64, cols), has: make([]bool, cols)}
}

// add counts the cells of one key, each multiplied by factor.
func (o *orgCells) add(cells []float64, has []bool, factor float64) {
	for i := range cells {
		if has[i] {
			o.sum[i] += cells[i] * factor
			o.has[i] = true
		}
	}
}

func (o *orgCells) measured() bool { return slices.Contains(o.has, true) }

// mean is the mean of the columns that have a measure.
func (o *orgCells) mean() float64 {
	sum, n := 0.0, 0
	for i, ok := range o.has {
		if ok {
			sum += o.sum[i]
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return sum / float64(n)
}

func (o *orgCells) out() []*float64 {
	cells := make([]*float64, len(o.sum))
	for i, ok := range o.has {
		if ok {
			v := o.sum[i]
			cells[i] = &v
		}
	}
	return cells
}

// orgKeyRun follows the points of one series, in time order, and cuts them into the columns as the grid does: the mean of the
// speeds of a counter (a counter that goes back has no speed there), the peak of a value.
type orgKeyRun struct {
	seen         bool
	lastT, lastV int64
	// prevT and prevV are the point before the last, points how many were seen: what the slice in progress of a counter rests on.
	prevT, prevV int64
	points       int
	// lastI and lastSpeed are the column the last point went to and its speed (lastI is -1 when it gave none).
	lastI     int
	lastSpeed float64
	sum       []float64
	n         []int
}

// feed adds the points of a block that come after the last one seen. from and to are the window (seconds), counter says that
// the values are those of a counter.
func (k *orgKeyRun) feed(pts []series.Point, from, to int64, cols int, counter bool) {
	for _, p := range pts {
		if k.seen && p.T <= k.lastT {
			continue
		}
		v, ok := float64(p.V), true
		if counter {
			ok = k.seen && p.V >= k.lastV
			if ok {
				v = float64(p.V-k.lastV) / float64(p.T-k.lastT)
			}
		}
		k.prevT, k.prevV = k.lastT, k.lastV
		k.seen, k.lastT, k.lastV = true, p.T, p.V
		k.points++
		k.lastI = -1
		if !ok || p.T < from || p.T >= to {
			continue
		}
		i := int((p.T - from) * int64(cols) / (to - from))
		if i >= cols {
			continue
		}
		k.add(i, v, cols, counter)
		k.lastI, k.lastSpeed = i, v
	}
}

// add counts a value in column i.
func (k *orgKeyRun) add(i int, v float64, cols int, counter bool) {
	if k.sum == nil {
		k.sum, k.n = make([]float64, cols), make([]int, cols)
	}
	if counter {
		k.sum[i] += v
	} else if k.n[i] == 0 || v > k.sum[i] {
		k.sum[i] = v
	}
	k.n[i]++
}

// settle replaces the speed of the last point of a counter, which is that of a slice still in progress and rests on a whole one, by
// the speed of the time the slice has really lasted (open, nil when it is too early to say): as the grid does.
func (k *orgKeyRun) settle(open *CurvePoint, from, to int64, cols int) {
	if k.lastI >= 0 {
		k.sum[k.lastI] -= k.lastSpeed
		k.n[k.lastI]--
		k.lastI = -1
	}
	if open == nil || open.T < from || open.T >= to {
		return
	}
	if i := int((open.T - from) * int64(cols) / (to - from)); i < cols {
		k.add(i, open.V, cols, true)
	}
}

// cells gives the columns: the mean of a counter's speeds, as they stand for a gauge.
func (k *orgKeyRun) cells(counter bool) ([]float64, []bool) {
	if k.sum == nil {
		return nil, nil
	}
	out, has := make([]float64, len(k.sum)), make([]bool, len(k.sum))
	for i, n := range k.n {
		if n > 0 {
			out[i], has[i] = k.sum[i], true
			if counter {
				out[i] /= float64(n)
			}
		}
	}
	return out, has
}

// orgHeatRow is one row of the grid: a family or a topic, its cells, and what its figure is compared with.
type orgHeatRow struct {
	Name   string     `json:"name"`
	Cells  []*float64 `json:"cells"`
	Mean   float64    `json:"mean"`
	Topics int        `json:"topics,omitempty"`
	// RateRef is the mean read rate of the row over the period (msg/s): what turns a lag in messages into a delay in time. Lag only.
	RateRef *float64 `json:"rate_ref,omitempty"`
	// Usual is the usual of what a topic produces. Produced in messages, topics only.
	Usual *TopicUsual `json:"usual,omitempty"`
	// State is the health of a group (ok, warn or bad), as the list of the groups says it: the point before its name. Groups only.
	State string `json:"state,omitempty"`
	// Share is, for the growth, the part of the growth of all the rows that grew that this row holds (nothing when it fell).
	Share *float64 `json:"share,omitempty"`
}

// orgHeatFold is the row that folds the rows not drawn: how many, and the maximum of each column.
type orgHeatFold struct {
	Count int        `json:"count"`
	Cells []*float64 `json:"cells"`
	// RateRef is, for the lag, the mean of the read rates of the rows folded (msg/s): the one rate a delay of the folded row is told at.
	RateRef *float64 `json:"rate_ref,omitempty"`
	// After is, for the growth, how many rows are drawn before this one (the folded row stands between the growths and the falls);
	// Share the part of the growth of all the rows that grew that the folded rows hold.
	After *int     `json:"after,omitempty"`
	Share *float64 `json:"share,omitempty"`
}

// unitOf is what the cells count: bytes for the size of a topic or a family, the partitions read for the size of a group, messages for a
// lag, and messages or bytes a second for a rate.
func unitOf(of, by, unit string) string {
	switch by {
	case "size", "growth":
		if of == "groups" {
			return "partitions"
		}
		return "bytes"
	case "lag":
		return "msg"
	}
	return cmp.Or(unit, "msg")
}

// orgHeatNow makes the grid of the families or of the topics for one measure, over the columns of a period: the 48 rows of the
// greatest mean, then one row that folds the others (the maximum of each column). The rows are the topics that the filters of
// the list let through (name for a topic, family for a family; team, tag and family for both); a family adds up its topics. One
// pass reads the series of the measure; the lag reads the commits too, for the rate that turns it into a delay.
func (h *handlers) orgHeatNow(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	of, by, unit := q.Get("of"), q.Get("by"), q.Get("unit")
	kind, known := orgHeatKinds[by]
	switch {
	case of != "families" && of != "topics" && of != "groups":
		h.s.Fail(w, r, api.BadRequest("of must be families, topics or groups"))
		return
	case !known:
		h.s.Fail(w, r, api.BadRequest("by must be size, produced, read, lag or growth"))
		return
	case of == "groups" && by == "growth":
		// A group has no size that grows: the growth is that of the topics and of the brokers.
		h.s.Fail(w, r, api.BadRequest("by must be size, read or lag for the groups"))
		return
	case of == "groups" && by == "produced":
		// What is produced into a group is not a measure of a group.
		h.s.Fail(w, r, api.BadRequest("by must be size, read or lag for the groups"))
		return
	case unit != "" && unit != "msg" && unit != "bytes":
		h.s.Fail(w, r, api.BadRequest("unit must be msg or bytes"))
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
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	// Bytes a second are the messages a second times the mean size of a message, which is known of the present only.
	bytesRate := unit == "bytes" && (by == "produced" || by == "read")
	if bytesRate && !v.Live {
		h.s.Fail(w, r, api.BadRequest("bytes per second are estimated at the present only"))
		return
	}
	var means map[string]int64
	if bytesRate && v.Snapshot.Offsets != nil {
		means = c.topicMeans(v.Topology, v.Snapshot.Offsets)
	}

	// A group's lag is the series of the group (its pairs added up on the server), not the pairs of the topics; its size is the partitions it
	// has a position on (group_parts), a value read as the peak of each column.
	if of == "groups" && by == "lag" {
		kind = collector.KindGroupTotal
	}
	if of == "groups" && by == "size" {
		kind = collector.KindGroupParts
	}
	// The topics that the filters let through, and the row each one adds to; for the groups, the groups themselves.
	families := model.NewFamilies(c.Cfg.Families)
	catalog, err := h.catalogByTopic(r, c.Cfg.ID)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	needle, family, tag := strings.ToLower(q.Get("q")), q.Get("family"), tagParam(r)
	team, byTeam := teamParam(r)
	rowOf, inRow := map[string]string{}, map[string]int{}
	candidates := map[string]bool{}
	for i := range v.Topology.Groups {
		if of != "groups" {
			break
		}
		g := &v.Topology.Groups[i]
		if (family != "" && families.Group(g.Name) != family) || (byTeam && h.reg.teamsNow().Group(g.Name) != team) ||
			(needle != "" && !strings.Contains(strings.ToLower(g.Name), needle)) {
			continue
		}
		rowOf[g.Name], candidates[g.Name] = g.Name, true
	}
	for i := range v.Topology.Topics {
		if of == "groups" {
			break
		}
		tp := &v.Topology.Topics[i]
		fam := families.Topic(tp.Name)
		if tp.Internal || (family != "" && fam != family) ||
			(byTeam && h.reg.teamsNow().Topic(tp.Name) != team) || (tag != "" && !slices.Contains(catalog[tp.Name].Tags, tag)) {
			continue
		}
		name := tp.Name
		if of == "families" {
			name = fam
		}
		if needle != "" && !strings.Contains(strings.ToLower(name), needle) {
			continue
		}
		rowOf[tp.Name], candidates[name] = name, true
		inRow[name]++
	}

	step := int64(collector.StepAgg)
	// A past date reads only the slices finished at it; live, the slice in progress is settled once read.
	end := to + 1
	if !v.Live {
		end = frozenEnd(to, step, true, h.reg.clk.Now())
	}
	// rowFor is the row a series goes to: the family or the topic of its key, or its group.
	rowFor := func(kind, key string) (string, bool) {
		if of == "groups" {
			g := groupOfKey(kind, key)
			_, ok := rowOf[g]
			return g, ok
		}
		name, ok := rowOf[topicOfKey(kind, key)]
		return name, ok
	}
	// read adds up the series of a kind: onto each row the cells of the keys, and the mean rate of the keys.
	counter := kind == collector.KindTopicEnd || kind == collector.KindGroupCommit
	kept := map[string]*growthRun{}
	read := func(kind string, counter bool, into map[string]*orgCells, rates bool) error {
		runs := map[string]*orgKeyRun{}
		err := c.coll.EachBlock(r.Context(), kind, collector.StepAgg, from-step, to, func(key string, b series.Block) {
			if _, ok := rowFor(kind, key); !ok {
				return
			}
			if by == "growth" {
				g := kept[key]
				if g == nil {
					g = newGrowthRun(from, to, cols)
					kept[key] = g
				}
				g.feed(b.Points(from-step, end))
				return
			}
			k := runs[key]
			if k == nil {
				k = &orgKeyRun{}
				runs[key] = k
			}
			k.feed(b.Points(from-step, end), from, to, cols, counter)
		})
		if err != nil {
			return err
		}
		// Live, the slice in progress of a counter holds the last measure taken in it: it is read as the speed of the time it has lasted.
		if counter && v.Live {
			now := h.reg.clk.Now().Unix()
			dates := map[[2]int64]*relTimes{}
			for _, k := range runs {
				if k.points < 2 || k.lastT+step <= now {
					continue
				}
				slots := [2]int64{k.prevT, k.lastT}
				times, known := dates[slots]
				if !known {
					if times, err = c.readTimes(r.Context(), slots[:]); err != nil {
						return err
					}
					dates[slots] = times
				}
				k.settle(openSpeed(series.Point{T: k.prevT, V: k.prevV}, series.Point{T: k.lastT, V: k.lastV}, times), from, to, cols)
			}
		}
		type keyCells struct {
			cells []float64
			has   []bool
		}
		each := map[string]keyCells{}
		for key, k := range runs {
			cells, has := k.cells(counter)
			each[key] = keyCells{cells, has}
		}
		for key, g := range kept {
			cells, has := g.cells()
			each[key] = keyCells{cells, has}
		}
		for key, kc := range each {
			topic, cells, has := topicOfKey(kind, key), kc.cells, kc.has
			if cells == nil {
				continue
			}
			factor := 1.0
			if bytesRate {
				m, ok := means[topic]
				if !ok {
					continue
				}
				factor = float64(m)
			}
			name, _ := rowFor(kind, key)
			row := into[name]
			if row == nil {
				row = newOrgCells(cols)
				into[name] = row
			}
			if rates {
				// A key with no measure at all adds nothing to the rate of the row (and no NaN).
				if mean, ok := meanOfCells(cells, has); ok {
					row.rate += mean
				}
				continue
			}
			row.add(cells, has, factor)
		}
		return nil
	}
	rows := map[string]*orgCells{}
	if err := read(kind, counter, rows, false); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if by == "lag" {
		// The rate that turns a lag into a delay: what the groups read of the topics of the row, on average over the period.
		rates := map[string]*orgCells{}
		if err := read(collector.KindGroupCommit, true, rates, true); err != nil {
			h.s.Fail(w, r, err)
			return
		}
		for name, o := range rates {
			if row := rows[name]; row != nil {
				row.rate = o.rate
			}
		}
	}

	type ranked = growthItem
	list := make([]ranked, 0, len(rows))
	for name, o := range rows {
		if o.measured() {
			list = append(list, ranked{name, o})
		}
	}
	var drawn, rest []ranked
	var after int
	var positive float64
	if by == "growth" {
		drawn, rest, after, positive = rankGrowth(list)
	} else {
		slices.SortFunc(list, func(a, b ranked) int { return cmp.Or(cmp.Compare(b.o.mean(), a.o.mean()), cmp.Compare(a.name, b.name)) })
		drawn = list
		if len(list) > orgHeatRows {
			drawn, rest = list[:orgHeatRows], list[orgHeatRows:]
		}
	}
	var usual *usualPass
	if of == "topics" && by == "produced" && unit != "bytes" && v.Live {
		usual = c.usualForList(v)
	}
	var states map[string]string
	if of == "groups" {
		in, err := c.input(r.Context(), v)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		states = diag.GroupStates(in)
	}
	out := make([]orgHeatRow, len(drawn))
	for i, d := range drawn {
		out[i] = orgHeatRow{Name: d.name, Cells: d.o.out(), Mean: d.o.mean(), State: states[d.name]}
		if by == "growth" {
			out[i].Mean = d.o.total()
			out[i].Share = shareOf(d.o.total(), positive)
		}
		if by == "lag" {
			rate := d.o.rate
			out[i].RateRef = &rate
		}
		if usual != nil {
			out[i].Usual = usual.topic(d.name)
		}
		if of == "families" {
			out[i].Topics = inRow[d.name]
		}
	}
	var fold *orgHeatFold
	if len(rest) > 0 {
		folded := newOrgCells(cols)
		for _, d := range rest {
			for i, ok := range d.o.has {
				if ok && (!folded.has[i] || d.o.sum[i] > folded.sum[i]) {
					folded.sum[i], folded.has[i] = d.o.sum[i], true
				}
			}
		}
		fold = &orgHeatFold{Count: len(rest), Cells: folded.out()}
		if by == "growth" {
			sum, share := foldGrowth(rest, cols, positive)
			fold.Cells, fold.After, fold.Share = sum.out(), &after, share
		}
		if by == "lag" {
			sum := 0.0
			for _, d := range rest {
				sum += d.o.rate
			}
			mean := sum / float64(len(rest))
			fold.RateRef = &mean
		}
	}
	api.WriteJSON(w, http.StatusOK, struct {
		At   int64   `json:"at"`
		Live bool    `json:"live"`
		Of   string  `json:"of"`
		By   string  `json:"by"`
		Unit string  `json:"unit"`
		From int64   `json:"from"`
		Step float64 `json:"step"`
		Cols int     `json:"cols"`
		// Estimated is set when the figures are bytes a second worked out from the messages and the mean size of a message.
		Estimated bool `json:"estimated,omitempty"`
		// Total is how many rows the filters let through; those with a measure are the drawn ones and the folded ones.
		Total int          `json:"total"`
		Rows  []orgHeatRow `json:"rows"`
		Rest  *orgHeatFold `json:"rest,omitempty"`
		// ComputedAt is when the answer was made, Unix ms: over 7 days and more it may be some minutes old (heat_org_memo.go).
		ComputedAt int64 `json:"computed_at"`
	}{v.At, v.Live, of, by, unitOf(of, by, unit), from, float64(to-from) / float64(cols), cols, bytesRate, len(candidates), out, fold, h.reg.clk.Now().UnixMilli()})
}

// topicOfKey is the topic of a key of a series: the key itself, or the part of group|topic after the last bar (a topic name has none).
func topicOfKey(kind, key string) string {
	if kind == collector.KindGroupCommit || kind == collector.KindGroupLag {
		return key[strings.LastIndexByte(key, '|')+1:]
	}
	return key
}

// groupOfKey is the group of a key of a series: the part of group|topic before the last bar (a topic name has none), or the key itself
// for the series of a group (its total lag).
func groupOfKey(kind, key string) string {
	if kind == collector.KindGroupCommit || kind == collector.KindGroupLag {
		if i := strings.LastIndexByte(key, '|'); i >= 0 {
			return key[:i]
		}
	}
	return key
}

// meanOfCells is the mean of the columns that have a measure; false when none has.
func meanOfCells(cells []float64, has []bool) (float64, bool) {
	sum, n := 0.0, 0
	for i := range cells {
		if i < len(has) && has[i] {
			sum += cells[i]
			n++
		}
	}
	if n == 0 {
		return 0, false
	}
	return sum / float64(n), true
}
