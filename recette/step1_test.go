//go:build bench

package recette

import (
	"path/filepath"
	"testing"
	"time"

	"koncierge/internal/model"
)

// TestStep1Layout: the bench seen through the API, with a local operator:
// 12 brokers, 3 racks, one machine of 4 brokers each.
func TestStep1Layout(t *testing.T) {
	s := start(t, "auth:\n  mode: local\n", benchCluster("banc"), "KONCIERGE_BOOTSTRAP_PASSWORD=admin-banc-password-1")
	c := s.client()
	if status := c.get("/api/v1/clusters", nil); status != 401 {
		t.Errorf("clusters without session: %d", status)
	}
	if status, role := c.login("admin", "admin-banc-password-1"); status != 200 || role != "operator" {
		t.Fatalf("login admin: %d %s", status, role)
	}
	var list struct {
		Items []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Sim  bool   `json:"sim"`
		} `json:"items"`
	}
	if status := c.get("/api/v1/clusters", &list); status != 200 || len(list.Items) != 1 || list.Items[0].ID != "banc" || list.Items[0].Name != "Banc" || list.Items[0].Sim {
		t.Fatalf("clusters: %d %+v", status, list)
	}
	// The server answers before its first reading of the cluster (503).
	var layout model.Layout
	waitFor(t, "the first reading", 30*time.Second, func() bool {
		return c.get("/api/v1/clusters/banc/brokers", &layout) == 200
	})
	if layout.ClusterID == "" || len(layout.Brokers) != 12 || len(layout.Racks) != 3 {
		t.Fatalf("layout: cluster %q, %d brokers, %d racks", layout.ClusterID, len(layout.Brokers), len(layout.Racks))
	}
	for i, rack := range layout.Racks {
		letter := string(rune('a' + i))
		if rack.Name != "dc-"+letter || len(rack.Machines) != 1 || rack.Machines[0].Name != "kafka-"+letter || len(rack.Machines[0].Brokers) != 4 {
			t.Errorf("rack %d: %+v", i, rack)
			continue
		}
		for j, b := range rack.Machines[0].Brokers {
			if want := int32(i*4 + j + 1); b.ID != want || b.Rack != rack.Name || b.Machine != rack.Machines[0].Name {
				t.Errorf("broker %d of %s: %+v", j, rack.Name, b)
			}
		}
	}
	if status := c.get("/api/v1/clusters/nope/brokers", nil); status != 404 {
		t.Errorf("unknown cluster: %d", status)
	}
}

// TestC6Access: LDAP and local logins, two roles, two clusters in one
// instance. The per-cluster storage is checked from step 2 on.
func TestC6Access(t *testing.T) {
	s := start(t, ldapAuth(), benchCluster("banc")+"  - id: demo\n    sim: small\n")
	alice := s.client()
	if status, role := alice.login("alice", "alice-banc"); status != 200 || role != "operator" {
		t.Fatalf("alice: %d %s", status, role)
	}
	var list struct {
		Items []struct {
			ID  string `json:"id"`
			Sim bool   `json:"sim"`
		} `json:"items"`
	}
	if status := alice.get("/api/v1/clusters", &list); status != 200 || len(list.Items) != 2 || list.Items[1].ID != "demo" || !list.Items[1].Sim {
		t.Errorf("clusters: %d %+v", status, list)
	}
	waitFor(t, "the first reading", 30*time.Second, func() bool {
		return alice.get("/api/v1/clusters/banc/brokers", nil) == 200
	})
	if status := alice.get("/api/v1/audit", nil); status != 200 {
		t.Errorf("alice audit: %d", status)
	}
	bob := s.client()
	if status, role := bob.login("bob", "bob-banc"); status != 200 || role != "reader" {
		t.Fatalf("bob: %d %s", status, role)
	}
	if status := bob.get("/api/v1/clusters/banc/brokers", nil); status != 200 {
		t.Errorf("bob brokers: %d", status)
	}
	if status := bob.get("/api/v1/audit", nil); status != 403 {
		t.Errorf("bob audit (operator only): %d", status)
	}
	if status, _ := s.client().login("bob", "wrong-password"); status != 401 {
		t.Errorf("bad password: %d", status)
	}
	if status, _ := s.client().login("carol", "whatever"); status != 401 {
		t.Errorf("unknown user: %d", status)
	}
	// Each cluster has its own storage.
	for _, id := range []string{"banc", "demo"} {
		id := id
		waitFor(t, "the history of "+id, 30*time.Second, func() bool {
			files, _ := filepath.Glob(filepath.Join(s.dataDir, "clusters", id, "*.db"))
			return len(files) > 0
		})
	}
	// Local accounts do not log in while the directory is the source.
	if status, _ := s.client().login("admin", "admin-banc-password-1"); status != 401 {
		t.Errorf("local account in ldap mode: %d", status)
	}
}
