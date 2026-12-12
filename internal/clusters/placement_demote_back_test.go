package clusters

import (
	"encoding/json"
	"koncierge/internal/source"
	"maps"
	"slices"
	"strconv"
	"testing"

	"koncierge/internal/store"
)

func noteDetail(notes []note, code string) string {
	for _, n := range notes {
		if n.Code == code {
			return n.Detail
		}
	}
	return ""
}

// A demotion that another would take again is refused with the job and the number, and the same perimeter completed is not.
func TestDemoteBackTwoDemotionsOverlapAndAreGivenBackOneAfterTheOther(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	first := r.topology().Brokers[0].ID
	a := r.startJob(actionBody{Kind: actLeaders, Away: []int32{first}})
	r.finish(a)
	r.c.coll.CollectTopology(r.ctx)
	open, err := r.c.openDemotions(r.ctx, r.topology())
	if err != nil || len(open) != 1 {
		t.Fatalf("%v %v", open, err)
	}
	// The broker that the first demotion put first on some partition: demoting it takes that partition again.
	order := r.orderOf()
	var next int32
	for ref := range open[0].parts {
		next = order[ref.Topic+"/"+strconv.Itoa(int(ref.Partition))][0]
		break
	}
	p := r.plan(actionBody{Kind: actLeaders, Away: []int32{next}})
	got := noteDetail(p.Blockers, "demotion_overlaps")
	if len(got) < 3 || got[:len(strconv.FormatInt(a, 10))+1] != strconv.FormatInt(a, 10)+":" {
		t.Fatalf("no overlap with job %d: %+v", a, p.Blockers)
	}
	want := 0
	for ref := range open[0].parts {
		if order[ref.Topic+"/"+strconv.Itoa(int(ref.Partition))][0] == next {
			want++
		}
	}
	if got != strconv.FormatInt(a, 10)+":"+strconv.Itoa(want) {
		t.Errorf("overlap %q, want job %d and %d partitions", got, a, want)
	}
	// Completing the same perimeter is not an overlap.
	if q := r.plan(actionBody{Kind: actLeaders, Away: []int32{first}}); hasNote(q.Blockers, "demotion_overlaps") {
		t.Errorf("the same perimeter overlaps: %+v", q.Blockers)
	}
	// Given back, the demotion is closed and the other is free.
	r.finish(r.startJob(actionBody{Kind: actUndo, Job: a}))
	r.c.coll.CollectTopology(r.ctx)
	if q := r.plan(actionBody{Kind: actLeaders, Away: []int32{next}}); hasNote(q.Blockers, "demotion_overlaps") {
		t.Errorf("the demotion given back still overlaps: %+v", q.Blockers)
	}
}

// With an old first replica out of the ISR (a stopped broker, as a dead disk makes it) the return is refused, "ready only"
// gives back what is ready, counts the rest, and the demotion stays open for it.
func TestDemoteBackPartialReturnLeavesWhatIsNotReadyOpen(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	ids := []int32{r.topology().Brokers[0].ID, r.topology().Brokers[1].ID}
	a := r.startJob(actionBody{Kind: actLeaders, Away: ids})
	r.finish(a)
	if err := r.sim.BrokerDown(ids[0]); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectTopology(r.ctx)
	plain := r.plan(actionBody{Kind: actUndo, Job: a})
	if n := noteDetail(plain.Blockers, "demoted_not_back"); n == "" || n == "0" {
		t.Fatalf("the return is not refused: %+v", plain.Blockers)
	}
	ready := r.plan(actionBody{Kind: actUndo, Job: a, ReadyOnly: true})
	if hasNote(ready.Blockers, "demoted_not_back") || noteDetail(ready.Warnings, "undo_not_ready") != noteDetail(plain.Blockers, "demoted_not_back") {
		t.Fatalf("ready only: blockers %+v warnings %+v", ready.Blockers, ready.Warnings)
	}
	r.finish(r.startJob(actionBody{Kind: actUndo, Job: a, ReadyOnly: true}))
	r.c.coll.CollectTopology(r.ctx)
	open, err := r.c.openDemotions(r.ctx, r.topology())
	if err != nil || len(open) != 1 || open[0].Job != a || open[0].Open == 0 {
		t.Fatalf("the demotion should stay open for what is not ready: %+v %v", open, err)
	}
	// The broker back and in sync, the rest goes back as a whole.
	if err := r.sim.BrokerUp(ids[0]); err != nil {
		t.Fatal(err)
	}
	for range 40 {
		r.clk.Advance(60e9)
		r.c.coll.CollectTopology(r.ctx)
	}
	if again := r.plan(actionBody{Kind: actUndo, Job: a}); hasNote(again.Blockers, "demoted_not_back") {
		t.Errorf("the broker is back: %+v", again.Blockers)
	}
}

// ready_only is refused for the undo of a job that is not a demotion.
func TestDemoteBackReadyOnlyIsRefusedForAnotherJob(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	id := r.startJob(actionBody{Kind: actDrain, Broker: ptr(r.topology().Brokers[0].ID)})
	r.finish(id)
	if status, out := r.execute(actionBody{Kind: actUndo, Job: id, ReadyOnly: true}, "", ""); status != 400 {
		t.Errorf("%d %s", status, out)
	}
}

// The return "ready only" is judged again at the execution: a first replica that left the ISR between the preview and the click
// (a broker still alive: the kept plan stands) is not given its leaders back, the others go, and the fingerprint is that of the
// plan seen.
func TestDemoteBackReadyOnlyChecksTheISRAgainAtTheExecution(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	ids := []int32{r.topology().Brokers[0].ID, r.topology().Brokers[1].ID}
	a := r.startJob(actionBody{Kind: actLeaders, Away: ids})
	r.finish(a)
	r.c.coll.CollectTopology(r.ctx)
	body := actionBody{Kind: actUndo, Job: a, ReadyOnly: true}
	seen := r.plan(body)
	v := seen.view(t)
	if len(v.Moves) == 0 {
		t.Fatal("nothing to give back")
	}
	out := v.Moves[0]
	topo := copyOf(t, r.topology())
	for i := range topo.Topics {
		for j := range topo.Topics[i].Partitions {
			x := &topo.Topics[i].Partitions[j]
			if topo.Topics[i].Name == out.Topic && x.ID == out.Partition {
				x.ISR = slices.DeleteFunc(slices.Clone(x.ISR), func(b int32) bool { return b == out.To[0] })
			}
		}
	}
	same, err := planMoves(r.ctx, r.c, copyOf(t, r.topology()), actionBody{Kind: actUndo, Job: a, ReadyOnly: true, seen: seen.Fingerprint})
	if err != nil {
		t.Fatal(err)
	}
	body.seen = seen.Fingerprint
	p, err := planMoves(r.ctx, r.c, topo, body)
	if err != nil {
		t.Fatal(err)
	}
	if string(jsonOf(t, p.basis)) != string(jsonOf(t, same.basis)) {
		t.Fatal("the fingerprint is not that of the plan seen")
	}
	res, err := p.run(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	items, err := r.server.Store().MoveItems(r.ctx, res.(map[string]any)["job"].(int64), store.ItemPending, 100000, 0)
	if err != nil || len(items) == 0 {
		t.Fatalf("%d items: %v", len(items), err)
	}
	for _, it := range items {
		if it.Topic == out.Topic && it.Partition == out.Partition {
			t.Errorf("%s/%d is given back to broker %d, out of the ISR since the preview", out.Topic, out.Partition, out.To[0])
		}
	}
}

// A return that copies nothing is blocked by neither a reassignment going on elsewhere nor a throttle in use: only the partitions
// that move under it are skipped, and counted.
func TestDemoteBackIsBlockedOnlyByTheMovingPartitionsItConcerns(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	a := r.startJob(actionBody{Kind: actLeaders, Away: []int32{r.topology().Brokers[0].ID}})
	r.finish(a)
	r.c.coll.CollectTopology(r.ctx)
	body := actionBody{Kind: actUndo, Job: a}
	base, err := planMoves(r.ctx, r.c, copyOf(t, r.topology()), body)
	if err != nil {
		t.Fatal(err)
	}
	var all placementView
	if err := json.Unmarshal(jsonOf(t, base.plan.After), &all); err != nil || all.Partitions < 2 {
		t.Fatalf("%d partitions to give back: %v", all.Partitions, err)
	}
	open, err := r.c.openDemotions(r.ctx, r.topology())
	if err != nil || len(open) != 1 {
		t.Fatalf("%v %v", open, err)
	}
	topo := copyOf(t, r.topology())
	var inJob, elsewhere bool
	for i := range topo.Topics {
		for j := range topo.Topics[i].Partitions {
			x := &topo.Topics[i].Partitions[j]
			switch {
			case open[0].parts[source.PartitionRef{Topic: topo.Topics[i].Name, Partition: x.ID}]:
				if !inJob {
					x.Adding, inJob = []int32{x.Replicas[0]}, true
				}
			case !elsewhere:
				x.Adding, elsewhere = []int32{x.Replicas[0]}, true
			}
		}
	}
	if !inJob || !elsewhere {
		t.Fatal("no partition to move")
	}
	p, err := planMoves(r.ctx, r.c, topo, body)
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"partitions_moving", "throttle_in_use"} {
		if hasNote(p.plan.Blockers, code) {
			t.Errorf("a return that copies nothing is blocked by %s: %+v", code, p.plan.Blockers)
		}
	}
	var v placementView
	if err := json.Unmarshal(jsonOf(t, p.plan.After), &v); err != nil || v.Partitions != all.Partitions-1 || !hasNote(p.plan.Warnings, "undo_changed") {
		t.Errorf("the partition that moves is not skipped and counted: %d of %d, %+v (%v)", v.Partitions, all.Partitions, p.plan.Warnings, err)
	}
}

// The return in two times gives every partition its order of before the demotion: what was ready goes first, the broker back
// and in sync, the rest goes, and the orders are those of before.
func TestDemoteBackInTwoTimesRestoresTheOrdersOfBefore(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	before := r.orderOf()
	ids := []int32{r.topology().Brokers[0].ID, r.topology().Brokers[1].ID}
	a := r.startJob(actionBody{Kind: actLeaders, Away: ids})
	r.finish(a)
	if err := r.sim.BrokerDown(ids[0]); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectTopology(r.ctx)
	r.finish(r.startJob(actionBody{Kind: actUndo, Job: a, ReadyOnly: true}))
	mid := r.orderOf()
	if maps.EqualFunc(mid, before, slices.Equal) {
		t.Fatal("the first return gave everything back: the second proves nothing")
	}
	if err := r.sim.BrokerUp(ids[0]); err != nil {
		t.Fatal(err)
	}
	for range 40 {
		r.clk.Advance(60e9)
		r.c.coll.CollectTopology(r.ctx)
	}
	r.finish(r.startJob(actionBody{Kind: actUndo, Job: a}))
	r.c.coll.CollectTopology(r.ctx)
	if got := r.orderOf(); !maps.EqualFunc(got, before, slices.Equal) {
		for k, v := range got {
			if !slices.Equal(v, before[k]) {
				t.Errorf("%s: %v, before the demotion %v", k, v, before[k])
			}
		}
	}
}
