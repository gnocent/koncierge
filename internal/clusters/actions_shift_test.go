package clusters

import (
	"maps"
	"strings"
	"testing"
)

// A relative reset moves each position by N: the preview shows where each partition ends, nothing is
// written by it, and the execution writes the same positions.
func TestRelativeResetMovesEachPositionByN(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	before := r.commitsOf("analytics")
	body := actionBody{Kind: actOffsetsReset, Group: "analytics", To: "shift:-1", Force: true, Topics: []string{"orders"}}
	p := r.plan(body)
	if len(p.Blockers) != 0 || len(p.Changes) == 0 {
		t.Fatalf("plan: %+v", p)
	}
	if got := r.commitsOf("analytics"); !equalCommits(got, before) {
		t.Fatal("the preview wrote")
	}
	for _, ch := range p.Changes {
		if ch.Old == -1 || (ch.New != ch.Old-1 && ch.New != 0) {
			t.Errorf("change: %+v", ch)
		}
	}
	// Going back without the force is a blocker, as for any reset.
	body.Force = false
	if back := r.plan(body); !back.blockedBy("offsets_backward") {
		t.Errorf("a step back without force: %+v", back.Blockers)
	}
	body.Force = true
	r.apply(body)
	after := r.commitsOf("analytics")
	for _, ch := range p.Changes {
		if after[ch.Topic][ch.Partition] != ch.New {
			t.Errorf("%s/%d: %d, the preview said %d", ch.Topic, ch.Partition, after[ch.Topic][ch.Partition], ch.New)
		}
	}
}

// A step forward past the end of the log is refused, with the lines that are beyond; 0 and a bad number are
// refused as bad requests.
func TestRelativeResetRefusesWhatIsBeyondTheLog(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	p := r.plan(actionBody{Kind: actOffsetsReset, Group: "analytics", To: "shift:+100000000", Topics: []string{"orders"}})
	if !p.blockedBy("offsets_refused") || len(p.Blockers) < 1 || p.Blockers[0].Reason != "shift_beyond_end" || len(p.Blockers[0].Names) < 2 {
		t.Fatalf("beyond the end: %+v", p.Blockers)
	}
	for _, to := range []string{"shift:0", "shift:", "shift:x", "shift:99999999999999999999"} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actOffsetsReset, Group: "analytics", To: to}); status != 400 {
			t.Errorf("%s: %d %s", to, status, out)
		}
	}
}

// What a gesture writes is what its preview showed: a commit that comes from elsewhere between the preview
// and the launch makes the plan stale, and nothing is written. The same for a reset to a date.
func TestRelativeResetIsStaleAfterACommitFromElsewhere(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	for i, to := range []string{"shift:-1", "date:1"} {
		body := actionBody{Kind: actOffsetsReset, Group: "analytics", To: to, Force: true, Topics: []string{"orders"}}
		p := r.plan(body)
		if len(p.Changes) == 0 {
			t.Fatalf("%s: no change: %+v", to, p)
		}
		if err := r.c.src.OffsetsCommit(r.ctx, "analytics", map[string]map[int32]int64{"orders": {0: int64(3 + i)}}); err != nil {
			t.Fatal(err)
		}
		moved := r.commitsOf("analytics")
		if status, out := r.execute(body, p.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_stale") {
			t.Errorf("%s stale: %d %s", to, status, out)
		}
		if got := r.commitsOf("analytics"); !equalCommits(got, moved) {
			t.Errorf("%s: written despite the refusal: %v, was %v", to, got, moved)
		}
		r.run(4)
	}
}

func equalCommits(a, b map[string]map[int32]int64) bool {
	if len(a) != len(b) {
		return false
	}
	for t, x := range a {
		if !maps.Equal(x, b[t]) {
			return false
		}
	}
	return true
}
