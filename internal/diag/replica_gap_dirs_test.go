package diag

import "testing"

func TestDirsChangeOfCostsWhatIsLeftAndDisappearsWithIt(t *testing.T) {
	base := DirsChange{At: 1, Before: 2, Now: 1, Removed: 1}
	if DirsChangeOf(base, nil) != nil {
		t.Fatal("nothing left to copy: no announcement")
	}
	got := DirsChangeOf(base, []ReplicaGap{
		{State: GapCatching, Gap: 600, Rate: 10},
		{State: GapCatching, Gap: 400, Rate: 10},
	})
	if got == nil || got.Replicas != 2 || got.Gap != 1000 || got.ETASeconds == nil || *got.ETASeconds != 50 || got.Unknown != 0 {
		t.Fatalf("catching: %+v", got)
	}
	// One replica that does not close its gap: no return is estimated.
	got = DirsChangeOf(base, []ReplicaGap{{State: GapCatching, Gap: 600, Rate: 10}, {State: GapStalled, Gap: 5}})
	if got.ETASeconds != nil || got.Gap != 605 {
		t.Errorf("stalled: %+v", got)
	}
	// Sizes not read: the count is told, the gap is not 0.
	got = DirsChangeOf(base, []ReplicaGap{{State: GapUnknown}, {State: GapUnknown}})
	if got.Replicas != 2 || got.Unknown != 2 || got.Gap != 0 || got.ETASeconds != nil {
		t.Errorf("unknown: %+v", got)
	}
}
