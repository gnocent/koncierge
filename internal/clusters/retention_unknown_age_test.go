package clusters

import (
	"fmt"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/sim"
)

// A group whose delay is not known (Koncierge began to watch it a minute ago, the marks of the ends are young) is told
// caught by the retention as soon as the corridor projects it, the first week like the others: the problem names it
// diag.TestAProjectedPairWithNoAgeHasNoCountByAge: the pages read the projection too, as the problem does.) The cycle of
// the alerts calculates; the page of the problems reads what it left.
// a group does not see it.) The cycle of the alerts calculates; the page of the problems reads what it left.
func TestAGroupOfUnknownAgeIsTheRetentionRiskWhenTheCorridorProjectsACatch(t *testing.T) {
	r, to := retRig(t, 1, false)
	from := to - 24*3600
	issue := func() *diag.Item {
		t.Helper()
		if _, _, _, err := r.c.issuesNow(r.ctx); err != nil { // the cycle of the alerts calculates; the page reads
			t.Fatal(err)
		}
		var issues struct {
			Items []diag.Issue `json:"items"`
		}
		if status := r.get("/api/v1/clusters/demo/issues", &issues); status != 200 {
			t.Fatalf("issues: %d", status)
		}
		for _, iss := range issues.Items {
			if iss.Kind == diag.KindRetentionRisk {
				for i := range iss.Items {
					if iss.Items[i].Name == "rg" {
						return &iss.Items[i]
					}
				}
			}
		}
		return nil
	}
	// The group runs faster than the purge: the corridor projects nothing, and no age says otherwise.
	r.seedRetention("rt", "rg", 0, from, to, retFaster)
	if it := issue(); it != nil {
		t.Fatalf("a group that outruns the retention: %+v", it)
	}
	// The purge gains on it: caught in half an hour.
	r.seedRetention("rt", "rg", 0, from, to, retDanger)
	r.c.retention.mu.Lock()
	r.c.retention.by = nil // the corridor of the first reading is not kept
	r.c.retention.mu.Unlock()
	it := issue()
	if it == nil || it.Next == nil || it.Next.Topic != "rt" || !near(it.Next.At, to+1800) {
		t.Fatalf("a group the corridor says caught in half an hour: %+v", it)
	}
}

// The groups projected are bounded, the most behind first: the others are not read, and the count of them is kept (it is
// said in the log when it changes).
func TestTheGroupsOfUnknownAgeProjectedAreBounded(t *testing.T) {
	r, to := retRig(t, 1, false)
	from := to - 24*3600
	r.seedRetention("rt", "rg", 0, from, to, retDanger)
	const extra = retentionProjected + 10
	for i := range extra {
		if err := r.sim.CreateGroup(sim.GroupSpec{Name: fmt.Sprintf("extra-%03d", i), Topics: []string{"rt"}, Behaviour: sim.Stopped, Lag: 20}); err != nil {
			t.Fatal(err)
		}
	}
	r.c.coll.CollectTopology(r.ctx)
	r.c.coll.CollectOffsets(r.ctx)
	if _, _, _, err := r.c.issuesNow(r.ctx); err != nil { // only the cycle of the alerts calculates the 50
		t.Fatal(err)
	}
	r.c.retention.mu.Lock()
	read := len(r.c.retention.by)
	r.c.retention.mu.Unlock()
	if read != retentionProjected {
		t.Errorf("%d corridors read, the bound is %d", read, retentionProjected)
	}
	// The groups of the preset that lag count too: at least the ten that come over the bound.
	if left := int(r.c.unprojected.Load()); left < extra+1-retentionProjected {
		t.Errorf("%d groups not projected, at least %d expected", left, extra+1-retentionProjected)
	}
}
