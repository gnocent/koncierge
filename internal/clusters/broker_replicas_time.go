package clusters

import (
	"cmp"
	"context"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/series"
	"koncierge/internal/source"
)

// The view Time of the tab Replicas of a broker: a row per topic, or per family past timeCrowd topics, over one period.
const (
	timeCrowd    = 24
	timeRowsKept = 40
	timeCols     = 96
)

const (
	timeTopic  = "topic"
	timeFamily = "family"
	timeOthers = "others"
)

// ReplicaTimeRow is a topic, a family or what the other rows add up to. A cell is null where nothing was measured.
type ReplicaTimeRow struct {
	Key      string `json:"key"`
	Kind     string `json:"kind"`
	Topics   int    `json:"topics"`
	Replicas int    `json:"replicas"`
	// Leaders is absent when the roles are not known.
	Leaders *int     `json:"leaders,omitempty"`
	Now     *float64 `json:"now,omitempty"`
	Max     *float64 `json:"max,omitempty"`
	// Values are absent from a row of what is produced when the broker leads none of its partitions.
	Values []*float64 `json:"values,omitempty"`
	Before []*float64 `json:"before,omitempty"`
	// OutFrom is when the first of the copies out of the ISR at the date of the view left it (Unix ms).
	OutFrom int64 `json:"out_from,omitempty"`
}

// timePart is what one replica gives to its row: its cells are already in the share of this broker.
type timePart struct {
	topic, family  string
	leader, leads  bool // held as leader, led at the date of the view
	late           bool
	outFrom        int64
	values, before []*float64
	now            *float64
}

func addTo(sum *[]*float64, cells []*float64) {
	if cells == nil {
		return
	}
	if *sum == nil {
		*sum = make([]*float64, len(cells))
	}
	for i, v := range cells {
		addValue(&(*sum)[i], v)
	}
}

func addValue(sum **float64, v *float64) {
	if v == nil {
		return
	}
	if *sum == nil {
		*sum = new(float64)
	}
	**sum += *v
}

// timeRowsOf groups the parts by topic or family: late copies first, then the largest now, then the most replicas; past
// timeRowsKept, the last row adds up the others. led says that the cells are read on the leaders only.
func timeRowsOf(parts []timePart, byFamily, led, roles bool, cols int) []ReplicaTimeRow {
	type acc struct {
		row    ReplicaTimeRow
		late   int
		leads  bool
		led    int
		topics map[string]bool
		parts  []timePart
	}
	build := func(key, kind string, parts []timePart) *acc {
		a := &acc{row: ReplicaTimeRow{Key: key, Kind: kind}, topics: map[string]bool{}, parts: parts}
		for _, p := range parts {
			a.topics[p.topic] = true
			a.row.Replicas++
			if p.leader {
				a.led++
			}
			if p.late {
				a.late++
				if p.outFrom > 0 && (a.row.OutFrom == 0 || p.outFrom < a.row.OutFrom) {
					a.row.OutFrom = p.outFrom
				}
			}
			if led && !p.leads {
				continue
			}
			a.leads = true
			addTo(&a.row.Values, p.values)
			addTo(&a.row.Before, p.before)
			addValue(&a.row.Now, p.now)
		}
		a.row.Topics = len(a.topics)
		if roles {
			a.row.Leaders = &a.led
		}
		if a.leads && a.row.Values == nil {
			a.row.Values = make([]*float64, cols)
		}
		for _, v := range a.row.Values {
			if v != nil && (a.row.Max == nil || math.Abs(*v) > *a.row.Max) {
				m := math.Abs(*v)
				a.row.Max = &m
			}
		}
		return a
	}
	kind := timeTopic
	if byFamily {
		kind = timeFamily
	}
	groups := map[string][]timePart{}
	for _, p := range parts {
		key := p.topic
		if byFamily {
			key = p.family
		}
		groups[key] = append(groups[key], p)
	}
	rows := make([]*acc, 0, len(groups))
	for key, parts := range groups {
		rows = append(rows, build(key, kind, parts))
	}
	size := func(a *acc) float64 {
		if a.row.Now == nil {
			return 0
		}
		return math.Abs(*a.row.Now)
	}
	slices.SortFunc(rows, func(a, b *acc) int {
		return cmp.Or(b.late-a.late, cmp.Compare(size(b), size(a)), b.row.Replicas-a.row.Replicas, strings.Compare(a.row.Key, b.row.Key))
	})
	if len(rows) > timeRowsKept {
		var rest []timePart
		for _, a := range rows[timeRowsKept:] {
			rest = append(rest, a.parts...)
		}
		rows = append(rows[:timeRowsKept], build("", timeOthers, rest))
	}
	out := make([]ReplicaTimeRow, len(rows))
	for i, a := range rows {
		out[i] = a.row
	}
	return out
}

var timeBroker = regexp.MustCompile(`^(?:(?:broker|br\.?)\s*)?(\d+)$`)

// replicaMatcher is the search of the tab: a topic and number (`orders/3`, `p3`), or a broker that shares the partition.
func replicaMatcher(q string, broker int32) func(topic string, p *source.Partition) bool {
	term := strings.ToLower(strings.TrimSpace(q))
	n := int64(-1)
	if m := timeBroker.FindStringSubmatch(term); m != nil {
		n, _ = strconv.ParseInt(m[1], 10, 32)
	}
	return func(topic string, p *source.Partition) bool {
		id := strconv.Itoa(int(p.ID))
		return term == "" || strings.Contains(strings.ToLower(topic)+"/"+id, term) || term == "p"+id ||
			(n >= 0 && (p.Leader == int32(n) || (int32(n) != broker && slices.Contains(p.Replicas, int32(n)))))
	}
}

// foldCells cuts the series of a kind of many partitions into cols columns of [from, to] (seconds) without keeping them: emit is
// given the cells and the present value of each key that has a series. shape, when not nil, is applied to its points first.
func (h *handlers) foldCells(ctx context.Context, c *Cluster, kind string, keys []string, from, to int64, cols int, past bool,
	shape func(key string, pts []series.Point) []series.Point, emit func(key string, cells []*float64, now *float64)) error {
	step := h.gridStep(c, kind, from)
	counter := curveKinds[kind]
	read := from
	if counter {
		read -= int64(step)
	}
	if heldKinds[kind] {
		read -= heldFor
	}
	end := frozenEnd(to, int64(step), past, h.reg.clk.Now())
	curve := h.curveCutter(ctx, c, kind, step, past)
	var key string
	var pts []series.Point
	var failed error
	flush := func() {
		if key == "" || failed != nil {
			return
		}
		if shape != nil {
			pts = shape(key, pts)
		}
		if heldKinds[kind] {
			pts = hold(pts, from, frozenEnd(to, int64(collector.StepAgg), past, h.reg.clk.Now()), holdTime(int64(step), to, end))
		}
		points, covers, err := curve(key, pts)
		if err != nil {
			failed = err
			return
		}
		emit(key, gridCellsOver(points, covers, from, to, cols, foldOf(kind, key)), presentPoint(points, to))
	}
	// The blocks of a key follow each other: its series is cut when the next one starts.
	err := c.coll.FoldSeries(ctx, kind, keys, step, read, to, func(k string, b series.Block) {
		if k != key {
			flush()
			key, pts = k, nil
		}
		pts = append(pts, b.Points(read, end)...)
	})
	if err != nil {
		return err
	}
	flush()
	return failed
}

// growthOf rebases cells on their first measure.
func growthOf(cells []*float64) []*float64 {
	out := make([]*float64, len(cells))
	var first *float64
	for i, v := range cells {
		if v == nil {
			continue
		}
		if first == nil {
			first = v
		}
		d := *v - *first
		out[i] = &d
	}
	return out
}

type replicaTimeOut struct {
	At   int64            `json:"at"`
	By   string           `json:"by"`
	From int64            `json:"from"`
	To   int64            `json:"to"`
	Cols int              `json:"cols"`
	Rows []ReplicaTimeRow `json:"rows"`
}

func (h *handlers) brokerReplicasTime(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	n, err := strconv.ParseInt(r.PathValue("broker"), 10, 32)
	if err != nil {
		h.s.Fail(w, r, api.BadRequest("the broker is a number"))
		return
	}
	id := int32(n)
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	q := r.URL.Query()
	by := cmp.Or(q.Get("by"), diag.ByDisk)
	dir, unit, cmpName := q.Get("dir"), q.Get("unit"), q.Get("cmp")
	switch {
	case by != diag.ByDisk && by != diag.ByGrowth && by != diag.ByProduced:
		h.s.Fail(w, r, api.BadRequest("by must be size, growth or produced"))
		return
	case dir != "" && !v.Live:
		h.s.Fail(w, r, api.BadRequest("dir is read in the last reading only: the history keeps no directory of a replica"))
		return
	case cmpName != "" && insideCompare[cmpName] == 0:
		h.s.Fail(w, r, api.BadRequest("cmp must be hour, day or week"))
		return
	case unit != "" && unit != "bytes":
		h.s.Fail(w, r, api.BadRequest("unit must be bytes"))
		return
	}
	cols, err := api.IntParam(r, "cols", timeCols, 1, gridMaxCols)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	day := (24 * time.Hour).Milliseconds()
	fromMs, toMs, ok := h.window(w, r, day)
	if !ok {
		return
	}
	// The period of a past date ends at it.
	if !v.Live && q.Get("to") == "" {
		toMs = v.At
		if q.Get("from") == "" {
			fromMs = toMs - day
		}
	}
	from, to := fromMs/1000, toMs/1000
	if to <= from {
		h.s.Fail(w, r, api.BadRequest("the window must last a second at least"))
		return
	}
	in, err := c.input(r.Context(), v)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	absent, found := diag.BrokerPresence(in, id)
	if !found {
		h.s.Fail(w, r, api.NotFound("unknown broker"))
		return
	}
	// A broker that is gone: what it held before it left, as on the drawing.
	held, heldAt, roles := v.Topology, v.At, !absent
	if absent {
		st, err := c.brokerStateOf(r.Context(), v, id, true, false, 0)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		if st.since > 0 {
			prior, _, err := c.hist.StateAt(r.Context(), st.since-beforeDeparture)
			if err != nil {
				h.s.Fail(w, r, err)
				return
			}
			if prior != nil {
				held, heldAt, roles = prior, st.since-beforeDeparture, true
			}
		}
	}
	var only map[string]bool
	if dir != "" {
		var known bool
		if only, known = diag.ReplicasInDir(v.Topology, id, dir); !known {
			h.s.Fail(w, r, api.BadRequest("dir is not a log directory of the broker"))
			return
		}
	}
	current := map[string]*source.Partition{}
	for i := range v.Topology.Topics {
		tp := &v.Topology.Topics[i]
		for j := range tp.Partitions {
			current[source.PartitionKey(tp.Name, tp.Partitions[j].ID)] = &tp.Partitions[j]
		}
	}
	type replica struct {
		key, topic string
		p          *source.Partition // today
		was        source.Partition
	}
	var all []replica
	topics := map[string]bool{}
	for _, tp := range held.Topics {
		for _, was := range tp.Partitions {
			key := source.PartitionKey(tp.Name, was.ID)
			p := current[key]
			if p == nil || !slices.Contains(was.Replicas, id) || (only != nil && !only[key]) {
				continue
			}
			topics[tp.Name] = true
			all = append(all, replica{key, tp.Name, p, was})
		}
	}
	// What makes the families is what the broker holds, not what the search keeps of it.
	byFamily := !q.Has("family") && len(topics) > timeCrowd
	familyOf := model.NewFamilies(c.Cfg.Families).Topic
	match := replicaMatcher(q.Get("q"), id)
	var parts []timePart
	var keys, late []string
	at := map[string]int{}
	for _, x := range all {
		family := familyOf(x.topic)
		if (q.Has("family") && family != q.Get("family")) || !match(x.topic, x.p) {
			continue
		}
		role := diag.RoleOn(&x.was, id)
		part := timePart{topic: x.topic, family: family, leader: roles && role == diag.RoleLeader,
			leads: x.p.Leader == id, late: roles && role == diag.RoleOutOfISR}
		if part.late {
			late = append(late, x.key)
		}
		at[x.key] = len(parts)
		parts = append(parts, part)
		if by != diag.ByProduced || part.leads {
			keys = append(keys, x.key)
		}
	}
	if len(late) > 0 {
		since, err := c.outSinceOf(r.Context(), heldAt, id, late)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		for key, ms := range since {
			parts[at[key]].outFrom = ms
		}
	}
	kind := collector.KindPartBytes
	var shape func(string, []series.Point) []series.Point
	if by == diag.ByProduced {
		kind = collector.KindEnd
	} else {
		earliest := from - heldFor - int64(collector.StepHour)
		if cmpName != "" {
			earliest -= int64(insideCompare[cmpName].Seconds())
		}
		count, err := c.replicaCounts(r.Context(), v.Topology, keys, earliest*1000, v.At)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		shape = func(key string, pts []series.Point) []series.Point { return perReplica(pts, key, count) }
	}
	// scale turns a cell of the series of a partition into the share of this broker.
	scale := func(key string) (float64, bool) {
		if by != diag.ByProduced || unit != "bytes" {
			return 1, true
		}
		return c.coll.PerMsg(parts[at[key]].topic)
	}
	read := func(from, to int64, past bool, put func(part *timePart, cells []*float64, now *float64)) error {
		return h.foldCells(r.Context(), c, kind, keys, from, to, cols, past, shape, func(key string, cells []*float64, now *float64) {
			k, known := scale(key)
			if !known {
				return
			}
			for _, x := range cells {
				if x != nil {
					*x *= k
				}
			}
			if now != nil {
				x := *now * k
				now = &x
			}
			if by == diag.ByGrowth {
				cells, now = growthOf(cells), nil
				for _, x := range cells {
					if x != nil {
						now = x
					}
				}
			}
			put(&parts[at[key]], cells, now)
		})
	}
	past := !v.Live
	if err := read(from, to, past, func(p *timePart, cells []*float64, now *float64) { p.values, p.now = cells, now }); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if cmpName != "" {
		d := int64(insideCompare[cmpName].Seconds())
		if err := read(from-d, to-d, true, func(p *timePart, cells []*float64, _ *float64) { p.before = cells }); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	api.WriteJSON(w, http.StatusOK, replicaTimeOut{At: v.At, By: by, From: from * 1000, To: to * 1000, Cols: cols,
		Rows: timeRowsOf(parts, byFamily, by == diag.ByProduced, roles, cols)})
}
