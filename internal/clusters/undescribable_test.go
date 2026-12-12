package clusters

import (
	"testing"

	"koncierge/internal/sim"
)

// A topic that lost Describe answers undescribable, with no partition, where the others do not say it.
func TestTopicDetailTellsAnUndescribableTopic(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: topics32\n")
	r.run(2)
	var out struct {
		Undescribable bool `json:"undescribable"`
		Summary       struct {
			Name string `json:"name"`
			Err  string `json:"err"`
		} `json:"summary"`
		Partitions []any `json:"partitions"`
	}
	if st := r.get("/api/v1/clusters/demo/topics/"+sim.Topics32Undescribable, &out); st != 200 {
		t.Fatalf("status %d", st)
	}
	if !out.Undescribable || out.Summary.Name != sim.Topics32Undescribable || out.Summary.Err != "undescribable" || len(out.Partitions) != 0 {
		t.Errorf("answer: %+v", out)
	}
	var other struct {
		Undescribable bool  `json:"undescribable"`
		Partitions    []any `json:"partitions"`
	}
	if st := r.get("/api/v1/clusters/demo/topics/archive-2023", &other); st != 200 || other.Undescribable || len(other.Partitions) == 0 {
		t.Errorf("another: %d %+v", st, other)
	}
}
