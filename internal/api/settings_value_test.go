package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// F1: a section is also read and written as a JSON value (the forms of the screen), and the screen shows
// what the file says (/settings/bootstrap) and which files the secrets folder offers (/settings/secrets).
// A value is applied on the text of the section in force, then goes the way a text goes.

const (
	valueClusters = "clusters:\n  - id: a\n    name: Alpha\n    sim: small\n    client_id: koncierge-a\n  - id: b\n    sim: small\n"
	valueTeams    = "teams:\n  - name: payments\n    topics: ['^payments\\.']\n"
)

type sectionAnswer struct {
	Value       json.RawMessage `json:"value"`
	Text        string          `json:"text"`
	BaseVersion int64           `json:"base_version"`
}

func (s *settingsEnv) sectionOf(key string) sectionAnswer {
	s.t.Helper()
	rec := s.root("GET", sections+key, "")
	if rec.Code != 200 {
		s.t.Fatalf("GET %s: %d %s", key, rec.Code, rec.Body.String())
	}
	var a sectionAnswer
	decode(s.t, rec, &a)
	return a
}

// putValue saves a value on a section; extra is more of the body (dry_run, confirm_weaker...).
func (s *settingsEnv) putValue(key, value string, base int64, extra string) *httptest.ResponseRecorder {
	body := fmt.Sprintf(`{"base_version":%d,"value":%s`, base, value)
	if extra != "" {
		body += "," + extra
	}
	return s.root("PUT", sections+key, body+"}")
}

func (s *settingsEnv) versions() int {
	rec := s.root("GET", "/api/v1/settings/versions", "")
	var v struct{ Versions []versionView }
	decode(s.t, rec, &v)
	return len(v.Versions)
}

// What the GET gives, the PUT takes back: no version is written, whatever the comments or the layout of the
// text, as a text that is the one in force writes none.
func TestTheValueThatWasReadIsSavedAsNoChange(t *testing.T) {
	s := newSettingsEnv(t)
	commented := "# who owns what\n" + valueTeams + "# end\n"
	s.version("boss", store.SettingUI, commented+valueClusters, "")
	audited := len(s.audits("settings.save"))
	for _, key := range []string{"teams", "clusters", "export"} {
		got := s.sectionOf(key)
		before := s.versions()
		rec := s.putValue(key, string(got.Value), got.BaseVersion, "")
		a := read(t, rec)
		if rec.Code != 200 || a.Status != "unchanged" || len(a.Changed) != 0 || len(a.Diff) != 0 {
			t.Errorf("%s: %d %s", key, rec.Code, rec.Body.String())
		}
		if s.versions() != before || s.current().ID != got.BaseVersion {
			t.Errorf("%s: a version was written", key)
		}
	}
	if len(s.audits("settings.save")) != audited {
		t.Error("an audit line for no change")
	}
	if cur := s.current().YAML; !strings.Contains(cur, "# who owns what") {
		t.Error("the comments were lost by a value that changes nothing")
	}
	if got := s.sectionOf("export"); string(got.Value) != "null" {
		t.Errorf("a section that is not there has a null value: %s", got.Value)
	}
}

// A key that changes changes its line: the order, the keys that are not in the form, the other sections and
// the other scalars are the same text.
func TestAValueChangesTheLineOfTheKeyThatChanged(t *testing.T) {
	s := newSettingsEnv(t)
	s.version("boss", store.SettingUI, valueTeams+valueClusters, "")
	got := s.sectionOf("clusters")
	var list []map[string]any
	if err := json.Unmarshal(got.Value, &list); err != nil {
		t.Fatal(err)
	}
	list[0]["name"] = "Alpha cluster"
	next, _ := json.Marshal(list)
	rec := s.putValue("clusters", string(next), got.BaseVersion, "")
	a := read(t, rec)
	if rec.Code != 200 || a.Status != "saved" || strings.Join(a.Changed, ",") != "clusters" {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if want := valueTeams + strings.Replace(valueClusters, "name: Alpha\n", "name: Alpha cluster\n", 1); s.current().YAML != want {
		t.Errorf("\n%s\nwant\n%s", s.current().YAML, want)
	}
	if len(a.Diff) != 1 || a.Diff[0].Added != 1 || a.Diff[0].Removed != 1 {
		t.Errorf("the diff is one line for one: %+v", a.Diff)
	}
	// A key that is in the value and not in the text comes at the end of its table, one that the value no
	// longer has is gone.
	got = s.sectionOf("clusters")
	next = []byte(`[{"id":"a","name":"Alpha cluster","sim":"small","client_id":"koncierge-a","description":"x"},{"id":"b"}]`)
	rec = s.putValue("clusters", string(next), got.BaseVersion, "")
	if rec.Code != 422 && rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if rec.Code == 200 && !strings.Contains(s.current().YAML, "client_id: koncierge-a\n    description: x\n") {
		t.Errorf("the new key is not at the end of its table:\n%s", s.current().YAML)
	}
}

// A value that does not validate is refused by the analysis of the settings before anything is written, with
// the section, as a text is.
func TestAValueThatDoesNotValidateIsRefused(t *testing.T) {
	s := newSettingsEnv(t)
	s.version("boss", store.SettingUI, valueTeams+valueClusters, "")
	got := s.sectionOf("clusters")
	before, audited := s.versions(), len(s.audits("settings.save"))
	for name, value := range map[string]string{
		"a bad identifier": `[{"id":"A B","sim":"small"}]`,
		"an unknown key":   `[{"id":"a","sim":"small","nope":true}]`,
		"a wrong type":     `[{"id":"a","sim":["small"]}]`,
		"not a list":       `{"id":"a"}`,
	} {
		rec := s.putValue("clusters", value, got.BaseVersion, "")
		a := read(t, rec)
		if rec.Code != 422 || a.Code != "invalid_settings" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	if s.versions() != before || len(s.audits("settings.save")) != audited {
		t.Error("a refused value wrote")
	}
	// What is not a value at all, or both a text and a value, or neither: 400.
	for name, body := range map[string]string{
		"both":    `{"base_version":1,"text":"teams: []\n","value":[]}`,
		"neither": `{"base_version":1}`,
		"twice":   `{"base_version":1,"value":{"a":1,"a":2}}`,
	} {
		if rec := s.root("PUT", sections+"teams", body); rec.Code != 400 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	// A save from an old version answers with the conflict, as a text does; null removes the section.
	if rec := s.putValue("teams", `[]`, 0, ""); rec.Code != 409 || read(t, rec).Code != "version_conflict" {
		t.Errorf("conflict: %d %s", rec.Code, rec.Body.String())
	}
	rec := s.putValue("teams", `null`, got.BaseVersion, "")
	if rec.Code != 200 || read(t, rec).Status != "saved" || strings.Contains(s.current().YAML, "teams:") {
		t.Errorf("null removes the section: %d %s", rec.Code, rec.Body.String())
	}
}

// A value that takes a guard away is found as the text is, and the confirmation, the dry run and the
// current password work the same: the list that the two ways give is the same.
func TestAValueThatWeakensAGuardWantsAConfirmationAsATextDoes(t *testing.T) {
	s := newSettingsEnv(t)
	hashKey := s.secrets + "/hash.key"
	if err := writeFile(hashKey, strings.Repeat("k", 40)); err != nil {
		t.Fatal(err)
	}
	mask := strings.Replace(maskV1, "HASHKEY", hashKey, 1)
	if rec := s.save("masking", mask, 0, withPassword); rec.Code != 200 {
		t.Fatalf("masking: %d %s", rec.Code, rec.Body.String())
	}
	got := s.sectionOf("masking")
	var m map[string]any
	if err := json.Unmarshal(got.Value, &m); err != nil {
		t.Fatal(err)
	}
	m["rules"] = m["rules"].([]any)[1:] // the rule pci goes
	next, _ := json.Marshal(m)

	rec := s.putValue("masking", string(next), got.BaseVersion, "")
	a := read(t, rec)
	if rec.Code != 409 || a.Code != "confirm_weaker" || len(a.Weaker) != 1 || a.Weaker[0].Kind != "masking_rule_removed" || a.Weaker[0].Detail != "pci" {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if s.current().ID != got.BaseVersion {
		t.Fatal("it was written")
	}
	// The same weakening by the text of the same section.
	text := strings.Replace(mask, "    - {name: pci, topics: ['payments.*'], fields: [value.card], method: all}\n", "", 1)
	if rec := s.save("masking", text, got.BaseVersion, ""); read(t, rec).Weaker[0].Kind != a.Weaker[0].Kind {
		t.Errorf("the text path finds another: %s", rec.Body.String())
	}
	// A dry run says what it would do, and writes nothing; with the confirmation, it is saved.
	if rec := s.putValue("masking", string(next), got.BaseVersion, `"dry_run":true`); rec.Code != 200 || read(t, rec).Status != "dry_run" {
		t.Errorf("dry run: %d %s", rec.Code, rec.Body.String())
	}
	if rec := s.putValue("masking", string(next), got.BaseVersion, withPassword); rec.Code != 200 || read(t, rec).Status != "saved" {
		t.Errorf("confirmed: %d %s", rec.Code, rec.Body.String())
	}
	if len(s.audits("settings.save")) != 2 { // the first save and this one
		t.Errorf("%d lines of audit", len(s.audits("settings.save")))
	}
}

// The test of the directory takes a value as it takes a text: the value that is read is the directory that
// is in place, and tests well.
func TestTheTestOfTheDirectoryTakesAValue(t *testing.T) {
	s := newLDAPSettings(t)
	got := s.sectionOf("auth.ldap")
	if !strings.Contains(string(got.Value), `"url":"`+s.directory.URL+`"`) || strings.Contains(string(got.Value), `"auth"`) {
		t.Fatalf("the value is what is under auth.ldap: %s", got.Value)
	}
	body := `{"value":` + string(got.Value) + `,` + aliceProof + `}`
	rec := s.root("POST", "/api/v1/settings/ldap/test", body)
	if a := readTest(t, rec); rec.Code != 200 || !a.OK || !a.SuperAdmin {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if rec := s.root("POST", "/api/v1/settings/ldap/test", `{"value":{},"text":"",`+aliceProof+`}`); rec.Code != 400 {
		t.Errorf("both: %d", rec.Code)
	}
	// No change of the directory, no proof asked: the value that is read is saved as no change.
	if rec := s.putValue("auth.ldap", string(got.Value), got.BaseVersion, ""); rec.Code != 200 || read(t, rec).Status != "unchanged" {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
	// A change of it asks the proof as a text does.
	var m map[string]any
	_ = json.Unmarshal(got.Value, &m)
	m["operator_groups"] = []string{ldaptest.OperatorGroupDN, ldaptest.UnusedGroupDN}
	next, _ := json.Marshal(m)
	if rec := s.putValue("auth.ldap", string(next), got.BaseVersion, ""); rec.Code != 422 || read(t, rec).Code != "ldap_needs_test" {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
	if rec := s.putValue("auth.ldap", string(next), got.BaseVersion, aliceProof); rec.Code != 200 || read(t, rec).Status != "saved" {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
}

// bootstrapEnv tells the server what it read: secrets that the answers must never carry are in the
// configuration it was given.
const (
	inlineBindSecret = "inline-bind-password-of-the-file"
	hashKeySecret    = "hash-key-of-the-masking-in-memory-only"
	adminSecret      = "bootstrap-password-of-the-variable"
)

func (s *settingsEnv) tell(passwordSet bool) *config.Config {
	s.t.Helper()
	cfg, err := config.Parse([]byte(s.file))
	if err != nil {
		s.t.Fatal(err)
	}
	cfg.Settings.Path = "/etc/koncierge/koncierge.yaml"
	cfg.Server.TLS.CertFile, cfg.Server.TLS.KeyFile = "/etc/koncierge/tls/server.crt", "/etc/koncierge/tls/server.key"
	cfg.Auth.LDAP.BindPassword, cfg.Masking.HashKey = inlineBindSecret, hashKeySecret
	s.srv.SetBootstrap(cfg, passwordSet)
	return cfg
}

func TestTheBootstrapIsShownReadOnlyWithoutASecret(t *testing.T) {
	s := newSettingsEnv(t)
	s.tell(true)
	rec := s.root("GET", "/api/v1/settings/bootstrap", "")
	if rec.Code != 200 {
		t.Fatal(rec.Code, rec.Body.String())
	}
	for _, secret := range []string{secretValue, inlineBindSecret, hashKeySecret, adminSecret} {
		if strings.Contains(rec.Body.String(), secret) {
			t.Errorf("the secret %q is in the answer: %s", secret, rec.Body.String())
		}
	}
	var b struct {
		Path   string
		ReadAt int64 `json:"read_at"`
		Server struct {
			Listen     string
			DataDir    string `json:"data_dir"`
			SecretsDir string `json:"secrets_dir"`
			TLS        struct {
				Enabled  bool
				CertFile string `json:"cert_file"`
				KeyFile  string `json:"key_file"`
			}
		}
		Auth struct {
			Mode        string
			SuperAdmins []string `json:"super_admins"`
			Session     struct {
				IdleSeconds int64 `json:"idle_seconds"`
				MaxSeconds  int64 `json:"max_seconds"`
			}
			BootstrapPassword map[string]any `json:"bootstrap_password"`
		}
	}
	decode(t, rec, &b)
	if b.Path != "/etc/koncierge/koncierge.yaml" || b.ReadAt == 0 || b.Server.Listen != "127.0.0.1:0" || b.Server.DataDir != "data" || b.Server.SecretsDir != s.secrets ||
		!b.Server.TLS.Enabled || b.Server.TLS.CertFile != "/etc/koncierge/tls/server.crt" || b.Server.TLS.KeyFile != "/etc/koncierge/tls/server.key" ||
		b.Auth.Mode != "local" || strings.Join(b.Auth.SuperAdmins, ",") != "root,boss" || b.Auth.Session.IdleSeconds != 12*3600 || b.Auth.Session.MaxSeconds != 168*3600 {
		t.Errorf("%s", rec.Body.String())
	}
	if len(b.Auth.BootstrapPassword) != 1 || b.Auth.BootstrapPassword["set"] != true {
		t.Errorf("a secret is {set} and nothing else: %v", b.Auth.BootstrapPassword)
	}
	s.tell(false)
	if rec := s.root("GET", "/api/v1/settings/bootstrap", ""); !strings.Contains(rec.Body.String(), `"bootstrap_password":{"set":false}`) {
		t.Errorf("%s", rec.Body.String())
	}
}

// The files that the screen offers are the ordinary files of the secrets folder, by their name under it:
// a link that leads out of the folder is not followed, a link to a file inside is listed.
func TestTheSecretsFolderIsListedWithoutLeavingIt(t *testing.T) {
	s := newSettingsEnv(t)
	if rec := s.root("GET", "/api/v1/settings/secrets", ""); rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"files":[],"truncated":false}` {
		t.Errorf("no folder told: %d %s", rec.Code, rec.Body.String())
	}
	s.tell(false)
	outside := filepath.Join(s.dir, "outside")
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	mustWrite := func(p, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(filepath.Join(outside, "etc-shadow"), "root:x\n")
	mustWrite(filepath.Join(outside, "deep", "x.pw"), "x\n")
	mustWrite(filepath.Join(s.secrets, "sub", "c.pw"), "c\n")
	mustWrite(filepath.Join(s.secrets, "tls", "ca.pem"), "ca\n")
	for link, target := range map[string]string{
		"link-in.pw":      filepath.Join(s.secrets, "b.pw"),
		"link-out":        filepath.Join(outside, "etc-shadow"),
		"dir-link":        outside,
		"link-to-nowhere": filepath.Join(s.dir, "nowhere"),
	} {
		if err := os.Symlink(target, filepath.Join(s.secrets, link)); err != nil {
			t.Fatal(err)
		}
	}
	rec := s.root("GET", "/api/v1/settings/secrets", "")
	var got struct {
		Files     []string
		Truncated bool
	}
	decode(t, rec, &got)
	if want := "b.pw,ldap.pw,link-in.pw,sub/c.pw,tls/ca.pem"; rec.Code != 200 || strings.Join(got.Files, ",") != want || got.Truncated {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	for _, bad := range []string{"link-out", "dir-link", "deep", "x.pw", "etc-shadow", "nowhere", secretValue} {
		if strings.Contains(rec.Body.String(), bad) {
			t.Errorf("%q is in the answer: %s", bad, rec.Body.String())
		}
	}
	// 500 names at most.
	many := filepath.Join(s.secrets, "many")
	for i := 0; i < 520; i++ {
		mustWrite(filepath.Join(many, fmt.Sprintf("f%03d.pw", i)), "x")
	}
	rec = s.root("GET", "/api/v1/settings/secrets", "")
	got.Files = nil
	decode(t, rec, &got)
	if len(got.Files) != 500 || !got.Truncated {
		t.Errorf("%d names, truncated %v", len(got.Files), got.Truncated)
	}
	for i := 1; i < len(got.Files); i++ {
		if got.Files[i-1] >= got.Files[i] {
			t.Fatalf("not sorted: %q then %q", got.Files[i-1], got.Files[i])
		}
	}
}

// The three routes are for the super administrators in a session: 404 for the others, no session is 401,
// a personal token and the call in process of the assistant do not reach them.
func TestTheRoutesOfTheFormsAreForSuperAdministratorsOnly(t *testing.T) {
	s := newSettingsEnv(t)
	s.tell(true)
	s.version("boss", store.SettingUI, valueTeams, "")
	type route struct{ method, path, body string }
	routes := []route{
		{"GET", "/api/v1/settings/bootstrap", ""},
		{"GET", "/api/v1/settings/secrets", ""},
		{"POST", "/api/v1/settings/ldap/test", `{"value":{},"current_password":"x","ldap_test":{"name":"a","password":"b"}}`},
		{"PUT", "/api/v1/settings/sections/teams", `{"base_version":1,"value":[]}`},
		{"GET", "/api/v1/settings/sections/teams", ""},
	}
	absent := s.do(call{method: "GET", path: "/api/v1/settings/nothing", cookie: s.cookie})
	op, opCSRF, _ := s.login("op", testPassword)
	rd, rdCSRF, _ := s.login("rd", testPassword)
	tc := s.createToken(s.cookie, s.csrf, "claude")
	for _, rt := range routes {
		for name, who := range map[string]struct {
			cookie *http.Cookie
			csrf   string
		}{"operator": {op, opCSRF}, "reader": {rd, rdCSRF}} {
			rec := s.as(who.cookie, who.csrf, rt.method, rt.path, rt.body)
			if rec.Code != 404 || rec.Body.String() != absent.Body.String() {
				t.Errorf("%s on %s %s: %d %s", name, rt.method, rt.path, rec.Code, rec.Body.String())
			}
		}
		if rec := s.do(call{method: rt.method, path: rt.path, body: rt.body}); rec.Code != 401 {
			t.Errorf("no session on %s: %d", rt.path, rec.Code)
		}
		if rec := s.do(call{method: rt.method, path: rt.path, body: rt.body, header: map[string]string{"Authorization": "Bearer " + tc.Secret}}); rec.Code != 401 && rec.Code != 403 {
			t.Errorf("token on %s: %d", rt.path, rec.Code)
		}
		code, _, err := s.srv.Call(context.Background(), auth.User{Name: "root", Role: auth.RoleOperator, Super: true}, rt.method, rt.path, nil)
		if err != nil || code != 404 {
			t.Errorf("call in process on %s: %d %v", rt.path, code, err)
		}
	}
	if s.current().ID != 1 {
		t.Error("a refused call wrote")
	}
}
