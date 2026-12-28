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

// Every name given narrows a flow with paths, and the level is that of the most precise of them.
func TestFlowPathsCrossTheNames(t *testing.T) {
	in, f := pathCluster(4, 4, 3, 2), model.NewFamilies(config.Families{})
	ph := func(q FlowQuery) Flow {
		q.View, q.Paths = ViewPhysical, true
		return BuildFlow(in, f, q)
	}
	fam0, fam1 := f.Topic("app0.events"), f.Topic("app1.events")
	if fam0 == fam1 {
		t.Skip("one family")
	}
	if fl := ph(FlowQuery{Family: fam0, Topic: "app1.events"}); fl.TopicsTotal != 0 || fl.Level != LevelTopic {
		t.Errorf("a topic out of its family: %d topics, level %s", fl.TopicsTotal, fl.Level)
	}
	if fl := ph(FlowQuery{Family: fam0, Topic: "app0.events"}); fl.TopicsTotal != 1 {
		t.Errorf("a topic in its family: %d topics", fl.TopicsTotal)
	}
	if fl := ph(FlowQuery{Family: fam0, Group: "grp1"}); fl.TopicsTotal != 1 || fl.GroupsTotal != 1 || fl.Level != LevelGroup {
		t.Errorf("a family and a consumer group: %d topics, %d groups, level %s", fl.TopicsTotal, fl.GroupsTotal, fl.Level)
	}
	if fl := ph(FlowQuery{Topic: "app0.events", GroupFamily: f.Group("grp2")}); fl.TopicsTotal != 1 || fl.GroupsTotal != 1 || fl.Level != LevelTopic {
		t.Errorf("a topic and a family of groups: %d topics, %d groups, level %s", fl.TopicsTotal, fl.GroupsTotal, fl.Level)
	}
	if fl := ph(FlowQuery{Group: "grp0", GroupFamily: f.Group("grp1")}); fl.GroupsTotal != 0 {
		t.Errorf("a group out of its family: %d groups", fl.GroupsTotal)
	}
	if fl := ph(FlowQuery{Family: fam0, GroupFamily: f.Group("grp1")}); fl.TopicsTotal != 1 || fl.GroupsTotal != 1 || fl.Level != LevelFamily {
		t.Errorf("a family and a family of groups: %d topics, %d groups, level %s", fl.TopicsTotal, fl.GroupsTotal, fl.Level)
	}
}

// The members of a flow are counted once it is reduced to the members and the text asked: a consumer alone of 200 is
// measured partition by partition.
func TestPathMembersAfterReduction(t *testing.T) {
	in, f := pathCluster(2, 4, 1, 200), model.NewFamilies(config.Families{})
	if PathMembers(in, f, FlowQuery{}) {
		t.Error("200 members are not given")
	}
	if !PathMembers(in, f, FlowQuery{Member: []string{"grp0/m3"}}) {
		t.Error("one member asked is given")
	}
	if !PathMembers(in, f, FlowQuery{Search: "c7"}) {
		t.Error("the 11 consumers of the text are given")
	}
	if PathMembers(in, f, FlowQuery{Search: "c"}) {
		t.Error("the 200 consumers of the text are not")
	}
}

// Reduced to a consumer, the age is that of the partitions it holds, not of the whole consumer group.
func TestFlowMemberAge(t *testing.T) {
	in, f := pathCluster(1, 4, 1, 2), model.NewFamilies(config.Families{})
	for i := range in.Lags {
		in.Lags[i].Behind = &Behind{Lo: 7_200_000, Hi: 7_200_000, Est: 7_200_000}
	}
	delay := func(member string) float64 {
		fl := BuildFlow(in, f, FlowQuery{View: ViewPhysical, Paths: true, Members: true, Member: []string{"grp0/" + member},
			LagOf:  func(string, string, int32) (int64, bool) { return 10, true },
			ReadOf: func(string, string, int32) (float64, bool) { return 5, true },
			BehindOf: func(_, _ string, p int32) (int64, bool) {
				return map[bool]int64{true: 7_200_000, false: 600_000}[p == 1], true
			}})
		if len(fl.Groups) != 1 || fl.Groups[0].Delay == nil {
			t.Fatalf("groups %+v", fl.Groups)
		}
		return *fl.Groups[0].Delay
	}
	if d := delay("m0"); d != 600 {
		t.Errorf("m0 holds partitions 0 and 2: delay %v s, want 600", d)
	}
	if d := delay("m1"); d != 7200 {
		t.Errorf("m1 holds partition 1: delay %v s, want 7200", d)
	}
}

// The brokers of a flow with paths are never folded: what they write adds up to the rate of the topic.
func TestFlowPathsKeepEveryBroker(t *testing.T) {
	topo := &source.Topology{}
	tp := source.Topic{Name: "wide.events"}
	for b := range int32(92) {
		topo.Brokers = append(topo.Brokers, source.Broker{ID: b})
		tp.Partitions = append(tp.Partitions, source.Partition{ID: b, Leader: b, Replicas: []int32{b}, ISR: []int32{b}})
	}
	topo.Topics = []source.Topic{tp}
	in := Input{Topology: topo, Rates: map[string]float64{tp.Name: 920}}
	fl := BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{Topic: tp.Name, View: ViewPhysical, Paths: true})
	sum := 0.0
	for _, b := range fl.Brokers {
		sum += b.Rate
	}
	if len(fl.Brokers) != 92 || fmt.Sprintf("%.3f", sum) != "920.000" {
		t.Errorf("%d brokers writing %.3f msg/s, want 92 and 920", len(fl.Brokers), sum)
	}
}

// A pair of the flow with paths says what the read link of the logical view says of the same pair, measured partition by
// partition or shared evenly.
func TestFlowPairsAreTheLogicalLinks(t *testing.T) {
	in, f := pathCluster(3, 4, 2, 2), model.NewFamilies(config.Families{})
	for i := range in.Lags {
		in.Lags[i].Behind = &Behind{Lo: 600_000, Hi: 600_000, Est: 600_000}
	}
	in.Lags[1].Growing = true
	in.Lags[2].Lag, in.Lags[2].Behind = 0, nil
	measured := FlowQuery{
		LagOf:    func(g, tp string, p int32) (int64, bool) { return 10, true },
		ReadOf:   func(g, tp string, p int32) (float64, bool) { return 5, true },
		BehindOf: func(g, tp string, p int32) (int64, bool) { return 600_000, true },
	}
	for name, base := range map[string]FlowQuery{"even": {}, "measured": measured} {
		logical := BuildFlow(in, f, FlowQuery{Level: LevelTopics})
		q := base
		q.Level, q.View, q.Paths, q.Members = LevelTopics, ViewPhysical, true, true
		fl := BuildFlow(in, f, q)
		want := map[[2]string]FlowLink{}
		for _, l := range logical.Links {
			if l.Kind == LinkRead {
				want[[2]string{l.Source, l.Target}] = l
			}
		}
		if len(fl.Pairs) != len(want) || len(want) == 0 {
			t.Fatalf("%s: %d pairs, %d read links", name, len(fl.Pairs), len(want))
		}
		for _, p := range fl.Pairs {
			l, ok := want[[2]string{p.Topic, p.Group}]
			switch {
			case !ok:
				t.Errorf("%s: pair %s -> %s has no link", name, p.Topic, p.Group)
			case name == "even" && (p.Rate != l.Rate || p.Lag != l.Lag || p.State != l.State || (p.Delay == nil) != (l.Delay == nil) || p.Delay != nil && *p.Delay != *l.Delay):
				t.Errorf("%s: pair %+v, link %+v", name, p, l)
			case name == "measured" && (p.Rate != l.Rate || p.Lag != l.Lag || p.State != l.State || p.Delay == nil || *p.Delay != 600 && p.Lag > 0):
				t.Errorf("%s: pair %+v (delay %v), link %+v", name, p, p.Delay, l)
			}
		}
		if n := node(fl.Topics, "t:app0.events"); n == nil || n.Family != f.Topic("app0.events") {
			t.Errorf("%s: the family of a topic node: %+v", name, n)
		}
		if n := node(fl.Groups, "g:grp0"); n == nil || n.Family != f.Group("grp0") {
			t.Errorf("%s: the family of a group node: %+v", name, n)
		}
	}
}

// The level auto picks the topics for a scope of 14 at most, as the flow of that level would count them, whatever the filters.
func TestFlowAutoLevelCountsTheScope(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	few, many := pathCluster(10, 2, 2, 2), pathCluster(20, 2, 2, 2)
	for name, c := range map[string]struct {
		in   Input
		q    FlowQuery
		want string
	}{
		"few":      {few, FlowQuery{}, LevelTopics},
		"many":     {many, FlowQuery{}, LevelFamilies},
		"filtered": {many, FlowQuery{Search: "app1"}, LevelTopics},                               // app1, app10 to app19: 11 topics
		"physical": {many, FlowQuery{View: ViewPhysical, Paths: true, Broker: "1"}, LevelTopics}, // the 4 topics that broker 1 leads,
		"trouble":  {few, FlowQuery{Trouble: true, Topics: nil}, LevelTopics},
	} {
		before := flowBuilds.Load()
		auto := c.q
		auto.Level = LevelAuto
		fl := BuildFlow(c.in, f, auto)
		built := flowBuilds.Load() - before
		topics := c.q
		topics.Level = LevelTopics
		n := BuildFlow(c.in, f, topics).TopicsTotal
		if fl.Level != c.want || (n <= autoTopics) != (c.want == LevelTopics) {
			t.Errorf("%s: level %s with %d topics, want %s", name, fl.Level, n, c.want)
		}
		if want := int64(1); c.q.Broker != "" && built != 2 || c.q.Broker == "" && built != want {
			t.Errorf("%s: %d flows built", name, built)
		}
	}
}

// A consumer chosen by member is in the members of a cluster of more than 60 of them, and the group counts the ones kept.
// keep=m: no longer lifts the limit: a whole cluster would be read member by member at each reading.
func TestFlowPathsKeepTheChosenConsumer(t *testing.T) {
	in, f := pathCluster(2, 4, 1, 200), model.NewFamilies(config.Families{})
	q := FlowQuery{Member: []string{"grp0/m3"}, View: ViewPhysical, Paths: true, Level: LevelTopics, GroupsBy: GroupsByGroup}
	q.Members = PathMembers(in, f, q)
	fl := BuildFlow(in, f, q)
	if node(fl.Members, "m:grp0/m3") == nil {
		t.Errorf("consumer m3 is not in the %d members", len(fl.Members))
	}
	if n := node(fl.Groups, "g:grp0"); n == nil || n.Members != 1 {
		t.Errorf("the group counts %+v, want the one member kept", n)
	}
	if PathMembers(in, f, FlowQuery{Keep: []string{"m:grp0/m3"}}) {
		t.Error("keep=m: lifts the limit of members")
	}
}

// Every consumer given is a node of its own: none is folded into the others of every group.
func TestFlowPathsGiveEveryMember(t *testing.T) {
	in, f := pathCluster(2, 40, 3, 20), model.NewFamilies(config.Families{})
	fl := BuildFlow(in, f, FlowQuery{View: ViewPhysical, Paths: true, Members: true})
	if len(fl.Members) != 60 || node(fl.Members, "others:members") != nil {
		t.Errorf("%d members", len(fl.Members))
	}
}

// A growing lag of 20 s says the same on the pair as on the read link of the logical view, the members given or not.
func TestFlowPairsKeepTheGrowingLag(t *testing.T) {
	in, f := pathCluster(2, 4, 2, 2), model.NewFamilies(config.Families{})
	for i := range in.Lags {
		in.Lags[i].Growing = true
		in.Lags[i].Lag = 1000
		in.Lags[i].Behind = &Behind{Lo: 20_000, Hi: 20_000, Est: 20_000}
	}
	logical := BuildFlow(in, f, FlowQuery{Level: LevelTopics})
	fl := BuildFlow(in, f, FlowQuery{Level: LevelTopics, View: ViewPhysical, Paths: true, Members: true,
		LagOf:    func(string, string, int32) (int64, bool) { return 250, true },
		ReadOf:   func(string, string, int32) (float64, bool) { return 5, true },
		BehindOf: func(string, string, int32) (int64, bool) { return 20_000, true }})
	n := 0
	for _, l := range logical.Links {
		if l.Kind != LinkRead {
			continue
		}
		for _, p := range fl.Pairs {
			if p.Topic == l.Source && p.Group == l.Target {
				n++
				if p.State != l.State || p.State == StateOK {
					t.Errorf("pair %s -> %s is %q, its link %q", p.Topic, p.Group, p.State, l.State)
				}
			}
		}
	}
	if n == 0 {
		t.Error("no pair compared")
	}
}

// Under a broker, the rate and the lag of a pair are those of its chains: what passes through the brokers asked.
func TestFlowPairsOfABrokerAreTheirChains(t *testing.T) {
	in, f := pathCluster(6, 4, 2, 2), model.NewFamilies(config.Families{})
	for _, q := range []FlowQuery{{Broker: "1"}, {Broker: "1,2"}, {Search: "broker 1"}, {Broker: "1", Level: LevelTopics}} {
		q.View, q.Paths, q.Members = ViewPhysical, true, true
		fl := BuildFlow(in, f, q)
		if len(fl.Pairs) == 0 {
			t.Fatalf("%+v: no pair", q)
		}
		type sum struct {
			rate float64
			lag  int64
			n    int
		}
		got := map[[2]string]*sum{}
		for _, p := range fl.Paths {
			s := got[[2]string{p.Topic, p.Group}]
			if s == nil {
				s = &sum{}
				got[[2]string{p.Topic, p.Group}] = s
			}
			s.rate, s.lag, s.n = s.rate+p.Rate, s.lag+p.Lag, s.n+1
		}
		for _, p := range fl.Pairs {
			s := got[[2]string{p.Topic, p.Group}]
			if s == nil {
				s = &sum{}
			}
			if math.Abs(s.rate-p.Rate) > 1e-6*max(1, p.Rate) || p.Lag-s.lag > int64(s.n) || s.lag-p.Lag > int64(s.n) {
				t.Errorf("%+v: pair %s -> %s says %v msg/s and %d, its chains %v and %d", q, p.Topic, p.Group, p.Rate, p.Lag, s.rate, s.lag)
			}
		}
	}
}

// The flow without the brokers (Unreduced) keeps the names given and the members asked: only the brokers are lifted.
func TestFlowUnreducedKeepsTheNames(t *testing.T) {
	in, f := pathCluster(4, 4, 3, 2), model.NewFamilies(config.Families{})
	base := FlowQuery{View: ViewPhysical, Paths: true, Broker: "1"}
	for name, q := range map[string]FlowQuery{
		"group":  {Group: "grp1"},
		"topic":  {Topic: "app0.events"},
		"member": {Member: []string{"grp1/m0"}},
		"text":   {Search: "grp1"},
	} {
		q.View, q.Paths, q.Broker = base.View, base.Paths, base.Broker
		fl := BuildFlow(in, f, q)
		if fl.Unreduced == nil {
			t.Fatalf("%s: no unreduced flow", name)
		}
		for _, n := range fl.Unreduced.Groups {
			if (name == "group" || name == "text" || name == "member") && n.Name != "grp1" && n.Kind == NodeGroup {
				t.Errorf("%s: the unreduced flow has the group %s", name, n.Name)
			}
		}
		if name == "topic" && fl.Unreduced.TopicsTotal != 1 {
			t.Errorf("%s: %d topics unreduced", name, fl.Unreduced.TopicsTotal)
		}
	}
}

// A node that gathers nodes of one family is of that family, of several none.
func TestFlowPathsFoldedFamily(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	topics := func(rename bool) Flow {
		in := pathCluster(maxNodes+40, 1, 1, 1)
		if rename {
			for i := range in.Topology.Topics {
				old := in.Topology.Topics[i].Name
				name := fmt.Sprintf("fam.sub.t%03d", i)
				in.Topology.Topics[i].Name = name
				in.Rates[name] = in.Rates[old]
				in.Lags[i].Topic = name
			}
		}
		return BuildFlow(in, f, FlowQuery{View: ViewPhysical, Paths: true, Level: LevelTopics})
	}
	one, several := node(topics(true).Topics, "others:topics"), node(topics(false).Topics, "others:topics")
	if one == nil || one.Family != "fam.sub" {
		t.Errorf("topics of one family gathered: %+v", one)
	}
	if several == nil || several.Family != "" {
		t.Errorf("topics of several families gathered: %+v", several)
	}
}

// A family of groups, or the others of groups, is stopped when each group it gathers is; with paths only.
func TestFlowPathsStoppedFamilies(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	build := func(stopped ...string) Flow {
		in := pathCluster(1, 2, 3, 1)
		for i, name := range []string{"fa.one", "fa.two", "fb.one"} {
			in.Topology.Groups[i].Name = name
			for j := range in.Lags {
				if in.Lags[j].Group == fmt.Sprintf("grp%d", i) {
					in.Lags[j].Group, in.Lags[j].Lag = name, 10
				}
			}
		}
		for i := range in.Topology.Groups {
			g := &in.Topology.Groups[i]
			if slices.Contains(stopped, g.Name) {
				g.Members, g.ProtocolType = nil, "consumer"
			}
		}
		return BuildFlow(in, f, FlowQuery{View: ViewPhysical, Paths: true, Level: LevelTopics, GroupsBy: GroupsByFamily})
	}
	fl := build("fa.one", "fb.one")
	for id, want := range map[string]bool{"gf:" + f.Group("fa.one"): false, "gf:" + f.Group("fb.one"): true} {
		n := node(fl.Groups, id)
		if n == nil || n.Stopped != want {
			t.Errorf("%s: %+v, want stopped %v", id, n, want)
		}
		for _, p := range fl.Pairs {
			if p.Group == id && p.Stopped != want {
				t.Errorf("pair of %s: stopped %v, want %v", id, p.Stopped, want)
			}
		}
	}
	if fl = build("fa.one", "fa.two"); !node(fl.Groups, "gf:"+f.Group("fa.one")).Stopped {
		t.Error("a family whose groups are all stopped is not")
	}
}
