package clusters

import (
	"strings"
	"testing"
)

// The preview that the screen asks while a message is typed is made of the last reading and of the registry.
func TestDraftOfAProduceAsksNothingOfTheCluster(t *testing.T) {
	r, _ := encodedRig(t)
	src := &callCounter{Source: r.c.src}
	r.c.src = src
	p := r.plan(actionBody{Kind: actProduce, Draft: true, Topic: "orders", Key: "k", Value: `{}`,
		ValueSchema: &producedSchema{Subject: "events-value", Latest: true}})
	if !p.blockedBy("encode_failed") || p.Blockers[0].Fields == nil || !strings.Contains(string(p.After), `"partition_by":"key"`) {
		t.Errorf("draft: %+v %s", p.Blockers, p.After)
	}
	if n := src.calls.Load(); n != 0 {
		t.Errorf("a draft called the cluster %d times, want none", n)
	}
	// Only a message to produce has a draft.
	for _, path := range []string{"plan", "execute"} {
		if status, out := r.post("/api/v1/clusters/demo/actions/"+path, actionBody{Kind: actTopicDelete, Draft: true, Topic: "orders"}); status != 400 {
			t.Errorf("%s of a draft topic.delete: %d %s", path, status, out)
		}
	}
}

func TestDraftHasNoToken(t *testing.T) {
	r, _ := encodedRig(t)
	body := actionBody{Kind: actProduce, Topic: "orders", Value: "v"}
	real := r.plan(body)
	body.Draft = true
	draft := r.plan(body)
	if real.ExecutionToken == "" || draft.ExecutionToken != "" {
		t.Errorf("tokens: real %q, draft %q", real.ExecutionToken, draft.ExecutionToken)
	}
	// The fingerprint of a draft is not that of the plan which runs.
	body.Draft = false
	if status, out := r.execute(body, draft.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_stale") {
		t.Errorf("executed with the fingerprint of a draft: %d %s", status, out)
	}
}

func TestDraftWithoutAReadingSaysSo(t *testing.T) {
	r := rigWith(t, produceCluster)
	status, out := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actProduce, Draft: true, Topic: "orders", Value: "v"})
	if status != 503 || !strings.Contains(string(out), "no_reading") {
		t.Errorf("a draft before the first reading: %d %s", status, out)
	}
}

func TestDraftIsNeitherExecutedNorSubmitted(t *testing.T) {
	r, _ := encodedRig(t)
	body := actionBody{Kind: actProduce, Topic: "orders", Value: "v"}
	p := r.plan(body)
	body.Draft = true
	if status, out := r.execute(body, p.Fingerprint, ""); status != 400 || !strings.Contains(string(out), "draft_plan") {
		t.Errorf("execute a draft: %d %s", status, out)
	}

	a := newApprovalRig(t)
	if status, out := a.submit(a.alice, "b", actionBody{Kind: actProduce, Draft: true, Topic: "orders", Value: "v"}, ""); status != 400 || !strings.Contains(out, "draft_plan") {
		t.Errorf("submit a draft: %d %s", status, out)
	}
	if list, _ := a.list(a.alice, "b", "?state=all"); len(list) != 0 {
		t.Errorf("a draft made a request: %+v", list)
	}
}
