package diag

import (
	"fmt"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/model"
	"koncierge/internal/source"
)

func TestFlowTroubleKeepsTheReadersInTrouble(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	fl := BuildFlow(flowInput(), f, FlowQuery{Level: LevelTopics, Trouble: true})
	// analytics (stopped) and agg-clicks (growing) stay, with their topics; billing (up to date) and audit-log (unread) go.
	if got := nodeIDs(fl.Groups); fmt.Sprint(got) != "[g:agg-clicks g:analytics]" && fmt.Sprint(got) != "[g:analytics g:agg-clicks]" {
		t.Fatalf("groups: %v", got)
	}
	if node(fl.Topics, "t:orders.eu.events") == nil || node(fl.Topics, "t:clicks.web.raw") == nil {
		t.Errorf("topics: %v", nodeIDs(fl.Topics))
	}
	if node(fl.Topics, "t:orders.eu.refunds") != nil || node(fl.Topics, "t:audit-log") != nil {
		t.Errorf("a topic whose readers are fine is drawn: %v", nodeIDs(fl.Topics))
	}
	if fl.TopicsTotal != 2 || fl.GroupsTotal != 2 {
		t.Errorf("totals of the filtered scope: topics %d, groups %d", fl.TopicsTotal, fl.GroupsTotal)
	}
	if len(fl.Producers) != 2 {
		t.Errorf("producers: %v", nodeIDs(fl.Producers))
	}
	// billing reads orders.eu.events too, but its pair is fine: only analytics is on the topic.
	if n := node(fl.Topics, "t:orders.eu.events"); n.Readers != 1 || n.Trouble != 1 {
		t.Errorf("orders.eu.events: %+v", n)
	}
}

func TestFlowTroubleWarnsToo(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	in := flowInput()
	// 100 s behind: the warning state.
	in.Lags[2] = GroupLag{Group: "billing", Topic: "orders.eu.events", Lag: 1000, Rate: 10}
	fl := BuildFlow(in, f, FlowQuery{Level: LevelTopics, Trouble: true})
	if node(fl.Groups, "g:billing") == nil {
		t.Errorf("a group in warning is kept: %v", nodeIDs(fl.Groups))
	}
}

func TestFlowTroubleLeavesAnAbandonedGroupOut(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	in := flowInput()
	in.Lags[1].Abandoned = true
	fl := BuildFlow(in, f, FlowQuery{Level: LevelTopics, Trouble: true})
	if node(fl.Groups, "g:analytics") != nil {
		t.Errorf("an abandoned group entered: %v", nodeIDs(fl.Groups))
	}
}

func TestFlowTroubleCombinesWithTheSearchAndTheZooms(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	in := flowInput()
	fl := BuildFlow(in, f, FlowQuery{Level: LevelTopics, Trouble: true, Search: "clicks"})
	if got := nodeIDs(fl.Groups); len(got) != 1 || got[0] != "g:agg-clicks" || len(fl.Topics) != 1 {
		t.Errorf("search: groups %v topics %v", got, nodeIDs(fl.Topics))
	}
	// Zoomed on the family: the topics and groups of the family, in trouble.
	fam := BuildFlow(in, f, FlowQuery{Family: "orders.eu", Trouble: true})
	if len(fam.Topics) != 1 || len(fam.Groups) != 1 || fam.Groups[0].ID != "g:analytics" {
		t.Errorf("family: topics %v groups %v", nodeIDs(fam.Topics), nodeIDs(fam.Groups))
	}
	// Zoomed on a group fine: nothing.
	g := BuildFlow(in, f, FlowQuery{Group: "billing", Trouble: true})
	if len(g.Topics) != 0 || len(g.Groups) != 0 || g.TopicsTotal != 0 {
		t.Errorf("a group fine: %v %v", nodeIDs(g.Topics), nodeIDs(g.Groups))
	}
	// Without Trouble nothing changes.
	if all := BuildFlow(in, f, FlowQuery{Level: LevelTopics}); len(all.Topics) != 4 {
		t.Errorf("without the filter: %v", nodeIDs(all.Topics))
	}
}

// At 40 groups the fold keeps the red ones; the filter comes first, so the totals are those of the filtered scope.
func TestFlowTroubleBeforeTheFold(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	topo := &source.Topology{}
	in := Input{Topology: topo, Rates: map[string]float64{}}
	for i := 0; i < 40; i++ {
		tn, gn := fmt.Sprintf("t%02d", i), fmt.Sprintf("g%02d", i)
		topo.Topics = append(topo.Topics, source.Topic{Name: tn, Partitions: make([]source.Partition, 1)})
		topo.Groups = append(topo.Groups, source.Group{Name: gn, State: "Stable", Members: []source.Member{{ID: "m"}}})
		lag := GroupLag{Group: gn, Topic: tn, Lag: 1, Rate: 10}
		if i >= 36 {
			lag = GroupLag{Group: gn, Topic: tn, Lag: 100000, Rate: 10}
		}
		in.Lags = append(in.Lags, lag)
		in.Rates[tn] = 10
	}
	fl := BuildFlow(in, f, FlowQuery{Level: LevelTopics, Trouble: true})
	if fl.GroupsTotal != 4 || fl.TopicsTotal != 4 || len(fl.Groups) != 4 || len(fl.Topics) != 4 {
		t.Errorf("groups %d/%d topics %d/%d", len(fl.Groups), fl.GroupsTotal, len(fl.Topics), fl.TopicsTotal)
	}
}
