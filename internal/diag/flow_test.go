package diag

import (
	"fmt"
	"slices"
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
	if g := node(fl.Groups, "gf:agg"); g == nil || g.State != StateWarn {
		t.Errorf("a consumer falling behind is to watch, half a minute late: %+v", g)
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

// The readings judged are one per group and topic, an abandoned group apart: how many are late, how many to treat,
// as a whole, on the nodes and on the links.
func TestFlowReads(t *testing.T) {
	in := flowInput()
	in.Lags[1].Behind = &Behind{Lo: 400_000, Open: true} // analytics, stopped for more than 5 min
	fl := BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{})
	if fl.Reads != (FlowReads{Total: 4, Late: 2, Bad: 1}) {
		t.Errorf("reads: %+v", fl.Reads)
	}
	if n := node(fl.Topics, "f:orders.eu"); n.Bad != 1 || n.Trouble != 1 {
		t.Errorf("orders.eu: %+v", n)
	}
	if n := node(fl.Groups, "gf:agg"); n.Bad != 0 || n.Trouble != 1 {
		t.Errorf("agg: %+v", n)
	}
	bad := 0
	for _, l := range readLinks(fl) {
		bad += l.Bad
		if l.Target == "gf:analytics" && l.Bad != 1 {
			t.Errorf("analytics link: %+v", l)
		}
	}
	if bad != 1 {
		t.Errorf("bad links: %d", bad)
	}
	in.Lags[1].Abandoned = true
	fl = BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{})
	if fl.Reads != (FlowReads{Total: 3, Late: 1, Unjudged: 1}) {
		t.Errorf("an abandoned group is not judged: %+v", fl.Reads)
	}
}

// The counts of the cluster do not follow the zoom nor the search; what the topics nobody reads take is said on
// their node, others included, and that it is not known is said apart: not 0.
func TestFlowWhole(t *testing.T) {
	in := flowInput()
	in.Topology.Brokers = []source.Broker{{ID: 1}, {ID: 2}}
	in.Topology.Fenced = []source.Fenced{{ID: 3}}                // isolated
	in.Topology.Topics[0].Partitions[0].Replicas = []int32{1, 4} // 4 is cited by a replica only, of an internal topic
	in.Rates["audit-log"] = 3
	f := model.NewFamilies(config.Families{})
	want := FlowWhole{Families: 3, Topics: 4, Brokers: 4}
	for _, q := range []FlowQuery{{}, {Family: "orders.eu"}, {Topic: "audit-log"}, {Level: LevelTopics, Search: "clicks"}} {
		if fl := BuildFlow(in, f, q); fl.Whole != want {
			t.Errorf("%+v: whole %+v", q, fl.Whole)
		}
	}
	fl := BuildFlow(in, f, FlowQuery{AskNoReader: true, NoReader: map[string]bool{"audit-log": true}})
	if n := node(fl.Topics, "f:audit-log"); fl.NoReaderUnknown || n.NoReaderRate != 3 {
		t.Errorf("unread: %v, %+v", fl.NoReaderUnknown, n)
	}
	if fl := BuildFlow(in, f, FlowQuery{}); fl.NoReaderUnknown {
		t.Errorf("not asked: %+v", fl)
	}
	if fl := BuildFlow(in, f, FlowQuery{AskNoReader: true}); !fl.NoReaderUnknown || node(fl.Topics, "f:audit-log").NoReaderRate != 0 {
		t.Errorf("not known: %+v", fl)
	}
	many := Input{Topology: &source.Topology{}, Rates: map[string]float64{}}
	unread := map[string]bool{}
	for i := 0; i < maxNodes+5; i++ {
		name := fmt.Sprintf("t%02d", i)
		many.Topology.Topics = append(many.Topology.Topics, source.Topic{Name: name, Partitions: make([]source.Partition, 1)})
		many.Rates[name], unread[name] = 2, true
	}
	fl = BuildFlow(many, f, FlowQuery{Level: LevelTopics, NoReader: unread})
	if o := node(fl.Topics, "others:topics"); o == nil || o.NoReader != 5 || o.NoReaderRate != 10 {
		t.Errorf("others: %+v", o)
	}
}

// Asked to choose, the flow draws the consumer groups one by one up to 60 (30 shown), by family beyond, and one by
// one under a zoom; the level of the topics does not change that.
func TestFlowGroupsAuto(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	input := func(groups int) Input {
		topo := &source.Topology{Topics: []source.Topic{{Name: "sales.orders.a", Partitions: make([]source.Partition, 1)}}}
		in := Input{Topology: topo}
		for i := 0; i < groups; i++ {
			name := fmt.Sprintf("app%02d-consumer", i)
			topo.Groups = append(topo.Groups, source.Group{Name: name, Members: []source.Member{{ID: "m"}}})
			in.Lags = append(in.Lags, GroupLag{Group: name, Topic: "sales.orders.a"})
		}
		topo.Sort()
		return in
	}
	for _, tc := range []struct {
		groups int
		q      FlowQuery
		by     string
		nodes  int
		kind   string
	}{
		{60, FlowQuery{}, GroupsByGroup, maxNodes + 1, NodeGroup},
		{61, FlowQuery{}, GroupsByFamily, maxFamilies + 1, NodeGroupFamily},
		{61, FlowQuery{Level: LevelTopics}, GroupsByFamily, maxFamilies + 1, NodeGroupFamily},
		{61, FlowQuery{Topic: "sales.orders.a"}, GroupsByGroup, maxNodes + 1, NodeGroup},
		{61, FlowQuery{Family: "sales.orders"}, GroupsByGroup, maxNodes + 1, NodeGroup},
	} {
		in := input(tc.groups)
		q := tc.q
		q.GroupsBy = GroupsBy(in, q)
		fl := BuildFlow(in, f, q)
		if fl.GroupsBy != tc.by || len(fl.Groups) != tc.nodes || fl.Groups[0].Kind != tc.kind {
			t.Errorf("%d groups, %+v: by %s, %d nodes of %s", tc.groups, tc.q, fl.GroupsBy, len(fl.Groups), fl.Groups[0].Kind)
		}
	}
	if fl := BuildFlow(input(3), f, FlowQuery{}); fl.GroupsBy != "" || fl.Groups[0].Kind != NodeGroupFamily {
		t.Errorf("not asked: %q, %+v", fl.GroupsBy, fl.Groups)
	}
}

// A consumer group asked for keeps its family when the flow chose to draw them by family.
func TestFlowKeepsTheFamilyOfAGroupAsked(t *testing.T) {
	topo := &source.Topology{Topics: []source.Topic{{Name: "sales.orders.a", Partitions: make([]source.Partition, 1)}}}
	in := Input{Topology: topo}
	for i := 0; i < 70; i++ {
		name := fmt.Sprintf("f%02d-consumer", i)
		topo.Groups = append(topo.Groups, source.Group{Name: name, Members: []source.Member{{ID: "m"}}})
		in.Lags = append(in.Lags, GroupLag{Group: name, Topic: "sales.orders.a", Rate: float64(100 - i)})
	}
	topo.Sort()
	f := model.NewFamilies(config.Families{})
	q := FlowQuery{Keep: []string{"g:f69-consumer"}}
	q.GroupsBy = GroupsBy(in, q)
	fl := BuildFlow(in, f, q)
	if want := "gf:" + f.Group("f69-consumer"); node(fl.Groups, want) == nil || len(fl.Groups) != maxFamilies+1 {
		t.Errorf("%s is not kept: %+v", want, fl.Groups)
	}
}

// The middle stage can be the racks under a zoom too, and the partitions of a topic zoomed can be left out.
func TestFlowMiddle(t *testing.T) {
	in, _ := simInput(t, "small")
	f := model.NewFamilies(config.Families{})
	zoom := FlowQuery{Topic: "orders", View: ViewPhysical}
	if fl := BuildFlow(in, f, zoom); len(fl.Brokers) == 0 || fl.Brokers[0].Kind != NodeBroker {
		t.Fatalf("brokers under a zoom: %+v", fl.Brokers)
	}
	zoom.Middle = MiddleRacks
	fl := BuildFlow(in, f, zoom)
	if len(fl.Brokers) == 0 || fl.Brokers[0].Kind != NodeRack {
		t.Errorf("racks: %+v", fl.Brokers)
	}
	coherent(t, "racks", fl)
	fl = BuildFlow(in, f, FlowQuery{Topic: "orders", Middle: MiddleNone})
	if len(fl.Brokers) != 0 || len(readLinks(fl)) == 0 || readLinks(fl)[0].Source != "t:orders" {
		t.Errorf("no middle: %+v, %+v", fl.Brokers, fl.Links)
	}
	coherent(t, "no middle", fl)
}

// Asked for its people, a group node names its members with what they hold of the topics of the flow, 200 at most;
// a group without members and a family name none.
func TestFlowPeople(t *testing.T) {
	topo := &source.Topology{Topics: []source.Topic{
		{Name: "a.x.y", Partitions: make([]source.Partition, 1)},
		{Name: "b.x.y", Partitions: make([]source.Partition, 1)},
	}}
	crowd := source.Group{Name: "crowd"}
	for i := 0; i < 250; i++ {
		crowd.Members = append(crowd.Members, source.Member{ID: fmt.Sprintf("m%03d", i), ClientID: fmt.Sprintf("c%03d", i), ClientHost: "/10.0.0.1", Rack: "r1",
			Assigned: map[string][]int32{"a.x.y": {0}, "b.x.y": {0, 1}}})
	}
	topo.Groups = []source.Group{crowd, {Name: "idle"}}
	topo.Sort()
	in := Input{Topology: topo, Lags: []GroupLag{{Group: "crowd", Topic: "a.x.y"}, {Group: "crowd", Topic: "b.x.y"}, {Group: "idle", Topic: "a.x.y"}}}
	f := model.NewFamilies(config.Families{})
	fl := BuildFlow(in, f, FlowQuery{Level: LevelTopics, People: true})
	n := node(fl.Groups, "g:crowd")
	if n == nil || n.Members != 250 || len(n.People) != 200 || n.People[0] != (FlowPerson{Name: "c000", Host: "10.0.0.1", Rack: "r1", Partitions: 3}) {
		t.Fatalf("crowd: %d of %+v", len(n.People), n)
	}
	if idle := node(fl.Groups, "g:idle"); idle.People != nil {
		t.Errorf("idle: %+v", idle.People)
	}
	// Under a zoom on a topic, what a member holds is of that topic.
	if z := node(BuildFlow(in, f, FlowQuery{Topic: "a.x.y", People: true}).Groups, "g:crowd"); z.People[0].Partitions != 1 {
		t.Errorf("zoom: %+v", z.People[0])
	}
	for _, q := range []FlowQuery{{Level: LevelTopics}, {People: true}} {
		for _, g := range BuildFlow(in, f, q).Groups {
			if g.People != nil {
				t.Errorf("%+v: %s names %d", q, g.ID, len(g.People))
			}
		}
	}
}

// One stopped group among many does not paint its family red, and stays
// counted. The delay is that of the oldest unread message among the pairs dated.
func TestStateIsAShare(t *testing.T) {
	topo := &source.Topology{Topics: []source.Topic{{Name: "sales.orders.a", Partitions: make([]source.Partition, 1)}}}
	in := Input{Topology: topo}
	for i := 0; i < 100; i++ {
		name := fmt.Sprintf("sales-%03d", i)
		topo.Groups = append(topo.Groups, source.Group{Name: name, Members: []source.Member{{ID: "m"}}})
		in.Lags = append(in.Lags, GroupLag{Group: name, Topic: "sales.orders.a", Lag: 10, Rate: 10, Behind: &Behind{Lo: 1_000, Hi: 1_000, Est: 1_000}})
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
		in.Lags[i].Lag, in.Lags[i].Rate, in.Lags[i].Behind = 5000, 10, nil
	}
	fl = BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{})
	if g := node(fl.Groups, "gf:sales"); g.State != StateWarn || g.Trouble != 6 {
		t.Errorf("six in trouble: %+v", g)
	}
	for i := 6; i < 30; i++ {
		in.Lags[i].Lag, in.Lags[i].Rate, in.Lags[i].Behind = 5000, 10, nil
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
		// A lag that grows is to watch from the start, to treat from the same age as another.
		{50, 10, true, true, false, StateWarn, true},
		{301 * 10, 10, true, true, false, StateBad, true},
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
		var behind *Behind
		if tc.known && tc.lag > 0 {
			ms := int64(float64(tc.lag) / tc.rate * 1000)
			behind = &Behind{Lo: ms, Hi: ms, Est: ms}
		}
		d, st := judge(GroupLag{Lag: tc.lag, Rate: tc.rate, Growing: tc.growing, RateUnknown: tc.unknown, Behind: behind}, tc.active)
		if st != tc.state || (d != nil) != tc.known {
			t.Errorf("judge(%+v) = %v, %q", tc, d, st)
		}
	}
}

// Without a measured speed, a known age still judges a late group (amber from delayWarn, red from delayBad).
func TestJudgeUnknownRateByAge(t *testing.T) {
	for _, tc := range []struct {
		age     int64 // ms
		growing bool
		state   string
	}{
		{30_000, false, StateOK},
		{30_000, true, StateWarn},
		{60_000, false, StateWarn},
		{300_000, false, StateBad},
		{7_200_000, false, StateBad},
		{7_200_000, true, StateBad},
	} {
		g := GroupLag{Lag: 50, Growing: tc.growing, RateUnknown: true, Behind: &Behind{Lo: tc.age, Hi: tc.age, Est: tc.age}}
		if _, st := judge(g, true); st != tc.state {
			t.Errorf("age %d ms, growing %v: %q, want %q", tc.age, tc.growing, st, tc.state)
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
		{&Behind{Lo: 5_000, Hi: 400_000}, true, StateBad}, // delay known past 5 min, active or stopped
		{&Behind{Lo: 400_000, Open: true}, true, StateBad},
		{&Behind{Lo: 400_000, Open: true}, false, StateBad},
		{&Behind{Lo: 5_000, Hi: 90_000}, false, StateWarn},
		{nil, false, StateWarn},
	} {
		if _, st := judge(GroupLag{Lag: 1, Rate: 0, Behind: tc.behind}, tc.active); st != tc.state {
			t.Errorf("judge(%+v, %v) = %q", tc.behind, tc.active, st)
		}
	}
}

// A consumer group that nobody reads and that has messages left is stopped, not one that assigns its partitions
// itself and goes on committing: it is named on its node and counted, and ranks before the healthy ones.
func TestFoldPutsTheStoppedBeforeTheHealthy(t *testing.T) {
	list, moved := fold(map[string]*FlowNode{
		"g:ok":      {ID: "g:ok", Name: "ok", State: StateOK, Rate: 100},
		"g:stopped": {ID: "g:stopped", Name: "stopped", Stopped: true},
		"g:warn":    {ID: "g:warn", Name: "warn", State: StateWarn},
		"g:bad":     {ID: "g:bad", Name: "bad", State: StateBad, Stopped: true},
	}, 3, nil, "others:groups")
	var order []string
	for _, n := range list {
		order = append(order, n.ID)
	}
	if want := []string{"g:bad", "g:warn", "g:stopped", "others:groups"}; !slices.Equal(order, want) || moved["g:ok"] != "others:groups" {
		t.Errorf("order: %v, moved: %v", order, moved)
	}

	in := flowInput()
	in.Topology.Groups[1].ProtocolType = "consumer" // analytics is coordinated: without members, it is stopped
	in.Topology.Groups = append(in.Topology.Groups, source.Group{Name: "flink", State: "Empty"})
	in.Topology.Sort()
	in.Lags = append(in.Lags, GroupLag{Group: "flink", Topic: "orders.eu.events", Lag: 50, Rate: 10})
	in.Manual = map[string]Activity{"flink": {State: ActivityActive}}
	f := model.NewFamilies(config.Families{})
	fl := BuildFlow(in, f, FlowQuery{Level: LevelTopics})
	for id, want := range map[string]bool{"g:analytics": true, "g:flink": false, "g:agg-clicks": false, "g:billing": false} {
		if n := node(fl.Groups, id); n == nil || n.Stopped != want {
			t.Errorf("%s: %+v", id, n)
		}
	}
	if byFamily := BuildFlow(in, f, FlowQuery{}); fl.StoppedGroups != 1 || byFamily.StoppedGroups != 1 {
		t.Errorf("stopped groups: %d, by family %d", fl.StoppedGroups, byFamily.StoppedGroups)
	}
}

// A consumer group is said stopped only when that is known: not one that assigns its partitions itself while nothing
// says it stopped (a date in the past, too few commits seen), nor one that could not be described or is not there.
func TestAGroupIsNotSaidStoppedWhenNotKnown(t *testing.T) {
	for name, tc := range map[string]struct {
		group  *source.Group
		manual map[string]Activity
		want   bool
	}{
		"coordinated":       {group: &source.Group{Name: "g", ProtocolType: "consumer"}, want: true},
		"manual, inactive":  {group: &source.Group{Name: "g"}, manual: map[string]Activity{"g": {State: ActivityInactive}}, want: true},
		"manual, at a date": {group: &source.Group{Name: "g"}},
		"manual, unknown":   {group: &source.Group{Name: "g"}, manual: map[string]Activity{"g": {State: ActivityUnknown}}},
		"manual, not seen":  {group: &source.Group{Name: "g"}, manual: map[string]Activity{}},
		"undescribed":       {group: &source.Group{Name: "g", Undescribed: true}},
		"not listed":        {},
	} {
		in := flowInput()
		if tc.group != nil {
			in.Topology.Groups = append(in.Topology.Groups, *tc.group)
			in.Topology.Sort()
		}
		in.Manual = tc.manual
		in.Lags = []GroupLag{{Group: "g", Topic: "orders.eu.events", Lag: 50}}
		fl := BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{Level: LevelTopics})
		if n := node(fl.Groups, "g:g"); n == nil || n.Stopped != tc.want || (fl.StoppedGroups == 1) != tc.want {
			t.Errorf("%s: %+v, %d stopped", name, n, fl.StoppedGroups)
		}
	}
}

// A node asked for by its id is never folded, and takes the place of the last of the others.
func TestFoldKeepsWhatIsAsked(t *testing.T) {
	topo := &source.Topology{}
	in := Input{Topology: topo, Rates: map[string]float64{}}
	for i := 0; i < maxNodes+5; i++ {
		name := fmt.Sprintf("t%02d", i)
		topo.Topics = append(topo.Topics, source.Topic{Name: name, Partitions: make([]source.Partition, 1)})
		in.Rates[name] = float64(1000 - i)
	}
	topo.Sort()
	last := fmt.Sprintf("t:t%02d", maxNodes+4)
	f := model.NewFamilies(config.Families{})
	if fl := BuildFlow(in, f, FlowQuery{Level: LevelTopics}); node(fl.Topics, last) != nil {
		t.Fatalf("the quietest topic is folded unless asked: %+v", fl.Topics)
	}
	fl := BuildFlow(in, f, FlowQuery{Level: LevelTopics, Keep: []string{last}})
	if len(fl.Topics) != maxNodes+1 || node(fl.Topics, last) == nil || fl.Folded(last) {
		t.Fatalf("kept: %d nodes, %+v", len(fl.Topics), fl.Topics)
	}
	if o := node(fl.Topics, "others:topics"); o == nil || o.Count != 5 || !fl.Folded(fmt.Sprintf("t:t%02d", maxNodes-1)) {
		t.Errorf("others: %+v", o)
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
	if len(got) != 3 || got[0].Name != "clicks.web" || got[0].State != StateWarn {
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
	in.Lags = append(in.Lags, GroupLag{Group: "slow", Topic: "orders.eu.events", Lag: 1200, Rate: 10, Behind: &Behind{Lo: 100_000, Hi: 130_000, Est: 120_000}})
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
	if n.Lag != nil || n.Members != 1 || n.State != "Stable" || !n.RateUnknown || b.RateUnknown {
		t.Errorf("newcomer: %+v", n)
	}
	if got := TopicReaders(in, "audit-log"); len(got) != 0 {
		t.Errorf("nobody reads audit-log: %+v", got)
	}
}

// A reader says that the retention caught it; one that it leaves alone says nothing.
func TestTopicReadersSayTheRetentionRisk(t *testing.T) {
	in := flowInput()
	for i := range in.Lags {
		if in.Lags[i].Group == "analytics" {
			in.Lags[i].Lost = true
		}
	}
	for _, r := range TopicReaders(in, "orders.eu.events") {
		if r.AtRisk != (r.Group == "analytics") {
			t.Errorf("%s: %+v", r.Group, r)
		}
	}
}

// The delay of a topic is charged to the late groups that read it: not to a share group, and to a stopped one only
// when nobody else reads.
func TestLateReaders(t *testing.T) {
	in := flowInput()
	in.Topology.Groups = append(in.Topology.Groups,
		source.Group{Name: "slow", State: "Stable", Members: []source.Member{{ID: "s"}}},
		source.Group{Name: "queue", Type: "share", State: "Stable", Members: []source.Member{{ID: "q"}}})
	in.Topology.Sort()
	for _, group := range []string{"slow", "queue"} {
		in.Lags = append(in.Lags, GroupLag{Group: group, Topic: "orders.eu.events", Lag: 1200, Rate: 10, Behind: &Behind{Lo: 100_000, Hi: 130_000, Est: 120_000}})
	}
	if got := LateReaders(in, "orders.eu.events"); fmt.Sprint(got) != "[slow]" {
		t.Errorf("beside living readers: %v", got)
	}
	in.Lags = slices.DeleteFunc(in.Lags, func(l GroupLag) bool { return l.Group != "analytics" })
	for i := range in.Topology.Groups {
		in.Topology.Groups[i].Members = nil
	}
	if got := LateReaders(in, "orders.eu.events"); fmt.Sprint(got) != "[analytics]" {
		t.Errorf("stopped and alone: %v", got)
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

// The delay of a group, of a topic and of the link between them is the age of the oldest unread message of their worst
// pair, whatever the speeds; a member does not say one yet, and a late pair whose age is not known never makes a zero.
func TestDelayOfAGroupIsItsWorstPair(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	in := flowInput()
	young, old := &Behind{Lo: 60_000, Hi: 60_000, Est: 60_000}, &Behind{Lo: 16_721_000, Hi: 16_721_000, Est: 16_721_000}
	in.Lags = []GroupLag{
		{Group: "billing", Topic: "orders.eu.events", Lag: 9000, Rate: 1, Behind: young},
		{Group: "billing", Topic: "orders.eu.refunds", Lag: 2, Rate: 500, Behind: old},
	}
	fl := BuildFlow(in, f, FlowQuery{Level: LevelTopics})
	want := func(what string, d *float64, v float64) {
		t.Helper()
		if d == nil || *d != v {
			t.Errorf("%s: delay %v, want %v", what, d, v)
		}
	}
	g := node(fl.Groups, "g:billing")
	want("group", g.Delay, 16721)
	if g.State != StateBad || g.WorstTopic != "orders.eu.refunds" {
		t.Errorf("group: %+v", g)
	}
	want("topic", node(fl.Topics, "t:orders.eu.events").Delay, 60)
	for _, l := range readLinks(fl) {
		want(l.Source, l.Delay, map[string]float64{"t:orders.eu.events": 60, "t:orders.eu.refunds": 16721}[l.Source])
	}

	// A stopped group has a delay when it is dated, and its worst pair comes first.
	in.Topology.Group("billing").Members = nil
	want("stopped", GroupTopics(in, "billing")[0].Delay, 16721)
	in.Topology.Group("billing").Members = []source.Member{{ID: "m1"}}

	members := BuildFlow(in, f, FlowQuery{Level: LevelTopics, Members: true})
	for _, n := range members.Members {
		if n.Delay != nil {
			t.Errorf("member %s: %v", n.ID, *n.Delay)
		}
	}
	for _, l := range members.Links {
		if l.Delay != nil {
			t.Errorf("link %s -> %s of a member: %v", l.Source, l.Target, *l.Delay)
		}
	}

	// One pair up to date, the other late and not dated: the delay is not known, not zero.
	in.Lags = []GroupLag{
		{Group: "billing", Topic: "orders.eu.events", Rate: 1},
		{Group: "billing", Topic: "orders.eu.refunds", Lag: 2, Rate: 500},
	}
	if d := node(BuildFlow(in, f, FlowQuery{Level: LevelTopics}).Groups, "g:billing").Delay; d != nil {
		t.Errorf("late and not dated: %v", *d)
	}
}

// The logical views leave out the topics whose name starts with "_", counts included; the physical view and a zoom on
// one of them keep it.
func TestFlowLeavesOutTheTechnicalTopics(t *testing.T) {
	in := flowInput()
	f := model.NewFamilies(config.Families{})
	base := BuildFlow(in, f, FlowQuery{Level: LevelTopics})
	in.Topology.Topics = append(in.Topology.Topics, source.Topic{Name: "_schemas", Partitions: make([]source.Partition, 1)})
	in.Topology.Sort()
	in.Rates["_schemas"] = 3
	fl := BuildFlow(in, f, FlowQuery{Level: LevelTopics})
	if fl.Whole != base.Whole || node(fl.Topics, "t:_schemas") != nil || len(fl.Topics) != len(base.Topics) {
		t.Errorf("logical: whole %+v (want %+v), topics %+v", fl.Whole, base.Whole, fl.Topics)
	}
	if node(BuildFlow(in, f, FlowQuery{Topic: "_schemas"}).Topics, "t:_schemas") == nil {
		t.Error("zoomed: _schemas is missing")
	}
	if p := BuildFlow(in, f, FlowQuery{Level: LevelTopics, View: ViewPhysical}); node(p.Topics, "t:_schemas") == nil || p.Whole != base.Whole {
		t.Errorf("physical: whole %+v, topics %+v", p.Whole, p.Topics)
	}
}

// Drawn in the physical view for what it weighs on the brokers, a technical topic is neither one of the topics counted nor one
// that nobody reads: the heads say the same figures on every axis. Asked for by its name, it is both.
func TestATechnicalTopicIsDrawnAndNotCounted(t *testing.T) {
	in, f := flowInput(), model.NewFamilies(config.Families{})
	in.Topology.Topics = append(in.Topology.Topics, source.Topic{Name: "_schemas", Partitions: []source.Partition{{Leader: 1, Replicas: []int32{1}}}})
	in.Topology.Sort()
	in.Rates["_schemas"] = 3
	unread := map[string]bool{"_schemas": true}
	for _, level := range []string{LevelTopics, LevelFamilies} {
		logical := BuildFlow(in, f, FlowQuery{Level: level, NoReader: unread})
		physical := BuildFlow(in, f, FlowQuery{Level: level, View: ViewPhysical, NoReader: unread})
		if len(physical.Topics) != len(logical.Topics)+1 {
			t.Fatalf("%s: %d topics drawn by brokers, %d by topics", level, len(physical.Topics), len(logical.Topics))
		}
		if physical.TopicsTotal != logical.TopicsTotal {
			t.Errorf("%s: %d topics counted by brokers, %d by topics", level, physical.TopicsTotal, logical.TopicsTotal)
		}
		for _, n := range physical.Topics {
			if n.NoReader != 0 || n.NoReaderRate != 0 {
				t.Errorf("%s: %s is said to be read by nobody", level, n.ID)
			}
		}
	}
	if fl := BuildFlow(in, f, FlowQuery{Level: LevelTopics, View: ViewPhysical, NoReader: unread, Unread: true}); len(fl.Topics) != 0 {
		t.Errorf("it is among those that nobody reads: %+v", fl.Topics)
	}
	for name, q := range map[string]FlowQuery{"zoomed": {Topic: "_schemas"}, "searched": {Level: LevelTopics, Search: "_schemas"}} {
		q.View, q.NoReader = ViewPhysical, unread
		fl := BuildFlow(in, f, q)
		if n := node(fl.Topics, "t:_schemas"); fl.TopicsTotal != 1 || n == nil || n.NoReader != 1 {
			t.Errorf("%s: %d topics, %+v", name, fl.TopicsTotal, n)
		}
	}
}

// A producer that writes to several topics is one producer of the flow; what was not counted is not added.
func TestTheProducersOfTheFlowAreCountedOnce(t *testing.T) {
	in, f := flowInput(), model.NewFamilies(config.Families{})
	fl := BuildFlow(in, f, FlowQuery{Level: LevelTopics})
	if len(fl.Producers) < 3 {
		t.Fatalf("%d topics", len(fl.Producers))
	}
	ids := map[string][]int64{fl.Topics[0].Name: {1, 2, 3}, fl.Topics[1].Name: {3, 4}}
	fl.CountProducers(ids)
	if a, b := fl.Producers[0], fl.Producers[1]; a.Count != 3 || b.Count != 2 || fl.ProducersTotal != 4 {
		t.Errorf("%d and %d producers, %d in all (want 3, 2 and 4)", a.Count, b.Count, fl.ProducersTotal)
	}
	if !fl.Producers[2].Uncounted {
		t.Errorf("the topic without an answer is counted: %+v", fl.Producers[2])
	}
}
