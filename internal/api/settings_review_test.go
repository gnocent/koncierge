package api

import (
	"encoding/json"
	"testing"
)

func TestADryRunThatReadsNothingAnswersEmptyLists(t *testing.T) {
	s := newSettingsEnv(t)
	for _, doc := range []string{"teams: [\n", "nosuchkey: 1\n"} {
		var got map[string]any
		rec := s.importing(doc, 0, `"dry_run":true`)
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if rec.Code != 200 || got["can_apply"] != false || got["error"] == nil {
			t.Fatalf("%q: %d %s", doc, rec.Code, rec.Body)
		}
		for _, k := range []string{"sections", "ignored"} {
			if _, ok := got[k].([]any); !ok {
				t.Errorf("%q: %s is not a list: %s", doc, k, rec.Body)
			}
		}
	}
}

func TestTheOverviewNamesTheLastConfirmedVersion(t *testing.T) {
	s := newSettingsEnv(t)
	read := func() (got struct {
		Confirmed *int64 `json:"confirmed"`
	}) {
		if err := json.Unmarshal(s.root("GET", "/api/v1/settings", "").Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := read(); got.Confirmed == nil || *got.Confirmed != 0 {
		t.Fatalf("with no version: %v", got.Confirmed)
	}
	rec := s.importing("teams:\n  - {name: payments, topics: ['payments.*']}\n", 0, `"dry_run":false`)
	if rec.Code != 200 {
		t.Fatalf("import: %d %s", rec.Code, rec.Body)
	}
	last, err := s.st.LastConfirmedSetting(t.Context())
	want := int64(0)
	if err == nil {
		want = last.ID
	}
	if got := read(); got.Confirmed == nil || *got.Confirmed != want {
		t.Fatalf("confirmed %v, the store says %d", got.Confirmed, want)
	}
}
