package clusters

import (
	"testing"

	"koncierge/internal/placement"
)

// The partitions a plan cannot place are grouped by reason, counted in full and named in part.
func TestRefusalsAreGroupedByReasonAndNamedInPart(t *testing.T) {
	var list []placement.Refusal
	for p := int32(0); p < shownRefused+5; p++ {
		list = append(list, placement.Refusal{Topic: "a", Partition: p, Reason: "no_room"})
	}
	list = append(list, placement.Refusal{Topic: "b", Partition: 0, Reason: "rack"})
	got := groupRefused(list)
	if len(got) != 2 || got[0].Reason != "no_room" || got[1].Reason != "rack" {
		t.Fatalf("groups: %+v", got)
	}
	if got[0].N != shownRefused+5 || len(got[0].Partitions) != shownRefused {
		t.Errorf("first: n=%d named=%d", got[0].N, len(got[0].Partitions))
	}
	if got[1].N != 1 || got[1].Partitions[0] != (refusedPartition{"b", 0}) {
		t.Errorf("second: %+v", got[1])
	}
	if groupRefused(nil) != nil {
		t.Error("nothing refused must give nothing")
	}
}

// The export of the preview writes every partition refused (a few thousand): the group names them all, not twenty.
func TestRefusalsNameEveryPartitionUpToTheExportBound(t *testing.T) {
	var list []placement.Refusal
	for p := int32(0); p < 300; p++ {
		list = append(list, placement.Refusal{Topic: "a", Partition: p, Reason: "no_room"})
	}
	if got := groupRefused(list); got[0].N != 300 || len(got[0].Partitions) != 300 {
		t.Errorf("n=%d named=%d", got[0].N, len(got[0].Partitions))
	}
}
