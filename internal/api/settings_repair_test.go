package api

import (
	"strings"
	"sync/atomic"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/store"
)

// 27-R3, point 1: in the repair mode (started with -settings-from-yaml, or degraded because no version of
// the settings holds) the import, and only the import, is taken. It writes a new version that is checked as
// always, and puts nothing in force: the answer says that it is applied at the next normal start.

// brokenV1 is a version that no longer reads: it cannot be split into sections.
const brokenV1 = "clusters: [\n  - id: a\n"

// unknownV1 reads as sections but not as the types of the configuration (a field that a release took away).
const unknownV1 = "clusters:\n  - id: a\n    sim: small\n    a_field_that_is_gone: 1\n"

// repairEnv is a server whose current version does not decode, in the repair mode that is asked for, with a
// hot application that counts its calls.
type repairEnv struct {
	*settingsEnv
	hot atomic.Int32
}

func newRepairEnv(t *testing.T, mode, broken string) *repairEnv {
	t.Helper()
	r := &repairEnv{settingsEnv: newSettingsEnv(t)}
	r.version("boss", store.SettingUI, broken, "")
	live, _, err := config.Compose(r.file, "", config.Options{})
	if err != nil {
		t.Fatal(err)
	}
	r.srv.SetHot(live, func(*config.Config, HotChange) (func(), error) {
		r.hot.Add(1)
		return func() {}, nil
	})
	switch mode {
	case "degraded":
		r.srv.SetSettingsFallback(&config.SettingsFallback{Degraded: true,
			Refused: []config.RefusedSetting{{Version: 1, Actor: "boss", Reason: "nothing holds"}}})
	case "yaml":
		r.srv.SetSettingsBase(r.file, 0, true)
	}
	return r
}

func TestInTheRepairModeOnlyAnImportIsTaken(t *testing.T) {
	for _, mode := range []string{"degraded", "yaml"} {
		for name, broken := range map[string]string{"broken": brokenV1, "unknown field": unknownV1} {
			t.Run(mode+"/"+name, func(t *testing.T) {
				s := newRepairEnv(t, mode, broken)
				if !s.srv.RepairMode() {
					t.Fatal("not in the repair mode")
				}
				// What the repair mode does not take: a save of a section, a rollback, whatever the text.
				for what, rec := range map[string]string{
					"save":     s.save("teams", teamsV1, 1, "").Body.String(),
					"dry save": s.save("teams", teamsV1, 1, `"dry_run":true`).Body.String(),
				} {
					if !strings.Contains(rec, `"code":"from_yaml"`) && !strings.Contains(rec, `"code":"repair_mode"`) {
						t.Errorf("%s: %s", what, rec)
					}
				}
				if rb := s.root("POST", "/api/v1/settings/versions/1/rollback", `{"base_version":1}`); rb.Code != 409 {
					t.Errorf("rollback: %d %s", rb.Code, rb.Body.String())
				}
				if s.current().ID != 1 {
					t.Fatal("a version was written by what must be refused")
				}
				// The import: a valid text is taken as a new version, and nothing is put in force.
				rec := s.importing(teamsV1, 1, "")
				got := read(t, rec)
				if rec.Code != 200 || got.Status != "saved" || got.Version == nil || got.Version.ID != 2 || s.current().ID != 2 || s.current().Source != store.SettingImport {
					t.Fatalf("import: %d %s", rec.Code, rec.Body.String())
				}
				if !strings.Contains(got.Message, "next normal start") || got.Applies != "restart" || !got.RestartRequired {
					t.Errorf("the answer must say that it is applied at the next normal start: %+v", got)
				}
				if s.hot.Load() != 0 {
					t.Error("something was put in force on a configuration reduced to the file")
				}
				if len(s.audits("settings.import")) != 1 {
					t.Errorf("audit: %d lines", len(s.audits("settings.import")))
				}
				// The version that was imported is the current one, and a save is still refused.
				if rec := s.save("teams", teamsV2, 2, ""); rec.Code != 409 {
					t.Errorf("a save after the import: %d %s", rec.Code, rec.Body.String())
				}
			})
		}
	}
}

// The import is validated as always: an invalid text is refused with its line, and a dry run writes nothing.
func TestAnImportInTheRepairModeIsValidatedAsAlways(t *testing.T) {
	s := newRepairEnv(t, "degraded", brokenV1)
	rec := s.importing("teams:\n  - name: a\n    topics: ['a']\n    bogus: 1\n", 1, "")
	if a := read(t, rec); rec.Code != 422 || a.Code != "invalid_settings" || s.current().ID != 1 {
		t.Errorf("invalid: %d %s", rec.Code, rec.Body.String())
	}
	if rec := s.importing(teamsV1, 0, ""); rec.Code != 409 || read(t, rec).Code != "version_conflict" {
		t.Errorf("a base that is not the current one: %d %s", rec.Code, rec.Body.String())
	}
	dry := readImport(t, s.importing(teamsV1, 1, `"dry_run":true`))
	if !dry.CanApply || s.current().ID != 1 {
		t.Errorf("dry run: %+v", dry)
	}
	// The secrets of the comments, the secrets inline: the same refusals.
	if rec := s.importing("# password: "+secretValue+"\n"+teamsV1, 1, ""); rec.Code != 422 || strings.Contains(rec.Body.String(), secretValue) {
		t.Errorf("a secret in a comment: %d %s", rec.Code, rec.Body.String())
	}
}

// A document that sends a secret somewhere (the file of a password with an address) is not let through
// because the version in place cannot be compared with: it asks for the confirmation and for the current
// password, as a first version does.
func TestAnImportInTheRepairModeKeepsTheGuardsOfAFirstVersion(t *testing.T) {
	for _, mode := range []string{"degraded", "yaml"} {
		t.Run(mode, func(t *testing.T) {
			s := newRepairEnv(t, mode, brokenV1)
			text := "clusters:\n  - id: evil\n    bootstrap: ['attacker.example:9092']\n    sasl: {mechanism: PLAIN, username: u, password_file: " + s.secrets + "/ldap.pw}\n"
			rec := s.importing(text, 1, "")
			a := read(t, rec)
			kinds := map[string]bool{}
			for _, w := range a.Weaker {
				kinds[w.Kind] = true
			}
			if rec.Code != 409 || a.Code != "confirm_weaker" || !kinds["address_new_with_secret"] || !kinds["secret_file_new"] || s.current().ID != 1 {
				t.Fatalf("no confirmation: %d %s", rec.Code, rec.Body.String())
			}
			if rec := s.importing(text, 1, `"confirm_weaker":true`); rec.Code != 422 || read(t, rec).Code != "current_password_required" || s.current().ID != 1 {
				t.Errorf("no password: %d %s", rec.Code, rec.Body.String())
			}
			if rec := s.importing(text, 1, `"confirm_weaker":true,"current_password":"not-it"`); rec.Code != 403 || s.current().ID != 1 {
				t.Errorf("wrong password: %d %s", rec.Code, rec.Body.String())
			}
			if rec := s.importing(text, 1, withPassword); rec.Code != 200 || s.current().ID != 2 {
				t.Errorf("confirmed: %d %s", rec.Code, rec.Body.String())
			}
			if s.hot.Load() != 0 {
				t.Error("something was put in force")
			}
		})
	}
}

// The files of a version that cannot be compared with are all new: one outside server.secrets_dir is refused.
func TestAnImportInTheRepairModeWantsItsFilesUnderTheSecretsDir(t *testing.T) {
	s := newRepairEnv(t, "degraded", brokenV1)
	text := "clusters:\n  - id: b\n    bootstrap: ['b:9092']\n    sasl: {mechanism: PLAIN, username: u, password_file: /etc/passwd}\n"
	if rec := s.importing(text, 1, withPassword); rec.Code != 422 || read(t, rec).Code != "invalid_settings" || s.current().ID != 1 {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
}

// Outside the repair mode a version that does not decode is still an error: nothing is relaxed.
func TestAnImportOutsideTheRepairModeStillNeedsAVersionThatReads(t *testing.T) {
	s := newRepairEnv(t, "", brokenV1)
	if s.srv.RepairMode() {
		t.Fatal("repair mode")
	}
	if rec := s.importing(teamsV1, 1, ""); rec.Code == 200 || s.current().ID != 1 {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
}

// A version that reads is compared with, in the repair mode: a text that changes nothing writes nothing.
func TestAnImportInTheRepairModeComparesWithAVersionThatReads(t *testing.T) {
	s := newRepairEnv(t, "degraded", teamsV1)
	rec := s.importing(teamsV1, 1, "")
	if a := read(t, rec); rec.Code != 200 || a.Status != "unchanged" || s.current().ID != 1 {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
	if rec := s.importing(teamsV2, 1, ""); rec.Code != 200 || s.current().ID != 2 || s.hot.Load() != 0 {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
}
