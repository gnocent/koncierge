package clusters

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// A replay keeps the bounds given as dates, tells every reader that it filters, and counts what is left to produce.
func TestAReplayTellsItsDatesAndThatItFilters(t *testing.T) {
	rr := serveRoles(t, "auth:\n  mode: local\nclusters:\n  - {id: a, sim: small, actions: {enabled: true}}\n")
	rr.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	rr.addLocal("bob", auth.RoleNone, map[string]auth.Role{"a": auth.RoleReader})
	alice, bob := rr.must("alice", localPassword), rr.must("bob", localPassword)
	for _, body := range []actionBody{
		{Kind: actTopicCopy, Source: "orders", Topic: "orders-again"},
		{Kind: actTopicReplay, Topic: "orders", Target: "orders-again", Only: []int32{0}, Start: "date:1000", End: "date:4102444800000", Value: "EUR"},
	} {
		status, out := alice.do("POST", "/api/v1/clusters/a/actions/plan", body)
		var p planIn
		if status != 200 || json.Unmarshal([]byte(out), &p) != nil {
			t.Fatalf("plan: %d %s", status, out)
		}
		if status, out = alice.do("POST", "/api/v1/clusters/a/actions/execute", executeBody{actionBody: body, Fingerprint: p.Fingerprint, Confirm: p.Confirm}); status != 200 {
			t.Fatalf("execute %s: %d %s (%+v)", body.Kind, status, out, p.Blockers)
		}
	}
	status, out := bob.do("GET", "/api/v1/clusters/a/replays/1", nil)
	var detail struct {
		Job store.ReplayJob `json:"job"`
	}
	if status != 200 || json.Unmarshal([]byte(out), &detail) != nil {
		t.Fatalf("job: %d %s", status, out)
	}
	j := detail.Job
	if j.Spec.Since != 1000 || j.Spec.Until != 4102444800000 || !j.Filtered || j.Spec.Value != "" || j.LeftMessages != j.Messages-j.DoneMessages || strings.Contains(out, `"eur"`) {
		t.Errorf("job: %s", out)
	}
}

// The end is told only when what is left can be produced within the bound of the job.
func TestWhenAReplayEnds(t *testing.T) {
	now := time.UnixMilli(1_000_000)
	job := store.ReplayJob{DoneMessages: 40, LeftMessages: 60, Spec: store.ReplaySpec{Limit: 100}}
	if got := endsAt(now, 2, job); got != 1_030_000 {
		t.Errorf("60 left at 2 a second: %d", got)
	}
	job.Spec.Limit = 99
	if got := endsAt(now, 2, job); got != 0 {
		t.Errorf("the bound falls before the end: %d", got)
	}
	job.Spec.Limit, job.LeftMessages = 0, 0
	if got := endsAt(now, 2, job); got != 0 {
		t.Errorf("nothing left: %d", got)
	}
}
