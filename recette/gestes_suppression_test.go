//go:build bench

package recette

import (
	"context"
	"strings"
	"testing"
	"time"
)

// The deletion of a group of the lot B2b of the v30 (step 16 of its plan), on a real Kafka, by the API alone: the preview writes
// nothing and lists the positions Kafka holds; the name is typed again; what runs is the deletion of that group and Kafka no longer
// lists it; a group that has a member is refused, at the preview and at the launch; a commit from elsewhere between the two makes
// the plan stale and what that commit wrote stays; the journal holds the positions, and offsets.restore makes the group again.

// groupListed says whether Kafka lists the group (ListGroups), whatever its state.
func (r *gestesRun) groupListed(group string) bool {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	gs, err := r.b.adm.ListGroups(ctx)
	if err != nil {
		r.t.Fatalf("ListGroups: %v", err)
	}
	_, ok := gs[group]
	return ok
}

func (r *gestesRun) journalID(action string) int64 {
	r.t.Helper()
	var journal []struct {
		ID     int64  `json:"id"`
		Action string `json:"action"`
	}
	if r.c.get("/api/v1/audit?cluster=banc", &journal) != 200 {
		r.t.Fatal("the journal is not readable")
	}
	var last int64
	for _, e := range journal {
		if e.Action == action && e.ID > last {
			last = e.ID
		}
	}
	return last
}

func TestGesteSuppression(t *testing.T) {
	r := gestesStart(t, "gst-sup", "gst-sup-idle")
	const topic = "gst-sup"
	const g = "gst-sup-g"
	positions := map[int32]int64{0: 7, 1: 9, 2: 11}
	r.b.commitAt(g, topic, positions)
	r.ready(g)
	waitFor(t, "Kafka to list the group", 30*time.Second, func() bool { return r.groupListed(g) })

	// The preview: the positions that Kafka holds, nothing written, the name to type.
	del := action{"kind": "group.delete", "group": g}
	p := r.c.plan(del)
	if len(p.Blockers) != 0 || !p.Destructive || p.Confirm != g || len(p.Changes) != 3 {
		t.Fatalf("plan: %+v", p)
	}
	for _, ch := range p.Changes {
		if ch.Old != positions[ch.Partition] || ch.New != -1 {
			t.Errorf("the preview says %+v, Kafka holds %d", ch, positions[ch.Partition])
		}
	}
	r.same("after the preview, which writes nothing", r.held(g, topic), positions)
	if status, body := r.c.execute(del, p, "wrong name"); status != 400 {
		t.Errorf("without the name: %d %s", status, body)
	}

	// A group that has a member: refused at the preview and at the launch.
	const busy = "gst-sup-busy"
	r.b.commitAt(busy, topic, positions)
	r.b.committingMember(busy, "gst-sup-idle", "recette-sup-member")
	r.ready(busy)
	waitFor(t, "the member of the busy group", 60*time.Second, func() bool {
		return strings.Contains(r.b.tool("kafka-consumer-groups.sh", "--describe", "--group", busy, "--state"), "Stable")
	})
	bd := action{"kind": "group.delete", "group": busy}
	bp := r.c.plan(bd)
	if !bp.blockedBy("group_active") {
		t.Errorf("a group that has a member: %+v", bp.Blockers)
	}
	if status, body := r.c.execute(bd, bp, busy); status != 409 {
		t.Errorf("a group that has a member, executed: %d %s", status, body)
	}
	if !r.groupListed(busy) {
		t.Error("the group with a member was deleted")
	}

	// A commit from elsewhere between the preview and the launch: stale, and what it wrote stays.
	r.b.commitAt(g, topic, map[int32]int64{0: 8})
	if status, body := r.c.execute(del, p, p.Confirm); status != 409 || !strings.Contains(string(body), "plan_stale") {
		t.Errorf("a commit from elsewhere: %d %s", status, body)
	}
	positions[0] = 8
	r.same("what the other commit wrote stays", r.held(g, topic), positions)

	// The deletion, previewed again: Kafka no longer lists the group, and its positions are gone.
	p = r.c.plan(del)
	if status, body := r.c.execute(del, p, p.Confirm); status != 200 {
		t.Fatalf("execute: %d %s", status, body)
	}
	if r.groupListed(g) {
		t.Error("Kafka still lists the group")
	}
	if got := r.b.committed(g); len(got) != 0 {
		t.Errorf("positions left: %v", got)
	}
	id := r.journalID("action.group.delete")
	if id == 0 {
		t.Fatal("no entry action.group.delete in the journal")
	}

	// Its restoration: the group is made again at the positions of the journal, with no refusal of going back.
	rp := r.c.plan(action{"kind": "offsets.restore", "audit_id": id})
	if len(rp.Blockers) != 0 || len(rp.Changes) != 3 {
		t.Fatalf("restore plan: %+v", rp)
	}
	r.run(g, topic, action{"kind": "offsets.restore", "audit_id": id})
	r.same("after the restoration", r.held(g, topic), positions)
	waitFor(t, "Kafka to list the group again", 30*time.Second, func() bool { return r.groupListed(g) })
	t.Logf("fact: %s a deleted group is made again by the commit of its positions; ListGroups lists it", r.b.image)
}
