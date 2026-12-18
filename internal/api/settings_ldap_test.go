package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// ldapSettings is a directory-mode server with the test directory in place, where alice (operator)
// is the super administrator, and where version 1 of the settings holds that directory. The auth
// service and the server write to the same journal, which the tests read.
type ldapSettings struct {
	*settingsEnv
	directory *ldaptest.Server
}

func newLDAPSettings(t *testing.T) *ldapSettings {
	t.Helper()
	s := newLDAPServer(t, ldapSetup{supers: []string{"alice"}})
	s.cookie, s.csrf, _ = s.login("alice", ldaptest.AlicePassword)
	if s.cookie == nil {
		t.Fatal("alice cannot log in")
	}
	return s
}

// ldapSetup says how newLDAPServer differs from the plain one: who is named in auth.super_admins,
// the password of the rescue account (KONCIERGE_BOOTSTRAP_PASSWORD; empty: closed) and a directory in
// place that cannot be reached.
type ldapSetup struct {
	supers []string
	rescue string
	broken bool
}

// newLDAPServer is the server of these tests, where nobody is signed in yet.
func newLDAPServer(t *testing.T, o ldapSetup) *ldapSettings {
	t.Helper()
	d := ldaptest.Start(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	secrets := filepath.Join(root, "secrets")
	if err := os.Mkdir(secrets, 0o700); err != nil {
		t.Fatal(err)
	}
	ca, err := os.ReadFile(d.CAFile)
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"ldap.pw": ldaptest.ServicePass + "\n", "bad.pw": "not-the-service-password\n", "ldap-ca.pem": string(ca)} {
		if err := os.WriteFile(filepath.Join(secrets, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := authConfig(auth.ModeLDAP)
	cfg.SuperAdmins = o.supers
	cfg.LDAP = config.LDAP{URL: d.URL, CAFile: d.CAFile, BindDN: ldaptest.ServiceDN, BindPassword: ldaptest.ServicePass,
		UserBaseDN: ldaptest.PeopleBase, UserFilter: "(uid=%s)", UserAttribute: "uid", GroupBaseDN: ldaptest.GroupBase,
		GroupMemberAttribute: "member", OperatorGroups: []string{ldaptest.OperatorGroupDN}, ReaderGroups: []string{ldaptest.ReaderGroupDN}}
	logs := &bytes.Buffer{}
	log := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	clk := clock.NewManual(t0)
	st, err := store.Open(context.Background(), t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if o.broken {
		cfg.LDAP.URL = "ldaps://127.0.0.1:1"
	}
	service := auth.New(cfg, st, clk, log, false)
	if err := service.Bootstrap(context.Background(), o.rescue); err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, st: st, clk: clk, srv: New(Options{Log: log, Clock: clk, Store: st, Auth: service})}
	file := "server:\n  listen: 127.0.0.1:0\n  secrets_dir: " + secrets + "\nauth:\n  mode: ldap\n  super_admins: [" + strings.Join(o.supers, ", ") + "]\n"
	s := &ldapSettings{settingsEnv: &settingsEnv{env: e, dir: root, secrets: secrets, file: file, logs: logs}, directory: d}
	s.version("system", store.SettingMigration, s.section(d.URL, ldaptest.OperatorGroupDN), "")
	e.srv.SetSettingsBase(file, 1, false)
	return s
}

// section is the text of auth.ldap for the test directory: the files are in the folder of secrets.
func (s *ldapSettings) section(url string, operatorGroups ...string) string {
	return s.sectionWith(url, "ldap.pw", operatorGroups, "")
}

func (s *ldapSettings) sectionWith(url, pw string, operatorGroups []string, extra string) string {
	var groups []string
	for _, g := range operatorGroups {
		groups = append(groups, `"`+g+`"`)
	}
	return "auth:\n  ldap:\n    url: " + url + "\n    ca_file: " + s.secrets + "/ldap-ca.pem\n    bind_dn: \"" + ldaptest.ServiceDN + "\"\n" +
		"    bind_password_file: " + s.secrets + "/" + pw + "\n    user_base_dn: \"" + ldaptest.PeopleBase + "\"\n    group_base_dn: \"" + ldaptest.GroupBase + "\"\n" +
		"    operator_groups: [" + strings.Join(groups, ", ") + "]\n    reader_groups: [\"" + ldaptest.ReaderGroupDN + "\"]\n" + extra
}

// proof is the part of a request that changes the directory: the current password of alice, and the
// account that is tested.
func proof(current, name, password string) string {
	return fmt.Sprintf(`"current_password":%q,"ldap_test":{"name":%q,"password":%q}`, current, name, password)
}

// bob, a reader, is the account that the tests try, with the right passwords of alice. alice is the
// super administrator of the directory: a save is taken with her account, or with another one only
// when confirm_weaker says so (see TestADirectoryWithoutAProvenSuperAdministratorIsNotSaved).
var (
	bobProof   = proof(ldaptest.AlicePassword, "bob", ldaptest.BobPassword)
	aliceProof = proof(ldaptest.AlicePassword, "alice", ldaptest.AlicePassword)
)

func (s *ldapSettings) testRoute(text, proof string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(text)
	return s.root("POST", "/api/v1/settings/ldap/test", `{"text":`+string(b)+","+proof+"}")
}

type testAnswer struct {
	auth.DirectoryTest
	Code string
	Test *auth.DirectoryTest
	LDAP *auth.DirectoryTest `json:"ldap_test"`
	Weak []weakView          `json:"weaker"`
}

func readTest(t *testing.T, rec *httptest.ResponseRecorder) testAnswer {
	t.Helper()
	var a testAnswer
	decode(t, rec, &a)
	return a
}

func (s *ldapSettings) binds() int { return len(s.directory.Binds()) }

// A change of the directory is saved with a test of a real account against the new directory, which
// the answer reports, and the current password of whoever saves; a dry run asks neither and contacts
// nothing.
func TestTheDirectoryIsSavedWithATestThatSucceeds(t *testing.T) {
	s := newLDAPSettings(t)
	next := s.section(s.directory.URL, ldaptest.OperatorGroupDN, ldaptest.UnusedGroupDN)

	rec := s.testRoute(next, proof(ldaptest.AlicePassword, "alice", ldaptest.AlicePassword))
	a := readTest(t, rec)
	if rec.Code != 200 || !a.OK || !a.Found || !a.Bound || a.Groups != 1 || a.Role != "operator" || !a.WouldLogin || !a.SuperAdmin || a.Account != "alice" {
		t.Fatalf("test route: %d %s", rec.Code, rec.Body.String())
	}
	if len(s.audits("settings.ldap_test")) != 1 || s.current().ID != 1 {
		t.Errorf("the test alone writes an audit line and no version: %d lines, version %d", len(s.audits("settings.ldap_test")), s.current().ID)
	}

	before := s.binds()
	if rec := s.save("auth.ldap", next, 1, `"dry_run":true,`+bobProof); rec.Code != 200 || read(t, rec).Status != "dry_run" {
		t.Fatalf("dry run: %d %s", rec.Code, rec.Body.String())
	}
	if s.binds() != before || s.current().ID != 1 {
		t.Error("a dry run contacted the directory or wrote")
	}

	rec = s.save("auth.ldap", next, 1, aliceProof)
	got := readTest(t, rec)
	saved := read(t, rec)
	if rec.Code != 200 || saved.Status != "saved" || saved.Applies != "restart" || !saved.RestartRequired || got.LDAP == nil || !got.LDAP.OK || got.LDAP.Role != "operator" || !got.LDAP.SuperAdmin {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	if cur := s.current(); cur.ID != 2 || !strings.Contains(cur.YAML, ldaptest.UnusedGroupDN) {
		t.Errorf("version: %+v", cur)
	}
	if n := len(s.audits("settings.ldap_test")); n != 2 {
		t.Errorf("%d lines settings.ldap_test, wanted 2", n)
	}
	if n := len(s.audits("settings.save")); n != 1 {
		t.Errorf("%d lines settings.save", n)
	}
	e := s.audits("settings.ldap_test")[0]
	for _, k := range []string{`"via":"save"`, `"ok":true`, `"account":"alice"`} {
		if !strings.Contains(string(e.Details), k) {
			t.Errorf("audit %s lacks %s", e.Details, k)
		}
	}
}

// The trial of a change of the directory (dry_run, of a save) asks for no proof, says that the real write will, and
// neither contacts the directory nor writes (not even an audit line of a test); the real write without the
// proof, or with a test that fails, still writes nothing, whatever a trial said before.
func TestTheTrialOfTheDirectoryAsksNoProofButTheWriteStillDoes(t *testing.T) {
	s := newLDAPSettings(t)
	next := s.section(s.directory.URL, ldaptest.OperatorGroupDN, ldaptest.UnusedGroupDN)

	before := s.binds()
	rec := s.save("auth.ldap", next, 1, `"dry_run":true`)
	a := read(t, rec)
	if rec.Code != 200 || a.Status != "dry_run" || !a.Valid || strings.Join(a.Changed, ",") != "auth.ldap" || len(a.Diff) != 1 {
		t.Errorf("trial: %d %s", rec.Code, rec.Body.String())
	}
	if s.binds() != before || s.current().ID != 1 || len(s.audits("settings.ldap_test")) != 0 || len(s.audits("settings.save")) != 0 {
		t.Error("a trial without proof contacted the directory, wrote a version or left an audit line")
	}

	// The real write: no proof, an incomplete one, a test that fails (wrong password of the account) are all refused.
	if rec := s.save("auth.ldap", next, 1, ""); rec.Code != 422 || read(t, rec).Code != "ldap_needs_test" {
		t.Errorf("no proof: %d %s", rec.Code, rec.Body.String())
	}
	if rec := s.save("auth.ldap", next, 1, proof(ldaptest.AlicePassword, "bob", "wrong")); rec.Code != 422 || read(t, rec).Code != "ldap_test_failed" {
		t.Errorf("wrong proof: %d %s", rec.Code, rec.Body.String())
	}
	if s.current().ID != 1 {
		t.Error("a version was written without a test that succeeded")
	}
}

// The test says what it saw, and stops where it fails: nothing is written when it does.
func TestTheTestOfADirectoryStopsWhereItFails(t *testing.T) {
	s := newLDAPSettings(t)
	good := s.section(s.directory.URL, ldaptest.OperatorGroupDN, ldaptest.UnusedGroupDN)
	for name, tc := range map[string]struct {
		text, proof, stage string
		found, bound       bool
		class              string
	}{
		"wrong password of the account": {good, proof(ldaptest.AlicePassword, "bob", "wrong"), auth.StageUserPassword, true, false, ""},
		"no such account":               {good, proof(ldaptest.AlicePassword, "mallory", "whatever"), auth.StageUserNotFound, false, false, ""},
		"directory out of reach":        {s.section("ldaps://127.0.0.1:1", ldaptest.OperatorGroupDN), bobProof, auth.StageConnect, false, false, "refused"},
		"service account refused":       {s.sectionWith(s.directory.URL, "bad.pw", []string{ldaptest.OperatorGroupDN}, ""), bobProof, auth.StageServiceBind, false, false, "ldap_49"},
		"no group gives a role":         {s.section(s.directory.URL, ldaptest.UnusedGroupDN), proof(ldaptest.AlicePassword, "alice", ldaptest.AlicePassword), auth.StageNoRole, true, true, ""},
	} {
		t.Run(name, func(t *testing.T) {
			rec := s.testRoute(tc.text, tc.proof)
			a := readTest(t, rec)
			if rec.Code != 200 || a.OK || a.Stage != tc.stage || a.Found != tc.found || a.Bound != tc.bound || a.ErrorClass != tc.class {
				t.Fatalf("test route: %d %s", rec.Code, rec.Body.String())
			}
			// The same candidate in a save: refused with what the test saw, nothing written.
			// (the address is a weakening: it is confirmed, the test is what refuses).
			rec = s.save("auth.ldap", tc.text, s.current().ID, tc.proof+`,"confirm_weaker":true`)
			f := read(t, rec)
			sa := readTest(t, rec)
			if rec.Code != 422 || f.Code != "ldap_test_failed" || sa.Test == nil || sa.Test.Stage != tc.stage || sa.Test.OK {
				t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
			}
			if s.current().ID != 1 || len(s.audits("settings.save")) != 0 {
				t.Errorf("a failed test wrote: version %d", s.current().ID)
			}
		})
	}
	// Taking the directory away, in a directory mode, is refused by the validation, and could not be
	// tested anyway (see the local mode below).
	rec := s.save("auth.ldap", "", 1, bobProof+`,"confirm_weaker":true`)
	if rec.Code != 422 || read(t, rec).Code != "invalid_settings" || s.current().ID != 1 {
		t.Errorf("removing the directory: %d %s", rec.Code, rec.Body.String())
	}
}

// A wrong current password is refused and counted by the brake of the logins, for the save and for
// the test alone; nothing is written, and the candidate is not contacted.
func TestTheCurrentPasswordIsRequiredAndCounted(t *testing.T) {
	s := newLDAPSettings(t)
	next := s.section(s.directory.URL, ldaptest.OperatorGroupDN, ldaptest.UnusedGroupDN)
	wrong := proof("not-my-password", "bob", ldaptest.BobPassword)

	rec := s.save("auth.ldap", next, 1, wrong)
	if a := read(t, rec); rec.Code != 403 || a.Code != "current_password_invalid" {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	if rec := s.testRoute(next, wrong); rec.Code != 403 {
		t.Fatalf("test route: %d %s", rec.Code, rec.Body.String())
	}
	if s.current().ID != 1 || len(s.audits("settings.ldap_test")) != 0 {
		t.Error("the test ran, or a version was written, with a wrong current password")
	}
	fails := s.audits("login.failure")
	if len(fails) != 2 || !strings.Contains(string(fails[0].Details), "settings: current password") {
		t.Errorf("the failures are not in the audit trail: %+v", fails)
	}
	// An empty current password, or no test at all, is not even tried.
	if rec := s.save("auth.ldap", next, 1, `"ldap_test":{"name":"bob","password":"x"}`); rec.Code != 422 || read(t, rec).Code != "ldap_needs_test" {
		t.Errorf("no current password: %d", rec.Code)
	}
	if rec := s.save("auth.ldap", next, 1, `"current_password":"`+ldaptest.AlicePassword+`"`); rec.Code != 422 || read(t, rec).Code != "ldap_needs_test" {
		t.Errorf("no test: %d", rec.Code)
	}
	// The brake: after enough failures, even the right password is refused, until the delay passes.
	var last *httptest.ResponseRecorder
	for i := 0; i < 10; i++ {
		last = s.save("auth.ldap", next, 1, wrong)
	}
	if last.Code != 429 || read(t, last).Code != "throttled" {
		t.Fatalf("brake: %d %s", last.Code, last.Body.String())
	}
	if rec := s.save("auth.ldap", next, 1, bobProof); rec.Code != 429 {
		t.Errorf("right password during the brake: %d %s", rec.Code, rec.Body.String())
	}
	if s.current().ID != 1 {
		t.Error("a version was written")
	}
}

// A rollback and an import that change the directory are refused without the proof, and taken with
// it; a dry run of the import says which it is.
func TestRollbackAndImportChangeTheDirectoryOnlyWithATest(t *testing.T) {
	s := newLDAPSettings(t)
	v1 := s.current().YAML
	next := s.section(s.directory.URL, ldaptest.OperatorGroupDN, ldaptest.UnusedGroupDN)
	if rec := s.save("auth.ldap", next, 1, aliceProof); rec.Code != 200 {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}

	// Rollback to version 1, which has another directory.
	rec := s.root("POST", "/api/v1/settings/versions/1/rollback", `{"base_version":2}`)
	if rec.Code != 422 || read(t, rec).Code != "ldap_needs_test" || s.current().ID != 2 {
		t.Fatalf("rollback without test: %d %s", rec.Code, rec.Body.String())
	}
	rec = s.root("POST", "/api/v1/settings/versions/1/rollback", `{"base_version":2,`+proof(ldaptest.AlicePassword, "bob", "wrong")+`}`)
	if rec.Code != 422 || read(t, rec).Code != "ldap_test_failed" || s.current().ID != 2 {
		t.Fatalf("rollback with a test that fails: %d %s", rec.Code, rec.Body.String())
	}
	rec = s.root("POST", "/api/v1/settings/versions/1/rollback", `{"base_version":2,`+aliceProof+`}`)
	if a := read(t, rec); rec.Code != 200 || a.Status != "saved" || s.current().YAML != v1 {
		t.Fatalf("rollback with a test: %d %s", rec.Code, rec.Body.String())
	}

	// Import of a document with the other directory.
	doc, _ := json.Marshal(next)
	imp := func(extra string) *httptest.ResponseRecorder {
		return s.root("POST", "/api/v1/settings/import", `{"base_version":3,"text":`+string(doc)+extra+`}`)
	}
	var dry importAnswer
	decode(t, imp(`,"dry_run":true`), &dry)
	if dry.CanApply || len(dry.Refused) != 1 || dry.Refused[0].Code != "ldap_needs_test" {
		t.Fatalf("dry run without test: %+v", dry)
	}
	if rec := imp(""); rec.Code != 422 || read(t, rec).Code != "import_refused" || s.current().ID != 3 {
		t.Fatalf("import without test: %d %s", rec.Code, rec.Body.String())
	}
	before := s.binds()
	dry = importAnswer{}
	decode(t, imp(`,"dry_run":true,`+bobProof), &dry)
	if !dry.CanApply || len(dry.Refused) != 0 || s.binds() != before {
		t.Fatalf("dry run with a test: %+v (the directory is not contacted by a dry run)", dry)
	}
	if rec := imp(`,` + proof(ldaptest.AlicePassword, "bob", "wrong")); rec.Code != 422 || read(t, rec).Code != "ldap_test_failed" || s.current().ID != 3 {
		t.Fatalf("import with a test that fails: %d %s", rec.Code, rec.Body.String())
	}
	if rec := imp(`,` + aliceProof); rec.Code != 200 || read(t, rec).Status != "saved" || s.current().ID != 4 {
		t.Fatalf("import with a test: %d %s", rec.Code, rec.Body.String())
	}
}

// saveConfirmingAll saves, and each time the answer is 409 confirm_weaker sends the same request again with
// confirm_weaker and the list that the answer served, as the screen does when the person confirms (twice at
// most: the second answer is the one that the test of the directory adds to).
func (s *settingsEnv) saveConfirmingAll(key, text string, base int64, extra string) *httptest.ResponseRecorder {
	rec := s.save(key, text, base, extra)
	for i := 0; i < 2; i++ {
		var a struct {
			Code   string
			Weaker json.RawMessage
		}
		if rec.Code != 409 || json.Unmarshal(rec.Body.Bytes(), &a) != nil || a.Code != "confirm_weaker" {
			return rec
		}
		rec = s.raw("PUT", sections+key, `{"base_version":`+itoa(base)+`,"text":`+jsonString(text)+`,`+extra+`,"confirm_weaker":true,"confirmed":`+string(a.Weaker)+`}`)
	}
	return rec
}

// Plain LDAP and a certificate that is not checked are weakenings: confirmed, with their own kinds,
// before the directory is contacted. Moving the address is one too (a secret is sent there).
func TestAWeakerDirectoryIsConfirmed(t *testing.T) {
	kinds := func(a testAnswer) string {
		var k []string
		for _, w := range a.Weak {
			k = append(k, w.Kind)
		}
		return strings.Join(k, ",")
	}
	for name, tc := range map[string]struct {
		next func(s *ldapSettings) string
		want string
	}{
		"plain ldap": {func(s *ldapSettings) string { return s.section(s.directory.PlainURL, ldaptest.OperatorGroupDN) }, "ldap_without_tls,address_changed_with_secret"},
		"certificate not checked": {func(s *ldapSettings) string {
			return s.sectionWith(s.directory.URL, "ldap.pw", []string{ldaptest.OperatorGroupDN}, "    insecure_skip_verify: true\n")
		}, "ldap_certificate_unchecked"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newLDAPSettings(t)
			next := tc.next(s)
			before := s.binds()
			rec := s.save("auth.ldap", next, 1, aliceProof)
			a := readTest(t, rec)
			if rec.Code != 409 || a.Code != "confirm_weaker" || kinds(a) != tc.want {
				t.Fatalf("%d %s", rec.Code, rec.Body.String())
			}
			if s.binds() != before || s.current().ID != 1 || len(s.audits("settings.ldap_test")) != 0 {
				t.Error("the directory was contacted, or something was written, before the confirmation")
			}
			rec = s.save("auth.ldap", next, 1, aliceProof+`,"confirm_weaker":true`)
			if rec.Code != 200 || read(t, rec).Status != "saved" {
				t.Fatalf("confirmed: %d %s", rec.Code, rec.Body.String())
			}
		})
	}
	// Not weaker: ldaps:// with the certificate checked, start_tls on a plain address, and the same
	// directory as before whatever its address is.
	s := newLDAPSettings(t)
	if rec := s.save("auth.ldap", s.sectionWith(s.directory.PlainURL, "ldap.pw", []string{ldaptest.OperatorGroupDN}, "    start_tls: true\n"), 1, aliceProof+`,"confirm_weaker":true`); rec.Code != 200 {
		t.Errorf("start_tls: %d %s", rec.Code, rec.Body.String())
	}
}

// Only a super administrator reaches the route of the test.
func TestTheRouteOfTheTestIsForSuperAdministratorsOnly(t *testing.T) {
	s := newLDAPSettings(t)
	bob, csrf, _ := s.login("bob", ldaptest.BobPassword)
	body := `{"text":"",` + bobProof + `}`
	if rec := s.as(bob, csrf, "POST", "/api/v1/settings/ldap/test", body); rec.Code != 404 {
		t.Errorf("a reader: %d %s", rec.Code, rec.Body.String())
	}
	if rec := s.do(call{method: "POST", path: "/api/v1/settings/ldap/test", body: body}); rec.Code != 401 {
		t.Errorf("no session: %d", rec.Code)
	}
}

// A local super administrator gives its local password, for the save and for the test.
func TestALocalSuperAdministratorGivesTheLocalPassword(t *testing.T) {
	s := newSettingsEnv(t)
	d := ldaptest.Start(t)
	ca, _ := os.ReadFile(d.CAFile)
	if err := writeFile(filepath.Join(s.secrets, "ca.pem"), string(ca)); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(s.secrets, "svc.pw"), ldaptest.ServicePass+"\n"); err != nil {
		t.Fatal(err)
	}
	text := "auth:\n  ldap:\n    url: " + d.URL + "\n    ca_file: " + s.secrets + "/ca.pem\n    bind_dn: \"" + ldaptest.ServiceDN + "\"\n    bind_password_file: " + s.secrets + "/svc.pw\n" +
		"    user_base_dn: \"" + ldaptest.PeopleBase + "\"\n    group_base_dn: \"" + ldaptest.GroupBase + "\"\n    operator_groups: [\"" + ldaptest.OperatorGroupDN + "\"]\n"
	b, _ := json.Marshal(text)
	call := func(current string) *httptest.ResponseRecorder {
		return s.root("POST", "/api/v1/settings/ldap/test", `{"text":`+string(b)+","+proof(current, "alice", ldaptest.AlicePassword)+"}")
	}
	// Without a directory the test says so, and does not try anything.
	if rec := s.root("POST", "/api/v1/settings/ldap/test", `{"text":"",`+proof(testPassword, "alice", ldaptest.AlicePassword)+`}`); readTest(t, rec).Stage != auth.StageNotConfigured || rec.Code != 200 {
		t.Errorf("no directory: %d %s", rec.Code, rec.Body.String())
	}
	if rec := call("wrong"); rec.Code != 403 {
		t.Fatalf("wrong: %d %s", rec.Code, rec.Body.String())
	}
	rec := call(testPassword)
	if a := readTest(t, rec); rec.Code != 200 || !a.OK {
		t.Fatalf("right: %d %s", rec.Code, rec.Body.String())
	}
	// (alice is not a super administrator here: the save says so, and is sent again with the list it was given.)
	if rec := s.saveConfirmingAll("auth.ldap", text, 0, proof(testPassword, "alice", ldaptest.AlicePassword)); rec.Code != 200 {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
}

// No password goes anywhere but to the directory: not in an answer, in the database, in the audit
// trail, nor in the journal, whether the test succeeds, fails or is refused.
func TestNoPasswordOfATestIsKept(t *testing.T) {
	s := newLDAPSettings(t)
	secrets := []string{ldaptest.AlicePassword, ldaptest.BobPassword, ldaptest.ServicePass, "not-my-password", "wrong-password-of-bob"}
	next := s.section(s.directory.URL, ldaptest.OperatorGroupDN, ldaptest.UnusedGroupDN)
	var bodies []string
	for _, rec := range []*httptest.ResponseRecorder{
		s.testRoute(next, bobProof),
		s.testRoute(next, proof(ldaptest.AlicePassword, "bob", "wrong-password-of-bob")),
		s.testRoute(next, proof("not-my-password", "bob", ldaptest.BobPassword)),
		s.testRoute(s.sectionWith(s.directory.URL, "bad.pw", []string{ldaptest.OperatorGroupDN}, ""), bobProof),
		s.save("auth.ldap", next, 1, proof(ldaptest.AlicePassword, "bob", "wrong-password-of-bob")),
		s.save("auth.ldap", next, 1, proof("not-my-password", "bob", ldaptest.BobPassword)),
		s.save("auth.ldap", next, 1, aliceProof),
		s.root("GET", "/api/v1/settings/export?scope=full", ""),
		s.root("GET", "/api/v1/settings/versions/2", ""),
	} {
		bodies = append(bodies, rec.Body.String())
	}
	for i, b := range bodies {
		for _, p := range secrets {
			if strings.Contains(b, p) {
				t.Errorf("answer %d has %q: %s", i, p, b)
			}
		}
	}
	all, _ := s.st.Audits(context.Background(), 500, 0)
	raw, _ := json.Marshal(all)
	for _, p := range secrets {
		if tables := holds(t, s.st, "", p); len(tables) != 0 {
			t.Errorf("%q is in %v", p, tables)
		}
		if strings.Contains(string(raw), p) {
			t.Errorf("%q is in the audit trail", p)
		}
		if strings.Contains(s.logs.String(), p) {
			t.Errorf("%q is in the journal:\n%s", p, s.logs.String())
		}
	}
	if len(s.audits("settings.ldap_test")) < 4 {
		t.Errorf("the tests are not in the audit trail: %d", len(s.audits("settings.ldap_test")))
	}
}

// The test of a directory succeeds with any account that would be let in; a directory is saved only
// when the account that proved it is a super administrator there (named in auth.super_admins, as the
// directory names it): otherwise whoever saves may lock every super administrator out. The refusal is
// lifted only by confirming that entry by name (27-R5); the test route itself only says whether the account is one.
func TestADirectoryWithoutAProvenSuperAdministratorIsNotSaved(t *testing.T) {
	s := newLDAPSettings(t)
	next := s.section(s.directory.URL, ldaptest.OperatorGroupDN, ldaptest.UnusedGroupDN)

	// The button "Test" is not refused: it says super_admin false.
	if a := readTest(t, s.testRoute(next, bobProof)); !a.OK || a.SuperAdmin {
		t.Fatalf("the test of a reader: %+v", a)
	}
	// Saved with the account of a reader: refused (409 confirm_weaker, the whole list, this entry unconfirmed:
	// the person could not have confirmed what the test had not told yet), with the account and the test.
	rec := s.save("auth.ldap", next, 1, bobProof)
	got := readWeak(t, rec)
	if rec.Code != 409 || got.Code != "confirm_weaker" || len(got.Weaker) != 1 || got.Weaker[0].Kind != "ldap_no_super_admin" || got.Weaker[0].Section != "auth.ldap" ||
		got.Weaker[0].Detail != "bob" || !got.Weaker[0].Unconfirmed || !strings.Contains(rec.Body.String(), `"super_admin":false`) {
		t.Fatalf("save with a reader: %d %s", rec.Code, rec.Body.String())
	}
	if s.current().ID != 1 || len(s.audits("settings.save")) != 0 {
		t.Error("a refused save wrote")
	}
	// The boolean alone does not lift it; the rollback and the import carry the same gate.
	rec = s.raw("PUT", sections+"auth.ldap", `{"base_version":1,"text":`+strconv.Quote(next)+`,`+bobProof+`,"confirm_weaker":true}`)
	if rec.Code != 409 || s.current().ID != 1 {
		t.Fatalf("the boolean alone: %d %s", rec.Code, rec.Body.String())
	}
	rec = s.root("POST", "/api/v1/settings/import", `{"base_version":1,"text":`+strconv.Quote(next)+`,`+bobProof+`}`)
	if rec.Code != 409 || readWeak(t, rec).Code != "confirm_weaker" || s.current().ID != 1 {
		t.Fatalf("import with a reader: %d %s", rec.Code, rec.Body.String())
	}
	// Confirmed by name (the entry as it was served), it is written, and the audit line of the test says what it saw.
	rec = s.raw("PUT", sections+"auth.ldap", `{"base_version":1,"text":`+strconv.Quote(next)+`,`+bobProof+`,"confirm_weaker":true,"confirmed":`+confirmedList(got.Weaker...)+`}`)
	if rec.Code != 200 || read(t, rec).Status != "saved" || s.current().ID != 2 {
		t.Fatalf("confirmed: %d %s", rec.Code, rec.Body.String())
	}
	if lines := s.audits("settings.ldap_test"); len(lines) == 0 || !strings.Contains(string(lines[0].Details), `"super_admin":false`) {
		t.Errorf("the audit of the test does not say that the account is not a super administrator: %+v", lines)
	}
	// With the account of a super administrator of the candidate directory, nothing more is asked.
	again := s.section(s.directory.URL, ldaptest.OperatorGroupDN)
	rec = s.save("auth.ldap", again, 2, proof(ldaptest.AlicePassword, "alice", ldaptest.AlicePassword))
	if a := read(t, rec); rec.Code != 200 || a.Status != "saved" || s.current().ID != 3 {
		t.Fatalf("with a super administrator: %d %s", rec.Code, rec.Body.String())
	}
}

// 27-R5: the test of the directory reads the secrets of the directory, not those of every section: a
// file that is gone from a section that has nothing to do with it must not stop the repair of the
// directory. The directory's own files are still read.
func TestTheTestOfTheDirectoryReadsTheSecretsOfTheDirectoryOnly(t *testing.T) {
	s := newLDAPSettings(t)
	s.version("boss", store.SettingUI, s.current().YAML+"clusters:\n  - id: b\n    bootstrap: ['b:9092']\n    sasl: {mechanism: PLAIN, username: u, password_file: "+s.secrets+"/gone.pw}\n", "")
	rec := s.testRoute(s.section(s.directory.URL, ldaptest.OperatorGroupDN), bobProof)
	if a := readTest(t, rec); rec.Code != 200 || !a.OK {
		t.Fatalf("a file of another section is gone: %d %s", rec.Code, rec.Body.String())
	}
	// Its own file gone is an error, as before.
	rec = s.testRoute(s.sectionWith(s.directory.URL, "gone-too.pw", []string{ldaptest.OperatorGroupDN}, ""), bobProof)
	if rec.Code != 422 || read(t, rec).Code != "invalid_settings" {
		t.Errorf("its own file is gone: %d %s", rec.Code, rec.Body.String())
	}
}

// A candidate bind file that is the secret of another key is refused, by the test and by the save, before the
// directory is reached; the file in force and a new file that no key names are allowed. The audit of the test
// has the scheme and host of the address and the name of the file, not the address and the path.
func TestTheBindFileOfTheCandidateIsNotTheSecretOfAnotherKey(t *testing.T) {
	s := newLDAPServer(t, ldapSetup{supers: []string{"alice"}})
	s.cookie, s.csrf, _ = s.login("alice", ldaptest.AlicePassword)
	if err := writeFile(filepath.Join(s.secrets, "kafka.pw"), "kafka-secret\n"); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(s.secrets, "new.pw"), ldaptest.ServicePass+"\n"); err != nil {
		t.Fatal(err)
	}
	// The configuration in force names kafka.pw for the password of a cluster.
	s.version("boss", store.SettingUI, s.section(s.directory.URL, ldaptest.OperatorGroupDN)+"clusters:\n  - id: b\n    bootstrap: ['b:9092']\n    sasl: {mechanism: PLAIN, username: u, password_file: "+s.secrets+"/kafka.pw}\n", "")
	foreign := s.sectionWith(s.directory.URL, "kafka.pw", []string{ldaptest.OperatorGroupDN}, "")
	rec := s.testRoute(foreign, aliceProof)
	if f := read(t, rec); rec.Code != 422 || f.Code != "ldap_bind_file_foreign" || f.Error == "" || len(s.audits("settings.ldap_test")) != 0 {
		t.Fatalf("test: %d %s", rec.Code, rec.Body.String())
	}
	rec = s.save("auth.ldap", foreign, s.current().ID, aliceProof+`,"confirm_weaker":true`)
	if f := read(t, rec); rec.Code != 422 || f.Code != "ldap_bind_file_foreign" || s.current().ID != 2 {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	// The file in force, and a new one that nothing names, are allowed.
	for name, text := range map[string]string{"in force": s.section(s.directory.URL, ldaptest.OperatorGroupDN), "new file": s.sectionWith(s.directory.URL, "new.pw", []string{ldaptest.OperatorGroupDN}, "")} {
		if rec := s.testRoute(text, aliceProof); rec.Code != 200 || !readTest(t, rec).OK {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	lines := s.audits("settings.ldap_test")
	if len(lines) != 2 {
		t.Fatalf("%d lines", len(lines))
	}
	d := string(lines[0].Details) + string(lines[1].Details)
	if !strings.Contains(d, `"bind_file":"ldap.pw"`) || !strings.Contains(d, `"bind_file":"new.pw"`) || !strings.Contains(d, `"url":"ldaps://127.0.0.1"`) || strings.Contains(d, s.secrets) || strings.Contains(d, "ldaps://127.0.0.1:") {
		t.Errorf("the audit: %s", d)
	}
}

// The rule on the bind file compares files, not strings: the secret of a cluster named through a link, as a
// Kubernetes volume does (kafka.pw is a link to ..data/kafka.pw), is refused when the candidate names the
// other path of the same file.
func TestTheBindFileIsRefusedWhenItIsTheSameFileUnderAnotherPath(t *testing.T) {
	s := newLDAPServer(t, ldapSetup{supers: []string{"alice"}})
	s.cookie, s.csrf, _ = s.login("alice", ldaptest.AlicePassword)
	if err := os.Mkdir(filepath.Join(s.secrets, "..data"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(s.secrets, "..data", "kafka.pw"), "kafka-secret\n"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..data", "kafka.pw"), filepath.Join(s.secrets, "kafka.pw")); err != nil {
		t.Fatal(err)
	}
	s.version("boss", store.SettingUI, s.section(s.directory.URL, ldaptest.OperatorGroupDN)+"clusters:\n  - id: b\n    bootstrap: ['b:9092']\n    sasl: {mechanism: PLAIN, username: u, password_file: "+s.secrets+"/kafka.pw}\n", "")
	for _, name := range []string{"..data/kafka.pw", "./kafka.pw", "../" + filepath.Base(s.secrets) + "/kafka.pw"} {
		rec := s.testRoute(s.sectionWith(s.directory.URL, name, []string{ldaptest.OperatorGroupDN}, ""), aliceProof)
		if f := read(t, rec); rec.Code != 422 || f.Code != "ldap_bind_file_foreign" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
}
