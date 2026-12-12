package collector

import (
	"fmt"
	"testing"
)

// A group that is reset while it is stopped and started again a minute later: its positions stand still after the rewind
// (the window must not fill with them, or the speed at the restart is divided by the number of samples that
// the pause held, the one of the rewind with them), and it reads at its pace from the second sample after the
// restart. While it stands still the speed is 0, and known.
func TestTheSpeedAfterAResetOfAStoppedGroupIsThatOfItsRestart(t *testing.T) {
	r := newRewindRig(t, nil)
	r.coll.CollectTopology(r.ctx)
	v := int64(200_000)
	for range 12 {
		r.consume(v)
		v += perSample
	}
	v = 1000
	r.consume(v) // the reset
	for i := range 4 {
		r.consume(v) // the group is stopped
		if got, unknown := r.speedOf(); unknown || got != 0 {
			t.Fatalf("stopped, sample %d: speed %v (unknown %v), want 0 and known", i+1, got, unknown)
		}
	}
	for i := range 8 {
		v += perSample
		r.consume(v)
		if i >= 1 {
			r.wantSpeed(fmt.Sprintf("sample %d after the restart", i+1))
		}
	}
}
