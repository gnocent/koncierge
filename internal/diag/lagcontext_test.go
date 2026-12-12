package diag

import "testing"

func fig(now, usual float64) UsualFigure { return UsualFigure{Now: &now, Value: &usual} }

// A topic that is usually silent (a median of 0) and receives a batch is a burst, said so: it has no ratio.
func TestLagContextBurstFromSilence(t *testing.T) {
	got := LagContext(fig(40, 0), fig(10, 10))
	if !got.BurstFromSilence || got.Burst != nil || got.UsualMissing != "" {
		t.Errorf("a batch on a silent topic: %+v", got)
	}
	if got := LagContext(fig(0, 0), fig(10, 10)); got.BurstFromSilence {
		t.Errorf("nothing received is not a burst: %+v", got)
	}
}

func TestLagContext(t *testing.T) {
	missing := func(reason string, age int) UsualFigure {
		n := 10.0
		return UsualFigure{Now: &n, Reason: reason, AgeDays: age}
	}
	for _, tc := range []struct {
		name           string
		produced, read UsualFigure
		burst, slow    float64
		usual          string
		age            int
	}{
		{"burst", fig(260, 100), fig(100, 100), 2.6, 0, "", 0},
		{"slow reading", fig(100, 100), fig(45, 100), 0, 0.45, "", 0},
		{"both", fig(180, 100), fig(60, 100), 1.8, 0.6, "", 0},
		{"nothing unusual", fig(100, 100), fig(100, 100), 0, 0, "", 0},
		{"exactly 1.5 is a burst", fig(150, 100), fig(100, 100), 1.5, 0, "", 0},
		{"just under 1.5 is not", fig(149, 100), fig(100, 100), 0, 0, "", 0},
		{"exactly 70 % is not slow", fig(100, 100), fig(70, 100), 0, 0, "", 0},
		{"just under 70 % is slow", fig(100, 100), fig(69, 100), 0, 0.69, "", 0},
		{"short history", missing(UsualShortHistory, 3), fig(10, 10), 0, 0, UsualShortHistory, 3},
		{"few days", missing(UsualFewDays, 0), missing(UsualFewDays, 0), 0, 0, UsualFewDays, 0},
		{"nothing known at all: the figure of now is what is missing, never a calm one", UsualFigure{}, UsualFigure{}, 0, 0, UsualNoNow, 0},
		{"the topic is not in the pass", UsualFigure{Reason: UsualNoSeries}, fig(10, 10), 0, 0, UsualNoSeries, 0},
		{"a habit without a reason is not given a reason of the pass", UsualFigure{Now: fp(5)}, fig(10, 10), 0, 0, UsualNoSeries, 0},
		{"now is not measured", UsualFigure{Value: fp(100)}, fig(10, 10), 0, 0, UsualNoNow, 0},
		{"the reading says it when the production can be compared and finds nothing", fig(100, 100), UsualFigure{Value: fp(50)}, 0, 0, UsualNoNow, 0},
		{"the production reason first", missing(UsualShortHistory, 4), missing(UsualFewDays, 0), 0, 0, UsualShortHistory, 4},
		{"the reading alone can say", missing(UsualShortHistory, 4), fig(30, 100), 0, 0.3, "", 0},
		{"a topic that is usually silent and receives nothing: nothing unusual", fig(0, 0), fig(0, 0), 0, 0, "", 0},
		{"a burst, as the flow of a group reads it", fig(412, 268), fig(270, 270), 1.5, 0, "", 0},
		{"a slow reading, as the flow of a group reads it", fig(100, 100), fig(183, 270), 0, 0.68, "", 0},
		{"a burst is said even when the reading has no usual", fig(300, 100), UsualFigure{Now: fp(1), Reason: UsualFewDays}, 3, 0, "", 0},
		{"a usual of 0 is not compared", fig(5, 0), fig(0, 0), 0, 0, "", 0},
		{"a reading that is usually nil is not slow", fig(100, 100), fig(5, 0), 0, 0, "", 0},
	} {
		got := LagContext(tc.produced, tc.read)
		val := func(p *float64) float64 {
			if p == nil {
				return 0
			}
			return *p
		}
		if val(got.Burst) != tc.burst || val(got.Slow) != tc.slow || got.UsualMissing != tc.usual || got.AgeDays != tc.age {
			t.Errorf("%s: %+v", tc.name, got)
		}
	}
}

// A reader that has stopped (it reads 0 of a usual that is positive) is slow, though the share is 0: IsSlow says it, and it is not
// "nothing unusual".
func TestLagContextAStoppedReaderIsSlow(t *testing.T) {
	stopped := LagContext(fig(100, 100), fig(0, 270))
	if !stopped.IsSlow || stopped.Slow == nil || *stopped.Slow != 0 || stopped.None() {
		t.Errorf("a stopped reader: %+v", stopped)
	}
	if got := LagContext(fig(100, 100), fig(0, 0)); got.IsSlow {
		t.Errorf("a usual of 0 is not compared: %+v", got)
	}
	if got := LagContext(fig(100, 100), fig(90, 100)); got.IsSlow {
		t.Errorf("a reader at 90 %% is not slow: %+v", got)
	}
	if !LagContext(fig(100, 100), fig(100, 100)).None() {
		t.Error("nothing unusual is None")
	}
}
