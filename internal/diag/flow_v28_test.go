package diag

import (
	"fmt"
	"slices"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/model"
	"koncierge/internal/source"
)

// nodeIDs lists the ids of nodes.
func nodeIDs(nodes []FlowNode) []string {
	out := make([]string, len(nodes))
	for i, n := range nodes {
		out[i] = n.ID
	}
	return out
}

// linksOf gives the links of a kind.
func linksOf(fl Flow, kind string) []FlowLink {
	var out []FlowLink
	for _, l := range fl.Links {
		if l.Kind == kind {
			out = append(out, l)
		}
	}
	return out
}

// The columns of each level and view: the family zoomed is a node of its own, the brokers are the middle stage of
// the physical view alone, the members come with their switch, the groups stay the groups.
func TestFlowColumnsOfEachLevel(t *testing.T) {
	in, _ := simInput(t, "showcase3")
	f := model.NewFamilies(config.Families{})
	group := in.Lags[0].Group
	for _, tc := range []struct {
		q      FlowQuery
		scope  int // nodes of the scope
		prod   string
		groups string // kind of the first group node
	}{
		{FlowQuery{}, 0, "p:f:", NodeGroupFamily},
		{FlowQuery{Level: LevelTopics}, 0, "p:t:", NodeGroup},
		{FlowQuery{Family: "logistics.tracking"}, 1, "p:f:logistics.tracking", NodeGroup},
		{FlowQuery{Topic: "billing.invoices"}, 0, "p:t:billing.invoices", NodeGroup},
		{FlowQuery{Group: group}, 0, "p:t:", NodeGroup},
		{FlowQuery{GroupFamily: f.Group(group)}, 0, "p:t:", NodeGroup},
	} {
		for _, physical := range []bool{false, true} {
			for _, members := range []bool{false, true} {
				q := tc.q
				q.Members = members
				if physical {
					q.View = ViewPhysical
				}
				what := fmt.Sprintf("%+v", q)
				fl := BuildFlow(in, f, q)
				coherent(t, what, fl)
				if len(fl.Scope) != tc.scope || len(fl.Producers) == 0 || len(fl.Topics) == 0 || len(fl.Groups) == 0 {
					t.Errorf("%s: %d scope, %d producers, %d topics, %d groups", what, len(fl.Scope), len(fl.Producers), len(fl.Topics), len(fl.Groups))
					continue
				}
				if tc.scope == 1 && (len(fl.Producers) != 1 || fl.Scope[0].ID != "f:"+q.Family) {
					t.Errorf("%s: a family zoomed has one node of producers: %v, scope %v", what, nodeIDs(fl.Producers), nodeIDs(fl.Scope))
				}
				if got := fl.Producers[0].ID; len(got) < len(tc.prod) || got[:len(tc.prod)] != tc.prod {
					t.Errorf("%s: producers %v", what, nodeIDs(fl.Producers))
				}
				if fl.Groups[0].Kind != tc.groups {
					t.Errorf("%s: the groups are %s", what, fl.Groups[0].Kind)
				}
				// The brokers are the physical view's, the members the switch's.
				middle := physical || q.Topic != "" // the brokers, or the partitions of a topic zoomed
				if middle != (len(fl.Brokers) > 0) {
					t.Errorf("%s: %d brokers", what, len(fl.Brokers))
				}
				if members != (len(fl.Members) > 0) || members != (len(linksOf(fl, LinkMember)) > 0) {
					t.Errorf("%s: %d members, %d member links", what, len(fl.Members), len(linksOf(fl, LinkMember)))
				}
				if (len(linksOf(fl, LinkLeader)) > 0) != physical || (len(linksOf(fl, LinkPartition)) > 0) != (!physical && q.Topic != "") || (len(linksOf(fl, LinkContains)) > 0) != (tc.scope == 1) {
					t.Errorf("%s: %d leader, %d partition, %d contains links", what, len(linksOf(fl, LinkLeader)), len(linksOf(fl, LinkPartition)), len(linksOf(fl, LinkContains)))
				}
			}
		}
	}
}

// The sums are kept from one column to the next, whatever the stages drawn: the family gives its topics what its
// producers write, the members give their groups what they read, and the totals do not depend on the view or on the
// switch.
func TestFlowSumsAreKeptBetweenColumns(t *testing.T) {
	in, _ := simInput(t, "showcase3")
	f := model.NewFamilies(config.Families{})
	base := BuildFlow(in, f, FlowQuery{Family: "logistics.tracking"})
	var contains float64
	for _, l := range linksOf(base, LinkContains) {
		contains += l.Rate
	}
	if len(base.Scope) != 1 || !near(contains, base.Scope[0].Rate) || len(linksOf(base, LinkProduced)) != 1 {
		t.Fatalf("scope %+v, contains %v", base.Scope, contains)
	}
	var reads float64
	for _, n := range base.Groups {
		reads += n.Rate
	}
	for _, q := range []FlowQuery{
		{Family: "logistics.tracking", Members: true},
		{Family: "logistics.tracking", View: ViewPhysical},
		{Family: "logistics.tracking", View: ViewPhysical, Members: true},
	} {
		fl := BuildFlow(in, f, q)
		var groups, members float64
		for _, n := range fl.Groups {
			groups += n.Rate
		}
		for _, n := range fl.Members {
			members += n.Rate
		}
		if !near(groups, reads) || (q.Members && !near(members, reads)) {
			t.Errorf("%+v: the groups read %v (%v without the view), the members %v", q, groups, reads, members)
		}
		if fl.TopicsTotal != base.TopicsTotal || fl.GroupsTotal != base.GroupsTotal || !near(fl.Replication, base.Replication) || fl.Copies != base.Copies {
			t.Errorf("%+v: the totals change with the stages drawn", q)
		}
	}
	// A member node keeps the partitions it holds, a member link says what it gives its group.
	fl := BuildFlow(in, f, FlowQuery{Family: "logistics.tracking", Members: true})
	if fl.ConsumersTotal == 0 || len(fl.Members) == 0 {
		t.Fatalf("no member: %+v", fl.Members)
	}
	for _, l := range linksOf(fl, LinkMember) {
		if n := node(fl.Members, l.Source); n == nil || node(fl.Groups, l.Target) == nil || !near(l.Rate, n.Rate) {
			t.Errorf("member link %+v for %+v", l, n)
		}
	}
}

// Beyond 30 members, the smallest fold into one node, and the links follow it.
func TestFlowFoldsTheMembers(t *testing.T) {
	in, _ := simInput(t, "large")
	f := model.NewFamilies(config.Families{})
	fl := BuildFlow(in, f, FlowQuery{Members: true})
	if len(fl.Members) != maxNodes+1 || fl.Members[maxNodes].ID != "others:members" || fl.Members[maxNodes].Kind != NodeOthers {
		t.Fatalf("members: %d, last %+v", len(fl.Members), fl.Members[len(fl.Members)-1])
	}
	if fl.ConsumersTotal <= maxNodes || fl.Members[maxNodes].Count == 0 {
		t.Errorf("%d consumers, %d folded", fl.ConsumersTotal, fl.Members[maxNodes].Count)
	}
	coherent(t, "folded members", fl)
	for _, l := range linksOf(fl, LinkRead) {
		if l.Target != "others:members" && node(fl.Members, l.Target) == nil {
			t.Errorf("a read link to nothing: %+v", l)
		}
	}
	if !slices.ContainsFunc(fl.Links, func(l FlowLink) bool { return l.Source == "others:members" && l.Kind == LinkMember }) {
		t.Error("the folded members give their groups nothing")
	}
}

// The logical view zoomed on a topic has its partitions as middle stage: each carries its share of what the topic
// produces, measured when it is known and evenly otherwise, and gives its readers their share.
func TestFlowPartitions(t *testing.T) {
	in, _ := simInput(t, "small")
	f := model.NewFamilies(config.Families{})
	fl := BuildFlow(in, f, FlowQuery{Topic: "orders"})
	if len(fl.Brokers) != 6 || len(linksOf(fl, LinkPartition)) != 6 || len(linksOf(fl, LinkLeader)) != 0 || fl.BrokersTotal == 0 {
		t.Fatalf("partitions: %v, %d links", nodeIDs(fl.Brokers), len(linksOf(fl, LinkPartition)))
	}
	coherent(t, "partitions", fl)
	for _, n := range fl.Brokers {
		if n.Kind != NodePartition || n.ID != "pa:orders/"+n.Name || n.Count != 1 || !near(n.Rate, fl.Topics[0].Rate/6) {
			t.Errorf("a partition shares evenly: %+v", n)
		}
	}
	// Measured, they share the topic's rate in the proportions measured: here one is twice the others, and one
	// unmeasured sends the topic back to the even share.
	rate := func(p int32) float64 { return float64(1 + p/5) }
	fl = BuildFlow(in, f, FlowQuery{Topic: "orders", PartRate: func(_ string, p int32) (float64, bool) { return rate(p), true }})
	coherent(t, "measured partitions", fl)
	var sum float64
	for _, n := range fl.Brokers {
		sum += n.Rate
		var p int
		fmt.Sscanf(n.Name, "%d", &p)
		if want := fl.Topics[0].Rate * rate(int32(p)) / 7; !near(n.Rate, want) {
			t.Errorf("partition %s: %v, want %v", n.Name, n.Rate, want)
		}
	}
	if !near(sum, fl.Topics[0].Rate) {
		t.Errorf("the partitions give %v of %v", sum, fl.Topics[0].Rate)
	}
	fl = BuildFlow(in, f, FlowQuery{Topic: "orders", PartRate: func(_ string, p int32) (float64, bool) { return 1, p != 3 }})
	for _, n := range fl.Brokers {
		if !near(n.Rate, fl.Topics[0].Rate/6) {
			t.Errorf("a partition unmeasured: %+v", n)
		}
	}
	// What a group reads of the topic comes from its partitions in the same proportions, and a member reads those it
	// holds.
	fl = BuildFlow(in, f, FlowQuery{Topic: "orders", Members: true, PartRate: func(_ string, p int32) (float64, bool) { return rate(p), true }})
	coherent(t, "partitions and members", fl)
	// Beyond 30 the busiest stay and the others fold into one node that keeps their sum.
	in, _ = simInput(t, "large")
	big, n := "", 0
	for _, tp := range in.Topology.Topics {
		if !tp.Internal && len(tp.Partitions) > n {
			big, n = tp.Name, len(tp.Partitions)
		}
	}
	fl = BuildFlow(in, f, FlowQuery{Topic: big})
	if n <= maxNodes || len(fl.Brokers) != maxNodes+1 || fl.Brokers[maxNodes].ID != "others:partitions" || fl.Brokers[maxNodes].Count != n-maxNodes {
		t.Fatalf("%s: %d partitions, %d nodes, last %+v", big, n, len(fl.Brokers), fl.Brokers[len(fl.Brokers)-1])
	}
	coherent(t, "folded partitions", fl)
	var all float64
	for _, b := range fl.Brokers {
		all += b.Rate
	}
	if !near(all, fl.Topics[0].Rate) {
		t.Errorf("%s: the partitions give %v of %v", big, all, fl.Topics[0].Rate)
	}
}

// A share group has several members on one partition, each reading a share of it: the flow fans out, and its
// group node says it is a share group. It has no commit, so its ribbons carry what the partitions produce, said
// to be an estimate.
func TestFlowShareGroup(t *testing.T) {
	in, _ := simInput(t, "kafka4")
	f := model.NewFamilies(config.Families{})
	const group, topic = "notifications-mail-dispatch", "notifications.mail.a-envoyer"
	g := in.Topology.Group(group)
	in.Lags = append(in.Lags, GroupLag{Group: group, Topic: topic, Lag: 120, RateUnknown: true})
	produced := in.Rates[topic]
	if produced <= 0 {
		t.Fatalf("%s produces %v", topic, produced)
	}
	// The reads of each partition, by the members that hold it.
	held := map[int32]int{}
	for _, m := range g.Members {
		for _, p := range m.Assigned[topic] {
			held[p]++
		}
	}
	several := 0
	for _, n := range held {
		if n > 1 {
			several++
		}
	}
	if several == 0 {
		t.Fatalf("no partition held by several members: %v", held)
	}
	fl := BuildFlow(in, f, FlowQuery{Group: group, Members: true})
	if n := node(fl.Groups, "g:"+group); n == nil || !n.Share || n.Members != len(g.Members) {
		t.Fatalf("the group node: %+v", n)
	}
	if n := node(BuildFlow(in, f, FlowQuery{Group: group}).Groups, "g:"+group); n == nil || !n.Share {
		t.Errorf("a share group without the members: %+v", n)
	}
	// Each member gives its group what it reads: a share of each partition it holds.
	var fan float64
	for _, l := range linksOf(fl, LinkRead) {
		fan += l.Rate
	}
	if !near(fan, produced) || len(fl.Members) != len(g.Members) {
		t.Errorf("the members read %v of %v, %d members for %d", fan, produced, len(fl.Members), len(g.Members))
	}
	for _, l := range append(linksOf(fl, LinkRead), linksOf(fl, LinkMember)...) {
		if !l.Approx {
			t.Errorf("a ribbon of a share group is an estimate: %+v", l)
		}
	}
	if n := node(fl.Groups, "g:"+group); n.Rate != 0 {
		t.Errorf("the node keeps the rate measured: %v", n.Rate)
	}
	for _, m := range fl.Members {
		var read float64
		for _, l := range linksOf(fl, LinkRead) {
			if l.Target == m.ID {
				read += l.Rate
			}
		}
		if read <= 0 || m.Partitions == 0 {
			t.Errorf("member %s: %v read, %d partitions", m.ID, read, m.Partitions)
		}
	}
	// By partition, the logical view of the topic: the fan has as many ribbons as there are holders, each a share.
	fl = BuildFlow(in, f, FlowQuery{Topic: topic, Members: true})
	ribbons := 0
	for _, l := range linksOf(fl, LinkRead) {
		if node(fl.Members, l.Target) != nil && l.Source[:3] == "pa:" && l.Target[:len("m:"+group)] == "m:"+group {
			ribbons++
		}
	}
	want := 0
	for _, n := range held {
		want += n
	}
	if ribbons != want {
		t.Errorf("%d ribbons for %d holds", ribbons, want)
	}
}

// The curve of a member follows the share of the partitions its figure follows: with the partitions measured, the measured shares, not an
// even one.
func TestTheCurveOfAMemberFollowsTheMeasuredShares(t *testing.T) {
	in, _ := simInput(t, "small")
	f := model.NewFamilies(config.Families{})
	rate := func(_ string, p int32) (float64, bool) { return float64(1 + p/5), true }
	const billing = 60.0
	in.Lags = slices.Clone(in.Lags)
	for i := range in.Lags {
		if in.Lags[i].Group == "billing" && in.Lags[i].Topic == "orders" {
			in.Lags[i].Rate = billing
		}
	}
	fl := BuildFlow(in, f, FlowQuery{Topic: "orders", Members: true, Series: true, PartRate: rate})
	series := fl.Series()
	checked := 0
	for _, m := range fl.Members {
		if m.Group != "billing" || m.Count == 0 {
			continue
		}
		// Its curves add up its own partitions: no share of the series of the group.
		ns := series[m.ID]
		if len(ns.Read) != 0 || !ns.Lag || len(ns.Held) != m.Partitions {
			t.Errorf("%s: %d weighted series, %d held for %d partitions", m.ID, len(ns.Read), len(ns.Held), m.Partitions)
		}
		var held []string
		for _, h := range ns.Held {
			if h.Commit != "billing|"+h.End {
				t.Errorf("%s: the position %q of the log %q", m.ID, h.Commit, h.End)
			}
			held = append(held, h.End)
		}
		if !slices.Equal(held, m.Assigned) {
			t.Errorf("%s: holds %v, curves of %v", m.ID, m.Assigned, held)
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("no member of billing")
	}
}

// A topic zoomed with a group named is the reading of that topic by that group alone: the other groups that read it are not in it.
func TestFlowOfTheCrossingOfAGroupAndATopic(t *testing.T) {
	in, _ := simInput(t, "showcase3")
	f := model.NewFamilies(config.Families{})
	readers := map[string][]string{}
	for _, l := range in.Lags {
		if !slices.Contains(readers[l.Topic], l.Group) {
			readers[l.Topic] = append(readers[l.Topic], l.Group)
		}
	}
	topic := ""
	for tp, gs := range readers {
		if len(gs) >= 2 && (topic == "" || tp < topic) {
			topic = tp
		}
	}
	if topic == "" {
		t.Skip("no topic with two readers in the preset")
	}
	group := readers[topic][0]
	whole := BuildFlow(in, f, FlowQuery{Topic: topic, Members: true})
	cross := BuildFlow(in, f, FlowQuery{Topic: topic, Group: group, Members: true})
	if len(whole.Groups) < 2 {
		t.Fatalf("%s is read by %d groups in the flow of the topic", topic, len(whole.Groups))
	}
	if len(cross.Groups) != 1 || cross.Groups[0].Name != group {
		t.Errorf("the crossing holds %v, want only %s", nodeIDs(cross.Groups), group)
	}
	for _, m := range cross.Members {
		if m.Group != group {
			t.Errorf("a member of %s in the crossing of %s", m.Group, group)
		}
	}
	if len(cross.Brokers) != len(whole.Brokers) {
		t.Errorf("the partitions of the topic stay: %d, %d", len(cross.Brokers), len(whole.Brokers))
	}
}

// splitInput is one group of two members, a partition each, of one topic, and what each partition has late (messages)
// and reads (msg/s); a value left out is not known.
func splitInput(lags map[int32]int64, reads map[int32]float64) (Input, FlowQuery) {
	in := Input{
		Topology: &source.Topology{
			Topics: []source.Topic{{Name: "orders", Partitions: []source.Partition{{ID: 0}, {ID: 1}}}},
			Groups: []source.Group{{Name: "billing", State: "Stable", Members: []source.Member{
				{ID: "m0", Assigned: map[string][]int32{"orders": {0}}},
				{ID: "m1", Assigned: map[string][]int32{"orders": {1}}},
			}}},
		},
		Rates: map[string]float64{"orders": 8},
		Lags:  []GroupLag{{Group: "billing", Topic: "orders", Lag: 100, Rate: 4}},
	}
	return in, FlowQuery{
		Group:   "billing",
		Members: true,
		LagOf: func(_, _ string, p int32) (int64, bool) {
			v, ok := lags[p]
			return v, ok
		},
		ReadOf: func(_, _ string, p int32) (float64, bool) {
			v, ok := reads[p]
			return v, ok
		},
	}
}

func TestAMemberCarriesTheLagOfItsOwnPartitions(t *testing.T) {
	in, q := splitInput(map[int32]int64{0: 100, 1: 0}, map[int32]float64{0: 1, 1: 3})
	fl := BuildFlow(in, model.NewFamilies(config.Families{}), q)
	for id, want := range map[string]struct {
		lag  int64
		rate float64
	}{"m:billing/m0": {100, 1}, "m:billing/m1": {0, 3}} {
		n := node(fl.Members, id)
		if n == nil || n.Lag != want.lag || !near(n.Rate, want.rate) || n.Even {
			t.Errorf("%s: %+v, want %+v", id, n, want)
		}
	}
	if g := node(fl.Groups, "g:billing"); g.Lag != 100 || !near(g.Rate, 4) || g.Even {
		t.Errorf("group: %+v", g)
	}
}

func TestAMissingPartitionSaysEven(t *testing.T) {
	in, q := splitInput(map[int32]int64{0: 100}, map[int32]float64{0: 1, 1: 3})
	fl := BuildFlow(in, model.NewFamilies(config.Families{}), q)
	for _, n := range fl.Members {
		if !n.Even || n.Lag != 50 || !near(n.Rate, 2) {
			t.Errorf("%s: %+v", n.ID, n)
		}
	}
	if len(fl.Members) != 2 {
		t.Errorf("members: %v", nodeIDs(fl.Members))
	}
}

func TestTheMemberHoldingTheLatePartitionCarriesTheLag(t *testing.T) {
	in, q := splitInput(map[int32]int64{0: 0, 1: 100}, map[int32]float64{0: 2, 1: 2})
	q.Group, q.Topic = "", "orders"
	fl := BuildFlow(in, model.NewFamilies(config.Families{}), q)
	for id, want := range map[string]int64{"m:billing/m0": 0, "m:billing/m1": 100} {
		if n := node(fl.Members, id); n == nil || n.Lag != want {
			t.Errorf("%s: %+v, want a lag of %d", id, n, want)
		}
	}
	for id, want := range map[string]int64{"pa:orders/0": 0, "pa:orders/1": 100} {
		if n := node(fl.Brokers, id); n == nil || n.Lag != want {
			t.Errorf("%s: %+v, want a lag of %d", id, n, want)
		}
	}
	for _, l := range readLinks(fl) {
		if want := map[string]int64{"pa:orders/0": 0, "pa:orders/1": 100}[l.Source]; l.Lag != want {
			t.Errorf("link %s -> %s: lag %d, want %d", l.Source, l.Target, l.Lag, want)
		}
	}
}

func TestAMemberUpToDateIsNotRedForItsNeighbour(t *testing.T) {
	in, q := splitInput(map[int32]int64{0: 100, 1: 0}, map[int32]float64{0: 1, 1: 3})
	in.Lags[0].Growing = true
	q.BehindOf = func(_, _ string, p int32) (int64, bool) { return []int64{600_000, 0}[p], true }
	fl := BuildFlow(in, model.NewFamilies(config.Families{}), q)
	for id, want := range map[string]struct {
		state string
		delay float64
	}{"m:billing/m0": {StateBad, 600}, "m:billing/m1": {StateOK, 0}} {
		n := node(fl.Members, id)
		if n == nil || n.State != want.state || n.Delay == nil || *n.Delay != want.delay {
			t.Errorf("%s: %+v, want %+v", id, n, want)
		}
	}
	for _, l := range append(linksOf(fl, LinkMember), readLinks(fl)...) {
		member, want := l.Source, StateBad
		if l.Kind == LinkRead {
			member = l.Target
		}
		if member == "m:billing/m1" {
			want = StateOK
		}
		if l.State != want || l.Delay == nil {
			t.Errorf("link %s -> %s: %s, delay %v", l.Source, l.Target, l.State, l.Delay)
		}
	}
}

// A late partition that is not dated leaves its member without a delay, not at 0.
func TestAMemberWhoseLatePartitionIsNotDatedHasNoDelay(t *testing.T) {
	in, q := splitInput(map[int32]int64{0: 100, 1: 0}, map[int32]float64{0: 1, 1: 3})
	q.BehindOf = func(_, _ string, p int32) (int64, bool) { return 0, p == 1 }
	fl := BuildFlow(in, model.NewFamilies(config.Families{}), q)
	if n := node(fl.Members, "m:billing/m0"); n == nil || n.Delay != nil || n.State == "" {
		t.Errorf("late, not dated: %+v", n)
	}
}

// A member with nothing to read on a pair is up to date there, whatever its neighbour does.
func TestAMemberUpToDateCatchesUpWhileItsNeighbourNeverDoes(t *testing.T) {
	in, q := splitInput(map[int32]int64{0: 100, 1: 0}, map[int32]float64{0: 1, 1: 3})
	fl := BuildFlow(in, model.NewFamilies(config.Families{}), q)
	for id, want := range map[string]string{"m:billing/m0": CatchNever, "m:billing/m1": CatchUpToDate} {
		if n := node(fl.Members, id); n == nil || n.CatchUp == nil || n.CatchUp.State != want {
			t.Errorf("%s: %+v, want %s", id, n, want)
		}
	}
	for _, l := range append(linksOf(fl, LinkMember), readLinks(fl)...) {
		late := l.Source == "m:billing/m0" || l.Target == "m:billing/m0"
		if l.CatchUp == nil || (l.CatchUp.State == CatchUpToDate) == late {
			t.Errorf("link %s -> %s: %+v", l.Source, l.Target, l.CatchUp)
		}
	}
}

// no_reader counts, on a node, the topics holding data that no group reads; a family with readers says its unread one.
func TestFlowCountsTheTopicsNobodyReads(t *testing.T) {
	topics := []source.Topic{{Name: "__consumer_offsets", Internal: true}}
	for _, name := range []string{"orders.eu.a", "orders.eu.b", "orders.eu.c", "orders.eu.d", "orders.eu.empty"} {
		topics = append(topics, source.Topic{Name: name, Partitions: []source.Partition{{}}})
	}
	in := Input{
		Topology: &source.Topology{Topics: topics},
		Ends:     map[string]int64{"orders.eu.a": 1, "orders.eu.b": 1, "orders.eu.c": 1, "orders.eu.d": 1},
		Lags:     []GroupLag{{Group: "g", Topic: "orders.eu.a"}, {Group: "g", Topic: "orders.eu.b"}, {Group: "g", Topic: "orders.eu.c"}},
	}
	fl := BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{NoReader: NoReaderTopics(in)})
	if n := node(fl.Topics, "f:orders.eu"); n == nil || n.NoReader != 1 {
		t.Errorf("family: %+v", n)
	}

	// The others of a column add up those of the nodes folded into it.
	in = Input{Topology: &source.Topology{}, Lags: []GroupLag{}}
	for i := 0; i < 41; i++ {
		in.Topology.Topics = append(in.Topology.Topics, source.Topic{Name: fmt.Sprintf("f%02d.x.y", i), Partitions: []source.Partition{{}}})
	}
	fl = BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{NoReader: NoReaderTopics(in)})
	if n := node(fl.Topics, "others:topics"); n == nil || n.NoReader != 41-maxFamilies {
		t.Errorf("others: %+v", n)
	}
}

func TestWhenNoPartitionHasAMeasuredPartTheRateIsSharedEvenlyAndSaidSo(t *testing.T) {
	in, q := splitInput(map[int32]int64{0: 100, 1: 0}, map[int32]float64{0: 0, 1: 0})
	fl := BuildFlow(in, model.NewFamilies(config.Families{}), q)
	var sum float64
	for _, n := range fl.Members {
		sum += n.Rate
		if !n.Even {
			t.Errorf("%s is not said to be an estimate: %+v", n.ID, n)
		}
	}
	if !near(sum, 4) {
		t.Errorf("the members add up to %v, the group reads 4", sum)
	}
}
