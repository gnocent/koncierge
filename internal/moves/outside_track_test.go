package moves

import (
	"testing"
	"time"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

func outsideReading(got int64) ([]store.MoveItem, []source.ReplicaSize) {
	return []store.MoveItem{{Topic: "t", Partition: 0, Before: []int32{1}, After: []int32{3}, Bytes: 1000, State: store.ItemMoving}},
		[]source.ReplicaSize{{Topic: "t", Partition: 0, Broker: 3, Size: got}}
}

// The speed is that of the stretch of readings (Estimate), never nil for unknown, and the same end for the receiver and for all.
func TestOutsideTrackJudgesLikeAJob(t *testing.T) {
	var tr OutsideTrack
	rs := []Receiver{{Broker: 3, Moving: 1, TotalBytes: 1000, CopiedBytes: 600}}
	for i, got := range []int64{100, 350, 600} {
		it, sz := outsideReading(got)
		tr.Note(int64(i)*10_000, it, it, sz, nil)
		tr.Note(int64(i)*10_000, it, it, sz, nil) // same date: kept once
		if i < 2 {
			if eta := tr.Judge(rs, 0, time.UnixMilli(20_000)); eta.State != ETAMeasuring {
				t.Fatalf("reading %d: %+v", i, eta)
			}
		}
	}
	eta := tr.Judge(rs, 0, time.UnixMilli(20_000))
	if eta.State != ETARunning || eta.Rate != 25 || eta.EndMs != 36_000 || rs[0].EndMs != 36_000 || rs[0].Rate != 25 {
		t.Fatalf("%+v %+v", eta, rs[0])
	}
	// A partition that arrived is counted as copied: the speed does not fall when it leaves the moves.
	tr.Note(30_000, nil, nil, nil, nil)
	if n := len(tr.rows); n != 4 || tr.rows[3].total != 1000 {
		t.Fatalf("%+v", tr.rows)
	}
}

// A receiver that is not read at a reading leaves the partitions that are sure, not those that move: what it brings is counted once, when
// it arrives, and the total neither goes over the truth nor goes back.
func TestOutsideTrackCountsAMissedReceiverOnce(t *testing.T) {
	var tr OutsideTrack
	moving := []store.MoveItem{
		{Topic: "t", Partition: 0, Before: []int32{1}, After: []int32{3}, Bytes: 1000, State: store.ItemMoving},
		{Topic: "t", Partition: 1, Before: []int32{1}, After: []int32{4}, Bytes: 1000, State: store.ItemMoving},
	}
	var prev int64
	for i := range 10 {
		got := int64(i+1) * 50
		sizes := []source.ReplicaSize{{Topic: "t", Partition: 0, Broker: 3, Size: got}, {Topic: "t", Partition: 1, Broker: 4, Size: got}}
		sure := moving
		if i%3 == 1 { // the directories of broker 4 are not read
			sure, sizes = moving[:1], sizes[:1]
		}
		tr.Note(int64(i)*10_000, moving, sure, sizes, nil)
		total := tr.rows[len(tr.rows)-1].total
		if truth := 2 * got; total > truth || total < prev {
			t.Fatalf("reading %d: total %d, truth %d, before %d", i, total, truth, prev)
		}
		prev = total
	}
	if prev != 1000 {
		t.Errorf("total %d, want 1000", prev)
	}
}

// The former replicas of a partition are not read at the last reading before it arrives: what it had copied is not lost with its size.
func TestOutsideTrackKeepsTheLastKnownSize(t *testing.T) {
	var tr OutsideTrack
	moving := func(bytes int64) []store.MoveItem {
		return []store.MoveItem{
			{Topic: "t", Partition: 0, Before: []int32{1}, After: []int32{3}, Bytes: bytes, State: store.ItemMoving},
			{Topic: "t", Partition: 1, Before: []int32{2}, After: []int32{4}, Bytes: 1000, State: store.ItemMoving},
		}
	}
	sizes := func(p0, p1 int64) []source.ReplicaSize {
		return []source.ReplicaSize{{Topic: "t", Partition: 0, Broker: 3, Size: p0}, {Topic: "t", Partition: 1, Broker: 4, Size: p1}}
	}
	tr.Note(0, moving(1000), moving(1000), sizes(980, 100), nil)
	unsized := moving(0)
	tr.Note(10_000, unsized, unsized[1:], sizes(980, 105)[1:], nil)
	tr.Note(20_000, unsized[1:], unsized[1:], sizes(980, 110)[1:], nil)
	if total := tr.rows[2].total; total != 1110 {
		t.Errorf("total %d, want 1110", total)
	}
}
