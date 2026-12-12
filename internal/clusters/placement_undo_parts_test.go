package clusters

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/source"
)

// undoRig runs a job that moves two partitions of each of two topics off a broker, then
// gives what it needs to take some of them back.
type undoRig struct {
	r      *rig
	a, b   *source.Topic
	holder int32
	others []int32
	pa, pb []int32
	job    int64
	before map[string][]int32 // "topic/partition" -> replicas before the job
	after  map[string][]int32 // and after it
}

func key(topic string, id int32) string { return fmt.Sprintf("%s/%d", topic, id) }

func newUndoRig(t *testing.T) *undoRig {
	t.Helper()
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	a, b, holder, others := twoTopics(t, r.topology())
	u := &undoRig{r: r, a: a, b: b, holder: holder, others: others, pa: held(a, holder)[:2], pb: held(b, holder)[:2],
		before: map[string][]int32{}, after: map[string][]int32{}}
	for _, tp := range []*source.Topic{a, b} {
		for _, x := range tp.Partitions {
			u.before[key(tp.Name, x.ID)] = slices.Clone(x.Replicas)
		}
	}
	u.job = r.finish(r.startJob(actionBody{Kind: actMove, From: []int32{holder}, Brokers: others,
		Parts: []topicParts{{Topic: a.Name, Partitions: u.pa}, {Topic: b.Name, Partitions: u.pb}}})).ID
	u.after = u.placements()
	return u
}

// placements reads the replicas of the topics of the job, today.
func (u *undoRig) placements() map[string][]int32 {
	out := map[string][]int32{}
	topo := u.r.topology()
	for _, name := range []string{u.a.Name, u.b.Name} {
		for _, x := range topo.Topic(name).Partitions {
			out[key(name, x.ID)] = slices.Clone(x.Replicas)
		}
	}
	return out
}

// moveAgain moves a partition of the job once more, to a place that is neither its place
// before the job nor the one the job gave it.
func (u *undoRig) moveAgain(topic string, id int32) {
	u.r.t.Helper()
	now := u.after[key(topic, id)]
	leave := now[len(now)-1]
	var to []int32
	for _, x := range u.others {
		if x != leave {
			to = append(to, x)
		}
	}
	zero := id
	u.r.finish(u.r.startJob(actionBody{Kind: actMove, Topic: topic, Partition: &zero, From: []int32{leave}, Brokers: to}))
	if slices.Equal(u.placements()[key(topic, id)], now) {
		u.r.t.Fatalf("%s did not move again", key(topic, id))
	}
}

// An undo limited to parts takes back those partitions and no other, of both topics, and the
// target of its job and the journal name them.
func TestAnUndoOfPartsTakesBackThoseOnly(t *testing.T) {
	u := newUndoRig(t)
	r := u.r
	for _, k := range []string{key(u.a.Name, u.pa[0]), key(u.a.Name, u.pa[1]), key(u.b.Name, u.pb[0]), key(u.b.Name, u.pb[1])} {
		if slices.Equal(u.after[k], u.before[k]) {
			t.Fatalf("%s did not move", k)
		}
	}
	body := actionBody{Kind: actUndo, Job: u.job, Parts: []topicParts{
		{Topic: u.a.Name, Partitions: u.pa[:1]}, {Topic: u.b.Name, Partitions: u.pb[1:]}}}
	p := r.plan(body)
	v := p.view(t)
	if len(p.Blockers) != 0 || v.Partitions != 2 || len(v.Moves) != 2 {
		t.Fatalf("blockers %+v, view %+v", p.Blockers, v)
	}
	if p.warns("undo_moved_since") || p.warns("undo_changed") {
		t.Errorf("warnings %+v: nothing changed since", p.Warnings)
	}
	if want := fmt.Sprintf("job:%d %s/%d %s/%d", u.job, u.a.Name, u.pa[0], u.b.Name, u.pb[1]); p.Target != want {
		t.Errorf("target %q, want %q", p.Target, want)
	}
	for _, m := range v.Moves {
		if !slices.Equal(m.From, u.after[key(m.Topic, m.Partition)]) || !slices.Equal(m.To, u.before[key(m.Topic, m.Partition)]) {
			t.Errorf("move %+v", m)
		}
	}
	if v.Since != nil {
		t.Errorf("nothing changed since: %+v", v.Since)
	}

	id := r.startJob(body)
	if e := r.lastAudit(); e.Action != "action."+actUndo || e.Target != "demo/"+p.Target {
		t.Errorf("journal: %s %q, want the target %q", e.Action, e.Target, p.Target)
	}
	if back := r.finish(id); back.Counts["done"] != 2 || back.Target != p.Target {
		t.Fatalf("job %+v", back)
	}
	now := u.placements()
	for k, got := range now {
		want := u.after[k]
		if k == key(u.a.Name, u.pa[0]) || k == key(u.b.Name, u.pb[1]) {
			want = u.before[k]
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", k, got, want)
		}
	}
}

// A partition that the job did not move cannot be taken back by it, and a request that
// names parts badly is refused as a move is.
func TestAnUndoOfPartsRefusesWhatTheJobDidNotMove(t *testing.T) {
	u := newUndoRig(t)
	r := u.r
	var outside topicParts
	for _, tp := range []*source.Topic{u.a, u.b} {
		for _, x := range tp.Partitions {
			if !slices.Contains(u.pa, x.ID) && tp == u.a || !slices.Contains(u.pb, x.ID) && tp == u.b {
				outside = topicParts{Topic: tp.Name, Partitions: []int32{x.ID}}
			}
		}
	}
	if outside.Topic == "" {
		t.Fatalf("the rig has no partition outside the job: it moved %v of %d in %s and %v of %d in %s; the preset must give two topics with a partition the broker does not hold",
			u.pa, len(u.a.Partitions), u.a.Name, u.pb, len(u.b.Partitions), u.b.Name)
	}
	url := "/api/v1/clusters/demo/actions/plan"
	status, out := r.post(url, actionBody{Kind: actUndo, Job: u.job, Parts: []topicParts{{Topic: u.a.Name, Partitions: u.pa[:1]}, outside}})
	if want := fmt.Sprintf("%s/%d", outside.Topic, outside.Partitions[0]); status != 400 || !strings.Contains(string(out), want) {
		t.Errorf("outside the job: %d %s, want a 400 that names %s", status, out, want)
	}
	for name, parts := range map[string][]topicParts{
		"unknown topic":     {{Topic: "nope", Partitions: []int32{0}}},
		"unknown partition": {{Topic: u.a.Name, Partitions: []int32{999}}},
		"no partition":      {{Topic: u.a.Name}},
		"twice":             {{Topic: u.a.Name, Partitions: u.pa[:1]}, {Topic: u.a.Name, Partitions: u.pa[1:]}},
	} {
		if status, out := r.post(url, actionBody{Kind: actUndo, Job: u.job, Parts: parts}); status != 400 {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	// Another kind still refuses parts.
	if status, out := r.post(url, actionBody{Kind: actRebalance, Parts: []topicParts{{Topic: u.a.Name, Partitions: u.pa[:1]}}}); status != 400 {
		t.Errorf("parts on a rebalance: %d %s", status, out)
	}
	// Without parts, the whole job: as before.
	p := r.plan(actionBody{Kind: actUndo, Job: u.job})
	if v := p.view(t); v.Partitions != 4 || p.Target != fmt.Sprintf("job:%d", u.job) {
		t.Errorf("target %q, view %+v", p.Target, v)
	}
}

// A partition that moved since the job is said by the plan, and, picked all the same, goes
// back to where it was before the job. The whole undo still leaves it where it is, and the
// reading of the job says which partitions moved.
func TestAnUndoOfPartsSaysWhatMovedSince(t *testing.T) {
	u := newUndoRig(t)
	r := u.r
	moved := u.pa[1]
	u.moveAgain(u.a.Name, moved)
	now := u.placements()

	// The whole undo leaves it where it is.
	whole := r.plan(actionBody{Kind: actUndo, Job: u.job})
	if wv := whole.view(t); wv.Partitions != 3 || !whole.warns("undo_changed") || whole.warns("undo_moved_since") {
		t.Errorf("whole undo: %+v, warnings %+v", wv, whole.Warnings)
	}

	body := actionBody{Kind: actUndo, Job: u.job, Parts: []topicParts{{Topic: u.a.Name, Partitions: u.pa}}}
	p := r.plan(body)
	v := p.view(t)
	if len(p.Blockers) != 0 || v.Partitions != 2 || !p.warns("undo_moved_since") || p.warns("undo_changed") {
		t.Fatalf("blockers %+v, warnings %+v, view %+v", p.Blockers, p.Warnings, v)
	}
	for _, m := range v.Moves {
		if !slices.Equal(m.From, now[key(m.Topic, m.Partition)]) || !slices.Equal(m.To, u.before[key(m.Topic, m.Partition)]) {
			t.Errorf("move %+v: today %v, before the job %v", m, now[key(m.Topic, m.Partition)], u.before[key(m.Topic, m.Partition)])
		}
	}
	// One is said to have moved since, with the place the job had left it.
	if len(v.Since) != 1 || v.Since[0].Topic != u.a.Name || v.Since[0].Partition != moved || !slices.Equal(v.Since[0].Left, u.after[key(u.a.Name, moved)]) {
		t.Errorf("since: %+v, the job left %v", v.Since, u.after[key(u.a.Name, moved)])
	}

	// Picked alone, it goes back to the place before the job.
	alone := actionBody{Kind: actUndo, Job: u.job, Parts: []topicParts{{Topic: u.a.Name, Partitions: []int32{moved}}}}
	if av := r.plan(alone).view(t); av.Partitions != 1 {
		t.Fatalf("alone: %+v", av)
	}
	r.finish(r.startJob(alone))
	if got := u.placements()[key(u.a.Name, moved)]; !slices.Equal(got, u.before[key(u.a.Name, moved)]) {
		t.Errorf("%v, before the job %v", got, u.before[key(u.a.Name, moved)])
	}

	// The reading of the job, before any plan: its partitions by topic, and which moved since.
	var read struct {
		Topics []undoTopic `json:"topics"`
	}
	status, out := r.rawGet(fmt.Sprintf("/api/v1/clusters/demo/moves/%d/undoable", u.job))
	if status != 200 {
		t.Fatalf("%d %s", status, out)
	}
	if err := json.Unmarshal(out, &read); err != nil {
		t.Fatal(err)
	}
	if len(read.Topics) != 2 {
		t.Fatalf("%+v", read)
	}
	for _, x := range read.Topics {
		want := u.pa
		if x.Topic == u.b.Name {
			want = u.pb
		}
		slices.Sort(want)
		if !slices.Equal(x.Partitions, want) {
			t.Errorf("%s: %v, want %v", x.Topic, x.Partitions, want)
		}
		// It went back to where it was before the job: that is another place than the job left it.
		if x.Topic == u.a.Name && !slices.Equal(x.Moved, []int32{moved}) {
			t.Errorf("%s moved since: %v", x.Topic, x.Moved)
		}
		if x.Topic == u.b.Name && len(x.Moved) != 0 {
			t.Errorf("%s moved since: %v", x.Topic, x.Moved)
		}
	}
	if status, _ := r.rawGet("/api/v1/clusters/demo/moves/9999/undoable"); status != 404 {
		t.Errorf("unknown job: %d", status)
	}
}
