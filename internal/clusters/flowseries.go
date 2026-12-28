package clusters

import (
	"cmp"
	"context"
	"hash/fnv"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/series"
)

// The curves of the nodes of a flow, drawn in each of them on the period of the band (lot 3 of v28): what a topic or a family
// produces, what a group or a member reads, what a broker takes in and gives, the lag of the readers and the age of what a group has left. Each is cut into the columns
// of the period, the rate as the mean of its slots, the lag as the highest. A curve adds up series (diag.NodeSeries) and a flow reads
// them in one request, so what a request may read is bounded: past the bounds a node has a curve of its busiest series only, or none.
const (
	// flowSeriesKept is how many answers the memo keeps.
	flowSeriesKept = 32
	// flowSeriesCols bounds the columns of a curve.
	flowSeriesCols = 1000
)

// The bounds, variables so that a test lowers them.
var (
	// flowSeriesNodePairs is the most series one curve may add up.
	flowSeriesNodePairs = 200
	// flowSeriesRequest is the most series one request reads over a day or less, all its curves together: the curves with the fewest
	// series come first. A longer period reads more blocks of each series (flowSeriesBound).
	flowSeriesRequest = 1000
	// flowSeriesLeast is the fewest series a long period still reads.
	flowSeriesLeast = 250
	// flowSeriesMinPartial is the fewest series of a node worth a curve of its busiest ones.
	flowSeriesMinPartial = 10
)

// The reasons a node has no curve (FlowCurve.Na).
const (
	curveCapped = "capped" // too many series: the request is at its bound
	curveOld    = "old"    // the series of the partitions are kept 72 hours
)

// FlowCurve is a curve cut into the columns of the period: null where a column has no measure. A node that has none says why (Na),
// and a node that has too many series for its curve gives that of the busiest of them (Partial).
type FlowCurve struct {
	Cells   []*float64    `json:"cells,omitempty"`
	Na      string        `json:"na,omitempty"`
	Partial *CurvePartial `json:"partial,omitempty"`
	// Topic names, on a curve of age, the one topic that it is of; absent, it is of the whole group.
	Topic string `json:"topic,omitempty"`
}

// CurvePartial says that a curve adds up N of the Of series of its node, the busiest.
type CurvePartial struct {
	N  int `json:"n"`
	Of int `json:"of"`
}

// flowCurves is what a flow serves of the curves of its nodes, by node id: from the first column and its width, in seconds.
type flowCurves struct {
	From     int64
	Step     float64
	Produced map[string]FlowCurve
	Read     map[string]FlowCurve
	Lag      map[string]FlowCurve
	// Behind is, for a group node, the age of its oldest unread message, in seconds: the highest of each column.
	Behind map[string]FlowCurve
	// Intake is what the topics of the pairs of a group, or a family of groups, produce, set against what is read: the same pairs
	// as its Read curve. It is read after every other curve, in the room they leave, and a node that has no room for it has none
	// (Na capped) rather than the curve of some of the pairs only.
	Intake map[string]FlowCurve
}

// seriesWindow is the period of the curves, aligned to the 5 minutes of the series: [from, to) in seconds, the slot in progress left out.
type seriesWindow struct {
	from, to int64
	cols     int
}

// curveReq is one curve to draw: the series it adds up, and what is added of them while they are read.
type curveReq struct {
	id, which string // which: produced, read, lag, behind or intake
	kind      string
	step      int32
	counter   bool // a cumulated count, read as a rate
	highest   bool // the highest of the slots of a column, the mean otherwise
	parts     []diag.SeriesPart
	of        int
	topic     string // FlowCurve.Topic
	slot      int64
	sum       []float64
	present   []int32 // the series that have a measure in the slot
	starts    []int32 // the series that appear in it
}

// use is the weight of a series in a curve.
type use struct {
	req int
	w   float64
}

// flowSeriesMemo keeps the curves of the flows served lately: a flow polled every 10 s asks the same ones until the next slot of 5
// minutes is finished, and must not read the series again.
type flowSeriesMemo struct {
	mu   sync.Mutex
	m    map[uint64]*flowCurves
	keys []uint64
	hits int // the answers served from it, for the tests
}

func (m *flowSeriesMemo) get(k uint64) *flowCurves {
	m.mu.Lock()
	defer m.mu.Unlock()
	if out := m.m[k]; out != nil {
		m.hits++
		return out
	}
	return nil
}

func (m *flowSeriesMemo) put(k uint64, out *flowCurves) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.m == nil {
		m.m = map[uint64]*flowCurves{}
	}
	if _, ok := m.m[k]; !ok {
		m.keys = append(m.keys, k)
		if len(m.keys) > flowSeriesKept {
			delete(m.m, m.keys[0])
			m.keys = m.keys[1:]
		}
	}
	m.m[k] = out
}

// flowSeriesBound is the most series a request reads over a period: what it costs is the blocks it reads, a day of 5 minutes each,
// so a period of days reads fewer series than a day does, down to flowSeriesLeast.
func flowSeriesBound(w seriesWindow) int {
	blocks := int((w.to-w.from+86399)/86400) + 1 // the days it touches, one more for the day that begins before it
	return max(min(flowSeriesRequest, flowSeriesRequest*2/blocks), min(flowSeriesLeast, flowSeriesRequest))
}

// flowSeries reads the series behind the curves of the nodes of a flow and cuts them into the columns of the window. A curve that adds
// up more than flowSeriesNodePairs series, or that the request cannot read for its bound, has the busiest series it can or none.
func (c *Cluster) flowSeries(ctx context.Context, f diag.Flow, w seriesWindow) (*flowCurves, error) {
	if c.coll == nil {
		return nil, nil
	}
	nodes := f.Series()
	out := &flowCurves{From: w.from, Step: float64(w.to-w.from) / float64(w.cols), Produced: map[string]FlowCurve{}, Read: map[string]FlowCurve{}, Lag: map[string]FlowCurve{}, Behind: map[string]FlowCurve{}, Intake: map[string]FlowCurve{}}
	mine := map[string]map[string]FlowCurve{"produced": out.Produced, "read": out.Read, "lag": out.Lag, "behind": out.Behind, "intake": out.Intake}
	var reqs []*curveReq
	old := w.to-w.from > int64(72*time.Hour/time.Second)
	for id, ns := range nodes {
		if len(ns.Produced) > 0 {
			switch {
			case ns.Partition && old:
				mine["produced"][id] = FlowCurve{Na: curveOld}
			case ns.Partition:
				reqs = append(reqs, &curveReq{id: id, which: "produced", kind: collector.KindEnd, step: collector.StepCoarse, counter: true, parts: ns.Produced})
			default:
				reqs = append(reqs, &curveReq{id: id, which: "produced", kind: collector.KindTopicEnd, step: collector.StepAgg, counter: true, parts: ns.Produced})
			}
		}
		if len(ns.Read) > 0 {
			reqs = append(reqs, &curveReq{id: id, which: "read", kind: collector.KindGroupCommit, step: collector.StepAgg, counter: true, parts: ns.Read})
			if ns.Lag {
				reqs = append(reqs, &curveReq{id: id, which: "lag", kind: collector.KindGroupLag, step: collector.StepAgg, highest: true, parts: ns.Read})
			}
		}
	}
	// The curves with the fewest series first: what is over the bounds is cut to its busiest series, or left out.
	sort.Slice(reqs, func(i, j int) bool {
		a, b := reqs[i], reqs[j]
		if len(a.parts) != len(b.parts) {
			return len(a.parts) < len(b.parts)
		}
		if a.id != b.id {
			return a.id < b.id
		}
		return a.which < b.which
	})
	taken := map[string]bool{}
	bound := flowSeriesBound(w)
	// The curves of age first, one series each: the others, hundreds of series a group, would leave them none.
	kept := behindReqs(nodes, taken, bound, mine["behind"])
	for _, r := range reqs {
		r.of = len(r.parts)
		// The busiest series that fit: what is shared with a curve already taken costs nothing, the rest is counted against the room.
		room := bound - len(taken)
		fresh, n := 0, 0
		for n < len(r.parts) && n < flowSeriesNodePairs {
			cost := 0
			if !taken[r.kind+"\x00"+r.parts[n].Key] {
				cost = 1
			}
			if fresh+cost > room {
				break
			}
			fresh += cost
			n++
		}
		if n < len(r.parts) && n < flowSeriesMinPartial {
			mine[r.which][r.id] = FlowCurve{Na: curveCapped}
			continue
		}
		r.parts = r.parts[:n]
		for _, p := range r.parts {
			taken[r.kind+"\x00"+p.Key] = true
		}
		kept = append(kept, r)
	}
	kept = append(kept, c.intakeReqs(nodes, kept, taken, bound, mine["intake"])...)
	members := memberCurves(nodes, old, mine["read"], mine["lag"])
	drawn := slices.Clone(kept)
	for _, m := range members {
		drawn = append(drawn, m.read, m.lag)
	}
	key := curvesKey(w, drawn, mine["produced"], mine["intake"], mine["read"], mine["lag"], mine["behind"])
	if got := c.curves.get(key); got != nil {
		return got, nil
	}
	whole := c.windowRead(w) // before the series are read
	if err := c.readCurves(ctx, kept, w); err != nil {
		return nil, err
	}
	if err := c.readMemberCurves(ctx, members, w); err != nil {
		return nil, err
	}
	for _, r := range drawn {
		cur := FlowCurve{Cells: r.cells(w), Topic: r.topic}
		if len(r.parts) < r.of {
			cur.Partial = &CurvePartial{N: len(r.parts), Of: r.of}
		}
		mine[r.which][r.id] = cur
	}
	// An answer with no measure at all is not kept: the series may be on their way (a history being written), and the next poll reads them.
	if whole && out.hasValue() {
		c.curves.put(key, out)
	}
	return out, nil
}

// behindReqs are the curves of the age of the groups (diag.NodeSeries.Behind), one series each: that of the group, or of
// its pair with the topic zoomed. A group that does not fit has none (Na capped).
func behindReqs(nodes map[string]diag.NodeSeries, taken map[string]bool, bound int, na map[string]FlowCurve) []*curveReq {
	var out []*curveReq
	for _, id := range slices.Sorted(maps.Keys(nodes)) {
		name, topic := nodes[id].Behind, nodes[id].BehindTopic
		if name == "" {
			continue
		}
		kind, key := collector.KindGroupBehind, name
		if topic != "" {
			kind, key = collector.KindGroupPairBehind, name+"|"+topic
		}
		if len(taken) >= bound {
			na[id] = FlowCurve{Na: curveCapped, Topic: topic}
			continue
		}
		taken[kind+"\x00"+key] = true
		out = append(out, &curveReq{id: id, which: "behind", kind: kind, step: collector.StepAgg, highest: true, parts: []diag.SeriesPart{{Key: key, Weight: 1}}, of: 1, topic: topic})
	}
	return out
}

// memberCurve is the two curves of a member, what it reads and its lag, and the partitions they add up.
type memberCurve struct {
	read, lag *curveReq
	held      []diag.HeldSeries
}

// memberCurves are the curves of the members: each the sum of the series of the partitions it holds. A request reads heatMaxRead
// partitions at most, the members that hold the fewest first; one that does not fit has no curve (na capped) rather than that of
// some of its partitions. Nor has any member over a window longer than the series of the partitions are kept (old).
func memberCurves(nodes map[string]diag.NodeSeries, old bool, read, lag map[string]FlowCurve) []memberCurve {
	ids := make([]string, 0, len(nodes))
	for id, ns := range nodes {
		if len(ns.Held) > 0 {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(nodes[a].Held), len(nodes[b].Held)), cmp.Compare(a, b))
	})
	var out []memberCurve
	room := heatMaxRead
	for _, id := range ids {
		held := nodes[id].Held
		if old {
			read[id], lag[id] = FlowCurve{Na: curveOld}, FlowCurve{Na: curveOld}
			continue
		}
		if len(held) > room {
			read[id], lag[id] = FlowCurve{Na: curveCapped}, FlowCurve{Na: curveCapped}
			continue
		}
		room -= len(held)
		parts := make([]diag.SeriesPart, len(held))
		for i, h := range held {
			parts[i] = diag.SeriesPart{Key: h.Commit, Weight: 1}
		}
		out = append(out, memberCurve{
			read: &curveReq{id: id, which: "read", parts: parts, of: len(parts)},
			lag:  &curveReq{id: id, which: "lag", parts: parts, of: len(parts), highest: true},
			held: held,
		})
	}
	return out
}

// readMemberCurves reads the series of the partitions of all the members at once and adds them into the slots of their curves: the
// rate of the position for what is read, the end less the position, never under 0, for the lag.
func (c *Cluster) readMemberCurves(ctx context.Context, members []memberCurve, w seriesWindow) error {
	var ends, commits []string
	for _, m := range members {
		for _, h := range m.held {
			ends, commits = append(ends, h.End), append(commits, h.Commit)
		}
	}
	if len(commits) == 0 {
		return nil
	}
	step := collector.StepCoarse
	// A rate rests on the point before it: the window is read from one step earlier.
	first := w.from - int64(step)
	got, err := seriesByKind(ctx, c, []string{collector.KindEnd, collector.KindCommit}, [][]string{ends, commits}, step, first, w.to)
	if err != nil {
		return err
	}
	for _, m := range members {
		for _, r := range []*curveReq{m.read, m.lag} {
			r.slot = int64(step)
			n := int((w.to-w.from)/r.slot) + 2
			r.sum, r.present, r.starts = make([]float64, n), make([]int32, n), make([]int32, n)
		}
		for _, h := range m.held {
			commit := got[1][h.Commit]
			var prev series.Point
			read, late := false, false // the partition is already counted among those that exist
			points := commit.Points(first, w.to)
			tolerated := noHole(points, int64(step))
			for i, p := range points {
				if i > 0 && p.V >= prev.V && p.T >= w.from && p.T-prev.T <= tolerated {
					m.read.add(int((p.T-w.from)/m.read.slot), float64(p.V-prev.V)/float64(p.T-prev.T), &read)
				}
				prev = p
			}
			end := got[0][h.End]
			for _, p := range end.Points(w.from, w.to) {
				if at, ok := commit.At(p.T); ok {
					m.lag.add(int((p.T-w.from)/m.lag.slot), float64(max(p.V-at, 0)), &late)
				}
			}
		}
	}
	return nil
}

// add counts the measure of a series in a slot; seen says that the series already has one in an earlier slot.
func (r *curveReq) add(slot int, v float64, seen *bool) {
	r.sum[slot] += v
	r.present[slot]++
	if !*seen {
		*seen = true
		r.starts[slot]++
	}
}

// windowRead says that the collection has read a window to its end. It has not when the window ends at a date still to come (a link made
// ahead, the clock of a browser that is ahead). A cluster that replays its past (sim_replay) is asked for windows that
// end at the date of the reader, ahead of its own: what it has of them is a part, which must not be served again once the rest is there.
// The other clusters read at the date of the reader, and their windows end at a finished slot: at worst a reading in flight or a clock
// ahead leaves the last column out for the 5 minutes the key lives.
func (c *Cluster) windowRead(w seriesWindow) bool {
	if w.to > c.clk.Now().Unix() {
		return false
	}
	if _, replays := c.clk.(*clock.Scaled); !replays {
		return true
	}
	o := c.coll.Latest().Offsets
	return o != nil && o.At >= w.to*1000
}

// intakeReqs are the curves of what the topics of a group produce (diag.NodeSeries.Intake), made once every other curve is taken: the
// pairs are those of its curve of what it reads (so the figure of a node whose read curve is cut to its busiest pairs is cut to the
// same), a topic read by several of them counting once for each; the node has none when its read curve has none. They cost what the
// topic series that no curve holds yet cost, against the room that is left; a node that does not fit has none (Na capped), not the
// curve of some of its pairs only.
func (c *Cluster) intakeReqs(nodes map[string]diag.NodeSeries, kept []*curveReq, taken map[string]bool, bound int, na map[string]FlowCurve) []*curveReq {
	reads := map[string]*curveReq{}
	for _, r := range kept {
		if r.which == "read" {
			reads[r.id] = r
		}
	}
	var asked []*curveReq
	for id, ns := range nodes {
		rd := reads[id]
		if rd == nil || len(ns.Intake) == 0 {
			continue
		}
		pairs := map[string]bool{}
		for _, p := range rd.parts {
			pairs[p.Key] = true
		}
		at := map[string]int{} // the place of a topic in parts
		var parts []diag.SeriesPart
		for _, p := range ns.Intake {
			if !pairs[p.Key] {
				continue
			}
			topic := p.Key[strings.LastIndexByte(p.Key, '|')+1:]
			if i, ok := at[topic]; ok {
				parts[i].Weight += p.Weight
				parts[i].Activity = max(parts[i].Activity, p.Activity)
				continue
			}
			at[topic] = len(parts)
			parts = append(parts, diag.SeriesPart{Key: topic, Weight: p.Weight, Activity: p.Activity})
		}
		if len(parts) > 0 {
			asked = append(asked, &curveReq{id: id, which: "intake", kind: collector.KindTopicEnd, step: collector.StepAgg, counter: true, parts: parts, of: len(parts)})
		}
	}
	// The curves with the fewest series first, as for the others.
	sort.Slice(asked, func(i, j int) bool {
		a, b := asked[i], asked[j]
		if len(a.parts) != len(b.parts) {
			return len(a.parts) < len(b.parts)
		}
		return a.id < b.id
	})
	var out []*curveReq
	for _, r := range asked {
		fresh := 0
		for _, p := range r.parts {
			if !taken[r.kind+"\x00"+p.Key] {
				fresh++
			}
		}
		if len(r.parts) > flowSeriesNodePairs || len(taken)+fresh > bound {
			na[r.id] = FlowCurve{Na: curveCapped}
			continue
		}
		for _, p := range r.parts {
			taken[r.kind+"\x00"+p.Key] = true
		}
		out = append(out, r)
	}
	return out
}

// hasValue says whether any curve has a measure.
func (o *flowCurves) hasValue() bool {
	for _, m := range []map[string]FlowCurve{o.Produced, o.Read, o.Lag, o.Behind, o.Intake} {
		for _, c := range m {
			for _, v := range c.Cells {
				if v != nil {
					return true
				}
			}
		}
	}
	return false
}

// curvesKey names an answer: the window and the curves that are drawn, each with its series and their weights, whatever the order the
// series come in (the busiest first: two that change rank are still the same curve).
func curvesKey(w seriesWindow, kept []*curveReq, na ...map[string]FlowCurve) uint64 {
	h := fnv.New64a()
	h.Write([]byte(strconv.FormatInt(w.from, 10) + "," + strconv.FormatInt(w.to, 10) + "," + strconv.Itoa(w.cols)))
	for _, r := range kept {
		h.Write([]byte("|" + r.id + "|" + r.which + "|" + strconv.Itoa(r.of)))
		parts := slices.Clone(r.parts)
		slices.SortFunc(parts, func(a, b diag.SeriesPart) int { return cmp.Compare(a.Key, b.Key) })
		for _, p := range parts {
			h.Write([]byte("," + p.Key + "=" + strconv.FormatFloat(p.Weight, 'g', 6, 64)))
		}
	}
	for i, old := range na {
		for _, id := range sortedKeys(old) {
			h.Write([]byte("|" + strconv.Itoa(i) + id + old[id].Na))
		}
	}
	return h.Sum64()
}

func sortedKeys(m map[string]FlowCurve) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// readCurves reads the series of the curves by kind and adds each measure into the slots of the curves that hold it, as it is decoded:
// none of the series is kept.
func (c *Cluster) readCurves(ctx context.Context, reqs []*curveReq, w seriesWindow) error {
	type group struct {
		kind string
		step int32
	}
	type keyed struct {
		keys []string
		uses map[string][]use
	}
	groups := map[group]*keyed{}
	var order []group
	for i, r := range reqs {
		r.slot = int64(r.step)
		n := int((w.to-w.from)/r.slot) + 2
		r.sum, r.present, r.starts = make([]float64, n), make([]int32, n), make([]int32, n)
		g := group{r.kind, r.step}
		k := groups[g]
		if k == nil {
			k = &keyed{uses: map[string][]use{}}
			groups[g] = k
			order = append(order, g)
		}
		for _, p := range r.parts {
			if _, seen := k.uses[p.Key]; !seen {
				k.keys = append(k.keys, p.Key)
			}
			k.uses[p.Key] = append(k.uses[p.Key], use{i, p.Weight})
		}
	}
	fold := c.foldSeries
	if fold == nil {
		fold = c.coll.FoldSeries
	}
	for _, g := range order {
		k := groups[g]
		// A rate rests on the point before it: the window is read from one step earlier.
		var (
			current   string
			prevT     int64
			prevV     int64
			havePrev  bool
			firstSeen []bool
		)
		err := fold(ctx, g.kind, k.keys, g.step, w.from-int64(g.step), w.to, func(key string, b series.Block) {
			uses := k.uses[key]
			if key != current {
				current, havePrev = key, false
				firstSeen = make([]bool, len(uses))
			}
			step := int64(b.Step)
			for i, v := range b.Vals {
				if v == series.Missing {
					continue
				}
				t := b.Start + int64(i)*step
				if t >= w.to {
					break
				}
				val := float64(v)
				if reqs[uses[0].req].counter {
					ok := havePrev && v >= prevV && t > prevT
					rate := 0.0
					if ok {
						rate = float64(v-prevV) / float64(t-prevT)
					}
					prevT, prevV, havePrev = t, v, true
					if !ok {
						continue
					}
					val = rate
				}
				if t < w.from {
					continue
				}
				for j, u := range uses {
					r := reqs[u.req]
					sl := (t - w.from) / r.slot
					if sl < 0 || int(sl) >= len(r.sum) {
						continue
					}
					r.sum[sl] += u.w * val
					r.present[sl]++
					if !firstSeen[j] {
						firstSeen[j] = true
						r.starts[sl]++
					}
				}
			}
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// cells cuts the slots of a curve into the columns of the window: a slot has a value when every series that existed has a measure in
// it (a series that appeared during the window did not exist before), a column the mean of its slots, or the highest for a lag.
func (r *curveReq) cells(w seriesWindow) []*float64 {
	cols := w.cols
	sum, n := make([]float64, cols), make([]int, cols)
	existed := int32(0)
	for sl := range r.sum {
		existed += r.starts[sl]
		if existed == 0 || r.present[sl] != existed {
			continue
		}
		t := w.from + int64(sl)*r.slot
		if t >= w.to {
			break
		}
		col := int((t - w.from) * int64(cols) / (w.to - w.from))
		if col < 0 || col >= cols {
			continue
		}
		if r.highest {
			if n[col] == 0 || r.sum[sl] > sum[col] {
				sum[col] = r.sum[sl]
			}
		} else {
			sum[col] += r.sum[sl]
		}
		n[col]++
	}
	cells := make([]*float64, cols)
	for i := range cells {
		if n[i] == 0 {
			continue
		}
		v := sum[i]
		if !r.highest {
			v /= float64(n[i])
		}
		if math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		cells[i] = &v
	}
	return cells
}
