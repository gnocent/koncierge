package clusters

import (
	"slices"
	"testing"
	"time"

	"koncierge/internal/diag"
)

// The preset streams33 after eight days on a manual clock (collections every five minutes): what the pass of the
// streams says of it and the problems that come out. This is the proof in Go of the state at seven days: the e2e
// cluster replays 72 hours only.
func TestStreams33AfterEightDays(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: streams33\n")
	for i := 0; i < 8*24*12; i++ {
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
	names := func(k string) (out []string) {
		for _, x := range rep.Checks[k] {
			out = append(out, x.Name)
		}
		return out
	}
	if got := names(diag.KindStreamsSingleCopy); !slices.Equal(got, []string{"orders-enricher-orders-by-customer-store-changelog"}) {
		t.Errorf("single copy: %v", got)
	}
	if got := names(diag.KindStreamsNotCompacted); !slices.Equal(got, []string{"fraud-scoring-stream-scores-store-changelog"}) {
		t.Errorf("not compacted: %v", got)
	}
	if got := names(diag.KindStreamsNotPurged); !slices.Equal(got, []string{"orders-enricher-KSTREAM-AGGREGATE-0000000011-repartition"}) {
		t.Errorf("not purged: %v", got)
	}
	dedup := "orders-enricher-orders-dedup-store-changelog"
	if !rep.Abandoned[dedup] || rep.Lives[dedup].Status != "abandoned" {
		t.Errorf("the changelog left by the change is abandoned: %v", rep.Abandoned)
	}
	oldRep := "orders-enricher-KSTREAM-AGGREGATE-0000000004-repartition"
	if !rep.Abandoned[oldRep] || rep.Lives[oldRep].Status != "abandoned" {
		t.Errorf("the old repartition, still for 12 h with a Stable group, is abandoned: %v", rep.Abandoned)
	}
	var orphans []string
	for _, o := range rep.Orphans.Items {
		orphans = append(orphans, o.Topic)
	}
	if !rep.Orphans.Judged || !slices.Contains(orphans, dedup) || !slices.Contains(orphans, "billing-rollup-KSTREAM-AGGREGATE-0000000003-repartition") || slices.Contains(orphans, "audit-changelog") {
		t.Errorf("orphans: %v (judged %v)", orphans, rep.Orphans.Judged)
	}
	if !slices.Contains(orphans, oldRep) {
		t.Errorf("the old repartition is left behind: %v", orphans)
	}
	if app := rep.Apps["orders-enricher"]; app == nil || app.State == nil {
		t.Error("no state for orders-enricher")
	} else {
		for _, st := range app.State.Stores {
			if st.Changelog == dedup {
				t.Errorf("the abandoned changelog is out of the state: %v", st)
			}
		}
	}
	r.c.streamsMemo.last = rep
	var kinds []string
	for _, is := range r.c.streamsIssues(diag.Input{}) {
		kinds = append(kinds, is.Kind)
	}
	if len(kinds) != 3 {
		t.Errorf("problems: %v", kinds)
	}
}
