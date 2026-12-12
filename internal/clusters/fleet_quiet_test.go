package clusters

import (
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/auth"
)

// With 40 clusters the home screen reads none of them: once the pass of the alerts has filled the memo, the sources
// are taken away (a call on one would stop the test), and the list, the next actions and the blocks still answer, from
// the memo and the history.
func TestFleetOfFortyClustersReadsNoCluster(t *testing.T) {
	var cfg strings.Builder
	cfg.WriteString("auth:\n  mode: local\nclusters:\n")
	var ids []string
	for i := 0; i < 40; i++ {
		id := fmt.Sprintf("c%02d", i)
		ids = append(ids, id)
		env := []string{"production", "preproduction", "development", ""}[i%4]
		fmt.Fprintf(&cfg, "  - {id: %s, name: Cluster %02d, sim: small, environment: %q}\n", id, i, env)
	}
	rr := serveRoles(t, cfg.String())
	for _, c := range rr.reg.List() {
		if _, _, err := c.liveIssues(t.Context()); err != nil {
			t.Fatal(err)
		}
		c.src = nil
	}
	rr.addLocal("root", auth.RoleOperator, nil)
	f := rr.fleet("root", "")
	if len(f.Items) != 40 || f.Fleet.Clusters != 40 || len(f.Actions.Items) == 0 {
		t.Fatalf("%d clusters, %d lines", len(f.Items), len(f.Actions.Items))
	}
	for _, it := range f.Items {
		if it.State != StateOK {
			t.Errorf("%s: %s", it.ID, it.State)
		}
	}
	rr.fleet("root", "?q=c07&sort=activity&env=production,none")
	if status, out := rr.blocks("root", strings.Join(ids[:30], ",")); status != 200 || len(out.Blocks) != 30 {
		t.Errorf("blocks: %d %d", status, len(out.Blocks))
	}
	if status, out := rr.blocks("root", strings.Join(ids[30:], ",")); status != 200 || len(out.Blocks) != 10 {
		t.Errorf("blocks: %d %d", status, len(out.Blocks))
	}
}
