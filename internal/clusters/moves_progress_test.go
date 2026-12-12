package clusters

import (
	"fmt"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/moves"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// watched puts a counter of every call to the source between the cluster and what holds its source (the actions, the collection and
// the runner of the moves, rebuilt on it), before a job exists, and gives the counter.
func (r *rig) watched() *atomic.Int32 {
	asked := &atomic.Int32{}
	src := askedSource{r.c.src, asked}
	r.c.src = src
	r.c.coll.SetSource(src)
	r.c.moves = moves.New("demo", src, r.server.Store(), func() *source.Topology { return r.c.coll.Latest().Topology }, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.c.moves.GuardChange(r.c.changedNow)
	r.c.moves.GuardStart(r.c.awaiting)
	r.c.moves.MeasureEnd(r.c.measureEnd)
	return asked
}

// slowJob starts a move of one partition at a throttle that keeps it going, and steps it as the loop does, a capture each time.
func (r *rig) slowJob(rate int64, steps int) int64 {
	r.t.Helper()
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	// The largest partition: a copy that lasts at a slow throttle.
	var tp *source.Topic
	var part source.Partition
	var most int64
	for _, rs := range topo.ReplicaSizes {
		if t := topo.Topic(rs.Topic); t != nil && !t.Internal && rs.Size > most {
			for _, p := range t.Partitions {
				if p.ID == rs.Partition && len(p.Replicas) > 0 && p.Replicas[0] == rs.Broker {
					tp, part, most = t, p, rs.Size
				}
			}
		}
	}
	r.t.Logf("the partition moved: %s/%d, %d bytes", tp.Name, part.ID, most)
	before := part.Replicas
	var target []int32
	for _, b := range topo.Brokers {
		if b.ID != before[0] {
			target = append(target, b.ID)
		}
	}
	id := r.startJob(actionBody{Kind: actMove, Topic: tp.Name, Partition: &part.ID, From: before[:1], Brokers: target, Rate: rate})
	for range steps {
		r.clk.Advance(moves.Every * 6) // a reading of the sizes of every capture, 30 s apart as on a cluster
		r.c.coll.CollectTopology(r.ctx)
		if err := r.c.moves.Step(r.ctx); err != nil {
			r.t.Fatal(err)
		}
	}
	return id
}

func TestMoveProgressOfAJobOnTheSimulator(t *testing.T) {
	r := rigWith(t, openCluster)
	asked := r.watched()
	id := r.slowJob(100_000, 8)
	if asked.Load() == 0 {
		t.Fatal("the counter sees nothing of the job that reads and writes the cluster")
	}
	asked.Store(0) // what the job and the collection asked is theirs; the routes are what is counted
	var page struct {
		Job      store.MoveJob `json:"job"`
		Items    []moveItemOut `json:"items"`
		Progress *MoveProgress `json:"progress"`
	}
	if st := r.get("/api/v1/clusters/demo/moves/"+fmt.Sprint(id), &page); st != 200 || page.Progress == nil {
		t.Fatalf("%d %+v", st, page)
	}
	p := page.Progress
	if !page.Job.Active() || p.ToCopy <= 0 || p.Copied <= 0 || p.Copied > p.ToCopy || !p.BytesKnown || p.Throttle != 100_000 {
		t.Errorf("progress: %+v", p.Progress)
	}
	if len(p.Samples) < 5 || p.CaptureAt == 0 || p.SizesAt == 0 {
		t.Errorf("readings: %d, dates %d %d", len(p.Samples), p.CaptureAt, p.SizesAt)
	}
	if p.ETA == nil || p.ETA.State != moves.ETARunning || p.ETA.Rate <= 0 || p.ETA.EndMs <= r.clk.Now().UnixMilli() || p.ETA.Receivers == 0 {
		t.Errorf("eta: %+v", p.ETA)
	}
	var copied *int64
	for _, it := range page.Items {
		if it.State == store.ItemMoving {
			copied = it.Copied
		}
	}
	if copied == nil || *copied <= 0 || *copied > p.ToCopy {
		t.Errorf("partition in progress without its copied bytes: %+v", page.Items)
	}
	var list struct {
		Items []moveJobOut `json:"items"`
	}
	if st := r.get("/api/v1/clusters/demo/moves", &list); st != 200 || len(list.Items) != 1 || list.Items[0].ETA == nil || list.Items[0].ETA.EndMs != p.ETA.EndMs {
		t.Errorf("list: %d %+v", st, list)
	}
	if n := asked.Load(); n != 0 {
		t.Errorf("the routes asked the cluster %d times", n)
	}
	// A job that ended has no estimate, and its figures are those of its end.
	r.c.moves.SetRate(r.ctx, "alice", id, 1<<30)
	done := r.finish(id)
	page = struct {
		Job      store.MoveJob `json:"job"`
		Items    []moveItemOut `json:"items"`
		Progress *MoveProgress `json:"progress"`
	}{}
	if st := r.get("/api/v1/clusters/demo/moves/"+fmt.Sprint(id), &page); st != 200 || done.State != store.MoveDone || page.Progress.ETA != nil || page.Progress.Copied != page.Progress.ToCopy {
		t.Errorf("after the end: %d %+v", st, page.Progress)
	}
	var after struct {
		Items []moveJobOut `json:"items"`
	}
	if st := r.get("/api/v1/clusters/demo/moves", &after); st != 200 || after.Items[0].ETA != nil {
		t.Errorf("list after the end: %+v", after)
	}
}

type summaryPage struct {
	Summary *moveSummary `json:"summary"`
}

func (r *rig) summaryOf(id int64) *moveSummary {
	r.t.Helper()
	var page summaryPage
	if st := r.get("/api/v1/clusters/demo/moves/"+fmt.Sprint(id), &page); st != 200 {
		r.t.Fatalf("status %d", st)
	}
	return page.Summary
}

// A job that is done says how long it took, how long it ran and its speed; a job that is not over says nothing of the kind.
func TestMoveSummaryOfAJobDone(t *testing.T) {
	r := rigWith(t, openCluster)
	id := r.slowJob(100_000, 6)
	if s := r.summaryOf(id); s != nil {
		t.Errorf("a job that is not over has a summary: %+v", s)
	}
	r.c.moves.SetRate(r.ctx, "alice", id, 1<<30)
	r.finish(id)
	s := r.summaryOf(id)
	if s == nil || s.DurationMs <= 0 || s.RunningMs <= 0 || s.RunningMs > s.DurationMs || s.RatePerReceiver <= 0 || s.Criteria != nil {
		t.Errorf("summary: %+v", s)
	}
}

// A job of before the readings has no speed to tell, and still a duration.
func TestMoveSummaryWithoutReadings(t *testing.T) {
	r := rigWith(t, openCluster)
	id, err := r.server.Store().CreateMoveJob(r.ctx, store.MoveJob{Cluster: "demo", Kind: "placement.move", Target: "t", Actor: "alice", Rate: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Hour)
	if err := r.server.Store().SetMoveState(r.ctx, id, store.MoveDone, ""); err != nil {
		t.Fatal(err)
	}
	s := r.summaryOf(id)
	if s == nil || s.DurationMs != time.Hour.Milliseconds() || s.RunningMs != s.DurationMs || s.RatePerReceiver != 0 || s.HeldShare != 0 {
		t.Errorf("summary: %+v", s)
	}
}

// A partial rebalance says what is left to even out: the spread of each criterion over its part, above its tolerance.
func TestMoveSummaryOfAPartialRebalanceSaysTheSpreadLeft(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	was := rebalanceLimit
	t.Cleanup(func() { rebalanceLimit = was })
	rebalanceLimit = 1
	body := actionBody{Kind: actRebalance, Criteria: tight}
	if r.plan(body).blockedBy("no_change") {
		t.Skip("the simulated cluster is balanced")
	}
	id := r.startJob(body)
	r.c.moves.SetRate(r.ctx, "alice", id, 1<<30)
	r.finish(id)
	r.c.coll.CollectTopology(r.ctx)
	s := r.summaryOf(id)
	if s == nil || len(s.Criteria) != 2 || s.Criteria[0].Name != "disk" || s.Criteria[0].Tolerance != 1 {
		t.Fatalf("summary: %+v", s)
	}
	over := false
	for _, c := range s.Criteria {
		over = over || c.Spread > c.Tolerance
	}
	if !over {
		t.Errorf("a plan of one partition leaves nothing above 1 %%: %+v", s.Criteria)
	}
}

// The spreads left on the criteria are those measured when the job ended: what the cluster becomes afterwards does not move them,
// and the next plan stays offered. A job whose line of the audit is gone says the spreads of today, and withdraws the next plan
// once another job has run.
func TestMoveSummaryKeepsTheSpreadsOfTheEnd(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	was := rebalanceLimit
	t.Cleanup(func() { rebalanceLimit = was })
	rebalanceLimit = 1
	body := actionBody{Kind: actRebalance, Criteria: tight}
	if r.plan(body).blockedBy("no_change") {
		t.Skip("the simulated cluster is balanced")
	}
	id := r.startJob(body)
	r.c.moves.SetRate(r.ctx, "alice", id, 1<<30)
	r.finish(id)
	r.c.coll.CollectTopology(r.ctx)
	s := r.summaryOf(id)
	if s == nil || len(s.Criteria) != 2 || s.CriteriaAt == 0 || s.CriteriaToday || s.NoNext || s.Gone != "" {
		t.Fatalf("at the end: %+v", s)
	}
	kept := *s
	// Another job changes the cluster afterwards; what the first one left stays what it was.
	other := r.slowJob(100_000, 2)
	r.c.moves.SetRate(r.ctx, "alice", other, 1<<30)
	r.finish(other)
	r.c.coll.CollectTopology(r.ctx)
	if s = r.summaryOf(id); s == nil || s.CriteriaToday || s.NoNext || s.CriteriaAt != kept.CriteriaAt || len(s.Criteria) != len(kept.Criteria) || s.Criteria[0] != kept.Criteria[0] || s.Criteria[1] != kept.Criteria[1] {
		t.Errorf("after another job: %+v, at its end %+v", s, kept)
	}
	// Without the line of the audit: today's, said so, and no next plan since another job ran.
	if _, err := r.server.Store().Meta.ExecContext(r.ctx, `DELETE FROM audit WHERE action = 'move.done' AND target = ?`, fmt.Sprintf("demo/%d", id)); err != nil {
		t.Fatal(err)
	}
	if s = r.summaryOf(id); s == nil || !s.CriteriaToday || !s.NoNext || len(s.Criteria) != 2 {
		t.Errorf("without the end: %+v", s)
	}
}

// A family, a team or topics that the cluster no longer has are said gone: nothing is measured on the cluster whole in their place.
func TestMoveSummaryOfAPartThatIsGone(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	for want, within := range map[string]placementScope{
		"family": {Family: "ghost"},
		"team":   {Team: "ghost"},
		"topics": {Topics: []string{"ghost-topic"}},
	} {
		raw := requestOf(actionBody{Kind: actRebalance, Criteria: tight, Within: &within}, 1)
		id, err := r.server.Store().CreateMoveJob(r.ctx, store.MoveJob{Cluster: "demo", Kind: actRebalance, Target: "x", Actor: "alice", Rate: 1, Request: raw, Partial: true}, nil)
		if err != nil {
			t.Fatal(err)
		}
		r.clk.Advance(time.Minute)
		if err := r.server.Store().SetMoveState(r.ctx, id, store.MoveDone, ""); err != nil {
			t.Fatal(err)
		}
		if s := r.summaryOf(id); s == nil || s.Gone != want || !s.NoNext || len(s.Criteria) != 0 {
			t.Errorf("%s gone: %+v", want, s)
		}
	}
}
