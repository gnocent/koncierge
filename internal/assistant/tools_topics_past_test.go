package assistant

import "testing"

// With placement_history, topic_detail gives the leaders and the in-sync replicas of the partitions that changed over the day.
func TestPlacementHistoryOfATopic(t *testing.T) {
	b, s := lostBench(t)
	b.collect(4)
	s.BrokerDown(1)
	b.collect(6)
	var list struct {
		Items []struct {
			Name  string `json:"name"`
			Under int    `json:"under_replicated"`
		} `json:"items"`
	}
	b.apiGet("/clusters/prod/topics?limit=200", &list)
	name := ""
	for _, tp := range list.Items {
		if tp.Under > 0 {
			name = tp.Name
			break
		}
	}
	if name == "" {
		t.Fatalf("the scenario has changed: %+v", list.Items)
	}
	d := b.run("topic_detail", `{"topic":"`+name+`","placement_history":true}`)
	h, _ := d["placement_history"].(map[string]any)
	parts, _ := h["partitions"].([]any)
	if len(parts) == 0 || h["partitions_concerned"].(float64) < float64(len(parts)) || h["from"] == "" || h["may_be_incomplete"] != false {
		t.Fatalf("placement_history: %v", h)
	}
	states := parts[0].(map[string]any)["states"].([]any)
	last := states[len(states)-1].(map[string]any)
	if len(states) < 2 || last["from"] == "" || last["isr"] == nil || last["replicas"] == nil {
		t.Errorf("states: %v", states)
	}
	if p := b.run("topic_detail", `{"topic":"`+name+`"}`); p["placement_history"] != nil {
		t.Errorf("without the option: %v", p["placement_history"])
	}
}
