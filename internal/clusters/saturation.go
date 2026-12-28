package clusters

import (
	"context"
	"math"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/hostmetrics"
	"koncierge/internal/moves"
	"koncierge/internal/series"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The projection of the disks reads a week of the series of five minutes, or what the
// retention of the aggregates keeps of it, and is not read again before saturationEvery:
// the problems are made from this memory, never from the store.
const (
	saturationWindow = 7 * 24 * time.Hour
	saturationEvery  = 5 * time.Minute
)

// Scopes of a projection.
const (
	scopeBroker = "broker"
	scopeHost   = "host"
)

// SetSaturation sets the delay in days under which a disk that the trend fills is a problem,
// for every cluster; 0 turns the projection off, the problems and the route with it.
func (r *Registry) SetSaturation(days int) {
	for _, c := range r.list {
		c.satDays.Store(int32(days))
	}
}

// SetDiskTarget sets, for each cluster, its objective of filling of the disks in percent (alerts.disk_target): its own, else
// the default of the section.
func (r *Registry) SetDiskTarget(a config.Alerts) {
	r.diskTargets.Store(&a.DiskTargets)
	for _, c := range r.list {
		c.diskTarget.Store(int32(a.DiskTarget(c.Cfg.ID)))
	}
}

// DiskTarget is the objective of filling of the disks of the cluster, in percent.
func (c *Cluster) DiskTarget() int { return int(c.diskTarget.Load()) }

// SetAbandoned sets, for every cluster, the days after which a group that nobody reads and whose position stands still
// is set aside (alerts.abandoned_days); 0 never sets one aside.
func (r *Registry) SetAbandoned(days int) {
	for _, c := range r.list {
		c.abandoned.Store(int32(days))
	}
}

// statusStable is a disk that the trend does not fill: listed with all=true only.
const statusStable = "stable"

// satItem is what is known of one disk: the fullest log directory of a broker, or a file
// system of a host.
type satItem struct {
	Scope string `json:"scope"`
	// Name is the broker, or the host; Item the mount point of a host, or the fullest log
	// directory of a broker.
	Name string `json:"name"`
	Item string `json:"item,omitempty"`
	// Brokers are those that run on the host.
	Brokers []int32 `json:"brokers,omitempty"`
	// Status is full_in, insufficient_history while the readings do not cover a day, or
	// stable.
	Status string `json:"status"`
	// FullOn is the day the disk is full (Unix ms), the one that every page, problem and tool tells: the nearer of
	// the pace of the last day and of the trend of the week, FullBasis saying which (day or week). Absent when neither
	// says a date within 60 days.
	FullOn    int64  `json:"full_on,omitempty"`
	FullBasis string `json:"full_basis,omitempty"`
	// DaysLeft is the time to the day the trend of the week fills it, FullAt that day (Unix ms), PerDay the
	// share of the disk that the line fills in a day: with that trend only.
	DaysLeft *float64 `json:"days_left,omitempty"`
	FullAt   int64    `json:"full_at,omitempty"`
	PerDay   float64  `json:"per_day,omitempty"`
	// TargetDays is the time to the day the disk reaches the objective of filling of the cluster (alerts.disk_target),
	// at the pace of FullOn, from the last reading; TargetAt that day (Unix ms): 0 when the disk is already over it. For a
	// broker with full_in only, from the last reading of the objective at the call.
	TargetDays *float64 `json:"target_days,omitempty"`
	TargetAt   int64    `json:"target_at,omitempty"`
	rate       float64  // the share that FullOn's basis fills in a day
	at         int64    // the date of the projection (ms)
	// What the last day says (diag.DiskPace), UsedAt being the date (ms) of the last reading.
	Used       *float64 `json:"used,omitempty"`
	UsedAt     int64    `json:"used_at,omitempty"`
	TakenDay   *float64 `json:"taken_day,omitempty"`
	FullAtDay  int64    `json:"full_at_day,omitempty"`
	OverSince  int64    `json:"over_since,omitempty"`
	OverBefore bool     `json:"over_before,omitempty"`
}

// fullDays is the time from the projection to FullOn, in days.
func (it satItem) fullDays() float64 {
	return max(float64(it.FullOn-it.at)/float64(24*time.Hour.Milliseconds()), 0)
}

// satCache is the last projection of a cluster.
type satCache struct {
	mu    sync.Mutex
	at    time.Time
	items []satItem
	ok    bool   // read at least once
	sig   satSig // what there was to project then
}

// satSig is what there is to project: the brokers of the last reading, the file systems
// that the hosts gave and the objective of filling. A projection is read again as soon as it
// changes (the first reading of the hosts after the start), not only every five minutes.
type satSig struct{ brokers, mounts, target int }

// saturation gives the disks of the cluster that the trend fills, or cannot judge yet, as of
// the last five minutes.
func (c *Cluster) saturation(ctx context.Context) (items []satItem, at time.Time) {
	items, at = c.disks(ctx)
	return slices.DeleteFunc(slices.Clone(items), func(it satItem) bool { return it.Status == statusStable }), at
}

// disks is saturation with the stable disks. A reading that fails leaves the last one, and is
// tried again at the next call.
func (c *Cluster) disks(ctx context.Context) (items []satItem, at time.Time) {
	topo := (*source.Topology)(nil)
	if c.satDays.Load() > 0 && c.coll != nil {
		topo = c.coll.Latest().Topology
	}
	if topo == nil {
		return nil, time.Time{}
	}
	hosts := c.coll.Agents().Hosts
	sig := satSig{brokers: len(topo.Brokers), target: c.DiskTarget()}
	for _, h := range hosts {
		for k := range h.Values {
			if k.Metric == collector.HostFSUsed {
				sig.mounts++
			}
		}
	}
	s := &c.sat
	s.mu.Lock()
	defer s.mu.Unlock()
	if now := c.clk.Now(); !s.ok || sig != s.sig || now.Sub(s.at) >= saturationEvery || now.Before(s.at) {
		if items, err := c.projectDisks(ctx, now, topo, hosts); err != nil {
			if ctx.Err() == nil {
				c.log.Warn("projection of the disks", "cluster", c.Cfg.ID, "err", err)
			}
		} else {
			s.items, s.at, s.sig, s.ok = items, now, sig, true
		}
	}
	return s.items, s.at
}

// samplesOf reads the points of a series as shares, from 0 to 1.
func samplesOf(b series.Block, from, to int64) []diag.Sample {
	pts := b.Points(from, to+1)
	out := make([]diag.Sample, len(pts))
	for i, p := range pts {
		out[i] = diag.Sample{T: p.T, V: float64(p.V) / collector.MetricScale}
	}
	return out
}

// projectDisks reads the series of the disks of the brokers of the last reading, and of the
// file systems that the hosts last gave, and follows each trend.
func (c *Cluster) projectDisks(ctx context.Context, now time.Time, topo *source.Topology, hosts []collector.HostAgent) ([]satItem, error) {
	back := min(saturationWindow, c.Cfg.Retention.Aggregates)
	from, to := now.Add(-back).Unix(), now.Unix()
	var out []satItem
	add := func(it satItem, limit float64, samples []diag.Sample, cp brokerCopy) {
		if len(samples) == 0 {
			return
		}
		pace, p := projectDisk(samples, to, limit, cp)
		it.Used, it.UsedAt, it.TakenDay, it.FullAtDay = pace.Used, pace.At, pace.TakenDay, pace.FullAtDay
		it.OverSince, it.OverBefore = pace.OverSince, pace.OverBefore
		it.at = to * 1000
		if p.State == diag.StateFull {
			it.DaysLeft, it.FullAt, it.PerDay = &p.Days, p.FullAt, p.PerDay
		}
		it.FullOn, it.FullBasis, it.rate = diag.FullDate(p, pace)
		switch {
		case it.FullOn > 0:
			it.Status = diag.StateFull
		case p.State == diag.StateTooShort:
			it.Status = diag.StateTooShort
		default:
			it.Status = statusStable
		}
		out = append(out, it)
	}
	// A broker is over from its objective on, a file system beyond DiskFullWarn.
	brokerLimit := diag.DiskFullWarn
	if t := c.DiskTarget(); t > 0 {
		brokerLimit = float64(t) / 100
	}
	copies, err := c.copiedDisks(ctx, topo, now)
	if err != nil {
		return nil, err
	}
	for _, b := range topo.Brokers {
		samples, err := c.brokerDiskSamples(ctx, topo, b.ID, from, to)
		if err != nil {
			return nil, err
		}
		add(satItem{Scope: scopeBroker, Name: strconv.Itoa(int(b.ID)), Item: fullestDirName(topo, b.ID)}, brokerLimit, samples, copies[b.ID])
	}
	for _, h := range hosts {
		var mounts []string
		for k := range h.Values {
			if k.Metric == collector.HostFSUsed {
				mounts = append(mounts, k.Item)
			}
		}
		slices.Sort(mounts)
		for _, mount := range mounts {
			k := hostmetrics.Key{Metric: collector.HostFSUsed, Item: mount}
			blk, err := c.coll.Series(ctx, collector.KindHostMetric, collector.HostSeriesKey(h.Name, k), collector.StepAgg, from, to)
			if err != nil {
				return nil, err
			}
			add(satItem{Scope: scopeHost, Name: h.Name, Item: mount, Brokers: h.Brokers}, math.Nextafter(diag.DiskFullWarn, 1), samplesOf(blk, from, to), brokerCopy{})
		}
	}
	return out, nil
}

// brokerCopy is what the copies change in the disk of a broker, as shares of its size. Net is what came by copy and left at once in
// the last day, neither of which is growth; Ahead what a copy under way still brings (negative: still takes away), so that
// the date is that of the level the disk goes to. The zero value changes nothing.
type brokerCopy struct{ Net, Ahead float64 }

// projectDisk gives the pace and the trend of the samples of a disk, with what the copies changed taken out of them (the samples
// are not changed) and the date counted from where a copy under way leads. The level told (Used) stays the last reading.
func projectDisk(samples []diag.Sample, now int64, limit float64, cp brokerCopy) (diag.Pace, diag.Projection) {
	samples = diag.Discount(samples, cp.Net)
	pace := diag.DiskPace(samples, now, limit)
	if cp.Ahead != 0 {
		ahead := make([]diag.Sample, len(samples))
		for i, s := range samples {
			ahead[i] = diag.Sample{T: s.T, V: s.V + cp.Ahead}
		}
		pace.FullAtDay = diag.DiskPace(ahead, now, limit).FullAtDay
		return pace, diag.Project(ahead, now)
	}
	return pace, diag.Project(samples, now)
}

// diskCopies is the effect of the copies on the disk of each broker: what came and left in a day between old and topo (the sizes of
// what came read in the directories, those of what left given by goneSize, the size then of a replica), and what the moves under way
// still bring (moves.DisksOf, the figure of /moves/outside). A broker whose directories were not read, or whose size of a replica
// is not known, is taken for what is known of it.
func diskCopies(old, topo *source.Topology, goneSize diag.SizeFunc) map[int32]brokerCopy {
	disks := moves.DisksOf(movingItems(topo), topo)
	out := make(map[int32]brokerCopy, len(disks))
	for id, d := range disks {
		if d.Total > 0 {
			out[id] = brokerCopy{Ahead: float64(d.After-d.Used) / float64(d.Total)}
		}
	}
	if old == nil {
		return out
	}
	arrived, gone := diag.ReplicaChanges(old, topo)
	// A replica of a partition that did not exist before is data written since, not a copy of one.
	existed := map[source.PartitionRef]bool{}
	for i := range old.Topics {
		for _, p := range old.Topics[i].Partitions {
			existed[source.PartitionRef{Topic: old.Topics[i].Name, Partition: p.ID}] = true
		}
	}
	arrivedOn := map[source.ReplicaSize]bool{}
	for id, refs := range arrived {
		for _, ref := range refs {
			if !existed[ref] {
				continue
			}
			arrivedOn[source.ReplicaSize{Broker: id, Topic: ref.Topic, Partition: ref.Partition}] = true
		}
	}
	came, took := map[int32]int64{}, map[int32]int64{}
	for _, s := range topo.ReplicaSizes {
		if k := (source.ReplicaSize{Broker: s.Broker, Topic: s.Topic, Partition: s.Partition}); arrivedOn[k] && s.Size > 0 {
			came[s.Broker] += s.Size
		}
	}
	for id, refs := range gone {
		for _, ref := range refs {
			if n, known, _ := goneSize(ref.Topic, ref.Partition); known {
				took[id] += n
			}
		}
	}
	for id, d := range disks {
		cp := out[id]
		cp.Net = diag.CopyShare(came[id], took[id], d.Total)
		out[id] = cp
	}
	return out
}

func movingItems(topo *source.Topology) []store.MoveItem {
	items, _, _, _, _, _ := diag.MovingItems(topo, func(source.PartitionRef) bool { return true })
	return items
}

// copiedDisks reads the capture of a day before now, once for the whole cluster, and gives copyOf. Without that capture the copies
// of the last day are not known and only what the moves under way bring is told.
func (c *Cluster) copiedDisks(ctx context.Context, topo *source.Topology, now time.Time) (map[int32]brokerCopy, error) {
	then := now.Add(-time.Duration(diag.MinHistory) * time.Second).UnixMilli()
	var old *source.Topology
	if c.hist != nil {
		var err error
		if old, _, err = c.hist.StateAt(ctx, then); err != nil {
			return nil, err
		}
	}
	var gone diag.SizeFunc = func(string, int32) (int64, bool, bool) { return 0, false, false }
	if old != nil {
		_, left := diag.ReplicaChanges(old, topo)
		refs := map[source.PartitionRef]bool{}
		for _, list := range left {
			for _, ref := range list {
				refs[ref] = true
			}
		}
		if len(refs) > 0 {
			var err error
			if gone, err = c.sizesAt(ctx, old, then, func(ref source.PartitionRef, _ *source.Partition) bool { return refs[ref] }); err != nil {
				return nil, err
			}
		}
	}
	return diskCopies(old, topo, gone), nil
}

// brokerDiskSamples reads the readings of the share used of the fullest log directory of a broker: the bytes used over the size of
// the disk when the broker has one directory and bytes were kept for a day at least (exact to the byte), the share kept in thousandths otherwise.
func (c *Cluster) brokerDiskSamples(ctx context.Context, topo *source.Topology, id int32, from, to int64) ([]diag.Sample, error) {
	key := strconv.Itoa(int(id))
	if total := soleDirTotal(topo, id); total > 0 {
		blk, err := c.coll.Series(ctx, collector.KindBrokerDisk, key, collector.StepAgg, from, to)
		if err != nil {
			return nil, err
		}
		if pts := blk.Points(from, to+1); len(pts) > 1 && pts[len(pts)-1].T-pts[0].T >= diag.MinHistory {
			out := make([]diag.Sample, len(pts))
			for i, p := range pts {
				out[i] = diag.Sample{T: p.T, V: float64(p.V) / float64(total)}
			}
			return out, nil
		}
	}
	blk, err := c.coll.Series(ctx, collector.KindBrokerDiskRatio, key, collector.StepAgg, from, to)
	if err != nil {
		return nil, err
	}
	return samplesOf(blk, from, to), nil
}

// soleDirTotal is the size of the only log directory of a broker; 0 when it has none, several, or one that was not read.
func soleDirTotal(t *source.Topology, broker int32) int64 {
	var total int64
	n := 0
	for _, d := range t.LogDirs {
		if d.Broker == broker {
			n++
			total = d.Total
		}
	}
	if n != 1 {
		return 0
	}
	return max(total, 0)
}

// fullestDirName is the log directory of the broker that is the most filled, "" when none says
// its size.
func fullestDirName(t *source.Topology, broker int32) (dir string) {
	most := -1.0
	for _, d := range t.LogDirs {
		if d.Broker != broker || d.Total <= 0 || d.Usable < 0 {
			continue
		}
		if used := 1 - float64(d.Usable)/float64(d.Total); used > most {
			dir, most = d.Dir, used
		}
	}
	return dir
}

// withTarget gives the items with, for each broker that fills, the day the disk reaches the objective (percent). The cached
// items are not touched: the objective can change between two readings.
func withTarget(items []satItem, percent int) []satItem {
	out := slices.Clone(items)
	for i := range out {
		it := &out[i]
		if it.Scope != scopeBroker || it.FullOn == 0 || it.rate <= 0 || it.Used == nil {
			continue
		}
		days := max((float64(percent)/100-*it.Used)/it.rate, 0)
		it.TargetDays, it.TargetAt = &days, it.at+int64(days*86400*1000)
	}
	return out
}

// diskFills are the brokers whose disk the trend fills, as the diagnosis takes them.
func diskFills(items []satItem) []diag.DiskFill {
	var out []diag.DiskFill
	for _, it := range items {
		if it.Scope == scopeBroker && it.FullOn > 0 {
			id, _ := strconv.Atoi(it.Name)
			out = append(out, diag.DiskFill{Broker: int32(id), Days: it.fullDays(), FullAt: it.FullOn, PerDay: it.rate})
		}
	}
	return out
}

// hostFills are the file systems of the hosts that the trend fills, but those that a broker tells as its disk (held).
func hostFills(items []satItem, held func(host, mount string) bool) []diag.HostFill {
	var out []diag.HostFill
	for _, it := range items {
		if it.Scope == scopeHost && it.FullOn > 0 && !held(it.Name, it.Item) {
			out = append(out, diag.HostFill{Host: it.Name, Mount: it.Item, Brokers: slices.Clone(it.Brokers), Days: it.fullDays(), FullAt: it.FullOn, PerDay: it.rate})
		}
	}
	return out
}

// registerSaturation adds the route of the projection of the disks.
func registerSaturation(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/saturation", api.Reader, h.saturation)
}

// saturation gives the trend of the disks of the brokers and of the file systems of the
// hosts that have one, as of the last five minutes: the pages of a broker and of a host
// pick theirs. A steady disk, or one that empties, is listed with all=true only; a disk with
// less than a day of readings is listed, without a date. It is the live view's: the trend is that of now.
func (h *handlers) saturation(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	if c.satDays.Load() <= 0 {
		h.s.Fail(w, r, api.Error(http.StatusNotFound, "no_projection", "the projection of the disks is off (alerts.saturation_days is 0)"))
		return
	}
	read := c.saturation
	switch r.URL.Query().Get("all") {
	case "":
	case "true":
		read = c.disks
	default:
		h.s.Fail(w, r, api.BadRequest("all must be true"))
		return
	}
	items, at := read(r.Context())
	if at.IsZero() { // never read: the answer is of this moment
		at = c.clk.Now()
	}
	items = withTarget(items, c.DiskTarget())
	if items == nil {
		items = []satItem{}
	}
	api.WriteJSON(w, http.StatusOK, struct {
		At int64 `json:"at"`
		// Days is the delay under which a disk about to be full is a problem.
		Days  int       `json:"days"`
		Items []satItem `json:"items"`
	}{at.UnixMilli(), int(c.satDays.Load()), items})
}
