package clusters

import (
	"context"
	"testing"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/hostmetrics"
	"koncierge/internal/source"
)

// The disks are calm only when every broker present gives the size of one.
func TestDisksAreUnmeasuredWhileABrokerGivesNone(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	topo := &source.Topology{
		Brokers: []source.Broker{{ID: 1, Host: "a"}, {ID: 2, Host: "b"}, {ID: 3, Host: "c"}},
		LogDirs: []source.LogDir{{Broker: 1, Total: 100, Usable: 50}, {Broker: 2, Total: 100, Usable: 50}},
	}
	got := r.c.judged(context.Background(), diag.Input{Topology: topo})
	m := &fleetMemo{State: StateOK, Judged: got}
	for _, kind := range []string{"disk_full", "disk_imbalance"} {
		if s := shippedAfter(t, r, m, kind); s.State != ruleUnmeasured || s.Watched != 2 || s.Expected != 3 {
			t.Errorf("%s: %s %d/%d", kind, s.State, s.Watched, s.Expected)
		}
	}
}

// The fullest disk of the machines leaves out the disks that a broker holds: they are the problem of the broker.
func TestTheFullestDiskLeavesOutTheDisksOfTheBrokers(t *testing.T) {
	key := func(m hostmetrics.Metric, item string) hostmetrics.Key { return hostmetrics.Key{Metric: m, Item: item} }
	agents := (collector.Agents{HostsOn: true, Hosts: []collector.HostAgent{{Name: "a", Brokers: []int32{5}, OK: true, Tried: true, Values: map[hostmetrics.Key]float64{
		key(collector.HostFSUsed, "/data"): 0.95, key(hostmetrics.FSSize, "/data"): 1000, key(hostmetrics.FSAvail, "/data"): 50,
		key(collector.HostFSUsed, "/"): 0.6}}}})
	topo := &source.Topology{LogDirs: []source.LogDir{{Broker: 5, Dir: "/data/kafka", Total: 1000, Usable: 50}}}
	got := worstDisks(topo, agents)[diag.KindHostDiskFull]
	if got == nil || got.Name != "a /" {
		t.Errorf("%+v", got)
	}
}
