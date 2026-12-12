package sim

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

func releasesOf(t *testing.T, c *Cluster, ids ...int32) map[int32]source.Release {
	t.Helper()
	out := map[int32]source.Release{}
	for _, r := range c.Releases(context.Background(), ids) {
		out[r.Broker] = r
	}
	return out
}

// The preset upgrade starts all in 3.9, climbs broker by broker to 4.0 (a stopped broker says nothing meanwhile), and the
// twelfth stays in 3.9: the mix does not end.
func TestUpgradePresetClimbsToFourAndForgetsTheLastBroker(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC))
	c, err := New("upgrade", clk)
	if err != nil {
		t.Fatal(err)
	}
	var all []int32
	for id := int32(1); id <= 12; id++ {
		all = append(all, id)
	}
	if _, ok := source.ReleasesOf(c); !ok {
		t.Fatal("the simulator is not a ReleaseReader")
	}
	for id, r := range releasesOf(t, c, all...) {
		if r.Err != nil || r.Line != "3.9" || r.MetadataVersion != "3.9-IV0" || r.Source != kafkaclient.ReleaseFeatures {
			t.Errorf("broker %d at the start: %+v", id, r)
		}
	}
	clk.Advance(35 * time.Second) // the first broker is stopped (30 s to 40 s)
	if r := releasesOf(t, c, 1)[1]; r.Err == nil {
		t.Errorf("a stopped broker answered: %+v", r)
	}
	clk.Advance(10 * time.Second)
	got := releasesOf(t, c, 1, 2, 12)
	if got[1].Line != "4.0" || got[2].Line != "3.9" || got[12].Line != "3.9" {
		t.Errorf("after the first restart: %+v", got)
	}
	clk.Advance(20 * time.Minute)
	got = releasesOf(t, c, all...)
	for id := int32(1); id <= 11; id++ {
		if got[id].Err != nil || got[id].Line != "4.0" {
			t.Errorf("broker %d at the end: %+v", id, got[id])
		}
	}
	if got[12].Line != "3.9" || got[12].Err != nil {
		t.Errorf("the forgotten broker: %+v", got[12])
	}
	if r := releasesOf(t, c, 99)[99]; r.Err == nil {
		t.Error("an unknown broker answered")
	}
}

// The topic ledger of the preset has a minimum equal to its factor.
func TestUpgradePresetHasATopicWhoseMinimumIsItsFactor(t *testing.T) {
	spec, err := Preset("upgrade")
	if err != nil {
		t.Fatal(err)
	}
	for _, tp := range spec.Topics {
		if tp.MinISR > 0 && int(tp.MinISR) == tp.RF {
			return
		}
	}
	t.Error("no topic with a minimum equal to its factor")
}
