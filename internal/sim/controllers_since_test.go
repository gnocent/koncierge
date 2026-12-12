package sim

import (
	"testing"
	"time"
)

// A quorum that no longer answers says since when: the first reading that failed, as the source does
// (source.quorumWatch), not the date of the reading that is being made, which would make the duration
// of the loss 0 s for ever.
func TestTheQuorumLostSaysSinceTheFirstFailedReading(t *testing.T) {
	c, clk := preset(t, "controllers-down2")
	first := read(t, c)
	if first.QuorumLost == nil {
		t.Fatal("the quorum answers with two controllers out of three down")
	}
	clk.Advance(3 * time.Minute)
	later := read(t, c)
	if later.QuorumLost == nil || later.At <= first.At {
		t.Fatalf("second reading: %+v", later.QuorumLost)
	}
	if got, want := later.QuorumLost.Since, first.At; got != want {
		t.Errorf("since %d, want the first failed reading %d (the last one is %d)", got, want, later.At)
	}
	// Back, then lost again: a new loss starts over from its own first failure.
	if err := c.ControllerUp(3001); err != nil {
		t.Fatal(err)
	}
	if read(t, c).QuorumLost != nil {
		t.Fatal("the quorum has its majority again")
	}
	clk.Advance(time.Minute)
	if err := c.ControllerDown(3001); err != nil {
		t.Fatal(err)
	}
	again := read(t, c)
	if again.QuorumLost == nil || again.QuorumLost.Since != again.At {
		t.Errorf("a second loss: %+v, reading at %d", again.QuorumLost, again.At)
	}
}
