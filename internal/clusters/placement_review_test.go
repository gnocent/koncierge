package clusters

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/store"
)

const planURL = "/api/v1/clusters/demo/actions/plan"

// "parts": [] is a request that names nothing, never one that names everything: a move would
// take every copy of its brokers, an undo the whole job. Absent is another thing, and null is
// absent. The execution weighs it as the plan does.
func TestEmptyPartsAreRefusedNotTakenForAll(t *testing.T) {
	u := newUndoRig(t)
	r := u.r
	move := map[string]any{"kind": actMove, "from": []int32{u.holder}, "brokers": u.others, "parts": []any{}}
	undo := map[string]any{"kind": actUndo, "job": u.job, "parts": []any{}}
	for name, body := range map[string]map[string]any{"move": move, "undo": undo} {
		if status, out := r.post(planURL, body); status != 400 || !strings.Contains(string(out), "parts") {
			t.Errorf("%s with parts []: %d %.200s, want a 400 that names parts", name, status, out)
		}
		exec := map[string]any{"fingerprint": "x"}
		for k, v := range body {
			exec[k] = v
		}
		if status, out := r.post("/api/v1/clusters/demo/actions/execute", exec); status != 400 {
			t.Errorf("%s with parts [] executed: %d %.200s", name, status, out)
		}
	}
	// Absent and null are the whole job, as before.
	for _, parts := range []any{nil} {
		body := map[string]any{"kind": actUndo, "job": u.job, "parts": parts}
		if status, out := r.post(planURL, body); status != 200 {
			t.Errorf("parts null: %d %.200s", status, out)
		}
	}
	if v := r.plan(actionBody{Kind: actUndo, Job: u.job}).view(t); v.Partitions != 4 {
		t.Errorf("without parts: %+v", v)
	}
}

// parts is for a move and an undo, the ceilings for a rebalance and a drain: sent to another
// kind they are refused, by name, and never ignored (an election of every leader of the cluster
// for a purge of a topic is what ignoring parts gave).
func TestFieldsOutsideTheirKindsAreRefused(t *testing.T) {
	u := newUndoRig(t)
	r := u.r
	a, pa := u.a.Name, u.pa[:1]
	one := []map[string]any{{"topic": a, "partitions": pa}}
	broker := u.holder
	for name, c := range map[string]struct {
		body  map[string]any
		field string
	}{
		"parts on leaders":       {map[string]any{"kind": actLeaders, "parts": one}, "parts"},
		"parts on a purge":       {map[string]any{"kind": actTopicPurge, "topic": a, "to": "keep:0", "parts": one}, "parts"},
		"parts on a replication": {map[string]any{"kind": actReplication, "topic": a, "replication": 2, "parts": one}, "parts"},
		"parts on a reset":       {map[string]any{"kind": actOffsetsReset, "topic": a, "group": "g", "to": "earliest", "parts": one}, "parts"},
		"parts on a drain":       {map[string]any{"kind": actDrain, "broker": broker, "parts": one}, "parts"},
		"parts on a rebalance":   {map[string]any{"kind": actRebalance, "parts": one}, "parts"},
		"cap_cpu on a move":      {map[string]any{"kind": actMove, "from": []int32{broker}, "brokers": u.others, "topic": a, "cap_cpu": 0.5}, "cap_cpu"},
		"cap_net on a move":      {map[string]any{"kind": actMove, "from": []int32{broker}, "brokers": u.others, "topic": a, "cap_net": 1 << 20}, "cap_net"},
		"cap_cpu on an undo":     {map[string]any{"kind": actUndo, "job": u.job, "cap_cpu": 0.5}, "cap_cpu"},
		"cap_net on an undo":     {map[string]any{"kind": actUndo, "job": u.job, "cap_net": 1 << 20}, "cap_net"},
		"cap_cpu on a factor":    {map[string]any{"kind": actReplication, "topic": a, "replication": 2, "cap_cpu": 0.5}, "cap_cpu"},
		"cap_net on leaders":     {map[string]any{"kind": actLeaders, "topic": a, "cap_net": 1 << 20}, "cap_net"},
		"cap_cpu on a purge":     {map[string]any{"kind": actTopicPurge, "topic": a, "to": "keep:0", "cap_cpu": 0.5}, "cap_cpu"},
	} {
		if status, out := r.post(planURL, c.body); status != 400 || !strings.Contains(string(out), c.field) {
			t.Errorf("%s: %d %.200s, want a 400 that names %s", name, status, out, c.field)
		}
		exec := map[string]any{"fingerprint": "x"}
		for k, v := range c.body {
			exec[k] = v
		}
		if status, out := r.post("/api/v1/clusters/demo/actions/execute", exec); status != 400 {
			t.Errorf("%s executed: %d %.200s", name, status, out)
		}
	}
	// Where they belong, they still go through.
	for name, body := range map[string]actionBody{
		"cap on a rebalance": {Kind: actRebalance, CapCPU: 0.5, CapNet: 1 << 20},
		"cap on a drain":     {Kind: actDrain, Broker: &broker, CapCPU: 0.5},
		"parts on a move":    {Kind: actMove, From: []int32{broker}, Brokers: u.others, Parts: []topicParts{{Topic: a, Partitions: pa}}},
		"parts on an undo":   {Kind: actUndo, Job: u.job, Parts: []topicParts{{Topic: a, Partitions: pa}}},
	} {
		if status, out := r.post(planURL, body); status != 200 {
			t.Errorf("%s: %d %.200s", name, status, out)
		}
	}
}

// A job of more partitions than a move may name by hand is taken back in part like any other:
// the partitions of an undo belong to the job, which is its bound. A move keeps its own.
func TestAnUndoOfPartsIsBoundedByItsJobNotByTheMoveLimit(t *testing.T) {
	r := rigWith(t, openCluster)
	n := maxPartsPartitions + 1
	if err := r.sim.TopicCreate(r.ctx, "wide-job", int32(n), 3, nil); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectTopology(r.ctx)
	tp := r.topology().Topic("wide-job")
	if tp == nil || len(tp.Partitions) != n {
		t.Fatalf("topic: %+v", tp)
	}
	// A finished job that moved all of them: recorded as the engine would have left it.
	items := make([]store.MoveItem, 0, n)
	ids := make([]int32, 0, n)
	for _, x := range tp.Partitions {
		before := slices.Clone(x.Replicas)
		slices.Reverse(before)
		items = append(items, store.MoveItem{Topic: "wide-job", Partition: x.ID, Before: before, After: slices.Clone(x.Replicas)})
		ids = append(ids, x.ID)
	}
	st := r.server.Store()
	job, err := st.CreateMoveJob(r.ctx, store.MoveJob{Cluster: "demo", Kind: actMove, Target: "wide-job", Rate: defaultRate}, items)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetMoveItems(r.ctx, job, items, store.ItemDone); err != nil {
		t.Fatal(err)
	}
	if err := st.SetMoveState(r.ctx, job, store.MoveDone, ""); err != nil {
		t.Fatal(err)
	}

	all := actionBody{Kind: actUndo, Job: job, Parts: []topicParts{{Topic: "wide-job", Partitions: ids}}}
	status, out := r.post(planURL, all)
	if status != 200 {
		t.Fatalf("every partition of a job of %d: %d %.300s", n, status, out)
	}
	var p planIn
	if err := json.Unmarshal(out, &p); err != nil {
		t.Fatal(err)
	}
	if got := p.view(t).Partitions; got != n {
		t.Errorf("the plan takes back %d partitions, want %d", got, n)
	}
	// What the job did not move is still refused, the bound being the job.
	if status, out := r.post(planURL, actionBody{Kind: actUndo, Job: job, Parts: []topicParts{{Topic: "wide-job", Partitions: []int32{int32(n)}}}}); status != 400 {
		t.Errorf("a partition outside the job: %d %.200s", status, out)
	}
	// A move keeps its bound.
	holder := tp.Partitions[0].Replicas[0]
	var others []int32
	for _, b := range r.topology().Brokers {
		if b.ID != holder {
			others = append(others, b.ID)
		}
	}
	move := actionBody{Kind: actMove, From: []int32{holder}, Brokers: others, Parts: []topicParts{{Topic: "wide-job", Partitions: ids}}}
	if status, out := r.post(planURL, move); status != 400 || !strings.Contains(string(out), fmt.Sprint(maxPartsPartitions)) {
		t.Errorf("a move of %d partitions: %d %.200s, want the bound of %d", n, status, out, maxPartsPartitions)
	}
}

// The reading that fills the form of a partial undo is an operator's, as the form is: it reads
// the whole topology for a job of any size, which a reader has no use for.
func TestTheUndoableReadingIsForAnOperator(t *testing.T) {
	r := newRolesRig(t)
	alice := r.must("alice", ldaptest.AlicePassword)
	// Alice is a reader of b and an operator of a.
	if status, out := alice.do("GET", "/api/v1/clusters/b/moves/1/undoable", nil); status != 403 {
		t.Errorf("a reader: %d %.200s", status, out)
	}
	if status, out := alice.do("GET", "/api/v1/clusters/a/moves/1/undoable", nil); status != 404 {
		t.Errorf("an operator, unknown job: %d %.200s", status, out)
	}
}
