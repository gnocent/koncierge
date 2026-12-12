package api

import (
	"context"
	"strings"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/store"
)

type fallbackAnswer struct {
	Saved, Applied  int64
	StartedWith     int64 `json:"started_with"`
	Pending         []string
	RestartRequired bool `json:"restart_required"`
	Fallback        *struct {
		Refused []struct {
			Version       int64
			Actor, Reason string
			Section       string
			Line          int
			Ts            int64
		}
		Applied        int64
		Degraded       bool
		RescueOnly     bool `json:"rescue_only"`
		CurrentRefused bool `json:"current_refused"`
	}
	Sections []sectionInfo
}

// After a start that fell back, the screen is told: the version that was refused, why, which
// version is in force, and it is not told "restart required" for a version that a restart refuses
// again.
func TestTheSettingsSayThatTheStartRefusedTheSavedVersion(t *testing.T) {
	s := newSettingsEnv(t)
	v1 := s.version("system", store.SettingMigration, teamsV1, "")
	if err := s.st.ConfirmSetting(context.Background(), v1.ID); err != nil {
		t.Fatal(err)
	}
	v2 := s.version("boss", store.SettingUI, teamsV2+clustersV1, "")
	s.srv.SetSettingsBase(s.file, v1.ID, false)

	var got fallbackAnswer
	decode(t, s.root("GET", "/api/v1/settings", ""), &got)
	if !got.RestartRequired {
		t.Fatalf("without a fall back, a saved version waits for a restart: %+v", got)
	}
	if strings.Contains(s.root("GET", "/api/v1/settings", "").Body.String(), `"fallback":{`) {
		t.Error("a fall back is reported for a start that went well")
	}

	s.srv.SetSettingsFallback(&config.SettingsFallback{Applied: v1.ID, Refused: []config.RefusedSetting{
		{Version: v2.ID, Actor: "boss", Ts: v2.Ts, Reason: "clusters[0].sasl.password_file: open /x/gone.pw: no such file or directory", Section: "clusters", Line: 3}}})
	rec := s.root("GET", "/api/v1/settings", "")
	decode(t, rec, &got)
	fb := got.Fallback
	if fb == nil || fb.Applied != v1.ID || fb.Degraded || !fb.CurrentRefused || len(fb.Refused) != 1 || fb.Refused[0].Version != v2.ID || fb.Refused[0].Actor != "boss" ||
		!strings.Contains(fb.Refused[0].Reason, "gone.pw") || fb.Refused[0].Section != "clusters" || fb.Refused[0].Line != 3 {
		t.Fatalf("fallback: %s", rec.Body.String())
	}
	if got.RestartRequired || len(got.Pending) != 0 {
		t.Errorf("a restart would refuse the version again, the screen must not ask for one: %+v", got)
	}
	by := map[string]sectionInfo{}
	for _, in := range got.Sections {
		by[in.Key] = in
	}
	for _, k := range []string{"teams", "clusters"} {
		if by[k].State != "refused" {
			t.Errorf("%s: state %q, wanted refused", k, by[k].State)
		}
	}
	if by["masking"].State != "applied" {
		t.Errorf("a section that the refused version does not change: %+v", by["masking"])
	}

	// A version saved after the fall back is an ordinary one: it waits for a restart.
	s.version("boss", store.SettingUI, teamsV1+clustersV1, "")
	decode(t, s.root("GET", "/api/v1/settings", ""), &got)
	if got.Fallback == nil || got.Fallback.CurrentRefused || !got.RestartRequired {
		t.Errorf("after a later save: %+v", got)
	}
}

// The repair mode: no version holds, the server runs on the file; the state says so and the route of
// the writes can ask for it.
func TestTheSettingsSayTheRepairMode(t *testing.T) {
	s := newSettingsEnv(t)
	s.version("boss", store.SettingUI, clustersV1, "")
	if s.srv.RepairMode() {
		t.Error("repair mode on an ordinary start")
	}
	s.srv.SetSettingsFallback(&config.SettingsFallback{Degraded: true, RescueOnly: true,
		Refused: []config.RefusedSetting{{Version: 1, Actor: "boss", Reason: "nothing holds"}}})
	if !s.srv.RepairMode() {
		t.Error("no repair mode on a degraded start")
	}
	var got fallbackAnswer
	decode(t, s.root("GET", "/api/v1/settings", ""), &got)
	if fb := got.Fallback; fb == nil || !fb.Degraded || !fb.RescueOnly || fb.Applied != 0 || !fb.CurrentRefused || got.RestartRequired || got.StartedWith != 0 {
		t.Errorf("%+v", got)
	}
	// -settings-from-yaml is a repair mode too: the database is not read and a valid text can be imported.
	s.srv.SetSettingsFallback(nil)
	s.srv.SetSettingsBase(s.file, 0, true)
	if !s.srv.RepairMode() {
		t.Error("no repair mode with -settings-from-yaml")
	}
}

// 27-R3 (5): the start refused the current version (a field that the code no longer knows) and fell back to
// the latest confirmed version that holds. The current version does not read, but the writes are still
// taken: they work from the version in force, whose text a section is read from, which a save is compared
// with and checked against; base_version stays the current version (the lock) and the new version descends
// from the one in force.
type fellBack struct {
	*hotEnv
	v3, v4 store.SettingVersion
}

const refusedV4 = "clusters:\n  - id: a\n    sim: small\n    a_field_that_is_gone: 1\n"

func newFellBack(t *testing.T, v4 string) *fellBack {
	t.Helper()
	f := &fellBack{hotEnv: newHotEnv(t)}
	ctx := context.Background()
	f.version("system", store.SettingMigration, teamsV1, "")
	f.version("boss", store.SettingUI, teamsV1+clustersV1, "")
	f.v3 = f.version("boss", store.SettingUI, teamsV2+clustersV1, "")
	for id := int64(1); id <= f.v3.ID; id++ {
		if err := f.st.ConfirmSetting(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	f.v4 = f.version("boss", store.SettingUI, v4, "")
	f.srv.SetSettingsBase(f.file, f.v3.ID, false)
	f.srv.SetSettingsFallback(&config.SettingsFallback{Applied: f.v3.ID, Refused: []config.RefusedSetting{
		{Version: f.v4.ID, Actor: "boss", Ts: f.v4.Ts, Reason: "field a_field_that_is_gone not found"}}})
	return f
}

func TestAWriteAfterAFallBackWorksFromTheVersionInForce(t *testing.T) {
	t.Run("the section is read from the version in force", func(t *testing.T) {
		f := newFellBack(t, teamsV1+refusedV4)
		var got struct {
			Text        string
			BaseVersion int64 `json:"base_version"`
			TextVersion int64 `json:"text_version"`
			Replaces    int64
			Section     sectionInfo
		}
		rec := f.root("GET", "/api/v1/settings/sections/teams", "")
		decode(t, rec, &got)
		if rec.Code != 200 || got.Text != teamsV2 || got.BaseVersion != f.v4.ID || got.TextVersion != f.v3.ID || got.Replaces != f.v4.ID || !got.Section.Present {
			t.Errorf("%d %s", rec.Code, rec.Body.String())
		}
		var ov struct{ Sections []sectionInfo }
		decode(t, f.root("GET", "/api/v1/settings", ""), &ov)
		for _, in := range ov.Sections {
			if in.Key == "clusters" && (!in.Present || in.Count == nil || *in.Count != 1) {
				t.Errorf("the overview does not see the sections in force: %+v", in)
			}
		}
	})
	t.Run("a save is the version 5, of parent 3, applied hot", func(t *testing.T) {
		f := newFellBack(t, teamsV1+refusedV4)
		next := "teams:\n  - name: payments\n    topics: ['^payments\\.']\n"
		rec := f.save("teams", next, f.v4.ID, "")
		a := read(t, rec)
		if rec.Code != 200 || a.Status != "saved" || a.Version == nil || a.Version.ID != 5 || a.Version.Parent != f.v3.ID || a.Applies != "hot" || len(f.called()) != 1 {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		var raw map[string]any
		decode(t, rec, &raw)
		if raw["replaces"] != float64(f.v4.ID) || !strings.Contains(a.Message, "replaces version 4") {
			t.Errorf("the answer does not say that the refused version is replaced: %s", rec.Body.String())
		}
		cur := f.current()
		if cur.ID != 5 || !strings.Contains(cur.YAML, clustersV1) || strings.Contains(cur.YAML, "a_field_that_is_gone") || !strings.Contains(cur.YAML, "payments") {
			t.Errorf("the text of the version: %q", cur.YAML)
		}
		// Now it is an ordinary version: nothing is said to be replaced.
		rec = f.save("teams", teamsV2, 5, "")
		if raw = nil; rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		decode(t, rec, &raw)
		if _, ok := raw["replaces"]; ok {
			t.Errorf("replaces after the refused version is gone: %s", rec.Body.String())
		}
	})
	t.Run("a rollback to the version in force replaces the refused one", func(t *testing.T) {
		f := newFellBack(t, teamsV1+refusedV4)
		rec := f.root("POST", "/api/v1/settings/versions/3/rollback", `{"base_version":4}`)
		a := read(t, rec)
		if rec.Code != 200 || a.Status != "saved" || a.Version == nil || a.Version.ID != 5 || a.Version.Parent != 3 || a.Version.Source != "rollback" {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		if cur := f.current(); cur.YAML != f.v3.YAML {
			t.Errorf("the copy is not the text of version 3: %q", cur.YAML)
		}
		// A rollback to an older version compares with the one in force.
		g := newFellBack(t, teamsV1+refusedV4)
		rec = g.root("POST", "/api/v1/settings/versions/1/rollback", `{"base_version":4}`)
		if a := read(t, rec); rec.Code != 200 || len(a.Changed) != 2 || a.Version.Parent != 1 {
			t.Errorf("%d %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("an import works from the version in force", func(t *testing.T) {
		f := newFellBack(t, teamsV1+refusedV4)
		rec := f.importing("teams:\n  - name: data\n    topics: ['^etl\\.']\n", f.v4.ID, "")
		a := read(t, rec)
		if rec.Code != 200 || a.Version == nil || a.Version.ID != 5 || a.Version.Parent != 3 || len(a.Changed) != 1 || !strings.Contains(f.current().YAML, clustersV1) {
			t.Errorf("%d %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("the guards are the same", func(t *testing.T) {
		f := newFellBack(t, teamsV1+refusedV4)
		evil := "clusters:\n  - id: a\n    sim: small\n  - id: evil\n    bootstrap: ['attacker.example:9092']\n    sasl: {mechanism: PLAIN, username: u, password_file: " + f.secrets + "/ldap.pw}\n"
		if rec := f.save("clusters", evil, f.v4.ID, ""); rec.Code != 409 || read(t, rec).Code != "confirm_weaker" {
			t.Errorf("no confirmation: %d %s", rec.Code, rec.Body.String())
		}
		if rec := f.save("clusters", evil, f.v4.ID, `"confirm_weaker":true`); rec.Code != 422 || read(t, rec).Code != "current_password_required" {
			t.Errorf("no password: %d %s", rec.Code, rec.Body.String())
		}
		// Opening the writes of a cluster that exists is a weakening of the version in force.
		open := "clusters:\n  - id: a\n    sim: small\n    actions: {enabled: true}\n"
		if rec := f.save("clusters", open, f.v4.ID, ""); rec.Code != 409 || read(t, rec).Code != "confirm_weaker" {
			t.Errorf("actions: %d %s", rec.Code, rec.Body.String())
		}
		if f.current().ID != f.v4.ID {
			t.Error("a version was written")
		}
		if rec := f.save("clusters", evil, f.v3.ID, withPassword); rec.Code != 409 || read(t, rec).Code != "version_conflict" || read(t, rec).Current != f.v4.ID {
			t.Errorf("the lock is the current version, not the one in force: %d %s", rec.Code, rec.Body.String())
		}
		if rec := f.save("clusters", evil, f.v4.ID, withPassword); rec.Code != 200 {
			t.Errorf("confirmed: %d %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("a current version that reads stays the base", func(t *testing.T) {
		// It reads, and the start refused it for a reason that is not in the text (a file that is gone).
		f := newFellBack(t, teamsV1+"clusters:\n  - id: b\n    bootstrap: ['b:9092']\n    sasl: {mechanism: PLAIN, username: u, password_file: "+"/x/gone.pw}\n")
		var got struct {
			Text        string
			TextVersion int64 `json:"text_version"`
			Replaces    int64
		}
		decode(t, f.root("GET", "/api/v1/settings/sections/teams", ""), &got)
		if got.Text != teamsV1 || got.TextVersion != f.v4.ID || got.Replaces != 0 {
			t.Errorf("%+v", got)
		}
		rec := f.save("teams", teamsV2, f.v4.ID, "")
		if a := read(t, rec); rec.Code != 200 || a.Version.Parent != f.v4.ID {
			t.Errorf("%d %s", rec.Code, rec.Body.String())
		}
	})
}

// The state of a section says what is really in force (train 2 27-X1, point G). The start refused version 4
// for a reason that is not in its text (a file that is gone) and fell back on 3. Version 4 reads, so the
// teams are saved over it, as version 5; and the masking that 4 added goes in force with them, the hot
// application putting in force what differs from what runs. The overview used to say that masking waits.
func TestTheStateOfASectionSaysWhatIsInForceAfterAFallBack(t *testing.T) {
	v4 := teamsV1 + "masking:\n  rules:\n    - {name: card, topics: ['*'], fields: [value], method: all}\n" +
		"clusters:\n  - id: b\n    bootstrap: ['b:9092']\n    sasl: {mechanism: PLAIN, username: u, password_file: /x/gone.pw}\n"
	f := newFellBack(t, v4)
	_, before := f.get()
	if before["masking"].State == "pending" {
		t.Fatalf("masking before any save: %+v", before["masking"])
	}
	a := f.hotSave("teams", teamsV2, f.v4.ID, "")
	if a.Version == nil || a.Version.ID != 5 {
		t.Fatalf("version 5: %+v", a)
	}
	if calls := f.called(); len(calls) != 1 || !calls[0].change.Teams || !calls[0].change.Masking {
		t.Fatalf("the masking of version 5 was not put in force with the teams: %+v", calls)
	}
	ov, by := f.get()
	if by["masking"].State != "applied" || by["masking"].AppliedVersion != 5 {
		t.Errorf("masking is in force and the overview does not say so: %+v", by["masking"])
	}
	if by["teams"].State != "applied" || by["teams"].AppliedVersion != 5 {
		t.Errorf("teams: %+v", by["teams"])
	}
	for _, k := range ov.Pending {
		if k == "masking" || k == "teams" {
			t.Errorf("%s is in force and is said to wait: %+v", k, ov.Pending)
		}
	}
	// The clusters were not put in force: they wait for a restart, and say so.
	if by["clusters"].State != "pending" {
		t.Errorf("clusters: %+v", by["clusters"])
	}
}
