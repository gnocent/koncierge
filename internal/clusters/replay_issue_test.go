package clusters

import (
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// A replay in pause is a problem of the home screen, as a job of moves is: it
// holds a lot of messages that nobody sends any more, and nothing else says so.
func TestAReplayInPauseIsAProblemOfTheHome(t *testing.T) {
	r := newRig(t)
	r.c.coll.CollectTopology(r.ctx)
	paused := func() *diag.Issue {
		t.Helper()
		issues, _, err := r.c.liveIssues(r.ctx)
		if err != nil {
			t.Fatal(err)
		}
		return issue(issuesOut{Items: issues}, diag.KindReplayPaused)
	}
	id, err := r.server.Store().CreateReplayJob(r.ctx, store.ReplayJob{Cluster: "demo", Actor: "ana", Source: "orders", Target: "orders-copy"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if iss := paused(); iss != nil {
		t.Fatalf("a replay that runs: %+v", iss)
	}
	r.clk.Advance(1000)
	if err := r.c.replays.Pause(r.ctx, "ana", id); err != nil {
		t.Fatal(err)
	}
	iss := paused()
	if iss == nil || iss.Subject != "operator" || iss.Severity != diag.Warn || iss.Since == 0 {
		t.Fatalf("a replay in pause: %+v", iss)
	}
	if err := r.c.replays.Resume(r.ctx, "ana", id); err != nil {
		t.Fatal(err)
	}
	if iss := paused(); iss != nil {
		t.Errorf("a replay that runs again: %+v", iss)
	}
	if err := r.c.replays.Pause(r.ctx, "ana", id); err != nil {
		t.Fatal(err)
	}
	if err := r.c.replays.Cancel(r.ctx, "ana", id); err != nil {
		t.Fatal(err)
	}
	if iss := paused(); iss != nil {
		t.Errorf("a replay cancelled: %+v", iss)
	}
}
