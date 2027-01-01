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
	"koncierge/internal/source"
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
	// Steady names the fullest of the followed objects that Calm counts, as many as a block can draw (status stable, no curve).
	Steady []dataObject `json:"steady,omitempty"`
}

// saturationSteadyMax is the most lines (listed and calm) a block can show: the biggest block, 12 by 4, holds two columns of about
// fifteen on a high screen.
const saturationSteadyMax = 40

// nameTheCalm sets Steady, the calm objects most full first, then by name: as many as a block can draw beside the listed ones.
func (a *saturationAnswer) nameTheCalm(listed int, steady []dataObject) {
	room := saturationSteadyMax - listed
	if len(steady) == 0 || room <= 0 {
		return
	}
	slices.SortFunc(steady, func(x, y dataObject) int {
		if c := cmp.Compare(-shareOrNone(x), -shareOrNone(y)); c != 0 {
			return c
		}
		return cmp.Or(cmp.Compare(x.Name, y.Name), cmp.Compare(x.Item, y.Item))
	})
	a.Steady = steady[:min(len(steady), room)]
	for i := range a.Steady {
		a.Steady[i].Status = saturationStable
	}
}

// shareOrNone is the share of an object, -1 when it has none.
func shareOrNone(o dataObject) float64 {
	if o.Share == nil {
		return -1
	}
	return *o.Share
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
	out, err := h.saturationRows(ctx, c, b, see, out)
	if a := out.Saturation; a != nil && a.State == "off" {
		a.Steady, a.Calm = nil, 0 // the projection is cut: nothing is said calm, whatever the exits above left
	}
	return out, err
}

// saturationRows is the answer of saturationData before the rule of the projection cut.
func (h *handlers) saturationRows(ctx context.Context, c *Cluster, b dashboard.Block, see bool, out blockData) (blockData, error) {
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
	if days == 0 {
		return out, nil // the disks are projected no more: the projection has no line to give, and says no calm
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
	all, steadyDisk := c.projectedDisks(ctx) // steadyDisk: what the projection judged stable, the only disks said calm
	for _, it := range all {
		if _, ok := rackOf[it.Name]; it.Scope != scopeBroker || !ok || it.Status == statusStable {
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
		var steady, unread []dataObject
		for _, rack := range slices.Sorted(maps.Keys(followed)) {
			if slices.ContainsFunc(rows, func(o dataObject) bool { return o.Name == rack }) {
				continue
			}
			o := dataObject{Name: rack}
			proven := true
			var ids []string // the brokers of the rack, by number: one that is not measured, or has no projection, proves nothing
			for id := range rackOf {
				if rackOf[id] == rack {
					ids = append(ids, id)
				}
			}
			slices.SortFunc(ids, func(a, b string) int { return cmp.Compare(brokerNumber(a), brokerNumber(b)) })
			for _, id := range ids {
				if !steadyDisk[satKey{scopeBroker, id, ""}] && proven { // the first one not proven stands for the rack
					proven, o.Of, o.Share = false, id, nil
					if sh, ok := now[id]; ok {
						o.setShare(sh)
					}
				}
			}
			if proven { // the broker of the rack with the most used disk stands for it
				for _, id := range ids {
					if sh, ok := now[id]; ok && (o.Share == nil || sh > *o.Share) {
						o.Of = id
						o.setShare(sh)
					}
				}
			}
			if proven {
				steady = append(steady, o)
			} else {
				o.Status = saturationUnread // a disk of the rack has no projection: the rack is not said calm
				unread = append(unread, o)
			}
		}
		rows = append(rows, unread...)
		sortSaturation(rows)
		rows = unreadBeforeShort(rows)
		out.Saturation.Followed = len(followed)
		out.Saturation.Calm = max(0, len(followed)-len(rows))
		out.Saturation.nameTheCalm(len(rows), steady)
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
	rows := listed
	var steady []dataObject
	for _, id := range slices.Sorted(maps.Keys(followed)) {
		if slices.ContainsFunc(listed, func(o dataObject) bool { return o.Name == id }) {
			continue
		}
		o := dataObject{Name: id}
		if sh, ok := now[id]; ok {
			o.setShare(sh)
		}
		if steadyDisk[satKey{scopeBroker, id, ""}] {
			steady = append(steady, o)
		} else {
			o.Status = saturationUnread // measured, but the projection has no word on it
			rows = append(rows, o)
		}
	}
	sortSaturation(rows)
	rows = unreadBeforeShort(rows)
	out.Saturation.Followed = len(followed)
	out.Saturation.Calm = max(0, len(followed)-len(rows))
	out.Saturation.nameTheCalm(len(rows), steady)
	if len(rows) == 0 {
		return out, nil
	}
	end := h.reg.clk.Now().Unix()
	from := end - int64(saturationCurveSpan/time.Second)
	for i := range rows {
		if rows[i].Status == saturationUnread {
			continue // no series to draw: that is why it is not read
		}
		blk, err := c.coll.Series(ctx, collector.KindBrokerDiskRatio, rows[i].Name, collector.StepAgg, from, end)
		if err != nil {
			return out, err
		}
		rows[i].withPoints(shareCurve(samplesOf(blk, from, end), from, end, saturationCurvePoints))
	}
	out.Objects = rows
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
	all, steadyDisk := c.projectedDisks(ctx)
	for _, it := range all {
		if it.Scope != scopeHost || !want[it.Name] || it.Status == statusStable {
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
	rows := listed
	var steady []dataObject
	for k := range followed {
		if slices.ContainsFunc(listed, func(o dataObject) bool { return o.Name == k.host && o.Item == k.mount }) {
			continue
		}
		o := dataObject{Name: k.host, Item: k.mount}
		if sh, ok := now[k]; ok {
			o.setShare(sh)
		}
		if steadyDisk[satKey{scopeHost, k.host, k.mount}] {
			steady = append(steady, o)
		} else {
			o.Status = saturationUnread
			rows = append(rows, o)
		}
	}
	sortSaturation(rows)
	rows = unreadBeforeShort(rows)
	out.Saturation.Followed = len(followed)
	out.Saturation.Calm = max(0, len(followed)-len(rows))
	out.Saturation.nameTheCalm(len(rows), steady)
	out.Objects = append(out.Objects, rows...)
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
	var refused map[string]string // the groups whose positions the brokers refused: what the collection kept of them says nothing
	if snap.Offsets != nil {
		refused = snap.Offsets.GroupErrors
	}
	lags := map[string][]diag.GroupLag{}
	for _, l := range withoutRefused(in.Lags, refused) {
		if want[l.Group] {
			l.Abandoned = false
			lags[l.Group] = append(lags[l.Group], l)
		}
	}
	nowMs := h.reg.clk.Now().UnixMilli()
	followed := 0
	var rows, steady []dataObject
	for i := range snap.Topology.Groups {
		g := snap.Topology.Groups[i].Name
		if !want[g] {
			continue
		}
		followed++
		if o, listed := groupSaturation(g, lags[g], positionsUnread(in, snap.Offsets, g, lags[g]), nowMs); listed {
			rows = append(rows, o)
		} else {
			steady = append(steady, o)
		}
	}
	sortSaturation(rows)
	rows = unreadBeforeShort(rows)
	moveFirst(rows, saturationLost)
	out.Saturation.Followed = followed
	out.Saturation.Calm = max(0, followed-len(rows))
	out.Saturation.nameTheCalm(len(rows), steady)
	out.Objects = append(out.Objects, rows...)
	return out, nil
}

// positionsUnread says that what a group has not read cannot be told: the positions were not read (not at all, the commits of every
// group, or those of this group, or the lag of a share group), or the group has some that gave no line of lag.
func positionsUnread(in diag.Input, off *source.OffsetsSample, g string, lags []diag.GroupLag) bool {
	if off == nil || commitsUnread(off) || off.GroupErrors[g] != "" || in.ShareNotRead[g] || in.ShareUnreadable[g] != "" {
		return true
	}
	return len(lags) == 0 && len(off.Commits[g]) > 0
}

// groupSaturation is the row a group earns from what the retention does to the positions it has not read; the second result is
// false for a group with no row (calm: no loss is expected, which a purge by size could still change).
func groupSaturation(g string, lags []diag.GroupLag, unread bool, nowMs int64) (dataObject, bool) {
	left := diag.RetentionLeft(lags)
	if left == nil || !left.Lost && left.Ms == nil {
		left = lossOf(lags, unread) // no date: what was not read is said; a date known on one topic stands, whatever another hides
	}
	switch {
	case left == nil:
	case left.Lost:
		return dataObject{Name: g, Of: left.Topic, Status: saturationLost}, true
	case left.Reason == lossUnread:
		return dataObject{Name: g, Of: left.Topic, Status: saturationUnread}, true
	case left.Ms != nil:
		days := float64(*left.Ms) / 86400000
		return dataObject{Name: g, Of: left.Topic, Status: diag.StateFull, DaysLeft: &days, FullAt: nowMs + *left.Ms}, true
	case left.Reason == diag.RetentionAgeUnknown:
		return dataObject{Name: g, Of: left.Topic, Status: diag.StateTooShort}, true
	}
	return dataObject{Name: g}, false
}

// Statuses of a row of the form saturation besides those of the projection of a disk.
const (
	saturationLost   = "lost"   // the retention has already deleted what the group had not read
	saturationStable = "stable" // the use does not climb
	saturationUnread = "unread" // followed, but nothing proves it calm: the positions or the projection were not read
)

// satKey names a disk of the projection: its scope, its broker or machine, and its mount point for a machine.
type satKey struct{ scope, name, item string }

// brokerNumber is the number a name is made of, or 0: the brokers go by number.
func brokerNumber(id string) int {
	n, _ := strconv.Atoi(id)
	return n
}

// projectedDisks is the projection of the disks (all of them, the stable too) and the set of those it judged stable, the only ones
// to be said calm: none when the last reading that succeeded is old (the projection fails and the old items stay).
func (c *Cluster) projectedDisks(ctx context.Context) ([]satItem, map[satKey]bool) {
	all, at := c.disks(ctx)
	return all, steadyDisks(all, at, c.clk.Now())
}

// steadyDisks is the set of the stable disks of a projection read at `at`, empty when that is older than twice saturationEvery.
func steadyDisks(all []satItem, at, now time.Time) map[satKey]bool {
	steady := map[satKey]bool{}
	if now.Sub(at) >= 2*saturationEvery {
		return steady
	}
	for _, it := range all {
		if it.Status != statusStable {
			continue
		}
		item := it.Item
		if it.Scope == scopeBroker {
			item = "" // the log directory of a broker is not part of its name
		}
		steady[satKey{it.Scope, it.Name, item}] = true
	}
	return steady
}

// unreadBeforeShort puts the lines that were not read after those that have a date and before those that cannot have one yet,
// the order of the others kept.
func unreadBeforeShort(rows []dataObject) []dataObject {
	rank := func(o dataObject) int {
		switch o.Status {
		case saturationUnread:
			return 1
		case diag.StateTooShort:
			return 2
		}
		return 0
	}
	slices.SortStableFunc(rows, func(a, b dataObject) int { return cmp.Compare(rank(a), rank(b)) })
	return rows
}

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
