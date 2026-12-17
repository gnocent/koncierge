package assistant

import (
	"encoding/json"
	"slices"
	"testing"
)

// problemKinds lists the problem kinds of an answer of cluster_status.
func problemKinds(out map[string]any) []string {
	var kinds []string
	for _, p := range out["problems"].([]any) {
		kinds = append(kinds, p.(map[string]any)["kind"].(string))
	}
	return kinds
}

// A rack keeps the problem of its broker, and counts the problems of the others apart.
func TestClusterStatusOfARackKeepsItsProblems(t *testing.T) {
	b, s := lostBench(t)
	b.collect(4)
	var m apiTopology
	b.apiGet("/clusters/prod/map", &m)
	if len(m.Racks) < 2 {
		t.Fatalf("the scenario has changed: %d racks", len(m.Racks))
	}
	// One broker lost in the first rack, one in the second.
	var ids [2]int32
	for i := range ids {
		ids[i] = m.Racks[i].Machines[0].Brokers[0].ID
		s.BrokerDown(ids[i])
	}
	b.collect(6)
	all := b.run("cluster_status", `{"cluster":"prod"}`)
	if _, has := all["scope"]; has || slices.Index(problemKinds(all), "broker_lost") < 0 {
		t.Fatalf("without a filter: %v", all)
	}
	one := b.run("cluster_status", `{"cluster":"prod","rack":"`+m.Racks[0].Name+`"}`)
	if one["scope"] != "rack "+m.Racks[0].Name {
		t.Fatalf("scope: %v", one["scope"])
	}
	kept, total := len(one["problems"].([]any)), int(one["problems_total"].(float64))
	if kept == 0 || kept != total || int(one["others"].(float64)) == 0 || kept+int(one["others"].(float64)) != int(all["problems_total"].(float64)) {
		t.Errorf("kept %d, total %d, others %v, all %v", kept, total, one["others"], all["problems_total"])
	}
	// The machine, and what is refused.
	two := b.run("cluster_status", `{"cluster":"prod","machine":"`+m.Racks[1].Machines[0].Name+`"}`)
	if two["scope"] != "machine "+m.Racks[1].Machines[0].Name || len(two["problems"].([]any)) == 0 {
		t.Errorf("machine: %v", two)
	}
	if _, err := b.try("cluster_status", `{"cluster":"prod","rack":"nowhere"}`); err == nil {
		t.Error("an unknown rack must be refused")
	}
	if _, err := b.try("cluster_status", `{"cluster":"prod","rack":"a","machine":"b"}`); err == nil {
		t.Error("a rack and a machine together must be refused")
	}
}

// With no rack and no machine the answer is what it was: the keys of the filter are not there.
func TestClusterStatusWithoutPlaceIsUnchanged(t *testing.T) {
	b, s := lostBench(t)
	b.collect(4)
	s.BrokerDown(1)
	b.collect(6)
	out := b.run("cluster_status", `{"cluster":"prod"}`)
	raw, _ := json.Marshal(out)
	var back map[string]any
	_ = json.Unmarshal(raw, &back)
	for _, k := range []string{"scope", "others"} {
		if _, has := back[k]; has {
			t.Errorf("%s must not be in the answer without a filter", k)
		}
	}
	if int(out["problems_total"].(float64)) != len(out["problems"].([]any)) {
		t.Errorf("problems_total %v, problems %d", out["problems_total"], len(out["problems"].([]any)))
	}
}
