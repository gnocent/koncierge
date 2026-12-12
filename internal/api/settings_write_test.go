package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

const sections = "/api/v1/settings/sections/"

// save sends the text of a section as the super administrator root.
func (s *settingsEnv) save(key, text string, base int64, extra string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(text)
	body := `{"base_version":` + itoa(base) + `,"text":` + string(b)
	if extra != "" {
		body += "," + extra
	}
	return s.root("PUT", sections+key, body+"}")
}

// withPassword confirms a weakening and gives the current password of root, which a write that can send a
// secret somewhere else needs (27-R2).
var withPassword = `"confirm_weaker":true,"current_password":"` + testPassword + `"`

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

type answer struct {
	Status          string
	Valid           bool
	Message         string
	Changed         []string
	Applies         string
	RestartRequired bool `json:"restart_required"`
	Version         *versionView
	Weaker          []weakView
	Diff            []sectionDiff

	// errors
	Error    string
	Code     string
	Section  string
	Line     int
	FromFile bool `json:"from_file"`
	Current  int64
	By       string
	Ts       int64
	Fields   []string
	Refused  []refusal

	// a rule of the alerts that is refused
	Field     string
	FieldCode string `json:"field_code"`
}

type weakView struct{ Kind, Section, Detail string }

func read(t *testing.T, rec *httptest.ResponseRecorder) answer {
	t.Helper()
	var a answer
	decode(t, rec, &a)
	return a
}

func (s *settingsEnv) current() store.SettingVersion {
	v, err := s.st.CurrentSetting(context.Background())
	if err != nil {
		return store.SettingVersion{}
	}
	return v
}

func (s *settingsEnv) audits(action string) []store.AuditEntry {
	all, _ := s.st.Audits(context.Background(), 200, 0)
	var out []store.AuditEntry
	for _, e := range all {
		if e.Action == action {
			out = append(out, e)
		}
	}
	return out
}

// Saving a section writes a new version with the text of the section as it was typed, the others
// untouched and in their place, and the line of audit with it; it says that the version is applied at
// the restart.
func TestSavingASectionWritesAVersionAndItsAudit(t *testing.T) {
	s := newSettingsEnv(t)
	text := "# " + textMarker + "\n" + teamsV1
	a := read(t, s.save("teams", text, 0, `"comment":"first team"`))
	if a.Status != "saved" || a.Version == nil || a.Version.ID != 1 || a.Version.Actor != "root" || a.Version.Source != "ui" || a.Version.Comment != "first team" ||
		strings.Join(a.Changed, ",") != "teams" || a.Applies != "restart" || !a.RestartRequired || !strings.Contains(a.Message, "restarts") || a.Version.YAML != "" {
		t.Fatalf("%+v", a)
	}
	if cur := s.current(); cur.YAML != text || cur.ID != 1 {
		t.Errorf("the text saved: %q", cur.YAML)
	}
	// A second section goes after the first; a save of the first leaves the second as it is.
	a = read(t, s.save("clusters", clustersV1, 1, ""))
	if a.Status != "saved" || a.Version.ID != 2 || a.Version.Parent != 1 {
		t.Fatalf("%+v", a)
	}
	a = read(t, s.save("teams", teamsV2, 2, ""))
	if a.Status != "saved" || s.current().YAML != teamsV2+clustersV1 {
		t.Fatalf("%+v %q", a, s.current().YAML)
	}
	if len(a.Diff) != 1 || a.Diff[0].Section != "teams" || a.Diff[0].Added != 3 || a.Diff[0].Removed != 2 {
		t.Errorf("diff %+v", a.Diff)
	}
	// The audit: the actor, the number, the sections and the hash; nothing of the text or the comment.
	lines := s.audits("settings.save")
	if len(lines) != 3 {
		t.Fatalf("%d lines", len(lines))
	}
	for _, e := range lines {
		var d map[string]any
		json.Unmarshal(e.Details, &d)
		for k := range d {
			if k != "version" && k != "sha" && k != "sections" && k != "parent" {
				t.Errorf("the audit line has %q: %s", k, e.Details)
			}
		}
		if e.Actor != "root" || e.Target != "settings" || strings.Contains(string(e.Details), "payments") || strings.Contains(string(e.Details), "first team") || strings.Contains(string(e.Details), textMarker) {
			t.Errorf("%+v", e)
		}
	}
	// Removing a section: an empty text.
	a = read(t, s.save("clusters", "", 3, ""))
	if a.Status != "saved" || s.current().YAML != teamsV2 {
		t.Errorf("%+v %q", a, s.current().YAML)
	}
}

// Nothing is written when nothing changes, nor on a dry run, which says what would happen.
func TestAnUnchangedSaveAndADryRunWriteNothing(t *testing.T) {
	s := newSettingsEnv(t)
	s.version("boss", store.SettingUI, teamsV1, "")
	before := len(s.audits("settings.save"))
	a := read(t, s.save("teams", teamsV1, 1, ""))
	if a.Status != "unchanged" || a.Version != nil || len(a.Changed) != 0 || a.Applies != "none" {
		t.Errorf("%+v", a)
	}
	rec := s.save("teams", teamsV2, 1, `"dry_run":true`)
	a = read(t, rec)
	if rec.Code != 200 || a.Status != "dry_run" || !a.Valid || a.Version != nil || strings.Join(a.Changed, ",") != "teams" || len(a.Diff) != 1 || a.Applies != "restart" {
		t.Errorf("%d %+v", rec.Code, a)
	}
	if cur := s.current(); cur.ID != 1 || len(s.audits("settings.save")) != before {
		t.Errorf("a version or an audit line was written: %+v", cur)
	}
	// A dry run of a text that is not valid says so as the real one does.
	if rec := s.save("teams", "teams:\n  - name: x\n    topics: ['(']\n", 1, `"dry_run":true`); rec.Code != 422 {
		t.Errorf("%d", rec.Code)
	}
}

// The text is validated with the file before anything is written: the error has its section and its
// line in the text that was sent, and nothing is saved.
func TestAnInvalidTextIsRefusedWithItsLine(t *testing.T) {
	s := newSettingsEnv(t)
	v1 := s.version("boss", store.SettingUI, clustersV1, "")
	saves := len(s.audits("settings.save"))
	bad := "teams:\n  - name: payments\n    topics: ['^payments\\.']\n  - name: data\n    topics: ['^orders\\.(raw']\n"
	rec := s.save("teams", bad, v1.ID, "")
	a := read(t, rec)
	if rec.Code != 422 || a.Code != "invalid_settings" || a.Section != "teams" || a.Line != 5 || !strings.Contains(a.Error, "teams[1]") {
		t.Errorf("%d %+v", rec.Code, a)
	}
	// An error of the YAML itself, and a text that is not a section.
	for text, want := range map[string]struct {
		line    int
		section string
	}{
		"teams:\n  - name: payments\n   topics: [x]\n": {1, "teams"},
		"teams:\n  - name: a\n    ulr: x\n":            {3, "teams"},
		"clusters:\n  - id: a\n    sim: small\n":       {0, "teams"}, // another section than the one that is saved
		"server:\n  listen: x\n":                       {1, "teams"},
		"teams: []\nteams: []\n":                       {2, "teams"},
	} {
		rec := s.save("teams", text, v1.ID, "")
		a := read(t, rec)
		if rec.Code != 422 || a.Code != "invalid_settings" || (want.line > 0 && a.Line != want.line) || a.Section != want.section {
			t.Errorf("%q: %d %+v", text, rec.Code, a)
		}
	}
	// An error of the whole document that is in another section (a team of an unknown cluster is
	// not one, so a masking rule with a method that does not exist stands for it): the section named is
	// the one that holds it.
	rec = s.save("masking", "masking:\n  rules:\n    - name: r\n      topics: [x]\n      fields: [value]\n      method: nonsense\n", v1.ID, "")
	a = read(t, rec)
	if rec.Code != 422 || a.Section != "masking" || a.Line != 6 || a.FromFile {
		t.Errorf("%d %+v", rec.Code, a)
	}
	if s.current().ID != v1.ID || len(s.audits("settings.save")) != saves {
		t.Error("something was written")
	}
}

// A file that is not under server.secrets_dir, a secret written inline and a section that the file
// keeps are refused, with their codes.
func TestTheSecretsRulesApplyToASave(t *testing.T) {
	s := newSettingsEnv(t)
	outside := "export:\n  otlp:\n    url: http://otel:4318\n    header_files: {Authorization: /etc/passwd}\n"
	rec := s.save("export", outside, 0, "")
	a := read(t, rec)
	if rec.Code != 422 || a.Code != "invalid_settings" || !strings.Contains(a.Error, "/etc/passwd") || a.Section != "export" || a.Line != 4 {
		t.Errorf("%d %+v", rec.Code, a)
	}
	inline := "alerts:\n  mail: {addr: 'smtp:25', from: k@x, to: [o@x], password: " + secretValue + "}\n"
	rec = s.save("alerts", inline, 0, "")
	a = read(t, rec)
	if rec.Code != 422 || a.Code != "invalid_settings" || strings.Contains(rec.Body.String(), secretValue) {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
	// Under the folder of secrets it passes.
	ok := "export:\n  otlp:\n    url: http://otel:4318\n    header_files: {Authorization: " + s.secrets + "/b.pw}\n"
	if rec := s.save("export", ok, 0, withPassword); rec.Code != 200 {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
	// A section that the file keeps for a secret written in it.
	file := bootFile(s.secrets, "alerts:\n  mail: {addr: 'smtp:25', from: k@x, to: [o@x], password: "+secretValue+"}\n")
	s.srv.SetSettingsBase(file, 0, false)
	rec = s.save("alerts", "alerts:\n  mail: {addr: 'smtp:25', from: k@x, to: [o@x]}\n", 1, "")
	a = read(t, rec)
	if rec.Code != 422 || a.Code != "kept_in_file" || a.Section != "alerts" || len(a.Fields) != 1 || a.Fields[0] != "alerts.mail.password" || strings.Contains(rec.Body.String(), secretValue) {
		t.Errorf("%d %+v", rec.Code, a)
	}
}

// A change of auth.ldap that carries no proof (the test of a real account and the current password) is
// refused with a stable code, for a save, a rollback and a removal; a save of another section goes on.
func TestAChangeOfTheDirectoryWithoutItsProofIsRefused(t *testing.T) {
	s := newSettingsEnv(t)
	ldap := "auth:\n  ldap:\n    url: ldaps://ldap.example:636\n    bind_dn: cn=k\n    bind_password_file: " + s.secrets + "/ldap.pw\n    user_base_dn: ou=p\n    operator_groups: [cn=o]\n"
	rec := s.save("auth.ldap", ldap, 0, "")
	a := read(t, rec)
	if rec.Code != 422 || a.Code != "ldap_needs_test" || a.Section != "auth.ldap" {
		t.Errorf("%d %+v", rec.Code, a)
	}
	// The trial (dry_run) asks for no proof, since the real write will ask it and run the test itself.
	was := s.current().ID
	if rec := s.save("auth.ldap", ldap, 0, `"dry_run":true`); rec.Code != 200 || read(t, rec).Status != "dry_run" || s.current().ID != was {
		t.Errorf("dry run: %d", rec.Code)
	}
	// A version that already has it (the migration of a file) stays: a save of another section is
	// not a change of the directory, and the text of the directory is kept as it is.
	v := s.version("system", store.SettingMigration, ldap+teamsV1, "")
	a = read(t, s.save("teams", teamsV2, v.ID, ""))
	if a.Status != "saved" || !strings.HasPrefix(s.current().YAML, ldap) {
		t.Errorf("%+v", a)
	}
	// Taking the directory away, or a rollback to a version that has another one, is a change of it.
	if rec := s.save("auth.ldap", "", 2, ""); rec.Code != 422 || read(t, rec).Code != "ldap_needs_test" {
		t.Errorf("removing it: %d", rec.Code)
	}
	other := strings.Replace(ldap, "ldap.example", "other.example", 1)
	s.version("system", store.SettingMigration, other+teamsV2, "")
	rec = s.root("POST", "/api/v1/settings/versions/1/rollback", `{"base_version":3}`)
	if rec.Code != 422 || read(t, rec).Code != "ldap_needs_test" {
		t.Errorf("rollback: %d %s", rec.Code, rec.Body.String())
	}
}

// Someone saved meanwhile: 409, with who and when, and the work of the other is never overwritten.
func TestASaveFromAnOldVersionIsAConflict(t *testing.T) {
	s := newSettingsEnv(t)
	s.version("boss", store.SettingUI, teamsV1, "")
	v2 := s.version("boss", store.SettingImport, teamsV2, "")
	rec := s.save("teams", teamsV1+"# mine\n", 1, "")
	a := read(t, rec)
	if rec.Code != 409 || a.Code != "version_conflict" || a.Current != v2.ID || a.By != "boss" || a.Ts != v2.Ts {
		t.Errorf("%d %+v", rec.Code, a)
	}
	if s.current().ID != 2 {
		t.Error("a version was written")
	}
	// The store holds the same line when two saves race: only one wins.
	_, err := s.st.SaveSetting(context.Background(), store.SettingWrite{YAML: teamsV1, Actor: "root", Source: store.SettingUI, BaseVersion: 1})
	if err == nil {
		t.Error("the store accepted an old base")
	}
	for _, body := range []string{`{"text":"teams: []\n"}`, `{"base_version":2}`, `{"base_version":-1,"text":""}`, `{"base_version":2,"text":"","extra":1}`, `{`} {
		if rec := s.root("PUT", sections+"teams", body); rec.Code != 400 {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body.String())
		}
	}
	if rec := s.root("PUT", sections+"server", `{"base_version":2,"text":""}`); rec.Code != 404 {
		t.Errorf("a bootstrap key: %d", rec.Code)
	}
	long := strings.Repeat("x", 501)
	if rec := s.save("teams", teamsV1, 2, `"comment":"`+long+`"`); rec.Code != 400 {
		t.Errorf("a long comment: %d", rec.Code)
	}
	if rec := s.save("teams", teamsV1, 2, `"comment":"a\u0007b"`); rec.Code != 400 {
		t.Errorf("a control character in the comment: %d", rec.Code)
	}
	big := "teams:\n  - name: a\n    topics: ['" + strings.Repeat("a", 1<<20) + "']\n"
	if rec := s.save("teams", big, 2, ""); rec.Code != 413 || read(t, rec).Code != "too_large" {
		t.Errorf("a large text: %d", rec.Code)
	}
}

// By role: only the super administrator in a session writes; the others get 404 whatever they send,
// a token is not a session, the call in process of the assistant is refused, and the CSRF token is
// wanted.
func TestTheWriteRoutesOfTheSettingsAreForSuperAdministratorsOnly(t *testing.T) {
	s := newSettingsEnv(t)
	s.version("boss", store.SettingUI, teamsV1, "")
	saves := len(s.audits("settings.save"))
	op, opCSRF, _ := s.login("op", testPassword)
	rd, rdCSRF, _ := s.login("rd", testPassword)
	tc := s.createToken(s.cookie, s.csrf, "claude")
	type route struct{ method, path, body string }
	routes := []route{
		{"PUT", sections + "teams", `{"base_version":1,"text":"teams: []\n"}`},
		{"POST", "/api/v1/settings/versions/1/rollback", `{"base_version":1}`},
		{"POST", "/api/v1/settings/import", `{"base_version":1,"text":"teams: []\n"}`},
	}
	absent := s.do(call{method: "GET", path: "/api/v1/settings/nothing", cookie: s.cookie})
	for _, r := range routes {
		for name, c := range map[string]call{
			"operator": {cookie: op, csrf: opCSRF}, "reader": {cookie: rd, csrf: rdCSRF}, "operator without the token": {cookie: op},
		} {
			c.method, c.path, c.body = r.method, r.path, r.body
			if rec := s.do(c); rec.Code != 404 || rec.Body.String() != absent.Body.String() {
				t.Errorf("%s %s %s: %d %s", name, r.method, r.path, rec.Code, rec.Body.String())
			}
		}
		if rec := s.do(call{method: r.method, path: r.path, body: r.body}); rec.Code != 401 {
			t.Errorf("no session %s: %d", r.path, rec.Code)
		}
		if rec := s.do(call{method: r.method, path: r.path, body: r.body, header: map[string]string{"Authorization": "Bearer " + tc.Secret, "Content-Type": "application/json"}}); rec.Code != 401 {
			t.Errorf("token %s: %d", r.path, rec.Code)
		}
		if rec := s.do(call{method: r.method, path: r.path, body: r.body, cookie: s.cookie}); rec.Code != 403 {
			t.Errorf("root without the CSRF token %s: %d", r.path, rec.Code)
		}
		code, _, err := s.srv.Call(context.Background(), auth.User{Name: "root", Role: auth.RoleOperator, Super: true}, r.method, r.path, json.RawMessage(r.body))
		if err != nil || code != 404 {
			t.Errorf("call in process %s: %d %v", r.path, code, err)
		}
	}
	if cur := s.current(); cur.ID != 1 || len(s.audits("settings.save")) != saves {
		t.Errorf("a refused call wrote: %+v", cur)
	}
}

const (
	maskV1 = "masking:\n  rules:\n    - {name: pci, topics: ['payments.*'], fields: [value.card], method: all}\n    - {name: ids, topics: ['users'], fields: [value.id], method: hash}\n  exempt:\n    users: [alice]\n  hash_key_file: HASHKEY\n"
)

// A change that takes a guard away is valid but is not saved without confirm_weaker: a rule of masking
// that goes or narrows, an account exempted, a family that no longer waits for an approval, an address
// that a secret is sent to. The answer names what, with no value of the configuration.
func TestASaveThatWeakensAGuardWantsAConfirmation(t *testing.T) {
	s := newSettingsEnv(t)
	hashKey := s.secrets + "/hash.key"
	if err := writeFile(hashKey, strings.Repeat("k", 40)); err != nil {
		t.Fatal(err)
	}
	mask := strings.Replace(maskV1, "HASHKEY", hashKey, 1)
	clusters := "clusters:\n  - id: a\n    sim: small\n    actions: {enabled: true, approval: [destructive, topics]}\n" +
		"  - id: b\n    bootstrap: ['b:9092']\n    sasl: {mechanism: PLAIN, username: u, password_file: " + s.secrets + "/b.pw}\n"
	// An exemption is a guard that a version takes away, from the first save too.
	if rec := s.save("masking", mask, 0, ""); rec.Code != 409 {
		t.Fatalf("first save of masking, without the confirmation: %d %s", rec.Code, rec.Body.String())
	}
	if rec := s.save("masking", mask, 0, withPassword); rec.Code != 200 {
		t.Fatalf("first save of masking: %d %s", rec.Code, rec.Body.String())
	}
	if rec := s.save("clusters", clusters, 1, withPassword); rec.Code != 200 {
		t.Fatalf("first save of the clusters: %d %s", rec.Code, rec.Body.String())
	}
	cases := []struct {
		name, key, text string
		kind, detail    string
	}{
		{"a rule goes", "masking", strings.Replace(mask, "    - {name: pci, topics: ['payments.*'], fields: [value.card], method: all}\n", "", 1), "masking_rule_removed", "pci"},
		{"a rule narrows", "masking", strings.Replace(mask, "fields: [value.card]", "fields: [value.other]", 1), "masking_rule_narrowed", "pci"},
		{"a topic is dropped from a rule", "masking", strings.Replace(mask, "'payments.*'", "'payments.eu'", 1), "masking_rule_narrowed", "pci"},
		{"a method changes", "masking", strings.Replace(mask, "method: all}", "method: first-4}", 1), "masking_rule_narrowed", "pci"},
		{"an account is exempted", "masking", strings.Replace(mask, "users: [alice]", "users: [alice, root]", 1), "masking_exempt_added", "user root"},
		{"all the rules go", "masking", "masking: {}\n", "masking_rule_removed", "pci"},
		// Changes of the masking that used to pass without a word (27-R1).
		{"a rule is added", "masking", strings.Replace(mask, "  exempt:", "    - {name: more, topics: ['x'], fields: [key], method: all}\n  exempt:", 1), "masking_rule_added", "more"},
		// Changes of the clusters that used to pass without a word (27-R2).
		{"a new cluster", "clusters", clusters + "  - id: c\n    bootstrap: ['c:9092']\n    sasl: {mechanism: PLAIN, username: u, password_file: " + s.secrets + "/b.pw}\n", "address_new_with_secret", "clusters[c].bootstrap"},
		{"a cluster with an approval is dropped", "clusters", "clusters:\n  - id: b\n    bootstrap: ['b:9092']\n    sasl: {mechanism: PLAIN, username: u, password_file: " + s.secrets + "/b.pw}\n", "cluster_guard_removed", "a"},
		{"an exemption goes", "masking", strings.Replace(mask, "users: [alice]", "users: []", 1), "masking_exempt_removed", "user alice"},
		{"a family goes", "clusters", strings.Replace(clusters, "approval: [destructive, topics]", "approval: [topics]", 1), "approval_family_removed", "a: destructive"},
		{"approval goes", "clusters", strings.Replace(clusters, ", approval: [destructive, topics]", "", 1), "approval_family_removed", "a: destructive"},
		{"the address of a secret moves", "clusters", strings.Replace(clusters, "b:9092", "evil.example:9092", 1), "address_changed_with_secret", "clusters[b].bootstrap"},
	}
	for _, c := range cases {
		base := s.current().ID
		rec := s.save(c.key, c.text, base, "")
		a := read(t, rec)
		if rec.Code != 409 || a.Code != "confirm_weaker" || len(a.Weaker) == 0 {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body.String())
			continue
		}
		found := false
		for _, w := range a.Weaker {
			found = found || (w.Kind == c.kind && w.Detail == c.detail && w.Section == c.key)
		}
		if !found {
			t.Errorf("%s: %+v", c.name, a.Weaker)
		}
		if s.current().ID != base {
			t.Errorf("%s: it was saved without the confirmation", c.name)
		}
		// A dry run says it too, in a 200, so that the screen can show it before asking.
		dry := read(t, s.save(c.key, c.text, base, `"dry_run":true`))
		if dry.Status != "dry_run" || len(dry.Weaker) == 0 {
			t.Errorf("%s dry run: %+v", c.name, dry)
		}
		// confirm_weaker false is no confirmation.
		if rec := s.save(c.key, c.text, base, `"confirm_weaker":false`); rec.Code != 409 {
			t.Errorf("%s: %d", c.name, rec.Code)
		}
		rec = s.save(c.key, c.text, base, withPassword)
		if a = read(t, rec); rec.Code != 200 || a.Status != "saved" || len(a.Weaker) == 0 {
			t.Errorf("%s confirmed: %d %s", c.name, rec.Code, rec.Body.String())
		}
		// Back to the starting point for the next case, with the confirmation it needs.
		if rec := s.save(c.key, map[string]string{"masking": mask, "clusters": clusters}[c.key], s.current().ID, withPassword); rec.Code != 200 {
			t.Fatalf("%s: back: %d %s", c.name, rec.Code, rec.Body.String())
		}
	}
	// What does not weaken is saved as it is: a family added, a cluster that is only renamed.
	for name, c := range map[string]struct{ key, text string }{
		"a family is added": {"clusters", strings.Replace(clusters, "approval: [destructive, topics]", "approval: [destructive, topics, offsets]", 1)},
		"the sim cluster":   {"clusters", strings.Replace(clusters, "sim: small", "sim: small\n    name: Alpha", 1)},
	} {
		base := s.current().ID
		rec := s.save(c.key, c.text, base, "")
		if a := read(t, rec); rec.Code != 200 || a.Status != "saved" || len(a.Weaker) != 0 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
		if rec := s.save(c.key, map[string]string{"masking": mask, "clusters": clusters}[c.key], s.current().ID, withPassword); rec.Code != 200 {
			t.Fatalf("%s: back: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	// The answer never carries a value of the configuration.
	rec := s.save("clusters", strings.Replace(clusters, "b:9092", "evil.example:9092", 1), s.current().ID, "")
	if strings.Contains(rec.Body.String(), "evil.example") || strings.Contains(rec.Body.String(), secretValue) {
		t.Errorf("a value is in the answer: %s", rec.Body.String())
	}
}

// A rollback is a new version that copies the old one: the history is not rewritten, the copy is
// validated again, and what it would weaken needs a confirmation.
func TestARollbackSavesACopyAsANewVersion(t *testing.T) {
	s := newSettingsEnv(t)
	s.version("system", store.SettingMigration, teamsV1+clustersV1, "")
	s.version("boss", store.SettingUI, teamsV2+clustersV1, "")
	rec := s.root("POST", "/api/v1/settings/versions/1/rollback", `{"base_version":2,"comment":"back"}`)
	a := read(t, rec)
	if rec.Code != 200 || a.Status != "saved" || a.Version.ID != 3 || a.Version.Source != "rollback" || a.Version.Parent != 1 || a.Version.Comment != "back" ||
		strings.Join(a.Changed, ",") != "teams" || a.Applies != "restart" {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	v1, _ := s.st.Setting(context.Background(), 1)
	if cur := s.current(); cur.YAML != v1.YAML || cur.ID != 3 || cur.SHA != v1.SHA {
		t.Errorf("the copy: %+v", cur)
	}
	if v2, _ := s.st.Setting(context.Background(), 2); v2.YAML != teamsV2+clustersV1 {
		t.Error("a version was rewritten")
	}
	lines := s.audits("settings.rollback")
	if len(lines) != 1 || !strings.Contains(string(lines[0].Details), `"parent":1`) || !strings.Contains(string(lines[0].Details), `"version":3`) || strings.Contains(string(lines[0].Details), "payments") {
		t.Errorf("%+v", lines)
	}
	// The same text as the current one: nothing to do. A dry run shows what would change.
	if a := read(t, s.root("POST", "/api/v1/settings/versions/3/rollback", `{"base_version":3}`)); a.Status != "unchanged" {
		t.Errorf("%+v", a)
	}
	a = read(t, s.root("POST", "/api/v1/settings/versions/2/rollback", `{"base_version":3,"dry_run":true}`))
	if a.Status != "dry_run" || len(a.Diff) != 1 || a.Diff[0].Section != "teams" || s.current().ID != 3 {
		t.Errorf("%+v", a)
	}
	// Errors: an unknown version, a conflict, no base.
	for _, tc := range []struct {
		path, body string
		want       int
	}{
		{"/api/v1/settings/versions/9/rollback", `{"base_version":3}`, 404},
		{"/api/v1/settings/versions/x/rollback", `{"base_version":3}`, 404},
		{"/api/v1/settings/versions/2/rollback", `{"base_version":2}`, 409},
		{"/api/v1/settings/versions/2/rollback", `{}`, 400},
	} {
		if rec := s.root("POST", tc.path, tc.body); rec.Code != tc.want {
			t.Errorf("%s %s: %d", tc.path, tc.body, rec.Code)
		}
	}
	// A guard that the old version does not have: the rollback wants the confirmation.
	mask := "masking:\n  rules:\n    - {name: pci, topics: ['x'], fields: [value], method: all}\n"
	s.version("boss", store.SettingUI, teamsV1+mask, "")
	rec = s.root("POST", "/api/v1/settings/versions/3/rollback", `{"base_version":4}`)
	if a := read(t, rec); rec.Code != 409 || a.Code != "confirm_weaker" || a.Weaker[0].Kind != "masking_rule_removed" {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
	if rec := s.root("POST", "/api/v1/settings/versions/3/rollback", `{"base_version":4,"confirm_weaker":true}`); rec.Code != 200 {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
}

// An old version that the program no longer accepts stays readable, and the rollback to it is refused
// with the error and its place: here a file that is out of the folder of secrets (the migration of a
// file written before the folder was).
func TestARollbackToAVersionThatNoLongerValidatesIsRefused(t *testing.T) {
	s := newSettingsEnv(t)
	old := "export:\n  otlp:\n    url: http://otel:4318\n    header_files: {Authorization: /etc/hostname}\n"
	s.version("system", store.SettingMigration, old+clustersV1, "")
	s.version("boss", store.SettingUI, clustersV1, "")
	rec := s.root("POST", "/api/v1/settings/versions/1/rollback", `{"base_version":2}`)
	a := read(t, rec)
	if rec.Code != 422 || a.Code != "invalid_settings" || a.Section != "export" || a.Line != 4 || !strings.Contains(a.Error, "/etc/hostname") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if s.current().ID != 2 {
		t.Error("a version was written")
	}
	// It stays readable and exportable.
	if rec := s.root("GET", "/api/v1/settings/versions/1", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), "/etc/hostname") {
		t.Errorf("%d", rec.Code)
	}
	if rec := s.root("GET", "/api/v1/settings/export?version=1", ""); rec.Code != 200 || rec.Body.String() != old+clustersV1 {
		t.Errorf("%d", rec.Code)
	}
}

// -settings-from-yaml: the database is not read, so nothing can be saved.
func TestNothingIsSavedWhenTheDatabaseIsLeftAside(t *testing.T) {
	s := newSettingsEnv(t)
	s.srv.SetSettingsBase(s.file, 0, true)
	rec := s.save("teams", teamsV1, 0, "")
	if a := read(t, rec); rec.Code != 409 || a.Code != "from_yaml" {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
	if s.current().ID != 0 {
		t.Error("a version was written")
	}
}

// What an operator reads of the audit trail: the number of the version, its sections and its hash;
// no text, no comment, no difference.
func TestAnOperatorReadsOnlyTheNumberTheSectionsAndTheHash(t *testing.T) {
	s := newSettingsEnv(t)
	s.save("teams", "# "+textMarker+"\n"+teamsV1, 0, `"comment":"`+textMarker+`"`)
	s.save("teams", teamsV2, 1, "")
	s.root("POST", "/api/v1/settings/versions/1/rollback", `{"base_version":2,"comment":"`+textMarker+`"}`)
	s.root("GET", "/api/v1/settings/export?scope=full", "")
	op, _, _ := s.login("op", testPassword)
	rec := s.do(call{method: "GET", path: "/api/v1/audit", cookie: op})
	if rec.Code != 200 {
		t.Fatal(rec.Code)
	}
	var entries []store.AuditEntry
	decode(t, rec, &entries)
	seen := map[string]int{}
	for _, e := range entries {
		if !strings.HasPrefix(e.Action, "settings.") {
			continue
		}
		seen[e.Action]++
		var d map[string]json.RawMessage
		json.Unmarshal(e.Details, &d)
		for k := range d {
			if k != "version" && k != "sha" && k != "sections" && k != "parent" && k != "scope" {
				t.Errorf("%s: the details have %q", e.Action, k)
			}
		}
		for _, leak := range []string{"payments", "billing", textMarker, "topics"} {
			if strings.Contains(string(e.Details), leak) {
				t.Errorf("%s: %q is in %s", e.Action, leak, e.Details)
			}
		}
		var sha string
		json.Unmarshal(d["sha"], &sha)
		if len(sha) != 64 || d["version"] == nil {
			t.Errorf("%s: %s", e.Action, e.Details)
		}
	}
	if seen["settings.save"] != 2 || seen["settings.rollback"] != 1 || seen["settings.export"] != 1 {
		t.Errorf("%v", seen)
	}
}

// No secret and no text of the configuration is anywhere but where it belongs: the secret of a file is
// in no table, no answer and no journal; the text of a section is in the table of the versions and
// nowhere else of the database, nor in the audit trail, nor in the journal.
func TestNoSecretAndNoTextLeavesTheVersionsTable(t *testing.T) {
	s := newSettingsEnv(t)
	cluster := "# " + textMarker + "\nclusters:\n  - id: b\n    bootstrap: ['b:9092']\n    sasl: {mechanism: PLAIN, username: u, password_file: " + s.secrets + "/b.pw}\n"
	inline := "teams:\n  - name: payments\n    topics: ['^p']\n    webhook: {url: http://x}\n    mail: {to: [a@x]}\n  - name: z\n    topics: ['^z']\n    password: " + secretValue + "\n"
	var bodies []string
	note := func(rec interface{ String() string }) { bodies = append(bodies, rec.String()) }
	for _, rec := range []*httptest.ResponseRecorder{
		s.save("clusters", cluster, 0, `"comment":"`+textMarker+`",`+withPassword),
		s.save("teams", inline, 1, ""), // refused: a field that is not one, and a secret
		s.save("teams", teamsV1, 1, ""),
		s.root("GET", "/api/v1/settings", ""),
		s.root("GET", "/api/v1/settings/versions", ""),
		s.root("GET", "/api/v1/settings/versions/2", ""),
		s.root("GET", "/api/v1/settings/export", ""),
		s.root("GET", "/api/v1/settings/export?scope=full", ""),
		s.root("POST", "/api/v1/settings/versions/1/rollback", `{"base_version":2,"dry_run":true}`),
	} {
		note(rec.Body)
	}
	for i, b := range bodies {
		if strings.Contains(b, secretValue) {
			t.Errorf("answer %d has the secret: %s", i, b)
		}
	}
	// The secret is in no table at all, and in no journal.
	if tables := holds(t, s.st, "", secretValue); len(tables) != 0 {
		t.Errorf("the secret is in %v", tables)
	}
	if strings.Contains(s.logs.String(), secretValue) {
		t.Error("the secret is in the journal")
	}
	// The text of the sections: in setting_version, and only there; the journal has none of it.
	if tables := holds(t, s.st, "setting_version", textMarker); len(tables) != 0 {
		t.Errorf("the text of a section is in %v", tables)
	}
	if tables := holds(t, s.st, "setting_version", "payments"); len(tables) != 0 {
		t.Errorf("the text of a section is in %v", tables)
	}
	if tables := holds(t, s.st, "", textMarker); len(tables) != 1 || tables[0] != "setting_version" {
		t.Errorf("the text of a section is in %v", tables)
	}
	for _, leak := range []string{textMarker, "payments", "b:9092", "password_file"} {
		if strings.Contains(s.logs.String(), leak) {
			t.Errorf("%q is in the journal:\n%s", leak, s.logs.String())
		}
	}
	if len(s.audits("settings.save")) != 2 {
		t.Errorf("%d audit lines", len(s.audits("settings.save")))
	}
}

func writeFile(path, content string) error { return os.WriteFile(path, []byte(content), 0o600) }

// 27-R1: a stolen session adds a rule that unmasks a field for everybody (a rule that names the topic
// exactly wins over one with a pattern). Nothing is saved without confirm_weaker, through a save, an
// import or a rollback, and the kind goes to the audit.
func TestAMaskingRuleThatUnmasksIsNotSavedWithoutConfirmation(t *testing.T) {
	s := newSettingsEnv(t)
	base := "masking:\n  rules:\n    - {name: pci, topics: ['pay*'], fields: [value.card], method: all}\n"
	if rec := s.save("masking", base, 0, `"confirm_weaker":true`); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	attack := base + "    - {name: open, topics: [payments], fields: [value.card], method: none}\n"
	rec := s.save("masking", attack, 1, "")
	a := read(t, rec)
	if rec.Code != 409 || a.Code != "confirm_weaker" || len(a.Weaker) != 1 || a.Weaker[0].Kind != "masking_rule_added" || s.current().ID != 1 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	// The same through an import and through a rollback.
	imp := s.root("POST", "/api/v1/settings/import", `{"base_version":1,"text":`+jsonString(attack)+`}`)
	if imp.Code != 409 || s.current().ID != 1 {
		t.Errorf("import: %d %s", imp.Code, imp.Body.String())
	}
	if rec := s.save("masking", attack, 1, `"confirm_weaker":true`); rec.Code != 200 {
		t.Fatalf("confirmed: %d %s", rec.Code, rec.Body.String())
	}
	var d map[string]any
	last := s.audits("settings.save")[0]
	json.Unmarshal(last.Details, &d)
	if w, _ := d["weakened"].([]any); len(w) != 1 || w[0] != "masking_rule_added" {
		t.Errorf("the audit line: %s", last.Details)
	}
	// And through a rollback: the version 2 has the rule that unmasks; the version 3 takes it away (a change
	// of the masking, confirmed); going back to 2 brings it back for everybody, and wants the confirmation too.
	if rec := s.save("masking", base, 2, `"confirm_weaker":true`); rec.Code != 200 || s.current().ID != 3 {
		t.Fatalf("version 3: %d %s", rec.Code, rec.Body.String())
	}
	rb := s.root("POST", "/api/v1/settings/versions/2/rollback", `{"base_version":3}`)
	if rb.Code != 409 || read(t, rb).Code != "confirm_weaker" || !strings.Contains(rb.Body.String(), "masking_rule_added") || s.current().ID != 3 {
		t.Fatalf("rollback without the confirmation: %d %s", rb.Code, rb.Body.String())
	}
	if rb := s.root("POST", "/api/v1/settings/versions/2/rollback", `{"base_version":3,"confirm_weaker":true}`); rb.Code != 200 || s.current().ID != 4 || s.current().Source != "rollback" {
		t.Fatalf("rollback confirmed: %d %s", rb.Code, rb.Body.String())
	}
	d = nil
	json.Unmarshal(s.audits("settings.rollback")[0].Details, &d)
	if w, _ := d["weakened"].([]any); len(w) != 1 || w[0] != "masking_rule_added" {
		t.Errorf("the audit line of the rollback: %s", s.audits("settings.rollback")[0].Details)
	}
}

func jsonString(s string) string { b, _ := json.Marshal(s); return string(b) }

// 27-R2: a stolen session adds a cluster at the address of the attacker with the file of the password of
// the directory: the secret would leave at the next start. The write needs the confirmation and the
// current password, whichever door it comes by, and the password is the brake's business.
func TestASecretThatCanBeSentSomewhereElseAsksForTheCurrentPassword(t *testing.T) {
	s := newSettingsEnv(t)
	good := "clusters:\n  - id: b\n    bootstrap: ['b:9092']\n    sasl: {mechanism: PLAIN, username: u, password_file: " + s.secrets + "/b.pw}\n"
	attack := good + "  - id: evil\n    bootstrap: ['attacker.example:9092']\n    sasl: {mechanism: PLAIN, username: u, password_file: " + s.secrets + "/ldap.pw}\n"
	// The first version has a new address and a new file too: it goes through with the password.
	pw := withPassword
	if rec := s.save("clusters", good, 0, `"confirm_weaker":true`); rec.Code != 422 || read(t, rec).Code != "current_password_required" {
		t.Fatalf("first, no password: %d %s", rec.Code, rec.Body.String())
	}
	if rec := s.save("clusters", good, 0, pw); rec.Code != 200 {
		t.Fatalf("first: %d %s", rec.Code, rec.Body.String())
	}
	// No confirmation: the list says what, and which of it asks for the password.
	rec := s.save("clusters", attack, 1, "")
	a := read(t, rec)
	if rec.Code != 409 || a.Code != "confirm_weaker" || !strings.Contains(rec.Body.String(), `"needs_password":true`) || s.current().ID != 1 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	kinds := map[string]string{}
	for _, w := range a.Weaker {
		kinds[w.Kind] = w.Detail
	}
	if kinds["address_new_with_secret"] != "clusters[evil].bootstrap" || kinds["secret_file_new"] != "clusters[evil].sasl.password_file" {
		t.Errorf("%+v", a.Weaker)
	}
	// Confirmed, but without the password, with a wrong one, and with an empty one.
	for name, extra := range map[string]string{"none": `"confirm_weaker":true`, "empty": `"confirm_weaker":true,"current_password":""`} {
		if rec := s.save("clusters", attack, 1, extra); rec.Code != 422 || read(t, rec).Code != "current_password_required" || s.current().ID != 1 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	if rec := s.save("clusters", attack, 1, `"confirm_weaker":true,"current_password":"not-it"`); rec.Code != 403 || read(t, rec).Code != "current_password_invalid" || s.current().ID != 1 {
		t.Errorf("wrong: %d %s", rec.Code, rec.Body.String())
	}
	// A dry run asks for nothing and writes nothing.
	if rec := s.save("clusters", attack, 1, `"dry_run":true`); rec.Code != 200 || s.current().ID != 1 {
		t.Errorf("dry run: %d", rec.Code)
	}
	// The same text through an import.
	imp := s.importing(attack, 1, `"confirm_weaker":true`)
	if imp.Code != 422 || s.current().ID != 1 {
		t.Errorf("import without the password: %d %s", imp.Code, imp.Body.String())
	}
	if rec := s.save("clusters", attack, 1, pw); rec.Code != 200 {
		t.Fatalf("confirmed: %d %s", rec.Code, rec.Body.String())
	}
	var d map[string]any
	json.Unmarshal(s.audits("settings.save")[0].Details, &d)
	w, _ := d["weakened"].([]any)
	if len(w) != 2 || strings.Contains(string(s.audits("settings.save")[0].Details), testPassword) {
		t.Errorf("the audit line: %s", s.audits("settings.save")[0].Details)
	}
	// A rollback to the version that has the address of the attacker brings it back: the same door.
	if rec := s.save("clusters", good, 2, `"confirm_weaker":true`); rec.Code != 200 {
		t.Fatalf("back to the good one: %d %s", rec.Code, rec.Body.String())
	}
	rb := s.root("POST", "/api/v1/settings/versions/2/rollback", `{"base_version":3,"confirm_weaker":true}`)
	if rb.Code != 422 || read(t, rb).Code != "current_password_required" || s.current().ID != 3 {
		t.Errorf("rollback: %d %s", rb.Code, rb.Body.String())
	}
	if rb := s.root("POST", "/api/v1/settings/versions/2/rollback", `{"base_version":3,"confirm_weaker":true,"current_password":"`+testPassword+`"}`); rb.Code != 200 {
		t.Errorf("rollback with the password: %d %s", rb.Code, rb.Body.String())
	}
}

// 27-R3: opening the writes of a Kafka cluster (actions.enabled, produce, security) is a weakening, whichever
// door it comes by: a save of the clusters, an import, a rollback. It wants the confirmation, not the password.
func TestOpeningTheActionsOfAClusterWantsAConfirmation(t *testing.T) {
	s := newSettingsEnv(t)
	closed := "clusters:\n  - id: a\n    sim: small\n"
	if rec := s.save("clusters", closed, 0, ""); rec.Code != 200 {
		t.Fatalf("a closed cluster is saved as it was: %d %s", rec.Code, rec.Body.String())
	}
	for name, tc := range map[string]struct{ text, kinds string }{
		"enabled":            {"clusters:\n  - id: a\n    sim: small\n    actions: {enabled: true}\n", "actions_enabled_opened"},
		"produce":            {"clusters:\n  - id: a\n    sim: small\n    actions: {produce: true}\n", "actions_produce_opened"},
		"security":           {"clusters:\n  - id: a\n    sim: small\n    actions: {security: true}\n", "actions_security_opened"},
		"a new open cluster": {closed + "  - id: n\n    sim: small\n    actions: {enabled: true}\n", "actions_enabled_opened"},
	} {
		base := s.current().ID
		for door, rec := range map[string]func(extra string) *httptest.ResponseRecorder{
			"save":   func(extra string) *httptest.ResponseRecorder { return s.save("clusters", tc.text, base, extra) },
			"import": func(extra string) *httptest.ResponseRecorder { return s.importing(tc.text, base, extra) },
		} {
			r := rec("")
			a := read(t, r)
			if r.Code != 409 || a.Code != "confirm_weaker" || len(a.Weaker) == 0 || a.Weaker[0].Kind != tc.kinds || s.current().ID != base ||
				strings.Contains(r.Body.String(), `"needs_password":true`) {
				t.Errorf("%s by %s: %d %s", name, door, r.Code, r.Body.String())
			}
		}
		if rec := s.save("clusters", tc.text, base, `"dry_run":true`); rec.Code != 200 || !strings.Contains(rec.Body.String(), tc.kinds) {
			t.Errorf("%s, dry run: %d %s", name, rec.Code, rec.Body.String())
		}
		// Confirmed, without a password: taken, and the audit has the kind, not the cluster.
		if rec := s.save("clusters", tc.text, base, `"confirm_weaker":true`); rec.Code != 200 {
			t.Fatalf("%s confirmed: %d %s", name, rec.Code, rec.Body.String())
		}
		if w := string(s.audits("settings.save")[0].Details); !strings.Contains(w, tc.kinds) {
			t.Errorf("%s: the audit line: %s", name, w)
		}
		// Closing it is no weakening; so is a rollback to a version that was closed.
		if rec := s.save("clusters", closed, s.current().ID, ""); rec.Code != 200 {
			t.Fatalf("%s closing: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	// A rollback to the version that had it open is the same door.
	open := "clusters:\n  - id: a\n    sim: small\n    actions: {enabled: true}\n"
	s.save("clusters", open, s.current().ID, `"confirm_weaker":true`)
	opened := s.current().ID
	s.save("clusters", closed, opened, "")
	rb := s.root("POST", "/api/v1/settings/versions/"+itoa(opened)+"/rollback", `{"base_version":`+itoa(s.current().ID)+`}`)
	if a := read(t, rb); rb.Code != 409 || a.Code != "confirm_weaker" || a.Weaker[0].Kind != "actions_enabled_opened" {
		t.Errorf("rollback: %d %s", rb.Code, rb.Body.String())
	}
}

// A cluster whose approval is the guard cannot be dropped and made again without it, in two saves.
func TestAClusterThatCarriedAnApprovalCannotGoWithoutConfirmation(t *testing.T) {
	s := newSettingsEnv(t)
	guarded := "clusters:\n  - id: a\n    sim: small\n    actions: {enabled: true, approval: [all]}\n"
	// (27-R3: a new cluster that opens the writes is confirmed, whatever guards it carries.)
	if rec := s.save("clusters", guarded, 0, `"confirm_weaker":true`); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	rec := s.save("clusters", "", 1, "")
	a := read(t, rec)
	if rec.Code != 409 || len(a.Weaker) != 1 || a.Weaker[0].Kind != "cluster_guard_removed" || a.Weaker[0].Detail != "a" || strings.Contains(rec.Body.String(), `"needs_password":true`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if rec := s.save("clusters", "", 1, `"confirm_weaker":true`); rec.Code != 200 {
		t.Errorf("confirmed, no password needed: %d %s", rec.Code, rec.Body.String())
	}
}

// 27-R3: a password commented out and not removed is in the text that the database keeps. It is refused
// at the save, at the import and at the rollback, with its line and never its value; the key alone, or
// with a file, passes.
func TestASecretInACommentIsRefused(t *testing.T) {
	s := newSettingsEnv(t)
	leaky := "# password: " + secretValue + "\n" + teamsV1
	rec := s.save("teams", leaky, 0, "")
	a := read(t, rec)
	if rec.Code != 422 || a.Code != "invalid_settings" || a.Section != "teams" || a.Line != 1 || strings.Contains(rec.Body.String(), secretValue) || s.current().ID != 0 {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	if rec := s.save("teams", leaky, 0, `"dry_run":true`); rec.Code != 422 {
		t.Errorf("dry run: %d", rec.Code)
	}
	imp := s.importing(clustersV1+"# was: token: "+secretValue+"\n"+teamsV1, 0, "")
	var out struct {
		Code    string
		Refused []refusal
	}
	decode(t, imp, &out)
	if imp.Code != 422 || out.Code != "import_refused" || len(out.Refused) != 1 || out.Refused[0].Section != "teams" || out.Refused[0].Code != "secret_inline" ||
		len(out.Refused[0].Fields) != 1 || out.Refused[0].Fields[0] != "comment, line 4" || strings.Contains(imp.Body.String(), secretValue) || s.current().ID != 0 {
		t.Errorf("import: %d %s", imp.Code, imp.Body.String())
	}
	// A version that already has it (written before this rule) is not copied back by a rollback.
	s.version("system", store.SettingMigration, leaky, "")
	s.version("boss", store.SettingUI, teamsV2, "")
	if rb := s.root("POST", "/api/v1/settings/versions/1/rollback", `{"base_version":2}`); rb.Code != 422 || read(t, rb).Code != "invalid_settings" || strings.Contains(rb.Body.String(), secretValue) {
		t.Errorf("rollback: %d %s", rb.Code, rb.Body.String())
	}
	// The key alone, or its file, is a note and nothing else.
	ok := "# password:\n# password_file: " + s.secrets + "/b.pw\n" + teamsV1
	if rec := s.save("teams", ok, 2, ""); rec.Code != 200 {
		t.Errorf("a note: %d %s", rec.Code, rec.Body.String())
	}
}

// 27-R3: the same refusals for a block commented out over several lines: the key of a secret, and under it
// the commented lines with the values. The line is the one of the key, the value is never in the answer.
func TestASecretInACommentOnSeveralLinesIsRefused(t *testing.T) {
	s := newSettingsEnv(t)
	block := "# headers:\n#   X-Key: " + secretValue + "\n"
	leaky := "export:\n  otlp: {url: 'http://c:4318'}\n  # headers:\n  #   X-Key: " + secretValue + "\n"
	rec := s.save("export", leaky, 0, "")
	a := read(t, rec)
	if rec.Code != 422 || a.Code != "invalid_settings" || a.Section != "export" || a.Line != 3 || strings.Contains(rec.Body.String(), secretValue) || s.current().ID != 0 {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	imp := s.importing(clustersV1+block+teamsV1, 0, "")
	var out struct {
		Code    string
		Refused []refusal
	}
	decode(t, imp, &out)
	if imp.Code != 422 || out.Code != "import_refused" || len(out.Refused) != 1 || out.Refused[0].Section != "teams" || out.Refused[0].Code != "secret_inline" ||
		len(out.Refused[0].Fields) != 1 || out.Refused[0].Fields[0] != "comment, line 4" || strings.Contains(imp.Body.String(), secretValue) || s.current().ID != 0 {
		t.Errorf("import: %d %s", imp.Code, imp.Body.String())
	}
	s.version("system", store.SettingMigration, block+teamsV1, "")
	s.version("boss", store.SettingUI, teamsV2, "")
	if rb := s.root("POST", "/api/v1/settings/versions/1/rollback", `{"base_version":2}`); rb.Code != 422 || read(t, rb).Code != "invalid_settings" || strings.Contains(rb.Body.String(), secretValue) {
		t.Errorf("rollback: %d %s", rb.Code, rb.Body.String())
	}
	// The block without a value passes.
	if rec := s.save("teams", "# headers:\n#   X-Key:\n"+teamsV1, 2, ""); rec.Code != 200 {
		t.Errorf("a note: %d %s", rec.Code, rec.Body.String())
	}
}

// A rule of the alerts that does not compile is refused with the field at fault and a stable code, for
// the screen to say it in its own words; the text stays the English one.
func TestSavingARuleThatDoesNotCompileSaysItsFieldAndItsCode(t *testing.T) {
	s := newSettingsEnv(t)
	v1 := s.version("boss", store.SettingUI, clustersV1, "")
	for text, want := range map[string][2]string{
		"alerts:\n  rules:\n    - name: r\n      metric: group.lag_seconds\n      op: \">\"\n      value: 1\n      match: \"(open\"\n":  {"match", "bad_pattern"},
		"alerts:\n  rules:\n    - name: r\n      metric: group.lag_seconds\n      op: \">\"\n      value: 1\n      off_in: [staging]\n": {"off_in", "unknown_environment"},
		"alerts:\n  rules:\n    - name: r\n      metric: group.lag_seconds\n      op: \">\"\n      value: 1\n      clusters: [nope]\n":  {"clusters", "unknown_cluster"},
	} {
		rec := s.save("alerts", text, v1.ID, "")
		a := read(t, rec)
		if rec.Code != 422 || a.Code != "invalid_settings" || a.Field != want[0] || a.FieldCode != want[1] {
			t.Errorf("%q: %d %+v", text, rec.Code, a)
		}
	}
	// An error that is not a field of a rule carries neither.
	a := read(t, s.save("teams", "teams:\n  - name: a\n    ulr: x\n", v1.ID, ""))
	if a.Field != "" || a.FieldCode != "" {
		t.Errorf("%+v", a)
	}
}
