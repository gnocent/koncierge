package clusters

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// twoTopics gives two topics of the cluster that a broker holds partitions of, the broker,
// and the others.
func twoTopics(t *testing.T, topo *source.Topology) (a, b *source.Topic, holder int32, others []int32) {
	t.Helper()
	on := func(tp *source.Topic, id int32) []int32 {
		var out []int32
		for _, x := range tp.Partitions {
			if slices.Contains(x.Replicas, id) {
				out = append(out, x.ID)
			}
		}
		return out
	}
	var topics []*source.Topic
	for i := range topo.Topics {
		if !topo.Topics[i].Internal && len(topo.Topics[i].Partitions) > 1 {
			topics = append(topics, &topo.Topics[i])
		}
	}
	for _, br := range topo.Brokers {
		for i, x := range topics {
			for _, y := range topics[i+1:] {
				if len(on(x, br.ID)) > 1 && len(on(y, br.ID)) > 1 {
					for _, o := range topo.Brokers {
						if o.ID != br.ID {
							others = append(others, o.ID)
						}
					}
					return x, y, br.ID, others
				}
			}
		}
	}
	t.Fatal("no broker holds two partitions of two topics")
	return
}

// held gives the partitions of a topic that a broker holds.
func held(tp *source.Topic, id int32) []int32 {
	var out []int32
	for _, x := range tp.Partitions {
		if slices.Contains(x.Replicas, id) {
			out = append(out, x.ID)
		}
	}
	return out
}

// Partitions of two topics move in one job: the plan moves those chosen and no other,
// from the brokers asked to the brokers allowed, the journal names both topics, and an
// undo of the job takes back the partitions of both.
func TestAMoveOfPartitionsOfSeveralTopicsIsOneJob(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	a, b, holder, others := twoTopics(t, topo)
	// One partition of each, though the broker holds more of both.
	pa, pb := held(a, holder)[:1], held(b, holder)[:1]
	body := actionBody{Kind: actMove, From: []int32{holder}, Brokers: others,
		Parts: []topicParts{{Topic: a.Name, Partitions: pa}, {Topic: b.Name, Partitions: pb}}}
	p := r.plan(body)
	if len(p.Blockers) != 0 {
		t.Fatalf("blockers: %+v", p.Blockers)
	}
	if want := fmt.Sprintf("%s/%d %s/%d", a.Name, pa[0], b.Name, pb[0]); p.Target != want {
		t.Errorf("target %q, want %q", p.Target, want)
	}
	v := p.view(t)
	if v.Partitions != 2 || len(v.Moves) != 2 {
		t.Fatalf("view: %+v", v)
	}
	for _, m := range v.Moves {
		ok := (m.Topic == a.Name && m.Partition == pa[0]) || (m.Topic == b.Name && m.Partition == pb[0])
		if !ok {
			t.Errorf("a partition not chosen moves: %+v", m)
		}
		if slices.Contains(m.To, holder) || len(m.To) != len(m.From) {
			t.Errorf("copy not taken off %d: %v to %v", holder, m.From, m.To)
		}
		for _, id := range m.To {
			if !slices.Contains(m.From, id) && !slices.Contains(others, id) {
				t.Errorf("a broker not allowed receives: %v", m.To)
			}
		}
	}

	before := map[string][]int32{}
	for _, tp := range []*source.Topic{a, b} {
		for _, x := range tp.Partitions {
			before[fmt.Sprintf("%s/%d", tp.Name, x.ID)] = x.Replicas
		}
	}
	id := r.startJob(body)
	if e := r.lastAudit(); e.Action != "action."+actMove || !strings.Contains(e.Target, a.Name) || !strings.Contains(e.Target, b.Name) {
		t.Errorf("journal: %s %s", e.Action, e.Target)
	}
	j := r.finish(id)
	if j.State != store.MoveDone || j.Counts[store.ItemDone] != 2 {
		t.Fatalf("job: %+v", j)
	}
	jobs, err := r.server.Store().MoveJobs(r.ctx, "demo", 10)
	if err != nil || len(jobs) != 1 {
		t.Fatalf("jobs: %v %+v", err, jobs)
	}
	after := r.topology()
	for key, was := range before {
		topic, part, _ := strings.Cut(key, "/")
		var n int32
		fmt.Sscan(part, &n)
		got := after.Topic(topic).Partitions[n].Replicas
		moved := key == fmt.Sprintf("%s/%d", a.Name, pa[0]) || key == fmt.Sprintf("%s/%d", b.Name, pb[0])
		if moved == slices.Equal(got, was) {
			t.Errorf("%s: %v became %v, moved should be %v", key, was, got, moved)
		}
	}

	// One undo takes back what the job moved, in both topics.
	undo := actionBody{Kind: actUndo, Job: id}
	up := r.plan(undo)
	if uv := up.view(t); uv.Partitions != 2 || len(up.Blockers) != 0 {
		t.Fatalf("undo: %+v %+v", up.Blockers, uv)
	}
	back := r.finish(r.startJob(undo))
	if back.State != store.MoveDone || back.Counts[store.ItemDone] != 2 {
		t.Fatalf("undo job: %+v", back)
	}
	after = r.topology()
	for key, was := range before {
		topic, part, _ := strings.Cut(key, "/")
		var n int32
		fmt.Sscan(part, &n)
		if got := after.Topic(topic).Partitions[n].Replicas; !slices.Equal(got, was) {
			t.Errorf("%s: %v after the undo, %v before", key, got, was)
		}
	}
}

// A move to parts takes what is named, and is refused when it names what does not exist
// or names it badly.
func TestPartsOfAMoveAreChecked(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	a, b, holder, others := twoTopics(t, r.topology())
	pa, pb := held(a, holder)[0], held(b, holder)[0]
	move := func(parts ...topicParts) actionBody {
		return actionBody{Kind: actMove, From: []int32{holder}, Brokers: others, Parts: parts}
	}
	for name, c := range map[string]actionBody{
		"unknown topic":        move(topicParts{a.Name, []int32{pa}}, topicParts{"nope", []int32{0}}),
		"unknown partition":    move(topicParts{a.Name, []int32{pa, 999}}),
		"partition twice":      move(topicParts{a.Name, []int32{pa, pa}}),
		"topic twice":          move(topicParts{a.Name, []int32{pa}}, topicParts{a.Name, []int32{pa}}),
		"no partition":         move(topicParts{a.Name, nil}),
		"negative partition":   move(topicParts{b.Name, []int32{-1}}),
		"parts and topic":      {Kind: actMove, Topic: a.Name, From: []int32{holder}, Brokers: others, Parts: []topicParts{{b.Name, []int32{pb}}}},
		"parts and only":       {Kind: actMove, Only: []int32{pa}, From: []int32{holder}, Brokers: others, Parts: []topicParts{{b.Name, []int32{pb}}}},
		"parts on a drain":     {Kind: actDrain, Broker: &holder, Parts: []topicParts{{b.Name, []int32{pb}}}},
		"parts on a rebalance": {Kind: actRebalance, Parts: []topicParts{{b.Name, []int32{pb}}}},
	} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", c); status != 400 {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	many := make([]topicParts, maxPartsTopics+1)
	for i := range many {
		many[i] = topicParts{fmt.Sprintf("t%d", i), []int32{0}}
	}
	if status, out := r.post("/api/v1/clusters/demo/actions/plan", move(many...)); status != 400 || !strings.Contains(string(out), "more than") {
		t.Errorf("too many topics: %d %s", status, out)
	}
	// The execution weighs it the same way: a stale plan of another request is no way round.
	good := move(topicParts{a.Name, []int32{pa}}, topicParts{b.Name, []int32{pb}})
	p := r.plan(good)
	bad := move(topicParts{a.Name, []int32{pa}}, topicParts{"nope", []int32{0}})
	if status, out := r.execute(bad, p.Fingerprint, ""); status != 400 {
		t.Errorf("execute with an unknown topic: %d %s", status, out)
	}
	// The same plan again is the same plan, and another request is another one.
	if again := r.plan(good); again.Fingerprint != p.Fingerprint {
		t.Error("the fingerprint of the same request moved")
	}
	if other := r.plan(move(topicParts{a.Name, []int32{pa}})); other.Fingerprint == p.Fingerprint {
		t.Error("another request has the fingerprint of this one")
	}
}

// The rights of an action are those of the cluster: a reader is refused a plan of parts,
// an operator has it, and that covers every topic of the plan.
func TestPartsOfAMoveNeedAnOperator(t *testing.T) {
	r := newRolesRig(t)
	alice := r.must("alice", ldaptest.AlicePassword)
	body := actionBody{Kind: actMove, From: []int32{1}, Brokers: []int32{2, 3},
		Parts: []topicParts{{Topic: "orders", Partitions: []int32{0}}, {Topic: "payments", Partitions: []int32{0}}}}
	if status, out := alice.do("POST", "/api/v1/clusters/b/actions/plan", body); status != 403 {
		t.Errorf("a reader: %d %s", status, out)
	}
	if status, out := alice.do("POST", "/api/v1/clusters/b/actions/execute", executeBody{actionBody: body, Fingerprint: "x"}); status != 403 {
		t.Errorf("a reader executing: %d %s", status, out)
	}
	if status, out := alice.do("POST", "/api/v1/clusters/a/actions/plan", body); status != 200 {
		t.Errorf("an operator: %d %s", status, out)
	}
}
