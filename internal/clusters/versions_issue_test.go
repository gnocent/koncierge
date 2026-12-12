package clusters

import (
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// versionsRig is a rig on a preset whose versions are kept: the collection has read them once.
func versionsRig(t *testing.T, preset string) *rig {
	t.Helper()
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: "+preset+"\n")
	st, err := store.Open(r.ctx, t.TempDir(), r.clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	r.c.coll.SetReleaseStore(st)
	r.run(2)
	r.c.coll.CollectReleases(r.ctx)
	return r
}

// Brokers on one line: no problem.
func TestVersionsIssueNoneWhenTheVersionsAgree(t *testing.T) {
	r := versionsRig(t, "small")
	if got := r.c.versionsIssue(); len(got) != 0 {
		t.Fatalf("issues %+v", got)
	}
}

// A broker left on 3.9 while the others run 4.0: one problem, information at first, a warning once the mixture has lasted a day on
// the clock (it dates from the first broker on 4.0).
func TestVersionsIssueMixedThenAWarningAfterADay(t *testing.T) {
	r := versionsRig(t, "small")
	if err := r.sim.SetBrokerRelease(1, "3.9"); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectReleases(r.ctx)
	got := r.c.versionsIssue()
	if len(got) != 1 || got[0].Kind != diag.KindBrokersVersionsMixed {
		t.Fatalf("issues %+v", got)
	}
	if got[0].Severity != diag.Info || got[0].Total < 2 || len(got[0].Items) != got[0].Total {
		t.Errorf("at the start: %+v", got[0])
	}
	r.clk.Advance(diag.MixedAfter + time.Minute)
	if got := r.c.versionsIssue(); len(got) != 1 || got[0].Severity != diag.Warn {
		t.Errorf("after a day: %+v", got)
	}
}

// Without a collection that holds the versions, nothing is said.
func TestVersionsIssueWithoutAReading(t *testing.T) {
	r := newRig(t)
	if got := r.c.versionsIssue(); len(got) != 0 {
		t.Fatalf("issues %+v", got)
	}
}
