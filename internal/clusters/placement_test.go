package clusters

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/moves"
	"koncierge/internal/placement"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

func (p planIn) view(t *testing.T) placementView {
	t.Helper()
	var v placementView
	if err := json.Unmarshal(p.After, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func (r *rig) jobOf(out []byte) int64 {
	r.t.Helper()
	var res struct {
		Result struct {
			Job int64 `json:"job"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &res); err != nil || res.Result.Job == 0 {
		r.t.Fatalf("no job in %s: %v", out, err)
	}
	return res.Result.Job
}

// start previews and runs an action that leaves a job.
func (r *rig) startJob(body actionBody) int64 {
	r.t.Helper()
	p := r.plan(body)
	status, out := r.execute(body, p.Fingerprint, p.Confirm)
	if status != 200 {
		r.t.Fatalf("execute: %d %s (%+v)", status, out, p.Blockers)
	}
	return r.jobOf(out)
}

// finish steps a job to its end, as the loop would.
func (r *rig) finish(id int64) store.MoveJob {
	r.t.Helper()
	for range 2000 {
		r.c.coll.CollectTopology(r.ctx)
		if err := r.c.moves.Step(r.ctx); err != nil {
			r.t.Fatal(err)
		}
		j, err := r.server.Store().MoveJobByID(r.ctx, "demo", id)
		if err != nil {
			r.t.Fatal(err)
		}
		if !j.Active() {
			return j
		}
		r.clk.Advance(moves.Every)
	}
	r.t.Fatal("the job does not end")
	return store.MoveJob{}
}

func (r *rig) topology() *source.Topology {
	r.t.Helper()
	topo, err := r.c.src.Topology(r.ctx)
	if err != nil {
		r.t.Fatal(err)
	}
	return topo
}

// firstTopic gives a topic of the cluster, with a broker it is not on.
func firstTopic(t *testing.T, topo *source.Topology) *source.Topic {
	t.Helper()
	for i := range topo.Topics {
		if !topo.Topics[i].Internal && len(topo.Topics[i].Partitions) > 0 {
			return &topo.Topics[i]
		}
	}
	t.Fatal("no topic")
	return nil
}

func TestMovePlanThenJob(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	tp := firstTopic(t, topo)
	var all []int32
	for _, b := range topo.Brokers {
		all = append(all, b.ID)
	}
	// The copy of the first partition on its leader, sent anywhere else.
	leader := tp.Partitions[0].Replicas[0]
	var target []int32
	for _, id := range all {
		if id != leader {
			target = append(target, id)
		}
	}
	zero := int32(0)
	body := actionBody{Kind: actMove, Topic: tp.Name, Partition: &zero, From: []int32{leader}, Brokers: target}
	p := r.plan(body)
	if len(p.Blockers) != 0 {
		t.Fatalf("blockers: %+v", p.Blockers)
	}
	v := p.view(t)
	if v.Partitions != 1 || len(v.Moves) != 1 || v.Rate != defaultRate || len(v.Brokers) != len(all) {
		t.Fatalf("view: %+v", v)
	}
	if got := r.topology().Topic(tp.Name).Partitions[0].Replicas; !slices.Equal(got, tp.Partitions[0].Replicas) {
		t.Error("a preview wrote something")
	}
	status, out := r.execute(body, p.Fingerprint, "")
	if status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	id := r.jobOf(out)
	j := r.finish(id)
	if j.State != store.MoveDone || j.Counts[store.ItemDone] != 1 || j.Actor == "" {
		t.Fatalf("job: %+v", j)
	}
	got := r.topology().Topic(tp.Name).Partitions[0].Replicas
	if !slices.Equal(got, v.Moves[0].To) {
		t.Errorf("replicas %v, the preview said %v", got, v.Moves[0].To)
	}
	// Only the copy asked for left, in its rack, and the others stayed.
	before := tp.Partitions[0].Replicas
	if got[0] == leader || rackIn(topo, got[0]) != rackIn(topo, leader) || !slices.Equal(got[1:], before[1:]) {
		t.Errorf("from %v to %v", before, got)
	}
}

func TestAJobIsUndone(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	tp := firstTopic(t, topo)
	before := tp.Partitions[0].Replicas
	var target []int32
	for _, b := range topo.Brokers {
		if b.ID != before[0] {
			target = append(target, b.ID)
		}
	}
	zero := int32(0)
	moved := r.finish(r.startJob(actionBody{Kind: actMove, Topic: tp.Name, Partition: &zero, From: before[:1], Brokers: target}))
	if moved.State != store.MoveDone {
		t.Fatalf("%+v", moved)
	}
	if status, _ := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actUndo, Job: 999}); status != 404 {
		t.Errorf("unknown job: %d", status)
	}

	body := actionBody{Kind: actUndo, Job: moved.ID}
	p := r.plan(body)
	v := p.view(t)
	if len(p.Blockers) != 0 || v.Partitions != 1 || !slices.Equal(v.Moves[0].To, before) {
		t.Fatalf("blockers %+v, view %+v", p.Blockers, v)
	}
	back := r.finish(r.startJob(body))
	if back.State != store.MoveDone || back.Kind != actUndo || back.Target != fmt.Sprintf("job:%d", moved.ID) {
		t.Fatalf("%+v", back)
	}
	if got := r.topology().Topic(tp.Name).Partitions[0].Replicas; !slices.Equal(got, before) {
		t.Errorf("replicas %v, before %v", got, before)
	}
	// Taken back already: what it moved has changed since.
	if p := r.plan(body); !p.blockedBy("no_change") || !p.warns("undo_changed") {
		t.Errorf("blockers %+v, warnings %+v", p.Blockers, p.Warnings)
	}
}

// rackOf gives the brokers of a rack, and those of the others.
func rackOf(topo *source.Topology, rack string) (in, out []int32) {
	for _, b := range topo.Brokers {
		if b.Rack == rack {
			in = append(in, b.ID)
		} else {
			out = append(out, b.ID)
		}
	}
	return in, out
}

// A follower moved within its rack still fetches from the leader in another;
// the leader moved within its own does not cross.
func TestPlanCountsWhatComesFromAnotherRack(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	tp := firstTopic(t, topo)
	zero := int32(0)
	rackOfBroker := map[int32]string{}
	for _, b := range topo.Brokers {
		rackOfBroker[b.ID] = b.Rack
	}
	p := tp.Partitions[0]
	for _, id := range p.Replicas {
		near, _ := rackOf(topo, rackOfBroker[id])
		near = slices.DeleteFunc(near, func(b int32) bool { return slices.Contains(p.Replicas, b) })
		v := r.plan(actionBody{Kind: actMove, Topic: tp.Name, Partition: &zero, From: []int32{id}, Brokers: near}).view(t)
		if v.Bytes == 0 {
			t.Fatalf("no size: %+v", v)
		}
		if want := map[bool]int64{true: 0, false: v.Bytes}[id == p.Leader]; v.BetweenRacks != want {
			t.Errorf("copy on %d (leader %d): %d of %d between racks", id, p.Leader, v.BetweenRacks, v.Bytes)
		}
	}
}

func TestPlanRefusesWhatBreaksTheRule(t *testing.T) {
	r := rigWith(t, openCluster)
	topo := r.topology()
	tp := firstTopic(t, topo)
	one, others := rackOf(topo, topo.Brokers[0].Rack)
	p := r.plan(actionBody{Kind: actMove, Topic: tp.Name, From: others, Brokers: one})
	if !p.blockedBy("plan_refused") {
		t.Errorf("%+v", p.Blockers)
	}
	if p := r.plan(actionBody{Kind: actMove, Topic: tp.Name, From: one, Brokers: []int32{999}}); !p.blockedBy("broker_unknown") {
		t.Errorf("%+v", p.Blockers)
	}
	if status, _ := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actMove, Topic: tp.Name, From: one}); status != 400 {
		t.Errorf("no brokers: %d", status)
	}
	if status, _ := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actMove, Topic: tp.Name, Brokers: one}); status != 400 {
		t.Errorf("no source: %d", status)
	}
	if status, _ := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actMove, Topic: "nope", From: one, Brokers: others}); status != 404 {
		t.Errorf("unknown topic: %d", status)
	}
}

func TestOneJobAtATimeIsABlocker(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	broker := r.topology().Brokers[0].ID
	r.startJob(actionBody{Kind: actDrain, Broker: &broker})
	if p := r.plan(actionBody{Kind: actRebalance}); !p.blockedBy("move_job_running") {
		t.Errorf("%+v", p.Blockers)
	}
	if p := r.plan(actionBody{Kind: actLeaders}); !p.blockedBy("move_job_running") {
		t.Errorf("%+v", p.Blockers)
	}
}

func TestDrainEndsEmptyAndElects(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	broker := topo.Brokers[0].ID
	body := actionBody{Kind: actDrain, Broker: &broker}
	p := r.plan(body)
	if p.Confirm != fmt.Sprint(broker) || !p.Destructive {
		t.Errorf("a drain asks for its name: %+v", p)
	}
	if status, _ := r.execute(body, p.Fingerprint, ""); status != 400 {
		t.Errorf("not typed: %d", status)
	}
	id := r.startJob(body)
	if j := r.finish(id); j.State != store.MoveDone {
		t.Fatalf("%+v", j)
	}
	for _, tp := range r.topology().Topics {
		for _, x := range tp.Partitions {
			if slices.Contains(x.Replicas, broker) {
				t.Errorf("%s/%d stays on %d", tp.Name, x.ID, broker)
			}
			if x.Leader != x.Replicas[0] {
				t.Errorf("%s/%d led by %d, not %d", tp.Name, x.ID, x.Leader, x.Replicas[0])
			}
		}
	}
	// Back as asked as the way there: its number typed again.
	if p := r.plan(actionBody{Kind: actUndo, Job: id}); !p.Destructive || p.Confirm != fmt.Sprint(id) {
		t.Errorf("the undo of a drain asks for nothing: %+v", p)
	}
}

// An undo that takes copies away holds to min.insync.replicas, as a factor does.
func TestAnUndoKeepsToTheMinimum(t *testing.T) {
	r := rigWith(t, openCluster)
	one, two := "1", "2"
	r.apply(actionBody{Kind: actTopicCreate, Topic: "thin", Partitions: 1, Replication: 1, Config: map[string]*string{"min.insync.replicas": &one}})
	r.c.coll.CollectTopology(r.ctx)
	grown := r.finish(r.startJob(actionBody{Kind: actReplication, Topic: "thin", Replication: 3}))
	if grown.State != store.MoveDone {
		t.Fatalf("%+v", grown)
	}
	undo := actionBody{Kind: actUndo, Job: grown.ID}
	if p := r.plan(undo); len(p.Blockers) != 0 || p.Destructive {
		t.Fatalf("%+v", p)
	}
	r.apply(actionBody{Kind: actTopicConfig, Topic: "thin", Config: map[string]*string{"min.insync.replicas": &two}})
	if p := r.plan(undo); !p.blockedBy("replication_below_min_isr") {
		t.Errorf("%+v", p.Blockers)
	}
}

// A relocation says when a copy it was not asked to move moves too.
func TestARelocationSaysWhatItPutsRight(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	tp := firstTopic(t, topo)
	x := tp.Partitions[0]
	// Two copies in one rack, by another tool.
	var twin int32
	for _, b := range topo.Brokers {
		if b.Rack == rackIn(topo, x.Replicas[0]) && !slices.Contains(x.Replicas, b.ID) {
			twin = b.ID
		}
	}
	gathered := []int32{x.Replicas[0], twin, x.Replicas[2]}
	if err := r.sim.Reassign(tp.Name, x.ID, gathered); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Hour)
	var all []int32
	for _, b := range topo.Brokers {
		all = append(all, b.ID)
	}
	zero := int32(0)
	p := r.plan(actionBody{Kind: actMove, Topic: tp.Name, Partition: &zero, From: gathered[2:], Brokers: all})
	if !p.warns("copies_put_right") {
		t.Errorf("blockers %+v, warnings %+v", p.Blockers, p.Warnings)
	}
	if status, _ := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actMove, Partition: &zero, From: gathered[2:], Brokers: all}); status != 400 {
		t.Errorf("a partition without its topic: %d", status)
	}
}

func TestReplicationNeedsItsMinimum(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	tp := firstTopic(t, r.topology())
	if p := r.plan(actionBody{Kind: actReplication, Topic: tp.Name, Replication: 1}); !p.blockedBy("replication_below_min_isr") {
		t.Errorf("%+v", p.Blockers)
	}
	if p := r.plan(actionBody{Kind: actReplication, Topic: tp.Name, Replication: 2}); !p.warns("no_margin") {
		t.Errorf("%+v", p.Warnings)
	}
	id := r.startJob(actionBody{Kind: actReplication, Topic: tp.Name, Replication: 4})
	if j := r.finish(id); j.State != store.MoveDone {
		t.Fatalf("%+v", j)
	}
	for _, x := range r.topology().Topic(tp.Name).Partitions {
		if len(x.Replicas) != 4 {
			t.Errorf("partition %d: %v", x.ID, x.Replicas)
		}
	}
}

// Several partitions of a topic move, and only those; one partition named
// apart joins the list.
func TestAMoveOfSeveralPartitions(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	tp := firstTopic(t, topo)
	// The broker that holds the most partitions of the topic.
	held := map[int32][]int32{}
	var holder int32
	for _, x := range tp.Partitions {
		for _, id := range x.Replicas {
			if held[id] = append(held[id], x.ID); len(held[id]) > len(held[holder]) {
				holder = id
			}
		}
	}
	on := held[holder]
	if len(on) < 2 {
		t.Fatalf("broker %d holds %v", holder, on)
	}
	var others []int32
	for _, b := range topo.Brokers {
		if b.ID != holder {
			others = append(others, b.ID)
		}
	}
	chosen := on[:2]
	body := actionBody{Kind: actMove, Topic: tp.Name, Only: []int32{chosen[1], chosen[0], chosen[1]}, From: []int32{holder}, Brokers: others}
	p := r.plan(body)
	if len(p.Blockers) != 0 {
		t.Fatalf("blockers: %+v", p.Blockers)
	}
	if want := tp.Name + "/" + ranges(chosen); p.Target != want {
		t.Errorf("target %q, want %q", p.Target, want)
	}
	v := p.view(t)
	var moved []int32
	for _, m := range v.Moves {
		moved = append(moved, m.Partition)
	}
	slices.Sort(moved)
	if v.Partitions != 2 || !slices.Equal(moved, chosen) {
		t.Errorf("moved %v of %v", moved, chosen)
	}
	// The partition of before is one of the list.
	one := chosen[0]
	mixed := r.plan(actionBody{Kind: actMove, Topic: tp.Name, Partition: &one, Only: chosen[1:], From: []int32{holder}, Brokers: others})
	if mixed.Target != p.Target || mixed.view(t).Partitions != 2 {
		t.Errorf("partition and list: %q %+v", mixed.Target, mixed.view(t))
	}
	if status, _ := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actMove, Topic: tp.Name, Only: []int32{0, 999}, From: []int32{holder}, Brokers: others}); status != 404 {
		t.Errorf("an unknown partition: %d", status)
	}
	if status, _ := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actMove, Only: chosen, From: []int32{holder}, Brokers: others}); status != 400 {
		t.Errorf("partitions without their topic: %d", status)
	}
}

// "only": [] names no partition, and must not become the whole topic; without only, the topic
// moves whole. The body is a map: the struct would drop the empty list (omitempty).
func TestAMoveWithAnEmptyOnlyIsRefused(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	tp := firstTopic(t, topo)
	var holder int32
	for _, x := range tp.Partitions {
		holder = x.Replicas[0]
		break
	}
	var others []int32
	for _, b := range topo.Brokers {
		if b.ID != holder {
			others = append(others, b.ID)
		}
	}
	move := func(only any) map[string]any {
		b := map[string]any{"kind": actMove, "topic": tp.Name, "from": []int32{holder}, "brokers": others}
		if only != nil {
			b["only"] = only
		}
		return b
	}
	if status, out := r.post("/api/v1/clusters/demo/actions/plan", move([]any{})); status != 400 || !strings.Contains(string(out), "only") {
		t.Errorf("only []: %d %.200s, want a 400 that names only", status, out)
	}
	exec := move([]any{})
	exec["fingerprint"] = "x"
	if status, out := r.post("/api/v1/clusters/demo/actions/execute", exec); status != 400 {
		t.Errorf("only [] executed: %d %.200s", status, out)
	}
	status, out := r.post("/api/v1/clusters/demo/actions/plan", move(nil))
	if status != 200 || !strings.Contains(string(out), `"target":"`+tp.Name+`"`) {
		t.Errorf("only absent: %d %.300s, want the plan of the whole topic %s", status, out, tp.Name)
	}
}

func TestRangesOfPartitions(t *testing.T) {
	var evens []int32
	for i := int32(0); i <= 40; i += 2 {
		evens = append(evens, i)
	}
	for _, c := range []struct {
		ids  []int32
		want string
	}{
		{[]int32{3}, "3"},
		{[]int32{0, 1, 2, 3, 4, 5, 9}, "0-5,9"},
		{[]int32{7, 8, 1100, 1101, 1102}, "7-8,1100-1102"},
		{evens, "0,2,4,6,8,10,12,14,16,18,+11"},
	} {
		if got := ranges(c.ids); got != c.want {
			t.Errorf("%v: %q, want %q", c.ids, got, c.want)
		}
	}
}

// Beyond a guardrail a plan warns; a strict cluster refuses it, and the
// throttle of a job keeps to it too.
func TestGuardrails(t *testing.T) {
	for _, strict := range []bool{false, true} {
		yaml := openCluster
		if strict {
			yaml = strings.Replace(openCluster, "{enabled: true}", "{enabled: true, guardrails: {max_partitions: 8, strict: true}}", 1)
		}
		r := rigWith(t, yaml)
		r.c.coll.CollectTopology(r.ctx)
		tp := firstTopic(t, r.topology())
		noted := func(p planIn, code string) bool {
			if strict {
				return p.blockedBy(code) && !p.warns(code)
			}
			return p.warns(code) && !p.blockedBy(code)
		}
		bound := 1000
		if strict {
			bound = 8
		}
		for name, c := range map[string]struct {
			body actionBody
			code string
		}{
			"create partitions":  {actionBody{Kind: actTopicCreate, Topic: "big", Partitions: int32(bound) + 1, Replication: 3}, "guard_partitions"},
			"create replication": {actionBody{Kind: actTopicCreate, Topic: "wide", Partitions: 1, Replication: 6}, "guard_replication"},
			"add partitions":     {actionBody{Kind: actTopicPartitions, Topic: tp.Name, Partitions: int32(bound) + 1}, "guard_partitions"},
			"factor":             {actionBody{Kind: actReplication, Topic: tp.Name, Replication: 6}, "guard_replication"},
			"slow throttle":      {actionBody{Kind: actRebalance, Rate: 1 << 20}, "guard_throttle_low"},
			"fast throttle":      {actionBody{Kind: actRebalance, Rate: 600 << 20}, "guard_throttle_high"},
		} {
			if p := r.plan(c.body); !noted(p, c.code) {
				t.Errorf("strict %v, %s: blockers %+v, warnings %+v", strict, name, p.Blockers, p.Warnings)
			}
		}
		// Within the bounds, nothing is said.
		for _, body := range []actionBody{
			{Kind: actTopicCreate, Topic: "fine", Partitions: int32(bound), Replication: 5},
			{Kind: actRebalance, Rate: 10 << 20},
			{Kind: actRebalance, Rate: 500 << 20},
		} {
			p := r.plan(body)
			for _, n := range append(p.Blockers, p.Warnings...) {
				if strings.HasPrefix(n.Code, "guard_") {
					t.Errorf("strict %v, %s: %+v", strict, body.Kind, n)
				}
			}
		}
		var list struct {
			Items []Summary `json:"items"`
		}
		r.get("/api/v1/clusters", &list)
		if g := list.Items[0].Guardrails; g == nil || g.MaxPartitions != bound || g.Strict != strict {
			t.Errorf("strict %v, guardrails listed: %+v", strict, g)
		}
		status, out := r.post("/api/v1/clusters/demo/moves/999/rate", map[string]int64{"rate": 1 << 10})
		if strict && (status != 400 || !strings.Contains(string(out), "guardrails")) || !strict && status != 404 {
			t.Errorf("strict %v, rate of a job: %d %s", strict, status, out)
		}
	}
	var list struct {
		Items []Summary `json:"items"`
	}
	closed := newRig(t)
	closed.get("/api/v1/clusters", &list)
	if list.Items[0].Guardrails != nil {
		t.Errorf("a closed cluster lists guardrails: %+v", list.Items[0].Guardrails)
	}
}

func TestLeaders(t *testing.T) {
	r := rigWith(t, openCluster)
	topo := r.topology()
	tp := firstTopic(t, topo)
	x := tp.Partitions[0]
	if err := r.sim.Reassign(tp.Name, x.ID, []int32{x.Replicas[1], x.Replicas[0], x.Replicas[2]}); err != nil {
		t.Fatal(err)
	}
	p := r.plan(actionBody{Kind: actLeaders, Topic: tp.Name})
	if len(p.Blockers) != 0 || p.view(t).Partitions != 1 {
		t.Fatalf("%+v", p)
	}
	// The preview names the partition and who leads it before and after.
	want := []election{{Topic: tp.Name, Partition: x.ID, From: x.Leader, To: x.Replicas[1]}}
	if got := p.view(t).Elections; !slices.Equal(got, want) {
		t.Errorf("elections %+v, want %+v", got, want)
	}
	if status, out := r.execute(actionBody{Kind: actLeaders, Topic: tp.Name}, p.Fingerprint, ""); status != 200 {
		t.Fatalf("%d %s", status, out)
	}
	got := r.topology().Topic(tp.Name).Partitions[0]
	if got.Leader != got.Replicas[0] {
		t.Errorf("%+v", got)
	}
	if p := r.plan(actionBody{Kind: actLeaders}); !p.blockedBy("no_change") {
		t.Errorf("%+v", p)
	}
}

// leaderSpreadOf gives the spread of the leaders of a reading over its brokers.
func leaderSpreadOf(topo *source.Topology, topic string) float64 {
	at := map[int32]int{}
	for _, tp := range topo.Topics {
		for _, x := range tp.Partitions {
			if topic == "" || tp.Name == topic {
				at[x.Leader]++
			}
		}
	}
	var counts []int
	for _, b := range topo.Brokers {
		counts = append(counts, at[b.ID])
	}
	return placement.Spread(counts)
}

// The leaders balanced: a job of orders only, which copies nothing and elects at
// its end; the replica sets stay, the leaders end within 10 %.
func TestLeadersBalance(t *testing.T) {
	r := rigWith(t, openCluster)
	topo := r.topology()
	// Broker 1 first wherever it holds a copy, and leading there.
	var turned []source.PartitionRef
	for _, tp := range topo.Topics {
		for _, x := range tp.Partitions {
			if i := slices.Index(x.Replicas, 1); i > 0 {
				list := append([]int32{1}, slices.Delete(slices.Clone(x.Replicas), i, i+1)...)
				if err := r.sim.Reassign(tp.Name, x.ID, list); err != nil {
					t.Fatal(err)
				}
				turned = append(turned, source.PartitionRef{Topic: tp.Name, Partition: x.ID})
			}
		}
	}
	if _, err := r.sim.LeadersElect(r.ctx, turned); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectTopology(r.ctx)
	before := r.topology()
	sets := map[string][]int32{}
	for _, tp := range before.Topics {
		for _, x := range tp.Partitions {
			sets[fmt.Sprint(tp.Name, "/", x.ID)] = slices.Sorted(slices.Values(x.Replicas))
		}
	}

	body := actionBody{Kind: actLeaders, Balance: true}
	p := r.plan(body)
	v := p.view(t)
	if len(p.Blockers) != 0 || p.Destructive || v.Spread == nil {
		t.Fatalf("%+v", p)
	}
	if v.Partitions == 0 || len(v.Moves) != min(v.Partitions, shownMoves) || v.Bytes != 0 || v.BetweenRacks != 0 {
		t.Fatalf("view: %d partitions, %d moves, %d bytes", v.Partitions, len(v.Moves), v.Bytes)
	}
	for _, m := range v.Moves {
		if !slices.Equal(slices.Sorted(slices.Values(m.To)), sets[fmt.Sprint(m.Topic, "/", m.Partition)]) || m.Bytes != 0 {
			t.Errorf("%s/%d: %v to %v, %d bytes", m.Topic, m.Partition, m.From, m.To, m.Bytes)
		}
	}
	if v.Spread.Before <= 10 || v.Spread.After > 10 || slices.ContainsFunc(p.Warnings, func(n note) bool { return n.Code == "leaders_uneven" }) {
		t.Errorf("spread %+v, warnings %+v", v.Spread, p.Warnings)
	}
	if got := r.topology().Topic("orders").Partitions; !slices.Equal(got[0].Replicas, before.Topic("orders").Partitions[0].Replicas) {
		t.Error("a preview wrote something")
	}

	status, out := r.execute(body, p.Fingerprint, "")
	if status != 200 {
		t.Fatalf("%d %s", status, out)
	}
	j := r.finish(r.jobOf(out))
	if j.State != store.MoveDone || j.Counts[store.ItemDone] != v.Partitions || j.Kind != actLeaders || j.Target != "demo" {
		t.Fatalf("job: %+v", j)
	}
	after := r.topology()
	for _, tp := range after.Topics {
		for _, x := range tp.Partitions {
			if !slices.Equal(slices.Sorted(slices.Values(x.Replicas)), sets[fmt.Sprint(tp.Name, "/", x.ID)]) {
				t.Errorf("%s/%d: %v, the set changed", tp.Name, x.ID, x.Replicas)
			}
			if len(x.ISR) == len(x.Replicas) && x.Leader != x.Replicas[0] {
				t.Errorf("%s/%d led by %d, not %d", tp.Name, x.ID, x.Leader, x.Replicas[0])
			}
		}
	}
	if s := leaderSpreadOf(after, ""); s > 0.10 {
		t.Errorf("spread %.3f after the job, %.3f before", s, leaderSpreadOf(before, ""))
	}
	// Done already: nothing left to balance.
	if p := r.plan(body); !p.blockedBy("no_change") {
		t.Errorf("again: %+v %+v", p.Blockers, p.view(t).Spread)
	}
	// A topic alone moves its partitions only.
	clicks := r.plan(actionBody{Kind: actLeaders, Topic: "clickstream", Balance: true})
	for _, m := range clicks.view(t).Moves {
		if m.Topic != "clickstream" {
			t.Errorf("%+v", m)
		}
	}
}

// The presets of the simulator, through the API: orders only, and the leaders
// within 10 % or a warning that says they cannot be.
func TestLeadersBalanceOnThePresets(t *testing.T) {
	for _, preset := range []string{"demo", "showcase2", "showcase3", "showcase5"} {
		r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: "+preset+"\n    actions: {enabled: true}\n")
		p := r.plan(actionBody{Kind: actLeaders, Balance: true})
		v := p.view(t)
		for _, m := range v.Moves {
			if !slices.Equal(slices.Sorted(slices.Values(m.From)), slices.Sorted(slices.Values(m.To))) || m.Bytes != 0 {
				t.Errorf("%s: %+v", preset, m)
			}
		}
		if v.Bytes != 0 || v.BetweenRacks != 0 || v.Spread == nil || v.Spread.After > 10 && !p.warns("leaders_uneven") {
			t.Errorf("%s: %+v, warnings %+v", preset, v.Spread, p.Warnings)
		}
		t.Logf("%s: %d reordered, %d elected, spread %+v, warnings %+v", preset, v.Partitions, v.Elected, *v.Spread, p.Warnings)
	}
}

// Leaders that cannot spread within 10 % say so: a topic of 3 partitions on 12
// brokers leaves 9 of them without a leader whatever the order.
func TestLeadersBalanceSaysWhatItCannot(t *testing.T) {
	r := rigWith(t, openCluster)
	p := r.plan(actionBody{Kind: actLeaders, Topic: "payments", Balance: true})
	v := p.view(t)
	if !p.warns("leaders_uneven") || v.Spread == nil || v.Spread.After <= 10 {
		t.Errorf("warnings %+v, spread %+v", p.Warnings, v.Spread)
	}
}

// A rebalance on criteria: with the produced rate first its spread narrows, and
// the preview gives each criterion its spread before and after, in its order,
// in percent; the default rebalance gives those of disk, replicas and leaders.
// A compacted topic with a rate is said, and so is a rate not known yet.
func TestARebalanceOnCriteria(t *testing.T) {
	r := rigWith(t, openCluster)
	by := []placement.Criterion{{Name: placement.ByProduced, Tolerance: 0.1}, {Name: placement.ByDisk, Tolerance: 0.2}, {Name: placement.ByReplicas, Tolerance: 0.1}}
	if p := r.plan(actionBody{Kind: actRebalance, Criteria: by}); !p.warns("throughput_unknown") {
		t.Errorf("before any reading: %+v", p.Warnings)
	}
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "state", Partitions: 3, RF: 3, Compact: true, RateMsgsPerSec: 30}); err != nil {
		t.Fatal(err)
	}
	r.run(4 * 40)
	names := func(v placementView) string {
		var out []string
		for _, s := range v.Criteria {
			out = append(out, fmt.Sprintf("%s:%g", s.Name, s.Tolerance))
		}
		return strings.Join(out, " ")
	}
	def := r.plan(actionBody{Kind: actRebalance})
	if got := names(def.view(t)); got != "disk:10 replicas:10 leaders:10" || def.warns("throughput_unknown") {
		t.Errorf("default: %s, warnings %+v", got, def.Warnings)
	}
	p := r.plan(actionBody{Kind: actRebalance, Criteria: by})
	v := p.view(t)
	if got := names(v); got != "produced:10 disk:20 replicas:10" {
		t.Fatalf("criteria: %s", got)
	}
	if p.warns("throughput_unknown") || !slices.Contains(p.Warnings, note{Code: "throughput_compacted", Detail: "1"}) {
		t.Errorf("warnings %+v", p.Warnings)
	}
	rate, disk, count := v.Criteria[0], v.Criteria[1], v.Criteria[2]
	if rate.Before > 10 && rate.After >= rate.Before || disk.After > max(disk.Before, 20) || count.After > max(count.Before, 10) {
		t.Errorf("spreads %+v", v.Criteria)
	}
	if len(p.Blockers) != 0 || v.Partitions == 0 {
		t.Errorf("blockers %+v, %d partitions", p.Blockers, v.Partitions)
	}
	t.Logf("%d partitions, %d bytes, spreads %+v", v.Partitions, v.Bytes, v.Criteria)

	// The plan that runs is the plan seen, criteria and all.
	status, out := r.execute(actionBody{Kind: actRebalance, Criteria: by}, p.Fingerprint, p.Confirm)
	if status != 200 {
		t.Fatalf("%d %s", status, out)
	}
	if j := r.finish(r.jobOf(out)); j.State != store.MoveDone || j.Counts[store.ItemDone] != v.Partitions {
		t.Errorf("job: %+v", j)
	}

	for _, bad := range [][]placement.Criterion{{{Name: "cpu", Tolerance: 0.1}}, {{Name: placement.ByDisk, Tolerance: 0.1}, {Name: placement.ByDisk, Tolerance: 0.2}}, {{Name: placement.ByDisk}}, {{Name: placement.ByDisk, Tolerance: 2}}} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actRebalance, Criteria: bad}); status != 400 {
			t.Errorf("%+v: %d %s", bad, status, out)
		}
	}
	// A drain follows the criteria of copies, and says their spreads.
	broker := r.topology().Brokers[0].ID
	if v := r.plan(actionBody{Kind: actDrain, Broker: &broker, Criteria: by[:1]}).view(t); names(v) != "produced:10" || v.Partitions == 0 {
		t.Errorf("drain: %s, %d partitions", names(v), v.Partitions)
	}
	// Those of the brokers that stay: the broker drained, left with nothing,
	// would make a gap of a whole mean at least.
	replicas := []placement.Criterion{{Name: placement.ByReplicas, Tolerance: 0.1}}
	if v := r.plan(actionBody{Kind: actDrain, Broker: &broker, Criteria: replicas}).view(t); len(v.Criteria) != 1 || v.Criteria[0].After >= 100 {
		t.Errorf("drain: spreads %+v", v.Criteria)
	}
}

// Sizes grow under traffic: the plan that runs is the plan that was seen.
func TestThePlanSeenIsThePlanRun(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	body := actionBody{Kind: actRebalance}
	p := r.plan(body)
	seen := p.view(t)
	r.clk.Advance(5 * time.Minute)
	status, out := r.execute(body, p.Fingerprint, p.Confirm)
	if len(p.Blockers) > 0 {
		if status == 200 {
			t.Errorf("a blocked plan ran: %+v", p.Blockers)
		}
		return
	}
	if status != 200 {
		t.Fatalf("%d %s", status, out)
	}
	if j := r.finish(r.jobOf(out)); j.Counts[store.ItemDone] != seen.Partitions {
		t.Errorf("seen %d, ran %+v", seen.Partitions, j)
	}
}

func TestStalePlanIsRefused(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	broker := r.topology().Brokers[0].ID
	body := actionBody{Kind: actDrain, Broker: &broker}
	p := r.plan(body)
	moved := p.view(t).Moves[0]
	free := moved.To
	if err := r.sim.Reassign(moved.Topic, moved.Partition, free); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Hour)
	if status, _ := r.execute(body, p.Fingerprint, p.Confirm); status != 409 {
		t.Errorf("a plan the cluster left behind: %d", status)
	}
}

func TestJobRoutes(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	broker := r.topology().Brokers[0].ID
	id := r.startJob(actionBody{Kind: actDrain, Broker: &broker})
	path := fmt.Sprintf("/api/v1/clusters/demo/moves/%d", id)
	if err := r.c.moves.Step(r.ctx); err != nil {
		t.Fatal(err)
	}
	if status, out := r.post(path+"/pause", nil); status != 204 {
		t.Fatalf("pause: %d %s", status, out)
	}
	if status, _ := r.post(path+"/pause", nil); status != 409 {
		t.Errorf("paused twice: %d", status)
	}
	issues, _, err := r.c.liveIssues(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(issues, func(i diag.Issue) bool { return i.Kind == diag.KindMovePaused }) {
		t.Errorf("a job waiting is no issue: %+v", issues)
	}
	if status, _ := r.post(path+"/rate", map[string]any{"rate": 1 << 20}); status != 204 {
		t.Errorf("rate: %d", status)
	}
	if status, _ := r.post(path+"/rate", map[string]any{"rate": 0}); status != 400 {
		t.Errorf("no rate: %d", status)
	}
	var got struct {
		Job   store.MoveJob    `json:"job"`
		Items []store.MoveItem `json:"items"`
	}
	r.get(path, &got)
	if got.Job.ID != id || got.Job.Rate != 1<<20 || len(got.Items) == 0 {
		t.Errorf("job: %+v", got.Job)
	}
	var list struct {
		Items []store.MoveJob `json:"items"`
	}
	r.get("/api/v1/clusters/demo/moves", &list)
	if len(list.Items) != 1 {
		t.Errorf("jobs: %+v", list)
	}
	if status, _ := r.post(path+"/resume", nil); status != 204 {
		t.Errorf("resume: %d", status)
	}
	if status, _ := r.post(path+"/cancel", nil); status != 204 {
		t.Errorf("cancel: %d", status)
	}
	if status, _ := r.post("/api/v1/clusters/demo/moves/99/cancel", nil); status != 404 {
		t.Errorf("unknown job: %d", status)
	}
	if j := r.finish(id); j.State != store.MoveCancelled {
		t.Errorf("%+v", j)
	}
}

func TestReadOnlyClusterTakesNoCommand(t *testing.T) {
	r := newRig(t)
	if status, _ := r.post("/api/v1/clusters/demo/moves/1/pause", nil); status != 403 {
		t.Errorf("%d", status)
	}
}

func TestPlanAtScale(t *testing.T) {
	if testing.Short() {
		t.Skip("100,000 partitions")
	}
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: large\n    actions: {enabled: true}\n")
	r.c.coll.CollectTopology(r.ctx)
	begin := time.Now()
	p := r.plan(actionBody{Kind: actRebalance})
	took := time.Since(begin)
	t.Logf("%d moves in %s, %d blockers", p.view(t).Partitions, took, len(p.Blockers))
	if took > 10*time.Second {
		t.Errorf("%s", took)
	}
}

// A plan refused at the preview stays refused at the execution.
func TestARefusedPlanIsNotRunFromMemory(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	tp := firstTopic(t, topo)
	one, others := rackOf(topo, topo.Brokers[0].Rack)
	body := actionBody{Kind: actMove, Topic: tp.Name, From: others, Brokers: one}
	p := r.plan(body)
	if !p.blockedBy("plan_refused") {
		t.Fatalf("%+v", p.Blockers)
	}
	if status, out := r.execute(body, p.Fingerprint, ""); status != 409 {
		t.Errorf("%d %s", status, out)
	}
}

func TestATargetLostAfterThePreview(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	broker := r.topology().Brokers[0].ID
	body := actionBody{Kind: actDrain, Broker: &broker}
	p := r.plan(body)
	v := p.view(t)
	moved := v.Moves[0]
	var target int32
	for _, id := range moved.To {
		if !slices.Contains(moved.From, id) {
			target = id
		}
	}
	if err := r.sim.BrokerDown(target); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Minute)
	if status, out := r.execute(body, p.Fingerprint, p.Confirm); status == 200 {
		t.Errorf("a plan onto a lost broker ran: %s", out)
	}
}

// Another tool at work shares the throttle of the brokers.
func TestAMoveInProgressBlocks(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	tp := firstTopic(t, topo)
	x := tp.Partitions[0]
	var free int32
	for _, b := range topo.Brokers {
		if b.Rack == rackIn(topo, x.Replicas[0]) && !slices.Contains(x.Replicas, b.ID) {
			free = b.ID
		}
	}
	if err := r.sim.Reassign(tp.Name, x.ID, []int32{free, x.Replicas[1], x.Replicas[2]}); err != nil {
		t.Fatal(err)
	}
	if p := r.plan(actionBody{Kind: actRebalance}); !p.blockedBy("partitions_moving") {
		t.Errorf("%+v", p.Blockers)
	}
}

func rackIn(topo *source.Topology, id int32) string {
	for _, b := range topo.Brokers {
		if b.ID == id {
			return b.Rack
		}
	}
	return ""
}

// The fullest directory is what a plan is judged on, not a sum that hides it.
func TestADiskIsItsFullestDirectory(t *testing.T) {
	r := rigWith(t, openCluster)
	topo := r.topology()
	topo.LogDirs = []source.LogDir{
		{Broker: 1, Dir: "/a", Total: 100, Usable: 3},
		{Broker: 1, Dir: "/b", Total: 100, Usable: 70},
		{Broker: 2, Dir: "/a", Err: "failed"},
	}
	pc, err := r.c.placementOf(r.ctx, topo)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range pc.Brokers {
		switch {
		case b.ID == 1 && b.DiskUsable != 3:
			t.Errorf("%+v", b)
		case b.ID == 2 && b.DiskTotal != -1:
			t.Errorf("unknown: %+v", b)
		}
	}
}

// A rebalance says what a tolerance twice as wide on its first criterion would
// copy, and only says it: the plan, its fingerprint and the job stay those of
// the tolerance asked.
func TestARebalanceSaysWhatALooserToleranceSpares(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	body := actionBody{Kind: actRebalance}
	p := r.plan(body)
	v := p.view(t)
	if v.Looser == nil || v.Looser.Criterion != placement.ByDisk || v.Looser.Tolerance != 20 {
		t.Fatalf("looser: %+v", v.Looser)
	}
	if v.Looser.Partitions >= v.Partitions || !sparesMuch(v.Looser.Bytes, v.Bytes) {
		t.Errorf("a looser plan of %d copies, %d bytes, against %d, %d", v.Looser.Partitions, v.Looser.Bytes, v.Partitions, v.Bytes)
	}

	// It is the plan of the doubled tolerance, the other criteria as they were.
	topo := r.topology()
	pc, err := r.c.placementOf(r.ctx, topo)
	if err != nil {
		t.Fatal(err)
	}
	wider := slices.Clone(placement.DefaultCriteria)
	wider[0].Tolerance *= 2
	list, _ := placement.Rebalance(pc, wider...)
	var bytes int64
	for _, m := range list {
		bytes += m.Bytes
	}
	if len(list) != v.Looser.Partitions || bytes != v.Looser.Bytes {
		t.Errorf("looser: %+v, a rebalance at 20 %% gives %d copies, %d bytes", v.Looser, len(list), bytes)
	}

	// The fingerprint is that of the plan without it, and the plan seen and run
	// is the one of the tolerance asked.
	prepared, err := planMoves(r.ctx, r.c, topo, body)
	if err != nil {
		t.Fatal(err)
	}
	with := fingerprint(prepared)
	after := prepared.plan.After.(placementView)
	if after.Looser == nil {
		t.Fatal("no looser")
	}
	after.Looser = nil
	prepared.plan.After = after
	if fingerprint(prepared) != with {
		t.Error("the fingerprint depends on the looser plan")
	}
	status, out := r.execute(body, p.Fingerprint, p.Confirm)
	if status != 200 {
		t.Fatalf("%d %s", status, out)
	}
	if j := r.finish(r.jobOf(out)); j.Counts[store.ItemDone] != v.Partitions {
		t.Errorf("the plan seen had %d copies, the job %+v", v.Partitions, j)
	}

	// Computed at the preview: the execution takes the plan seen, not a second one.
	seen := body
	seen.seen = p.Fingerprint
	if again, err := planMoves(r.ctx, r.c, r.topology(), seen); err != nil {
		t.Fatal(err)
	} else if again.plan.After.(placementView).Looser != nil {
		t.Error("a looser plan computed for the execution")
	}
}

// Only a rebalance says it, and only when it spares much.
func TestOnlyARebalanceSaysALooserTolerance(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	broker := topo.Brokers[0].ID
	if v := r.plan(actionBody{Kind: actDrain, Broker: &broker}).view(t); v.Partitions == 0 || v.Looser != nil {
		t.Errorf("drain: %d copies, looser %+v", v.Partitions, v.Looser)
	}
	var to []int32
	for _, b := range topo.Brokers {
		if b.Rack == topo.Brokers[0].Rack && b.ID != broker {
			to = append(to, b.ID)
		}
	}
	if v := r.plan(actionBody{Kind: actMove, From: []int32{broker}, Brokers: to}).view(t); v.Partitions == 0 || v.Looser != nil {
		t.Errorf("move: %d copies, looser %+v", v.Partitions, v.Looser)
	}
	// Nothing to widen when the criteria of copies are none, or a copy of
	// nothing: leaders copy nothing.
	lead := []placement.Criterion{{Name: placement.ByLeaders, Tolerance: 0.05}}
	if v := r.plan(actionBody{Kind: actRebalance, Criteria: lead}).view(t); v.Looser != nil {
		t.Errorf("leaders: %+v", v.Looser)
	}

	// A topic stacked on a few brokers: the plan at each tolerance says a looser
	// one if, and only if, it spares a fifth of the bytes.
	var stacked [][]int32
	for i := range 60 {
		stacked = append(stacked, [][]int32{{1, 5, 9}, {1, 5, 9}, {1, 5, 9}, {2, 6, 10}, {3, 7, 11}}[i%5])
	}
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "stacked", Assignment: stacked, Messages: 200000}); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectTopology(r.ctx)
	pc, err := r.c.placementOf(r.ctx, r.topology())
	if err != nil {
		t.Fatal(err)
	}
	for _, tol := range []float64{0.05, 0.1, 0.2} {
		v := r.plan(actionBody{Kind: actRebalance, Criteria: []placement.Criterion{{Name: placement.ByDisk, Tolerance: tol}}}).view(t)
		list, _ := placement.Rebalance(pc, placement.Criterion{Name: placement.ByDisk, Tolerance: 2 * tol})
		var wider int64
		for _, m := range list {
			wider += m.Bytes
		}
		if said := v.Looser != nil; said != sparesMuch(wider, v.Bytes) || said && (v.Looser.Bytes != wider || v.Looser.Tolerance != percent(2*tol)) {
			t.Errorf("%g: looser %+v, %d bytes against %d", tol, v.Looser, wider, v.Bytes)
		}
	}
}

func TestSparesMuch(t *testing.T) {
	for _, c := range []struct {
		less, more int64
		want       bool
	}{{0, 100, true}, {80, 100, true}, {81, 100, false}, {100, 100, false}, {0, 0, false}, {5, 0, false}} {
		if got := sparesMuch(c.less, c.more); got != c.want {
			t.Errorf("%d against %d: %v", c.less, c.more, got)
		}
	}
}

// wideCluster is racks of perRack brokers, four to a machine, and partitions
// that each keep a copy in every rack, the leader in the first. The disks of the
// first rack are tight for its even brokers and unknown for its odd ones.
func wideCluster(racks, perRack, partitions int, size int64) placement.Cluster {
	var pc placement.Cluster
	for r := range racks {
		rack := fmt.Sprintf("dc-%c", 'a'+r)
		for i := range perRack {
			b := placement.Broker{ID: int32(r*perRack + i + 1), Rack: rack, Machine: fmt.Sprintf("%s-%d", rack, i/4), DiskTotal: 100_000, DiskUsable: 50_000}
			switch {
			case r == 0 && b.ID%2 == 0:
				b.DiskUsable = 10_000
			case r == 0:
				b.DiskTotal, b.DiskUsable = -1, -1
			}
			pc.Brokers = append(pc.Brokers, b)
		}
	}
	for p := range partitions {
		var replicas []int32
		for r := range racks {
			replicas = append(replicas, int32(r*perRack+p%perRack+1))
		}
		pc.Partitions = append(pc.Partitions, placement.Partition{Topic: "t", ID: int32(p), Replicas: replicas, Leader: replicas[0], Size: size})
	}
	return pc
}

// A preview of a wide cluster lists the brokers a plan touches and counts the
// others by rack, and nothing that is read of the plan changes: the time, the
// disks that would fill and the disks unknown are those of the whole balance.
func TestAPreviewListsTheBrokersItTouches(t *testing.T) {
	for _, c := range []struct{ perRack, partitions int }{{14, 140}, {100, 3000}} {
		t.Run(fmt.Sprint(3*c.perRack, " brokers"), func(t *testing.T) {
			pc := wideCluster(3, c.perRack, c.partitions, 1000)
			list, refused := placement.Drain(pc, 1)
			if len(list) == 0 || len(refused) > 0 {
				t.Fatalf("%d moves, refused %v", len(list), refused)
			}
			const rate = 700
			view := viewOf(pc, list, rate)
			all := placement.Balance(pc, list)
			if len(all) != 3*c.perRack {
				t.Fatalf("%d brokers", len(all))
			}

			// Those listed are the brokers touched, as they were, in their order.
			want := slices.DeleteFunc(slices.Clone(all), func(b placement.BrokerBalance) bool { return !(b.In > 0 || b.Out > 0 || b.Leaders != b.LeadersTo) })
			if !slices.Equal(view.Brokers, want) {
				t.Errorf("listed %v, want %v", view.Brokers, want)
			}
			if i := slices.IndexFunc(view.Brokers, func(b placement.BrokerBalance) bool { return b.ID == 1 }); i < 0 || view.Brokers[i].ReplicasTo != 0 {
				t.Errorf("the broker drained: %+v", view.Brokers)
			}
			if len(view.Brokers) >= len(all)/2 {
				t.Errorf("%d brokers listed of %d", len(view.Brokers), len(all))
			}
			// The others by rack: all the brokers of the racks that stay.
			byRack := map[string]int{}
			for _, b := range pc.Brokers {
				byRack[b.Rack]++
			}
			for _, b := range view.Brokers {
				byRack[pc.Brokers[b.ID-1].Rack]--
			}
			var said []untouchedRack
			for _, rack := range []string{"dc-a", "dc-b", "dc-c"} {
				said = append(said, untouchedRack{rack, byRack[rack]})
			}
			if !slices.Equal(view.Untouched, said) {
				t.Errorf("untouched %v, want %v", view.Untouched, said)
			}

			// The time, the disks that fill, those unknown: those of the whole balance.
			var most int64
			for _, b := range all {
				most = max(most, b.BytesIn)
			}
			if view.Seconds != most/rate || view.Seconds == 0 {
				t.Errorf("%d s, want %d", view.Seconds, most/rate)
			}
			full := view
			full.Brokers, full.Untouched = all, nil
			if got, want := placement.Overfull(view.Brokers), placement.Overfull(all); len(want) == 0 || !slices.Equal(got, want) {
				t.Errorf("disks that fill %v, want %v", got, want)
			}
			drained := int32(1)
			topo, b := &source.Topology{}, actionBody{Kind: actDrain, Broker: &drained}
			got, want2 := moveWarnings(topo, pc, b, view, list), moveWarnings(topo, pc, b, full, list)
			if !slices.Equal(got, want2) || !slices.ContainsFunc(got, func(n note) bool { return n.Code == "disk_unknown" }) {
				t.Errorf("warnings %+v, want %+v", got, want2)
			}

			one, _ := json.Marshal(view)
			whole, _ := json.Marshal(full)
			t.Logf("%d brokers, %d listed: %d bytes of JSON against %d", len(all), len(view.Brokers), len(one), len(whole))
			if len(one)*2 >= len(whole) {
				t.Errorf("%d bytes against %d", len(one), len(whole))
			}
		})
	}
}

// Up to wholeUpTo brokers a preview lists them all; past it, none if nothing
// moves, and the brokers unknown to the cluster have a rack of their own.
func TestAPreviewKeepsASmallClusterWhole(t *testing.T) {
	balance := func(n int) (placement.Cluster, []placement.BrokerBalance) {
		var pc placement.Cluster
		var all []placement.BrokerBalance
		for id := int32(1); id <= int32(n); id++ {
			pc.Brokers = append(pc.Brokers, placement.Broker{ID: id, Rack: fmt.Sprint("r", id%2)})
			all = append(all, placement.BrokerBalance{ID: id, Replicas: 5, ReplicasTo: 5})
		}
		return pc, all
	}
	pc, all := balance(wholeUpTo)
	if listed, untouched := touchedOf(pc, all); len(listed) != wholeUpTo || untouched != nil {
		t.Errorf("%d brokers: %d listed, %v", wholeUpTo, len(listed), untouched)
	}

	pc, all = balance(wholeUpTo + 1)
	listed, untouched := touchedOf(pc, all)
	if listed == nil || len(listed) != 0 || !slices.Equal(untouched, []untouchedRack{{"r0", 8}, {"r1", 9}}) {
		t.Errorf("%d brokers, none touched: %v, %v", wholeUpTo+1, listed, untouched)
	}
	if out, _ := json.Marshal(placementView{Brokers: listed, Untouched: untouched}); !strings.Contains(string(out), `"brokers":[]`) {
		t.Errorf("no broker listed: %s", out)
	}

	// A copy that arrives, one that leaves, a leader that changes: each is touched.
	all[0].In, all[1].Out, all[2].LeadersTo = 1, 1, 1
	all = append(all, placement.BrokerBalance{ID: 99, Replicas: 1, ReplicasTo: 1})
	listed, untouched = touchedOf(pc, all)
	if len(listed) != 3 || !slices.Equal(untouched, []untouchedRack{{"", 1}, {"r0", 7}, {"r1", 7}}) {
		t.Errorf("listed %v, untouched %v", listed, untouched)
	}
}

// What a plan is fingerprinted by is the moves and the rate, not the view: a
// preview that lists fewer brokers is still the plan that was seen.
func TestTheFingerprintIgnoresTheBrokersListed(t *testing.T) {
	pc := wideCluster(3, 14, 140, 1000)
	list, _ := placement.Drain(pc, 1)
	sealed := func(view placementView) string {
		p := &prepared{plan: planOut{Kind: "placement.drain", Target: "1", After: view}, basis: struct {
			Moves []placement.Move
			Rate  int64
		}{list, 50 << 20}}
		return fingerprint(p)
	}
	view := viewOf(pc, list, 50<<20)
	full := view
	full.Brokers, full.Untouched = placement.Balance(pc, list), nil
	if sealed(view) != sealed(full) {
		t.Error("the fingerprint depends on the brokers listed")
	}
}

// On a cluster past wholeUpTo, a drain lists the brokers it touches, and the
// time and the blockers are those of the whole balance.
func TestAPreviewAtScaleListsWhatItTouches(t *testing.T) {
	if testing.Short() {
		t.Skip("100,000 partitions")
	}
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: large\n    actions: {enabled: true}\n")
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	broker := topo.Brokers[0].ID
	p := r.plan(actionBody{Kind: actDrain, Broker: &broker})
	v := p.view(t)

	pc, err := r.c.placementOf(r.ctx, topo)
	if err != nil {
		t.Fatal(err)
	}
	list, _ := placement.Drain(pc, broker)
	all := placement.Balance(pc, list)
	if len(all) <= wholeUpTo || v.Partitions != len(list) {
		t.Fatalf("%d brokers, %d moves against %d", len(all), len(list), v.Partitions)
	}
	var in, most int64
	for _, b := range all {
		most = max(most, b.BytesIn)
		in += b.BytesIn
	}
	if v.Seconds != most/defaultRate || in != v.Bytes {
		t.Errorf("%d s, want %d; %d bytes in, %d copied", v.Seconds, most/defaultRate, in, v.Bytes)
	}
	listed := 0
	for _, b := range all {
		if b.In > 0 || b.Out > 0 || b.Leaders != b.LeadersTo {
			i := slices.IndexFunc(v.Brokers, func(x placement.BrokerBalance) bool { return x.ID == b.ID })
			if i < 0 || v.Brokers[i] != b {
				t.Errorf("broker %d not listed as it is: %+v", b.ID, b)
			}
			listed++
		}
	}
	rest := 0
	for _, u := range v.Untouched {
		rest += u.Brokers
	}
	if len(v.Brokers) != listed || listed+rest != len(all) || listed >= len(all)/2 {
		t.Errorf("%d listed (%d touched), %d untouched, %d brokers", len(v.Brokers), listed, rest, len(all))
	}
	var fills []string
	for _, id := range placement.Overfull(all) {
		fills = append(fills, fmt.Sprint(id))
	}
	var said []string
	for _, n := range p.Blockers {
		if n.Code == "disk_would_fill" {
			said = append(said, n.Detail)
		}
	}
	if !slices.Equal(said, fills) {
		t.Errorf("blockers %v, want %v", said, fills)
	}
	one, _ := json.Marshal(p.After)
	full := v
	full.Brokers, full.Untouched = all, nil
	whole, _ := json.Marshal(full)
	t.Logf("%d brokers, %d listed: %d bytes of JSON against %d", len(all), len(v.Brokers), len(one), len(whole))
}
