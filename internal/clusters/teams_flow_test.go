package clusters

import (
	"fmt"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/model"
)

func flowTeams() *model.Teams {
	return model.NewTeams([]config.Team{
		{Name: "sales", Topics: []string{`^s-`}, Groups: []string{`^sg-`}},
		{Name: "pay", Topics: []string{`^p-`}, Groups: []string{`^pg-`}},
	})
}

func TestTeamsFlowOfAdjacentTeams(t *testing.T) {
	topics := []string{"s-a", "s-b", "s-c", "s-d", "s-e", "s-f", "s-g", "p-x", "free"}
	rates := map[string]float64{"s-a": 1, "s-b": 7, "s-c": 3, "s-d": 5, "s-e": 4, "s-f": 2, "s-g": 6, "p-x": 10, "free": 0.5}
	lags := []diag.GroupLag{
		{Group: "sg-1", Topic: "s-b", Rate: 7},
		{Group: "sg-1", Topic: "s-a", Rate: 1},
		{Group: "pg-1", Topic: "s-b", Rate: 2},  // another team reads sales
		{Group: "loose", Topic: "s-b", Rate: 1}, // no team
		{Group: "sg-2", Topic: "s-f", Rate: 2},  // a topic beyond the drawn ones: counted in the rate, not drawn
		{Group: "sg-3", Topic: "s-b", RateUnknown: true, Rate: 9},
		{Group: "sg-4", Topic: "p-x", Rate: 10}, // sales reads the topic of pay
	}
	flow := teamsFlow(flowTeams(), topics, lags, rates, nil)
	if len(flow) != 3 || flow[0].Name != "sales" || flow[1].Name != "pay" || flow[2].Name != "" {
		t.Fatalf("teams in the order of the configuration, then none: %+v", flow)
	}
	sales := flow[0]
	if sales.Written != 28 {
		t.Errorf("written by sales: %v", sales.Written)
	}
	var drawn []string
	for _, tp := range sales.Topics {
		drawn = append(drawn, tp.Name)
	}
	if fmt.Sprint(drawn) != "[s-b s-g s-d s-e s-c]" || sales.MoreTopics != 2 {
		t.Errorf("the 5 most written topics and the others: %v, %d more", drawn, sales.MoreTopics)
	}
	if len(sales.Groups) != 5 || sales.MoreGroups != 0 {
		t.Fatalf("groups of sales: %+v", sales.Groups)
	}
	by := map[string]flowGroup{}
	for _, g := range sales.Groups {
		by[g.Name] = g
	}
	if g := by["sg-1"]; g.Other || g.Rate != 8 || len(g.Reads) != 1 || g.Reads[0] != (flowRead{Topic: "s-b", Rate: 7}) {
		t.Errorf("a group of the team: %+v", g)
	}
	if g := by["pg-1"]; !g.Other || g.Team != "pay" {
		t.Errorf("a group of another team is marked: %+v", g)
	}
	if g := by["loose"]; !g.Other || g.Team != "" {
		t.Errorf("a group of no team is marked: %+v", g)
	}
	if g := by["sg-2"]; g.Rate != 2 || len(g.Reads) != 0 {
		t.Errorf("a read beyond the drawn topics counts and is not drawn: %+v", g)
	}
	if g := by["sg-3"]; g.Rate != 0 {
		t.Errorf("an unknown rate is not a rate: %+v", g)
	}
	if flow[1].Written != 10 || len(flow[1].Groups) != 1 || !flow[1].Groups[0].Other || flow[1].Groups[0].Team != "sales" {
		t.Errorf("pay: %+v", flow[1])
	}
	if flow[2].Written != 0.5 || len(flow[2].Topics) != 1 || len(flow[2].Groups) != 0 {
		t.Errorf("no team: %+v", flow[2])
	}
}

func TestTeamsFlowCapsTheGroupsAndNeedsTheRates(t *testing.T) {
	var lags []diag.GroupLag
	for i := range 8 {
		lags = append(lags, diag.GroupLag{Group: fmt.Sprintf("sg-%d", i), Topic: "s-a", Rate: float64(i)})
	}
	flow := teamsFlow(flowTeams(), []string{"s-a"}, lags, map[string]float64{"s-a": 1}, nil)
	if g := flow[0].Groups; len(g) != 5 || g[0].Name != "sg-7" || flow[0].MoreGroups != 3 {
		t.Errorf("the 5 most read and the others: %+v, %d more", g, flow[0].MoreGroups)
	}
	if teamsFlow(flowTeams(), []string{"s-a"}, lags, nil, nil) != nil {
		t.Error("without the written rates there is no flow")
	}
}

func TestTeamsFlowSaysWhatItDoesNotKnow(t *testing.T) {
	lags := []diag.GroupLag{{Group: "sg-1", Topic: "s-a", RateUnknown: true}, {Group: "pg-1", Topic: "p-x", Rate: 1}}
	flow := teamsFlow(flowTeams(), []string{"s-a", "p-x"}, lags, map[string]float64{"s-a": 0, "p-x": 2}, map[string]bool{"s-a": true})
	sales, pay, none := flow[0], flow[1], flow[2]
	if !sales.WrittenUnknown || !sales.Topics[0].RateUnknown || !sales.Groups[0].RateUnknown || !sales.Groups[0].Reads[0].RateUnknown {
		t.Errorf("nothing of sales is measured: %+v", sales)
	}
	if pay.WrittenUnknown || pay.Topics[0].RateUnknown || pay.Groups[0].RateUnknown || pay.Groups[0].Reads[0].RateUnknown || none.WrittenUnknown {
		t.Errorf("measured, or nothing to write: %+v %+v", pay, none)
	}
}
