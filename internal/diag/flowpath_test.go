package diag

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/model"
	"koncierge/internal/sim"
	"koncierge/internal/source"
)

// simInput reads a simulated cluster twice, a minute apart, and gives what the
// collector would: the rate produced into each topic, and the lag and the
// speed of each group on each topic.
func simInput(t *testing.T, preset string) (Input, *sim.Cluster) {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewManual(t0)
	c, err := sim.New(preset, clk)
	if err != nil {
		t.Fatal(err)
	}
	first, err := c.Offsets(ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Minute)
	second, err := c.Offsets(ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	topo := read(t, c)
	sum := func(m map[int32]int64) (n int64) {
		for _, v := range m {
			n += v
		}
		return n
	}
	in := Input{Topology: topo, Known: known(topo), Rates: map[string]float64{}}
	for topic, end := range second.End {
		in.Rates[topic] = float64(sum(end)-sum(first.End[topic])) / 60
	}
	for group, topics := range second.Commits {
		for topic, commits := range topics {
			var lag int64
			for p, v := range commits {
				lag += max(0, second.End[topic][p]-v)
			}
			rate := float64(sum(commits)-sum(first.Commits[group][topic])) / 60
			in.Lags = append(in.Lags, GroupLag{Group: group, Topic: topic, Lag: lag, Rate: rate})
		}
	}
	slices.SortFunc(in.Lags, func(a, b GroupLag) int {
		return cmp.Or(cmp.Compare(a.Group, b.Group), cmp.Compare(a.Topic, b.Topic))
	})
	return in, c
}

func near(a, b float64) bool { return math.Abs(a-b) <= 1e-6*math.Max(1, math.Abs(b)) }

// coherent checks the sums of a flow: what a topic node produces goes to its
// brokers when they are drawn, what a broker receives and gives is what its
// links carry, what a group or member reads comes from the stage before it, a
// member gives its group what it reads, the producers write what their topic
// or the family zoomed produces.
func coherent(t *testing.T, what string, fl Flow) {
	t.Helper()
	in, out := map[string]float64{}, map[string]float64{}
	for _, l := range fl.Links {
		in[l.Target] += l.Rate
		out[l.Source] += l.Rate
	}
	for _, n := range fl.Producers {
		if !near(out[n.ID], n.Rate) {
			t.Errorf("%s: producers %s write %v, their topic %v", what, n.ID, out[n.ID], n.Rate)
		}
	}
	for _, n := range fl.Scope {
		if !near(out[n.ID], n.Rate) || !near(in[n.ID], n.Rate) {
			t.Errorf("%s: family %s produces %v, %v to its topics, %v from its producers", what, n.ID, n.Rate, out[n.ID], in[n.ID])
		}
	}
	for _, n := range fl.Topics {
		// Without brokers drawn, a topic gives what the groups read of it.
		if (len(fl.Brokers) > 0 && !near(out[n.ID], n.Rate)) || !near(in[n.ID], n.Rate) {
			t.Errorf("%s: topic %s produces %v, %v to its brokers, %v from its producers", what, n.ID, n.Rate, out[n.ID], in[n.ID])
		}
	}
	for _, n := range fl.Brokers {
		if !near(in[n.ID], n.Rate) || !near(out[n.ID], n.Read) {
			t.Errorf("%s: broker %s receives %v (links %v), gives %v (links %v)", what, n.ID, n.Rate, in[n.ID], n.Read, out[n.ID])
		}
	}
	for _, n := range fl.Members {
		if !near(in[n.ID], n.Rate) || !near(out[n.ID], n.Rate) {
			t.Errorf("%s: member %s reads %v, the stage before gives it %v, it gives its group %v", what, n.ID, n.Rate, in[n.ID], out[n.ID])
		}
	}
	for _, n := range fl.Groups {
		if !near(in[n.ID], n.Rate) {
			t.Errorf("%s: %s reads %v, the stage before gives it %v", what, n.ID, n.Rate, in[n.ID])
		}
	}
}

// The sums of the flow of a simulated cluster agree with the rates by topic:
// what each topic produces passes through its brokers, what the groups read
// is what leaves the brokers, at every level and in both views.
func TestFlowSumsAgreeWithTheTopics(t *testing.T) {
	in, _ := simInput(t, "showcase3")
	f := model.NewFamilies(config.Families{})
	produced, readOf := 0.0, 0.0
	for _, tp := range in.Topology.Topics {
		if !tp.Internal {
			produced += in.Rates[tp.Name]
		}
	}
	for _, g := range in.Lags {
		readOf += g.Rate
	}
	if produced < 1000 || readOf < 1000 {
		t.Fatalf("produced %v, read %v", produced, readOf)
	}
	for _, q := range []FlowQuery{{}, {View: ViewPhysical}, {Family: "logistics.tracking"}, {Family: "logistics.tracking", View: ViewPhysical}, {Topic: "billing.invoices"}, {Group: "fraud-scorer", View: ViewPhysical}} {
		fl := BuildFlow(in, f, q)
		coherent(t, fmt.Sprintf("%+v", q), fl)
		written := len(fl.Topics)
		if len(fl.Scope) > 0 {
			written = 1 // a family zoomed has one node of producers
		}
		if len(fl.Producers) != written || (q.View == ViewPhysical || q.Topic != "") != (len(fl.Brokers) > 0) || len(fl.Groups) == 0 {
			t.Errorf("%+v: %d producers, %d topics, %d brokers, %d groups", q, len(fl.Producers), len(fl.Topics), len(fl.Brokers), len(fl.Groups))
		}
	}
	// The whole cluster: what the topics produce, what the groups read.
	fl := BuildFlow(in, f, FlowQuery{View: ViewPhysical})
	var topics, brokersIn, brokersOut, groups float64
	for _, n := range fl.Topics {
		topics += n.Rate
	}
	for _, n := range fl.Brokers {
		brokersIn += n.Rate
		brokersOut += n.Read
	}
	for _, n := range fl.Groups {
		groups += n.Rate
	}
	if !near(topics, produced) || !near(brokersIn, produced) || !near(brokersOut, readOf) || !near(groups, readOf) {
		t.Errorf("produced %v: topics %v, brokers %v; read %v: brokers %v, groups %v", produced, topics, brokersIn, readOf, brokersOut, groups)
	}
	// Brokers by rack at the level of the cluster, one by one below.
	if len(fl.Brokers) != 3 || fl.Brokers[0].Kind != NodeRack || fl.Brokers[0].Count != 8 || fl.BrokersTotal != 24 {
		t.Errorf("racks: %+v, %d brokers", fl.Brokers, fl.BrokersTotal)
	}
	// Each follower copies what its leader receives: a factor of 3 copies twice what is produced, more with billing.invoices at 4.
	if fl.Replication < 2*produced || fl.Replication > 2.2*produced {
		t.Errorf("replication %v for %v produced", fl.Replication, produced)
	}
	tp := BuildFlow(in, f, FlowQuery{Topic: "billing.invoices", View: ViewPhysical})
	for _, n := range tp.Brokers {
		if n.Kind != NodeBroker {
			t.Errorf("a topic shows its brokers: %+v", n)
		}
	}
}

// The members of the groups, with their switch, are the partitions they read;
// a group stopped keeps a node of its own (of Count 0), so that it is not lost.
func TestFlowPhysical(t *testing.T) {
	in, _ := simInput(t, "small")
	f := model.NewFamilies(config.Families{})
	fl := BuildFlow(in, f, FlowQuery{Topic: "orders", View: ViewPhysical, Members: true})
	// Two members of billing; analytics, stopped, has none.
	if fl.View != ViewPhysical || fl.ConsumersTotal != 2 || fl.GroupsTotal != 2 {
		t.Fatalf("view: %s, %d consumers, %d groups", fl.View, fl.ConsumersTotal, fl.GroupsTotal)
	}
	parts := 0
	for _, n := range fl.Members {
		switch {
		case n.Kind == NodeMember && n.Count == 1:
			if n.Group != "billing" || n.Rack == "" || len(n.Assigned) != 3 || n.Partitions != 3 {
				t.Errorf("member: %+v", n)
			}
			parts += n.Partitions
		case n.Kind == NodeMember:
			if n.Name != "analytics" || n.Group != "analytics" || n.State != StateWarn || n.Partitions != 6 {
				t.Errorf("a stopped group stays: %+v", n)
			}
		default:
			t.Errorf("node: %+v", n)
		}
	}
	if parts != 6 {
		t.Errorf("billing reads %d partitions of orders", parts)
	}
	coherent(t, "physical", fl)
}

// In a family, the physical view differs from the logical one wherever a group
// has members: each member says the partitions it reads, a group keeps a node
// only for what none of its members holds, and the consumers counted are the
// members. On the demo of two zones, families in trouble are read by a stopped
// group, or by groups of one member: there the drawing alone does not tell the
// views apart, and a stopped group was counted as a consumer.
func TestFlowPhysicalInAFamily(t *testing.T) {
	in, _ := simInput(t, "showcase2")
	f := model.NewFamilies(config.Families{})
	families := map[string]bool{}
	for _, tp := range in.Topology.Topics {
		if !tp.Internal {
			families[f.Topic(tp.Name)] = true
		}
	}
	stopped, single := 0, 0
	for fam := range families {
		logical := BuildFlow(in, f, FlowQuery{Family: fam})
		physical := BuildFlow(in, f, FlowQuery{Family: fam, View: ViewPhysical, Members: true})
		held := 0
		for _, n := range logical.Groups {
			if g := in.Topology.Group(n.Name); g != nil && len(g.Members) > 0 {
				held++
			}
		}
		kinds := map[string]int{}
		for _, n := range physical.Members {
			kind := n.Kind
			switch {
			case kind == NodeMember && n.Count > 0:
				if n.Partitions == 0 || len(n.Assigned) == 0 || n.Group == "" {
					t.Errorf("%s: a member says what it reads: %+v", fam, n)
				}
			case kind == NodeMember:
				kind = NodeGroup // what no member holds, kept under the name of its group
				if n.Partitions == 0 {
					t.Errorf("%s: a group says the partitions no member holds: %+v", fam, n)
				}
			}
			kinds[kind]++
		}
		if kinds[NodeOthers] == 0 && physical.ConsumersTotal != kinds[NodeMember] {
			t.Errorf("%s: %d consumers for %d members", fam, physical.ConsumersTotal, kinds[NodeMember])
		}
		switch {
		case held > 0 && kinds[NodeMember] == 0:
			t.Errorf("%s: %d groups with members, none shown: %v", fam, held, kinds)
		case len(logical.Groups) > 0 && held == 0:
			stopped++
		case held == len(logical.Groups) && kinds[NodeMember] == held:
			single++
		}
		coherent(t, fam+" physical", physical)
	}
	if stopped == 0 || single == 0 {
		t.Errorf("%d families read by stopped groups only, %d by groups of one member", stopped, single)
	}
}

// At the level of the cluster, the flow shows the topics and the groups
// themselves instead of their families: 30 of each, those in trouble then the
// busiest, the others folded and reached by the search; the brokers stay by
// rack. A zoom wins over the level.
func TestFlowByTopics(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	in, _ := simInput(t, "showcase3")
	kinds := func(nodes []FlowNode) map[string]int {
		out := map[string]int{}
		for _, n := range nodes {
			out[n.Kind]++
		}
		return out
	}
	fl := BuildFlow(in, f, FlowQuery{Level: LevelTopics})
	if fl.Level != LevelTopics || fl.View != ViewLogical {
		t.Fatalf("level %s, view %s", fl.Level, fl.View)
	}
	if k := kinds(fl.Topics); k[NodeTopic] != maxNodes || k[NodeOthers] != 1 || k[NodeFamily] != 0 {
		t.Errorf("topics: %v", k)
	}
	if k := kinds(fl.Groups); k[NodeGroup] == 0 || k[NodeGroupFamily] != 0 {
		t.Errorf("groups: %v", k)
	}
	if len(fl.Brokers) != 0 {
		t.Errorf("the brokers are the physical view's: %v", kinds(fl.Brokers))
	}
	byFamilies := BuildFlow(in, f, FlowQuery{})
	if fl.TopicsTotal != byFamilies.TopicsTotal || fl.GroupsTotal != byFamilies.GroupsTotal || !near(fl.Replication, byFamilies.Replication) {
		t.Errorf("totals: %d topics, %d groups; by families %d, %d", fl.TopicsTotal, fl.GroupsTotal, byFamilies.TopicsTotal, byFamilies.GroupsTotal)
	}
	coherent(t, "by topics", fl)

	physical := BuildFlow(in, f, FlowQuery{Level: LevelTopics, View: ViewPhysical, Members: true})
	if k := kinds(physical.Members); k[NodeMember] == 0 || k[NodeGroupFamily] != 0 || len(physical.Brokers) != 3 {
		t.Errorf("physical: %v", k)
	}
	coherent(t, "by topics, physical", physical)

	// A folded topic is one search away.
	var hidden string
	for _, tp := range in.Topology.Topics {
		if !tp.Internal && node(fl.Topics, "t:"+tp.Name) == nil {
			hidden = tp.Name
			break
		}
	}
	if found := BuildFlow(in, f, FlowQuery{Level: LevelTopics, Search: hidden}); hidden == "" || node(found.Topics, "t:"+hidden) == nil {
		t.Errorf("search %q: %+v", hidden, found.Topics)
	}
	if z := BuildFlow(in, f, FlowQuery{Level: LevelTopics, Family: "logistics.tracking", View: ViewPhysical}); z.Level != LevelFamily || z.Brokers[0].Kind != NodeBroker {
		t.Errorf("zoom: %s %+v", z.Level, z.Brokers[0])
	}
}

// The copy read, deduced as Kafka's RackAwareReplicaSelector chooses: the
// leader without the selector or without a rack, or when it is in the rack;
// the only follower of the rack; one of several; never a copy out of the ISR.
func TestReadCopy(t *testing.T) {
	rackOf := map[int32]string{1: "a", 2: "a", 3: "b", 4: "c", 5: "b"}
	p := &source.Partition{Leader: 1, Replicas: []int32{1, 3, 4}, ISR: []int32{1, 3, 4}}
	wide := &source.Partition{Leader: 4, Replicas: []int32{4, 3, 5}, ISR: []int32{4, 3, 5}}
	for _, tc := range []struct {
		p      *source.Partition
		rack   string
		aware  bool
		copies []int32
		kind   string
	}{
		{p, "b", false, []int32{1}, CopyLeader},
		{p, "", true, []int32{1}, CopyLeader},
		{p, "b", true, []int32{3}, CopyRack},
		{p, "a", true, []int32{1}, CopyLeader},
		{p, "z", true, []int32{1}, CopyLeader},
		{wide, "b", true, []int32{3, 5}, CopyRackAny},
		// The leader in the reader's rack, another copy there too: the leader, for sure.
		{&source.Partition{Leader: 3, Replicas: []int32{3, 5, 4}, ISR: []int32{3, 5, 4}}, "b", true, []int32{3}, CopyLeader},
		{&source.Partition{Leader: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 2, 3}}, "a", true, []int32{1}, CopyLeader},
		{&source.Partition{Leader: 1, Replicas: []int32{1, 3, 4}, ISR: []int32{1, 4}}, "b", true, []int32{1}, CopyLeader},
		{&source.Partition{Leader: 4, Replicas: []int32{4, 3, 5}, ISR: []int32{4, 3, 5}, Offline: []int32{5}}, "b", true, []int32{3}, CopyRack},
	} {
		copies, kind := ReadCopy(tc.p, tc.rack, tc.aware, rackOf)
		if !slices.Equal(copies, tc.copies) || kind != tc.kind {
			t.Errorf("%+v in %q, aware %v: %v %s", tc.p, tc.rack, tc.aware, copies, kind)
		}
	}
}

// On a cluster whose brokers let consumers read in their rack, every member
// reads the copy of its rack, and the flow says so; without the selector, the
// members read the leaders, most of them in another rack.
func TestFlowDeducedCopy(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	in, _ := simInput(t, "showcase3")
	fl := BuildFlow(in, f, FlowQuery{Family: "logistics.tracking", View: ViewPhysical})
	if !fl.RackAware || fl.Copies.Rack == 0 || fl.Copies.CrossRack != 0 {
		t.Fatalf("rack aware: %v, copies %+v", fl.RackAware, fl.Copies)
	}
	rackOf := map[string]string{}
	for _, b := range in.Topology.Brokers {
		rackOf[fmt.Sprint(b.ID)] = b.Rack
	}
	racks := map[string]string{}
	for _, n := range fl.Groups {
		racks[n.ID] = n.Rack
	}
	for _, l := range fl.Links {
		if l.Kind != LinkRead || racks[l.Target] == "" {
			continue
		}
		if got := rackOf[l.Source[2:]]; got != racks[l.Target] {
			t.Errorf("%s in %s reads from %s in %s", l.Target, racks[l.Target], l.Source, got)
		}
		if l.Copies == nil || l.Copies.Leader+l.Copies.Rack == 0 {
			t.Errorf("%s: copies %+v", l.Target, l.Copies)
		}
	}

	in, _ = simInput(t, "small")
	fl = BuildFlow(in, f, FlowQuery{})
	if fl.RackAware || fl.Copies.Rack != 0 || fl.Copies.Leader == 0 || fl.Copies.CrossRack == 0 {
		t.Errorf("without the selector: %v %+v", fl.RackAware, fl.Copies)
	}
	if g := node(fl.Groups, "gf:billing"); g == nil || g.Copies == nil || g.Copies.Leader != 6 || g.Copies.CrossRack == 0 {
		t.Errorf("billing: %+v", g)
	}
}

// The search narrows the flow at every level: a topic, a family of topics, a
// group and a family of groups, each with what reads it or what it reads.
func TestFlowSearch(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	in := flowInput()
	names := func(nodes []FlowNode) []string {
		var out []string
		for _, n := range nodes {
			out = append(out, n.ID)
		}
		slices.Sort(out)
		return out
	}
	for _, tc := range []struct {
		q              FlowQuery
		topics, groups string
	}{
		{FlowQuery{Search: "BILLING"}, "[f:orders.eu]", "[gf:billing]"},
		{FlowQuery{Search: "clicks"}, "[f:clicks.web]", "[gf:agg]"},
		{FlowQuery{Search: "audit"}, "[f:audit-log]", "[]"},
		{FlowQuery{Search: "refunds", Family: "orders.eu"}, "[t:orders.eu.refunds]", "[g:billing]"},
		{FlowQuery{Search: "analytics", Family: "orders.eu"}, "[t:orders.eu.events]", "[g:analytics]"},
		{FlowQuery{Search: "events", Group: "billing"}, "[t:orders.eu.events]", "[g:billing]"},
		{FlowQuery{Search: "nothing"}, "[]", "[]"},
	} {
		fl := BuildFlow(in, f, tc.q)
		if got := fmt.Sprint(names(fl.Topics)); got != tc.topics {
			t.Errorf("%+v: topics %s", tc.q, got)
		}
		if got := fmt.Sprint(names(fl.Groups)); got != tc.groups {
			t.Errorf("%+v: groups %s", tc.q, got)
		}
	}
}

// The producers are counted for the topics shown, within a bound of
// partitions, never for what is folded; those of a family count once.
func TestFlowProducers(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	in, c := simInput(t, "small")
	fl := BuildFlow(in, f, FlowQuery{})
	ask := fl.ProducerTopics(1000)
	if len(ask) != 6 {
		t.Fatalf("asked %v", ask)
	}
	ids, err := c.Producers(context.Background(), ask)
	if err != nil {
		t.Fatal(err)
	}
	fl.CountProducers(source.ProducerIDs(ids))
	byID := map[string]FlowNode{}
	for _, n := range fl.Producers {
		byID[n.ID] = n
	}
	// clickstream: 12 partitions, four producers; orders writes nothing.
	if n := byID["p:f:clickstream"]; n.Uncounted || n.Count != 4 || n.Kind != NodeProducers {
		t.Errorf("clickstream: %+v", n)
	}
	if n := byID["p:f:orders"]; n.Uncounted || n.Count != 0 {
		t.Errorf("orders: %+v", n)
	}
	// A bound of 12 partitions: clickstream alone fits, among the first ones.
	small := BuildFlow(in, f, FlowQuery{})
	ask = small.ProducerTopics(12)
	parts := 0
	for _, name := range ask {
		parts += len(in.Topology.Topic(name).Partitions)
	}
	if parts > 12 || len(ask) == 0 {
		t.Errorf("bounded: %v, %d partitions", ask, parts)
	}
	ids, _ = c.Producers(context.Background(), ask)
	small.CountProducers(source.ProducerIDs(ids))
	uncounted := 0
	for _, n := range small.Producers {
		if n.Uncounted {
			uncounted++
		}
	}
	if uncounted == 0 || uncounted == len(small.Producers) {
		t.Errorf("%d of %d uncounted", uncounted, len(small.Producers))
	}

	in, c = simInput(t, "large")
	// A family zoomed has one node of producers, asked for as a whole: counted when all its partitions fit the
	// bound, left uncounted otherwise (the topics shown are not the family).
	fl = BuildFlow(in, f, FlowQuery{Family: "sales.orders"})
	if len(fl.Producers) != 1 || fl.Producers[0].ID != "p:f:sales.orders" || len(fl.Scope) != 1 || fl.Scope[0].Partitions <= 1000 {
		t.Fatalf("a family zoomed: %+v, scope %+v", fl.Producers, fl.Scope)
	}
	if ask = fl.ProducerTopics(1000); len(ask) != 0 {
		t.Fatalf("asked %d topics for a family over the bound", len(ask))
	}
	ask = fl.ProducerTopics(1 << 20)
	if len(ask) != fl.Scope[0].Count {
		t.Fatalf("asked %d topics of %d", len(ask), fl.Scope[0].Count)
	}
	ids, _ = c.Producers(context.Background(), ask)
	fl.CountProducers(source.ProducerIDs(ids))
	if n := fl.Producers[0]; n.Uncounted || n.Count == 0 {
		t.Errorf("a family zoomed counts its producers once: %+v", n)
	}
	// A family of topics sharing their producers counts them once; what is
	// folded is never asked.
	fam := BuildFlow(in, f, FlowQuery{Search: "hr.sync.eu"})
	ids, _ = c.Producers(context.Background(), fam.ProducerTopics(1000))
	fam.CountProducers(source.ProducerIDs(ids))
	if n := fam.Producers[0]; n.Uncounted || n.Count == 0 || n.Count > 6 {
		t.Errorf("a family counts its shared producers once: %+v", n)
	}
}
