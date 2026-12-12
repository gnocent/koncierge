package api

import (
	"context"
	"encoding/json"
	"maps"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// An entry of the journal that has no cluster (an account given roles) lists the
// clusters in its details. Whoever reads it sees the ones it has a role on, and
// not the others, whose existence and whose people are not for it: a global
// operator with no role on a cluster included. What is stored stays whole, and
// whoever sees every cluster reads it whole.
func TestAuditDetailsListOnlyTheVisibleClusters(t *testing.T) {
	e := localEnv(t)
	ctx := context.Background()
	roles := map[string]string{"north": "operator", "south": "reader", "vault": "reader"}
	e.st.Audit(ctx, "cli", "user.add", "erin", map[string]any{"role": "reader", "clusters": roles})
	e.st.Audit(ctx, "cli", "user.role", "erin", map[string]any{"role": "none", "clusters": roles})
	e.st.Audit(ctx, "cli", "user.passwd", "erin", nil)

	// dave sees every cluster; carol is a global operator with no role on vault.
	e.addLocal("dave", auth.RoleOperator)
	e.addWithRoles("carol", auth.RoleOperator, map[string]auth.Role{"vault": auth.RoleNone, "south": auth.RoleReader})

	// seen gives the clusters listed in the details of user.add and user.role.
	seen := func(name string) map[string]map[string]string {
		t.Helper()
		cookie, _, code := e.login(name, testPassword)
		if code != 200 {
			t.Fatalf("login %s: %d", name, code)
		}
		rec := e.do(call{method: "GET", path: "/api/v1/audit", cookie: cookie})
		if rec.Code != 200 {
			t.Fatalf("audit of %s: %d %s", name, rec.Code, rec.Body)
		}
		var entries []store.AuditEntry
		if err := json.Unmarshal(rec.Body.Bytes(), &entries); err != nil {
			t.Fatal(err)
		}
		out := map[string]map[string]string{}
		for _, en := range entries {
			if en.Action != "user.add" && en.Action != "user.role" {
				continue
			}
			var d struct {
				Role     string            `json:"role"`
				Clusters map[string]string `json:"clusters"`
			}
			if err := json.Unmarshal(en.Details, &d); err != nil || d.Role == "" || d.Clusters == nil {
				t.Fatalf("%s read by %s lost its shape: %s %v", en.Action, name, en.Details, err)
			}
			out[en.Action] = d.Clusters
		}
		return out
	}
	for name, want := range map[string]map[string]string{
		"dave":  roles,
		"carol": {"north": "operator", "south": "reader"},
	} {
		got := seen(name)
		for _, action := range []string{"user.add", "user.role"} {
			if !maps.Equal(got[action], want) {
				t.Errorf("%s reads the clusters of %s as %v, want %v", name, action, got[action], want)
			}
		}
	}
	// What is stored stays whole.
	entries, err := e.st.Audits(ctx, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, en := range entries {
		if en.Action == "user.add" || en.Action == "user.role" {
			var d struct{ Clusters map[string]string }
			if json.Unmarshal(en.Details, &d); !maps.Equal(d.Clusters, roles) {
				t.Errorf("the entry %s stored lost a cluster: %s", en.Action, en.Details)
			}
		}
	}
}
