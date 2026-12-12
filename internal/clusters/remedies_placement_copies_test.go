package clusters

import (
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// A topic whose partitions hold one and three copies has one: the gesture starts from the smallest count.
func TestMoreCopiesStartsFromTheSmallestCountOfThePartitions(t *testing.T) {
	topo := &source.Topology{
		Brokers: []source.Broker{{ID: 1}, {ID: 2}, {ID: 3}},
		Topics:  []source.Topic{{Name: "x-changelog", Partitions: []source.Partition{{ID: 0, Replicas: []int32{1, 2, 3}}, {ID: 1, Replicas: []int32{1}}}}},
	}
	rc := &remedyCtx{in: diag.Input{Topology: topo}}
	p, ok := moreCopies(rc, FleetIssue{}, diag.Item{Name: "x-changelog"})
	if !ok || p.Params["from"] != 1 || p.Params["to"] != 3 {
		t.Fatalf("%+v %v", p, ok)
	}
}
