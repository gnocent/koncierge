package diag

import (
	"slices"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/model"
)

// The text of the filter is read word by word: a name, else a place, else a consumer, else a connector.
func TestReadSearch(t *testing.T) {
	in, _ := simInput(t, "small")
	f := model.NewFamilies(config.Families{})
	writers := map[string][]FlowWriter{"clickstream": {{Connect: "c1", Name: "JDBC-Source"}}, "audit-log": {{Connect: "c1", Name: "jdbc-audit"}}}
	read := func(text string) FlowSearch { return ReadSearch(in, f, writers, text) }

	if s := read("orders"); !slices.Equal(s.Names, []string{"orders"}) || len(s.Brokers) != 0 || s.emptyFlow {
		t.Errorf("one word: %+v", s)
	}
	if s := read("ORDERS Billing"); !slices.Equal(s.Names, []string{"orders", "billing"}) {
		t.Errorf("two words, any case: %+v", s)
	}
	if s := read("dc-b"); !slices.Equal(s.Brokers, []int32{5, 6, 7, 8}) || !slices.Equal(s.Places, []string{"dc-b"}) || len(s.Names) != 0 {
		t.Errorf("a rack: %+v", s)
	}
	if s := read("kafka-c"); !slices.Equal(s.Brokers, []int32{9, 10, 11, 12}) {
		t.Errorf("a machine: %+v", s)
	}
	// broker 1 is not broker 10, 11 or 12, however it is written.
	for _, text := range []string{"broker 1", "broker1", "1"} {
		if s := read(text); !slices.Equal(s.Brokers, []int32{1}) || s.emptyFlow {
			t.Errorf("%q: %+v", text, s)
		}
	}
	// Places cross: a rack and one of its brokers; two racks have none in common.
	if s := read("dc-b broker 6"); !slices.Equal(s.Brokers, []int32{6}) {
		t.Errorf("cross: %+v", s)
	}
	if s := read("dc-a dc-b"); len(s.Brokers) != 0 || !s.emptyFlow || len(s.Places) != 2 {
		t.Errorf("no broker in common: %+v", s)
	}
	if s := read("billing-2"); s.Members != 1 || !slices.Equal(s.Consumers, []string{"billing-2"}) || s.emptyFlow {
		t.Errorf("a consumer: %+v", s)
	}
	if s := read("10.45"); s.Members != 1 {
		t.Errorf("the machine of a consumer: %+v", s)
	}
	if s := read("JDBC"); len(s.topicSet) != 2 || !slices.Equal(s.Connectors, []string{"jdbc"}) {
		t.Errorf("a connector: %+v", s)
	}
	if s := read("orders zzz"); !slices.Equal(s.Unknown, []string{"zzz"}) || !s.emptyFlow {
		t.Errorf("an unknown word: %+v", s)
	}
	// A rack that is also a piece of a topic: the topic wins.
	topo := *in.Topology
	topo.Brokers = slices.Clone(topo.Brokers)
	topo.Brokers[0].Rack = "ord"
	in2 := in
	in2.Topology = &topo
	if s := ReadSearch(in2, f, nil, "ord"); !slices.Equal(s.Names, []string{"ord"}) || len(s.Brokers) != 0 {
		t.Errorf("the topic wins: %+v", s)
	}
}

func sumPaths(fl Flow) (paths, reads float64) {
	for _, p := range fl.Paths {
		paths += p.Rate
	}
	for _, l := range fl.Links {
		if l.Kind == LinkRead {
			reads += l.Rate
		}
	}
	return
}

// Under every reduction the chains still add up to the links that carry the reads.
func TestFlowSearchPathsAddUp(t *testing.T) {
	in, _ := simInput(t, "small")
	f := model.NewFamilies(config.Families{})
	for _, q := range []FlowQuery{
		{Search: "orders"}, {Search: "orders billing"}, {Search: "dc-b"}, {Search: "broker 3"}, {Search: "kafka-a orders"},
		{Search: "billing-2"}, {Search: "billing-2 dc-a"}, {Member: []string{"billing/" + in.Topology.Group("billing").Members[1].ID}},
	} {
		q.View, q.Paths, q.Members = ViewPhysical, true, true
		fl := BuildFlow(in, f, q)
		if p, r := sumPaths(fl); !near(p, r) || len(fl.Paths) == 0 {
			t.Errorf("%+v: paths %v, read links %v (%d paths)", q, p, r, len(fl.Paths))
		}
	}
	// Several words must all answer: a pair of orders and billing, not the other readers of orders or other topics of billing.
	fl := BuildFlow(in, f, FlowQuery{View: ViewPhysical, Paths: true, Search: "orders billing"})
	if fl.Search == nil || !slices.Equal(fl.Search.Names, []string{"orders", "billing"}) || len(fl.Topics) != 1 || len(fl.Groups) != 1 || fl.Groups[0].Name != "billing" {
		t.Errorf("two words: %+v %+v %+v", fl.Search, fl.Topics, fl.Groups)
	}
	// Nothing answers, or no broker is in common: an empty flow that says how the text was read.
	for _, text := range []string{"zzz", "dc-a dc-b"} {
		fl := BuildFlow(in, f, FlowQuery{View: ViewPhysical, Paths: true, Search: text})
		if len(fl.Topics) != 0 || len(fl.Groups) != 0 || len(fl.Paths) != 0 || fl.Search == nil || fl.Whole.Topics == 0 {
			t.Errorf("%q: %d topics, %d groups, %+v, whole %d", text, len(fl.Topics), len(fl.Groups), fl.Search, fl.Whole.Topics)
		}
	}
	// A place reduces to its brokers, as broker= does.
	byText := BuildFlow(in, f, FlowQuery{View: ViewPhysical, Paths: true, Search: "dc-b"})
	byID := BuildFlow(in, f, FlowQuery{View: ViewPhysical, Paths: true, Broker: "5,6,7,8"})
	if len(byText.Brokers) != 4 || len(byText.Paths) != len(byID.Paths) || byText.AskedRack != "dc-b" || byText.Unreduced == nil {
		t.Errorf("a rack: %d brokers, %d paths against %d, rack %q", len(byText.Brokers), len(byText.Paths), len(byID.Paths), byText.AskedRack)
	}
	// Crossed with broker=.
	if fl := BuildFlow(in, f, FlowQuery{View: ViewPhysical, Paths: true, Search: "dc-b", Broker: "6,9"}); len(fl.Brokers) != 1 || fl.Brokers[0].ID != "b:6" {
		t.Errorf("crossed: %+v", fl.Brokers)
	}
}

// Reduced to a consumer, only the partitions it holds and their reads are left, with the rates of those partitions.
func TestFlowReducedToMembers(t *testing.T) {
	in, _ := simInput(t, "small")
	f := model.NewFamilies(config.Families{})
	whole := BuildFlow(in, f, FlowQuery{View: ViewPhysical, Paths: true, Members: true, Topic: "orders", Group: "billing"})
	orders := in.Rates["orders"]
	for name, q := range map[string]FlowQuery{
		"text":  {Search: "billing-2"},
		"param": {Member: []string{"billing/" + in.Topology.Group("billing").Members[1].ID}},
	} {
		q.View, q.Paths, q.Members = ViewPhysical, true, true
		fl := BuildFlow(in, f, q)
		if len(fl.Topics) != 1 || len(fl.Groups) != 1 || fl.ConsumersTotal != 1 {
			t.Fatalf("%s: %d topics, %d groups, %d consumers", name, len(fl.Topics), len(fl.Groups), fl.ConsumersTotal)
		}
		// Three of the six partitions of orders, produced evenly.
		if tp := fl.Topics[0]; tp.Name != "orders" || tp.Partitions != 3 || !near(tp.Rate, orders/2) {
			t.Errorf("%s: topic %+v for %v", name, tp, orders)
		}
		if g := fl.Groups[0]; !near(g.Rate, whole.Groups[0].Rate/2) {
			t.Errorf("%s: group reads %v of %v", name, g.Rate, whole.Groups[0].Rate)
		}
		var brokers float64
		for _, b := range fl.Brokers {
			brokers += b.Rate
		}
		if !near(brokers, orders/2) || !near(fl.Producers[0].Rate, orders/2) {
			t.Errorf("%s: brokers %v, producers %v for %v", name, brokers, fl.Producers[0].Rate, orders)
		}
		if p, r := sumPaths(fl); !near(p, r) || !near(p, whole.Groups[0].Rate/2) {
			t.Errorf("%s: paths %v, links %v", name, p, r)
		}
		for _, p := range fl.Paths {
			if p.Member == "" || p.Member != fl.Members[0].ID && len(fl.Members) == 1 {
				t.Errorf("%s: path %+v", name, p)
			}
		}
	}
}

// level=auto is the topics for a scope of 14 or fewer, the families beyond.
func TestFlowLevelAuto(t *testing.T) {
	in, _ := simInput(t, "small")
	f := model.NewFamilies(config.Families{})
	if fl := BuildFlow(in, f, FlowQuery{Level: LevelAuto}); fl.Level != LevelTopics || fl.TopicsTotal > autoTopics {
		t.Errorf("small: %s, %d topics", fl.Level, fl.TopicsTotal)
	}
	big, _ := simInput(t, "showcase3")
	if probe := BuildFlow(big, f, FlowQuery{Level: LevelTopics}); probe.TopicsTotal <= autoTopics {
		t.Skipf("showcase3 has %d topics", probe.TopicsTotal)
	}
	if fl := BuildFlow(big, f, FlowQuery{Level: LevelAuto}); fl.Level != LevelFamilies {
		t.Errorf("showcase3: %s", fl.Level)
	}
	if fl := BuildFlow(big, f, FlowQuery{Level: LevelAuto, Family: "logistics.tracking"}); fl.Level != LevelFamily {
		t.Errorf("a family zoomed: %s", fl.Level)
	}
}

// A consumer has the same figures alone as in the whole flow, even when its partition weighs more than the others: the
// reduction picks partitions, it does not share the pair again.
func TestAReducedConsumerKeepsItsFigures(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	heavy := map[int32]float64{0: 9, 1: 1}
	in, q := splitInput(map[int32]int64{0: 90, 1: 10}, heavy)
	q.Group, q.View, q.Paths = "", ViewPhysical, true
	whole := BuildFlow(in, f, q)
	wg := whole.Groups[0]
	if !near(wg.Rate, 4) || wg.Lag != 100 {
		t.Fatalf("whole group %+v", wg)
	}
	for _, id := range []string{"m0", "m1"} {
		rq := q
		rq.Member = []string{"billing/" + id}
		fl := BuildFlow(in, f, rq)
		mine, all := node(fl.Members, "m:billing/"+id), node(whole.Members, "m:billing/"+id)
		if mine == nil || all == nil || mine.Lag != all.Lag || !near(mine.Rate, all.Rate) || mine.Even {
			t.Fatalf("%s: member %+v, whole %+v", id, mine, all)
		}
		if len(fl.Groups) != 1 || fl.Groups[0].Lag != all.Lag || !near(fl.Groups[0].Rate, all.Rate) {
			t.Errorf("%s: groups %v, member lag %d rate %v", id, fl.Groups, all.Lag, all.Rate)
		}
		if tp := fl.Topics[0]; tp.Lag != all.Lag {
			t.Errorf("%s: topic lag %d, member %d", id, tp.Lag, all.Lag)
		}
		if p, r := sumPaths(fl); !near(p, all.Rate) || !near(r, all.Rate) {
			t.Errorf("%s: paths %v, links %v, member %v", id, p, r, all.Rate)
		}
	}
}
