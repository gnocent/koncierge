package clusters

import (
	"testing"
	"time"
)

// The preset streams33 at 72 hours, the span the e2e cluster replays: the old repartition (still since the change
// at 12 h, a Stable group, no partition dealt) is abandoned as it is at eight days; the rule asks 7 days of changelogs only.
func TestStreams33AfterThreeDays(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: streams33\n")
	for i := 0; i < 72*12; i++ {
		if i%2 == 0 {
			r.c.coll.CollectTopology(r.ctx)
		}
		r.c.coll.CollectOffsets(r.ctx)
		r.clk.Advance(5 * time.Minute)
	}
	r.c.coll.CollectTopology(r.ctx)
	r.c.coll.CollectOffsets(r.ctx)
	rep := r.c.streamsCompute(r.ctx, r.clk.Now())
	if rep == nil {
		t.Fatal("no report")
	}
	oldRep := "orders-enricher-KSTREAM-AGGREGATE-0000000004-repartition"
	l := rep.Lives[oldRep]
	if !rep.Abandoned[oldRep] {
		t.Errorf("the old repartition at 72 h: status %q, life %+v", l.Status, l)
	}
}
