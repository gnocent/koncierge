package clusters

import (
	"encoding/json"
	"net/url"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/collector"
	"koncierge/internal/config"
)

func remediesRig(t *testing.T) (*rolesRig, *Cluster) {
	t.Helper()
	rr := serveRoles(t, `
auth:
  mode: local
clusters:
  - {id: late, name: Late, sim: retard, actions: {enabled: true}}
  - {id: shut, name: Shut, sim: retard}
`)
	for _, id := range []string{"late", "shut"} {
		c, _ := rr.reg.Get(id)
		if _, _, err := c.liveIssues(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	rr.addLocal("root", auth.RoleOperator, nil)
	rr.addLocal("lena", auth.RoleNone, map[string]auth.Role{"late": auth.RoleReader, "shut": auth.RoleOperator})
	c, _ := rr.reg.Get("late")
	return rr, c
}

func (rr *rolesRig) remedies(who, cluster, query string, v any) int {
	rr.t.Helper()
	status, body := rr.must(who, localPassword).do("GET", "/api/v1/clusters/"+cluster+"/remedies"+query, nil)
	if v != nil && status == 200 {
		if err := json.Unmarshal([]byte(body), v); err != nil {
			rr.t.Fatalf("%v: %s", err, body)
		}
	}
	return status
}

// The route answers from the last pass that read the cluster, which it keeps, dated, when the cluster stops answering; a reader
// is told it cannot act, and why; an object or a problem the pass does not know is gone; one it has not seen has the text only.
func TestRemedRouteAnswersFromTheLastPass(t *testing.T) {
	rr, c := remediesRig(t)
	set := c.remedies.Load()
	if set == nil || len(set.Items) == 0 {
		t.Fatal("no remedy kept by the pass")
	}
	var mine *Remedy
	for i, x := range set.Items {
		for _, e := range x.Entries {
			if len(e.Gestures) > 0 && e.Gestures[0].Body != nil && mine == nil {
				mine = &set.Items[i]
			}
		}
	}
	if mine == nil {
		t.Fatalf("no problem of the preset has a gesture: %+v", set.Items)
	}
	var out remediesOut
	if st := rr.remedies("root", "late", "?issue="+mine.Issue, &out); st != 200 || out.Issue != mine.Issue || out.PassAt != set.At || out.Stale || !out.CanAct || len(out.Entries) == 0 {
		t.Fatalf("%d %+v", st, out)
	}
	// The cluster stops answering: the pass is kept, with its date, and the answer says it is old.
	rr.clk.Advance(time.Minute)
	c.health = func() collector.Health {
		return collector.Health{LastTopologyAt: 9, TopologyError: "dial tcp: i/o timeout", LastOffsetsAt: 1}
	}
	if _, _, err := c.liveIssues(t.Context()); err != nil {
		t.Fatal(err)
	}
	if m := c.fleetNow(); m == nil || m.State == StateOK || len(m.Issues) != 0 {
		t.Fatalf("the memo is not unreachable: %+v", m)
	}
	out = remediesOut{}
	if st := rr.remedies("root", "late", "?issue="+mine.Issue, &out); st != 200 || !out.Stale || out.PassAt != set.At || len(out.Entries) != len(mine.Entries) {
		t.Fatalf("%d %+v", st, out)
	}
	// A reader cannot act; an operator of a cluster whose actions are closed neither.
	out = remediesOut{}
	if st := rr.remedies("lena", "late", "?issue="+mine.Issue, &out); st != 200 || out.CanAct || out.ActReason != "role" {
		t.Errorf("reader: %d %+v", st, out)
	}
	out = remediesOut{}
	if st := rr.remedies("lena", "shut", "?issue="+mine.Issue, &out); st != 200 || out.CanAct || out.ActReason != "actions_closed" {
		t.Errorf("closed: %d %+v", st, out)
	}
	// The gesture of an object, or why it is not one.
	var entry RemedyEntry
	for _, e := range mine.Entries {
		if len(e.Gestures) > 0 && e.Gestures[0].Body != nil {
			entry = e
		}
	}
	g := entry.Gestures[0]
	var gesture struct {
		Kind string          `json:"kind"`
		Body json.RawMessage `json:"body"`
		Page string          `json:"page"`
	}
	if st := rr.remedies("root", "late", "?issue="+mine.Issue+"&code="+entry.Code+"&item="+url.QueryEscape(g.Item), &gesture); st != 200 || gesture.Kind != g.Kind || gesture.Page != g.Page || len(gesture.Body) == 0 {
		t.Errorf("gesture: %d %+v", st, gesture)
	}
	// An object that the pass did not see, a problem it does not know: gone.
	if st := rr.remedies("root", "late", "?issue="+mine.Issue+"&code="+entry.Code+"&item=nothing-like-it", nil); st != 404 {
		t.Errorf("an object gone: %d", st)
	}
	if st := rr.remedies("root", "late", "?issue=retention_risk&code=retention_risk.extend&item=x", nil); st != 404 && mine.Issue != "retention_risk" {
		t.Errorf("a problem the pass does not know: %d", st)
	}
	// A problem the pass has not seen: the text of the catalog, no value, no gesture.
	out = remediesOut{}
	if st := rr.remedies("root", "late", "?issue=cert_expiring", &out); st != 200 || len(out.Entries) == 0 || out.Entries[0].Code != "cert_expiring.health" || !out.Unseen {
		t.Errorf("unseen: %d %+v", st, out)
	}
	if st := rr.remedies("root", "late", "?issue=nonsense", nil); st != 400 {
		t.Errorf("not a problem: %d", st)
	}
	if st := rr.remedies("lena", "gone-nowhere", "?issue=disk_full", nil); st != 404 {
		t.Errorf("unknown cluster: %d", st)
	}
}

func TestRemedCatalogRoute(t *testing.T) {
	rr, _ := remediesRig(t)
	var all struct {
		Items []struct {
			Kind    string `json:"kind"`
			Entries []any  `json:"entries"`
		} `json:"items"`
	}
	status, body := rr.must("root", localPassword).do("GET", "/api/v1/remedies/catalog", nil)
	if status != 200 || json.Unmarshal([]byte(body), &all) != nil || len(all.Items) != 59 {
		t.Fatalf("%d %s", status, body)
	}
	if status, _ := rr.must("root", localPassword).do("GET", "/api/v1/remedies/catalog?kind=disk_full", nil); status != 200 {
		t.Errorf("one kind: %d", status)
	}
	if status, _ := rr.must("root", localPassword).do("GET", "/api/v1/remedies/catalog?kind=nope", nil); status != 404 {
		t.Errorf("unknown kind: %d", status)
	}
}

// The links of the team come with the remedies: those of the kind, then those for every problem.
func TestRemedProceduresFollowTheKind(t *testing.T) {
	rr, c := remediesRig(t)
	rr.reg.SetProcedures([]config.Procedure{
		{Label: "all", URL: "https://w.local/all"},
		{Kind: "cert_expiring", Label: "certs", URL: "https://w.local/certs"},
		{Kind: "disk_full", Label: "disks", URL: "https://w.local/disks"},
		// The same address for the kind and for every kind: shown once.
		{Label: "certs again", URL: "https://w.local/certs"},
	})
	_ = c
	var out remediesOut
	if st := rr.remedies("root", "late", "?issue=cert_expiring", &out); st != 200 || len(out.Procedures) != 2 || out.Procedures[0].Label != "certs" || out.Procedures[1].Label != "all" {
		t.Errorf("%d %+v", st, out.Procedures)
	}
}
