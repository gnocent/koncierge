package diag

import (
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/model"
	"koncierge/internal/source"
)

func oneTopic(rates map[string]float64) Input {
	topo := &source.Topology{
		Brokers: []source.Broker{{ID: 1}, {ID: 2}, {ID: 3}},
		Topics:  []source.Topic{{Name: "a.x.y", Partitions: []source.Partition{{Leader: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 2, 3}}}}},
		Groups:  []source.Group{{Name: "app", ProtocolType: "consumer", Members: []source.Member{{ID: "m"}}}},
	}
	topo.Sort()
	return Input{Topology: topo, Rates: rates, Lags: []GroupLag{{Group: "app", Topic: "a.x.y"}}}
}

// Before the first reading no rate is there: nothing of it is a 0 that was measured, the median included.
func TestARateThatIsNotThereIsNotMeasured(t *testing.T) {
	in := oneTopic(nil)
	in.Lags = nil
	fl := BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{Level: LevelTopics, View: ViewPhysical})
	if n := node(fl.Topics, "t:a.x.y"); !n.RatePartial {
		t.Errorf("topic: %+v", n)
	}
	for _, b := range fl.BrokerLoad {
		if !b.RatePartial || b.Uneven {
			t.Errorf("broker: %+v", b)
		}
	}
	if fl.BrokerMedian != nil {
		t.Errorf("median: %v", *fl.BrokerMedian)
	}
}

// A filter that keeps nothing leaves no broker to take a median of.
func TestNoBrokerHasNoMedian(t *testing.T) {
	fl := BuildFlow(oneTopic(map[string]float64{"a.x.y": 100}), model.NewFamilies(config.Families{}), FlowQuery{View: ViewPhysical, Search: "nothing"})
	if fl.BrokerMedian != nil {
		t.Errorf("median: %v", *fl.BrokerMedian)
	}
}

// The leader of one partition takes in, gives and the followers copy: that is not an uneven broker under a zoom or a filter.
func TestUnevenIsNotJudgedUnderAZoomOrAFilter(t *testing.T) {
	in := oneTopic(map[string]float64{"a.x.y": 100})
	in.Lags[0].Rate = 100
	f := model.NewFamilies(config.Families{})
	for name, q := range map[string]FlowQuery{
		"topic": {Topic: "a.x.y"}, "family": {Family: f.Topic("a.x.y")}, "group": {Group: "app"}, "group family": {GroupFamily: f.Group("app")},
		"search": {Search: "a.x"}, "trouble": {Trouble: true}, "topics": {Topics: []string{"a.x.y"}},
	} {
		q.View = ViewPhysical
		for _, b := range BuildFlow(in, f, q).BrokerLoad {
			if b.Uneven {
				t.Errorf("%s: %+v", name, b)
			}
		}
	}
}

// A sum that lacks a rate says so on the consumer group and on the producers too.
func TestAGroupAndItsProducersSayAFloor(t *testing.T) {
	in := oneTopic(nil)
	in.Lags[0].RateUnknown = true
	fl := BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{Level: LevelTopics})
	if n := node(fl.Groups, "g:app"); !n.RatePartial {
		t.Errorf("group: %+v", n)
	}
	if n := node(fl.Producers, "p:t:a.x.y"); !n.RatePartial {
		t.Errorf("producers: %+v", n)
	}
}

// At a date nothing says whether a group without member nor protocol type could be described: it is not said stopped.
func TestAtADateAGroupWithoutProtocolIsNotSaidStopped(t *testing.T) {
	for _, kind := range []string{"", "classic", "consumer", "share", "streams"} {
		in := oneTopic(map[string]float64{"a.x.y": 1})
		in.Topology.Groups[0] = source.Group{Name: "app", Type: kind}
		in.Lags[0].Lag, in.Past = 50, true
		fl := BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{Level: LevelTopics})
		if n := node(fl.Groups, "g:app"); n.Stopped || fl.StoppedGroups != 0 {
			t.Errorf("%q: %+v", kind, n)
		}
	}
}

// What a member holds is counted on the topics that the flow keeps.
func TestPeopleCountThePartitionsOfTheTopicsKept(t *testing.T) {
	topo := &source.Topology{
		Topics: []source.Topic{{Name: "orders.x.y", Partitions: make([]source.Partition, 3)}, {Name: "payments.x.y", Partitions: make([]source.Partition, 9)}},
		Groups: []source.Group{{Name: "app", Members: []source.Member{{ID: "m", Assigned: map[string][]int32{"orders.x.y": {0, 1, 2}, "payments.x.y": {0, 1, 2, 3, 4, 5, 6, 7, 8}}}}}},
	}
	topo.Sort()
	in := Input{Topology: topo, Lags: []GroupLag{{Group: "app", Topic: "orders.x.y"}, {Group: "app", Topic: "payments.x.y"}}}
	n := node(BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{Level: LevelTopics, People: true, Search: "orders"}).Groups, "g:app")
	if len(n.People) != 1 || n.People[0].Partitions != 3 {
		t.Errorf("%+v", n.People)
	}
}

// A consumer group that was not described has members that are not known, which is not none.
func TestAGroupNotDescribedHasUnknownMembers(t *testing.T) {
	for name, tc := range map[string]struct {
		group source.Group
		want  bool
	}{
		"described":   {source.Group{Name: "app"}, false},
		"undescribed": {source.Group{Name: "app", Undescribed: true}, true},
		"not listed":  {source.Group{Name: "other"}, true},
	} {
		in := oneTopic(map[string]float64{"a.x.y": 1})
		in.Topology.Groups[0] = tc.group
		n := node(BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{Level: LevelTopics}).Groups, "g:app")
		if n.MembersUnknown != tc.want {
			t.Errorf("%s: %+v", name, n)
		}
	}
}

// The count of the brokers walks every replica: it is made once for a topology.
func TestTheBrokersAreCountedOnce(t *testing.T) {
	in := oneTopic(nil)
	for id := int32(4); id <= 100; id++ { // enough for the set of the walk to be allocated
		in.Topology.Brokers = append(in.Topology.Brokers, source.Broker{ID: id})
	}
	if n := countBrokers(in); n != 100 {
		t.Fatalf("%d", n)
	}
	if allocs := testing.AllocsPerRun(20, func() { countBrokers(in) }); allocs > 2 {
		t.Errorf("%v allocations a call", allocs)
	}
}
