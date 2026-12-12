package rules

import (
	"slices"
	"testing"
)

func TestTheCatalogOfTheShippedProblems(t *testing.T) {
	all := ShippedCatalog()
	if len(all) != 58 {
		t.Errorf("%d problems, want 58", len(all))
	}
	seen := map[string]bool{}
	cut := 0
	for _, s := range all {
		if seen[s.Name] {
			t.Errorf("%s twice", s.Name)
		}
		seen[s.Name] = true
		if s.Family == "" {
			t.Errorf("%s has no family", s.Name)
		}
		if !s.Cuttable {
			cut++
			if len(s.OffIn) != 0 {
				t.Errorf("%s cannot be cut and is cut by default", s.Name)
			}
		}
		for _, env := range s.OffIn {
			if env != EnvUndeclared && !slices.Contains(Environments, env) {
				t.Errorf("%s: environment %q", s.Name, env)
			}
		}
	}
	if cut != 3 || seen["rule_crossed"] {
		t.Errorf("%d that cannot be cut, rule_crossed in the catalog: %v", cut, seen["rule_crossed"])
	}
	for _, n := range []string{"collection_failed", "storage_failed", "cluster_changed"} {
		if s, _ := LookupShipped(n); s.Cuttable {
			t.Errorf("%s can be cut", n)
		}
	}
	// Only group_emptied is cut by default, everywhere.
	for _, s := range all {
		if (s.Name == "group_emptied") != (len(s.OffIn) > 0) {
			t.Errorf("%s: cut by default %v", s.Name, s.OffIn)
		}
	}
	g, ok := LookupShipped("group_emptied")
	if !ok || len(g.OffIn) != 7 || !g.IsOff("", nil) || !g.IsOff("production", nil) || g.IsOff("production", []string{"development"}) || !g.IsOff("development", []string{"development"}) {
		t.Errorf("group_emptied: %+v", g)
	}
	if _, ok := LookupShipped("nope"); ok {
		t.Error("an unknown name is found")
	}
	// A problem that cannot be cut is never off.
	if s, _ := LookupShipped("storage_failed"); s.IsOff("development", []string{"development"}) {
		t.Error("storage_failed is off")
	}
}

// A problem cut by default and still cut in the environment, or cut everywhere, is not made; one cut by a setting
// in one environment still is (the overview shows it, the alerts do not open).
func TestShippedComputed(t *testing.T) {
	emptied, _ := LookupShipped("group_emptied")
	retention, _ := LookupShipped("retention_risk")
	storage, _ := LookupShipped("storage_failed")
	if emptied.Computed("production", nil) || emptied.Computed("", nil) {
		t.Error("group_emptied by default")
	}
	if !emptied.Computed("production", []string{"development", "undeclared"}) || emptied.Computed("development", []string{"development", "undeclared"}) {
		t.Error("group_emptied followed in production only")
	}
	if !retention.Computed("development", []string{"development"}) || !retention.Computed("production", nil) {
		t.Error("retention_risk cut in development is still made")
	}
	if retention.Computed("production", everywhere()) {
		t.Error("cut everywhere is not made")
	}
	if !storage.Computed("production", nil) {
		t.Error("a problem that cannot be cut is made")
	}
}
