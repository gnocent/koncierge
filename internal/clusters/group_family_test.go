package clusters

import "testing"

// The sheet of a consumer group names the family of each topic it reads.
func TestGroupDetailNamesTheFamilyOfEachTopic(t *testing.T) {
	r := allRig(t)
	var out struct {
		Topics []topicPositions `json:"topics"`
	}
	if status := r.get("/api/v1/clusters/demo/groups/several", &out); status != 200 || len(out.Topics) != 3 {
		t.Fatalf("status %d, %+v", status, out)
	}
	want := map[string]string{"orders.eu.a": "orders.eu", "orders.eu.b": "orders.eu", "billing.x.c": "billing.x"}
	for _, topic := range out.Topics {
		if topic.Family != want[topic.Topic] {
			t.Errorf("%s: family %q", topic.Topic, topic.Family)
		}
	}
}
