package api

import (
	"encoding/json"
	"testing"
)

func TestACheckSaysTheChangeOfOrder(t *testing.T) {
	s := newSettingsEnv(t)
	two := func(a, b string) string {
		return "teams:\n  - {name: " + a + ", topics: ['" + a + ".*']}\n  - {name: " + b + ", topics: ['" + b + ".*']}\n"
	}
	if rec := s.importing(two("x", "y"), 0, `"dry_run":false`); rec.Code != 200 {
		t.Fatalf("import: %d %s", rec.Code, rec.Body)
	}
	text, _ := json.Marshal(two("y", "x"))
	rec := s.root("PUT", "/api/v1/settings/sections/teams", `{"base_version":1,"dry_run":true,"text":`+string(text)+`}`)
	var got struct {
		Changes []sectionChange `json:"changes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Changes) != 1 || got.Changes[0].Reordered.Count != 2 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}
