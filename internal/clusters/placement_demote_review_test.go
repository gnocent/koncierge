package clusters

import (
	"encoding/json"
	"errors"
	"io"
	"koncierge/internal/placement"
	"log/slog"
	"slices"
	"strconv"
	"testing"

	"koncierge/internal/moves"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// leadersOf gives the leader of every partition, as the cluster has them now.
func (r *rig) leadersOf() map[source.PartitionRef]int32 {
	r.t.Helper()
	out := map[source.PartitionRef]int32{}
	for _, tp := range r.topology().Topics {
		for _, x := range tp.Partitions {
			out[source.PartitionRef{Topic: tp.Name, Partition: x.ID}] = x.Leader
		}
	}
	return out
}

// electionsOnly puts the broker behind on every partition it leads or holds first (the leader stays), so that a demotion of it
// has elections to give and nothing to reorder. It gives the cluster read again.
func electionsOnly(r *rig, away int32) {
	r.t.Helper()
	for _, tp := range r.topology().Topics {
		for _, x := range tp.Partitions {
			if len(x.Replicas) > 1 && (x.Replicas[0] == away || x.Leader == away) {
				order := append(slices.DeleteFunc(slices.Clone(x.Replicas), func(b int32) bool { return b == away }), away)
				if err := r.sim.Reassign(tp.Name, x.ID, order); err != nil {
					r.t.Fatal(err)
				}
			}
		}
	}
	r.c.coll.CollectTopology(r.ctx)
}

// Start fails (another job is running): no leader moved, and the caller is given the error, not a result.
func TestDemoteRunWhenStartFailsElectsNobodyAndSaysTheError(t *testing.T) {
	r := rigWith(t, openCluster)
	body, _, away := demoteSeen(r)
	p, err := planDemote(r.ctx, r.c, r.topology(), body)
	if err != nil {
		t.Fatal(err)
	}
	r.startJob(actionBody{Kind: actLeaders, Away: []int32{r.topology().Brokers[1].ID}})
	before, orders := r.leadersOf(), r.orderOf()
	if _, err := p.run(r.ctx); !errors.Is(err, store.ErrJobRunning) {
		t.Fatalf("Start failed and the error is %v", err)
	}
	after := r.leadersOf()
	for ref, l := range before {
		if after[ref] != l {
			t.Errorf("%v: the leader went from %d to %d though no job started (away %d)", ref, l, after[ref], away)
		}
	}
	if got := r.orderOf(); len(got) != len(orders) {
		t.Error("the partitions changed")
	}
}

// A journal that cannot be read is never a green light: the plan is an error or is blocked by jobs_unknown.
func TestDemotePlanWithAnUnreadableJournalIsNotGreen(t *testing.T) {
	r := rigWith(t, openCluster)
	body, _, _ := demoteSeen(r)
	topo := r.topology()
	r.server.Store().Close()
	if p, err := planDemote(r.ctx, r.c, topo, body); err == nil && !hasNote(p.plan.Blockers, "jobs_unknown") {
		t.Errorf("a plan on a journal unreadable has no blocker: %+v", p.plan.Blockers)
	}
}

// A demotion of elections alone is followed as any other (an item per partition, same order before and after), and one that
// a restart paused is still followed after Reopen, then finishes once resumed.
func TestLeadershipAwayFollowsElectionsAloneAcrossAReopen(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	away := r.topology().Brokers[0].ID
	electionsOnly(r, away)
	body := actionBody{Kind: actLeaders, Away: []int32{away}}
	seen := r.plan(body)
	if v := seen.view(t); v.Partitions != 0 || v.Elected == 0 {
		t.Fatalf("not a demotion of elections alone: %d reorderings, %d elections", v.Partitions, v.Elected)
	}
	id := r.startJob(body)
	open, err := r.c.openDemotions(r.ctx, r.topology())
	if err != nil || len(open) != 1 || open[0].Job != id || open[0].Held == 0 {
		t.Fatalf("the job of elections alone is not followed: %+v %v", open, err)
	}
	r.c.moves = moves.New("demo", r.c.src, r.server.Store(), func() *source.Topology { return r.c.coll.Latest().Topology }, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := r.c.moves.Reopen(r.ctx); err != nil {
		t.Fatal(err)
	}
	if j := r.jobState(id); j.State != store.MovePaused || j.Reason != moves.ReasonRestart {
		t.Fatalf("%+v", j)
	}
	if open, err = r.c.openDemotions(r.ctx, r.topology()); err != nil || len(open) != 1 || open[0].Job != id || open[0].Held == 0 {
		t.Fatalf("the paused job is not followed after the reopen: %+v %v", open, err)
	}
	if err := r.c.moves.Resume(r.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	if j := r.finish(id); j.State != store.MoveDone {
		t.Fatalf("%+v", j)
	}
	r.c.coll.CollectTopology(r.ctx)
	if open, err = r.c.openDemotions(r.ctx, r.topology()); err != nil || len(open) != 0 {
		t.Errorf("the elections are given and the job of elections alone is closed (F3a review 2, N1): %+v %v", open, err)
	}
	if n := r.awayOf(away); n != 0 {
		t.Errorf("%d partitions are still led from %d", n, away)
	}
}

// Without the right to Alter, the preview is blocked: it does not turn green for items that the cluster will all refuse.
func TestDemotePlanWithoutTheRightToAlterIsBlocked(t *testing.T) {
	r := rigWith(t, openCluster)
	body, _, _ := demoteSeen(r)
	r.c.src = sim.NewRestricted(r.sim)
	if p := r.plan(body); !p.blockedBy("cluster_would_refuse") {
		t.Errorf("not blocked: %+v", p.Blockers)
	}
}

// Finding 15: the undo of an undo lays a demotion down again and meets the demotions still open as a demotion does: a first
// replica held away by an open demotion is refused, and so is a partition that an open demotion laid.
func TestGuardBackOfAnUndoOfAnUndoMeetsTheOpenDemotions(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	away := r.topology().Brokers[0].ID
	r.finish(r.startJob(actionBody{Kind: actLeaders, Away: []int32{away}}))
	r.c.coll.CollectTopology(r.ctx)
	topo := copyOf(t, r.topology())
	open, err := r.c.openDemotions(r.ctx, topo)
	if err != nil || len(open) != 1 {
		t.Fatalf("%v %v", open, err)
	}
	var ref source.PartitionRef
	for k := range open[0].parts {
		ref = k
		break
	}
	var now []int32
	for _, tp := range topo.Topics {
		for _, x := range tp.Partitions {
			if tp.Name == ref.Topic && x.ID == ref.Partition {
				now = slices.Clone(x.Replicas)
			}
		}
	}
	if len(now) < 2 || !slices.Contains(now, away) {
		t.Fatalf("%v", now)
	}
	// What the undo lays: the away broker first (held by the open demotion), then another first (not held).
	toAway := append([]int32{away}, slices.DeleteFunc(slices.Clone(now), func(b int32) bool { return b == away })...)
	other := slices.Clone(now[1:])
	other = append(other, now[0])
	for _, c := range []struct {
		name string
		from []int32
		want string
	}{{"first held by an open demotion", toAway, "undo_first_held"}, {"partition of an open demotion", other, "demotion_overlaps"}} {
		p := &prepared{}
		done := []placement.Move{{Topic: ref.Topic, Partition: ref.Partition, From: c.from, To: now}}
		if err := r.c.guardBackOpen(r.ctx, store.MoveJob{Kind: actUndo, ID: 99}, topo, done, false, p); err != nil || !hasNote(p.plan.Blockers, c.want) {
			t.Errorf("%s: %v %+v", c.name, err, p.plan.Blockers)
		}
	}
	// The undo of the demotion itself is not concerned.
	p := &prepared{}
	if err := r.c.guardBackOpen(r.ctx, store.MoveJob{Kind: actLeaders, ID: open[0].Job, Request: jsonOf(t, demoteRequest{Away: open[0].Away})}, topo, []placement.Move{{Topic: ref.Topic, Partition: ref.Partition, From: toAway, To: now}}, false, p); err != nil || len(p.plan.Blockers) != 0 {
		t.Errorf("the return of the demotion is blocked: %v %+v", err, p.plan.Blockers)
	}
}

// Finding 19: the answer says the leaders of all the away brokers and the number left, which a topic created since adds to.
func TestLeadershipAwayAnswerSaysTheTotalAndWhatIsLeft(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	away := r.topology().Brokers[0].ID
	r.finish(r.startJob(actionBody{Kind: actLeaders, Away: []int32{away}}))
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "created-since", Partitions: 12}); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectTopology(r.ctx)
	status, raw := r.rawGet("/api/v1/clusters/demo/leadership-away")
	var got struct {
		Held *int `json:"held"`
		Away *int `json:"away_leaders"`
		Left *int `json:"left"`
	}
	if err := json.Unmarshal(raw, &got); status != 200 || err != nil || got.Held == nil || got.Away == nil || got.Left == nil {
		t.Fatalf("%d %s %v", status, raw, err)
	}
	if want := r.awayLeaders(away); *got.Away != want || want == 0 || *got.Left != want-*got.Held {
		t.Errorf("held %d, away leaders %d (cluster %d), left %d", *got.Held, *got.Away, want, *got.Left)
	}
}

// F3a web review 14: the answer gives the leaders broker by broker, so that the band does not read the whole map again.
func TestLeadershipAwayAnswerSaysTheLeadersOfEachBroker(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	away := r.topology().Brokers[0].ID
	r.finish(r.startJob(actionBody{Kind: actLeaders, Away: []int32{away}}))
	r.c.coll.CollectTopology(r.ctx)
	status, raw := r.rawGet("/api/v1/clusters/demo/leadership-away")
	var got struct {
		Away    *int           `json:"away_leaders"`
		Leaders map[string]int `json:"leaders"`
	}
	if err := json.Unmarshal(raw, &got); status != 200 || err != nil || got.Away == nil {
		t.Fatalf("%d %s %v", status, raw, err)
	}
	n, ok := got.Leaders[strconv.Itoa(int(away))]
	if !ok || len(got.Leaders) != 1 || n != r.awayLeaders(away) || n != *got.Away {
		t.Errorf("leaders %v, cluster %d, total %d", got.Leaders, r.awayLeaders(away), *got.Away)
	}
}

// awayLeaders counts the partitions that the broker leads at the capture.
func (r *rig) awayLeaders(away int32) int {
	n := 0
	for _, tp := range r.topology().Topics {
		for _, x := range tp.Partitions {
			if x.Leader == away {
				n++
			}
		}
	}
	return n
}

// F3a review 2, N6: a plan of elections alone is validated as the others are: without the right to alter, it is blocked.
func TestDemotePlanOfElectionsAloneWithoutTheRightIsBlocked(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	away := r.topology().Brokers[0].ID
	electionsOnly(r, away)
	r.c.src = sim.NewRestricted(r.sim)
	p := r.plan(actionBody{Kind: actLeaders, Away: []int32{away}})
	if v := p.view(t); v.Partitions != 0 || v.Elected == 0 {
		t.Fatalf("not elections alone: %+v", v)
	}
	if !p.blockedBy("cluster_would_refuse") {
		t.Errorf("not blocked: %+v", p.Blockers)
	}
}

// F3a web review 3 and 15: the answer counts, from the ISR, the partitions of a demotion that can be given back and those that
// cannot yet; what the plan of the return keeps with ready_only is exactly the ready count.
func TestLeadershipAwayAnswerCountsWhatIsReadyFromTheISR(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	ids := []int32{r.topology().Brokers[0].ID, r.topology().Brokers[1].ID}
	job := r.startJob(actionBody{Kind: actLeaders, Away: ids})
	r.finish(job)
	read := func() (open, ready, notReady int) {
		r.c.coll.CollectTopology(r.ctx)
		status, raw := r.rawGet("/api/v1/clusters/demo/leadership-away")
		var a struct {
			Demotions []struct {
				Job      int64 `json:"job"`
				Open     int   `json:"open"`
				Ready    *int  `json:"ready"`
				NotReady *int  `json:"not_ready"`
			} `json:"demotions"`
		}
		if err := json.Unmarshal(raw, &a); status != 200 || err != nil || len(a.Demotions) != 1 || a.Demotions[0].Ready == nil || a.Demotions[0].NotReady == nil {
			t.Fatalf("%d %s %v", status, raw, err)
		}
		d := a.Demotions[0]
		return d.Open, *d.Ready, *d.NotReady
	}
	open, ready, notReady := read()
	if open == 0 || ready != open || notReady != 0 {
		t.Fatalf("everything in sync: open %d ready %d not ready %d", open, ready, notReady)
	}
	if err := r.sim.BrokerDown(ids[0]); err != nil {
		t.Fatal(err)
	}
	open, ready, notReady = read()
	if notReady == 0 || ready+notReady != open {
		t.Fatalf("a broker down: open %d ready %d not ready %d", open, ready, notReady)
	}
	kept := r.plan(actionBody{Kind: actUndo, Job: job, ReadyOnly: true})
	if got := noteDetail(kept.Warnings, "undo_not_ready"); got != strconv.Itoa(notReady) {
		t.Errorf("the plan leaves %q out, the answer says %d not ready", got, notReady)
	}
}
