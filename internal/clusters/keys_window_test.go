package clusters

import "testing"

// Within the budget every partition is read whole; a partition with nothing in the window is not read.
func TestKeysWindowWholeWithinTheBudget(t *testing.T) {
	reads, unread := keyBudgets([]keyRange{{2, 10, 30}, {0, 0, 100}, {1, 5, 5}})
	if len(unread) != 0 || len(reads) != 2 || reads[0] != (keyRead{0, 0, 100, 100}) || reads[1] != (keyRead{2, 10, 20, 20}) {
		t.Errorf("%+v %v", reads, unread)
	}
}

// Past the budget each partition reads the same proportion of its offsets, from the start of the window.
func TestKeysWindowSameProportionEverywhere(t *testing.T) {
	reads, _ := keyBudgets([]keyRange{{0, 0, 300_000}, {1, 1000, 101_000}, {2, 0, 100_000}})
	// 500 000 offsets for 50 000 messages: a tenth of each.
	want := map[int32]int{0: 30_000, 1: 10_000, 2: 10_000}
	sum := 0
	for _, r := range reads {
		if r.Limit != want[r.Partition] {
			t.Errorf("p%d reads %d, wants %d", r.Partition, r.Limit, want[r.Partition])
		}
		sum += r.Limit
	}
	if sum > keysMessages || reads[1].From != 1000 {
		t.Errorf("sum %d, %+v", sum, reads)
	}
	// A thin partition still gets one message to speak for it.
	thin, _ := keyBudgets([]keyRange{{0, 0, 10_000_000}, {1, 0, 3}})
	if thin[1].Limit != 1 {
		t.Errorf("thin: %+v", thin)
	}
}

// Past 1 000 partitions the first are read and the rest are said unread.
func TestKeysWindowMoreThanAThousandPartitions(t *testing.T) {
	var rs []keyRange
	for p := int32(1_199); p >= 0; p-- {
		rs = append(rs, keyRange{p, 0, 10})
	}
	reads, unread := keyBudgets(rs)
	if len(reads) != keysPartitions || len(unread) != 200 || unread[0] != 1000 || reads[999].Partition != 999 {
		t.Errorf("%d read, %d unread", len(reads), len(unread))
	}
}
