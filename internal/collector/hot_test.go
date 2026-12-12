package collector

import (
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// hotSample: a group that has a commit and an end on each partition of "orders", as the sample holds them.
func hotSample(ends, commits []int64) *source.OffsetsSample {
	s := &source.OffsetsSample{End: map[string]map[int32]int64{"orders": {}}, Commits: map[string]map[string]map[int32]int64{"app": {"orders": {}}}}
	for p := range ends {
		s.End["orders"][int32(p)] = ends[p]
	}
	for p := range commits {
		s.Commits["app"]["orders"][int32(p)] = commits[p]
	}
	return s
}

// The partition that holds the most of the lag is found among all those whose lag is known, a partition up
// to date counting, from the commits and the ends of the sample.
func TestHotPartitionOfAGroup(t *testing.T) {
	// 12 partitions: partition 7 is 38,200 behind, the others 150 each.
	ends, commits := make([]int64, 12), make([]int64, 12)
	for p := range ends {
		ends[p], commits[p] = 100000, 99850
	}
	ends[7], commits[7] = 100000, 61800
	h := hotOf("app", hotSample(ends, commits))
	if h != (diag.Hot{Topic: "orders", Partition: 7, Lag: 38200, Total: 38200 + 11*150, Counted: 12}) {
		t.Fatalf("%+v", h)
	}
	if !h.Applies() {
		t.Errorf("one partition holds %d of %d: %+v", h.Lag, h.Total, h)
	}

	// A partition whose end or commit is unknown has no lag to count; one past its end counts for 0.
	s := hotSample([]int64{100, 100, 100, 100}, []int64{10, 100, 150})
	delete(s.End["orders"], 1)
	h = hotOf("app", s)
	if h.Counted != 2 || h.Total != 90 || h.Lag != 90 || h.Partition != 0 {
		t.Errorf("unknown ends and commits: %+v", h)
	}

	// Equal lags: the first partition, whatever the order the maps are read in.
	for i := 0; i < 20; i++ {
		if h := hotOf("app", hotSample([]int64{50, 50, 50}, []int64{40, 40, 40})); h.Partition != 0 {
			t.Fatalf("a tie goes to partition %d", h.Partition)
		}
	}
	if h := hotOf("nobody", hotSample([]int64{50}, []int64{40})); h != (diag.Hot{}) {
		t.Errorf("a group with no commit: %+v", h)
	}
}
