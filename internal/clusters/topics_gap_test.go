package clusters

import (
	"math"
	"testing"
)

// The gap that `sort=gap` orders on is the share of the usual rate, up or down alike; an unknown usual has none.
func TestUsualGapOrdersTheDistanceToTheUsual(t *testing.T) {
	of := func(value, now float64) *TopicUsual { return &TopicUsual{Rate: &UsualOut{Value: &value, Now: &now}} }
	if g := usualRateGap(of(100, 280)); math.Abs(g-1.8) > 1e-9 {
		t.Errorf("+180 %%: %v", g)
	}
	if g := usualRateGap(of(100, 20)); math.Abs(g-0.8) > 1e-9 {
		t.Errorf("-80 %%: %v", g)
	}
	if !math.IsInf(usualRateGap(of(0, 5)), 1) {
		t.Error("a usual of 0 against a rate that is not has no share: it comes first")
	}
	if usualRateGap(of(0, 0)) != 0 {
		t.Error("nothing against nothing is no gap")
	}
	if usualRateKnown(nil) || usualRateKnown(&TopicUsual{}) || usualRateKnown(&TopicUsual{Rate: &UsualOut{}}) {
		t.Error("a usual that lacks a figure is not known")
	}
}
