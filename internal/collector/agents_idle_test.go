package collector

import (
	"testing"
	"time"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/source"
)

// idleOf plays two readings of a broker whose counter of idle time climbs by rate a second.
func idleOf(topo *source.Topology, active, rate float64) float64 {
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	mk := func(at time.Time, idle float64) brokermetrics.Sample {
		return brokermetrics.Sample{At: at, AllPools: true,
			Gauges:   map[brokermetrics.Metric]float64{brokermetrics.ActiveController: active},
			Counters: map[brokermetrics.Metric]float64{brokermetrics.RequestHandlerIdle: idle}}
	}
	rec := &brokerRec{}
	absorbBroker(rec, topo, 1, mk(at, 0))
	for _, p := range absorbBroker(rec, topo, 1, mk(at.Add(10*time.Second), rate*10e9)) {
		if p.key == "1|"+string(brokermetrics.RequestHandlerIdle) {
			return p.v
		}
	}
	return -1
}

func TestAnIdleBrokerIsNotReadAsBusyWithoutTheQuorum(t *testing.T) {
	// ZooKeeper: the active controller exports one pool, the counter stays under 1.
	if got := idleOf(&source.Topology{}, 1, 0.98); got != 0.98 {
		t.Errorf("active controller of a ZooKeeper cluster: %v, want 0.98", got)
	}
	// Quorum not read yet: the jitter of a broker at rest gives 1.001.
	if got := idleOf(&source.Topology{}, 0, 1.001); got != 1 {
		t.Errorf("jitter above 1 with no quorum: %v, want 1", got)
	}
	// Combined node confirmed by the quorum, and two pools seen without it.
	q := &source.Topology{Quorum: &source.Quorum{Voters: []int32{1}}}
	if got := idleOf(q, 1, 1.98); got < 0.97 || got > 0.99 {
		t.Errorf("combined node: %v, want 0.98", got)
	}
	if got := idleOf(&source.Topology{}, 1, 1.98); got < 0.97 || got > 0.99 {
		t.Errorf("two pools with no quorum: %v, want 0.98", got)
	}
}
