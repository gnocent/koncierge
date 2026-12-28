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
	// Limit is what the block watches: disk, retention, fd or memory.
	Limit string `json:"limit"`
}

// saturationLimit is the limit a block of the form saturation watches, from its measure and its object.
func saturationLimit(b dashboard.Block) string {
	switch {
	case b.Measure == "broker_fd_used_ratio":
		return "fd"
	case b.Measure == "host_memory_used_ratio":
		return "memory"
	case b.Object == dashboard.ObjGroup:
		return "retention"
	}
	return "disk"
}

// saturationData answers a block of the form saturation. A row is a disk of the selection that fills, nearest date of full
// first: a broker (with its curve), a file system of a machine, or, for a rack, its broker nearest to full. The other
// objects answer with no object.
func (h *handlers) saturationData(ctx context.Context, c *Cluster, b dashboard.Block, see bool, out blockData) (blockData, error) {
	days := int(c.satDays.Load())
	out.Saturation = &saturationAnswer{State: "off", Days: days, Limit: saturationLimit(b)}
	if days > 0 {
		out.Saturation.State = "on" // off is the projection cut (alerts.saturation_days = 0), not a cluster with nothing to read
	}
	out.Objects = []dataObject{}
	if c.coll == nil || (b.Object != dashboard.ObjBroker && b.Object != dashboard.ObjHost && b.Object != dashboard.ObjRack && b.Object != dashboard.ObjGroup) {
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
	switch {
	case b.Object == dashboard.ObjGroup:
		return h.saturationGroups(ctx, c, snap, b, want, out)
	case out.Saturation.Limit == "fd" || out.Saturation.Limit == "memory":
		return h.saturationRatios(ctx, c, b, names, out)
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
		o := dataObject{Name: it.Name, Status: it.Status}
		if it.Status == diag.StateFull {
			days := it.fullDays()
			o.DaysLeft, o.FullAt = &days, it.FullOn
			o.setShare(*it.Used)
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
		if !want[ha.Name] || !presentValue(ha.OK, ha.ValuesAt, c.clk.Now().UnixMilli()) {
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
		o := dataObject{Name: it.Name, Item: it.Item, Status: it.Status}
		if it.Status == diag.StateFull {
			days := it.fullDays()
			o.DaysLeft, o.FullAt = &days, it.FullOn
			o.setShare(*it.Used)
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

// saturationGroups answers the object group: a row per group of the selection whose retention reaches what it has not read,
// the ones already lost first, then the least time left. A group with nothing waiting, a compacted topic or one that is kept
// for ever has no row and is calm; a retention whose age is not known yet is insufficient_history. The selection is never "all".
// A group nobody has read for days is asked for by its name here: what the retention takes from it is lost all the same.
func (h *handlers) saturationGroups(ctx context.Context, c *Cluster, snap collector.Snapshot, b dashboard.Block, want map[string]bool, out blockData) (blockData, error) {
	if b.Select.Mode == "all" {
		return out, nil
	}
	in, err := c.input(ctx, &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap})
	if err != nil {
		return out, err
	}
	lags := map[string][]diag.GroupLag{}
	for _, l := range in.Lags {
		if want[l.Group] {
			l.Abandoned = false
			lags[l.Group] = append(lags[l.Group], l)
		}
	}
	nowMs := h.reg.clk.Now().UnixMilli()
	followed := 0
	var rows []dataObject
	for i := range snap.Topology.Groups {
		g := snap.Topology.Groups[i].Name
		if !want[g] {
			continue
		}
		followed++
		left := diag.RetentionLeft(lags[g])
		switch {
		case left == nil:
		case left.Lost:
			rows = append(rows, dataObject{Name: g, Of: left.Topic, Status: saturationLost})
		case left.Ms != nil:
			days := float64(*left.Ms) / 86400000
			rows = append(rows, dataObject{Name: g, Of: left.Topic, Status: diag.StateFull, DaysLeft: &days, FullAt: nowMs + *left.Ms})
		case left.Reason == diag.RetentionAgeUnknown:
			rows = append(rows, dataObject{Name: g, Of: left.Topic, Status: diag.StateTooShort})
		}
	}
	sortSaturation(rows)
	moveFirst(rows, saturationLost)
	out.Saturation.Followed = followed
	out.Saturation.Calm = max(0, followed-len(rows))
	out.Objects = append(out.Objects, rows...)
	return out, nil
}

// Statuses of a row of the form saturation besides those of the projection of a disk.
const (
	saturationLost   = "lost"   // the retention has already deleted what the group had not read
	saturationStable = "stable" // the use does not climb
)

// saturationRatios answers the limits that are a share of 0 to 1 read as a series (the file descriptors of a broker, the
// memory of a machine): the line of least squares through the last days, followed to 1. A row per object that has a series,
// the nearest date first, those that do not climb last.
func (h *handlers) saturationRatios(ctx context.Context, c *Cluster, b dashboard.Block, names []string, out blockData) (blockData, error) {
	m, ok := dashboard.MeasureByName(b.Measure)
	if !ok {
		return out, nil
	}
	kind, keys := memberKeys(c, m, names)
	reduce := objectReduce(m)
	end := h.reg.clk.Now().Unix()
	from := end - int64(saturationCurveSpan/time.Second)
	var rows []dataObject
	calm := 0
	for _, n := range names {
		if len(keys[n]) == 0 {
			continue
		}
		got, err := h.blockSeriesRaw(ctx, c, kind, keys[n], reduce, from, end, false)
		if err != nil {
			return out, err
		}
		pts := got[reduce]
		if len(pts) == 0 {
			continue
		}
		samples := make([]diag.Sample, len(pts))
		for i, p := range pts {
			samples[i] = diag.Sample{T: p.T, V: p.V}
		}
		o := dataObject{Name: n}
		o.setShare(pts[len(pts)-1].V)
		switch p := diag.Project(samples, end); p.State {
		case diag.StateFull:
			o.Status, o.DaysLeft, o.FullAt = diag.StateFull, &p.Days, p.FullAt
		case diag.StateFlat:
			o.Status = saturationStable
			calm++
		default:
			o.Status = diag.StateTooShort
		}
		rows = append(rows, o)
	}
	sortSaturation(rows)
	moveLast(rows, saturationStable)
	out.Saturation.Followed, out.Saturation.Calm = len(rows), calm
	out.Objects = append(out.Objects, rows...)
	return out, nil
}

// moveFirst puts the rows of that status first, the order of the others kept.
func moveFirst(rows []dataObject, status string) {
	slices.SortStableFunc(rows, func(a, b dataObject) int {
		return cmp.Compare(btoi(b.Status == status), btoi(a.Status == status))
	})
}

// moveLast puts the rows of that status last, the order of the others kept.
func moveLast(rows []dataObject, status string) {
	slices.SortStableFunc(rows, func(a, b dataObject) int {
		return cmp.Compare(btoi(a.Status == status), btoi(b.Status == status))
	})
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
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
