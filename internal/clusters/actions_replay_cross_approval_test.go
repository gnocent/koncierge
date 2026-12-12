package clusters

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/store"
)

// summary reads the summary of a cluster as someone is shown it.
func (r *crossRig) summary(who *person, id string) Summary {
	r.t.Helper()
	status, out := who.do("GET", "/api/v1/clusters", nil)
	var list struct {
		Items []Summary `json:"items"`
	}
	if status != 200 || json.Unmarshal([]byte(out), &list) != nil {
		r.t.Fatalf("clusters: %d %s", status, out)
	}
	for _, s := range list.Items {
		if s.ID == id {
			return s
		}
	}
	r.t.Fatalf("no cluster %s in %s", id, out)
	return Summary{}
}

// requests lists the requests of a cluster, in every state.
func (r *crossRig) requests(who *person, cluster string) []approvalOut {
	r.t.Helper()
	status, out := who.do("GET", "/api/v1/clusters/"+cluster+"/approvals?state=all", nil)
	var list struct {
		Items []approvalOut `json:"items"`
	}
	if status != 200 || json.Unmarshal([]byte(out), &list) != nil {
		r.t.Fatalf("approvals of %s: %d %s", cluster, status, out)
	}
	return list.Items
}

func (r *crossRig) requestDetail(who *person, cluster string, id int64) detailIn {
	r.t.Helper()
	status, out := who.do("GET", fmt.Sprintf("/api/v1/clusters/%s/approvals/%d", cluster, id), nil)
	var d detailIn
	if status != 200 || json.Unmarshal([]byte(out), &d) != nil {
		r.t.Fatalf("detail: %d %s", status, out)
	}
	return d
}

// A replay to another cluster waits for the approval when a family that only the target lists applies:
// the request is listed under the source, the preview of now and the right to decide are for an operator
// of both clusters, and an operator of the source alone neither sees the one nor decides.
func TestAReplayWaitsForTheFamilyOfTheTargetCluster(t *testing.T) {
	r := newCrossRig(t, crossOpts{bActions: ", approval: [messages]"})
	fill(t, r.fa, "t", 3, 10)
	body := replayBody("t-in", "b")
	p, _ := r.planned(r.olga, "a", body)
	status, out := r.execute(r.olga, "a", body, p)
	var made struct {
		Approval approvalOut `json:"approval"`
	}
	if status != 202 || json.Unmarshal([]byte(out), &made) != nil || made.Approval.ID == 0 || made.Approval.Kind != actTopicReplay {
		t.Fatalf("execute: %d %s", status, out)
	}
	id := made.Approval.ID
	if job, _ := r.a.replays.Active(r.ctx); job != nil {
		t.Fatalf("a replay started: %+v", job)
	}
	if got := r.log(r.b, "t-in", 0); len(got) != 0 {
		t.Fatalf("%d messages written before the approval", len(got))
	}

	// Under the source, not under the target; the tab shows for the source that lists no family.
	if n := len(r.requests(r.rita, "b")); n != 0 {
		t.Errorf("%d requests under the target", n)
	}
	if got := r.requests(r.rita, "a"); len(got) != 1 || got[0].ID != id {
		t.Fatalf("under the source: %+v", got)
	}
	if s := r.summary(r.olga, "a"); len(s.Approval) != 0 || s.ApprovalRequests != 1 || s.PendingApprovals != 0 {
		t.Errorf("a for the author: %+v", s)
	}
	if s := r.summary(r.rita, "a"); s.ApprovalRequests != 1 || s.PendingApprovals != 1 {
		t.Errorf("a for an operator of both: %+v", s)
	}
	if s := r.summary(r.sam, "a"); s.ApprovalRequests != 1 || s.PendingApprovals != 0 {
		t.Errorf("a for an operator of the source alone: %+v", s)
	}
	if s := r.summary(r.rita, "b"); len(s.Approval) != 1 || s.ApprovalRequests != 0 || s.PendingApprovals != 0 {
		t.Errorf("b: %+v", s)
	}

	// An operator of the source alone: the request, no preview of now, no decision.
	if got := r.requests(r.sam, "a"); len(got) != 1 || got[0].CanDecide {
		t.Errorf("sam lists: %+v", got)
	}
	if d := r.requestDetail(r.sam, "a", id); d.CanDecide || d.CanApprove || d.PreviewNow != nil {
		t.Errorf("sam reads: %+v", d)
	}
	path := fmt.Sprintf("/api/v1/clusters/a/approvals/%d/", id)
	if status, out := r.sam.do("POST", path+"approve", map[string]string{"fingerprint": p.Fingerprint, "confirm": "t-in"}); status != 403 {
		t.Errorf("sam approves: %d %s", status, out)
	}
	if status, out := r.sam.do("POST", path+"refuse", map[string]string{"reason": "no"}); status != 403 {
		t.Errorf("sam refuses: %d %s", status, out)
	}
	// Nor does the author decide.
	if d := r.requestDetail(r.olga, "a", id); d.CanDecide || d.CanApprove {
		t.Errorf("olga reads: %+v", d)
	}

	// An operator of both reads the preview of now, which says the target cluster.
	d := r.requestDetail(r.rita, "a", id)
	if !d.CanDecide || !d.CanApprove || d.PreviewNow == nil || d.PreviewNow.Error != nil {
		t.Fatalf("rita reads: %+v", d)
	}
	if v := d.PreviewNow.replayView(t); v.TargetCluster != "b" || v.Messages != 30 {
		t.Errorf("preview of now: %+v", v)
	}

	// The target cluster closed since: the request cannot be approved, and says why.
	r.b.Cfg.Actions.Enabled = false
	if d := r.requestDetail(r.rita, "a", id); d.CanApprove || d.PreviewNow == nil || d.PreviewNow.Error == nil || !strings.Contains(d.PreviewNow.Error.Error, "closed to actions") {
		t.Errorf("with the target closed: %+v", d.PreviewNow)
	}
	if status, out := r.rita.do("POST", path+"approve", map[string]string{"fingerprint": p.Fingerprint, "confirm": "t-in"}); status != 409 || !strings.Contains(out, "closed to actions") {
		t.Errorf("approve with the target closed: %d %s", status, out)
	}
	r.b.Cfg.Actions.Enabled = true

	// Approved by an operator of both: it runs under their name, on the target.
	status, out = r.rita.do("POST", path+"approve", map[string]string{"fingerprint": d.PreviewNow.Fingerprint, "confirm": "t-in"})
	if status != 200 {
		t.Fatalf("approve: %d %s", status, out)
	}
	var done struct {
		Result struct {
			Replay int64 `json:"replay"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(out), &done); err != nil || done.Result.Replay == 0 {
		t.Fatalf("no replay in %s", out)
	}
	if a := lastAuditOf(t, r); a.Action != "action.topic.replay" || a.Actor != "rita" || a.Target != "a/t" ||
		!strings.Contains(string(a.Details), `"target_cluster":"b"`) || !strings.Contains(string(a.Details), `"requested_by":"olga"`) {
		t.Errorf("audit: %+v %s", a, a.Details)
	}
	if job := r.drain(r.a, done.Result.Replay); job.State != store.ReplayDone || job.DoneMessages != 30 || job.TargetCluster != "b" || job.Actor != "rita" {
		t.Fatalf("job: %+v", job)
	}
	for part := range int32(3) {
		if got := r.log(r.b, "t-in", part); len(got) != 10 {
			t.Errorf("partition %d: %d messages", part, len(got))
		}
	}
}

// The family of either cluster is enough, and none is no request.
func TestAReplayIsSubmittedWhenOneOfTheTwoClustersListsAFamily(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts crossOpts
		want int
	}{
		{"the source lists messages", crossOpts{aActions: ", approval: [messages]"}, 202},
		{"the target lists all", crossOpts{bActions: ", approval: [all]"}, 202},
		{"both list one", crossOpts{aActions: ", approval: [messages]", bActions: ", approval: [messages]"}, 202},
		{"the target lists a family that does not apply", crossOpts{bActions: ", approval: [topics, placement]"}, 200},
		{"the target lists destructive, and a replay is destructive", crossOpts{bActions: ", approval: [destructive]"}, 202},
		{"neither", crossOpts{}, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newCrossRig(t, tc.opts)
			fill(t, r.fa, "t", 3, 10)
			// On the same cluster, the families of that cluster alone count.
			same := replayBody("t-in", "")
			p, _ := r.planned(r.olga, "a", same)
			wantSame := 200
			if strings.Contains(tc.opts.aActions, "approval") {
				wantSame = 202
			}
			status, out := r.execute(r.olga, "a", same, p)
			if status != wantSame {
				t.Fatalf("same cluster: %d %s", status, out)
			}
			if status == 200 {
				if err := r.a.replays.Cancel(r.ctx, "olga", jobOf(t, out)); err != nil {
					t.Fatal(err)
				}
			}
			body := replayBody("t-in", "b")
			p, _ = r.planned(r.olga, "a", body)
			if status, out := r.execute(r.olga, "a", body, p); status != tc.want {
				t.Fatalf("%d %s", status, out)
			}
		})
	}
}

// jobOf reads the job that an execution answers.
func jobOf(t *testing.T, out string) int64 {
	t.Helper()
	var res struct {
		Result struct {
			Replay int64 `json:"replay"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil || res.Result.Replay == 0 {
		t.Fatalf("no replay in %s: %v", out, err)
	}
	return res.Result.Replay
}
