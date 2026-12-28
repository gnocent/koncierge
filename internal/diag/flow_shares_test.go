package diag

import (
	"slices"
	"strconv"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/model"
)

// In the physical view a leader takes what its partitions measure, their readers and followers with it; unmeasured, the
// partitions share evenly, and the broker and its links say so.
func TestFlowPhysicalShares(t *testing.T) {
	in, _ := simInput(t, "small")
	f := model.NewFamilies(config.Families{})
	tp := in.Topology.Topic("orders")
	in.Rates, in.Lags = map[string]float64{"orders": 600}, []GroupLag{{Group: "billing", Topic: "orders", Rate: 500}}
	hot := tp.Partitions[0].Leader
	rate := func(_ string, p int32) (float64, bool) {
		if p == tp.Partitions[0].ID {
			return 100, true
		}
		return 1, true
	}
	sum, mine, copied := 0.0, 0.0, map[int32]float64{}
	for _, p := range tp.Partitions {
		v, _ := rate("", p.ID)
		sum += v
		if p.Leader == hot {
			mine += v
		}
		for _, r := range p.Replicas {
			if r != p.Leader {
				copied[r] += v
			}
		}
	}
	id := "b:" + strconv.Itoa(int(hot))
	q := FlowQuery{Topic: "orders", View: ViewPhysical, Replication: true, PartRate: rate}
	fl := BuildFlow(in, f, q)
	total := fl.Topics[0].Rate
	n := node(fl.Brokers, id)
	if n == nil || !near(n.Rate, total*mine/sum) || n.Even {
		t.Fatalf("the hot leader: %+v, want %v", n, total*mine/sum)
	}
	read := 0.0
	for _, g := range fl.Groups {
		read += g.Rate
	}
	var served float64
	for _, l := range fl.Links {
		switch {
		case l.Kind == LinkLeader && l.Target == id && (!near(l.Rate, total*mine/sum) || l.Even):
			t.Errorf("leader link: %+v", l)
		case l.Kind == LinkRead && l.Source == id:
			served += l.Rate
			if l.Even {
				t.Errorf("read link: %+v", l)
			}
		case l.Kind == LinkReplica && l.Even:
			t.Errorf("replica link: %+v", l)
		}
	}
	if !near(served, read*mine/sum) {
		t.Errorf("read from the hot leader: %v, want %v", served, read*mine/sum)
	}
	for r, v := range copied {
		i := slices.IndexFunc(fl.BrokerLoad, func(b BrokerLoad) bool { return b.ID == r })
		if i < 0 || !near(fl.BrokerLoad[i].Replication, total*v/sum) {
			t.Errorf("copied by %d: want %v", r, total*v/sum)
		}
	}
	// What a group reads of its partitions, when measured, wins over what is produced into them.
	q.ReadOf = func(_, _ string, _ int32) (float64, bool) { return 1, true }
	led := 0.0
	for _, p := range tp.Partitions {
		if p.Leader == hot {
			led++
		}
	}
	if n := node(BuildFlow(in, f, q).Brokers, id); n == nil || !near(n.Read, read*led/float64(len(tp.Partitions))) {
		t.Errorf("read as measured: %+v", n)
	}
	q.PartRate, q.ReadOf = nil, nil
	fl = BuildFlow(in, f, q)
	if n := node(fl.Brokers, id); n == nil || !near(n.Rate, total*led/float64(len(tp.Partitions))) || !n.Even {
		t.Errorf("unmeasured: %+v", n)
	}
	for _, l := range fl.Links {
		if (l.Kind == LinkLeader || l.Kind == LinkRead && l.Source == id || l.Kind == LinkReplica) && !l.Even {
			t.Errorf("unmeasured link: %+v", l)
		}
	}
}
