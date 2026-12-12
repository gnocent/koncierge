package clusters

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/rules"
)

// draft is a rule written as the editor sends it.
func draft(extra map[string]any) map[string]any {
	d := map[string]any{"metric": "broker.process_cpu", "op": ">", "value": 0.4, "for": "5m"}
	for k, v := range extra {
		d[k] = v
	}
	return d
}

func (r *rig) draftReplay(body map[string]any) (int, replayItemOut) {
	r.t.Helper()
	status, b := r.post("/api/v1/clusters/demo/rules/replay", body)
	var out replayItemOut
	_ = json.Unmarshal(b, &out)
	return status, out
}

type replayItemOut struct {
	State     string `json:"state"`
	Count     int    `json:"count"`
	Code      string `json:"code"`
	Field     string `json:"field"`
	FieldCode string `json:"field_code"`
}

func (r *rig) waitDraft(body map[string]any) replayItemOut {
	r.t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for {
		status, out := r.draftReplay(body)
		if status != 200 {
			r.t.Fatalf("draft: %d %+v", status, out)
		}
		if out.State != replayPending {
			return out
		}
		if time.Now().After(deadline) {
			r.t.Fatal("still pending")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A draft is replayed as a saved rule is: pending first, then the count over the history; the same draft twice is
// one computation, and a rule that does not compile is refused with its field and its code.
func TestRuleDraftIsReplayedOnceAndRefusedWithItsField(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	for range 130 {
		r.runAgents(1)
		if _, _, err := r.c.liveIssues(r.ctx); err != nil {
			t.Fatal(err)
		}
	}
	r.c.coll.Flush(r.ctx)
	runs := r.c.replay.runs.Load()
	got := r.waitDraft(draft(nil))
	if got.State != replayOK || got.Count != 1 {
		t.Fatalf("%+v", got)
	}
	// The same rule saved: nothing more to compute for it; the same draft again too.
	r.waitDraft(draft(map[string]any{"name": "other-name", "severity": "info"}))
	if n := r.c.replay.runs.Load(); n != runs+1 {
		t.Errorf("computations: %d, want %d", n, runs+1)
	}
	// A limit that the broker never reaches: another computation and no episode.
	if got := r.waitDraft(draft(map[string]any{"value": 0.95})); got.State != replayOK || got.Count != 0 {
		t.Errorf("%+v", got)
	}
	// A rule that does not compile.
	status, bad := r.draftReplay(draft(map[string]any{"metric": "topic.bytes", "match": "(open"}))
	if status != 400 || bad.Code != "invalid_rule" || bad.Field != "match" || bad.FieldCode != "bad_pattern" {
		t.Errorf("%d %+v", status, bad)
	}
	status, bad = r.draftReplay(draft(map[string]any{"for": "ten minutes"}))
	if status != 400 || bad.Field != "for" {
		t.Errorf("%d %+v", status, bad)
	}
	// A metric that keeps no series cannot be replayed.
	if status, out := r.draftReplay(draft(map[string]any{"metric": "host.net_receive_bytes"})); status != 200 || out.State != replayUnreplayable {
		t.Errorf("%d %+v", status, out)
	}
	// Nothing of a draft is kept past replayKeep.
	r.clk.Advance(replayKeep + time.Minute)
	r.c.draftReplay("x", mustRule(t, draft(nil)))
	r.c.replay.mu.Lock()
	for k, d := range r.c.replay.done {
		if d.draft && r.clk.Now().Sub(d.at) >= replayKeep {
			t.Errorf("a draft kept past the delay: %s", k)
		}
	}
	r.c.replay.mu.Unlock()
}

func mustRule(t *testing.T, body map[string]any) *rules.Rule {
	t.Helper()
	b, _ := json.Marshal(body)
	var d draftBody
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	rule, err := compileDraft(d)
	if err != nil {
		t.Fatal(err)
	}
	return rule
}

// An author has one draft in the queue: the next replaces the previous, which was waiting; the queue of the
// cluster is bounded, and a draft that does not fit is refused as busy.
func TestRuleDraftReplacesTheAuthorsPreviousOneAndTheQueueIsBounded(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	m := &r.c.replay
	m.mu.Lock()
	m.running = true // no worker takes the queue: what waits is seen
	m.mu.Unlock()
	queued := func() []string {
		m.mu.Lock()
		defer m.mu.Unlock()
		var out []string
		for _, j := range m.queue {
			out = append(out, j.key)
		}
		return out
	}
	a1, a2 := mustRule(t, draft(map[string]any{"value": 0.1})), mustRule(t, draft(map[string]any{"value": 0.2}))
	b1 := mustRule(t, draft(map[string]any{"value": 0.3}))
	if out, busy := r.c.draftReplay("ann", a1); busy || out.State != replayPending {
		t.Fatalf("%+v %v", out, busy)
	}
	r.c.draftReplay("bob", b1)
	if len(queued()) != 2 {
		t.Fatalf("queue %v", queued())
	}
	r.c.draftReplay("ann", a2)
	q := queued()
	if len(q) != 2 || q[0] != "t|"+b1.Key() || q[1] != "t|"+a2.Key() {
		t.Errorf("the draft of ann did not replace hers: %v", q)
	}
	// The same draft asked again does not queue twice.
	r.c.draftReplay("ann", a2)
	if len(queued()) != 2 {
		t.Errorf("queued twice: %v", queued())
	}
	// A full queue refuses.
	m.mu.Lock()
	for i := len(m.queue); i < replayQueueMax; i++ {
		m.queue = append(m.queue, replayJob{key: "fill" + time.Duration(i).String()})
	}
	m.mu.Unlock()
	if _, busy := r.c.draftReplay("cat", mustRule(t, draft(map[string]any{"value": 0.77}))); !busy {
		t.Error("a full queue takes a draft")
	}
	// ... but the draft of an author who already has one in it takes its place: the previous one goes first.
	a3 := mustRule(t, draft(map[string]any{"value": 0.4}))
	if out, busy := r.c.draftReplay("ann", a3); busy || out.State != replayPending {
		t.Errorf("a full queue refused the replacement of a draft: %+v %v", out, busy)
	}
	if q := queued(); len(q) != replayQueueMax || slices.Contains(q, "t|"+a2.Key()) || !slices.Contains(q, "t|"+a3.Key()) {
		t.Errorf("the replacement did not take the place of the draft: %v", q)
	}
	m.mu.Lock()
	m.queue, m.queued, m.running = nil, nil, false
	m.mu.Unlock()
}

// A caller that has no role on the cluster does not see it: not found.
func TestRuleDraftOfAClusterWithoutRoleIsNotFound(t *testing.T) {
	r := newRolesRig(t)
	alice := r.must("alice", ldaptest.AlicePassword)
	if status, body := alice.do("POST", "/api/v1/clusters/c/rules/replay", draft(nil)); status != 404 {
		t.Errorf("%d %s", status, body)
	}
}

// A draft of a rule on events is replayed over the journal, and refused with its field and its code when it is wrong.
func TestRuleDraftOfAnEventRuleIsReplayedOverTheJournal(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	r.run(2)
	record := func(typ, prefix string, n int) {
		for i := range n {
			if _, err := r.c.hist.RecordEvent(r.ctx, typ, "info", prefix+string(rune('a'+i)), 0, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	record("topic_created", "prod.", 3)
	record("topic_created", "prod.tmp-", 2)
	r.clk.Advance(2 * time.Hour)
	r.run(2)
	record("topic_deleted", "prod.", 2)
	r.clk.Advance(time.Hour)
	r.run(2)
	body := map[string]any{"types": []string{"topic_created", "topic_deleted"}, "match": `^prod\.`, "except": `^prod\.tmp-`}
	out := r.waitDraft(body)
	if out.State != replayOK || out.Count != 2 {
		t.Fatalf("%+v", out)
	}
	for name, tc := range map[string]struct {
		body        map[string]any
		field, code string
	}{
		"type":     {map[string]any{"types": []string{"nope"}}, "types", "unknown_type"},
		"pattern":  {map[string]any{"types": []string{"topic_created"}, "except": "("}, "except", "bad_pattern"},
		"env":      {map[string]any{"types": []string{"topic_created"}, "off_in": []string{"mars"}}, "off_in", "unknown_environment"},
		"severity": {map[string]any{"types": []string{"topic_created"}, "severity": "loud"}, "severity", "bad_severity"},
		"cluster":  {map[string]any{"types": []string{"topic_created"}, "clusters": []string{"nope"}}, "clusters", "unknown_cluster"},
	} {
		status, got := r.draftReplay(tc.body)
		if status != 400 || got.Code != "invalid_rule" || got.Field != tc.field || got.FieldCode != tc.code {
			t.Errorf("%s: %d %+v", name, status, got)
		}
	}
}
