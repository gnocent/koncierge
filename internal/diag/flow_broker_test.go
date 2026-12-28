package diag

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/model"
	"koncierge/internal/source"
)

// Asking for a broker narrows the drawing, never a figure: a topic keeps all its readers, the broker all it copies and coordinates.
func TestFlowOfOneBrokerKeepsTheFigures(t *testing.T) {
	aware := map[string]string{"replica.selector.class": source.RackAwareSelector}
	in := Input{
		Topology: &source.Topology{
			Brokers: []source.Broker{{ID: 1, Rack: "a", Config: aware}, {ID: 2, Rack: "b", Config: aware}, {ID: 3, Rack: "c"}},
			Topics: []source.Topic{
				{Name: "led", Partitions: []source.Partition{{ID: 0, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1, 2}}}},
				{Name: "copied", Partitions: []source.Partition{{ID: 0, Leader: 2, Replicas: []int32{2, 1}, ISR: []int32{2, 1}}}},
				{Name: "elsewhere", Partitions: []source.Partition{{ID: 0, Leader: 2, Replicas: []int32{2}, ISR: []int32{2}}}},
			},
			// By name, as a topology keeps them. near reads led from broker 2, the copy of its rack; far touches nothing of 1, which coordinates it.
			Groups: []source.Group{
				{Name: "far", Coordinator: 1, Members: []source.Member{{ID: "f", Assigned: map[string][]int32{"elsewhere": {0}}}}},
				{Name: "here", Coordinator: 2, Members: []source.Member{{ID: "h", Rack: "a", Assigned: map[string][]int32{"led": {0}}}}},
				{Name: "near", Coordinator: 1, Members: []source.Member{{ID: "n", Rack: "b", Assigned: map[string][]int32{"led": {0}}}}},
			},
		},
		Lags:  []GroupLag{{Group: "here", Topic: "led", Lag: 5, Rate: 1}, {Group: "near", Topic: "led", Lag: 7, Rate: 2}, {Group: "far", Topic: "elsewhere", Rate: 3}},
		Rates: map[string]float64{"led": 10, "copied": 20, "elsewhere": 30},
	}
	f := model.NewFamilies(config.Families{})
	q := FlowQuery{View: ViewPhysical, Level: LevelTopics}
	all := BuildFlow(in, f, q)
	q.Broker = "1"
	one := BuildFlow(in, f, q)
	topic, whole := node(one.Topics, "t:led"), node(all.Topics, "t:led")
	if topic == nil || topic.Readers != whole.Readers || topic.Lag != whole.Lag || topic.Lag != 12 {
		t.Errorf("the topic: %+v, whole %+v", topic, whole)
	}
	if len(one.Groups) != 1 || one.Groups[0].ID != "g:here" || one.GroupsTotal != 1 {
		t.Errorf("who reads from 1: %+v", one.Groups)
	}
	i := slices.IndexFunc(all.BrokerLoad, func(b BrokerLoad) bool { return b.ID == 1 })
	want := all.BrokerLoad[i]
	if len(one.BrokerLoad) != 1 || one.BrokerLoad[0] != want || one.BrokerMedian != nil || want.Coordinates != 2 || want.Replication != 20 {
		t.Errorf("the loads: %+v, whole %+v", one.BrokerLoad, all.BrokerLoad)
	}
	if n := node(one.Brokers, "b:1"); n == nil || n.Coordinates != want.Coordinates || n.Replication != want.Replication {
		t.Errorf("the node: %+v, load %+v", n, want)
	}
	q.Broker = "3"
	if idle := BuildFlow(in, f, q); len(idle.Brokers) != 1 || idle.Brokers[0].ID != "b:3" || idle.Brokers[0].Rate != 0 || len(idle.Topics) != 0 {
		t.Errorf("a broker that leads nothing: %+v", idle.Brokers)
	}
	q.Broker = "9"
	if none := BuildFlow(in, f, q); len(none.Brokers) != 0 {
		t.Errorf("unknown broker: %+v", none.Brokers)
	}
}

// Several brokers are taken together: each keeps its own figures, their total is the sum, and a rack is named when they are all of it.
func TestFlowOfSeveralBrokers(t *testing.T) {
	part := func(leader, copy int32) []source.Partition {
		return []source.Partition{{ID: 0, Leader: leader, Replicas: []int32{leader, copy}, ISR: []int32{leader, copy}}}
	}
	in := Input{
		Topology: &source.Topology{
			Brokers: []source.Broker{{ID: 1, Rack: "a", Host: "m1"}, {ID: 2, Rack: "a", Host: "m1"}, {ID: 3, Rack: "b", Host: "m2"}, {ID: 4, Rack: "b", Host: "m3"}},
			Topics:  []source.Topic{{Name: "one", Partitions: part(1, 2)}, {Name: "two", Partitions: part(2, 3)}, {Name: "out", Partitions: part(3, 4)}},
			Groups:  []source.Group{{Name: "r1", Coordinator: 1}, {Name: "r3", Coordinator: 3}},
		},
		Lags:  []GroupLag{{Group: "r1", Topic: "one", Rate: 1}, {Group: "r1", Topic: "two", Rate: 2}, {Group: "r3", Topic: "out", Rate: 3}},
		Rates: map[string]float64{"one": 10, "two": 20, "out": 30},
	}
	f := model.NewFamilies(config.Families{})
	q := FlowQuery{View: ViewPhysical, Level: LevelTopics, Middle: MiddleRacks, Replication: true}
	all := BuildFlow(in, f, q)
	q.Broker = "1,2"
	both := BuildFlow(in, f, q)
	if len(both.Brokers) != 3 || node(both.Brokers, "b:1") == nil || node(both.Brokers, "b:2") == nil || len(both.BrokerLoad) != 2 || both.BrokerMedian != nil || both.AskedRack != "a" || both.AskedHost != "m1" {
		t.Fatalf("the brokers: %+v, loads %+v, rack %q, machine %q", both.Brokers, both.BrokerLoad, both.AskedRack, both.AskedHost)
	}
	var rate, copied float64
	for _, b := range all.BrokerLoad {
		if b.ID <= 2 {
			rate, copied = rate+b.Rate, copied+b.Replication
		}
	}
	got, links, replicas := 0.0, 0.0, 0
	for _, b := range both.BrokerLoad {
		got += b.Rate
	}
	for _, l := range both.Links {
		switch l.Kind {
		case LinkLeader:
			links += l.Rate
		case LinkReplica:
			replicas++
		}
	}
	// 1→2 joins the two brokers asked and is there once; 2→3 leaves them; 3→4 is not theirs.
	if got != rate || links != rate || rate != 30 || both.Replication != copied || copied != 10 || replicas != 2 {
		t.Errorf("produced %v and %v of %v, copied %v of %v, %d links of replication", got, links, rate, both.Replication, copied, replicas)
	}
	if len(both.Topics) != 2 || len(both.Groups) != 1 || both.Groups[0].ID != "g:r1" {
		t.Errorf("topics %+v, groups %+v", both.Topics, both.Groups)
	}
	q.Broker = "1,3"
	if mixed := BuildFlow(in, f, q); mixed.AskedRack != "" || mixed.AskedHost != "" || len(mixed.BrokerLoad) != 2 {
		t.Errorf("two racks: %q, %q, %+v", mixed.AskedRack, mixed.AskedHost, mixed.BrokerLoad)
	}
	// A rack of two machines, then one broker alone, which is told by its number.
	q.Broker = "3,4"
	if two := BuildFlow(in, f, q); two.AskedRack != "b" || two.AskedHost != "" {
		t.Errorf("two machines of a rack: %q, %q", two.AskedRack, two.AskedHost)
	}
	q.Broker = "3"
	if one := BuildFlow(in, f, q); one.AskedRack != "" || one.AskedHost != "" {
		t.Errorf("one broker: %q, %q", one.AskedRack, one.AskedHost)
	}
}

// A topic that the broker only copies gives nothing to the node of its family: neither lag, nor readers, nor late readings.
func TestFlowOfOneBrokerLeavesOutTheTopicsItOnlyCopies(t *testing.T) {
	in := Input{
		Topology: &source.Topology{
			Brokers: []source.Broker{{ID: 1}, {ID: 2}},
			Topics: []source.Topic{
				{Name: "f.one.a", Partitions: []source.Partition{{ID: 0, Leader: 1, Replicas: []int32{1}, ISR: []int32{1}}}},
				{Name: "f.one.b", Partitions: []source.Partition{{ID: 0, Leader: 2, Replicas: []int32{2, 1}, ISR: []int32{2, 1}}}},
			},
			Groups: []source.Group{{Name: "ra"}, {Name: "rb"}},
		},
		Lags:  []GroupLag{{Group: "ra", Topic: "f.one.a", Lag: 5, Rate: 1}, {Group: "rb", Topic: "f.one.b", Lag: 700, Rate: 2}},
		Rates: map[string]float64{"f.one.a": 10, "f.one.b": 20},
	}
	f := model.NewFamilies(config.Families{})
	family := f.Topic("f.one.a")
	for name, q := range map[string]FlowQuery{
		"by family":     {View: ViewPhysical, Middle: MiddleRacks, Broker: "1"},
		"in the family": {View: ViewPhysical, Family: family, Broker: "1"},
	} {
		out := BuildFlow(in, f, q)
		n := node(out.Topics, "f:"+family)
		if q.Family != "" {
			n = node(out.Scope, "f:"+family)
		}
		if n == nil || n.Count != 1 || n.Lag != 5 || n.Readers != 1 || n.Pairs != 1 {
			t.Errorf("%s: %+v", name, n)
		}
	}
}

// The head of a reduced screen speaks of the whole cluster: the answer carries the flow as it is without the brokers.
func TestFlowOfOneBrokerCarriesTheUnreducedFlow(t *testing.T) {
	in := Input{
		Topology: &source.Topology{
			Brokers: []source.Broker{{ID: 1}, {ID: 2}},
			Topics: []source.Topic{
				{Name: "a", Partitions: []source.Partition{{ID: 0, Leader: 1, Replicas: []int32{1}, ISR: []int32{1}}}},
				{Name: "b", Partitions: []source.Partition{{ID: 0, Leader: 2, Replicas: []int32{2}, ISR: []int32{2}}}},
			},
			Groups: []source.Group{{Name: "ra"}, {Name: "rb"}},
		},
		Lags:  []GroupLag{{Group: "ra", Topic: "a", Lag: 5, Rate: 1}, {Group: "rb", Topic: "b", Lag: 7, Rate: 2}},
		Rates: map[string]float64{"a": 10, "b": 20},
	}
	f := model.NewFamilies(config.Families{})
	q := FlowQuery{View: ViewPhysical, Level: LevelTopics}
	all := BuildFlow(in, f, q)
	if all.Unreduced != nil {
		t.Errorf("nothing is reduced: %+v", all.Unreduced)
	}
	q.Broker = "1"
	one := BuildFlow(in, f, q)
	u := one.Unreduced
	if u == nil || u.Reads != all.Reads || u.GroupsTotal != 2 || len(u.Topics) != 2 || len(u.Groups) != 2 || u.Unreduced != nil || one.Reads.Total != 1 {
		t.Errorf("unreduced: %+v; reduced reads %+v", u, one.Reads)
	}
}

// The brokers asked are all drawn, past the size at which the others fold: a rack of 35 is answered broker by broker.
func TestFlowOfMoreBrokersThanAColumnHolds(t *testing.T) {
	topo := &source.Topology{}
	var ids []string
	for id := int32(1); id <= 40; id++ {
		rack := "a"
		if id > 35 {
			rack = "b"
		} else {
			ids = append(ids, strconv.Itoa(int(id)))
		}
		topo.Brokers = append(topo.Brokers, source.Broker{ID: id, Rack: rack})
		topo.Topics = append(topo.Topics, source.Topic{Name: fmt.Sprintf("t%02d", id), Partitions: []source.Partition{{ID: 0, Leader: id, Replicas: []int32{id}, ISR: []int32{id}}}})
	}
	out := BuildFlow(Input{Topology: topo}, model.NewFamilies(config.Families{}), FlowQuery{View: ViewPhysical, Middle: MiddleRacks, Broker: strings.Join(ids, ",")})
	for _, id := range ids {
		if node(out.Brokers, "b:"+id) == nil {
			t.Fatalf("broker %s is folded: %d nodes", id, len(out.Brokers))
		}
	}
	if len(out.Brokers) != 35 || out.AskedRack != "a" {
		t.Errorf("%d nodes, rack %q", len(out.Brokers), out.AskedRack)
	}
}
