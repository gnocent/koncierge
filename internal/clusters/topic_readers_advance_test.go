package clusters

import "testing"

// A reader of a topic says when its own position last moved, as the stream of __consumer_offsets saw it.
func TestTopicReadersLastAdvance(t *testing.T) {
	type got struct {
		Items []struct {
			Group   string `json:"group"`
			Advance *int64 `json:"last_advance"`
		} `json:"items"`
	}
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: manual\n    collect: {consumer_offsets: true}\n")
	r.run(50)
	var page struct {
		Positions []positionOut `json:"positions"`
	}
	r.get("/api/v1/clusters/demo/groups/fraud-feed", &page)
	topic := page.Positions[0].Topic
	var out got
	r.get("/api/v1/clusters/demo/topics/"+topic+"/groups?positions=1", &out)
	found := false
	for _, it := range out.Items {
		if it.Group == "fraud-feed" {
			found = it.Advance != nil && *it.Advance > 0
		}
	}
	if !found {
		t.Errorf("fraud-feed on %s has no last advance: %+v", topic, out.Items)
	}
}
