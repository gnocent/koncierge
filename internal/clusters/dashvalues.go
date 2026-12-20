package clusters

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/dashboard"
	"koncierge/internal/series"
)

// speedWindow is the span, in seconds, over which the speed of a counter is taken.
const speedWindow = 300

// currentValues is the present value of each object for a measure, read from the collection only: the last value of a
// gauge, the speed over the last 5 min of a counter (in the unit of /curve), the sum over the topics a group reads for a
// measure kept per group|topic, the sum over its brokers for a rack. An object with no value is not in the map.
func (h *handlers) currentValues(ctx context.Context, c *Cluster, m dashboard.Measure, names []string) (map[string]float64, error) {
	if c == nil || c.coll == nil {
		return map[string]float64{}, nil
	}
	switch {
	case m.OfBroker != "":
		return h.rackValues(ctx, c, m, names)
	case m.SumPairs:
		return h.pairValues(ctx, c, m, names)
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

// latestOf is the current value of each key of the series of a measure.
func (h *handlers) latestOf(ctx context.Context, c *Cluster, m dashboard.Measure, keys []string) (map[string]float64, error) {
	// The window is read back from the last reading of the collection, not from the clock: a cluster that has been out of
	// reach for a long time still gives its last known values (the answer is dated by its own "at").
	now := h.reg.clk.Now().Unix()
	if snap := c.coll.Latest(); snap.Topology != nil && snap.Topology.At > 0 && snap.Topology.At/1000 < now {
		now = snap.Topology.At/1000 + speedWindow
	}
	step := h.gridStep(c, m.Kind, now-3*speedWindow)
	from := now - 3*speedWindow
	blocks, err := c.coll.SeriesOf(ctx, m.Kind, keys, step, from, now)
	if err != nil {
		return nil, err
	}
	scale := curveScale(m.Kind)
	out := make(map[string]float64, len(keys))
	for key, b := range blocks {
		pts := b.Points(from, now)
		if len(pts) == 0 {
			continue
		}
		last := pts[len(pts)-1]
		if !m.Counter {
			out[key] = float64(last.V) / scale
			continue
		}
		if v, ok := speedOf(pts); ok {
			out[key] = v / scale
		}
	}
	return out, nil
}

// speedOf is the rise per second of a counter between its last point and the oldest one within 5 min of it (the one
// before the last when it stands alone); not given for a counter that went back.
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
	if last.T <= a.T || last.V < a.V {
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

// pairValues sums, for each group, the measure over the pairs group|topic that its commits name.
func (h *handlers) pairValues(ctx context.Context, c *Cluster, m dashboard.Measure, groups []string) (map[string]float64, error) {
	snap := c.coll.Latest()
	var keys []string
	owner := map[string]string{}
	for _, g := range groups {
		if snap.Offsets == nil {
			break
		}
		for topic := range snap.Offsets.Commits[g] {
			k := g + "|" + topic
			keys = append(keys, k)
			owner[k] = g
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

// rackMembers are the ids of the brokers of each of the racks (a rack that does not exist is not in the map).
func rackMembers(c *Cluster, racks []string) map[string][]string {
	snap := c.coll.Latest()
	members := map[string][]string{}
	if snap.Topology == nil {
		return members
	}
	want := map[string]bool{}
	for _, r := range racks {
		want[r] = true
	}
	for _, r := range layoutWith(snap.Topology, c.Cfg.Hosts, snap.Stale).Racks {
		if !want[r.Name] {
			continue
		}
		for _, mc := range r.Machines {
			for _, b := range mc.Brokers {
				members[r.Name] = append(members[r.Name], strconv.Itoa(int(b.ID)))
			}
		}
	}
	return members
}

// rackValues sums, for each rack, the measure of its brokers.
func (h *handlers) rackValues(ctx context.Context, c *Cluster, m dashboard.Measure, racks []string) (map[string]float64, error) {
	bm, ok := dashboard.MeasureByName(m.OfBroker)
	if !ok {
		return nil, fmt.Errorf("measure %s: unknown broker measure %s", m.Name, m.OfBroker)
	}
	members := rackMembers(c, racks)
	var ids []string
	for _, bs := range members {
		ids = append(ids, bs...)
	}
	vals, err := h.currentValues(ctx, c, bm, ids)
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
	out := append([]string{}, names...)
	sort.SliceStable(out, func(i, j int) bool {
		a, aok := vals[out[i]]
		b, bok := vals[out[j]]
		switch {
		case aok != bok:
			return aok
		case a != b:
			return a > b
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
	ranked := rankNames(all, vals)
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
	return rankNames(names, vals)[:f.MaxObjects], len(names) - f.MaxObjects, nil
}
