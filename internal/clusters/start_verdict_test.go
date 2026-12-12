package clusters

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/moves"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// watched is a source that counts what the jobs of moves and of replays do to the cluster: the writes, and the readings
// that only a job makes. It answers for the id that the test says.
type watched struct {
	*idSim
	mu     sync.Mutex
	writes int
	reads  int
}

func (s *watched) write() { s.mu.Lock(); s.writes++; s.mu.Unlock() }
func (s *watched) read()  { s.mu.Lock(); s.reads++; s.mu.Unlock() }
func (s *watched) counts() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writes, s.reads
}

func (s *watched) ThrottleBrokers(ctx context.Context, b []int32, rate int64) error {
	s.write()
	return s.Source.ThrottleBrokers(ctx, b, rate)
}

func (s *watched) ThrottleTopics(ctx context.Context, t map[string]source.TopicThrottle) error {
	s.write()
	return s.Source.ThrottleTopics(ctx, t)
}

func (s *watched) ReplicasMove(ctx context.Context, m []source.Move) (map[source.PartitionRef]error, error) {
	s.write()
	return s.Source.ReplicasMove(ctx, m)
}

func (s *watched) ReplicasCancel(ctx context.Context, p []source.PartitionRef) (map[source.PartitionRef]error, error) {
	s.write()
	return s.Source.ReplicasCancel(ctx, p)
}

func (s *watched) LeadersElect(ctx context.Context, p []source.PartitionRef) (map[source.PartitionRef]error, error) {
	s.write()
	return s.Source.LeadersElect(ctx, p)
}

func (s *watched) ProduceBatch(ctx context.Context, topic string, recs []source.Record) error {
	s.write()
	return s.Source.ProduceBatch(ctx, topic, recs)
}

func (s *watched) Produce(ctx context.Context, topic string, rec source.Record) (int32, int64, error) {
	s.write()
	return s.Source.Produce(ctx, topic, rec)
}

func (s *watched) ReplicasMoving(ctx context.Context) ([]source.PartitionRef, error) {
	s.read()
	return s.Source.ReplicasMoving(ctx)
}

func (s *watched) StableOffsets(ctx context.Context, topic string) (map[int32]int64, map[int32]int64, error) {
	s.read()
	return s.Source.StableOffsets(ctx, topic)
}

// A restart on an address that has not said yet which cluster it answers for (constat 4 of the review): the history keeps
// an id, a job of moves is closing and a replay runs, and the collector, new, has not had a verdict of its guard. Nothing
// is done to the cluster, nothing is read by the jobs, no job is paused, and the routes that write answer as for a cluster
// that has not been read. At the first verdict: the same cluster, and the jobs go on; another one, and they are paused or
// wait as ever, and nothing is written.
func TestNothingIsDoneToTheClusterBeforeTheFirstVerdictOfARestart(t *testing.T) {
	for _, tc := range []struct {
		name    string
		another bool
	}{{"the same cluster", false}, {"another cluster", true}} {
		t.Run(tc.name, func(t *testing.T) {
			k := openAndBusy(t, false)
			c, ctx := k.c, context.Background()
			kept, err := c.hist.KafkaID(ctx)
			if err != nil || kept == "" {
				t.Fatalf("the history keeps no id: %q %v", kept, err)
			}
			if status, out := k.alice.do("POST", k.url("moves", k.move, "cancel"), none); status != 204 {
				t.Fatalf("cancel: %d %s", status, out)
			}
			if j, err := k.rr.st.MoveJobByID(ctx, "a", k.move); err != nil || j.State != store.MoveCancelling {
				t.Fatalf("the job of moves is not closing: %+v %v", j, err)
			}

			// The restart: a collector that has told nothing yet, on an address that answers for the cluster of the test.
			id := kept
			if tc.another {
				id = "second"
			}
			rec := &watched{idSim: &idSim{Source: c.src, id: id}}
			c.src = rec
			c.coll = collector.New(c.Cfg, rec, c.hist, collector.Options{Clock: c.clk})
			k.rr.reg.runMoves(k.rr.st)
			k.rr.reg.runReplays(k.rr.st)
			if !c.coll.AwaitingVerdict(ctx) {
				t.Fatal("a restart on a history that keeps an id is not awaiting a verdict")
			}

			// Before the first verdict.
			for range 3 {
				if err := c.moves.Step(ctx); err != nil {
					t.Fatal(err)
				}
				if _, err := c.replays.Step(ctx); err != nil {
					t.Fatal(err)
				}
				c.clk.(interface{ Advance(time.Duration) }).Advance(moves.Every)
			}
			if w, r := rec.counts(); w != 0 || r != 0 {
				t.Errorf("before the first verdict the jobs wrote %d times and read %d times", w, r)
			}
			if j, _ := k.rr.st.MoveJobByID(ctx, "a", k.move); j.State != store.MoveCancelling || j.Reason != "" {
				t.Errorf("the job of moves before the first verdict: %+v", j)
			}
			if j, _ := k.rr.st.ReplayJobByID(ctx, "a", k.replay); j.State != store.ReplayRunning || j.Reason != "" {
				t.Errorf("the replay before the first verdict: %+v", j)
			}
			for _, u := range []string{k.url("moves", k.move, "pause"), k.url("moves", k.move, "cancel"), k.url("replays", k.replay, "pause"), k.url("replays", k.replay, "cancel")} {
				if status, out := k.alice.do("POST", u, none); status != 503 || !strings.Contains(out, "no_reading") {
					t.Errorf("%s before the first verdict: %d %s", u, status, out)
				}
			}
			if status, out := k.alice.do("POST", "/api/v1/clusters/a/actions/plan", actionBody{Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 1}); status != 503 || !strings.Contains(out, "no_reading") {
				t.Errorf("a plan before the first verdict: %d %s", status, out)
			}

			// The first verdict.
			c.coll.CollectTopology(ctx)
			if c.coll.AwaitingVerdict(ctx) {
				t.Fatal("still awaiting after a cycle that read the id")
			}
			if tc.another {
				if c.coll.ClusterChange() == nil {
					t.Fatal("the state is not held")
				}
				for range 3 {
					c.moves.Step(ctx)
					c.replays.Step(ctx)
				}
				if w, _ := rec.counts(); w != 0 {
					t.Errorf("the jobs wrote %d times to another cluster", w)
				}
				if j, _ := k.rr.st.MoveJobByID(ctx, "a", k.move); j.State != store.MoveCancelling {
					t.Errorf("the job of moves: %+v", j)
				}
				if j, _ := k.rr.st.ReplayJobByID(ctx, "a", k.replay); j.State != store.ReplayPaused || j.Reason != "cluster_changed" {
					t.Errorf("the replay: %+v", j)
				}
				status, out := k.alice.do("POST", k.url("moves", k.move, "cancel"), none)
				wantChanged(t, "cancel", status, []byte(out))
				return
			}
			if c.coll.ClusterChange() != nil {
				t.Fatalf("the same cluster is in the state: %+v", c.coll.ClusterChange())
			}
			k.ends(t)
			if w, _ := rec.counts(); w == 0 {
				t.Error("the job that was closing wrote nothing once the verdict was the same cluster")
			}
			if j, _ := k.rr.st.MoveJobByID(ctx, "a", k.move); j.State != store.MoveCancelled {
				t.Errorf("the job of moves after the verdict: %+v", j)
			}
			for range 200 {
				if worked, err := c.replays.Step(ctx); err != nil || !worked {
					break
				}
			}
			if j, _ := k.rr.st.ReplayJobByID(ctx, "a", k.replay); j.State != store.ReplayDone {
				t.Errorf("the replay after the verdict: %+v", j)
			}
		})
	}
}

// Without an id kept (a first contact) nothing waits: the jobs and the routes are not held back, since the first capture
// is what defines the id.
func TestNothingWaitsOnAFirstContact(t *testing.T) {
	r := newRig(t)
	if r.c.awaiting() || r.c.unconfirmed() != nil {
		t.Error("a cluster whose history keeps no id awaits a verdict")
	}
}
