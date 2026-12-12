package streams

import "testing"

func kept(from, to, bytes int64) Restore {
	return Restore{From: from, To: to, Bytes: bytes, Verdict: VerdictKept}
}

func TestEstimateUsesTheLatestRetainedRateAsARangeForApproxStores(t *testing.T) {
	rs := []Restore{kept(0, 100_000, 1_000_000), kept(500_000, 600_000, 2_000_000), {From: 900_000, Verdict: VerdictShort}}
	e := EstimateOf(rs, 4_000_000, 6_000_000, false, true)
	if !e.Known || e.Rate != 20_000 || e.MinMs != 200_000 || e.MaxMs != 300_000 || !e.Range {
		t.Fatalf("%+v", e)
	}
	if len(e.Others) != 1 || e.Others[0] != 10_000 || e.Excluded[VerdictShort] != 1 {
		t.Fatalf("%+v", e)
	}
	// no approximation: one number
	if e = EstimateOf(rs, 4_000_000, 4_000_000, false, true); e.Range {
		t.Fatalf("%+v", e)
	}
}

func TestEstimateAbsentWithoutRetainedRestoreOrSureStore(t *testing.T) {
	if e := EstimateOf([]Restore{{Verdict: VerdictRedeploy}}, 1, 2, false, true); e.Known || e.Reason != NoDurationNoRestore || e.Excluded[VerdictRedeploy] != 1 {
		t.Fatalf("%+v", e)
	}
	if e := EstimateOf([]Restore{kept(0, 1000, 5)}, 1, 2, true, true); e.Known || e.Reason != NoDurationAllApprox {
		t.Fatalf("%+v", e)
	}
	if e := EstimateOf([]Restore{kept(0, 1000, 5)}, 1, 2, false, false); e.Known || e.Reason != NoDurationIncomplete {
		t.Fatalf("%+v", e)
	}
}

func TestEstimateOfAnInstanceHoldingNothingIsNotZeroMs(t *testing.T) {
	if e := EstimateOf([]Restore{kept(0, 1000, 5)}, 0, 0, false, true); e.Known || e.Reason != NoDurationStateless {
		t.Fatalf("%+v", e)
	}
}

// A retained restoration with no bytes has no rate to divide by: it is not retained for the estimate.
func TestEstimateIgnoresARetainedRestorationOfNilRate(t *testing.T) {
	zero := Restore{Receiver: "a", From: 0, To: 10 * minuteMs, Bytes: 0, Verdict: VerdictKept}
	e := EstimateOf([]Restore{zero}, 10, 10, false, true)
	if e.Known || e.Reason != NoDurationNoRestore {
		t.Fatalf("%+v", e)
	}
}
