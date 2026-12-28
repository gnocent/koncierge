package clusters

import (
	"context"
	"slices"
	"sort"
	"strings"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/dashboard"
	"koncierge/internal/store"
)

// dashWaterfallNamed is the number of children a waterfall names; the others are summed.
const dashWaterfallNamed = 5

// dashWaterfallSpan is the length of the first and of the last stretch, whose mean of each child gives the start and the
// end of the parent.
const dashWaterfallSpan = int64(time.Hour / time.Second)

// dashWaterfall answers a block of the form waterfall: its parent (the first object of the block) goes from the sum of the
// means of its children over the first hour of the window to that over the last hour, by the steps of its children.
func (h *handlers) dashWaterfall(ctx context.Context, c *Cluster, b dashboard.Block, see bool, out blockData) (blockData, error) {
	out.Waterfall = &waterfallData{Steps: []waterfallStep{}}
	pm, ok := dashboard.MeasureByName(b.Measure)
	cm, okc := dashboard.WaterfallChildren[b.Measure]
	if !ok || !okc || c.coll == nil {
		return out, nil
	}
	out.Waterfall.Parent, out.Waterfall.Unit = "", pm.Unit
	names, _, _, err := h.resolveRender(ctx, b)
	if err != nil {
		return out, err
	}
	if len(names) == 0 {
		return out, nil
	}
	parent := names[0]
	out.Waterfall.Parent = parent
	child, ok := dashboard.MeasureByName(cm.Measure)
	if !ok {
		return out, nil
	}
	kind, keys, labels := waterfallChildren(c, b.Measure, child, parent)
	span := dashboard.WindowLen(b.Window)
	if span == 0 {
		span = time.Hour
	}
	to := h.reg.clk.Now().Unix()
	from := to - int64(span/time.Second)
	stillThere := map[string]bool{}
	for _, l := range labels {
		stillThere[l] = true
	}
	if b.Measure == "cluster_size" || b.Measure == "cluster_lag" {
		// the topics and groups deleted in the window had a share at its start
		gone, err := h.seriesNamesIn(ctx, c, child, kind, from, to)
		if err != nil {
			return out, err
		}
		keys, labels = withGone(child, keys, labels, gone)
	}
	if len(keys) == 0 {
		return out, nil
	}
	got, err := waterfallSeries(from, to, func(f, t int64) (map[string][]CurvePoint, error) {
		return h.blockSeriesScaled(ctx, c, kind, keys, "each", f, t, false, child.Scale)
	})
	if err != nil {
		return out, err
	}
	byName := make(map[string][]CurvePoint, len(keys))
	for i, k := range keys {
		byName[labels[i]] = got[k]
	}
	if b.Measure == "rack_disk" || b.Measure == "cluster_size" {
		// a stopped broker still holds its data, and a topic with a copy on it is still there: each keeps the last size it
		// was seen with. A topic that left the topology does leave.
		keyOf := make(map[string]string, len(labels))
		for i, l := range labels {
			keyOf[l] = keys[i]
		}
		byKey := make(map[string][]CurvePoint, len(byName))
		for name, pts := range byName {
			if b.Measure == "cluster_size" && !stillThere[name] {
				continue
			}
			byKey[keyOf[name]] = pts
		}
		if err := h.keepLastSizes(ctx, c, kind, child.Scale, from, to, byKey); err != nil {
			return out, err
		}
		for name := range byName {
			if pts, ok := byKey[keyOf[name]]; ok {
				byName[name] = pts
			}
		}
	}
	w := waterfallOf(parent, pm.Unit, from, to, byName)
	if b.Measure == "cluster_size" && w.Start != nil {
		if err := h.waterfallOther(ctx, c, &w, parent, from, to); err != nil {
			return out, err
		}
	}
	w.Child = cm.Object
	out.Waterfall = &w
	return out, nil
}

// waterfallSeries reads only the first and the last hour of [from, to] with read, each over its own range so that its
// points are as fine as the hour is short, and joins them by key.
func waterfallSeries(from, to int64, read func(from, to int64) (map[string][]CurvePoint, error)) (map[string][]CurvePoint, error) {
	first, err := read(from, from+dashWaterfallSpan)
	if err != nil {
		return nil, err
	}
	last, err := read(to-dashWaterfallSpan, to)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]CurvePoint, len(first))
	for k, pts := range first {
		out[k] = pts
	}
	for k, pts := range last {
		seen := make(map[int64]bool, len(out[k]))
		for _, p := range out[k] {
			seen[p.T] = true
		}
		for _, p := range pts {
			if !seen[p.T] { // the two hours overlap on a short window
				out[k] = append(out[k], p)
			}
		}
	}
	return out, nil
}

// waterfallChildren are the kind of the series of the children of a parent, the key of each and its name, by the table
// of the couples of the catalogue.
func waterfallChildren(c *Cluster, parentMeasure string, child dashboard.Measure, parent string) (kind string, keys, labels []string) {
	snap := c.coll.Latest()
	switch parentMeasure {
	case "cluster_rate", "rack_in", "rack_out", "rack_disk":
		pm, _ := dashboard.MeasureByName(parentMeasure)
		members := rackMembers(c, []string{parent})
		if pm.Object == dashboard.ObjCluster {
			members = clusterMembers(c, []string{parent})
		}
		for _, id := range members[parent] {
			keys = append(keys, seriesKey(child, id))
			labels = append(labels, id)
		}
	case "cluster_size":
		if snap.Topology != nil {
			for _, t := range snap.Topology.TopicNames() {
				keys = append(keys, seriesKey(child, t))
				labels = append(labels, t)
			}
		}
	case "cluster_lag":
		if snap.Topology != nil {
			for _, g := range snap.Topology.GroupNames() {
				keys = append(keys, seriesKey(child, g))
				labels = append(labels, g)
			}
		}
	case "group_lag":
		// the pairs group|topic of the group, in the kind the readers of a topic are read in
		pair, _ := dashboard.MeasureByName("topic_readers_lag")
		kind = pair.Kind
		for _, t := range groupTopics(c, []string{parent})[parent] {
			keys = append(keys, parent+"|"+t)
			labels = append(labels, t)
		}
		return kind, keys, labels
	case "topic_readers_lag":
		pair, _ := dashboard.MeasureByName(parentMeasure)
		kind = pair.Kind
		for _, k := range readerPairs(c, []string{parent})[parent] {
			keys = append(keys, k)
			labels = append(labels, strings.TrimSuffix(k, "|"+parent))
		}
		return kind, keys, labels
	}
	return child.Kind, keys, labels
}

// waterfallOf is the waterfall of a parent over [from, to] (seconds) from the series of its children: start and end are
// the sums of their means over the first and the last hour, a child that has no point in either is left out, one that
// has none in the first hour starts at 0 and one that has none in the last ends at 0. With no point in the first hour at
// all the block is empty. The five largest steps by absolute value (then by name) are named, the others summed.
func waterfallOf(parent, unit string, from, to int64, byName map[string][]CurvePoint) waterfallData {
	w := waterfallData{Parent: parent, Unit: unit, Steps: []waterfallStep{}}
	type step struct {
		name       string
		first, end float64
	}
	var steps []step
	started := false
	for name, pts := range byName {
		var fs, fn, ls, ln float64
		for _, p := range pts {
			switch {
			case p.T >= from && p.T < from+dashWaterfallSpan:
				fs += p.V
				fn++
			case p.T > to-dashWaterfallSpan && p.T <= to:
				ls += p.V
				ln++
			}
		}
		if fn == 0 && ln == 0 {
			continue
		}
		s := step{name: name}
		if fn > 0 {
			s.first = fs / fn
			started = true
		}
		if ln > 0 {
			s.end = ls / ln
		}
		steps = append(steps, s)
	}
	if !started {
		return w
	}
	sort.Slice(steps, func(i, j int) bool {
		a, b := steps[i].end-steps[i].first, steps[j].end-steps[j].first
		if a < 0 {
			a = -a
		}
		if b < 0 {
			b = -b
		}
		if a != b {
			return a > b
		}
		return steps[i].name < steps[j].name
	})
	start, end := 0.0, 0.0
	w.Start, w.End = &start, &end
	for i, s := range steps {
		start += s.first
		end += s.end
		d := s.end - s.first
		if i < dashWaterfallNamed {
			w.Steps = append(w.Steps, waterfallStep{Name: s.name, Delta: d})
			continue
		}
		w.Others++
		w.OthersDelta += d
	}
	return w
}

// withGone adds to the keys of the children those of the names the series knew in the window and that are not there any
// more (a topic or a group deleted): they started with a share and end at 0.
func withGone(child dashboard.Measure, keys, labels, seen []string) ([]string, []string) {
	have := make(map[string]bool, len(labels))
	for _, l := range labels {
		have[l] = true
	}
	for _, n := range seen {
		if !have[n] {
			keys, labels = append(keys, seriesKey(child, n)), append(labels, n)
			have[n] = true
		}
	}
	return keys, labels
}

// seriesNamesIn are the names (without the suffix of the measure) that have a series of this kind in [from, to].
func (h *handlers) seriesNamesIn(ctx context.Context, c *Cluster, child dashboard.Measure, kind string, from, to int64) ([]string, error) {
	var names []string
	err := c.hist.EachSeriesBlockUnder(ctx, kind, "", h.gridStep(c, kind, from), from, to, func(k store.SeriesBlock) error {
		if n := k.Key; child.Suffix == "" {
			names = append(names, n)
		} else if n, ok := strings.CutSuffix(n, "|"+child.Suffix); ok {
			names = append(names, n)
		}
		return nil
	})
	slices.Sort(names)
	return slices.Compact(names), err
}

// keepLastSize gives a series that has points in the first hour of the window and none in the last the last one it has,
// dated at the end: what a stopped broker holds does not leave with it.
func (h *handlers) keepLastSize(ctx context.Context, c *Cluster, kind, key string, scale float64, from, to int64, pts []CurvePoint) ([]CurvePoint, error) {
	byKey := map[string][]CurvePoint{key: pts}
	err := h.keepLastSizes(ctx, c, kind, scale, from, to, byKey)
	return byKey[key], err
}

// keepLastSizes is keepLastSize for the series of byKey, replaced in it; the whole window is read once for all the keys
// that need it, not once for each.
func (h *handlers) keepLastSizes(ctx context.Context, c *Cluster, kind string, scale float64, from, to int64, byKey map[string][]CurvePoint) error {
	var need []string
	for key, pts := range byKey {
		var first, last bool
		for _, p := range pts {
			first = first || p.T < from+dashWaterfallSpan
			last = last || p.T > to-dashWaterfallSpan
		}
		if first && !last {
			need = append(need, key)
		}
	}
	if len(need) == 0 {
		return nil
	}
	whole, err := h.blockSeriesScaled(ctx, c, kind, need, "each", from, to, false, scale)
	if err != nil {
		return err
	}
	for _, key := range need {
		if w := whole[key]; len(w) > 0 {
			byKey[key] = append(byKey[key], CurvePoint{T: to, V: w[len(w)-1].V})
		}
	}
	return nil
}

// waterfallOther sets the start and the end of the waterfall of the size of a cluster at those of the disks (what the
// brokers hold), and says apart what the topics do not explain (Rest).
func (h *handlers) waterfallOther(ctx context.Context, c *Cluster, w *waterfallData, cluster string, from, to int64) error {
	bd, ok := dashboard.MeasureByName("broker_disk")
	if !ok {
		return nil
	}
	var keys []string
	for _, id := range clusterMembers(c, []string{cluster})[cluster] {
		keys = append(keys, seriesKey(bd, id))
	}
	if len(keys) == 0 {
		return nil
	}
	got, err := waterfallSeries(from, to, func(f, t int64) (map[string][]CurvePoint, error) {
		return h.blockSeriesScaled(ctx, c, collector.KindBrokerDisk, keys, "each", f, t, false, bd.Scale)
	})
	if err != nil {
		return err
	}
	// a stopped broker keeps the last size it was seen with: the sum is of the means of the brokers, none left out
	disks := waterfallData{Unit: w.Unit}
	var start, end float64
	have := false
	for _, k := range keys {
		pts, err := h.keepLastSize(ctx, c, collector.KindBrokerDisk, k, bd.Scale, from, to, got[k])
		if err != nil {
			return err
		}
		one := waterfallOf(cluster, w.Unit, from, to, map[string][]CurvePoint{"disk": pts})
		if one.Start == nil {
			continue
		}
		start, end, have = start+*one.Start, end+*one.End, true
	}
	if !have {
		return nil
	}
	disks.Start, disks.End = &start, &end
	if d := (*disks.End - *disks.Start) - (*w.End - *w.Start); d > 1e-9 || d < -1e-9 {
		w.Rest = d
	}
	*w.Start, *w.End = *disks.Start, *disks.End
	return nil
}
