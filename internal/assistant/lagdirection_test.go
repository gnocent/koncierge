package assistant

import "testing"

func TestTheDirectionOfTheLagIsTheSlopeThePageServes(t *testing.T) {
	pf := func(f float64) *float64 { return &f }
	// 34 million waiting, 1.5 million more in 6 hours: the slope of the page says it, not 5 % of the lag.
	if d := lagDirection(&catchUpIn{Trend: "rising"}, 32_500_000, 34_000_000, 6*3600*1000); d != "growing" {
		t.Errorf("the slope of the page: %q", d)
	}
	// Without a slope served: against what is produced, not against the size of the lag.
	if d := lagDirection(&catchUpIn{Produced: pf(6000)}, 32_500_000, 34_000_000, 6*3600*1000); d != "steady" {
		t.Errorf("70 msg/s of 6000 is within noise: %q", d)
	}
	if d := lagDirection(&catchUpIn{Produced: pf(100)}, 32_500_000, 34_000_000, 6*3600*1000); d != "growing" {
		t.Errorf("70 msg/s of 100: %q", d)
	}
	if d := lagDirection(&catchUpIn{Trend: "falling"}, 1, 2, 1000); d != "shrinking" {
		t.Errorf("falling: %q", d)
	}
}
