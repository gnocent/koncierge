package api

import (
	"strings"
	"testing"

	"koncierge/internal/store"
)

// The environment of a cluster is a field of the section clusters: the save validates it, the diff,
// the export and the rollback carry it as they carry any other line.
func TestTheEnvironmentOfAClusterTravelsWithItsSection(t *testing.T) {
	s := newSettingsEnv(t)
	s.version("system", store.SettingMigration, clustersV1, "")
	withEnv := "clusters:\n  - id: a\n    environment: production\n    sim: small\n"

	if rec := s.save("clusters", "clusters:\n  - id: a\n    environment: prod\n    sim: small\n", 1, ""); rec.Code != 422 || !strings.Contains(rec.Body.String(), "clusters[0].environment") {
		t.Errorf("an unknown environment: %d %s", rec.Code, rec.Body.String())
	}
	a := read(t, s.save("clusters", withEnv, 1, ""))
	if a.Status != "saved" || len(a.Diff) != 1 || a.Diff[0].Added != 1 || a.Diff[0].Removed != 0 || s.current().YAML != withEnv {
		t.Fatalf("%+v", a)
	}
	if out := s.root("GET", "/api/v1/settings/export?scope=settings", "").Body.String(); !strings.Contains(out, "environment: production") {
		t.Errorf("the export: %s", out)
	}
	back := read(t, s.root("POST", "/api/v1/settings/versions/1/rollback", `{"base_version":2}`))
	if back.Status != "saved" || s.current().YAML != clustersV1 {
		t.Errorf("rollback %+v %q", back, s.current().YAML)
	}
}
