package clusters

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"time"

	"koncierge/internal/dashboard"
	"koncierge/internal/diag"
)

// Thresholds of the curves of the form topology: below them the form draws no curve, and the route reads no series.
const (
	topologyCurveCols    = 10 // columns of the block, at least
	topologyCurveBrokers = 30 // brokers, at most (one reading each)
)

// topologyData answers a block of the form topology (the brokers by rack). The names are resolved and not capped, gone says which have left.
// Every broker of the names is an object, by rack then id, whatever their number; the racks come in the order of the drawing.
func (h *handlers) topologyData(ctx context.Context, c *Cluster, b dashboard.Block, m dashboard.Measure, names []string, gone map[string]bool, out blockData) (blockData, error) {
	snap := c.coll.Latest()
	if snap.Topology == nil || len(names) == 0 {
		return out, nil
	}
	latest := &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap}
	in, err := c.input(ctx, latest)
	if err != nil {
		return out, err
	}
	mp := diag.BuildMap(in)
	if b.Select.Mode == "all" { // every broker, the lost ones too: the selection resolves only those the metadata lists
		names = slices.Clone(names)
		for _, r := range mp.Racks {
			for _, mc := range r.Machines {
				for _, br := range mc.Brokers {
					if id := strconv.Itoa(int(br.ID)); !slices.Contains(names, id) {
						names = append(names, id)
					}
				}
			}
		}
	}
	vals, err := h.valuesOf(ctx, c, b, m, names)
	if err != nil {
		return out, err
	}
	lv := unmeasuredLevels("")
	if f := c.fleetNow(); f != nil && f.Levels != nil {
		lv = *f.Levels
	}
	if !unmeasured(lv) {
		lv = unevenLevels(lv, h.unevenOf(ctx, c, latest, func() diag.Map { return mp }))
	}
	out.Worst = !m.Additive && m.Name != "broker_disk"
	out.Objects, out.Racks = topologyObjects(mp, lv, names, vals, m)
	if !topologyCurves(b, len(out.Objects)) {
		return out, nil
	}
	kind, keysOf := memberKeys(c, m, names)
	if kind == "" || !m.Series {
		return out, nil
	}
	var keys []string
	for _, o := range out.Objects {
		keys = append(keys, keysOf[o.Name]...)
	}
	now := h.reg.clk.Now().Unix()
	from := now - int64(dashboard.WindowLen(b.Window)/time.Second)
	got, err := h.blockSeriesScaled(ctx, c, kind, keys, "each", from, now, false, m.Scale)
	if err != nil {
		return out, err
	}
	for i := range out.Objects {
		o := &out.Objects[i]
		if k := keysOf[o.Name]; len(k) == 1 {
			o.withPoints(got[k[0]])
		}
	}
	return out, nil
}

// topologyCurves says whether the block draws a curve a broker: the window is not "now", the block holds 10 columns at least and
// the brokers are 30 at most.
func topologyCurves(b dashboard.Block, brokers int) bool {
	return b.Window != "now" && b.W >= topologyCurveCols && brokers <= topologyCurveBrokers
}

// topologyObjects lays the brokers of the map named in names out by rack then id (the rack with no name last, as the drawing
// puts it), with their rack, value, share of the drawing, level and loss, and gives the racks in the same order. The value of
// a rack is the mean of the shares of the disk of its brokers for the disk, the sum of their values for a measure that adds up and the worst of them for another (a share, a latency); absent when
// none of its brokers has one.
func topologyObjects(mp diag.Map, lv diag.Levels, names []string, vals map[string]float64, m dashboard.Measure) ([]dataObject, []dataRack) {
	disk := m.Name == "broker_disk"
	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	top := 0.0 // the strongest value, the scale of the shares that are not a disk
	for _, v := range vals {
		top = max(top, v)
	}
	racks := slices.Clone(mp.Racks)
	slices.SortStableFunc(racks, func(a, b diag.MapRack) int {
		switch {
		case a.Name == b.Name:
			return 0
		case a.Name == "":
			return 1
		case b.Name == "":
			return -1
		}
		return cmp.Compare(a.Name, b.Name)
	})
	objs := []dataObject{}
	var outRacks []dataRack
	for _, r := range racks {
		type member struct {
			o    dataObject
			host string
		}
		var ms []member
		var machines []string
		for _, mc := range r.Machines {
			for _, b := range mc.Brokers {
				id := strconv.Itoa(int(b.ID))
				if !want[id] {
					continue
				}
				o := dataObject{Name: id, Group: r.Name, Lost: b.Lost, Level: string(brokerLevel(lv, b.ID, b.Lost).State), LevelCause: brokerLevel(lv, b.ID, b.Lost).Cause}
				if v, ok := vals[id]; ok {
					o.setValue(v)
				}
				switch {
				case disk:
					if b.DiskTotal > 0 && b.DiskUsable >= 0 {
						s := 1 - float64(b.DiskUsable)/float64(b.DiskTotal)
						o.Share = &s
					}
				case o.Value != nil && top > 0:
					s := *o.Value / top
					o.Share = &s
				case o.Value != nil:
					s := 0.0
					o.Share = &s
				}
				ms = append(ms, member{o, mc.Name})
				if !slices.Contains(machines, mc.Name) {
					machines = append(machines, mc.Name)
				}
			}
		}
		if len(ms) == 0 {
			continue
		}
		slices.SortStableFunc(ms, func(a, b member) int { return atoi(a.o.Name) - atoi(b.o.Name) })
		dr := dataRack{Name: r.Name, Machines: machines, Brokers: len(ms)}
		sum, n, worst := 0.0, 0, 0.0
		for _, mb := range ms {
			objs = append(objs, mb.o)
			x := mb.o.Value
			if disk {
				x = mb.o.Share
			}
			if x != nil {
				sum += *x
				if n == 0 || worseThan(m, *x, worst) {
					worst = *x
				}
				n++
			}
		}
		if n > 0 {
			v := sum
			switch {
			case disk:
				v = sum / float64(n)
			case !m.Additive:
				v = worst
			}
			dr.Value = &v
		}
		outRacks = append(outRacks, dr)
	}
	return objs, outRacks
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

// stoppedBrokers is the brokers that the map of the cluster still places and that the metadata no longer lists, with their rack.
func stoppedBrokers(ctx context.Context, c *Cluster) (map[string]string, error) {
	out := map[string]string{}
	snap := c.coll.Latest()
	if snap.Topology == nil {
		return out, nil
	}
	in, err := c.input(ctx, &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap})
	if err != nil {
		return out, err
	}
	for _, r := range diag.BuildMap(in).Racks {
		for _, mc := range r.Machines {
			for _, br := range mc.Brokers {
				if br.Lost {
					out[strconv.Itoa(int(br.ID))] = r.Name
				}
			}
		}
	}
	return out, nil
}
