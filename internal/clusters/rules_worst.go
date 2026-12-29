package clusters

import (
	"strconv"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/source"
	"koncierge/internal/streams"
)

// shippedShown is how many objects a shipped problem names in the view of the rules.
const shippedShown = 3

// ruleLimit is the threshold in force of a shipped problem.
type ruleLimit struct {
	Value float64 `json:"value"`
	Unit  string  `json:"unit"`
}

type shippedItem struct {
	Name    string        `json:"name"`
	Measure *diag.Measure `json:"measure,omitempty"`
}

// shippedLimit is the threshold of a problem that has a figure for one; nil for the others and for a detector that is off.
func (c *Cluster) shippedLimit(kind string) *ruleLimit {
	var v float64
	unit := "s"
	switch kind {
	case diag.KindDiskFull:
		v, unit = diag.DiskFullWarn, "ratio"
		if t := c.DiskTarget(); t > 0 {
			v = float64(t) / 100
		}
	case diag.KindHostDiskFull:
		v, unit = diag.HostDiskWarn, "ratio"
	case diag.KindDiskSaturation, diag.KindHostDiskSaturation:
		v = float64(c.satDays.Load()) * 86400
	case diag.KindCertExpiring:
		warn, _ := c.certThresholds()
		v = warn.Seconds()
	case diag.KindProducerSilent:
		v = c.producerSilent().DefaultSilence().Seconds()
	case diag.KindFutureTimestamp:
		v = c.futureAhead().Seconds()
	case diag.KindThreadsSaturated, diag.KindNetworkThreadsSaturated:
		v, unit = diag.IdleWarn, "ratio"
	case diag.KindDiskImbalance:
		v, unit = diag.DiskSpread, "ratio"
	case diag.KindRebalancing:
		v, unit = diag.RebalancesMany, "count"
	case diag.KindLeadersNotPreferred:
		v = preferredAfter.Seconds()
	case diag.KindGroupNoPosition:
		v = collector.NoPositionGrace.Seconds()
	case diag.KindGroupEmptied:
		v = diag.EmptiedAfter.Seconds()
	case diag.KindMemberLagging:
		v = diag.MemberLaggingAfter.Seconds()
	case diag.KindGroupLate:
		v = diag.DelayBad
	case diag.KindStreamsNotPurged:
		v = float64(streams.StuckAfterMs) / 1000
	}
	if v <= 0 {
		return nil
	}
	return &ruleLimit{Value: v, Unit: unit}
}

// shippedItems gives the first objects of the issues of a kind, in their order, and their highest severity. An issue that
// lists none is about its subject.
func shippedItems(issues []FleetIssue) (items []shippedItem, severity string) {
	rank := map[string]int{diag.Info: 1, diag.Warn: 2, diag.Severe: 3}
	for _, is := range issues {
		if rank[is.Severity] > rank[severity] {
			severity = is.Severity
		}
		for _, it := range is.Items {
			items = append(items, shippedItem{Name: it.Name, Measure: it.Measure})
		}
		if len(is.Items) == 0 && is.Subject != "" {
			items = append(items, shippedItem{Name: is.Subject})
		}
	}
	return items[:min(len(items), shippedShown)], severity
}

// worstDisks gives the fullest log directory of the brokers and file system of the hosts, under their problem.
func worstDisks(topo *source.Topology, agents collector.Agents) map[string]*ruleObjectOut {
	out := map[string]*ruleObjectOut{}
	worst := func(kind, name string, used float64) {
		if w := out[kind]; w == nil || used > w.Value || used == w.Value && name < w.Name {
			out[kind] = &ruleObjectOut{Name: name, Value: used}
		}
	}
	for _, d := range topo.LogDirs {
		if d.Total > 0 && d.Usable >= 0 {
			worst(diag.KindDiskFull, strconv.Itoa(int(d.Broker)), 1-float64(d.Usable)/float64(d.Total))
		}
	}
	if agents.HostsOn {
		for _, h := range agents.Hosts {
			for k, v := range h.Values {
				// The disk of a log directory is the problem of its broker: the machine does not tell it a second time.
				if k.Metric == collector.HostFSUsed && !brokerHoldsFS(topo, h, k.Item) {
					worst(diag.KindHostDiskFull, h.Name+" "+k.Item, v)
				}
			}
		}
	}
	return out
}

// worstNear adds to the fullest disk its distance to the threshold.
func worstNear(w *ruleObjectOut, limit *ruleLimit) *ruleObjectOut {
	if w == nil || limit == nil {
		return w
	}
	o := *w
	near := min(o.Value/limit.Value, 1)
	o.Near = &near
	return &o
}

// minDurationMs is how long a problem must last before its alert opens, nil without alerts: 0 is a setting.
func (h *handlers) minDurationMs() *int64 {
	if h.reg.alerts == nil {
		return nil
	}
	ms := h.reg.alerts.MinDuration().Milliseconds()
	return &ms
}
