package main

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// Broker 3 of the cluster meta is set aside from the capture 6 to the capture 7, with the dates of
// the cycle that began its silence and of the values it had given before.
func TestTheClusterMetaHasABrokerSetAsideInThePast(t *testing.T) {
	data := t.TempDir()
	ctx := context.Background()
	if err := seedMeta(ctx, data, "meta", metaEnd); err != nil {
		t.Fatal(err)
	}
	ret := config.Retention{Fine: 3 * time.Hour, Coarse: 72 * time.Hour, Aggregates: 15 * 24 * time.Hour, Topology: 15 * 24 * time.Hour}
	h, err := store.OpenHistory(ctx, data, "meta", clock.NewManual(metaEnd), ret)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	t0 := metaEnd.Add(-metaSpan).UnixMilli()
	step := metaStep.Milliseconds()
	for i := int64(0); i < metaCaptures; i++ {
		topo, _, err := h.StateAt(ctx, t0+i*step)
		if err != nil || topo == nil {
			t.Fatalf("StateAt(%d): %v %v", i, topo, err)
		}
		if i < metaMuteFrom || i >= metaMuteTo {
			if len(topo.Stale) != 0 {
				t.Errorf("capture %d: %v set aside, want none", i, topo.Stale)
			}
			continue
		}
		want := source.Stale{Since: t0 + metaMuteFrom*step, ValuesAt: t0 + (metaMuteFrom-1)*step}
		if len(topo.Stale) != 1 || topo.Stale[metaMuted] != want {
			t.Errorf("capture %d: %v, want {%d: %+v}", i, topo.Stale, metaMuted, want)
		}
	}
}
