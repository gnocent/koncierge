package store

import (
	"context"
	"testing"
)

// A save of the dashboard of a cluster is on that cluster: written under it today, attached to it when it bears the bare name.
// The scope of a reader reads the target as written, so it finds the lines of today only.
func TestAuditDashboardSaveIsOnItsCluster(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	if _, err := st.UpdateDashboard(ctx, DashboardWrite{User: "alice", Actor: "alice", Scope: "secret", Source: "ui"},
		func([]byte) ([]byte, error) { return []byte(`[]`), nil }); err != nil {
		t.Fatal(err)
	}
	if err := st.Audit(ctx, "alice", DashboardAuditAction, "secret", nil); err != nil {
		t.Fatal(err)
	}
	hours, err := st.AuditHours(ctx, 0, 1<<60)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hours {
		if h.Cluster != "secret" {
			t.Errorf("hour on %q", h.Cluster)
		}
	}
	for name, c := range map[string]struct {
		q    AuditQuery
		want int
	}{
		"its operator":     {AuditQuery{Scope: AuditScope{Only: []string{"secret/"}}}, 1},
		"its journal":      {AuditQuery{Scope: AuditScope{Prefix: "secret/"}}, 1},
		"the filter":       {AuditQuery{Clusters: []string{"secret"}}, 2},
		"excluded":         {AuditQuery{Scope: AuditScope{Except: []string{"secret/"}}}, 0},
		"mine, role lost":  {AuditQuery{Mine: "alice", VisibleSet: true}, 0},
		"mine, role there": {AuditQuery{Mine: "alice", VisibleSet: true, Visible: []string{"secret"}}, 2},
	} {
		page, err := st.AuditsFind(ctx, c.q)
		if err != nil || len(page.Entries) != c.want {
			t.Errorf("%s: %d entries, want %d (%v)", name, len(page.Entries), c.want, err)
		}
	}
}
