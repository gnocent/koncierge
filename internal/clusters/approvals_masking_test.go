package clusters

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/store"
)

// A request is judged on the clear value of the masked fields only for an approver who reads them
// so, and only when its author did too.

// submitReplay makes a replay of t into dst wait for approval, as who, and gives its number.
func (m *maskedReplayRig) submitReplay(who *person, dst, value string) (int, int64) {
	m.t.Helper()
	p, _ := m.plan(who, dst, value)
	status, out := who.do("POST", "/api/v1/clusters/demo/actions/execute",
		executeBody{actionBody: actionBody{Kind: actTopicReplay, Topic: "t", Target: dst, Value: value}, Fingerprint: p.Fingerprint, Confirm: p.Confirm})
	var got struct {
		Approval approvalOut `json:"approval"`
	}
	if status == 202 {
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			m.t.Fatalf("%v: %s", err, out)
		}
	}
	return status, got.Approval.ID
}

// detail is the request as who reads it, with the preview of now.
func (m *maskedReplayRig) detail(who *person, id int64) detailIn {
	m.t.Helper()
	status, out := who.do("GET", fmt.Sprintf("/api/v1/clusters/demo/approvals/%d", id), nil)
	var d detailIn
	if status != 200 || json.Unmarshal([]byte(out), &d) != nil || d.PreviewNow == nil {
		m.t.Fatalf("detail: %d %s", status, out)
	}
	return d
}

// approve approves with the fingerprint of the preview of now that who saw, and runs the job it starts.
func (m *maskedReplayRig) approve(who *person, id int64, dst string) (int, string) {
	m.t.Helper()
	fp := m.detail(who, id).PreviewNow.Fingerprint
	status, out := who.do("POST", fmt.Sprintf("/api/v1/clusters/demo/approvals/%d/approve", id), map[string]string{"fingerprint": fp, "confirm": dst})
	if status == 200 {
		var res struct {
			Result struct {
				Replay int64 `json:"replay"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(out), &res); err != nil {
			m.t.Fatalf("%v: %s", err, out)
		}
		m.drain(res.Result.Replay)
	}
	return status, out
}

// An exempted operator who approves the replay of a masked author does not run the filter on the
// clear value: it is the author's, judged on what the author could read. A filter on a clear
// value that the author cannot read, however it came to be in the request, finds nothing.
func TestAnExemptedApproverDoesNotReadTheClearValueForAMaskedAuthor(t *testing.T) {
	m := newMaskedReplayRigOf(t, ", approval: [messages]")

	// What the author asks for, on what the author reads: the masked text. It is what runs.
	dst := m.target()
	status, id := m.submitReplay(m.alice, dst, replayMaskedEmail)
	if status != 202 {
		t.Fatalf("submit: %d", status)
	}
	d := m.detail(m.carol, id)
	if view := d.PreviewNow.replayView(t); !view.Masked || view.Messages != 15 {
		t.Errorf("the preview of now of the exempted approver is not the author's: %+v", view)
	}
	if status, out := m.approve(m.carol, id, dst); status != 200 {
		t.Fatalf("approve: %d %s", status, out)
	}
	if got := m.copied(dst); len(got) != 15 {
		t.Errorf("%d messages copied, the 15 that the author saw wanted", len(got))
	}

	// A request that asks for a clear value that its masked author never read (made by hand: the
	// plan of the author refuses it): the approval, by an exempted operator, copies nothing.
	dst = m.target()
	body, _ := json.Marshal(actionBody{Kind: actTopicReplay, Topic: "t", Target: dst, Value: "alice@x.org"})
	forged, err := m.st.AddApproval(m.ctx, store.Approval{Cluster: "demo", Kind: actTopicReplay, Target: "t", Request: body, Destructive: true, Confirm: dst, Author: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if d := m.detail(m.carol, forged.ID); d.PreviewNow.Error != nil || !d.PreviewNow.blockedBy("replay_empty") || d.CanApprove {
		t.Errorf("the approver reads the clear value for a masked author: %+v", d.PreviewNow)
	}
	if status, out := m.carol.do("POST", fmt.Sprintf("/api/v1/clusters/demo/approvals/%d/approve", forged.ID),
		map[string]string{"fingerprint": m.detail(m.carol, forged.ID).PreviewNow.Fingerprint, "confirm": dst}); status != 409 || !strings.Contains(out, "plan_blocked") {
		t.Errorf("approve: %d %s", status, out)
	}
	if got := m.copied(dst); len(got) != 0 {
		t.Errorf("%d messages copied", len(got))
	}

	// An exempted author and an exempted approver: the clear value, as before.
	dst = m.target()
	status, id = m.submitReplay(m.carol, dst, "alice@x.org")
	if status != 202 {
		t.Fatalf("submit: %d", status)
	}
	if status, out := m.approve(m.carol2, id, dst); status != 200 {
		t.Fatalf("approve: %d %s", status, out)
	}
	if got := m.copied(dst); len(got) != 15 {
		t.Errorf("%d messages copied", len(got))
	}

	// An exempted author and an approver who is masked: what the approver may not read does not
	// filter the copy.
	dst = m.target()
	status, id = m.submitReplay(m.carol, dst, "alice@x.org")
	if status != 202 {
		t.Fatalf("submit: %d", status)
	}
	if d := m.detail(m.alice, id); !d.PreviewNow.blockedBy("replay_empty") {
		t.Errorf("a masked approver reads the clear value: %+v", d.PreviewNow)
	}
	if status, _ := m.alice.do("POST", fmt.Sprintf("/api/v1/clusters/demo/approvals/%d/approve", id),
		map[string]string{"fingerprint": m.detail(m.alice, id).PreviewNow.Fingerprint, "confirm": dst}); status != 409 {
		t.Errorf("approve by a masked operator: %d", status)
	}
	if got := m.copied(dst); len(got) != 0 {
		t.Errorf("%d messages copied", len(got))
	}
}

// The approval of a replay is judged on the masking of the target too: a masked author's request
// toward a topic that does not mask what the source masks is refused at approval, whoever approves,
// and nothing is written; an exempted author may copy there.
func TestAnApprovedReplayOfAMaskedAuthorIsRefusedTowardAnUncoveredTarget(t *testing.T) {
	m := newMaskedReplayRigOf(t, ", approval: [messages]")

	dst := m.bare("plain")
	body, _ := json.Marshal(actionBody{Kind: actTopicReplay, Topic: "t", Target: dst, Value: replayMaskedEmail})
	forged, err := m.st.AddApproval(m.ctx, store.Approval{Cluster: "demo", Kind: actTopicReplay, Target: "t", Request: body, Destructive: true, Confirm: dst, Author: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	d := m.detail(m.carol, forged.ID)
	if !d.PreviewNow.blockedBy("replay_target_not_masked") || d.CanApprove {
		t.Errorf("the request toward an uncovered target can be approved: %+v", d.PreviewNow)
	}
	if status, out := m.carol.do("POST", fmt.Sprintf("/api/v1/clusters/demo/approvals/%d/approve", forged.ID),
		map[string]string{"fingerprint": d.PreviewNow.Fingerprint, "confirm": dst}); status != 409 || !strings.Contains(out, "plan_blocked") {
		t.Errorf("approve: %d %s", status, out)
	}
	if got := m.copied(dst); len(got) != 0 {
		t.Errorf("%d messages copied", len(got))
	}

	// An exempted author, approved by another exempted operator: the copy is allowed.
	dst = m.bare("plain")
	status, id := m.submitReplay(m.carol, dst, "alice@x.org")
	if status != 202 {
		t.Fatalf("submit: %d", status)
	}
	if status, out := m.approve(m.carol2, id, dst); status != 200 {
		t.Fatalf("approve: %d %s", status, out)
	}
	if got := m.copied(dst); len(got) != 15 {
		t.Errorf("%d messages copied", len(got))
	}
}

// An exempted author's request, approved by a masked operator, is judged for the masking of the target
// as the approver reads: toward a topic that does not mask what the source masks it is refused, and
// nothing is written.
func TestAnExemptedAuthorsReplayApprovedByAMaskedApproverIsRefusedTowardAnUncoveredTarget(t *testing.T) {
	m := newMaskedReplayRigOf(t, ", approval: [messages]")
	dst := m.bare("plain")
	status, id := m.submitReplay(m.carol, dst, "alice@x.org")
	if status != 202 {
		t.Fatalf("submit: %d", status)
	}
	d := m.detail(m.alice, id)
	if !d.PreviewNow.blockedBy("replay_target_not_masked") || d.CanApprove {
		t.Errorf("the masked approver can approve a copy toward an uncovered target: %+v", d.PreviewNow)
	}
	if status, out := m.alice.do("POST", fmt.Sprintf("/api/v1/clusters/demo/approvals/%d/approve", id),
		map[string]string{"fingerprint": d.PreviewNow.Fingerprint, "confirm": dst}); status != 409 || !strings.Contains(out, "plan_blocked") {
		t.Errorf("approve: %d %s", status, out)
	}
	if got := m.copied(dst); len(got) != 0 {
		t.Errorf("%d messages copied", len(got))
	}
}
