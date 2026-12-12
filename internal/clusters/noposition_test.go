package clusters

import (
	"encoding/json"
	"slices"
	"testing"

	"koncierge/internal/diag"
)

// The preset noposition is the cluster that web/e2e/serve.sh serves for the problem group_no_position: three members
// assigned commandes.validees.v3, which is written to, and never a position (commandes-notifications), a member on audit-log,
// which nobody writes to (audit-lecteur), and a group that commits on the first topic (commandes-facturation). Mounted by the
// real path of the server: nothing for the first minutes, the problem for the first group only once the grace has passed, with
// its topic, and it lasts.
func TestThePresetNoPositionServesTheProblemGroupNoPosition(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: noposition\n")
	told := func() (found []diag.Issue) {
		t.Helper()
		var all issuesOut
		if status := r.get("/api/v1/clusters/demo/issues", &all); status != 200 {
			t.Fatalf("issues: %d", status)
		}
		for _, is := range all.Items {
			if is.Kind == diag.KindGroupNoPosition {
				found = append(found, is)
			}
		}
		return found
	}
	r.run(8) // two minutes
	if found := told(); found != nil {
		t.Fatalf("within the grace: %+v", found)
	}
	r.run(16) // six minutes in all
	found := told()
	if len(found) != 1 {
		t.Fatalf("after the grace: %+v", found)
	}
	is := found[0]
	if is.Severity != diag.Warn || is.Total != 1 || is.Since == 0 || !slices.Equal(is.Focus.Groups, []string{"commandes-notifications"}) {
		t.Fatalf("the problem: %+v", is)
	}
	if it := is.Items[0]; it.Name != "commandes-notifications" || it.Value != 1 || it.Topics == nil || !slices.Equal(*it.Topics, []string{"commandes.validees.v3"}) || it.Since != is.Since {
		t.Errorf("the item: %+v", it)
	}
	raw, _ := json.Marshal(is.Items[0])
	t.Logf("item: %s", raw)

	// For good: the state is the one of the server for its whole life.
	r.run(240) // an hour
	if found = told(); len(found) != 1 || found[0].Since != is.Since || !slices.Equal(found[0].Focus.Groups, []string{"commandes-notifications"}) {
		t.Errorf("an hour later: %+v", found)
	}
}

// T4.52: the page of the group says what the problem says. Within the grace the group is told healthy (a worker that
// has not committed yet); once the problem is raised for it, its page says unknown with the proof no_position, and the
// group of the silent topic, for which no problem is raised, stays healthy.
func TestThePageOfAGroupWhoseNoPositionIsRaisedDoesNotSayHealthy(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: noposition\n")
	verdict := func(group string) string {
		t.Helper()
		var page struct {
			Summary struct {
				Verdict *diag.Verdict `json:"verdict"`
			} `json:"summary"`
		}
		if status := r.get("/api/v1/clusters/demo/groups/"+group, &page); status != 200 || page.Summary.Verdict == nil {
			t.Fatalf("group %s: %d, verdict %v", group, status, page.Summary.Verdict)
		}
		return page.Summary.Verdict.Name
	}
	r.run(8) // two minutes: within the grace
	if v := verdict("commandes-notifications"); v != diag.VerdictHealthy {
		t.Errorf("within the grace: %q, want healthy", v)
	}
	r.run(16) // six minutes: the problem is raised for it
	if v := verdict("commandes-notifications"); v != diag.VerdictUnknown {
		t.Errorf("the problem raised: %q, want unknown", v)
	}
	if v := verdict("audit-lecteur"); v != diag.VerdictHealthy {
		t.Errorf("the group of a silent topic: %q, want healthy", v)
	}
}
