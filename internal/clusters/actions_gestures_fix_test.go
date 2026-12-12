package clusters

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/offsets"
	"koncierge/internal/store"
)

// newOffsetsApprovalRig is the approval rig with one cluster, o, that asks a second operator for every action on offsets.
func newOffsetsApprovalRig(t *testing.T) *approvalRig {
	t.Helper()
	dir := ldaptest.Start(t)
	r := serveRoles(t, fmt.Sprintf(`
auth:
  mode: ldap
  ldap:
    url: %s
    ca_file: %s
    bind_dn: %s
    bind_password: %s
    user_base_dn: %s
    group_base_dn: %s
    reader_groups: ["%s"]
clusters:
  - id: o
    sim: small
    actions: {enabled: true, approval: [offsets]}
    access: {operator_groups: ["%s", "%s"], reader_groups: ["%s"]}
`, dir.URL, filepath.ToSlash(dir.CAFile), ldaptest.ServiceDN, ldaptest.ServicePass, ldaptest.PeopleBase, ldaptest.GroupBase, ldaptest.ReaderGroupDN,
		ldaptest.OperatorGroupDN, ldaptest.UnusedGroupDN, ldaptest.ReaderGroupDN))
	return &approvalRig{rolesRig: r, alice: r.must("alice", ldaptest.AlicePassword), carol: r.must("carol", ldaptest.CarolPassword), bob: r.must("bob", ldaptest.BobPassword)}
}

func (r *approvalRig) commitsOn(cluster, group string) map[string]map[int32]int64 {
	r.t.Helper()
	s, err := r.mustCluster(cluster).src.Offsets(r.t.Context(), []string{}, []string{group})
	if err != nil {
		r.t.Fatal(err)
	}
	return s.Commits[group]
}

// A jump and a move by n are relative: the approver reads the positions that they resolve to, and approves those. Where they resolve to
// when the request is approved is what was approved or nothing: a commit from elsewhere in between gives plan_stale, and writes nothing.
// The author and the approver are two persons.
func TestApprovalOfARelativeRequestWritesWhatTheAuthorSawOrNothing(t *testing.T) {
	r := newOffsetsApprovalRig(t)
	before := r.commitsOn("o", "analytics")
	skip := actionBody{Kind: actOffsetsSkip, Group: "analytics", To: "shift:+3", Parts: skipParts(2)}
	shift := actionBody{Kind: actOffsetsReset, Group: "analytics", To: "shift:-1", Force: true, Topics: []string{"orders"}, Only: []int32{4}}

	// Approved with nothing changed: the positions that the author saw are written, and only those.
	req := r.accepted(r.alice, "o", skip, "")
	var kept struct {
		Changes []offsets.Change `json:"changes"`
	}
	if err := json.Unmarshal(r.state("o", req.ID).Preview, &kept); err != nil || len(kept.Changes) != 1 || kept.Changes[0].New != before["orders"][2]+3 {
		t.Fatalf("kept: %+v %v", kept, err)
	}
	if status, out := r.approve(r.alice, "o", req.ID, ""); status != 403 {
		t.Errorf("the author decides: %d %s", status, out)
	}
	if status, out := r.approve(r.carol, "o", req.ID, ""); status != 200 {
		t.Fatalf("approve: %d %s", status, out)
	}
	after := r.commitsOn("o", "analytics")
	for part, o := range after["orders"] {
		want := before["orders"][part]
		if part == 2 {
			want += 3
		}
		if o != want {
			t.Errorf("partition %d: %d, want %d", part, o, want)
		}
	}

	// A commit from elsewhere on the partition of the jump, between the request and the approval: stale, nothing written.
	for name, body := range map[string]actionBody{"jump": {Kind: actOffsetsSkip, Group: "analytics", To: "shift:+2", Parts: skipParts(3)}, "shift": shift} {
		req := r.accepted(r.alice, "o", body, "")
		part := int32(3)
		if name == "shift" {
			part = 4
		}
		if err := r.mustCluster("o").src.OffsetsCommit(r.t.Context(), "analytics", map[string]map[int32]int64{"orders": {part: 9}}); err != nil {
			t.Fatal(err)
		}
		moved := r.commitsOn("o", "analytics")
		if status, out := r.approve(r.carol, "o", req.ID, ""); status != 409 || !strings.Contains(out, "plan_stale") {
			t.Errorf("%s: %d %s", name, status, out)
		}
		if got := r.commitsOn("o", "analytics"); !equalCommits(got, moved) {
			t.Errorf("%s: written despite the refusal: %v, was %v", name, got, moved)
		}
		if got := r.state("o", req.ID); got.State != store.ApprovalPending {
			t.Errorf("%s: the request left pending: %s", name, got.State)
		}
		if n := len(r.auditsOf("action.offsets.skip")) + len(r.auditsOf("action.offsets.reset")); n != 1 {
			t.Errorf("%s: %d actions ran", name, n)
		}
	}
}

// commitOn writes positions of a group on the cluster of the rig, from elsewhere.
func (r *rig) commitOn(group string, positions map[string]map[int32]int64) {
	r.t.Helper()
	if err := r.c.src.OffsetsCommit(r.ctx, group, positions); err != nil {
		r.t.Fatal(err)
	}
}

// A position that left the log (the retention went past it): a step back brings it to the start and says so in the warning, a jump
// forward from it is refused with the line, never previewed as "n messages skipped".
func TestAPositionUnderTheStartOfTheLogIsBoundedOrRefused(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	r.commitOn("analytics", map[string]map[int32]int64{"orders": {0: 5}})
	if err := r.c.src.RecordsDelete(r.ctx, "orders", map[int32]int64{0: 40}); err != nil {
		t.Fatal(err)
	}
	if start := r.startsOf("orders")[0]; start != 40 {
		t.Fatalf("start of the log: %d", start)
	}
	back := r.plan(actionBody{Kind: actOffsetsReset, Group: "analytics", To: "shift:-3", Force: true, Topics: []string{"orders"}})
	var bounded bool
	for _, w := range back.Warnings {
		if w.Code == "shift_bounded" && strings.Contains(string(w.Detail), "orders/0") {
			bounded = true
		}
	}
	if !bounded {
		t.Errorf("a step back from a position under the start is not said bounded: %+v", back.Warnings)
	}
	for _, ch := range back.Changes {
		if ch.Partition == 0 && ch.New != 40 {
			t.Errorf("brought to %d, the start is 40", ch.New)
		}
	}
	for name, body := range map[string]actionBody{
		"jump":    {Kind: actOffsetsSkip, Group: "analytics", To: "shift:+1", Parts: skipParts(0)},
		"forward": {Kind: actOffsetsReset, Group: "analytics", To: "shift:+1", Topics: []string{"orders"}},
		"up to":   {Kind: actOffsetsSkip, Group: "analytics", To: "positions", Parts: skipParts(0), Positions: []positionIn{{"orders", 0, 60}}},
	} {
		p := r.plan(body)
		if !p.blockedBy("offsets_refused") || p.Blockers[0].Reason != "position_below_start" || len(p.Changes) != 0 {
			t.Errorf("%s: %+v changes %+v", name, p.Blockers, p.Changes)
		}
	}
}

// The scope of the form is the plan: a line retouched by hand never takes the other topics of the group out of it.
func TestARetouchedLineKeepsTheOtherTopicsOfThePlan(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	r.commitOn("analytics", map[string]map[int32]int64{"payments": {0: 1, 1: 1, 2: 1}})
	whole := r.plan(actionBody{Kind: actOffsetsReset, Group: "analytics", To: "latest", Force: true})
	topicsOf := func(p planIn) map[string]int {
		out := map[string]int{}
		for _, ch := range p.Changes {
			out[ch.Topic]++
		}
		return out
	}
	if got := topicsOf(whole); got["orders"] == 0 || got["payments"] != 3 {
		t.Fatalf("whole: %v", got)
	}
	retouched := actionBody{Kind: actOffsetsReset, Group: "analytics", To: "latest", Force: true, Positions: []positionIn{{"orders", 0, 11}}}
	p := r.plan(retouched)
	if got := topicsOf(p); got["orders"] != topicsOf(whole)["orders"] || got["payments"] != 3 {
		t.Fatalf("retouched: %v, whole %v", got, topicsOf(whole))
	}
	for _, ch := range p.Changes {
		if ch.Topic == "orders" && ch.Partition == 0 && ch.New != 11 {
			t.Errorf("the line typed: %+v", ch)
		}
	}
	r.apply(retouched)
	got := r.commitsOf("analytics")
	if got["orders"][0] != 11 || got["payments"][0] == 1 {
		t.Errorf("written: %v", got)
	}
}

// "Repositionner" from a row judges the bounds on the partitions of its scope: a partition left out that would go beyond its end
// does not block it.
func TestAMoveOnSomePartitionsIsJudgedOnThemAlone(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	ends := func() map[int32]int64 {
		s, err := r.c.src.Offsets(r.ctx, []string{"orders"}, []string{})
		if err != nil {
			t.Fatal(err)
		}
		return s.End["orders"]
	}
	r.commitOn("analytics", map[string]map[int32]int64{"orders": {0: ends()[0] - 1, 1: 5}})
	all := r.plan(actionBody{Kind: actOffsetsReset, Group: "analytics", To: "shift:+10", Topics: []string{"orders"}})
	if !all.blockedBy("offsets_refused") || all.Blockers[0].Reason != "shift_beyond_end" {
		t.Fatalf("the whole group: %+v", all.Blockers)
	}
	one := actionBody{Kind: actOffsetsReset, Group: "analytics", To: "shift:+10", Topics: []string{"orders"}, Only: []int32{1}}
	p := r.plan(one)
	if len(p.Blockers) != 0 || len(p.Changes) != 1 || p.Changes[0].Partition != 1 || p.Changes[0].New != 15 {
		t.Fatalf("one partition: %+v", p)
	}
	r.apply(one)
	if got := r.commitsOf("analytics")["orders"]; got[1] != 15 || got[0] != ends()[0]-1 {
		t.Errorf("written: %v", got)
	}
}

// "Fin du log" with a line retouched does not go stale at each attempt under traffic: only the line typed is covered by the fingerprint,
// the others follow the log. A line typed that moved (a commit from elsewhere) still does.
func TestLatestWithARetouchedLineSurvivesTraffic(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	body := actionBody{Kind: actOffsetsReset, Group: "analytics", To: "latest", Force: true, Topics: []string{"orders"}, Positions: []positionIn{{"orders", 0, 11}}}
	p := r.plan(body)
	if len(p.Blockers) != 0 || len(p.Changes) < 2 {
		t.Fatalf("plan: %+v", p)
	}
	// Traffic: the log of the other partitions grows.
	for i := 0; i < 3; i++ {
		r.produce("orders", 3, "k", []byte("v"))
		r.produce("orders", 4, "k", []byte("v"))
	}
	// What the preview said is what runs, though the ends it read have moved.
	if status, out := r.execute(body, p.Fingerprint, ""); status != 200 {
		t.Fatalf("under traffic: %d %s", status, out)
	}
	if got := r.commitsOf("analytics")["orders"]; got[0] != 11 {
		t.Errorf("written: %v", got)
	}
	// A commit from elsewhere on the line that is typed: stale.
	r.commitOn("analytics", map[string]map[int32]int64{"orders": {0: 3}})
	p = r.plan(body)
	r.commitOn("analytics", map[string]map[int32]int64{"orders": {0: 4}})
	if status, out := r.execute(body, p.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_stale") {
		t.Errorf("the line typed moved: %d %s", status, out)
	}
}
