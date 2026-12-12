package clusters

import "testing"

// The page of a group names the brokers that lead what it reads, most partitions first, and judges no static member
// where none exists.
func TestGroupDetailNamesItsBrokers(t *testing.T) {
	r := rigWith(t, streamYAML)
	r.run(6)
	var one struct {
		Brokers      []groupBroker `json:"brokers"`
		StaticGone   []any         `json:"static_gone"`
		StaticReason string        `json:"static_reason"`
	}
	if s := r.get("/api/v1/clusters/demo/groups/billing", &one); s != 200 {
		t.Fatal(s)
	}
	if len(one.Brokers) == 0 {
		t.Fatal("no broker")
	}
	sum := 0
	for i, b := range one.Brokers {
		sum += b.Partitions
		if i > 0 && b.Partitions > one.Brokers[i-1].Partitions {
			t.Errorf("not by partitions: %+v", one.Brokers)
		}
	}
	if sum == 0 || len(one.StaticGone) != 0 || one.StaticReason != "" {
		t.Errorf("%+v", one)
	}
}
