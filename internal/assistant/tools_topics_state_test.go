package assistant

import (
	"context"
	"encoding/json"
	"testing"
)

// list_topics, topic_detail and topics_partitioning say the state of the topics and the causes, as the API does.
func TestTopicToolsSayTheState(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	b.collect(160)

	all := b.run("list_topics", `{"sort":"age","limit":50}`)
	states, _ := all["states"].(map[string]any)
	cause, _ := all["cause"].(map[string]any)
	if states["late"] != float64(1) || all["late"] != float64(1) || cause["group"] != "clickstream-agg" || all["at_risk"] == nil {
		t.Errorf("states %v, late %v, at_risk %v, cause %v", states, all["late"], all["at_risk"], cause)
	}
	first := all["topics"].([]any)[0].(map[string]any)
	reader, _ := first["reader"].(map[string]any)
	if first["name"] != "clickstream" || first["state"] != "late" || reader["group"] != "clickstream-agg" || first["erased_in_ms"] == nil {
		t.Errorf("oldest unread: %v", first)
	}
	late := b.run("list_topics", `{"state":"late"}`)
	if late["matched"] != float64(1) || late["topics_in_cluster"] != nil {
		t.Errorf("state late: matched %v, topics_in_cluster %v", late["matched"], late["topics_in_cluster"])
	}
	if big := b.run("list_topics", `{"min_size_bytes":1}`); big["states"] != nil {
		t.Errorf("a filter of the tool has no counts: %v", big["states"])
	}
	if _, err := b.cat.Run(context.Background(), b.env(operator), "list_topics", json.RawMessage(`{"state":"nope"}`)); err == nil {
		t.Error("state nope is accepted")
	}
	if d := b.run("topic_detail", `{"topic":"clickstream"}`); d["state"] != "late" {
		t.Errorf("topic_detail: %v", d["state"])
	}

	s := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: split31\n")
	s.collect(160)
	p := s.run("topics_partitioning", `{"limit":1}`)
	under, _ := p["under_partitioned"].(map[string]any)
	c, _ := under["cause"].(map[string]any)
	if under["total"].(float64) < 2 || len(under["rows"].([]any)) != 1 || c["kind"] == nil {
		t.Errorf("under_partitioned: %v", under)
	}
}
