package collector

import (
	"testing"

	"koncierge/internal/sim"
)

// The delay of a pair "group|topic" is written like the one of the group, from the bounds of the pair.
func TestPairBehindIsWrittenFromTheBoundsOfThePair(t *testing.T) {
	r := newRig(t)
	r.run(8)
	if err := r.sim.SetGroupBehaviour("billing", sim.Stopped); err != nil {
		t.Fatal(err)
	}
	r.run(40)
	b := r.behind("billing", "orders")
	if b == nil {
		t.Fatal("no delay for billing on orders")
	}
	_, got, ok := r.coll.aggGroupPairBehind.Last("billing|orders")
	if !ok {
		t.Fatal("no group_pair_behind for billing|orders")
	}
	if want := max(b.Lo, b.Hi) / 1000; got != want {
		t.Errorf("pair delay %d, bounds say %d", got, want)
	}
}
