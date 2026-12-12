package clusters

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"

	"koncierge/internal/diag"
	"koncierge/internal/moves"
	"koncierge/internal/replay"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// writesSeen counts what a job writes to the brokers through the source it was given.
type writesSeen struct {
	source.Source
	n atomic.Int64
}

func (s *writesSeen) ThrottleBrokers(ctx context.Context, brokers []int32, rate int64) error {
	s.n.Add(1)
	return s.Source.ThrottleBrokers(ctx, brokers, rate)
}

func (s *writesSeen) ThrottleTopics(ctx context.Context, topics map[string]source.TopicThrottle) error {
	s.n.Add(1)
	return s.Source.ThrottleTopics(ctx, topics)
}

func (s *writesSeen) ReplicasMove(ctx context.Context, m []source.Move) (map[source.PartitionRef]error, error) {
	s.n.Add(1)
	return s.Source.ReplicasMove(ctx, m)
}

func (s *writesSeen) LeadersElect(ctx context.Context, p []source.PartitionRef) (map[source.PartitionRef]error, error) {
	s.n.Add(1)
	return s.Source.LeadersElect(ctx, p)
}

// A job of moves that runs is paused, with the reason cluster_changed, when the address answers for another
// cluster: no lot, no throttle goes to it, and what was moving is not taken for done. It stays in pause while the
// state lasts (the resume is refused), and goes on when the first cluster is back.
func TestAMoveInProgressPausesWhenTheClusterChanged(t *testing.T) {
	r := rigWith(t, openCluster)
	src := answeringFor(r.c, "first")
	r.run(4)
	seen := &writesSeen{Source: r.c.src.(*idSim).Source}
	r.c.moves = moves.New("demo", seen, r.server.Store(), func() *source.Topology { return r.c.coll.Latest().Topology }, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.c.moves.GuardChange(r.c.changedNow)

	broker := r.topology().Brokers[0].ID
	id := r.startJob(actionBody{Kind: actDrain, Broker: &broker})
	if err := r.c.moves.Step(r.ctx); err != nil {
		t.Fatal(err)
	}
	job := func() store.MoveJob {
		t.Helper()
		j, err := r.server.Store().MoveJobByID(r.ctx, "demo", id)
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	before := job()
	if before.State != store.MoveRunning || seen.n.Load() == 0 {
		t.Fatalf("the job before: %+v, %d writes", before, seen.n.Load())
	}

	src.set("second")
	r.run(2)
	if r.c.coll.ClusterChange() == nil {
		t.Fatal("the state is not held")
	}
	writes := seen.n.Load()
	for range 3 {
		r.clk.Advance(moves.Every)
		if err := r.c.moves.Step(r.ctx); err != nil {
			t.Fatal(err)
		}
	}
	after := job()
	if after.State != store.MovePaused || after.Reason != moves.ReasonClusterChanged {
		t.Fatalf("the job: %s %q", after.State, after.Reason)
	}
	if seen.n.Load() != writes {
		t.Errorf("%d writes went to the second cluster", seen.n.Load()-writes)
	}
	if after.Counts[store.ItemMoving] != before.Counts[store.ItemMoving] || after.Counts[store.ItemDone] != before.Counts[store.ItemDone] {
		t.Errorf("what was moving was settled on the other cluster: %v then %v", before.Counts, after.Counts)
	}
	// The reason is where the reasons of a pause are told.
	if is := r.moveIssue(); is == nil || is.Subject != moves.ReasonClusterChanged {
		t.Errorf("the problem of the pause: %+v", is)
	}
	if status, out := r.post(fmt.Sprintf("/api/v1/clusters/demo/moves/%d/resume", id), nil); status != 409 || !strings.Contains(string(out), "cluster_changed") {
		t.Errorf("resume: %d %s", status, out)
	}

	src.set("first")
	r.run(2)
	if status, out := r.post(fmt.Sprintf("/api/v1/clusters/demo/moves/%d/resume", id), nil); status != 204 {
		t.Fatalf("resume once back: %d %s", status, out)
	}
	if j := r.finish(id); j.State != store.MoveDone {
		t.Errorf("the job once back: %+v", j)
	}
}

// moveIssue gives the problem of the job of moves in pause, if it is told.
func (r *rig) moveIssue() *diag.Issue {
	r.t.Helper()
	var out issuesOut
	r.get("/api/v1/clusters/demo/issues", &out)
	return issue(out, "move_paused")
}

// A replay that runs is paused, with the reason cluster_changed, when its cluster, on the real client, is replaced at
// its address by another with another id: not one message goes to the second cluster, whose copy of the target topic
// stays empty. The same when the cluster that the replay writes to is the one that changed.
func TestAReplayInProgressPausesWhenTheClusterChanged(t *testing.T) {
	r, first := replayRig(t, "", kfake.ClusterID("first-cluster"))
	fill(t, first, "t", 3, 40)
	if err := r.c.src.TopicCreate(r.ctx, "t-again", 3, 1, nil); err != nil {
		t.Fatal(err)
	}
	r.run(4)
	if kept, _ := r.c.hist.KafkaID(r.ctx); kept != "first-cluster" {
		t.Fatalf("the id kept: %q", kept)
	}
	body := actionBody{Kind: actTopicReplay, Topic: "t", Target: "t-again"}
	id := r.startReplay(body)
	if worked, err := r.c.replays.Step(r.ctx); err != nil || !worked {
		t.Fatalf("a first lot: %v %v", worked, err)
	}
	was := r.replayJob(id)
	if was.State != store.ReplayRunning || was.DoneMessages == 0 || was.DoneMessages >= was.Messages {
		t.Fatalf("the job before: %+v", was)
	}

	var port int
	addr := first.ListenAddrs()[0]
	if _, err := fmt.Sscanf(addr[strings.LastIndex(addr, ":"):], ":%d", &port); err != nil {
		t.Fatal(err)
	}
	first.Close()
	second, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.Ports(port), kfake.ClusterID("second-cluster"), kfake.SeedTopics(3, "t", "t-again"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(second.Close)
	fill(t, second, "t", 3, 40)
	for deadline := time.Now().Add(30 * time.Second); r.c.coll.ClusterChange() == nil; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the collector does not see the other cluster")
		}
		r.c.coll.CollectTopology(r.ctx)
	}

	if worked, err := r.c.replays.Step(r.ctx); err != nil || worked {
		t.Errorf("a step on the second cluster: %v %v", worked, err)
	}
	job := r.replayJob(id)
	if job.State != store.ReplayPaused || job.Reason != replay.ReasonClusterChanged || job.DoneMessages != was.DoneMessages {
		t.Fatalf("the job: %s %q %d messages (%d before)", job.State, job.Reason, job.DoneMessages, was.DoneMessages)
	}
	for p := range int32(3) {
		if got := r.log("t-again", p); len(got) != 0 {
			t.Errorf("t-again/%d of the second cluster holds %d messages", p, len(got))
		}
	}
	var out issuesOut
	r.get("/api/v1/clusters/demo/issues", &out)
	if is := issue(out, "replay_paused"); is == nil || is.Subject != replay.ReasonClusterChanged {
		t.Errorf("the problem of the pause: %+v", out.Items)
	}
}

// A replay to another cluster is paused too when the cluster it writes to is the one that changed, though its own
// cluster has not: nothing goes to the target.
func TestAReplayToAnotherClusterPausesWhenTheTargetChanged(t *testing.T) {
	r := newCrossRig(t, crossOpts{})
	fill(t, r.fa, "t", 3, 10)
	src := answeringFor(r.b, "first")
	r.b.coll.CollectTopology(r.ctx)
	id := r.started(r.olga, "a", replayBody("t-in", "b"))

	src.set("second")
	r.b.coll.CollectTopology(r.ctx)
	if r.b.coll.ClusterChange() == nil {
		t.Fatal("the state is not held")
	}
	if worked, err := r.a.replays.Step(r.ctx); err != nil || worked {
		t.Errorf("a step: %v %v", worked, err)
	}
	job, err := r.st.ReplayJobByID(r.ctx, "a", id)
	if err != nil {
		t.Fatal(err)
	}
	if job.State != store.ReplayPaused || job.Reason != replay.ReasonClusterChanged || job.DoneMessages != 0 {
		t.Fatalf("the job: %s %q %d", job.State, job.Reason, job.DoneMessages)
	}
	for p := range int32(3) {
		if got := r.log(r.b, "t-in", p); len(got) != 0 {
			t.Errorf("t-in/%d of b holds %d messages", p, len(got))
		}
	}
}
