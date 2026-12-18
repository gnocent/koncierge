package diag

import (
	"fmt"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/model"
	"koncierge/internal/source"
)

// flowInput is a small cluster: orders read by billing (healthy) and by
// analytics (stopped), clicks read by agg (falling behind), audit unread.
func flowInput() Input {
	topo := &source.Topology{
		Topics: []source.Topic{
			{Name: "__consumer_offsets", Internal: true, Partitions: make([]source.Partition, 3)},
			{Name: "audit-log", Partitions: make([]source.Partition, 4)},
			{Name: "clicks.web.raw", Partitions: make([]source.Partition, 12)},
			{Name: "orders.eu.events", Partitions: make([]source.Partition, 6)},
			{Name: "orders.eu.refunds", Partitions: make([]source.Partition, 2)},
		},
		Groups: []source.Group{
			{Name: "agg-clicks", State: "Stable", Members: []source.Member{{ID: "a"}}},
			{Name: "analytics", State: "Empty"},
			{Name: "billing", State: "Stable", Members: []source.Member{{ID: "m1"}, {ID: "m2"}}},
		},
	}
	return Input{
		Topology: topo,
		Rates:    map[string]float64{"clicks.web.raw": 60, "orders.eu.events": 10, "orders.eu.refunds": 1},
		Lags: []GroupLag{
			{Group: "agg-clicks", Topic: "clicks.web.raw", Lag: 900, Rate: 30, Growing: true},
			{Group: "analytics", Topic: "orders.eu.events", Lag: 1998},
			{Group: "billing", Topic: "orders.eu.events", Lag: 5, Rate: 10},
			{Group: "billing", Topic: "orders.eu.refunds", Rate: 1},
		},
	}
}

// readLinks are the links from the brokers to the groups.
func readLinks(fl Flow) []FlowLink {
	var out []FlowLink
	for _, l := range fl.Links {
		if l.Kind == LinkRead {
			out = append(out, l)
		}
	}
	return out
}

func node(nodes []FlowNode, id string) *FlowNode {
	for i := range nodes {
		if nodes[i].ID == id {
			return &nodes[i]
		}
	}
	return nil
}

func TestFlowFamilies(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	fl := BuildFlow(flowInput(), f, FlowQuery{})
	if fl.Level != LevelFamilies || fl.TopicsTotal != 4 || fl.GroupsTotal != 3 || len(fl.Topics) != 3 || len(fl.Groups) != 3 {
		t.Fatalf("flow: %+v", fl)
	}
	orders := node(fl.Topics, "f:orders.eu")
	if orders == nil || orders.Count != 2 || orders.Partitions != 8 || orders.Rate != 11 || orders.Readers != 2 || orders.State != StateWarn {
		t.Errorf("orders.eu: %+v", orders)
	}
	if a := node(fl.Topics, "f:audit-log"); a == nil || a.Readers != 0 || a.State != "" {
		t.Errorf("audit-log stands alone: %+v", a)
	}
	billing := node(fl.Groups, "gf:billing")
	if billing == nil || billing.Members != 2 || billing.Count != 1 || billing.State != StateOK {
		t.Errorf("billing: %+v", billing)
	}
	if g := node(fl.Groups, "gf:agg"); g == nil || g.State != StateBad {
		t.Errorf("a consumer falling behind is in trouble: %+v", g)
	}
	if len(readLinks(fl)) != 3 {
		t.Errorf("links: %+v", fl.Links)
	}
	if node(fl.Topics, "f:__consumer_offsets") != nil {
		t.Error("internal topic in the flow")
	}
}

func TestFlowZoom(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	in := flowInput()
	fam := BuildFlow(in, f, FlowQuery{Family: "orders.eu"})
	// Without brokers drawn, a group reads from each topic: billing from both, analytics from one.
	if fam.Level != LevelFamily || len(fam.Topics) != 2 || len(fam.Groups) != 2 || len(readLinks(fam)) != 3 || len(fam.Scope) != 1 {
		t.Errorf("family: %+v", fam)
	}
	if n := node(fam.Groups, "g:billing"); n == nil || n.Count != 1 || n.Members != 2 {
		t.Errorf("billing counted once: %+v", n)
	}
	tp := BuildFlow(in, f, FlowQuery{Topic: "orders.eu.events"})
	if tp.Level != LevelTopic || len(tp.Topics) != 1 || len(tp.Groups) != 2 {
		t.Errorf("topic: %+v", tp)
	}
	g := BuildFlow(in, f, FlowQuery{Group: "billing"})
	if g.Level != LevelGroup || len(g.Topics) != 2 || len(g.Groups) != 1 {
		t.Errorf("group: %+v", g)
	}
}

// One stopped group among many does not paint its family red, and stays
// counted. The delay is the lag over the traffic, not the worst group's.
func TestStateIsAShare(t *testing.T) {
	topo := &source.Topology{Topics: []source.Topic{{Name: "sales.orders.a", Partitions: make([]source.Partition, 1)}}}
	in := Input{Topology: topo}
	for i := 0; i < 100; i++ {
		name := fmt.Sprintf("sales-%03d", i)
		topo.Groups = append(topo.Groups, source.Group{Name: name, Members: []source.Member{{ID: "m"}}})
		in.Lags = append(in.Lags, GroupLag{Group: name, Topic: "sales.orders.a", Lag: 10, Rate: 10})
	}
	in.Lags[0] = GroupLag{Group: "sales-000", Topic: "sales.orders.a", Lag: 90}
	topo.Groups[0].Members = nil
	topo.Sort()
	fl := BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{})
	g := node(fl.Groups, "gf:sales")
	if g == nil || g.State != StateOK || g.Pairs != 100 || g.Trouble != 1 {
		t.Fatalf("family: %+v", g)
	}
	if g.Delay == nil || *g.Delay > 2 {
		t.Errorf("delay: %v", g.Delay)
	}
	if r := readLinks(fl); len(r) != 1 || r[0].State != StateOK || r[0].Trouble != 1 {
		t.Errorf("link: %+v", r)
	}
	// Six in trouble make it worth a look, thirty a problem.
	for i := 1; i < 6; i++ {
		in.Lags[i].Lag, in.Lags[i].Rate = 5000, 10
	}
	fl = BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{})
	if g := node(fl.Groups, "gf:sales"); g.State != StateWarn || g.Trouble != 6 {
		t.Errorf("six in trouble: %+v", g)
	}
	for i := 6; i < 30; i++ {
		in.Lags[i].Lag, in.Lags[i].Rate = 5000, 10
	}
	fl = BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{})
	if g := node(fl.Groups, "gf:sales"); g.State != StateBad {
		t.Errorf("thirty in trouble: %+v", g)
	}
	// Zoomed on the family of groups, each pair has its exact state.
	fl = BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{GroupFamily: "sales"})
	if fl.Level != LevelGroupFamily || node(fl.Groups, "g:sales-000") == nil || node(fl.Groups, "g:sales-000").State != StateWarn {
		t.Errorf("group family: %d groups, level %s", len(fl.Groups), fl.Level)
	}
}

func TestJudge(t *testing.T) {
	for _, tc := range []struct {
		lag     int64
		rate    float64
		growing bool
		active  bool
		unknown bool
		state   string
		known   bool
	}{
		{0, 0, false, false, false, StateOK, true},
		{50, 10, false, true, false, StateOK, true},
		{1200, 10, false, true, false, StateWarn, true},
		{6000, 10, false, true, false, StateBad, true},
		{50, 10, true, true, false, StateBad, true},
		// Stopped or blocked with a lag: to watch, not to treat.
		{50, 0, false, false, false, StateWarn, false},
		{50, 0, false, true, false, StateWarn, false},
		{0, 0, false, false, false, StateOK, true},
		{61 * 10, 10, false, true, false, StateWarn, true},
		{301 * 10, 10, false, true, false, StateBad, true},
		// Right after a start: no speed yet, no alarm, unless it has stopped.
		{50, 0, false, true, true, StateOK, false},
		{50, 0, false, false, true, StateWarn, false},
	} {
		d, st := judge(GroupLag{Lag: tc.lag, Rate: tc.rate, Growing: tc.growing, RateUnknown: tc.unknown}, tc.active)
		if st != tc.state || (d != nil) != tc.known {
			t.Errorf("judge(%+v) = %v, %q", tc, d, st)
		}
	}
}

// On a sparse topic a message lands between two commits: an active group that
// read nothing over the window is not stopped while the message it waits for
// is known to be young. Old, or older than anything remembered, it is.
func TestJudgeSparseTopic(t *testing.T) {
	for _, tc := range []struct {
		behind *Behind
		active bool
		state  string
	}{
		{&Behind{Lo: 5_000, Hi: 20_000}, true, StateOK},
		{&Behind{Lo: 5_000, Hi: 90_000}, true, StateWarn},
		{&Behind{Lo: 5_000, Open: true}, true, StateWarn},
		{&Behind{Lo: 5_000, Hi: 20_000}, false, StateWarn},
		{nil, true, StateWarn},
		{&Behind{Lo: 5_000, Hi: 400_000}, true, StateBad}, // choice A: active, delay known past 5 min
		{&Behind{Lo: 400_000, Open: true}, true, StateBad},
		{&Behind{Lo: 400_000, Open: true}, false, StateWarn},
	} {
		if _, st := judge(GroupLag{Lag: 1, Rate: 0, Behind: tc.behind}, tc.active); st != tc.state {
			t.Errorf("judge(%+v, %v) = %q", tc.behind, tc.active, st)
		}
	}
}

// A small family in trouble stays visible next to bigger healthy ones.
func TestFoldKeepsTrouble(t *testing.T) {
	topo := &source.Topology{}
	in := Input{Topology: topo, Rates: map[string]float64{}}
	for i := 0; i < 40; i++ {
		name := fmt.Sprintf("big%02d.x.y", i)
		topo.Topics = append(topo.Topics, source.Topic{Name: name, Partitions: make([]source.Partition, 2)})
		in.Rates[name] = float64(1000 + i)
	}
	topo.Topics = append(topo.Topics, source.Topic{Name: "tiny.x.y", Partitions: make([]source.Partition, 1)})
	in.Rates["tiny.x.y"] = 0.1
	in.Lags = []GroupLag{{Group: "stuck", Topic: "tiny.x.y", Lag: 10}}
	topo.Sort()
	fl := BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{})
	if len(fl.Topics) != maxFamilies+1 || fl.Topics[0].Name != "tiny.x" {
		t.Fatalf("topics: %d, first %+v", len(fl.Topics), fl.Topics[0])
	}
	last := fl.Topics[len(fl.Topics)-1]
	if last.Kind != NodeOthers || last.Count != 41-maxFamilies {
		t.Errorf("others: %+v", last)
	}
	if fl.TopicsTotal != 41 {
		t.Errorf("total: %d", fl.TopicsTotal)
	}
}

func TestBuildFamilies(t *testing.T) {
	in := flowInput()
	in.Topology.ReplicaSizes = []source.ReplicaSize{{Topic: "orders.eu.events", Partition: 0, Broker: 1, Size: 100}}
	got := BuildFamilies(in, model.NewFamilies(config.Families{}))
	if len(got) != 3 || got[0].Name != "clicks.web" || got[0].State != StateBad {
		t.Fatalf("families: %+v", got)
	}
	o := got[1]
	if o.Name != "orders.eu" || o.Topics != 2 || o.Groups != 2 || o.Lag != 2003 || o.Bytes != 100 {
		t.Errorf("orders.eu: %+v", o)
	}
	// Produced and read apart: what billing reads of both topics, analytics
	// stopped; the clicks read at half the speed they are produced.
	if o.Rate != 11 || o.Read != 11 || got[0].Rate != 60 || got[0].Read != 30 {
		t.Errorf("produced and read: %+v, %+v", o, got[0])
	}
	if a := got[2]; a.Name != "audit-log" || a.Rate != 0 || a.Read != 0 || a.Groups != 0 {
		t.Errorf("audit-log, read by nobody: %+v", a)
	}
}

// The readers of a topic, what is wrong first: the stopped group, then the one
// behind, then the healthy one, then a group assigned there without a position.
func TestTopicReaders(t *testing.T) {
	in := flowInput()
	in.Topology.Groups = append(in.Topology.Groups,
		source.Group{Name: "newcomer", State: "Stable", Members: []source.Member{{ID: "n", Assigned: map[string][]int32{"orders.eu.events": {0}}}}},
		source.Group{Name: "slow", State: "Stable", Members: []source.Member{{ID: "s"}}})
	in.Topology.Sort()
	in.Lags = append(in.Lags, GroupLag{Group: "slow", Topic: "orders.eu.events", Lag: 1200, Rate: 10, Behind: &Behind{Lo: 100_000, Hi: 130_000}})
	got := TopicReaders(in, "orders.eu.events")
	var order []string
	for _, r := range got {
		order = append(order, r.Group+":"+r.Health)
	}
	if fmt.Sprint(order) != "[analytics:warn slow:warn billing:ok newcomer:]" {
		t.Fatalf("order: %v", order)
	}
	a, s, b, n := got[0], got[1], got[2], got[3]
	if a.State != "Empty" || a.Members != 0 || a.Lag == nil || *a.Lag != 1998 || a.Delay != nil || a.Rate != 0 {
		t.Errorf("analytics: %+v", a)
	}
	if s.Delay == nil || *s.Delay != 120 || s.Behind == nil || s.Behind.Hi != 130_000 {
		t.Errorf("slow: %+v", s)
	}
	if b.Members != 2 || b.Rate != 10 || *b.Lag != 5 || b.State != "Stable" {
		t.Errorf("billing: %+v", b)
	}
	if n.Lag != nil || n.Members != 1 || n.State != "Stable" {
		t.Errorf("newcomer: %+v", n)
	}
	if got := TopicReaders(in, "audit-log"); len(got) != 0 {
		t.Errorf("nobody reads audit-log: %+v", got)
	}
}

// The topics of a group, what is wrong first: billing reads both orders
// topics; a third falls behind by more than five minutes.
func TestGroupTopics(t *testing.T) {
	in := flowInput()
	in.Lags = append(in.Lags, GroupLag{Group: "billing", Topic: "clicks.web.raw", Lag: 3600, Rate: 10, Behind: &Behind{Lo: 300_000, Hi: 360_000}})
	got := GroupTopics(in, "billing")
	var order []string
	for _, g := range got {
		order = append(order, g.Topic+":"+g.Health)
	}
	if fmt.Sprint(order) != "[clicks.web.raw:bad orders.eu.events:ok orders.eu.refunds:ok]" {
		t.Fatalf("order: %v", order)
	}
	if c := got[0]; c.Delay == nil || *c.Delay != 360 || c.Behind == nil || c.Behind.Lo != 300_000 || c.Rate != 10 {
		t.Errorf("clicks: %+v", c)
	}
	// Stopped with a lag: to watch, without a delay to estimate.
	if a := GroupTopics(in, "analytics"); len(a) != 1 || a[0].Health != StateWarn || a[0].Delay != nil || a[0].Lag != 1998 {
		t.Errorf("analytics: %+v", a)
	}
	if got := GroupTopics(in, "nobody"); len(got) != 0 {
		t.Errorf("unknown group: %+v", got)
	}
}

// A topic read by two groups is read faster than it is produced: the read of
// its family adds up the groups.
func TestFamilyReadAddsUpTheGroups(t *testing.T) {
	in := flowInput()
	in.Lags = append(in.Lags, GroupLag{Group: "agg-clicks-2", Topic: "clicks.web.raw", Rate: 55})
	got := BuildFamilies(in, model.NewFamilies(config.Families{}))
	if c := got[0]; c.Name != "clicks.web" || c.Rate != 60 || c.Read != 85 || c.Groups != 2 {
		t.Errorf("clicks.web: %+v", c)
	}
}

// A member node of the flow (members=1) carries its machine: the ClientHost without the "/" Kafka writes before it, and none when unknown.
func TestFlowMemberHost(t *testing.T) {
	in := flowInput()
	in.Topology.Topics[3].Partitions = []source.Partition{{ID: 0}, {ID: 1}}
	in.Topology.Groups[2].Members = []source.Member{
		{ID: "m1", ClientID: "app-1", ClientHost: "/10.0.1.5", Assigned: map[string][]int32{"orders.eu.events": {0}}},
		{ID: "m2", ClientID: "app-2", Assigned: map[string][]int32{"orders.eu.events": {1}}},
	}
	fl := BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{Group: "billing", Members: true})
	want := map[string]string{"m:billing/m1": "10.0.1.5", "m:billing/m2": ""}
	for id, host := range want {
		n := node(fl.Members, id)
		if n == nil || n.Host != host {
			t.Errorf("%s: %+v, want host %q", id, n, host)
		}
	}
	if n := node(BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{Group: "billing"}).Groups, "g:billing"); n == nil || n.Host != "" {
		t.Errorf("a group node has no host: %+v", n)
	}
}

// A pair whose lag was not read counts neither green nor red; a node with no readable pair has no state, never "ok".
func TestAnUnreadablePairIsNeitherGreenNorRed(t *testing.T) {
	topo := &source.Topology{Topics: []source.Topic{{Name: "sales.orders.a", Partitions: make([]source.Partition, 1)}}}
	in := Input{Topology: topo}
	for i := 0; i < 2; i++ {
		name := fmt.Sprintf("sales-%03d", i)
		topo.Groups = append(topo.Groups, source.Group{Name: name, Members: []source.Member{{ID: "m"}}})
		in.Lags = append(in.Lags, GroupLag{Group: name, Topic: "sales.orders.a", Lag: 10, Rate: 10})
	}
	in.Lags[1].Unreadable = "unreadable"
	topo.Sort()
	fl := BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{})
	if g := node(fl.Groups, "gf:sales"); g == nil || g.Pairs != 1 || g.State != StateOK {
		t.Fatalf("one readable pair: %+v", g)
	}
	in.Lags[0].Unreadable = "unreadable"
	fl = BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{})
	if g := node(fl.Groups, "gf:sales"); g == nil || g.Pairs != 0 || g.State != "" {
		t.Fatalf("no readable pair: %+v", g)
	}
}
