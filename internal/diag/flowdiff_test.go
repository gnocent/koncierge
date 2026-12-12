package diag

import (
	"fmt"
	"slices"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/model"
	"koncierge/internal/source"
)

func topicsFlow(in Input) Flow {
	return BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{Level: LevelTopics})
}

func changeOf(list []FlowChange, id string) *FlowChange {
	for i := range list {
		if list[i].ID == id {
			return &list[i]
		}
	}
	return nil
}

func TestCompareFlowsNewAndGone(t *testing.T) {
	old := flowInput()
	now := flowInput()
	// A group that is new, a topic that is gone (with the pair that read it).
	now.Topology.Groups = append(now.Topology.Groups, source.Group{Name: "fresh", State: "Stable", Members: []source.Member{{ID: "x"}}})
	now.Lags = append(now.Lags, GroupLag{Group: "fresh", Topic: "orders.eu.events", Lag: 0, Rate: 4})
	old.Lags = append(old.Lags, GroupLag{Group: "gone-group", Topic: "clicks.web.raw", Rate: 2})
	old.Topology.Groups = append(old.Topology.Groups, source.Group{Name: "gone-group", State: "Stable"})
	d := CompareFlows(topicsFlow(old), topicsFlow(now))
	if c := changeOf(d.Nodes, "g:fresh"); c == nil || c.Change != ChangeNew || c.After != 4 {
		t.Errorf("a new group: %+v", c)
	}
	if c := changeOf(d.Nodes, "g:gone-group"); c == nil || c.Change != ChangeGone || c.Before != 2 {
		t.Errorf("a gone group: %+v", c)
	}
	if c := changeOf(d.Links, "t:orders.eu.events>g:fresh"); c == nil || c.Change != ChangeNew || c.Kind != ChangePair {
		t.Errorf("a new couple: %+v", c)
	}
	if c := changeOf(d.Links, "t:clicks.web.raw>g:gone-group"); c == nil || c.Change != ChangeGone {
		t.Errorf("a couple whose group has no position any more is gone: %+v", c)
	}
	if d.New != 2 || d.Gone != 2 {
		t.Errorf("totals: %+v", d)
	}
	// A topic deleted.
	now = flowInput()
	now.Topology.Topics = now.Topology.Topics[:len(now.Topology.Topics)-1] // orders.eu.refunds
	now.Lags = now.Lags[:len(now.Lags)-1]
	d = CompareFlows(topicsFlow(flowInput()), topicsFlow(now))
	if c := changeOf(d.Nodes, "t:orders.eu.refunds"); c == nil || c.Change != ChangeGone {
		t.Errorf("a gone topic: %+v", c)
	}
}

func TestCompareFlowsAStoppedCoupleIsNotGone(t *testing.T) {
	old, now := flowInput(), flowInput()
	old.Lags[1] = GroupLag{Group: "analytics", Topic: "orders.eu.events", Lag: 10, Rate: 5}
	// analytics stopped: the position is still there, nothing is read.
	d := CompareFlows(topicsFlow(old), topicsFlow(now))
	c := changeOf(d.Links, "t:orders.eu.events>g:analytics")
	if c == nil || c.Change != ChangeRate || c.Pct == nil || *c.Pct != -100 || c.After != 0 {
		t.Fatalf("a stopped couple is -100 %%: %+v", c)
	}
	if n := changeOf(d.Nodes, "g:analytics"); n == nil || n.Change != ChangeRate || *n.Pct != -100 {
		t.Errorf("and so is its group: %+v", n)
	}
	if d.Gone != 0 {
		t.Errorf("gone: %d", d.Gone)
	}
}

func TestCompareFlowsFromZeroHasNoPercentage(t *testing.T) {
	old, now := flowInput(), flowInput()
	now.Lags[1] = GroupLag{Group: "analytics", Topic: "orders.eu.events", Lag: 0, Rate: 6}
	d := CompareFlows(topicsFlow(old), topicsFlow(now))
	c := changeOf(d.Links, "t:orders.eu.events>g:analytics")
	if c == nil || c.Change != ChangeFromZero || c.Pct != nil || c.Before != 0 || c.After != 6 {
		t.Fatalf("from zero: %+v", c)
	}
	if d.FromZero != 2 { // the couple and its group
		t.Errorf("totals: %+v", d)
	}
}

func TestCompareFlowsRateThresholds(t *testing.T) {
	for _, c := range []struct {
		before, after float64
		want          string
	}{
		{10, 20, ChangeRate}, // +100 %
		{10, 12.5, ChangeRate},
		{10, 12.4, ""},
		{10, 7.5, ChangeRate},
		{10, 7.6, ""},
		{0.4, 0.8, ""}, // under 1 msg/s on both sides
		{0.5, 1.5, ChangeRate},
		{1, 0.5, ChangeRate},
		{0, 0.5, ""},
	} {
		old, now := flowInput(), flowInput()
		old.Rates["orders.eu.refunds"], now.Rates["orders.eu.refunds"] = c.before, c.after
		d := CompareFlows(topicsFlow(old), topicsFlow(now))
		got := ""
		if n := changeOf(d.Nodes, "t:orders.eu.refunds"); n != nil {
			got = n.Change
		}
		if got != c.want {
			t.Errorf("%v to %v: %q, want %q", c.before, c.after, got, c.want)
		}
	}
	old, now := flowInput(), flowInput()
	old.Rates["orders.eu.events"], now.Rates["orders.eu.events"] = 10, 20
	d := CompareFlows(topicsFlow(old), topicsFlow(now))
	if n := changeOf(d.Nodes, "t:orders.eu.events"); n == nil || n.Pct == nil || *n.Pct != 100 {
		t.Errorf("doubled: %+v", n)
	}
}

func TestCompareFlowsOfTheSameFlowIsEmpty(t *testing.T) {
	d := CompareFlows(topicsFlow(flowInput()), topicsFlow(flowInput()))
	if d.Total() != 0 || len(d.Nodes) != 0 || len(d.Links) != 0 || d.Truncated {
		t.Errorf("%+v", d)
	}
}

// A member that comes back with a new member.id is not a change: the members are not compared.
func TestCompareFlowsDoesNotCompareTheMembers(t *testing.T) {
	hold := func(id string) source.Member {
		return source.Member{ID: id, Assigned: map[string][]int32{"orders.eu.events": {0}, "orders.eu.refunds": {0}}}
	}
	old, now := flowInput(), flowInput()
	old.Topology.Groups[2].Members = []source.Member{hold("m1")}
	now.Topology.Groups = append([]source.Group(nil), now.Topology.Groups...)
	now.Topology.Groups[2].Members = []source.Member{hold("m1-new")}
	q := FlowQuery{Level: LevelTopics, Members: true}
	a, b := BuildFlow(old, model.NewFamilies(config.Families{}), q), BuildFlow(now, model.NewFamilies(config.Families{}), q)
	if len(a.Members) == 0 || fmt.Sprint(nodeIDs(a.Members)) == fmt.Sprint(nodeIDs(b.Members)) {
		t.Fatalf("the members must differ for this test: %v %v", nodeIDs(a.Members), nodeIDs(b.Members))
	}
	if d := CompareFlows(a, b); d.Total() != 0 {
		t.Errorf("members compared: %+v", d)
	}
}

// What a flow folds into "others" is neither new nor gone in the other.
func TestCompareFlowsAFoldedNodeIsNeitherNewNorGone(t *testing.T) {
	build := func(troubled int) Flow {
		f := model.NewFamilies(config.Families{})
		topo := &source.Topology{}
		in := Input{Topology: topo, Rates: map[string]float64{}}
		for i := 0; i < 40; i++ {
			tn, gn := fmt.Sprintf("t%02d", i), fmt.Sprintf("g%02d", i)
			topo.Topics = append(topo.Topics, source.Topic{Name: tn, Partitions: make([]source.Partition, 1)})
			topo.Groups = append(topo.Groups, source.Group{Name: gn, State: "Stable", Members: []source.Member{{ID: "m"}}})
			lag := GroupLag{Group: gn, Topic: tn, Lag: 1, Rate: float64(40 - i)}
			if i == troubled {
				lag = GroupLag{Group: gn, Topic: tn, Lag: 1000000, Rate: 1}
			}
			in.Lags = append(in.Lags, lag)
			in.Rates[tn] = float64(40 - i)
		}
		return BuildFlow(in, f, FlowQuery{Level: LevelTopics})
	}
	old, now := build(-1), build(39) // g39, the smallest, is folded in the first and in trouble (drawn) in the second
	if node(old.Groups, "g:g39") != nil || node(now.Groups, "g:g39") == nil {
		t.Fatalf("the fixture: %v / %v", nodeIDs(old.Groups), nodeIDs(now.Groups))
	}
	d := CompareFlows(old, now)
	if c := changeOf(d.Nodes, "g:g39"); c != nil {
		t.Errorf("a node that the older flow folded is not new: %+v", c)
	}
	// The one that left the 30 to make room (g29) is folded now: neither gone.
	if node(now.Groups, "g:g29") != nil {
		t.Fatalf("g29 is expected to be folded: %v", nodeIDs(now.Groups))
	}
	if c := changeOf(d.Nodes, "g:g29"); c != nil {
		t.Errorf("a node that the newer flow folds is not gone: %+v", c)
	}
	for _, c := range d.Links {
		if c.Target == "g:g39" || c.Target == "g:g29" {
			t.Errorf("a couple under a folded node: %+v", c)
		}
	}
}

func TestCapKeepsTheTotals(t *testing.T) {
	d := FlowDiff{Nodes: make([]FlowChange, 250), New: 250}
	d.Cap(200)
	if len(d.Nodes) != 200 || !d.Truncated || d.New != 250 {
		t.Errorf("%d nodes, truncated %v, new %d", len(d.Nodes), d.Truncated, d.New)
	}
	e := FlowDiff{Nodes: make([]FlowChange, 200), Links: make([]FlowChange, 3)}
	e.Cap(200)
	if e.Truncated {
		t.Error("200 is within the bound")
	}
}

// The filter is not part of the comparison: a group that was in trouble and is no more is not gone (it is only no longer drawn by the
// filter), while a group in trouble that really disappeared is.
func TestCompareFlowsTheFilterAppliesToWhatIsShownOnly(t *testing.T) {
	fam := model.NewFamilies(config.Families{})
	q := FlowQuery{Level: LevelTopics}
	troubled := q
	troubled.Trouble = true
	old, now := flowInput(), flowInput()
	// agg-clicks has recovered; analytics has disappeared.
	now.Lags[0] = GroupLag{Group: "agg-clicks", Topic: "clicks.web.raw", Lag: 3, Rate: 30}
	now.Lags = slices.Delete(now.Lags, 1, 2)
	now.Topology.Groups = slices.DeleteFunc(now.Topology.Groups, func(g source.Group) bool { return g.Name == "analytics" })

	// Compared after the filter, the recovered group looks gone: the mistake.
	naive := CompareFlows(BuildFlow(old, fam, troubled), BuildFlow(now, fam, troubled))
	if c := changeOf(naive.Nodes, "g:agg-clicks"); c == nil || c.Change != ChangeGone {
		t.Fatalf("the premise: %+v", c)
	}

	d := CompareFlows(BuildFlow(old, fam, q), BuildFlow(now, fam, q))
	d.Within(BuildFlow(old, fam, troubled), BuildFlow(now, fam, troubled))
	if c := changeOf(d.Nodes, "g:agg-clicks"); c != nil && c.Change == ChangeGone {
		t.Errorf("a group that recovered is not gone: %+v", c)
	}
	if c := changeOf(d.Nodes, "g:analytics"); c == nil || c.Change != ChangeGone {
		t.Errorf("a group in trouble that disappeared is gone: %+v", d.Nodes)
	}
	if c := changeOf(d.Links, "t:orders.eu.events>g:analytics"); c == nil || c.Change != ChangeGone {
		t.Errorf("and so is its couple: %+v", d.Links)
	}
	// What the filter does not show is not counted: billing is fine on both sides and has no part in the totals.
	for _, c := range append(slices.Clone(d.Nodes), d.Links...) {
		if c.ID == "g:billing" || c.Target == "g:billing" {
			t.Errorf("a change outside the filter: %+v", c)
		}
	}
	if d.Gone != len(d.Nodes)+len(d.Links)-d.New-d.Rate-d.FromZero {
		t.Errorf("the totals are counted again: %+v", d)
	}
}

// A cut keeps the greatest gaps of every kind mixed, and at least a few of each kind: a thousand new topics do not hide the couples
// that stopped.
func TestCapKeepsTheGreatestGapsAndAFewOfEachKind(t *testing.T) {
	var list []FlowChange
	for i := 0; i < 250; i++ {
		list = append(list, FlowChange{ID: fmt.Sprintf("t:new-%03d", i), Change: ChangeNew, After: float64(1000 + i)})
	}
	list = append(list, FlowChange{ID: "t:big-drop", Change: ChangeRate, Before: 500, After: 100}) // greater than no new one
	for i := 0; i < 8; i++ {
		list = append(list, FlowChange{ID: fmt.Sprintf("t:small-%d", i), Change: ChangeRate, Before: 10, After: 5})
	}
	list = append(list, FlowChange{ID: "t:gone", Change: ChangeGone, Before: 2})
	sortChanges(list)
	d := FlowDiff{Nodes: list, New: 250, Rate: 9, Gone: 1}
	d.Cap(200)
	if len(d.Nodes) != 200 || !d.Truncated || d.New != 250 || d.Rate != 9 || d.Gone != 1 {
		t.Fatalf("%d nodes, truncated %v, totals %+v", len(d.Nodes), d.Truncated, d)
	}
	kinds := map[string]int{}
	for _, c := range d.Nodes {
		kinds[c.Change]++
	}
	if kinds[ChangeRate] < capMinPerChange || kinds[ChangeGone] != 1 {
		t.Errorf("a few of each kind: %v", kinds)
	}
	if changeOf(d.Nodes, "t:new-249") == nil || changeOf(d.Nodes, "t:new-000") != nil {
		t.Error("the greatest gaps are kept, the smallest of a crowd go")
	}
	// The order of the list is the one of sortChanges: the new first.
	if d.Nodes[0].Change != ChangeNew || d.Nodes[len(d.Nodes)-1].Change != ChangeRate {
		t.Errorf("order: %s ... %s", d.Nodes[0].Change, d.Nodes[len(d.Nodes)-1].Change)
	}
}
