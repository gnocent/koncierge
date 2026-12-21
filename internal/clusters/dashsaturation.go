package clusters

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strconv"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/dashboard"
	"koncierge/internal/diag"
)

// Curves of the form saturation: the window of the series of the disk of a broker and the number of points of its curve.
const (
	saturationCurveSpan   = 7 * 24 * time.Hour
	saturationCurvePoints = 96
)

// saturationAnswer is the answer of a block of the form saturation.
type saturationAnswer struct {
	State    string `json:"state"`
	Days     int    `json:"days"`
	Followed int    `json:"followed"`
	Calm     int    `json:"calm"`
}

// saturationData answers a block of the form saturation. A row is a disk of the selection that fills, nearest date of full
// first: a broker (with its curve), a file system of a machine, or, for a rack, its broker nearest to full. The other
// objects answer with no object.
func (h *handlers) saturationData(ctx context.Context, c *Cluster, b dashboard.Block, see bool, out blockData) (blockData, error) {
	days := int(c.satDays.Load())
	out.Saturation = &saturationAnswer{State: "off", Days: days}
	if days > 0 {
		out.Saturation.State = "on" // off is the projection cut (alerts.saturation_days = 0), not a cluster with nothing to read
	}
	out.Objects = []dataObject{}
	if c.coll == nil || (b.Object != dashboard.ObjBroker && b.Object != dashboard.ObjHost && b.Object != dashboard.ObjRack) {
		return out, nil
	}
	snap := c.coll.Latest()
	if snap.Topology == nil {
		return out, nil
	}
	names, _, _, err := h.resolveRender(ctx, b)
	if err != nil {
		return out, api.BadRequest(err.Error())
	}
	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	if b.Object == dashboard.ObjHost {
		return h.saturationHosts(ctx, c, want, out)
	}
	// the share of the disk of each broker now, as the form topology reads it, and the rack of each
	in, err := c.input(ctx, &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap})
	if err != nil {
		return out, err
	}
	now := map[string]float64{}
	rackOf := map[string]string{}
	for _, r := range diag.BuildMap(in).Racks {
		for _, mc := range r.Machines {
			for _, br := range mc.Brokers {
				id := strconv.Itoa(int(br.ID))
				if !(want[id] && b.Object == dashboard.ObjBroker || want[r.Name] && b.Object == dashboard.ObjRack) {
					continue
				}
				rackOf[id] = r.Name
				if br.DiskTotal > 0 && br.DiskUsable >= 0 {
					now[id] = 1 - float64(br.DiskUsable)/float64(br.DiskTotal)
				}
			}
		}
	}
	var listed []dataObject
	items, _ := c.saturation(ctx)
	for _, it := range items {
		if _, ok := rackOf[it.Name]; it.Scope != scopeBroker || !ok {
			continue
		}
		o := dataObject{Name: it.Name, Status: it.Status, DaysLeft: it.DaysLeft, FullAt: it.FullAt}
		if it.Status == diag.StateFull {
			o.setShare(it.level)
		} else if s, ok := now[it.Name]; ok {
			o.setShare(s)
		}
		listed = append(listed, o)
	}
	if b.Object == dashboard.ObjRack {
		followed := map[string]bool{}
		for id := range now {
			followed[rackOf[id]] = true
		}
		for _, o := range listed { // a broker listed with no measure now is followed all the same
			followed[rackOf[o.Name]] = true
		}
		var rows []dataObject
		for _, rack := range slices.Sorted(maps.Keys(followed)) {
			var best *dataObject
			for i := range listed {
				if o := &listed[i]; rackOf[o.Name] == rack && nearerFull(o, best) {
					best = o
				}
			}
			if best != nil {
				rows = append(rows, dataObject{Name: rack, Of: best.Name, Share: best.Share, DaysLeft: best.DaysLeft, FullAt: best.FullAt, Status: best.Status})
			}
		}
		sortSaturation(rows)
		out.Saturation.Followed = len(followed)
		out.Saturation.Calm = max(0, len(followed)-len(rows))
		out.Objects = append(out.Objects, rows...)
		return out, nil
	}
	sortSaturation(listed)
	followed := map[string]bool{}
	for id := range now {
		followed[id] = true
	}
	for _, o := range listed { // a broker listed with no measure now is followed all the same
		followed[o.Name] = true
	}
	out.Saturation.Followed = len(followed)
	out.Saturation.Calm = max(0, len(followed)-len(listed))
	if len(listed) == 0 {
		return out, nil
	}
	end := h.reg.clk.Now().Unix()
	from := end - int64(saturationCurveSpan/time.Second)
	for i := range listed {
		blk, err := c.coll.Series(ctx, collector.KindBrokerDiskRatio, listed[i].Name, collector.StepAgg, from, end)
		if err != nil {
			return out, err
		}
		listed[i].withPoints(shareCurve(samplesOf(blk, from, end), from, end, saturationCurvePoints))
	}
	out.Objects = listed
	return out, nil
}

// saturationHosts answers the object host: a row per file system of the machines of the selection that fills, no curve.
func (h *handlers) saturationHosts(ctx context.Context, c *Cluster, want map[string]bool, out blockData) (blockData, error) {
	type fs struct{ host, mount string }
	now := map[fs]float64{}
	for _, ha := range c.coll.Agents().Hosts {
		if !want[ha.Name] {
			continue
		}
		for k, v := range ha.Values {
			if k.Metric == collector.HostFSUsed {
				now[fs{ha.Name, k.Item}] = v
			}
		}
	}
	var listed []dataObject
	items, _ := c.saturation(ctx)
	for _, it := range items {
		if it.Scope != scopeHost || !want[it.Name] {
			continue
		}
		o := dataObject{Name: it.Name, Item: it.Item, Status: it.Status, DaysLeft: it.DaysLeft, FullAt: it.FullAt}
		if it.Status == diag.StateFull {
			o.setShare(it.level)
		} else if s, ok := now[fs{it.Name, it.Item}]; ok {
			o.setShare(s)
		}
		listed = append(listed, o)
	}
	sortSaturation(listed)
	followed := map[fs]bool{}
	for k := range now {
		followed[k] = true
	}
	for _, o := range listed { // a file system listed with no measure now is followed all the same
		followed[fs{o.Name, o.Item}] = true
	}
	out.Saturation.Followed = len(followed)
	out.Saturation.Calm = max(0, len(followed)-len(listed))
	out.Objects = append(out.Objects, listed...)
	return out, nil
}

// nearerFull says that o is nearer to full than best (nil: any is): the fewest days left, and for disks with no date yet the highest share.
func nearerFull(o, best *dataObject) bool {
	switch {
	case best == nil:
		return true
	case o.DaysLeft != nil && best.DaysLeft != nil:
		return *o.DaysLeft < *best.DaysLeft
	case o.DaysLeft != nil || best.DaysLeft != nil:
		return o.DaysLeft != nil
	case o.Share == nil:
		return false
	}
	return best.Share == nil || *o.Share > *best.Share
}

// sortSaturation orders the rows: the nearest date of full first, those with no date after, then by name (ids as numbers) and mount point.
func sortSaturation(rows []dataObject) {
	slices.SortFunc(rows, func(a, b dataObject) int {
		if (a.DaysLeft == nil) != (b.DaysLeft == nil) {
			if a.DaysLeft == nil {
				return 1
			}
			return -1
		}
		if a.DaysLeft != nil {
			if d := cmp.Compare(*a.DaysLeft, *b.DaysLeft); d != 0 {
				return d
			}
		}
		x, ex := strconv.Atoi(a.Name)
		y, ey := strconv.Atoi(b.Name)
		if ex == nil && ey == nil && x != y {
			return cmp.Compare(x, y)
		}
		if d := cmp.Compare(a.Name, b.Name); d != 0 {
			return d
		}
		return cmp.Compare(a.Item, b.Item)
	})
}

// setShare sets the share of the disk of the object.
func (o *dataObject) setShare(s float64) { o.Share = &s }

// shareCurve brings the samples of [from, to] (seconds) down to n points at most: the mean of each slice, dated at its start.
// A slice with no measure has no point.
func shareCurve(samples []diag.Sample, from, to int64, n int) []CurvePoint {
	span := to - from + 1
	sum := make([]float64, n)
	cnt := make([]int, n)
	for _, s := range samples {
		if s.T < from || s.T > to {
			continue
		}
		i := int((s.T - from) * int64(n) / span)
		sum[i] += s.V
		cnt[i]++
	}
	out := []CurvePoint{}
	for i := range n {
		if cnt[i] > 0 {
			out = append(out, CurvePoint{T: from + int64(i)*span/int64(n), V: sum[i] / float64(cnt[i])})
		}
	}
	return out
}
