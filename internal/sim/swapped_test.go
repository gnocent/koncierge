package sim

import (
	"testing"
	"time"
)

// The preset swapped answers with another cluster id after a few seconds; small never does.
func TestThePresetSwappedChangesItsClusterID(t *testing.T) {
	c, clk := preset(t, "swapped")
	first := read(t, c).ClusterID
	clk.Advance(time.Minute)
	if second := read(t, c).ClusterID; second == "" || second == first {
		t.Fatalf("id: %q then %q", first, second)
	}
	small, sclk := preset(t, "small")
	id := read(t, small).ClusterID
	sclk.Advance(time.Minute)
	if got := read(t, small).ClusterID; got != id {
		t.Errorf("small: id %q then %q", id, got)
	}
}
