package clusters

import (
	"context"
	"net/http"
	"reflect"
	"slices"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/config"
	"koncierge/internal/diag"
)

// The thresholds of the settings, and what stands past each of them on the clusters the person sees. Nothing is read
// from a cluster nor worked out at length: the states are those of the view of the rules, the counts of the
// partitioning those the list of the topics left.

type limitCluster struct {
	ID string `json:"id"`
	// State is "past", "calm" or "unknown".
	State   string `json:"state"`
	Objects int    `json:"objects,omitempty"`
	// Unjudged is how many topics have no verdict (split_under, split_over): nothing is calm while there are some.
	Unjudged int `json:"unjudged,omitempty"`
	// At is when the counts of the partitioning were made (split_under, split_over).
	At int64 `json:"at,omitempty"`
	// Value is the threshold of a cluster that has its own.
	Value *float64 `json:"value,omitempty"`
}

type limitOut struct {
	Key      string   `json:"key"`
	Value    float64  `json:"value"`
	Severe   *float64 `json:"severe,omitempty"`
	Unit     string   `json:"unit"`
	Default  float64  `json:"default"`
	PastUnit string   `json:"past_unit"`
	Rings    bool     `json:"rings"`
	// Apply is "hot" or "restart".
	Apply string `json:"apply"`
	// Extra are the other figures of a threshold that has more than one.
	Extra    map[string]float64 `json:"extra,omitempty"`
	Clusters []limitCluster     `json:"clusters"`
}

type limitsOut struct {
	Limits []limitOut `json:"limits"`
	// Partial says that some clusters are not counted, without naming them.
	Partial bool `json:"partial,omitempty"`
}

// shippedLimits are the thresholds that a shipped problem is judged on.
var shippedLimits = []string{diag.KindDiskFull, diag.KindDiskSaturation, diag.KindCertExpiring, diag.KindProducerSilent, diag.KindFutureTimestamp}

const (
	limitSplitUnder = "split_under"
	limitSplitOver  = "split_over"
	limitAbandoned  = "abandoned"
	daySeconds      = 86400
)

// limitList gives the thresholds in force, without their clusters. All but the objective of the disks are the same on
// every cluster: any of them says them.
func (h *handlers) limitList() []limitOut {
	c := &Cluster{}
	c.satDays.Store(config.DefaultSaturationDays)
	c.abandoned.Store(config.DefaultAbandonedDays)
	if list := h.reg.List(); len(list) > 0 {
		c = list[0]
	}
	disk := float64(config.DefaultDiskTarget)
	if t := h.reg.diskTargets.Load(); t != nil && t.Default > 0 {
		disk = float64(t.Default)
	}
	warn, severe := c.certThresholds()
	part := c.partitioningCfg()
	silent := c.producerSilent()
	figure := func(v float64) *float64 { return &v }
	out := []limitOut{
		{Key: diag.KindDiskFull, Value: disk / 100, Severe: figure(diag.DiskFullSevere), Unit: "ratio", Default: config.DefaultDiskTarget / 100.0, PastUnit: "broker", Rings: true},
		{Key: diag.KindDiskSaturation, Value: float64(c.satDays.Load()) * daySeconds, Unit: "s", Default: config.DefaultSaturationDays * daySeconds, PastUnit: "broker", Rings: true},
		{Key: diag.KindCertExpiring, Value: warn.Seconds(), Severe: figure(severe.Seconds()), Unit: "s", Default: config.DefaultCertWarn.Seconds(), PastUnit: "certificate", Rings: true},
		{Key: diag.KindProducerSilent, Value: silent.DefaultSilence().Seconds(), Unit: "s", Default: config.DefaultSilence.Seconds(), PastUnit: "topic", Rings: true,
			Extra: map[string]float64{"min_rate": silent.Rate()}},
		{Key: diag.KindFutureTimestamp, Value: c.futureAhead().Seconds(), Unit: "s", Default: config.DefaultFutureAhead.Seconds(), PastUnit: "topic", Rings: true},
		{Key: limitSplitUnder, Value: part.Under(), Unit: "bytes_per_second", Default: config.DefaultUnderRate, PastUnit: "topic",
			Extra: map[string]float64{"under_disk_share": part.DiskShare(), "target_rate": part.Target()}},
		{Key: limitSplitOver, Value: part.Over(), Unit: "bytes_per_second", Default: config.DefaultOverRate, PastUnit: "topic",
			Extra: map[string]float64{"over_factor": part.Factor()}},
		{Key: limitAbandoned, Value: float64(c.abandoned.Load()) * daySeconds, Unit: "s", Default: config.DefaultAbandonedDays * daySeconds, PastUnit: "group"},
	}
	// the key of alerts that each threshold is written under
	written := map[string]string{diag.KindDiskFull: "disk_target", diag.KindDiskSaturation: "saturation_days", diag.KindCertExpiring: "certificates",
		diag.KindProducerSilent: "producer_silent", diag.KindFutureTimestamp: "future_timestamp", limitSplitUnder: "partitioning", limitSplitOver: "partitioning", limitAbandoned: "abandoned_days"}
	for i := range out {
		out[i].Apply = "restart"
		if slices.Contains(config.HotAlertKeys, written[out[i].Key]) {
			out[i].Apply = "hot"
		}
		out[i].Clusters = []limitCluster{}
	}
	return out
}

// limitStates gives what stands past each threshold on a cluster, in the order of limitList.
func (h *handlers) limitStates(ctx context.Context, c *Cluster) []limitCluster {
	unknown := limitCluster{ID: c.Cfg.ID, State: ruleUnknown}
	out := []limitCluster{}
	for range len(shippedLimits) + 3 {
		out = append(out, unknown)
	}
	if t := h.reg.diskTargets.Load(); t != nil {
		if own := t.Clusters[c.Cfg.ID]; own > 0 {
			v := float64(own) / 100
			out[0].Value = &v
		}
	}
	if c.err != nil || c.coll == nil {
		return out
	}
	for _, s := range h.shippedOf(ctx, c, nil, 0) {
		i := slices.Index(shippedLimits, s.Kind)
		if i < 0 {
			continue
		}
		switch s.State {
		case ruleCrossed, rulePast:
			out[i].State, out[i].Objects = rulePast, s.Objects
		case ruleCalm:
			out[i].State = ruleCalm
		}
	}
	under, over := &out[len(shippedLimits)], &out[len(shippedLimits)+1]
	// Counts made on other thresholds say nothing of those in force, and old ones nothing of the cluster of now.
	if n := c.partMemo.counts.Load(); n != nil && reflect.DeepEqual(n.cfg, c.partitioningCfg()) && c.failingSince.Load() == 0 && recent(c.clk.Now().UnixMilli(), n.at) {
		for _, s := range []struct {
			to *limitCluster
			n  int
		}{{under, n.under}, {over, n.over}} {
			s.to.Unjudged = n.unjudged
			switch {
			case s.n > 0:
				s.to.State, s.to.Objects, s.to.At = rulePast, s.n, n.at
			case n.unjudged == 0:
				s.to.State, s.to.At = ruleCalm, n.at
			}
		}
	}
	h.abandonedState(c, &out[len(shippedLimits)+2])
	return out
}

func (h *handlers) abandonedState(c *Cluster, out *limitCluster) {
	topo := c.coll.Latest().Topology
	days := int(c.abandoned.Load())
	if topo == nil || days <= 0 || c.failingSince.Load() != 0 {
		return
	}
	a := c.coll.Live()
	names, undated := abandonedGroups(topo, a.Manual, a.Activity, c.clk.Now().UnixMilli(), days)
	switch {
	case len(names) > 0:
		out.State, out.Objects = rulePast, len(names)
	case !undated && !topo.GroupsIncomplete:
		out.State = ruleCalm
	}
}

func (h *handlers) ruleLimits(w http.ResponseWriter, r *http.Request) {
	me := h.s.User(r)
	start := time.Now()
	out := limitsOut{Limits: h.limitList()}
	for _, c := range h.reg.List() {
		if me.RoleOn(c.Cfg.ID) == auth.RoleNone {
			out.Partial = true
			continue
		}
		for i, s := range h.limitStates(r.Context(), c) {
			out.Limits[i].Clusters = append(out.Limits[i].Clusters, s)
		}
	}
	h.reg.log.Debug("rules: limits", "took", time.Since(start))
	api.WriteJSON(w, http.StatusOK, out)
}
