package clusters

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/dashboard"
	"koncierge/internal/diag"
	"koncierge/internal/series"
)

// speedWindow is the span, in seconds, over which the speed of a counter is taken.
const speedWindow = 300

// currentValues is the present value of each object for a measure, read from the collection only: the last value of a
// gauge, the speed over the last 5 min of a counter (in the unit of /curve), the sum over the topics a group reads for a
// measure kept per group|topic, the sum over its brokers for a rack. An object with no value is not in the map.
// The values come ready to show: m.Scale, when set, is applied once, on the way out (a rack reads its brokers raw).
func (h *handlers) currentValues(ctx context.Context, c *Cluster, m dashboard.Measure, names []string) (map[string]float64, error) {
	out, err := h.rawValues(ctx, c, m, names)
	if err != nil || m.Scale == 0 || m.Scale == 1 {
		return out, err
	}
	for k, v := range out {
		out[k] = v * m.Scale
	}
	return out, nil
}

// rawValues is currentValues before the scale of the measure.
func (h *handlers) rawValues(ctx context.Context, c *Cluster, m dashboard.Measure, names []string) (map[string]float64, error) {
	if c == nil || c.coll == nil {
		return map[string]float64{}, nil
	}
	switch {
	case m.OfBroker != "":
		return h.rackValues(ctx, c, m, names)
	case m.SumPairs || m.Name == groupTopicDelay:
		return h.pairValues(ctx, c, m, names)
	case m.SumReaders:
		return h.readerValues(ctx, c, m, names)
	case m.Name == topicReaders:
		return h.readerCounts(ctx, c, names)
	case m.Object == dashboard.ObjHost:
		return h.hostValues(ctx, c, m, names)
	case m.Kind == "":
		return map[string]float64{}, nil
	}
	keys := make([]string, len(names))
	for i, n := range names {
		keys[i] = n
		if m.Suffix != "" {
			keys[i] = n + "|" + m.Suffix
		}
	}
	byKey, err := h.latestOf(ctx, c, m, keys)
	if err != nil {
		return nil, err
	}
	out := make(map[string]float64, len(names))
	for i, n := range names {
		if v, ok := byKey[keys[i]]; ok {
			out[n] = v
		}
	}
	return out, nil
}

// grouped says that the value of an object of the measure is made of several keys of the collection (the brokers of a
// rack, the pairs of a group, the items of a machine): its series is their reduction, see objectReduce.
func grouped(m dashboard.Measure) bool {
	return m.OfBroker != "" || m.SumPairs || m.SumReaders || m.Object == dashboard.ObjHost || m.Name == groupTopicDelay
}

// objectReduce is how the keys of one object fold into its value: the sum, the fold of a machine when it has one, or the
// max for the delay in time of a group (delays do not add up).
func objectReduce(m dashboard.Measure) string {
	if m.Name == groupTopicDelay {
		return "max"
	}
	if m.Fold != "" {
		return m.Fold
	}
	return "sum"
}

// latestOf is the current value of each key of the series of a measure.
func (h *handlers) latestOf(ctx context.Context, c *Cluster, m dashboard.Measure, keys []string) (map[string]float64, error) {
	// The window is read back from the last reading of the collection, not from the clock: a cluster that has been out of
	// reach for a long time still gives its last known values (the answer is dated by its own "at").
	if m.Kind == KindBrokerRate {
		return h.rateValues(ctx, c, keys)
	}
	now := h.valueClock(c)
	step := h.gridStep(c, m.Kind, now-3*speedWindow)
	from := now - 3*speedWindow
	if m.Counter {
		from -= int64(step) // the slices that give a speed when the last one is too young to
	}
	blocks, err := c.coll.SeriesOf(ctx, m.Kind, keys, step, from, now)
	if err != nil {
		return nil, err
	}
	scale := curveScale(m.Kind)
	// The age of an agent is counted from the clock, not from the last reading of the cluster that the window leans on.
	agent, now0 := m.Kind == collector.KindBrokerMetric || m.Kind == collector.KindHostMetric, h.reg.clk.Now().Unix()
	out := make(map[string]float64, len(keys))
	dates := map[[2]int64]*relTimes{}
	for key, b := range blocks {
		pts := b.Points(from, now)
		if len(pts) == 0 {
			continue
		}
		last := pts[len(pts)-1]
		if agent && now0-last.T >= presentAgentWithin(int64(step)) {
			continue // an agent that has said nothing for two minutes is not saying the present
		}
		if !m.Counter {
			out[key] = float64(last.V) / scale
			continue
		}
		v, ok, err := h.counterSpeed(ctx, c, pts, step, dates)
		if err != nil {
			return nil, err
		}
		if ok {
			out[key] = v / scale
		}
	}
	// A delay keeps the highest of its slice: its current value is the last measure.
	for key, v := range c.coll.BehindNow(m.Kind, keys) {
		if _, ok := out[key]; ok {
			out[key] = float64(v)
		}
	}
	return out, nil
}

// counterSpeed is the current speed of a counter. Its last slice of 5 min holds the last measure taken in it, a few cycles
// perhaps: as in curve, the speed is that of the time between the captures of the last two slices, or of the two before
// them when these are too close. The dates of the captures are the same for every key: read once, kept in dates. With no
// dates, the slice in progress is left out and the others are taken as whole.
func (h *handlers) counterSpeed(ctx context.Context, c *Cluster, pts []series.Point, step int32, dates map[[2]int64]*relTimes) (float64, bool, error) {
	for n := len(pts); step == collector.StepAgg && n >= 2; n = len(pts) {
		prev, last := pts[n-2], pts[n-1]
		if last.V < prev.V {
			return 0, false, nil
		}
		slots := [2]int64{prev.T, last.T}
		times, known := dates[slots]
		if !known {
			var err error
			if times, err = c.readTimes(ctx, slots[:]); err != nil {
				return 0, false, err
			}
			dates[slots] = times
		}
		if open := openSpeed(prev, last, times); open != nil {
			return open.V, true, nil
		}
		dated := times != nil && times.at[0] != series.Missing && times.at[1] != series.Missing
		if !dated && last.T+int64(step) <= h.reg.clk.Now().Unix() {
			break
		}
		pts = pts[:n-1]
	}
	v, ok := speedOf(pts)
	return v, ok, nil
}

// speedOf is the rise per second of a counter between its last point and the oldest one within 5 min of it (the one
// before the last when it stands alone); not given for a counter that went back, nor over a hole of the collection.
func speedOf(pts []series.Point) (float64, bool) {
	last := pts[len(pts)-1]
	first := -1
	for i := range pts[:len(pts)-1] {
		if pts[i].T >= last.T-speedWindow {
			first = i
			break
		}
	}
	if first < 0 {
		if len(pts) < 2 {
			return 0, false
		}
		first = len(pts) - 2
	}
	a := pts[first]
	if last.T <= a.T || last.V < a.V || last.T-a.T > noHole(pts, speedWindow) {
		return 0, false
	}
	return float64(last.V-a.V) / float64(last.T-a.T), true
}

// groupTopics are the topics each group reads, sorted: those it commits on and those its members are assigned.
func groupTopics(c *Cluster, groups []string) map[string][]string {
	snap := c.coll.Latest()
	out := map[string][]string{}
	for _, g := range groups {
		set := map[string]bool{}
		if snap.Offsets != nil {
			for t := range snap.Offsets.Commits[g] {
				set[t] = true
			}
		}
		if snap.Topology != nil {
			if grp := snap.Topology.Group(g); grp != nil {
				for _, mb := range grp.Members {
					for t := range mb.Assigned {
						set[t] = true
					}
				}
			}
		}
		for t := range set {
			out[g] = append(out[g], t)
		}
		sort.Strings(out[g])
	}
	return out
}

// groupTopicDelay is the delay in time of a group: the worst of its pairs group|topic, not their sum.
const groupTopicDelay = "group_topic_delay"

// isPairName says whether a name with a "|" is a pair "group|topic": a consumer group may hold a "|" in its name, and is then a group.
func isPairName(c *Cluster, n string) bool {
	if !strings.Contains(n, "|") {
		return false
	}
	return pairNamed(c.coll.Latest(), n)
}

// pairNamed is isPairName over a reading already made, for a name with a "|".
func pairNamed(snap collector.Snapshot, n string) bool {
	if snap.Offsets != nil {
		if _, ok := snap.Offsets.Commits[n]; ok {
			return false
		}
	}
	return snap.Topology == nil || snap.Topology.Group(n) == nil
}

// pairValues sums, for each group, the measure over the pairs group|topic that its commits name; the delay in time of a
// group is the largest of its pairs, since delays in time do not add up.
func (h *handlers) pairValues(ctx context.Context, c *Cluster, m dashboard.Measure, groups []string) (map[string]float64, error) {
	snap := c.coll.Latest()
	var keys []string
	owner := map[string][]string{} // a key may be a pair asked for by its name and one of a group asked for as well
	add := func(k, g string) {
		if slices.Contains(owner[k], g) {
			return // a group asked for twice counts once
		}
		if _, ok := owner[k]; !ok {
			keys = append(keys, k)
		}
		owner[k] = append(owner[k], g)
	}
	for _, g := range groups {
		if snap.Offsets == nil {
			break
		}
		// a name the drawing gave to a pair group|topic is the pair itself
		if i := strings.LastIndex(g, "|"); i > 0 && pairNamed(snap, g) {
			if _, ok := snap.Offsets.Commits[g[:i]][g[i+1:]]; ok {
				add(g, g)
				continue
			}
		}
		for topic := range snap.Offsets.Commits[g] {
			add(g+"|"+topic, g)
		}
	}
	byKey, err := h.latestOf(ctx, c, m, keys)
	if err != nil {
		return nil, err
	}
	out := map[string]float64{}
	for k, v := range byKey {
		for _, g := range owner[k] {
			if m.Name == groupTopicDelay {
				if cur, ok := out[g]; !ok || v > cur {
					out[g] = v
				}
				continue
			}
			out[g] += v
		}
	}
	return out, nil
}

// topicReaders is the measure that counts the groups that read a topic, from the diagnosis, at the present only.
const topicReaders = "topic_readers"

// readerPairs are the group|topic pairs that the commits name for each of the topics, in the order of the groups.
func readerPairs(c *Cluster, topics []string) map[string][]string {
	out := map[string][]string{}
	snap := c.coll.Latest()
	if snap.Offsets == nil {
		return out
	}
	groups := make([]string, 0, len(snap.Offsets.Commits))
	for g := range snap.Offsets.Commits {
		groups = append(groups, g)
	}
	sort.Strings(groups)
	for _, t := range topics {
		for _, g := range groups {
			if _, ok := snap.Offsets.Commits[g][t]; ok {
				out[t] = append(out[t], g+"|"+t)
			}
		}
	}
	return out
}

// readerValues sums, for each topic, the measure over the pairs group|topic of the groups that read it.
func (h *handlers) readerValues(ctx context.Context, c *Cluster, m dashboard.Measure, topics []string) (map[string]float64, error) {
	pairs := readerPairs(c, topics)
	var keys []string
	owner := map[string]string{}
	for t, ks := range pairs {
		for _, k := range ks {
			keys = append(keys, k)
			owner[k] = t
		}
	}
	byKey, err := h.latestOf(ctx, c, m, keys)
	if err != nil {
		return nil, err
	}
	out := map[string]float64{}
	for k, v := range byKey {
		out[owner[k]] += v
	}
	return out, nil
}

// readerCounts is the number of groups that read each topic, as the diagnosis counts them; a topic the collection does
// not know is absent.
func (h *handlers) readerCounts(ctx context.Context, c *Cluster, topics []string) (map[string]float64, error) {
	out := map[string]float64{}
	snap := c.coll.Latest()
	if snap.Topology == nil {
		return out, nil
	}
	in, err := c.input(ctx, &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap})
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, t := range snap.Topology.TopicNames() {
		known[t] = true
	}
	for _, t := range topics {
		if known[t] {
			out[t] = float64(len(diag.TopicReaders(in, t)))
		}
	}
	return out, nil
}

// hostItemKeys are the keys of the series of a metric of each of the machines: one per item (mount point, disk,
// interface) of its last reading, in the order of the items. A machine with no reading has none.
func hostItemKeys(c *Cluster, metric string, hosts []string) map[string][]string {
	want := map[string]bool{}
	for _, n := range hosts {
		want[n] = true
	}
	out := map[string][]string{}
	for _, ha := range c.coll.Agents().Hosts {
		if !want[ha.Name] {
			continue
		}
		var items []string
		for k := range ha.Values {
			if string(k.Metric) == metric {
				items = append(items, k.Item)
			}
		}
		sort.Strings(items)
		for _, it := range items {
			out[ha.Name] = append(out[ha.Name], ha.Name+"|"+metric+"|"+it)
		}
	}
	return out
}

// hostValues folds, for each machine, the present value of its items (m.Fold: the sum or the maximum).
func (h *handlers) hostValues(ctx context.Context, c *Cluster, m dashboard.Measure, hosts []string) (map[string]float64, error) {
	keysOf := hostItemKeys(c, m.Suffix, hosts)
	var keys []string
	owner := map[string]string{}
	for n, ks := range keysOf {
		for _, k := range ks {
			keys = append(keys, k)
			owner[k] = n
		}
	}
	byKey, err := h.latestOf(ctx, c, m, keys)
	if err != nil {
		return nil, err
	}
	reduce := objectReduce(m)
	out := map[string]float64{}
	for _, k := range keys { // in the order of the items, so that the fold does not depend on the map
		if v, ok := byKey[k]; ok {
			cur, seen := out[owner[k]]
			var p *float64
			if seen {
				p = &cur
			}
			out[owner[k]] = foldValue(reduce, p, v)
		}
	}
	return out, nil
}

// brokersByRack are the ids of the brokers of each rack of the map: a stopped broker stays in its own, which still holds its data.
func brokersByRack(c *Cluster) map[string][]int32 {
	snap := c.coll.Latest()
	if snap.Topology == nil {
		return nil
	}
	in := diag.Input{Topology: snap.Topology, Hosts: c.Cfg.Hosts}
	if c.hist != nil {
		// On an error the stopped brokers are of no rack: the sum of a rack is that of the listed ones.
		in.Known, _ = c.hist.KnownBrokers(context.Background(), snap.Topology.At)
	}
	return diag.BrokersByRack(in)
}

// rackMembers are the ids of the brokers of each of the racks (a rack that does not exist is not in the map).
func rackMembers(c *Cluster, racks []string) map[string][]string {
	members, byRack := map[string][]string{}, brokersByRack(c)
	for _, r := range racks {
		if members[r] != nil {
			continue
		}
		for _, id := range byRack[r] {
			members[r] = append(members[r], strconv.Itoa(int(id)))
		}
	}
	return members
}

// clusterMembers are the ids of all the brokers of the cluster, those of its racks, for each of the names of a cluster.
func clusterMembers(c *Cluster, names []string) map[string][]string {
	var all []int32
	for _, ids := range brokersByRack(c) {
		all = append(all, ids...)
	}
	slices.Sort(all)
	members := map[string][]string{}
	for _, n := range names {
		if members[n] != nil {
			continue
		}
		for _, id := range all {
			members[n] = append(members[n], strconv.Itoa(int(id)))
		}
	}
	return members
}

// rackValues sums, for each rack or cluster, the measure of its brokers.
func (h *handlers) rackValues(ctx context.Context, c *Cluster, m dashboard.Measure, racks []string) (map[string]float64, error) {
	bm, ok := dashboard.MeasureByName(m.OfBroker)
	if !ok {
		return nil, fmt.Errorf("measure %s: unknown broker measure %s", m.Name, m.OfBroker)
	}
	members := rackMembers(c, racks)
	if m.Object == dashboard.ObjCluster {
		members = clusterMembers(c, racks)
	}
	var ids []string
	for _, bs := range members {
		ids = append(ids, bs...)
	}
	vals, err := h.rawValues(ctx, c, bm, ids)
	if err != nil {
		return nil, err
	}
	out := map[string]float64{}
	for r, bs := range members {
		for _, id := range bs {
			if v, ok := vals[id]; ok {
				out[r] += v
			}
		}
	}
	return out, nil
}

// growthOf is the signed growth, in bytes, of the size of each topic over [from, to] (seconds): the last size of the window
// minus the last one known before it (the first of the window when there is none), as in the growth grid. A topic with no
// point in the window is absent.
func (h *handlers) growthOf(ctx context.Context, c *Cluster, names []string, from, to int64) (map[string]float64, error) {
	if c == nil || c.coll == nil || len(names) == 0 || to <= from {
		return map[string]float64{}, nil
	}
	blocks, err := c.coll.SeriesOf(ctx, collector.KindTopicBytes, names, collector.StepAgg, from, to)
	if err != nil {
		return nil, err
	}
	out := make(map[string]float64, len(blocks))
	for name, b := range blocks {
		cells, has := growthCells(b.Points(from, to), from, to, 1)
		if len(has) == 1 && has[0] {
			out[name] = cells[0]
		}
	}
	return out, nil
}

// rankNames puts the names in decreasing order of their value, equal ones (and those with no value, last) by name.
func rankNames(names []string, vals map[string]float64) []string {
	return rankNamesBy(names, vals, false)
}

// rankNamesBy is rankNames with the worst value first: the lowest when low says the measure is bad when it falls.
func rankNamesBy(names []string, vals map[string]float64, low bool) []string {
	out := append([]string{}, names...)
	sort.SliceStable(out, func(i, j int) bool {
		a, aok := vals[out[i]]
		b, bok := vals[out[j]]
		switch {
		case aok != bok:
			return aok
		case a != b:
			return (a > b) != low
		}
		return out[i] < out[j]
	})
	return out
}

// topOf resolves a top: all the objects of the kind of the block, ranked by its Select.By, the first N kept.
func (h *handlers) topOf(ctx context.Context, c *Cluster, snap collector.Snapshot, b dashboard.Block) ([]string, error) {
	if b.Select.By == dashboard.TopicGrowth {
		all := existingNames(c, snap, b.Object)
		now := h.reg.clk.Now().Unix()
		// The catalogue refuses "now" for this measure; should one arrive anyway, it reads 24 h.
		span := int64(dashboard.WindowLen(b.Window) / time.Second)
		if span == 0 {
			span = 24 * 3600
		}
		vals, err := h.growthOf(ctx, c, all, now-span, now)
		if err != nil {
			return nil, err
		}
		ranked := rankNames(all, vals)
		if b.Select.N > 0 && len(ranked) > b.Select.N {
			ranked = ranked[:b.Select.N]
		}
		return ranked, nil
	}
	m, ok := dashboard.MeasureByName(b.Select.By)
	if !ok {
		return nil, fmt.Errorf("unknown measure %q to rank by", b.Select.By)
	}
	all := existingNames(c, snap, b.Object)
	vals, err := h.currentValues(ctx, c, m, all)
	if err != nil {
		return nil, err
	}
	ranked := rankNamesBy(all, vals, dashboard.Peak(m.Name) == "down")
	if b.Select.N > 0 && len(ranked) > b.Select.N {
		ranked = ranked[:b.Select.N]
	}
	return ranked, nil
}

// capNames keeps the first names, by the measure of the block, when they are more than its form draws, and says how
// many it set aside (the "+ N others" of the drawing). A sum or a maximum folds all of them.
func (h *handlers) capNames(ctx context.Context, c *Cluster, b dashboard.Block, names []string) (kept []string, more int, err error) {
	f, ok := dashboard.FormByName(b.Form)
	if !ok || b.Reduce == "sum" || b.Reduce == "max" || len(names) <= f.MaxObjects {
		return names, 0, nil
	}
	m, ok := dashboard.MeasureByName(b.Measure)
	if !ok {
		return names[:f.MaxObjects], len(names) - f.MaxObjects, nil
	}
	vals, err := h.valuesOf(ctx, c, b, m, names)
	if err != nil {
		return nil, 0, err
	}
	return rankNamesBy(names, vals, dashboard.Peak(m.Name) == "down")[:f.MaxObjects], len(names) - f.MaxObjects, nil
}
