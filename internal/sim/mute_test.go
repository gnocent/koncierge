package sim

import (
	"slices"
	"testing"
	"time"

	"koncierge/internal/source"
)

// The preset mute falls silent for the collection after a few seconds: the broker stays in the
// metadata, and both readings name it, as a real one that says nothing within a step.
func TestThePresetMuteSetsABrokerAside(t *testing.T) {
	c, clk := preset(t, "mute")
	if got := read(t, c).Mute; len(got) != 0 {
		t.Fatalf("mute at the start: %v", got)
	}
	clk.Advance(time.Minute)
	topo, s := read(t, c), sample(t, c)
	if !slices.Equal(topo.Mute, []int32{7}) || !slices.Equal(s.Mute, []int32{7}) {
		t.Fatalf("mute after a minute: topology %v, offsets %v", topo.Mute, s.Mute)
	}
	if !slices.ContainsFunc(topo.Brokers, func(b source.Broker) bool { return b.ID == 7 }) {
		t.Error("the mute broker left the metadata")
	}
	small, sclk := preset(t, "small")
	sclk.Advance(time.Minute)
	if got := read(t, small).Mute; len(got) != 0 {
		t.Errorf("small: mute %v", got)
	}
}

func TestMutingAnUnknownBrokerFails(t *testing.T) {
	c, _ := preset(t, "small")
	mustFail(t, c.Mute(99), "unknown broker")
}
