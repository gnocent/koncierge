package clusters

import (
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/offsets"
	"koncierge/internal/source"
)

const shareRefusal = "the positions of a share group are held by the broker: Koncierge does not change them"

// withShare gives the cluster of the rig a share group and, when asked, groups of the other types, to
// every action as to the collection.
func (r *rig) withShare(extra ...source.Group) {
	r.t.Helper()
	fake := &shareFake{Source: r.sim, state: "Empty", lags: map[int32]int64{0: 3}, extra: extra}
	r.c.src = fake
	r.c.coll.SetSource(fake)
	r.run(2)
}

// withoutShare gives the cluster back its own groups: the same transfer is then a plan like any other.
func (r *rig) withoutShare() {
	r.t.Helper()
	r.c.src = r.sim
	r.c.coll.SetSource(r.sim)
	r.run(2)
}

// refused wants the preview of an action to be refused as 409 share_group, and its execution too.
func (r *rig) refused(name string, body actionBody) {
	r.t.Helper()
	status, out := r.post("/api/v1/clusters/demo/actions/plan", body)
	var e struct {
		Code  string `json:"code"`
		Error string `json:"error"`
	}
	_ = json.Unmarshal(out, &e)
	if status != 409 || e.Code != "share_group" || e.Error != shareRefusal {
		r.t.Errorf("%s, plan: %d %s", name, status, out)
	}
	// What a preview would have said does not matter: an execution of any fingerprint is refused the same.
	if status, out := r.execute(body, "whatever", body.Group); status != 409 || !strings.Contains(string(out), "share_group") {
		r.t.Errorf("%s, execute: %d %s", name, status, out)
	}
}

// The six actions on offsets are refused from their preview when a group they name is a share group
// (essay A1: the preview promised a change, and the execution failed with GROUP_ID_NOT_FOUND): the
// group of a reset, a deletion or a cleaning, and the group, the source or the target of an alignment
// or of a transfer, or a group of the entry of the journal to restore.
func TestTheSixActionsOnOffsetsAreRefusedForAShareGroup(t *testing.T) {
	r := rigWith(t, openCluster)
	r.withShare()
	topics := []string{"audit-log"}
	r.refused("reset", actionBody{Kind: actOffsetsReset, Group: "share-g", To: "earliest", Topics: topics})
	r.refused("align", actionBody{Kind: actOffsetsAlign, Group: "share-g", Source: "analytics", Topics: topics})
	r.refused("align from a share group", actionBody{Kind: actOffsetsAlign, Group: "analytics", Source: "share-g", Topics: topics})
	r.refused("align several", actionBody{Kind: actOffsetsAlign, Groups: []string{"analytics", "share-g"}, Source: "analytics", Topics: topics})
	r.refused("delete", actionBody{Kind: actOffsetsDelete, Group: "share-g", Topics: topics})
	r.refused("delete several", actionBody{Kind: actOffsetsDelete, Groups: []string{"analytics", "share-g"}, Topics: topics})
	r.refused("clean", actionBody{Kind: actOffsetsClean, Group: "share-g", Topics: topics})
	r.refused("transfer from", actionBody{Kind: actOffsetsTransfer, Group: "analytics", Source: "share-g", Topic: "audit-log"})
	r.refused("transfer to", actionBody{Kind: actOffsetsTransfer, Group: "share-g", Source: "analytics", Topic: "orders"})

	// A restoration: the entry of the journal holds changes of the share group.
	if err := r.server.Store().Audit(r.ctx, "tester", "action.offsets.reset", "demo/share-g",
		map[string]any{"changes": []offsets.Change{{Group: "share-g", Topic: "audit-log", Partition: 0, Old: 5, New: 0}}}); err != nil {
		t.Fatal(err)
	}
	r.refused("restore", actionBody{Kind: actOffsetsRestore, AuditID: r.lastAudit().ID})
}

// The others stay as they were: a classic group is changed, and so is one of the consumer or streams
// type; a cleaning that names no group reaches the groups with commits only, whatever share groups
// the cluster has; the target of a transfer that is a new group is no share group.
func TestTheOtherGroupsAreStillChanged(t *testing.T) {
	r := rigWith(t, openCluster)
	r.withShare(
		source.Group{Name: "kip848", State: "Empty", Type: "consumer", ProtocolType: "consumer"},
		source.Group{Name: "kstreams", State: "Empty", Type: "streams", ProtocolType: "streams"},
	)
	if p := r.plan(actionBody{Kind: actOffsetsReset, Group: "analytics", To: "latest"}); len(p.Changes) == 0 || len(p.Blockers) != 0 {
		t.Errorf("reset of a classic group: %+v", p)
	}
	r.apply(actionBody{Kind: actOffsetsReset, Group: "analytics", To: "latest"})
	for _, g := range []string{"kip848", "kstreams"} {
		status, out := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actOffsetsReset, Group: g, To: "latest", Topics: []string{"orders"}})
		if status != 200 {
			t.Errorf("reset of %s: %d %s", g, status, out)
		}
	}
	if p := r.plan(actionBody{Kind: actOffsetsClean, Topics: []string{"audit-log"}}); p.Kind != actOffsetsClean {
		t.Errorf("clean with no group named: %+v", p)
	}
	if p := r.plan(actionBody{Kind: actOffsetsTransfer, Group: "a-new-group", Source: "analytics", Topic: "orders"}); len(p.Blockers) != 0 || len(p.Changes) == 0 {
		t.Errorf("transfer to a new group: %+v", p)
	}
}

// A cluster whose actions wait for a second operator does not turn the refusal into a request: it is
// refused before anything is submitted, as it is for the preview.
func TestAShareGroupIsNotSubmittedForApproval(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    actions: {enabled: true, approval: [destructive]}\n")
	r.withShare()
	// Erasing the source of a transfer is destructive, which this cluster submits: without the guard its
	// preview has no blocker, and the execution waits for a second operator.
	body := actionBody{Kind: actOffsetsTransfer, Group: "share-g", Source: "analytics", Topic: "orders", Erase: true}
	r.refused("transfer", body)
	r.withoutShare()
	if p := r.plan(body); len(p.Blockers) != 0 || !p.Destructive {
		t.Fatalf("what the guard stops is a plan that would be submitted: %+v", p)
	}
}
