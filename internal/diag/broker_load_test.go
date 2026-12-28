package diag

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/model"
	"koncierge/internal/source"
)

// 36 brokers on three racks, each leading one partition copied to the next: broker 37 is empty, broker 38 is lost.
func TestBrokerLoad(t *testing.T) {
	topo := &source.Topology{}
	in := Input{Topology: topo, Rates: map[string]float64{}, Known: map[int32]source.Broker{38: {ID: 38, Rack: "c"}}}
	rack := func(id int32) string { return []string{"a", "b", "c"}[id%3] }
	for id := int32(1); id <= 37; id++ {
		topo.Brokers = append(topo.Brokers, source.Broker{ID: id, Rack: rack(id)})
	}
	for id := int32(1); id <= 36; id++ {
		name := fmt.Sprintf("t%02d", id)
		replicas := []int32{id, id%36 + 1}
		if id == 1 {
			replicas = append(replicas, 38)
		}
		topo.Topics = append(topo.Topics, source.Topic{Name: name, Partitions: []source.Partition{{Leader: id, Replicas: replicas, ISR: replicas}}})
		in.Rates[name] = 10
	}
	topo.Groups = []source.Group{{Name: "app", Coordinator: 2, Members: []source.Member{{ID: "m"}}}}
	in.Lags = []GroupLag{{Group: "app", Topic: "t05", Rate: 4}}
	topo.Sort()
	f := model.NewFamilies(config.Families{})
	fl := BuildFlow(in, f, FlowQuery{View: ViewPhysical})
	load := map[int32]BrokerLoad{}
	sums := map[string][3]float64{}
	for _, b := range fl.BrokerLoad {
		load[b.ID] = b
		s := sums["r:"+b.Rack]
		sums["r:"+b.Rack] = [3]float64{s[0] + b.Rate, s[1] + b.Read, s[2] + b.Replication}
	}
	if len(fl.BrokerLoad) != 38 || fl.BrokerMedian == nil || math.Abs(*fl.BrokerMedian-20) > 1e-9 {
		t.Fatalf("%d brokers, median %v", len(fl.BrokerLoad), fl.BrokerMedian)
	}
	for _, n := range fl.Brokers {
		s := sums[n.ID]
		if math.Abs(s[0]-n.Rate) > 1e-9 || math.Abs(s[1]-n.Read) > 1e-9 || math.Abs(s[2]-n.Replication) > 1e-9 {
			t.Errorf("rack %s: %v, node %+v", n.ID, s, n)
		}
	}
	if b := load[5]; b != (BrokerLoad{ID: 5, Rack: "c", Rate: 10, Read: 4, Replication: 10, Partitions: 1, Replicas: 2}) {
		t.Errorf("broker 5: %+v", b)
	}
	if b := load[2]; b.Coordinates != 1 {
		t.Errorf("coordinator: %+v", b)
	}
	if b := load[37]; b.Replicas != 0 || b.Down || b.Uneven {
		t.Errorf("empty: %+v", b)
	}
	if b := load[38]; !b.Down || b.Rack != "c" || b.Replicas != 1 || b.Uneven {
		t.Errorf("lost: %+v", b)
	}
	if fl := BuildFlow(in, f, FlowQuery{}); fl.BrokerLoad != nil || fl.BrokerMedian != nil {
		t.Errorf("the logical view says none: %+v", fl.BrokerLoad)
	}
	// Uneven from twice the median, not below.
	for rate, want := range map[float64]bool{30: true, 29: false} {
		in.Rates["t07"] = rate // broker 7 also copies 10: 40 or 39, the median 20
		for _, b := range BuildFlow(in, f, FlowQuery{View: ViewPhysical}).BrokerLoad {
			if b.ID == 7 && b.Uneven != want {
				t.Errorf("at %v: %+v", rate, b)
			}
		}
	}
}

// Under a zoom, the median is that of the brokers of what is shown: the others carry nothing of it and say nothing.
// None of them is judged uneven then.
func TestBrokerLoadUnderAZoom(t *testing.T) {
	topo := &source.Topology{}
	for id := int32(1); id <= 30; id++ {
		topo.Brokers = append(topo.Brokers, source.Broker{ID: id})
	}
	parts := func(leaders ...int32) []source.Partition {
		var out []source.Partition
		for i, l := range leaders {
			out = append(out, source.Partition{ID: int32(i), Leader: l, Replicas: []int32{l}, ISR: []int32{l}})
		}
		return out
	}
	// Every broker holds a replica of the wide topic, so none is empty.
	var all []int32
	for id := int32(1); id <= 30; id++ {
		all = append(all, id)
	}
	topo.Topics = []source.Topic{{Name: "even", Partitions: parts(1, 2, 3)}, {Name: "skew", Partitions: parts(1, 1, 1, 1, 2, 3)}, {Name: "wide", Partitions: parts(all...)}}
	topo.Sort()
	in := Input{Topology: topo, Rates: map[string]float64{"even": 30, "skew": 60, "wide": 30}}
	f := model.NewFamilies(config.Families{})
	for topic, want := range map[string]float64{"even": 10, "skew": 10} {
		fl := BuildFlow(in, f, FlowQuery{Topic: topic, View: ViewPhysical})
		uneven := slices.ContainsFunc(fl.BrokerLoad, func(b BrokerLoad) bool { return b.Uneven })
		if len(fl.BrokerLoad) != 30 || *fl.BrokerMedian != want || uneven {
			t.Errorf("%s: %d brokers, median %v, uneven %v", topic, len(fl.BrokerLoad), *fl.BrokerMedian, uneven)
		}
	}
}

// The rule of the lot: two brokers are never judged, and one that the collection set aside is out of the median.
func TestBrokerLoadNeedsALot(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}}}
	on := func(id int32) []source.Partition {
		return []source.Partition{{Leader: id, Replicas: []int32{id}, ISR: []int32{id}}}
	}
	topo.Topics = []source.Topic{{Name: "a", Partitions: on(1)}, {Name: "b", Partitions: on(2)}}
	in := Input{Topology: topo, Rates: map[string]float64{"a": 100, "b": 10, "c": 10, "d": 1000}}
	view := func() (uneven []int32, median float64) {
		fl := BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{View: ViewPhysical})
		for _, b := range fl.BrokerLoad {
			if b.Uneven {
				uneven = append(uneven, b.ID)
			}
		}
		return uneven, *fl.BrokerMedian
	}
	topo.Sort()
	if uneven, median := view(); uneven != nil || median != 55 {
		t.Errorf("two brokers: median %v, uneven %v", median, uneven)
	}
	topo.Topics = append(topo.Topics, source.Topic{Name: "c", Partitions: on(3)}, source.Topic{Name: "d", Partitions: on(4)})
	topo.Sort()
	in.Stale = map[int32]source.Stale{4: {Since: 1}}
	if uneven, median := view(); !slices.Equal(uneven, []int32{1}) || median != 10 {
		t.Errorf("broker 4 aside: median %v, uneven %v", median, uneven)
	}
}

// A sum that lacks a rate not measured says so, on the topic node and on the brokers: it is a floor, not the figure.
func TestASumThatLacksARateSaysSo(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}}, Groups: []source.Group{{Name: "app", Members: []source.Member{{ID: "m"}}}}}
	on := func(leader int32, replicas ...int32) []source.Partition {
		return []source.Partition{{Leader: leader, Replicas: replicas, ISR: replicas}}
	}
	topo.Topics = []source.Topic{{Name: "new.x.y", Partitions: on(1, 1, 2)}, {Name: "old.x.y", Partitions: on(3, 3)}, {Name: "read.x.y", Partitions: on(4, 4)}}
	topo.Sort()
	in := Input{Topology: topo, Rates: map[string]float64{"old.x.y": 5, "read.x.y": 5}, RateUnknown: map[string]bool{"new.x.y": true},
		Lags: []GroupLag{{Group: "app", Topic: "read.x.y", RateUnknown: true}}}
	f := model.NewFamilies(config.Families{})
	fl := BuildFlow(in, f, FlowQuery{Level: LevelTopics, View: ViewPhysical, NoReader: map[string]bool{"new.x.y": true, "old.x.y": true}})
	for id, want := range map[string]bool{"t:new.x.y": true, "t:old.x.y": false} {
		if n := node(fl.Topics, id); n.RatePartial != want {
			t.Errorf("%s: %+v", id, n)
		}
	}
	for _, b := range fl.BrokerLoad {
		if b.RatePartial != (b.ID != 3) { // led, copied, or read
			t.Errorf("broker: %+v", b)
		}
	}
}
