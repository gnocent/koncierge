package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"

	"koncierge/internal/offsets"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// entriesNamed are the entries of the journal of one action.
func (r *rig) entriesNamed(action string) []store.AuditEntry {
	r.t.Helper()
	var out []store.AuditEntry
	for _, e := range r.audits() {
		if e.Action == action {
			out = append(out, e)
		}
	}
	return out
}

// groupHolds says whether the cluster still has the group: it holds positions or it is listed.
func (r *rig) groupHolds(name string) bool {
	r.t.Helper()
	if len(r.commitsOf(name)) > 0 {
		return true
	}
	topo, err := r.c.src.Topology(r.ctx)
	if err != nil {
		r.t.Fatal(err)
	}
	return topo.Group(name) != nil
}

// A deletion writes what its preview said: the preview writes nothing, the positions it lists are the ones the group held, the
// group is gone once it runs, the journal keeps the positions, and the name is typed again.
func TestAGroupDeletionIsWhatItsPreviewSaid(t *testing.T) {
	r := rigWith(t, gestesCluster)
	r.run(6)
	held := r.commitsOf("legacy-reporting")
	if len(held["orders.retry"]) == 0 {
		t.Fatalf("the preset group holds no position: %v", held)
	}
	body := actionBody{Kind: actGroupDelete, Group: "legacy-reporting"}
	p := r.plan(body)
	if len(p.Blockers) != 0 || !p.Destructive || p.Confirm != "legacy-reporting" || !p.Reversible {
		t.Fatalf("plan: %+v", p)
	}
	if !r.groupHolds("legacy-reporting") {
		t.Fatal("the preview wrote")
	}
	// The positions of the preview are the ones Kafka holds.
	if len(p.Changes) != len(held["orders.retry"]) {
		t.Fatalf("%d changes for %d positions", len(p.Changes), len(held["orders.retry"]))
	}
	for _, ch := range p.Changes {
		if ch.Group != "legacy-reporting" || ch.New != offsets.None || ch.Old != held[ch.Topic][ch.Partition] {
			t.Errorf("change %+v, the group held %d", ch, held[ch.Topic][ch.Partition])
		}
	}
	var after groupDeleteView
	if err := json.Unmarshal(p.After, &after); err != nil || after.Positions != len(held["orders.retry"]) || len(after.Topics) != 1 || after.Topics[0].Topic != "orders.retry" || after.Earliest < after.Latest || after.None != after.Positions {
		t.Errorf("view: %s %v", p.After, err)
	}
	if !p.warns("auto_reset_unknown") {
		t.Errorf("warnings: %+v", p.Warnings)
	}
	// The name typed again.
	if status, out := r.execute(body, p.Fingerprint, "something else"); status != 400 || !strings.Contains(string(out), "confirm_mismatch") {
		t.Errorf("without the name: %d %s", status, out)
	}
	if !r.groupHolds("legacy-reporting") {
		t.Fatal("deleted without the name")
	}
	if status, out := r.execute(body, p.Fingerprint, p.Confirm); status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	if r.groupHolds("legacy-reporting") {
		t.Errorf("the group is still there: %v", r.commitsOf("legacy-reporting"))
	}
	// The journal holds the gesture and the positions it erased, from which the group is made again (the next step).
	done := r.entriesNamed("action.group.delete")
	if len(done) != 1 || !strings.Contains(string(done[0].Details), `"changes"`) || !strings.Contains(string(done[0].Details), `"done"`) {
		t.Fatalf("journal: %+v", done)
	}
	var d struct {
		Changes []offsets.Change `json:"changes"`
	}
	if err := json.Unmarshal(done[0].Details, &d); err != nil || len(d.Changes) != len(p.Changes) {
		t.Errorf("positions in the journal: %s", done[0].Details)
	}
}

// What changed between the preview and the launch is refused, nothing is written: a commit from elsewhere (the positions are
// covered), a member that appeared (the group reads again), and the group that has members at the preview is not offered.
func TestAGroupDeletionIsRefusedWhenTheStateChanged(t *testing.T) {
	r := rigWith(t, gestesCluster)
	r.run(6)
	body := actionBody{Kind: actGroupDelete, Group: "legacy-reporting"}
	p := r.plan(body)
	r.commitOn("legacy-reporting", map[string]map[int32]int64{"orders.retry": {0: 1}})
	if status, out := r.execute(body, p.Fingerprint, p.Confirm); status != 409 || !strings.Contains(string(out), "plan_stale") {
		t.Errorf("a commit from elsewhere: %d %s", status, out)
	}
	if got := r.commitsOf("legacy-reporting")["orders.retry"][0]; got != 1 {
		t.Errorf("what the other commit wrote must stay: %d", got)
	}
	p = r.plan(body)
	if err := r.sim.SetGroupBehaviour("legacy-reporting", sim.CaughtUp); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	if status, out := r.execute(body, p.Fingerprint, p.Confirm); status != 409 {
		t.Errorf("a member that came: %d %s", status, out)
	}
	if !r.groupHolds("legacy-reporting") {
		t.Error("the group was deleted with a member")
	}
	// A group that has members: a blocker at the preview.
	if p := r.plan(actionBody{Kind: actGroupDelete, Group: "invoices-static"}); !p.blockedBy("group_active") {
		t.Errorf("a group with members: %+v", p.Blockers)
	}
	if status, _ := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actGroupDelete, Group: "nope"}); status != 404 {
		t.Errorf("an unknown group: %d", status)
	}
	if status, _ := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actGroupDelete, Group: "legacy-reporting", Topics: []string{"orders"}}); status != 400 {
		t.Errorf("a field that the deletion does not read: %d", status)
	}
}

// refusingDelete is a source whose broker refuses the deletion of a group, after having looked at what the journal held.
type refusingDelete struct {
	source.Source
	look func()
}

func (s refusingDelete) GroupDelete(context.Context, string) error {
	s.look()
	return errors.New("boom")
}

// The entry "started", with the positions, is written before the deletion: a deletion that fails leaves it, and the failure its own entry.
func TestAGroupDeletionKeepsItsPositionsEvenIfTheWriteFails(t *testing.T) {
	r := rigWith(t, gestesCluster)
	r.run(6)
	r.c.src = refusingDelete{r.c.src, func() {
		// At the moment of the write the entry "started" is in the journal, with the positions the write would erase.
		started := r.entriesNamed("action.started.group.delete")
		if len(started) != 1 || !strings.Contains(string(started[0].Details), `"changes"`) || !strings.Contains(string(started[0].Details), `"started"`) {
			t.Errorf("before the write the journal holds: %+v", started)
		}
	}}
	body := actionBody{Kind: actGroupDelete, Group: "legacy-reporting"}
	p := r.plan(body)
	if status, _ := r.execute(body, p.Fingerprint, p.Confirm); status != 502 {
		t.Fatalf("a refused deletion: %d", status)
	}
	failed := r.entriesNamed("action.failed.group.delete")
	if len(failed) != 1 || !strings.Contains(string(failed[0].Details), `"changes"`) || !strings.Contains(string(failed[0].Details), "boom") {
		t.Fatalf("the failure: %+v", failed)
	}
	if !r.groupHolds("legacy-reporting") {
		t.Error("the group is gone, the write failed")
	}
}

// A deletion is a write of the positions of the group (its consumers have not moved them: ForgetAdvances), a removal of a member is
// none; the deletion is refused for a share group and a group of the streams type, as every gesture of the group page.
func TestAGroupDeletionIsWiredWithTheOtherGestures(t *testing.T) {
	if !isOffsetsKind(actGroupDelete) || isOffsetsKind(actGroupRemoveMember) {
		t.Error("group.delete writes positions, group.remove_member does not")
	}
	r := rigWith(t, gestesCluster)
	r.run(4)
	r.withShare(source.Group{Name: "kstreams", State: "Empty", Type: "streams", ProtocolType: "streams"})
	r.refusedAs("streams_group", "the deletion of a streams group", actionBody{Kind: actGroupDelete, Group: "kstreams"})
	r.refusedAs("share_group", "the deletion of a share group", actionBody{Kind: actGroupDelete, Group: "share-g"})
	// A streams application (classic group on its internal topics) is only told.
	if p := r.plan(actionBody{Kind: actGroupDelete, Group: "billing-aggregator"}); !p.warns("streams_app") || p.blockedBy("streams_app") {
		t.Errorf("a streams application: %+v %+v", p.Blockers, p.Warnings)
	}
}

// The restoration of a deletion makes the group again, at the positions of the journal, with no blocker of "going back" (it is
// wanted); it is refused when the group has members, when a partition is gone since, and a commit made since is told and covered.
func TestTheRestorationOfAGroupDeletion(t *testing.T) {
	r := rigWith(t, gestesCluster)
	r.run(6)
	held := r.commitsOf("legacy-reporting")
	r.apply(actionBody{Kind: actGroupDelete, Group: "legacy-reporting"})
	if r.groupHolds("legacy-reporting") {
		t.Fatal("not deleted")
	}
	entry := r.entriesNamed("action.group.delete")[0]
	restore := actionBody{Kind: actOffsetsRestore, AuditID: entry.ID}
	p := r.plan(restore)
	if len(p.Blockers) != 0 || len(p.Changes) != len(held["orders.retry"]) {
		t.Fatalf("plan: %+v", p)
	}
	if r.groupHolds("legacy-reporting") {
		t.Fatal("the preview wrote")
	}
	// A commit from elsewhere between the preview and the launch: the group exists, the plan is stale.
	r.commitOn("legacy-reporting", map[string]map[int32]int64{"orders.retry": {0: 1}})
	if status, out := r.execute(restore, p.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_stale") {
		t.Errorf("a commit from elsewhere: %d %s", status, out)
	}
	if got := r.commitsOf("legacy-reporting")["orders.retry"]; len(got) != 1 {
		t.Errorf("what the other commit wrote must stay alone: %v", got)
	}
	// The group has positions now: the restoration says it overwrites them.
	p = r.plan(restore)
	if !p.warns("restore_overwrites") {
		t.Errorf("warnings: %+v", p.Warnings)
	}
	// A group that has members is not written.
	if err := r.sim.SetGroupBehaviour("legacy-reporting", sim.CaughtUp); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	if p := r.plan(restore); !p.blockedBy("group_active") {
		t.Errorf("a group with members: %+v", p.Blockers)
	}
	if err := r.sim.SetGroupBehaviour("legacy-reporting", sim.Stopped); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	r.apply(restore)
	got := r.commitsOf("legacy-reporting")["orders.retry"]
	for id, v := range held["orders.retry"] {
		if got[id] != v {
			t.Errorf("partition %d: %d, the journal said %d", id, got[id], v)
		}
	}
}

// A partition gone since the deletion refuses the restoration, and names it.
func TestTheRestorationOfAGroupDeletionNamesTheGonePartitions(t *testing.T) {
	r := rigWith(t, gestesCluster)
	r.run(4)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "short-lived", Partitions: 2, RF: 3, Messages: 100}); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	r.commitOn("gone-g", map[string]map[int32]int64{"short-lived": {0: 3, 1: 4}})
	r.run(2)
	r.apply(actionBody{Kind: actGroupDelete, Group: "gone-g"})
	if err := r.c.src.TopicDelete(r.ctx, "short-lived"); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	p := r.plan(actionBody{Kind: actOffsetsRestore, AuditID: r.entriesNamed("action.group.delete")[0].ID})
	if !p.blockedBy("restore_partitions_gone") || !strings.Contains(string(p.Blockers[0].Detail), "short-lived/0") {
		t.Errorf("blockers: %+v", p.Blockers)
	}
}

func (r *rig) membersOf(group string) []source.Member {
	r.t.Helper()
	topo, err := r.c.src.Topology(r.ctx)
	if err != nil {
		r.t.Fatal(err)
	}
	return topo.Group(group).Members
}

func (r *rig) staticOf(group string) source.Member {
	r.t.Helper()
	for _, m := range r.membersOf(group) {
		if m.InstanceID != "" {
			return m
		}
	}
	r.t.Fatalf("%s has no static member", group)
	return source.Member{}
}

// A removal writes what its preview said: the member and the partitions it frees are those the preview named, the others stay under
// their identifiers and take them over, and no position is touched.
func TestARemovalOfAStaticMemberIsWhatItsPreviewSaid(t *testing.T) {
	r := rigWith(t, gestesCluster)
	r.run(6)
	m := r.staticOf("invoices-static")
	positions := r.commitsOf("invoices-static")
	body := actionBody{Kind: actGroupRemoveMember, Group: "invoices-static", Member: m.ID, Instance: m.InstanceID}
	p := r.plan(body)
	if len(p.Blockers) != 0 || p.Destructive {
		t.Fatalf("plan: %+v", p)
	}
	var view memberRemoveView
	if err := json.Unmarshal(p.After, &view); err != nil || view.Member.ID != m.ID || view.Member.Partitions != len(m.Assigned["orders.retry"]) || len(view.Stays) != 1 || view.Empty {
		t.Fatalf("view: %s %v", p.After, err)
	}
	if !p.warns("group_rebalances") {
		t.Errorf("warnings: %+v", p.Warnings)
	}
	if len(r.membersOf("invoices-static")) != 2 {
		t.Fatal("the preview wrote")
	}
	if status, out := r.execute(body, p.Fingerprint, ""); status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	left := r.membersOf("invoices-static")
	if len(left) != 1 || left[0].ID != view.Stays[0].ID || len(left[0].Assigned["orders.retry"]) != 6 {
		t.Errorf("after the removal: %+v, the preview said %+v stays", left, view.Stays)
	}
	if got := r.commitsOf("invoices-static"); !equalCommits(got, positions) {
		t.Errorf("positions moved: %v then %v", positions, got)
	}
	if e := r.entriesNamed("action.group.remove_member"); len(e) != 1 {
		t.Errorf("journal: %+v", e)
	}
}

// What a removal refuses: no instance (a dynamic member), an instance that nobody holds, an identifier that is not the member's.
func TestARemovalNeedsTheMemberAsRead(t *testing.T) {
	r := rigWith(t, gestesCluster)
	r.run(4)
	m := r.staticOf("invoices-static")
	for name, body := range map[string]actionBody{
		"no instance": {Kind: actGroupRemoveMember, Group: "invoices-static", Member: m.ID},
		"no member":   {Kind: actGroupRemoveMember, Group: "invoices-static", Instance: m.InstanceID},
		"no group":    {Kind: actGroupRemoveMember, Member: m.ID, Instance: m.InstanceID},
		"a topic":     {Kind: actGroupRemoveMember, Group: "invoices-static", Member: m.ID, Instance: m.InstanceID, Topic: "orders"},
	} {
		if status, _ := r.post("/api/v1/clusters/demo/actions/plan", body); status != 400 {
			t.Errorf("%s: %d", name, status)
		}
	}
	if p := r.plan(actionBody{Kind: actGroupRemoveMember, Group: "invoices-static", Member: m.ID, Instance: "no-such-pod"}); !p.blockedBy("member_unknown") {
		t.Errorf("an instance that nobody holds: %+v", p.Blockers)
	}
	if p := r.plan(actionBody{Kind: actGroupRemoveMember, Group: "invoices-static", Member: "an-old-id", Instance: m.InstanceID}); !p.blockedBy("member_unknown") {
		t.Errorf("an identifier that is not the member's: %+v", p.Blockers)
	}
	if status, _ := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actGroupRemoveMember, Group: "nope", Member: "a", Instance: "b"}); status != 404 {
		t.Errorf("an unknown group: %d", status)
	}
	r.withShare(source.Group{Name: "kstreams", State: "Empty", Type: "streams", ProtocolType: "streams"})
	r.refusedAs("streams_group", "a member of a streams group", actionBody{Kind: actGroupRemoveMember, Group: "kstreams", Member: "a", Instance: "b"})
	r.refusedAs("share_group", "a member of a share group", actionBody{Kind: actGroupRemoveMember, Group: "share-g", Member: "a", Instance: "b"})
}

// The member came back under another identifier between the preview and the launch: the plan is stale, nothing is removed. And a
// Kafka that refuses it all the same (FENCED_INSTANCE_ID in the window of the race) is told, with the member still there.
func TestARemovalIsStaleWhenTheMemberCameBack(t *testing.T) {
	r := rigWith(t, gestesCluster)
	r.run(4)
	m := r.staticOf("invoices-static")
	body := actionBody{Kind: actGroupRemoveMember, Group: "invoices-static", Member: m.ID, Instance: m.InstanceID}
	p := r.plan(body)
	if err := r.sim.SetGroupMembers("invoices-static", 2); err != nil { // a rebalance: new identifiers, the instance stays
		t.Fatal(err)
	}
	if now := r.staticOf("invoices-static"); now.ID == m.ID || now.InstanceID != m.InstanceID {
		t.Fatalf("the member did not come back under another identifier: %+v", now)
	}
	if status, out := r.execute(body, p.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_stale") {
		t.Errorf("a member that came back: %d %s", status, out)
	}
	if len(r.membersOf("invoices-static")) != 2 {
		t.Error("a member was removed")
	}
	// The window of the race: the plan is the one of now, and Kafka fences the old identifier.
	r.c.src = fencingSource{r.c.src}
	cur := r.staticOf("invoices-static")
	body = actionBody{Kind: actGroupRemoveMember, Group: "invoices-static", Member: cur.ID, Instance: cur.InstanceID}
	p = r.plan(body)
	status, out := r.execute(body, p.Fingerprint, "")
	if status != 502 || !strings.Contains(string(out), "FENCED_INSTANCE_ID") {
		t.Errorf("a member fenced by Kafka: %d %s", status, out)
	}
	if e := r.entriesNamed("action.failed.group.remove_member"); len(e) != 1 {
		t.Errorf("journal: %+v", e)
	}
}

type fencingSource struct{ source.Source }

func (fencingSource) MemberRemove(context.Context, string, string, string) error {
	return fmt.Errorf("remove member: %w", kerr.FencedInstanceID)
}

// The last member leaving makes the group empty, and the preview says so.
func TestRemovingTheLastMemberSaysTheGroupBecomesEmpty(t *testing.T) {
	r := rigWith(t, gestesCluster)
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "solo", Topics: []string{"orders.retry"}, Members: 1, Instances: []string{"solo-pod"}}); err != nil {
		t.Fatal(err)
	}
	r.run(4)
	m := r.staticOf("solo")
	body := actionBody{Kind: actGroupRemoveMember, Group: "solo", Member: m.ID, Instance: m.InstanceID}
	p := r.plan(body)
	if !p.warns("group_becomes_empty") {
		t.Errorf("warnings: %+v", p.Warnings)
	}
	r.apply(body)
	r.run(2)
	if got := r.membersOf("solo"); len(got) != 0 {
		t.Errorf("members: %+v", got)
	}
}

// An identifier that is not the one of the instance is refused at the execution as at the preview: a preview that was blocked gives a
// fingerprint all the same, and sent back with its body it must not reach Kafka (which would answer FENCED_INSTANCE_ID, a 502 after
// the entry of the journal): 409, nothing written, nothing in the journal.
func TestARemovalOfAnUnknownIdentifierIsRefusedAtTheExecution(t *testing.T) {
	r := rigWith(t, gestesCluster)
	r.run(4)
	m := r.staticOf("invoices-static")
	body := actionBody{Kind: actGroupRemoveMember, Group: "invoices-static", Member: "an-old-id", Instance: m.InstanceID}
	p := r.plan(body)
	if !p.blockedBy("member_unknown") || p.Fingerprint == "" {
		t.Fatalf("the preview: %+v", p.Blockers)
	}
	status, out := r.execute(body, p.Fingerprint, "")
	if status != 409 || !strings.Contains(string(out), "member_unknown") {
		t.Errorf("an identifier that is not the member's, executed: %d %s", status, out)
	}
	if len(r.membersOf("invoices-static")) != 2 || len(r.audits()) != 0 {
		t.Errorf("something was written: %d members, %d entries", len(r.membersOf("invoices-static")), len(r.audits()))
	}
}

// "Its partitions no longer advance since X" is said when the stream of commits saw the advances and none came for a while; it is the date
// of the last advance on a partition of the member, never a countdown nor an absence. A partition that advanced a moment ago is told
// "seems alive" instead, and without the stream nothing is said.
func TestARemovalSaysSinceWhenItsPartitionsStoodStill(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: gestes\n    actions: {enabled: true}\n    collect: {consumer_offsets: true}\n")
	r.run(10)
	m := r.staticOf("invoices-static")
	body := actionBody{Kind: actGroupRemoveMember, Group: "invoices-static", Member: m.ID, Instance: m.InstanceID}
	stalled := func(p planIn) *int64 {
		var view memberRemoveView
		if err := json.Unmarshal(p.After, &view); err != nil {
			t.Fatal(err)
		}
		return view.StalledSince
	}
	p := r.plan(body)
	if stalled(p) != nil || !p.warns("member_seems_alive") {
		t.Errorf("partitions that just advanced: since %v, warnings %+v", stalled(p), p.Warnings)
	}
	var last int64
	for topic, ids := range m.Assigned {
		for _, id := range ids {
			last = max(last, r.c.coll.PartitionAdvances("invoices-static")[source.PartitionRef{Topic: topic, Partition: id}])
		}
	}
	// The members stay and their positions stop (they commit the same offset): the last advance is the one of before.
	if err := r.sim.SetGroupBehaviour("invoices-static", sim.Stuck); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(10 * time.Minute)
	p = r.plan(body)
	if got := stalled(p); got == nil || *got < last || *got > last+int64(time.Minute/time.Millisecond) || r.clk.Now().UnixMilli()-*got < int64(10*time.Minute/time.Millisecond) {
		t.Errorf("partitions that stand still: since %v, the last advance seen was %d", got, last)
	}
	// Without the stream nothing is known of the advances: nothing is said.
	r2 := rigWith(t, gestesCluster)
	r2.run(10)
	m2 := r2.staticOf("invoices-static")
	if err := r2.sim.SetGroupBehaviour("invoices-static", sim.Stuck); err != nil {
		t.Fatal(err)
	}
	r2.clk.Advance(10 * time.Minute)
	if got := stalled(r2.plan(actionBody{Kind: actGroupRemoveMember, Group: "invoices-static", Member: m2.ID, Instance: m2.InstanceID})); got != nil {
		t.Errorf("without the stream: since %v", got)
	}
}
