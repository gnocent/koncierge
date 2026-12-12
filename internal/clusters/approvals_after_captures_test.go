package clusters

import (
	"encoding/json"
	"fmt"
	"testing"
)

// madeRequest sends a replay of t on a to t-in on b, which b submits to a second operator, and gives the number of the request.
func (r *crossRig) madeRequest() int64 {
	r.t.Helper()
	fill(r.t, r.fa, "t", 3, 10)
	body := replayBody("t-in", "b")
	p, _ := r.planned(r.olga, "a", body)
	status, out := r.execute(r.olga, "a", body, p)
	var made struct {
		Approval approvalOut `json:"approval"`
	}
	if status != 202 || json.Unmarshal([]byte(out), &made) != nil {
		r.t.Fatalf("execute: %d %s", status, out)
	}
	return made.Approval.ID
}

// The detail of a request gives the displayed name of the cluster that the replay writes to, to whoever may read it:
// an operator of the source alone does not list the target, and cannot read its name anywhere else.
func TestACrossReplayRequestGivesTheNameOfTheTarget(t *testing.T) {
	r := newCrossRig(t, crossOpts{bActions: ", approval: [messages]"})
	id := r.madeRequest()
	for name, who := range map[string]*person{"olga": r.olga, "rita": r.rita, "sam": r.sam} {
		status, out := who.do("GET", fmt.Sprintf("/api/v1/clusters/a/approvals/%d", id), nil)
		var d struct {
			TargetCluster     string `json:"target_cluster"`
			TargetClusterName string `json:"target_cluster_name"`
		}
		if status != 200 || json.Unmarshal([]byte(out), &d) != nil {
			t.Fatalf("%s: %d %s", name, status, out)
		}
		if d.TargetCluster != "b" || d.TargetClusterName != "B" {
			t.Errorf("%s: target %q, named %q", name, d.TargetCluster, d.TargetClusterName)
		}
	}
}

// With only one registry among the two clusters, the warning says which of them has none (and none of the two
// when the registries are not the same).
func TestACrossReplayWarningSaysWhichSideHasNoRegistry(t *testing.T) {
	registry := func(url string) string { return fmt.Sprintf(", schema_registry: {urls: [%q]}", url) }
	for _, tc := range []struct {
		name           string
		aExtra, bExtra string
		side           string
	}{
		{"the target has none", registry("http://ra:8081"), "", "target"},
		{"the source has none", "", registry("http://rb:8081"), "source"},
		{"not the same", registry("http://ra:8081"), registry("http://rb:8081"), ""},
	} {
		r := newCrossRig(t, crossOpts{aExtra: tc.aExtra, bExtra: tc.bExtra})
		fill(t, r.fa, "t", 3, 10)
		p, _ := r.planned(r.olga, "a", replayBody("t-in", "b"))
		found := false
		for _, n := range p.Warnings {
			if n.Code == "schema_ids_untranslated" {
				found = true
				if n.Side != tc.side {
					t.Errorf("%s: side %q, want %q (%+v)", tc.name, n.Side, tc.side, n)
				}
			}
		}
		if !found {
			t.Errorf("%s: no warning: %+v", tc.name, p.Warnings)
		}
	}
}

// On a cluster that lists no family, the summary of an operator still counts the request once it is decided, so that the
// tab of the requests stays and the request can be reached; a cluster with no request at all counts none.
func TestTheSummaryKeepsCountingARequestOnceDecided(t *testing.T) {
	r := newCrossRig(t, crossOpts{bActions: ", approval: [messages]"})
	if s := r.summary(r.sam, "a"); s.ApprovalRequests != 0 {
		t.Errorf("before any request: %+v", s)
	}
	id := r.madeRequest()
	status, out := r.rita.do("POST", fmt.Sprintf("/api/v1/clusters/a/approvals/%d/refuse", id), map[string]string{"reason": "no"})
	if status != 200 {
		t.Fatalf("refuse: %d %s", status, out)
	}
	for name, who := range map[string]*person{"olga": r.olga, "rita": r.rita, "sam": r.sam} {
		if s := r.summary(who, "a"); s.ApprovalRequests != 1 || s.PendingApprovals != 0 {
			t.Errorf("%s, once refused: %+v", name, s)
		}
	}
}
