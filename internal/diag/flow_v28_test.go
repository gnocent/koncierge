package diag

import (
	"fmt"
	"slices"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/model"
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
		var w float64
		for _, p := range series[m.ID].Read {
			w += p.Weight
		}
		if !near(w*billing, m.Rate) {
			t.Errorf("%s: weight %v of the read %v, its figure is %v", m.ID, w, billing, m.Rate)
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
