package diag

import (
	"testing"

	"koncierge/internal/source"
)

func ledOffsets(at int64, starts map[int32]int64) *source.OffsetsSample {
	return &source.OffsetsSample{At: at, Start: map[string]map[int32]int64{"t": starts}}
}

func TestDeletedRateOfThePartitionsLed(t *testing.T) {
	tp := bgTopo() // partition 0 led by 1, 1 by 2, 2 without leader
	r := DeletedRate(tp, 1, ledOffsets(0, map[int32]int64{0: 100, 1: 0, 2: 0}), ledOffsets(10_000, map[int32]int64{0: 150, 1: 900, 2: 40}))
	if r == nil || *r != 5 {
		t.Fatalf("rate = %v", r)
	}
	// A start that goes back is ignored (a topic recreated), without erasing the rate of the others.
	r = DeletedRate(tp, 2, ledOffsets(0, map[int32]int64{1: 50}), ledOffsets(10_000, map[int32]int64{1: 10}))
	if r == nil || *r != 0 {
		t.Fatalf("start going back: %v", r)
	}
}

func TestDeletedRateAbsent(t *testing.T) {
	tp := bgTopo()
	if DeletedRate(tp, 1, nil, ledOffsets(5, map[int32]int64{0: 1})) != nil {
		t.Fatal("a single reading has no rate")
	}
	if DeletedRate(tp, 1, ledOffsets(5, map[int32]int64{0: 1}), ledOffsets(5, map[int32]int64{0: 9})) != nil {
		t.Fatal("two readings of the same instant have no rate")
	}
	// Broker 3 leads nothing; the partition without leader belongs to nobody.
	if DeletedRate(tp, 3, ledOffsets(0, map[int32]int64{2: 0}), ledOffsets(10_000, map[int32]int64{2: 9})) != nil {
		t.Fatal("a broker that leads nothing has no deleted rate")
	}
}

func TestLedLagSumsAndKeepsUnknown(t *testing.T) {
	l, k := LedLag([]BrokerGroup{{Lag: 3, LagKnown: true}, {Lag: 4, LagKnown: true}})
	if l != 7 || !k {
		t.Fatalf("%d %v", l, k)
	}
	if _, k = LedLag([]BrokerGroup{{Lag: 3, LagKnown: true}, {LagKnown: false}}); k {
		t.Fatal("an unknown lag makes the sum unknown")
	}
	if l, k = LedLag(nil); l != 0 || !k {
		t.Fatal("no group: a known lag of 0")
	}
}
