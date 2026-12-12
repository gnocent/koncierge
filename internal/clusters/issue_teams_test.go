package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/diag"
)

// The problems that the alerts follow name the teams that own one of their
// objects, among all of them: the list that the screen shows is cut at fifty.
// The screen itself does not carry them.
func TestTheLiveProblemsNameTheirTeams(t *testing.T) {
	r := newRig(t)
	r.reg.SetTeams([]config.Team{
		{Name: "everything", Topics: []string{`.*`}, Groups: []string{`.*`}},
		{Name: "nothing", Topics: []string{`zzz.*`}},
	})
	r.run(8)
	if err := r.sim.MachineDown("kafka-b"); err != nil {
		t.Fatal(err)
	}
	r.run(8)
	issues, known, err := r.c.liveIssues(r.ctx)
	if err != nil || !known {
		t.Fatalf("issues: %v %v", known, err)
	}
	iss := issue(issuesOut{Items: issues}, diag.KindMachineLost)
	if iss == nil || len(iss.Items) == 0 {
		t.Fatalf("no machine lost: %+v", issues)
	}
	if !slices.Equal(iss.Teams, []string{"everything"}) {
		t.Errorf("teams of the problem: %v", iss.Teams)
	}
	// The same problem on the screen: nothing of it in the answer.
	var out struct {
		Items []map[string]any `json:"items"`
	}
	r.get("/api/v1/clusters/demo/issues", &out)
	for _, it := range out.Items {
		if _, ok := it["teams"]; ok {
			t.Errorf("teams on the screen: %v", it)
		}
	}
}
