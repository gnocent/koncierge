package clusters

import (
	"testing"

	"koncierge/internal/diag"
)

// The summary counts, over all the partitions of the group, those whose lag rises: by the rule of the trend of a partition.
func TestTheSummaryCountsThePartitionsWhoseLagRises(t *testing.T) {
	r, to := retRig(t, 3, false)
	from := to - day
	r.seedRetention("rt", "rg", 0, from, to, retDanger)                                                                  // reads nothing, 5/s produced: rises
	r.seedRetention("rt", "rg", 1, from, to, retLine{s0: 1_000_000, c0: 1_100_000, e0: 1_500_000, ps: 5, pc: 10, pe: 5}) // reads twice what is produced: falls
	r.seedRetention("rt", "rg", 2, from, to, retLine{s0: 1_000_000, c0: 1_100_000, e0: 1_500_000, ps: 5, pc: 5, pe: 5})  // keeps pace: stable
	out := r.retention(retRoute)
	if out.Summary.Rising == nil || *out.Summary.Rising != 1 {
		t.Fatalf("rising: %v, want 1", out.Summary.Rising)
	}
}

// Nothing measured is not 0: a view at a date says nothing of a trend.
func TestTheRisingCountIsAbsentWhenNothingIsMeasured(t *testing.T) {
	r, to := retRig(t, 1, false)
	r.seedRetention("rt", "rg", 0, to+3000-day, to, retDanger)
	res, err := r.c.retentionOf(r.ctx, r.c.coll.Latest().Topology, "rg", to+3000, true)
	if err != nil {
		t.Fatal(err)
	}
	if res.Summary.Rising != nil {
		t.Errorf("rising: %d, want absent", *res.Summary.Rising)
	}
}

// A group that stopped within the last hour rises: its trend is read on the last hour, like its projection, not on the day
// in which it kept pace with what is produced.
func TestAGroupJustStoppedHasARisingTrend(t *testing.T) {
	p := &retentionPartition{}
	p.Start, p.Commit, p.End = make([]int64, retentionBins), make([]int64, retentionBins), make([]int64, retentionBins)
	for i := range p.End {
		p.Start[i] = 1_000_000
		p.End[i] = 2_000_000 + int64(i)*1500 // 5 messages a second
		p.Commit[i] = 1_900_000 + int64(min(i, retentionBins-retentionRecent))*1500
	}
	analyzeRetention(p, 0, false, &retentionBasis{retention: -1})
	if !p.trended || p.trend != diag.TrendRising {
		t.Fatalf("trended %v, trend %q, want rising", p.trended, p.trend)
	}
}
