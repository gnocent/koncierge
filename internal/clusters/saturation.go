package clusters

import (
	"context"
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
	"koncierge/internal/series"
	"koncierge/internal/source"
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

// satItem is the projection of one disk that has a trend to follow: the fullest log
// directory of a broker, or a file system of a host.
type satItem struct {
	Scope string `json:"scope"`
	// Name is the broker, or the host; Item the mount point of a host.
	Name string `json:"name"`
	Item string `json:"item,omitempty"`
	// Brokers are those that run on the host.
	Brokers []int32 `json:"brokers,omitempty"`
	// Status is full_in, or insufficient_history while the readings do not cover a day.
	Status string `json:"status"`
	// DaysLeft is the time to the day it is full, FullAt that day (Unix ms), PerDay the
	// share of the disk that the line fills in a day: with full_in only.
	DaysLeft *float64 `json:"days_left,omitempty"`
	FullAt   int64    `json:"full_at,omitempty"`
	PerDay   float64  `json:"per_day,omitempty"`
	// TargetDays is the time to the day the line reaches the objective of filling of the cluster (alerts.disk_target),
	// TargetAt that day (Unix ms): 0 when the line is already over it. For a broker with full_in only, from the last reading
	// of the objective at the call.
	TargetDays *float64 `json:"target_days,omitempty"`
	TargetAt   int64    `json:"target_at,omitempty"`
	level      float64  // the share that the line gives for now
}

// satCache is the last projection of a cluster.
type satCache struct {
	mu    sync.Mutex
	at    time.Time
	items []satItem
	ok    bool   // read at least once
	sig   satSig // what there was to project then
}

// satSig is what there is to project: the brokers of the last reading and the file systems
// that the hosts gave. A projection is read again as soon as it changes (the first reading
// of the hosts after the start), not only every five minutes.
type satSig struct{ brokers, mounts int }

// saturation gives the projection of the disks of the cluster as of the last five
// minutes. A reading that fails leaves the last one, and is tried again at the next call.
func (c *Cluster) saturation(ctx context.Context) (items []satItem, at time.Time) {
	topo := (*source.Topology)(nil)
	if c.satDays.Load() > 0 && c.coll != nil {
		topo = c.coll.Latest().Topology
	}
	if topo == nil {
		return nil, time.Time{}
	}
	hosts := c.coll.Agents().Hosts
	sig := satSig{brokers: len(topo.Brokers)}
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
	add := func(it satItem, samples []diag.Sample) {
		p := diag.Project(samples, to)
		switch p.State {
		case diag.StateTooShort:
			if len(samples) > 0 {
				it.Status = diag.StateTooShort
				out = append(out, it)
			}
		case diag.StateFull:
			it.Status, it.DaysLeft, it.FullAt, it.PerDay, it.level = diag.StateFull, &p.Days, p.FullAt, p.PerDay, p.Level
			out = append(out, it)
		}
	}
	for _, b := range topo.Brokers {
		blk, err := c.coll.Series(ctx, collector.KindBrokerDiskRatio, strconv.Itoa(int(b.ID)), collector.StepAgg, from, to)
		if err != nil {
			return nil, err
		}
		add(satItem{Scope: scopeBroker, Name: strconv.Itoa(int(b.ID))}, samplesOf(blk, from, to))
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
			add(satItem{Scope: scopeHost, Name: h.Name, Item: mount, Brokers: h.Brokers}, samplesOf(blk, from, to))
		}
	}
	return out, nil
}

// withTarget gives the items with, for each broker that fills, the day the line reaches the objective (percent). The cached
// items are not touched: the objective can change between two readings.
func withTarget(items []satItem, percent int) []satItem {
	out := slices.Clone(items)
	for i := range out {
		it := &out[i]
		if it.Scope != scopeBroker || it.DaysLeft == nil || it.PerDay <= 0 {
			continue
		}
		days := max((float64(percent)/100-it.level)/it.PerDay, 0)
		now := it.FullAt - int64(*it.DaysLeft*86400*1000)
		it.TargetDays, it.TargetAt = &days, now+int64(days*86400*1000)
	}
	return out
}

// diskFills are the brokers whose disk the trend fills, as the diagnosis takes them.
func diskFills(items []satItem) []diag.DiskFill {
	var out []diag.DiskFill
	for _, it := range items {
		if it.Scope == scopeBroker && it.DaysLeft != nil {
			id, _ := strconv.Atoi(it.Name)
			out = append(out, diag.DiskFill{Broker: int32(id), Days: *it.DaysLeft, FullAt: it.FullAt, PerDay: it.PerDay})
		}
	}
	return out
}

// hostFills are the file systems of the hosts that the trend fills.
func hostFills(items []satItem) []diag.HostFill {
	var out []diag.HostFill
	for _, it := range items {
		if it.Scope == scopeHost && it.DaysLeft != nil {
			out = append(out, diag.HostFill{Host: it.Name, Mount: it.Item, Brokers: slices.Clone(it.Brokers), Days: *it.DaysLeft, FullAt: it.FullAt, PerDay: it.PerDay})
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
// pick theirs. A steady disk, or one that empties, is not listed; a disk with less than a
// day of readings is, without a date. It is the live view's: the trend is that of now.
func (h *handlers) saturation(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	if c.satDays.Load() <= 0 {
		h.s.Fail(w, r, api.Error(http.StatusNotFound, "no_projection", "the projection of the disks is off (alerts.saturation_days is 0)"))
		return
	}
	items, at := c.saturation(r.Context())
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
