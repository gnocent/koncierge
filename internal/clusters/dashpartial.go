package clusters

import (
	"context"
	"slices"
	"strings"

	"koncierge/internal/collector"
	"koncierge/internal/dashboard"
	"koncierge/internal/series"
)

// A sum or a maximum over brokers or machines says where it does not count them all, so that a dip is not read as real.
// A broker is stopped, as the collection tells it (collector/marks.go), when it has its replicas out of the ISR and no
// count of replicas: it has no traffic, which leaves a total of traffic whole, but still holds its data.

// dataCount says how many of the members folded in a sum or a maximum have a measure, and how many are stopped.
type dataCount struct {
	Measured int `json:"measured"`
	Of       int `json:"of"`
	Stopped  int `json:"stopped"`
}

// dataPartial is an incomplete slice of a folded curve; T is in the unit of the points.
type dataPartial struct {
	T int64 `json:"t"`
	dataCount
}

// whole says that nothing is missing from the total of the measure.
func (n dataCount) whole(m dashboard.Measure) bool {
	if m.Family == dashboard.FamTraffic {
		return n.Measured+n.Stopped == n.Of
	}
	return n.Measured == n.Of
}

// partialSlices are the points that count fewer than all the members, seen giving the slices where each one is measured.
func partialSlices(points []CurvePoint, members []string, seen map[string]map[int64]bool) []dataPartial {
	var out []dataPartial
	for _, p := range points {
		n := 0
		for _, k := range members {
			if seen[k][p.T] {
				n++
			}
		}
		if n < len(members) {
			out = append(out, dataPartial{p.T, dataCount{Measured: n, Of: len(members)}})
		}
	}
	return out
}

// partialOf is partialSlices with the stopped brokers counted and the slices that are whole left out. The members of a
// measure of brokers are the keys of its series; kind is that of the series, from the start of the window.
func (h *handlers) partialOf(ctx context.Context, c *Cluster, m dashboard.Measure, kind string, points []CurvePoint, members []string, seen map[string]map[int64]bool, from int64) ([]dataPartial, error) {
	out := partialSlices(points, members, seen)
	if len(out) == 0 || m.Object == dashboard.ObjHost {
		return out, nil
	}
	var lacking []string
	for _, k := range members {
		if slices.ContainsFunc(out, func(p dataPartial) bool { return !seen[k][p.T] }) {
			lacking = append(lacking, k)
		}
	}
	// no finer than the measure: a point of an hour is looked up over its hour
	bucket := int64(max(h.gridStep(c, kind, from), h.gridStep(c, collector.KindBrokerReplicas, from), int32(collector.StepAgg)))
	stopped, _, err := h.stoppedSlices(ctx, c, lacking, series.SpanStart(out[0].T, bucket), out[len(out)-1].T+bucket, bucket)
	if err != nil {
		return nil, err
	}
	for i := range out {
		for _, k := range lacking {
			at := series.SpanStart(out[i].T, bucket)
			// the slice a broker stops in has no speed to give, the stop being seen from the next one: it is stopped too
			if !seen[k][out[i].T] && (stopped[k][at] || m.Family == dashboard.FamTraffic && stopped[k][at+bucket]) {
				out[i].Stopped++
			}
		}
	}
	out = slices.DeleteFunc(out, func(p dataPartial) bool { return p.whole(m) })
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// memberValues is the present value of each of the brokers of a rack, by id.
func (h *handlers) memberValues(ctx context.Context, c *Cluster, m dashboard.Measure, members []string) (map[string]float64, error) {
	bm, ok := dashboard.MeasureByName(m.OfBroker)
	if !ok {
		return nil, nil
	}
	ids := make([]string, len(members))
	for i, k := range members {
		ids[i], _, _ = strings.Cut(k, "|")
	}
	return h.rawValues(ctx, c, bm, ids)
}

// valuePartial counts the members of a present value, has holding those with one (by name of machine or id of broker);
// nil when the value is whole.
func (h *handlers) valuePartial(ctx context.Context, c *Cluster, m dashboard.Measure, members []string, has map[string]float64) (*dataCount, error) {
	n := dataCount{Of: len(members)}
	var lacking []string
	for _, k := range members {
		name := k
		if m.Object != dashboard.ObjHost {
			name, _, _ = strings.Cut(k, "|")
		}
		if _, ok := has[name]; ok {
			n.Measured++
		} else {
			lacking = append(lacking, k)
		}
	}
	if len(lacking) == 0 {
		return nil, nil
	}
	if m.Object != dashboard.ObjHost {
		// the last state of each, read back from the last reading of the collection, as latestOf does
		now := h.valueClock(c)
		bucket := int64(max(h.gridStep(c, collector.KindBrokerReplicas, now-3*speedWindow), int32(collector.StepAgg)))
		stopped, last, err := h.stoppedSlices(ctx, c, lacking, series.SpanStart(now-3*speedWindow, bucket), now, bucket)
		if err != nil {
			return nil, err
		}
		for _, k := range lacking {
			if stopped[k][last[k]] {
				n.Stopped++
			}
		}
	}
	if n.whole(m) {
		return nil, nil
	}
	return &n, nil
}

// stoppedSlices reads, for the brokers of these keys (<id> or <id>|<what>), the slices of bucket seconds over
// [from, to] where each one is stopped, and the last slice where the collection says anything of it.
func (h *handlers) stoppedSlices(ctx context.Context, c *Cluster, keys []string, from, to, bucket int64) (stopped map[string]map[int64]bool, last map[string]int64, err error) {
	ids := make([]string, len(keys))
	for i, k := range keys {
		ids[i], _, _ = strings.Cut(k, "|")
	}
	read := func(kind string) (map[string]series.Block, error) {
		return c.coll.SeriesOf(ctx, kind, ids, h.gridStep(c, kind, from), from, to)
	}
	out, err := read(collector.KindBrokerOutOfISR)
	if err != nil {
		return nil, nil, err
	}
	listed, err := read(collector.KindBrokerReplicas)
	if err != nil {
		return nil, nil, err
	}
	stopped, last = map[string]map[int64]bool{}, map[string]int64{}
	for i, k := range keys {
		stopped[k] = map[int64]bool{}
		if b, ok := out[ids[i]]; ok {
			for _, p := range b.Points(from, to) {
				t := series.SpanStart(p.T, bucket)
				stopped[k][t] = true
				last[k] = max(last[k], t)
			}
		}
		if b, ok := listed[ids[i]]; ok {
			for _, p := range b.Points(from, to) {
				t := series.SpanStart(p.T, bucket)
				delete(stopped[k], t)
				last[k] = max(last[k], t)
			}
		}
	}
	return stopped, last, nil
}

// valueClock is the date (seconds) the present value of a measure is read back from: the clock, or the last reading of the
// collection when the cluster has been out of reach, so that its last known values stand.
func (h *handlers) valueClock(c *Cluster) int64 {
	now := h.reg.clk.Now().Unix()
	if snap := c.coll.Latest(); snap.Topology != nil && snap.Topology.At > 0 && snap.Topology.At/1000 < now {
		now = snap.Topology.At/1000 + speedWindow
	}
	return now
}

// markUnsized says, on the objects of a measure estimated from the offsets, that the value leaves out messages of unknown
// size (a compacted topic with no known size of a message): it is then a floor, as the curve and the assistant say it. keysOf
// gives the keys of each object; an object that folds them all (sum, max) has the keys of every one.
func (h *handlers) markUnsized(ctx context.Context, c *Cluster, kind string, keysOf map[string][]string, objects []dataObject) error {
	if kind == KindBrokerRate {
		return h.markEstimated(ctx, c, keysOf, objects)
	}
	if kind != collector.KindBrokerEst {
		return nil
	}
	now := h.valueClock(c)
	from := now - 3*speedWindow - int64(collector.StepAgg)
	var all, wanted []string
	for _, keys := range keysOf {
		all = append(all, keys...)
	}
	for _, k := range all {
		if u := collector.UnsizedKey(k); u != "" {
			wanted = append(wanted, u)
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	blocks, err := c.coll.SeriesOf(ctx, kind, wanted, collector.StepAgg, from, now)
	if err != nil {
		return err
	}
	rose := map[string]bool{}
	for key, b := range blocks {
		rose[key] = len(slicesThatRose(b.Points(from, now))) > 0
	}
	for i := range objects {
		keys, ok := keysOf[objects[i].Name]
		if !ok {
			keys = all
		}
		for _, k := range keys {
			if rose[collector.UnsizedKey(k)] && objects[i].Value != nil {
				objects[i].AtLeast = true
				break
			}
		}
	}
	return nil
}
