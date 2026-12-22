package clusters

import (
	"context"
	"sort"
	"strings"
	"time"

	"koncierge/internal/dashboard"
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
	w := waterfallOf(parent, pm.Unit, from, to, byName)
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
