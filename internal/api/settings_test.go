package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// settingsEnv is a local server where root and boss are super administrators and op and rd are
// not, with a configuration file that has its bootstrap and a folder of secrets, and a journal that
// the tests read.
type settingsEnv struct {
	*env
	dir, secrets string
	file         string
	logs         *bytes.Buffer
	cookie       *http.Cookie
	csrf         string
}

// The secret of the test: it is in a file of the folder of secrets, and nowhere else.
const (
	secretValue = "hunter2-the-ldap-secret"
	// textMarker is written in the sections that the tests save: it must be in the table of the
	// versions and in no other place.
	textMarker = "marker-of-the-text-of-a-section"
)

func bootFile(secrets, extra string) string {
	return "server:\n  listen: 127.0.0.1:0\n  secrets_dir: " + secrets + "\nauth:\n  mode: local\n  super_admins: [root, boss]\n" + extra
}

func newSettingsEnv(t *testing.T) *settingsEnv {
	t.Helper()
	e := superEnv(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	secrets := filepath.Join(dir, "secrets")
	if err := os.Mkdir(secrets, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"b.pw", "ldap.pw"} {
		if err := os.WriteFile(filepath.Join(secrets, f), []byte(secretValue+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := &settingsEnv{env: e, dir: dir, secrets: secrets, file: bootFile(secrets, ""), logs: &bytes.Buffer{}}
	e.srv.log = slog.New(slog.NewTextHandler(s.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	e.srv.SetSettingsBase(s.file, 0, false)
	s.cookie, s.csrf, _ = e.login("root", testPassword)
	return s
}

func (s *settingsEnv) as(cookie *http.Cookie, csrf, method, path, body string) *httptest.ResponseRecorder {
	return s.do(call{method: method, path: path, body: body, cookie: cookie, csrf: csrf})
}

// root calls a route as the super administrator root.
func (s *settingsEnv) root(method, path, body string) *httptest.ResponseRecorder {
	return s.as(s.cookie, s.csrf, method, path, s.confirming(method, path, body))
}

// confirming gives a write that says confirm_weaker (and no `confirmed` of its own) the list of what it
// confirms, as a screen does: the entries that a dry run of the same request shows (27-R5: the boolean alone
// confirms nothing). A test that means the boolean alone, or a list of its own, says "confirmed" itself.
func (s *settingsEnv) confirming(method, path, body string) string {
	if !strings.Contains(body, `"confirm_weaker":true`) || strings.Contains(body, `"confirmed"`) || !strings.HasSuffix(body, "}") {
		return body
	}
	dry := s.as(s.cookie, s.csrf, method, path, strings.TrimSuffix(body, "}")+`,"dry_run":true}`)
	var shown struct {
		Weaker json.RawMessage `json:"weaker"`
	}
	if dry.Code != 200 || json.Unmarshal(dry.Body.Bytes(), &shown) != nil || len(shown.Weaker) == 0 {
		return body
	}
	return strings.TrimSuffix(body, "}") + `,"confirmed":` + string(shown.Weaker) + "}"
}

// version writes a version straight in the store, as another save would have.
func (s *settingsEnv) version(actor, source, yaml, comment string) store.SettingVersion {
	s.t.Helper()
	s.clk.Advance(time.Minute)
	var base int64
	if cur, err := s.st.CurrentSetting(context.Background()); err == nil {
		base = cur.ID
	}
	v, err := s.st.SaveSetting(context.Background(), store.SettingWrite{YAML: yaml, Actor: actor, Source: source, BaseVersion: base, Comment: comment})
	if err != nil {
		s.t.Fatal(err)
	}
	return v
}

func decode(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatalf("%v in %s", err, rec.Body.String())
	}
}

const (
	teamsV1    = "teams:\n  - name: payments\n    topics: ['^payments\\.']\n"
	teamsV2    = "teams:\n  - name: payments\n    topics: ['^payments\\.', '^billing$']\n  - name: data\n    topics: ['^etl\\.']\n"
	clustersV1 = "clusters:\n  - id: a\n    sim: small\n"
)

// The routes that read the settings, by role: the super administrators by the file get the answer;
// an operator, a reader, a personal token and the call in process of the assistant do not (404, or
// 401 without a session), whatever the route.
func TestTheReadRoutesOfTheSettingsAreForSuperAdministratorsOnly(t *testing.T) {
	s := newSettingsEnv(t)
	s.version("boss", store.SettingUI, teamsV1, "")
	routes := []string{
		"/api/v1/settings", "/api/v1/settings/versions", "/api/v1/settings/versions/1", "/api/v1/settings/sections/teams",
		"/api/v1/settings/export", "/api/v1/settings/export?scope=full",
	}
	absent := s.do(call{method: "GET", path: "/api/v1/settings/nothing", cookie: s.cookie})
	op, _, _ := s.login("op", testPassword)
	rd, _, _ := s.login("rd", testPassword)
	tc := s.createToken(s.cookie, s.csrf, "claude")
	for _, path := range routes {
		if rec := s.root("GET", path, ""); rec.Code != 200 {
			t.Errorf("root %s: %d %s", path, rec.Code, rec.Body.String())
		}
		for name, cookie := range map[string]*http.Cookie{"operator": op, "reader": rd} {
			rec := s.do(call{method: "GET", path: path, cookie: cookie})
			if rec.Code != 404 || rec.Body.String() != absent.Body.String() {
				t.Errorf("%s on %s: %d %s", name, path, rec.Code, rec.Body.String())
			}
		}
		if rec := s.do(call{method: "GET", path: path}); rec.Code != 401 {
			t.Errorf("no session on %s: %d", path, rec.Code)
		}
		if rec := s.do(call{method: "GET", path: path, header: map[string]string{"Authorization": "Bearer " + tc.Secret}}); rec.Code != 401 {
			t.Errorf("token on %s: %d", path, rec.Code)
		}
		code, _, err := s.srv.Call(context.Background(), auth.User{Name: "root", Role: auth.RoleOperator, Super: true}, "GET", path, nil)
		if err != nil || code != 404 {
			t.Errorf("call in process on %s: %d %v", path, code, err)
		}
	}
	// Nothing was written to the audit trail by the refusals.
	entries, _ := s.st.Audits(context.Background(), 100, 0)
	for _, e := range entries {
		if e.Action == "settings.export" && e.Actor != "root" {
			t.Errorf("an export by %s", e.Actor)
		}
	}
}

// The list of the sections: the bootstrap ones are read only and in the file, a section that the file
// keeps for a secret written inline is in the file and read only, the others are in the database,
// with the saved version and the applied one, and what waits.
func TestTheSectionsAreListedWithWhereTheyAre(t *testing.T) {
	s := newSettingsEnv(t)
	inline := "alerts:\n  mail: {addr: 'smtp:25', from: k@x, to: [ops@x], password: " + secretValue + "}\n"
	s.srv.SetSettingsBase(bootFile(s.secrets, inline), 0, false)
	v1 := s.version("system", store.SettingMigration, teamsV1, "imported once")
	if err := s.st.ConfirmSetting(context.Background(), v1.ID); err != nil {
		t.Fatal(err)
	}
	s.srv.SetSettingsBase(bootFile(s.secrets, inline), v1.ID, false)
	v2 := s.version("boss", store.SettingUI, teamsV2+clustersV1, "")

	rec := s.root("GET", "/api/v1/settings", "")
	if rec.Code != 200 {
		t.Fatal(rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), secretValue) {
		t.Fatal("a secret of the file is in the answer")
	}
	var got struct {
		Saved, Applied  int64
		Pending         []string
		RestartRequired bool `json:"restart_required"`
		FromYAML        bool `json:"from_yaml"`
		Version         versionView
		Sections        []sectionInfo
	}
	decode(t, rec, &got)
	if got.Saved != v2.ID || got.Applied != v1.ID || !got.RestartRequired || got.FromYAML {
		t.Errorf("%+v", got)
	}
	if strings.Join(got.Pending, ",") != "teams,clusters" || got.Version.ID != v2.ID || got.Version.YAML != "" || !got.Version.Current || got.Version.Applied {
		t.Errorf("pending %v, version %+v", got.Pending, got.Version)
	}
	by := map[string]sectionInfo{}
	var keys []string
	for _, in := range got.Sections {
		by[in.Key] = in
		keys = append(keys, in.Key)
	}
	if strings.Join(keys, ",") != "server,auth,alerts,assistant,teams,export,masking,clusters,auth.ldap" {
		t.Errorf("sections %v", keys)
	}
	for _, k := range []string{"server", "auth"} {
		if in := by[k]; in.Where != "file" || !in.ReadOnly || in.Reason != "bootstrap" {
			t.Errorf("%s: %+v", k, in)
		}
	}
	if in := by["alerts"]; in.Where != "file" || !in.ReadOnly || in.Reason != "secret_inline" || len(in.Fields) != 1 || in.Fields[0] != "alerts.mail.password" {
		t.Errorf("alerts: %+v", in)
	}
	if in := by["teams"]; in.Where != "database" || in.ReadOnly || in.State != "pending" || in.Apply != "restart" || !in.Present || in.Count == nil || *in.Count != 2 {
		t.Errorf("teams: %+v", in)
	}
	if in := by["clusters"]; in.State != "pending" || in.Count == nil || *in.Count != 1 {
		t.Errorf("clusters: %+v", in)
	}
	if in := by["masking"]; in.Present || in.State != "applied" || in.Count != nil {
		t.Errorf("masking: %+v", in)
	}
	if in := by["auth.ldap"]; in.ReadOnly || in.Reason != "ldap_needs_test" { // writable, with a test of connection (27-4)
		t.Errorf("auth.ldap: %+v", in)
	}
	// The section as the editor reads it: the text, and the version to save from.
	var one struct {
		Section     sectionInfo
		Text        string
		BaseVersion int64 `json:"base_version"`
	}
	decode(t, s.root("GET", "/api/v1/settings/sections/teams", ""), &one)
	if one.Text != teamsV2 || one.BaseVersion != v2.ID || one.Section.Key != "teams" {
		t.Errorf("%+v", one)
	}
	decode(t, s.root("GET", "/api/v1/settings/sections/alerts", ""), &one)
	if one.Text != "" || one.Section.Where != "file" {
		t.Errorf("a section kept in the file: %+v", one)
	}
	if rec := s.root("GET", "/api/v1/settings/sections/server", ""); rec.Code != 404 {
		t.Errorf("a bootstrap section is not one of the settings: %d", rec.Code)
	}
	// An installation with nothing saved.
	fresh := newSettingsEnv(t)
	decode(t, fresh.root("GET", "/api/v1/settings", ""), &got)
	if got.Saved != 0 || got.Applied != 0 || got.RestartRequired || len(got.Pending) != 0 {
		t.Errorf("fresh: %+v", got)
	}
	if rec := fresh.root("GET", "/api/v1/settings", ""); !strings.Contains(rec.Body.String(), `"version":null`) {
		t.Errorf("fresh: %s", rec.Body.String())
	}
}

// With -settings-from-yaml the database is left aside: the routes say so, and nothing waits.
func TestTheSettingsSayWhenTheDatabaseWasLeftAside(t *testing.T) {
	s := newSettingsEnv(t)
	s.version("boss", store.SettingUI, teamsV1, "")
	s.srv.SetSettingsBase(s.file, 0, true)
	var got struct {
		FromYAML        bool `json:"from_yaml"`
		RestartRequired bool `json:"restart_required"`
	}
	decode(t, s.root("GET", "/api/v1/settings", ""), &got)
	if !got.FromYAML || got.RestartRequired {
		t.Errorf("%+v", got)
	}
}

// The versions: who, when, from where, which sections each changes from the one before, whether a
// start confirmed it, and which one runs.
func TestTheVersionsAreListedNewestFirstWithTheirSections(t *testing.T) {
	s := newSettingsEnv(t)
	t1 := s.version("system", store.SettingMigration, teamsV1+clustersV1, "imported once")
	s.st.ConfirmSetting(context.Background(), t1.ID)
	s.version("boss", store.SettingUI, teamsV2+clustersV1, "a team")
	v3 := s.version("root", store.SettingImport, teamsV2+"masking:\n  rules: []\n"+clustersV1, "")
	s.srv.SetSettingsBase(s.file, t1.ID, false)

	var got struct {
		Versions []versionView
		Next     int64
	}
	decode(t, s.root("GET", "/api/v1/settings/versions", ""), &got)
	if len(got.Versions) != 3 || got.Next != 0 {
		t.Fatalf("%+v", got)
	}
	for i, want := range []struct {
		id       int64
		actor    string
		source   string
		sections string
		confirm  bool
	}{
		{3, "root", "import", "masking", false},
		{2, "boss", "ui", "teams", false},
		{1, "system", "migration", "teams,clusters", true},
	} {
		v := got.Versions[i]
		if v.ID != want.id || v.Actor != want.actor || v.Source != want.source || strings.Join(v.Sections, ",") != want.sections || v.Confirmed != want.confirm ||
			v.YAML != "" || v.Bytes == 0 || len(v.SHA) != 64 || v.Ts == 0 || v.Applied != (v.ID == 1) || v.Current != (v.ID == 3) {
			t.Errorf("version %d: %+v", want.id, v)
		}
	}
	if got.Versions[1].Comment != "a team" || got.Versions[0].ID != v3.ID {
		t.Errorf("%+v", got.Versions)
	}
	// Pages: limit, and the cursor.
	page := got
	page.Versions, page.Next = nil, 0
	decode(t, s.root("GET", "/api/v1/settings/versions?limit=2", ""), &page)
	if len(page.Versions) != 2 || page.Next != 2 {
		t.Fatalf("page: %+v", page)
	}
	last := got
	last.Versions, last.Next = nil, 0
	decode(t, s.root("GET", "/api/v1/settings/versions?limit=2&before=2", ""), &last)
	if len(last.Versions) != 1 || last.Versions[0].ID != 1 || last.Next != 0 || strings.Join(last.Versions[0].Sections, ",") != "teams,clusters" {
		t.Errorf("last page: %+v", last)
	}
	for _, q := range []string{"limit=0", "limit=x", "before=-1", "before=x"} {
		if rec := s.root("GET", "/api/v1/settings/versions?"+q, ""); rec.Code != 400 {
			t.Errorf("%s: %d", q, rec.Code)
		}
	}
}

// A version, with its text, and what it changes: from the version before, from the current one, from
// any other; per section, as hunks of lines. Worked out for the request: nothing of it is stored.
func TestAVersionShowsItsTextAndTheDifferenceFromAnother(t *testing.T) {
	s := newSettingsEnv(t)
	s.version("system", store.SettingMigration, teamsV1+clustersV1, "")
	s.version("boss", store.SettingUI, teamsV2+clustersV1, "")
	s.version("boss", store.SettingUI, teamsV2, "")

	type diff struct {
		Section string
		Status  string
		Added   int
		Removed int
		Apply   string
		Hunks   []diffHunk
	}
	var got struct {
		Version versionView
		YAML    string
		Against int64
		Diff    []diff
	}
	decode(t, s.root("GET", "/api/v1/settings/versions/2", ""), &got)
	if got.YAML != teamsV2+clustersV1 || got.Against != 1 || got.Version.ID != 2 || len(got.Diff) != 1 {
		t.Fatalf("%+v", got)
	}
	d := got.Diff[0]
	if d.Section != "teams" || d.Status != "changed" || d.Added != 3 || d.Removed != 1 || d.Apply != "restart" || len(d.Hunks) != 1 {
		t.Fatalf("%+v", d)
	}
	var plus, minus []string
	for _, l := range d.Hunks[0].Lines {
		switch l.Op {
		case "+":
			plus = append(plus, l.Text)
		case "-":
			minus = append(minus, l.Text)
		}
	}
	if len(minus) != 1 || minus[0] != `    topics: ['^payments\.']` || len(plus) != 3 || plus[0] != `    topics: ['^payments\.', '^billing$']` {
		t.Errorf("-%q +%q", minus, plus)
	}
	if h := d.Hunks[0]; h.OldStart != 1 || h.NewStart != 1 || h.OldLines != 3 || h.NewLines != 5 {
		t.Errorf("hunk %+v", h)
	}
	// The first version has no version before it: everything it holds is added.
	decode(t, s.root("GET", "/api/v1/settings/versions/1", ""), &got)
	if got.Against != 0 || len(got.Diff) != 2 || got.Diff[0].Status != "added" || got.Diff[0].Hunks[0].OldStart != 0 || got.Diff[1].Section != "clusters" {
		t.Errorf("version 1: %+v", got)
	}
	// Against the current one: what a rollback to version 2 would change.
	decode(t, s.root("GET", "/api/v1/settings/versions/2?against=current", ""), &got)
	if got.Against != 3 || len(got.Diff) != 1 || got.Diff[0].Section != "clusters" || got.Diff[0].Status != "added" {
		t.Errorf("against current: %+v", got)
	}
	// Against any version, one that is later than it included.
	decode(t, s.root("GET", "/api/v1/settings/versions/3?against=1", ""), &got)
	if got.Against != 1 || len(got.Diff) != 2 || got.Diff[0].Section != "teams" || got.Diff[1].Section != "clusters" || got.Diff[1].Status != "removed" {
		t.Errorf("against 1: %+v", got)
	}
	// The same text: no difference.
	decode(t, s.root("GET", "/api/v1/settings/versions/2?against=2", ""), &got)
	if len(got.Diff) != 0 || !strings.Contains(s.root("GET", "/api/v1/settings/versions/2?against=2", "").Body.String(), `"diff":[]`) {
		t.Errorf("same: %+v", got)
	}
	for q, want := range map[string]int{"versions/9": 404, "versions/0": 404, "versions/x": 404, "versions/2?against=9": 404, "versions/2?against=x": 400, "versions/2?against=0": 400} {
		if rec := s.root("GET", "/api/v1/settings/"+q, ""); rec.Code != want {
			t.Errorf("%s: %d, want %d", q, rec.Code, want)
		}
	}
	// Nothing of a difference is kept: no table of the database holds one, and the audit trail has
	// no text.
	if tables := holds(t, s.st, "setting_version", "payments"); len(tables) != 0 {
		t.Errorf("the text of a section is in %v", tables)
	}
}

// holds lists the tables of the database, but skip (one table), whose text holds the needle.
func holds(t *testing.T, st *store.Store, skip, needle string) []string {
	t.Helper()
	rows, err := st.Meta.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var n string
		rows.Scan(&n)
		tables = append(tables, n)
	}
	rows.Close()
	var found []string
	for _, table := range tables {
		if table == skip {
			continue
		}
		cols, err := st.Meta.Query(fmt.Sprintf(`SELECT * FROM "%s"`, table))
		if err != nil {
			t.Fatal(err)
		}
		names, _ := cols.Columns()
		for cols.Next() {
			vals := make([]any, len(names))
			ptrs := make([]any, len(names))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			cols.Scan(ptrs...)
			for _, v := range vals {
				var s string
				switch x := v.(type) {
				case string:
					s = x
				case []byte:
					s = string(x)
				}
				if strings.Contains(s, needle) && !slices.Contains(found, table) {
					found = append(found, table)
				}
			}
		}
		cols.Close()
	}
	return found
}

// The export of the sections is the text of the version as it was saved, byte for byte; the full one
// is a document that a start can read, with the bootstrap of the file and without what the file keeps
// for a secret written in it. Both are audited with a number, a hash and the sections, never a text.
func TestTheExportIsTheSavedTextAndIsAudited(t *testing.T) {
	s := newSettingsEnv(t)
	inline := "alerts:\n  mail: {addr: 'smtp:25', from: k@x, to: [ops@x], password: " + secretValue + "}\n"
	s.srv.SetSettingsBase(bootFile(s.secrets, inline), 0, false)
	text := "# the payments team, as written\n" + teamsV1 + "\n" + clustersV1
	v := s.version("boss", store.SettingUI, text, "")

	rec := s.root("GET", "/api/v1/settings/export", "")
	if rec.Code != 200 || rec.Body.String() != text {
		t.Fatalf("%d %q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/yaml") ||
		rec.Header().Get("Content-Disposition") != `attachment; filename="koncierge-settings-v1.yaml"` || rec.Header().Get("X-Settings-Version") != "1" ||
		rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("X-Settings-Omitted") != "" {
		t.Errorf("headers %v", rec.Header())
	}
	full := s.root("GET", "/api/v1/settings/export?scope=full", "")
	if full.Code != 200 || full.Header().Get("X-Settings-Omitted") != "alerts" {
		t.Fatalf("%d %v", full.Code, full.Header())
	}
	body := full.Body.String()
	if strings.Contains(body, secretValue) || strings.Contains(body, "password") || strings.Contains(body, "smtp:25") {
		t.Errorf("what the file keeps for a secret is in the export:\n%s", body)
	}
	for _, in := range []string{"server:", "secrets_dir: " + s.secrets, "super_admins: [root, boss]", "# the payments team, as written", "id: a", "# Left out: alerts"} {
		if !strings.Contains(body, in) {
			t.Errorf("%q is not in the export:\n%s", in, body)
		}
	}
	if full.Header().Get("Content-Disposition") != `attachment; filename="koncierge-config-v1.yaml"` {
		t.Errorf("%v", full.Header())
	}
	// An older version, by its number; one that does not exist; a scope that is not one.
	s.version("boss", store.SettingUI, teamsV2, "")
	if rec := s.root("GET", "/api/v1/settings/export?version=1", ""); rec.Body.String() != text {
		t.Errorf("version 1: %q", rec.Body.String())
	}
	for q, want := range map[string]int{"version=9": 404, "version=x": 400, "scope=all": 400} {
		if rec := s.root("GET", "/api/v1/settings/export?"+q, ""); rec.Code != want {
			t.Errorf("%s: %d", q, rec.Code)
		}
	}
	// The audit: who exported what, and no text.
	entries, _ := s.st.Audits(context.Background(), 100, 0)
	n := 0
	for _, e := range entries {
		if e.Action != "settings.export" {
			continue
		}
		n++
		var d map[string]any
		json.Unmarshal(e.Details, &d)
		for k := range d {
			if k != "version" && k != "sha" && k != "scope" && k != "sections" {
				t.Errorf("the audit line of an export has %q: %s", k, e.Details)
			}
		}
		if e.Actor != "root" || e.Target != store.SettingsAuditTarget || strings.Contains(string(e.Details), "payments") {
			t.Errorf("%+v", e)
		}
	}
	if n != 3 { // the sections, the full document, version 1
		t.Errorf("%d audit lines of an export", n)
	}
	if v.SHA == "" || strings.Contains(s.logs.String(), secretValue) || strings.Contains(s.logs.String(), "payments") {
		t.Errorf("the journal:\n%s", s.logs.String())
	}
}

// Nothing saved yet: the export of the sections is an empty document, and the full one is the
// bootstrap of the file.
func TestTheExportOfAnInstallationWithNothingSaved(t *testing.T) {
	s := newSettingsEnv(t)
	if rec := s.root("GET", "/api/v1/settings/export", ""); rec.Code != 200 || rec.Body.String() != "" || rec.Header().Get("X-Settings-Version") != "0" {
		t.Errorf("%d %q", rec.Code, rec.Body.String())
	}
	rec := s.root("GET", "/api/v1/settings/export?scope=full", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "secrets_dir") || strings.Contains(rec.Body.String(), "teams") {
		t.Errorf("%d %q", rec.Code, rec.Body.String())
	}
}
