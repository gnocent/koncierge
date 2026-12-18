package clusters

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"testing"
	"time"

	"koncierge/internal/moves"
	"koncierge/internal/placement"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// orderOf gives the replicas of every partition, as the cluster has them now.
func (r *rig) orderOf() map[string][]int32 {
	r.t.Helper()
	out := map[string][]int32{}
	for _, tp := range r.topology().Topics {
		for _, x := range tp.Partitions {
			out[fmt.Sprintf("%s/%d", tp.Name, x.ID)] = slices.Clone(x.Replicas)
		}
	}
	return out
}

// copyOf gives a topology that can be changed without touching the capture.
func copyOf(t *testing.T, topo *source.Topology) *source.Topology {
	t.Helper()
	raw, err := json.Marshal(topo)
	if err != nil {
		t.Fatal(err)
	}
	var out source.Topology
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return &out
}

func (r *rig) jobState(id int64) store.MoveJob {
	r.t.Helper()
	j, err := r.server.Store().MoveJobByID(r.ctx, "demo", id)
	if err != nil {
		r.t.Fatal(err)
	}
	return j
}

// demoteSeen previews a demotion of the first broker and gives its body, its preview and the broker.
func demoteSeen(r *rig) (actionBody, planIn, int32) {
	r.c.coll.CollectTopology(r.ctx)
	away := r.topology().Brokers[0].ID
	body := actionBody{Kind: actLeaders, Away: []int32{away}}
	return body, r.plan(body), away
}

// replanSeen computes the demotion again on another reading of the cluster, with the fingerprint of the plan seen.
func replanSeen(t *testing.T, r *rig, body actionBody, seen planIn, topo *source.Topology) (placementView, *prepared) {
	t.Helper()
	body.seen = seen.Fingerprint
	p, err := planDemote(r.ctx, r.c, topo, body)
	if err != nil {
		t.Fatal(err)
	}
	var v placementView
	if err := json.Unmarshal(jsonOf(t, p.plan.After), &v); err != nil {
		t.Fatal(err)
	}
	return v, p
}

func jsonOf(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// A plan gone stale: the partition whose new first replica has left the ISR since the preview is left and counted, and the
// others run as they were seen.
func TestDemoteRunStalePlanLeavesWhatTheISRNoLongerAllows(t *testing.T) {
	r := rigWith(t, openCluster)
	body, seen, _ := demoteSeen(r)
	v := seen.view(t)
	first := v.Moves[0]
	topo := copyOf(t, r.topology())
	for i := range topo.Topics {
		for j := range topo.Topics[i].Partitions {
			x := &topo.Topics[i].Partitions[j]
			if topo.Topics[i].Name == first.Topic && x.ID == first.Partition {
				x.ISR = slices.DeleteFunc(slices.Clone(x.ISR), func(b int32) bool { return b == first.To[0] })
			}
		}
	}
	now, p := replanSeen(t, r, body, seen, topo)
	// The fingerprint is that of the plan seen: a partition left out of the run does not make the plan stale.
	_, same := replanSeen(t, r, body, seen, copyOf(t, r.topology()))
	if string(jsonOf(t, p.basis)) != string(jsonOf(t, same.basis)) {
		t.Error("the basis of the plan changes when the ISR no longer allows a partition: the execution answers plan_stale")
	}
	if now.Partitions != v.Partitions-1 {
		t.Errorf("the plan seen had %d partitions, the run keeps %d: one is left", v.Partitions, now.Partitions)
	}
	leftBefore := 0
	for _, n := range seen.Warnings {
		if n.Code == "demote_left" {
			leftBefore, _ = strconv.Atoi(n.Detail)
		}
	}
	if want := strconv.Itoa(leftBefore + 1); !slices.ContainsFunc(p.plan.Warnings, func(n note) bool { return n.Code == "demote_left" && n.Detail == want }) {
		t.Errorf("the partition left is not counted: %+v", p.plan.Warnings)
	}
}

// A partition that the plan did not show, taken by the away broker since, is never added to it.
func TestDemoteRunNeverTakesMorePartitionsThanThePlanSeen(t *testing.T) {
	r := rigWith(t, openCluster)
	body, seen, away := demoteSeen(r)
	v := seen.view(t)
	topo := copyOf(t, r.topology())
	added := 0
	for i := range topo.Topics {
		for j := range topo.Topics[i].Partitions {
			x := &topo.Topics[i].Partitions[j]
			k := slices.Index(x.Replicas, away)
			if k > 0 && x.Leader != away {
				x.Replicas[0], x.Replicas[k] = x.Replicas[k], x.Replicas[0]
				added++
			}
		}
	}
	if added == 0 {
		t.Skip("every partition of the broker is already in the plan")
	}
	if fresh, _ := replanSeen(t, r, body, planIn{}, topo); fresh.Partitions+fresh.Elected <= v.Partitions+v.Elected {
		t.Fatalf("the change of the cluster adds nothing to a new plan: %d", fresh.Partitions)
	}
	now, _ := replanSeen(t, r, body, seen, topo)
	if now.Partitions > v.Partitions || now.Elected > v.Elected {
		t.Errorf("seen %d+%d, run %d+%d", v.Partitions, v.Elected, now.Partitions, now.Elected)
	}
}

// The broker to take the leaders from has gone between the preview and the execution: nothing runs.
func TestDemoteRunRefusesABrokerThatHasGone(t *testing.T) {
	r := rigWith(t, openCluster)
	body, seen, away := demoteSeen(r)
	before := r.orderOf()
	if err := r.c.src.(interface{ BrokerDown(int32) error }).BrokerDown(away); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectTopology(r.ctx)
	if status, out := r.execute(body, seen.Fingerprint, seen.Confirm); status == 200 {
		t.Fatalf("a demotion of a broker gone runs: %s", out)
	}
	if jobs, _ := r.server.Store().MoveJobs(r.ctx, "demo", 10); len(jobs) != 0 {
		t.Errorf("a job was made: %+v", jobs)
	}
	if got := r.orderOf(); !maps.EqualFunc(got, before, slices.Equal) {
		t.Errorf("the orders changed")
	}
	topo := copyOf(t, r.topology())
	topo.Brokers = slices.DeleteFunc(topo.Brokers, func(b source.Broker) bool { return b.ID == away })
	_, p := replanSeen(t, r, body, seen, topo)
	if !hasNote(p.plan.Blockers, "away_broker_unknown") {
		t.Errorf("a broker that is not there is not a blocker: %+v", p.plan.Blockers)
	}
}

// awayOf counts the partitions that the broker still leads or holds first.
func (r *rig) awayOf(away int32) int {
	n := 0
	for _, tp := range r.topology().Topics {
		for _, x := range tp.Partitions {
			if len(x.Replicas) > 1 && (x.Replicas[0] == away || x.Leader == away) {
				n++
			}
		}
	}
	return n
}

// A paused demotion changes nothing, even after Koncierge restarted; resumed, it ends with no leader on the broker.
func TestDemoteRunPausedStaysPausedAcrossARestart(t *testing.T) {
	r := rigWith(t, openCluster)
	body, _, away := demoteSeen(r)
	before := r.orderOf()
	id := r.startJob(body)
	if err := r.c.moves.Pause(r.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	r.c.moves = moves.New("demo", r.c.src, r.server.Store(), func() *source.Topology { return r.c.coll.Latest().Topology }, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for range 3 {
		r.c.coll.CollectTopology(r.ctx)
		if err := r.c.moves.Step(r.ctx); err != nil {
			t.Fatal(err)
		}
		r.clk.Advance(moves.Every)
	}
	if j := r.jobState(id); j.State != store.MovePaused {
		t.Fatalf("after the restart: %+v", j)
	}
	if got := r.orderOf(); !maps.EqualFunc(got, before, slices.Equal) {
		t.Fatal("a paused demotion changed the orders")
	}
	if r.awayOf(away) == 0 {
		t.Fatal("a paused demotion has taken the leaders")
	}
	if err := r.c.moves.Resume(r.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	if j := r.finish(id); j.State != store.MoveDone {
		t.Fatalf("%+v", j)
	}
	if n := r.awayOf(away); n != 0 {
		t.Errorf("%d partitions are still led from %d", n, away)
	}
}

// Koncierge restarted in the middle of the work: half the orders are laid, the rest is pending. The new runner reopens the job,
// which is paused for the restart (nothing goes on by itself); resumed, it lays the rest and ends with no leader on the broker.
func TestDemoteRunGoesOnAfterARestartInTheMiddle(t *testing.T) {
	r := rigWith(t, openCluster)
	body, _, away := demoteSeen(r)
	id := r.startJob(body)
	if err := r.c.moves.Step(r.ctx); err != nil {
		t.Fatal(err)
	}
	// A lot is sent whole: the middle is made by taking half of the orders laid back to what they were, and pending.
	r.c.coll.CollectTopology(r.ctx)
	if err := r.c.moves.Step(r.ctx); err != nil {
		t.Fatal(err)
	}
	done, err := r.server.Store().MoveItems(r.ctx, id, store.ItemDone, 1000, 0)
	if err != nil || len(done) < 2 {
		t.Fatalf("%d items done: %v", len(done), err)
	}
	half := done[:len(done)/2]
	var back []source.Move
	for _, it := range half {
		back = append(back, source.Move{PartitionRef: source.PartitionRef{Topic: it.Topic, Partition: it.Partition}, Replicas: it.Before})
	}
	if _, err := r.c.src.ReplicasMove(r.ctx, back); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(r.server.Store().MarkMoveItems(r.ctx, id, half, store.ReachNone), r.server.Store().SetMoveItems(r.ctx, id, half, store.ItemPending), r.server.Store().SetMoveState(r.ctx, id, store.MoveRunning, "")); err != nil {
		t.Fatal(err)
	}
	laid := r.awayOf(away)
	if laid == 0 {
		t.Fatal("the work is not in the middle: nothing is left to do")
	}
	r.c.moves = moves.New("demo", r.c.src, r.server.Store(), func() *source.Topology { return r.c.coll.Latest().Topology }, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := r.c.moves.Reopen(r.ctx); err != nil {
		t.Fatal(err)
	}
	if j := r.jobState(id); j.State != store.MovePaused || j.Reason != moves.ReasonRestart {
		t.Fatalf("a reopened job is paused for the restart: %+v", j)
	}
	for range 3 {
		r.c.coll.CollectTopology(r.ctx)
		if err := r.c.moves.Step(r.ctx); err != nil {
			t.Fatal(err)
		}
		r.clk.Advance(moves.Every)
	}
	if n := r.awayOf(away); n != laid {
		t.Errorf("the paused job went on by itself: %d led from the broker, %d before", n, laid)
	}
	if err := r.c.moves.Resume(r.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	if j := r.finish(id); j.State != store.MoveDone {
		t.Fatalf("%+v", j)
	}
	if n := r.awayOf(away); n != 0 {
		t.Errorf("%d partitions are still led from %d", n, away)
	}
}

// A cancelled demotion that did not start leaves every order as it was.
func TestDemoteRunCancelledLeavesTheOrders(t *testing.T) {
	r := rigWith(t, openCluster)
	body, _, _ := demoteSeen(r)
	before := r.orderOf()
	id := r.startJob(body)
	if err := r.c.moves.Pause(r.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	if err := r.c.moves.Cancel(r.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	if j := r.finish(id); j.State != store.MoveCancelled {
		t.Fatalf("%+v", j)
	}
	if got := r.orderOf(); !maps.EqualFunc(got, before, slices.Equal) {
		t.Error("a cancelled demotion that did not start changed the orders")
	}
}

// An election runs on the replicas it was planned on: an order that changed since the preview makes the plan seen unusable,
// as it does for a change of order. A leader that moved since (the automatic rebalance of Kafka) is left to the election
// (F3a review 2, N13: this attention changed on purpose).
func TestDemoteRunAnElectionIsKeptOnlyOnTheStateSeen(t *testing.T) {
	pc := placement.Cluster{Partitions: []placement.Partition{{Topic: "t", ID: 0, Replicas: []int32{1, 2, 3}, Leader: 2}}}
	keepPlan("k", "f", keptPlan{elect: []keptElect{{"t", 0, 2, []int32{1, 2, 3}}}})
	if _, ok := planKeptFor("k", "f", pc); !ok {
		t.Fatal("the state seen does not keep the plan")
	}
	for name, change := range map[string]func(p *placement.Partition){
		"replicas": func(p *placement.Partition) { p.Replicas = []int32{2, 1, 3} },
		"moving":   func(p *placement.Partition) { p.Moving = true },
	} {
		c := placement.Cluster{Partitions: slices.Clone(pc.Partitions)}
		c.Partitions[0].Replicas = slices.Clone(c.Partitions[0].Replicas)
		change(&c.Partitions[0])
		if _, ok := planKeptFor("k", "f", c); ok {
			t.Errorf("the election runs though the %s changed since the preview", name)
		}
	}
	// A leader that moved: already first or elsewhere, the plan stays.
	c := placement.Cluster{Partitions: slices.Clone(pc.Partitions)}
	c.Partitions[0].Leader = 1
	if _, ok := planKeptFor("k", "f", c); !ok {
		t.Error("a leader that moved since the preview makes the plan stale")
	}
}

// The journal and the chronicle tell a demotion as a removal of leaders: the audit entry holds the brokers that they leave.
func TestDemoteAuditTellsTheBrokersAway(t *testing.T) {
	r := rigWith(t, openCluster)
	body, seen, away := demoteSeen(r)
	_, p := replanSeen(t, r, body, seen, r.topology())
	got, _ := p.extra["away"].([]int32)
	if len(got) != 1 || got[0] != away {
		t.Fatalf("away of the audit: %v, want [%d]", p.extra["away"], away)
	}
}

// Two previews of one cluster keep their plans apart: the run of the first finds its own plan, not the last one seen.
func TestKeptPlansAreKeptByFingerprint(t *testing.T) {
	pc := placement.Cluster{Partitions: []placement.Partition{{Topic: "t", ID: 0, Replicas: []int32{1, 2, 3}, Leader: 2}}}
	e := []keptElect{{"t", 0, 2, []int32{1, 2, 3}}}
	keepPlan("kept-two", "a", keptPlan{elect: e, partial: true})
	keepPlan("kept-two", "b", keptPlan{elect: e})
	keepPlan("kept-other", "a", keptPlan{elect: e})
	if got, ok := planKeptFor("kept-two", "a", pc); !ok || !got.partial || got.fingerprint != "a" {
		t.Errorf("the first preview does not find its plan: %+v %v", got, ok)
	}
	if got, ok := planKeptFor("kept-two", "b", pc); !ok || got.partial {
		t.Errorf("the second preview does not find its plan: %+v %v", got, ok)
	}
	if _, ok := planKeptFor("kept-other", "b", pc); ok {
		t.Error("a plan of another cluster is taken")
	}
	if _, ok := planKeptFor("kept-two", "", pc); ok {
		t.Error("an empty fingerprint finds a plan")
	}
}

func TestKeptPlansAreEvictedAndExpire(t *testing.T) {
	pc := placement.Cluster{}
	now := time.Unix(1_000_000, 0)
	placementNow = func() time.Time { return now }
	defer func() { placementNow = time.Now }()
	for i := range keptPlansPerCluster + 1 {
		keepPlan("kept-many", strconv.Itoa(i), keptPlan{})
		now = now.Add(time.Second)
	}
	if _, ok := planKeptFor("kept-many", "0", pc); ok {
		t.Error("the oldest plan is still kept beyond the limit")
	}
	if _, ok := planKeptFor("kept-many", "1", pc); !ok {
		t.Error("the second oldest plan was evicted")
	}
	now = now.Add(keptPlanLife)
	if _, ok := planKeptFor("kept-many", "8", pc); ok {
		t.Error("a plan older than its life is kept")
	}
}

// Two previews of one request compute the wide plan once; after its life, again.
func TestLooserIsComputedOnceForARequest(t *testing.T) {
	calls := 0
	rebalanceWide = func(c placement.Cluster, by ...placement.Criterion) ([]placement.Move, []placement.Refusal) {
		calls++
		return nil, nil
	}
	defer func() { rebalanceWide = placement.Rebalance }()
	now := time.Unix(2_000_000, 0)
	placementNow = func() time.Time { return now }
	defer func() { placementNow = time.Now }()
	by := slices.Clone(placement.DefaultCriteria)
	main := placementView{Bytes: 100}
	for range 2 {
		looserOf("req-one", placement.Cluster{}, by, main)
	}
	if calls != 1 {
		t.Errorf("%d wide plans for two identical previews", calls)
	}
	looserOf("req-two", placement.Cluster{}, by, main)
	if calls != 2 {
		t.Errorf("another request shares the wide plan: %d calls", calls)
	}
	now = now.Add(looserLife + time.Second)
	looserOf("req-one", placement.Cluster{}, by, main)
	if calls != 3 {
		t.Errorf("the wide plan outlived its life: %d calls", calls)
	}
}

// Two previews that differ by a ceiling are two requests: the wide plan is not shared between them.
func TestLooserKeyHoldsTheCeilings(t *testing.T) {
	pc := placement.Cluster{}
	base := actionBody{Kind: actRebalance}
	cpu, net := base, base
	cpu.CapCPU, net.CapNet = 60, 1_000_000
	keys := map[string]bool{}
	for _, b := range []actionBody{base, cpu, net} {
		keys[looserKey("c1", b, pc)] = true
	}
	if len(keys) != 3 {
		t.Errorf("%d keys for three requests that differ by a ceiling", len(keys))
	}
	if looserKey("c1", base, pc) != looserKey("c1", base, pc) {
		t.Error("one request, two keys")
	}
}

// An approval given an hour after the preview still finds its plan: the plans are kept as long as an approval waits.
func TestKeptPlanOutlivesHalfAnHour(t *testing.T) {
	now := time.Unix(3_000_000, 0)
	placementNow = func() time.Time { return now }
	defer func() { placementNow = time.Now }()
	keepPlan("kept-hour", "f", keptPlan{})
	now = now.Add(time.Hour)
	if _, ok := planKeptFor("kept-hour", "f", placement.Cluster{}); !ok {
		t.Error("a plan is lost an hour after its preview")
	}
}
