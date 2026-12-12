package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"koncierge/internal/store"
)

type importAnswer struct {
	answer
	BaseVersion int64 `json:"base_version"`
	CanApply    bool  `json:"can_apply"`
	Ignored     []string
	Notice      string
	Sections    []sectionImport
	Err         *answer `json:"error"`
}

// importing sends a document to the import, as root.
func (s *settingsEnv) importing(text string, base int64, extra string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(text)
	body := `{"base_version":` + itoa(base) + `,"text":` + string(b)
	if extra != "" {
		body += "," + extra
	}
	return s.root("POST", "/api/v1/settings/import", body+"}")
}

func readImport(t *testing.T, rec *httptest.ResponseRecorder) importAnswer {
	t.Helper()
	var a importAnswer
	decode(t, rec, &a)
	return a
}

// An export read again by an import gives the same text: the sections of the export into an empty
// installation, and the whole document (which carries the bootstrap of the file) into another one.
func TestAnExportThenItsImportGiveTheSameText(t *testing.T) {
	a := newSettingsEnv(t)
	cluster := "# the clusters\nclusters:\n  - id: a   # simulated\n    sim: small\n  - id: b\n    bootstrap: ['b:9092']\n    sasl: {mechanism: PLAIN, username: u, password_file: " + a.secrets + "/b.pw}\n"
	mask := "masking:\n  rules:\n    - {name: pci, topics: ['payments.*'], fields: [value.card], method: all}\n"
	a.version("system", store.SettingMigration, teamsV2+"\n"+cluster, "")
	a.version("boss", store.SettingUI, teamsV2+"\n"+cluster+mask, "")
	for _, scope := range []string{"settings", "full"} {
		exported := a.root("GET", "/api/v1/settings/export?scope="+scope, "").Body.String()
		b := newSettingsEnv(t)
		b.srv.SetSettingsBase(a.file, 0, false) // the same file, with its folder of secrets
		dry := readImport(t, b.importing(exported, 0, `"dry_run":true`))
		if dry.Status != "dry_run" || !dry.CanApply || dry.BaseVersion != 0 || len(dry.Sections) != 3 || dry.Err != nil {
			t.Fatalf("%s: dry run %+v", scope, dry)
		}
		for _, si := range dry.Sections {
			if si.Status != "added" || si.Added == 0 || si.Apply != "restart" {
				t.Errorf("%s: %+v", scope, si)
			}
		}
		if (scope == "full") != (len(dry.Ignored) == 2 && dry.Ignored[0] == "server" && dry.Ignored[1] == "auth" && strings.Contains(dry.Notice, "configuration file")) {
			t.Errorf("%s: ignored %v, notice %q", scope, dry.Ignored, dry.Notice)
		}
		if b.current().ID != 0 {
			t.Fatal("a dry run wrote")
		}
		rec := b.importing(exported, 0, `"comment":"from the other server",`+withPassword)
		got := readImport(t, rec)
		if rec.Code != 200 || got.Status != "saved" || got.Version == nil || got.Version.Source != "import" || got.Version.Comment != "from the other server" || got.Applies != "restart" {
			t.Fatalf("%s: %d %s", scope, rec.Code, rec.Body.String())
		}
		want := a.current().YAML
		if cur := b.current(); cur.YAML != want || cur.SHA != a.current().SHA {
			t.Errorf("%s: the text read again is not the one exported:\n%s\nagainst\n%s", scope, cur.YAML, want)
		}
		// Read again once more: nothing changes.
		if again := readImport(t, b.importing(exported, 1, "")); again.Status != "unchanged" || again.Version != nil {
			t.Errorf("%s: %+v", scope, again)
		}
		lines := b.audits("settings.import")
		if len(lines) != 1 || !strings.Contains(string(lines[0].Details), `"sections":["teams","masking","clusters"]`) || strings.Contains(string(lines[0].Details), "payments") {
			t.Errorf("%s: %+v", scope, lines)
		}
	}
}

// A partial import changes the sections it has and leaves the others; the preview says what changes by
// section, and what it ignores.
func TestAnImportChangesOnlyTheSectionsItHas(t *testing.T) {
	s := newSettingsEnv(t)
	s.version("system", store.SettingMigration, teamsV1+clustersV1, "")
	doc := "server:\n  listen: 0.0.0.0:80\nauth:\n  mode: none\n" + teamsV2 + "masking: {}\n"
	dry := readImport(t, s.importing(doc, 1, `"dry_run":true`))
	if !dry.CanApply || dry.BaseVersion != 1 || strings.Join(dry.Ignored, ",") != "server,auth" || strings.Join(dry.Changed, ",") != "teams,masking" {
		t.Fatalf("%+v", dry)
	}
	by := map[string]sectionImport{}
	for _, si := range dry.Sections {
		by[si.Key] = si
	}
	if by["teams"].Status != "changed" || by["teams"].Added != 3 || by["teams"].Removed != 1 || by["masking"].Status != "added" || len(dry.Sections) != 2 {
		t.Errorf("%+v", dry.Sections)
	}
	if len(dry.Diff) != 2 || dry.Applies != "restart" {
		t.Errorf("%+v", dry.Diff)
	}
	if rec := s.importing(doc, 1, ""); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if cur := s.current(); cur.YAML != teamsV2+clustersV1+"masking: {}\n" || cur.ID != 2 {
		t.Errorf("%q", cur.YAML)
	}
	if strings.Contains(s.current().YAML, "listen") || strings.Contains(s.current().YAML, "mode: none") {
		t.Error("a bootstrap key of the import is in the settings")
	}
	// Windows line ends are the same text.
	if a := readImport(t, s.importing(strings.ReplaceAll(teamsV2, "\n", "\r\n"), 2, "")); a.Status != "unchanged" {
		t.Errorf("%+v", a)
	}
	// A section saved with them is the same text too.
	if a := read(t, s.save("teams", strings.ReplaceAll(teamsV2, "\n", "\r\n"), 2, "")); a.Status != "unchanged" {
		t.Errorf("%+v", a)
	}
	// An empty document, and a document of the bootstrap alone: nothing to do.
	for _, d := range []string{"", "# only a comment\n", "server:\n  listen: x\n"} {
		if a := readImport(t, s.importing(d, 2, "")); a.Status != "unchanged" {
			t.Errorf("%q: %+v", d, a)
		}
	}
}

// The sections that cannot be taken are named with their reason, and the import is refused whole: a
// section that writes a secret inline, one that the file keeps, the directory when it changes. A dry run
// says it with a 200; the import itself with a 422.
func TestAnImportThatHasASectionItCannotTakeIsRefusedWhole(t *testing.T) {
	s := newSettingsEnv(t)
	file := bootFile(s.secrets, "export:\n  otlp:\n    url: http://otel:4318\n    headers: {Authorization: "+secretValue+"}\n")
	s.srv.SetSettingsBase(file, 0, false)
	v := s.version("system", store.SettingMigration, teamsV1, "")
	ldap := "auth:\n  ldap:\n    url: ldaps://ldap.example:636\n    bind_dn: cn=k\n    bind_password_file: " + s.secrets + "/ldap.pw\n    user_base_dn: ou=p\n    operator_groups: [cn=o]\n"
	doc := teamsV2 + // fine in itself
		"alerts:\n  mail: {addr: 'smtp:25', from: k@x, to: [o@x], password: " + secretValue + "}\n" + // inline secret
		"export:\n  otlp: {url: http://other:4318}\n" + // the file keeps export
		ldap // a change of the directory
	dry := readImport(t, s.importing(doc, v.ID, `"dry_run":true`))
	if dry.CanApply || len(dry.Refused) != 3 || len(dry.Sections) != 1 || dry.Sections[0].Key != "teams" {
		t.Fatalf("%+v", dry)
	}
	why := map[string]refusal{}
	for _, r := range dry.Refused {
		why[r.Section] = r
	}
	if r := why["alerts"]; r.Code != "secret_inline" || len(r.Fields) != 1 || r.Fields[0] != "alerts.mail.password" || r.Reason == "" {
		t.Errorf("alerts: %+v", r)
	}
	if r := why["export"]; r.Code != "kept_in_file" || len(r.Fields) != 1 {
		t.Errorf("export: %+v", r)
	}
	if r := why["auth.ldap"]; r.Code != "ldap_needs_test" {
		t.Errorf("auth.ldap: %+v", r)
	}
	rec := s.importing(doc, v.ID, "")
	a := read(t, rec)
	if rec.Code != 422 || a.Code != "import_refused" || len(a.Refused) != 3 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), secretValue) || strings.Contains(dry.Notice, secretValue) {
		t.Error("a secret is in the answer")
	}
	if s.current().ID != v.ID {
		t.Error("the sections that could be taken were saved: the import is all or nothing")
	}
	// Without the sections that cannot be taken it goes through.
	if rec := s.importing(teamsV2, v.ID, ""); rec.Code != 200 {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
}

// A document that does not validate is refused whole, with the error and its place; a dry run says it
// in its answer.
func TestAnInvalidImportIsRefusedWithItsError(t *testing.T) {
	s := newSettingsEnv(t)
	v := s.version("system", store.SettingMigration, teamsV1, "")
	bad := clustersV1 + "masking:\n  rules:\n    - name: r\n      topics: [x]\n      fields: [value]\n      method: nonsense\n"
	rec := s.importing(bad, v.ID, "")
	a := read(t, rec)
	if rec.Code != 422 || a.Code != "invalid_settings" || a.Section != "masking" || a.Line != 6 {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
	dry := readImport(t, s.importing(bad, v.ID, `"dry_run":true`))
	if dry.CanApply || dry.Err == nil || dry.Err.Code != "invalid_settings" || dry.Err.Section != "masking" || dry.Err.Line != 6 {
		t.Errorf("%+v", dry)
	}
	// A key that is not a section, YAML that does not read, a file outside the folder of secrets.
	for _, doc := range []string{"nothing: 1\n", "teams: [\n", "teams:\n  - name: a\n    topics: [x]\nteams: []\n",
		"export:\n  otlp:\n    url: http://o:4318\n    header_files: {A: /etc/passwd}\n"} {
		if rec := s.importing(doc, v.ID, ""); rec.Code != 422 || read(t, rec).Code != "invalid_settings" {
			t.Errorf("%q: %d %s", doc, rec.Code, rec.Body.String())
		}
		if dry := readImport(t, s.importing(doc, v.ID, `"dry_run":true`)); dry.CanApply || dry.Err == nil {
			t.Errorf("%q dry run: %+v", doc, dry)
		}
	}
	if s.current().ID != v.ID {
		t.Error("something was written")
	}
}

// An import is a save: it wants the current version, the confirmation for what weakens a guard, and
// 1 MiB at most.
func TestAnImportHasTheRulesOfASave(t *testing.T) {
	s := newSettingsEnv(t)
	mask := "masking:\n  rules:\n    - {name: pci, topics: ['x'], fields: [value], method: all}\n"
	s.version("system", store.SettingMigration, teamsV1+mask, "")
	v2 := s.version("boss", store.SettingUI, teamsV1+mask+clustersV1, "")
	if rec := s.importing(teamsV2, 1, ""); rec.Code != 409 || read(t, rec).Code != "version_conflict" || read(t, rec).Current != v2.ID {
		t.Errorf("conflict: %d %s", rec.Code, rec.Body.String())
	}
	if rec := s.importing(teamsV2, 1, `"dry_run":true`); rec.Code != 409 {
		t.Errorf("conflict, dry run: %d", rec.Code)
	}
	for _, body := range []string{`{"text":""}`, `{"base_version":2}`, `{"base_version":2,"text":"","x":1}`} {
		if rec := s.root("POST", "/api/v1/settings/import", body); rec.Code != 400 {
			t.Errorf("%s: %d", body, rec.Code)
		}
	}
	// A masking that goes.
	rec := s.importing("masking: {}\n", 2, "")
	if a := read(t, rec); rec.Code != 409 || a.Code != "confirm_weaker" || a.Weaker[0].Kind != "masking_rule_removed" {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
	dry := readImport(t, s.importing("masking: {}\n", 2, `"dry_run":true`))
	if !dry.CanApply || len(dry.Weaker) != 1 || s.current().ID != 2 {
		t.Errorf("%+v", dry)
	}
	if rec := s.importing("masking: {}\n", 2, `"confirm_weaker":true`); rec.Code != 200 {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
	// The size: 1 MiB of text at most, 413 above; at the limit it is read.
	pad := func(n int) string {
		return "teams:\n  - name: a\n    topics: ['a']\n#" + strings.Repeat("x", n-len("teams:\n  - name: a\n    topics: ['a']\n#")-1) + "\n"
	}
	if text := pad(1 << 20); len(text) != 1<<20 {
		t.Fatalf("%d", len(text))
	} else if rec := s.importing(text, 3, `"dry_run":true`); rec.Code == 413 {
		// The text itself is not too large; the whole document with what the settings hold may be.
		t.Errorf("at the limit: %d %s", rec.Code, rec.Body.String())
	}
	if rec := s.importing(pad(1<<20+1), 3, ""); rec.Code != 413 || read(t, rec).Code != "too_large" {
		t.Errorf("above: %d", rec.Code)
	}
	if rec := s.root("POST", "/api/v1/settings/import", `{"base_version":3,"text":"`+strings.Repeat("x", 5<<20)+`"}`); rec.Code != 413 {
		t.Errorf("a body of 5 MiB: %d", rec.Code)
	}
}

// -settings-from-yaml: the import is the one write that is taken (27-R3: it repairs the database), and it
// is not put in force. (It was refused before: the test said so.)
func TestAnImportIsTakenWhenTheDatabaseIsLeftAside(t *testing.T) {
	s := newSettingsEnv(t)
	s.srv.SetSettingsBase(s.file, 0, true)
	rec := s.importing(teamsV1, 0, "")
	if a := read(t, rec); rec.Code != 200 || a.Status != "saved" || !strings.Contains(a.Message, "next normal start") || s.current().ID != 1 {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
}
