package clusters

import (
	"fmt"
	"slices"
	"testing"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// failedJob seeds a finished job of the kind given whose only partition failed: it wanted `after`, it found `before`.
func (r *rig) failedJob(t *testing.T, kind, target string, rate int64, topic string, part int32, before, after []int32, state string) int64 {
	t.Helper()
	st := r.server.Store()
	id, err := st.CreateMoveJob(r.ctx, store.MoveJob{Cluster: "demo", Kind: kind, Target: target, Actor: "alice", Rate: rate},
		[]store.MoveItem{{Topic: topic, Partition: part, Before: before, After: after, Bytes: 1}})
	if err != nil {
		t.Fatal(err)
	}
	items, _ := st.MoveItems(r.ctx, id, "", 10, 0)
	if err := st.SetMoveItems(r.ctx, id, items, store.ItemFailed); err != nil {
		t.Fatal(err)
	}
	if err := st.SetMoveState(r.ctx, id, state, ""); err != nil {
		t.Fatal(err)
	}
	return id
}

// swapped gives the replicas of a partition with its first one replaced by a broker of the same rack that it does not hold.
func swapped(topo *source.Topology, x source.Partition) []int32 {
	out := slices.Clone(x.Replicas)
	for _, b := range topo.Brokers {
		if !slices.Contains(x.Replicas, b.ID) && b.Rack == rackIn(topo, x.Replicas[0]) {
			out[0] = b.ID
			break
		}
	}
	return out
}

// A retry moves what a finished job failed to where it wanted it, as an ordinary job whose target names the first.
func TestARetryRunsAgainWhatAJobFailed(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	tp := firstTopic(t, topo)
	x := tp.Partitions[0]
	want := swapped(topo, x)
	id := r.failedJob(t, actMove, tp.Name, 5<<20, tp.Name, x.ID, x.Replicas, want, store.MoveDone)
	body := actionBody{Kind: actRetry, Job: id}
	p := r.plan(body)
	v := p.view(t)
	if len(p.Blockers) != 0 || v.Partitions != 1 || !slices.Equal(v.Moves[0].To, want) || p.Target != fmt.Sprintf("job:%d", id) || p.Destructive {
		t.Fatalf("blockers %+v, warnings %+v, target %q, moves %+v", p.Blockers, p.Warnings, p.Target, v.Moves)
	}
	again := r.finish(r.startJob(body))
	if again.State != store.MoveDone || again.Kind != actRetry || again.Target != fmt.Sprintf("job:%d", id) || again.Rate != 5<<20 {
		t.Fatalf("the retry takes the rate of the job: %+v", again)
	}
	if got := r.topology().Topic(tp.Name).Partitions[0].Replicas; !slices.Equal(got, want) {
		t.Errorf("replicas %v, wanted %v", got, want)
	}
	// Run: the partition is where the job wanted it.
	if p := r.plan(body); !p.warns("retry_already") || !p.blockedBy("no_change") {
		t.Errorf("blockers %+v, warnings %+v", p.Blockers, p.Warnings)
	}
}

func TestARetryNeedsAFinishedJobWithFailures(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	tp := firstTopic(t, topo)
	x := tp.Partitions[0]
	if status, _ := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actRetry, Job: 999}); status != 404 {
		t.Errorf("unknown job: %d", status)
	}
	// A job without a failure: nothing to retry.
	moved := r.finish(r.startJob(actionBody{Kind: actMove, Topic: tp.Name, Partition: &x.ID, From: x.Replicas[:1], Brokers: allBrokers()}))
	if p := r.plan(actionBody{Kind: actRetry, Job: moved.ID}); !p.blockedBy("nothing_to_retry") {
		t.Errorf("%+v", p.Blockers)
	}
	running := r.failedJob(t, actMove, tp.Name, 1<<20, tp.Name, x.ID, x.Replicas, swapped(topo, x), store.MoveRunning)
	if status, _ := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actRetry, Job: running}); status != 400 {
		t.Errorf("a running job: %d", status)
	}
	if status, _ := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actRetry, Job: running, Parts: []topicParts{{Topic: tp.Name, Partitions: []int32{0}}}}); status != 400 {
		t.Errorf("parts: %d", status)
	}
}

// A retry of a drain asks for its number as the drain does; one of a job that is not of replication and resizes is blocked (K-30).
func TestARetryFollowsTheOriginOfItsChain(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	tp := firstTopic(t, topo)
	x := tp.Partitions[0]
	want := swapped(topo, x)
	drain := r.failedJob(t, actDrain, "broker:1", 1<<20, tp.Name, x.ID, x.Replicas, want, store.MoveDone)
	if p := r.plan(actionBody{Kind: actRetry, Job: drain}); !p.Destructive || p.Confirm != fmt.Sprint(drain) {
		t.Errorf("%+v", p)
	}
	grown := append(slices.Clone(x.Replicas), want[0])
	move := r.failedJob(t, actMove, tp.Name, 1<<20, tp.Name, x.ID, x.Replicas, grown, store.MoveDone)
	if p := r.plan(actionBody{Kind: actRetry, Job: move}); !p.blockedBy("rf_change") {
		t.Errorf("a retry that resizes, from a move: %+v", p.Blockers)
	}
	repl := r.failedJob(t, actReplication, tp.Name, 1<<20, tp.Name, x.ID, x.Replicas, grown, store.MoveDone)
	if p := r.plan(actionBody{Kind: actRetry, Job: repl}); p.blockedBy("rf_change") || p.Destructive {
		t.Errorf("a retry that resizes, from a replication: %+v", p)
	}
}
