package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"koncierge/internal/auth"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// The directory (auth.ldap) is the one section of the settings that can lock everybody out, and
// the one that holds the password of the service account. A write that changes it (a save of the
// section, a rollback, an import) is taken only when the very same request carries:
//
//   - ldap_test: the name and the password of a real account, which the server authenticates against
//     the directory of the text that would be saved, as a login does (the service account binds,
//     searches, the person binds, the groups are read); a test that fails writes nothing;
//   - current_password: the password of the super administrator who saves, checked against the
//     directory in place (or the local password), so that a stolen session cannot point the
//     directory, and the password of its service account, somewhere else.
//
// The test succeeds for any account that would be let in, so a save asks one thing more: that the
// account that proved the directory is a super administrator under it (its name, as the directory
// gives it, is in auth.super_admins). Otherwise the directory could be saved with no super
// administrator in it, and whoever saved would be locked out of the settings with the others (the
// rescue account is closed when a person of the directory is called admin). That is a weakening, kind
// ldap_no_super_admin, found only by the test: it is refused (409 confirm_weaker, with the whole list) unless the
// request confirms it in `confirmed`. The button "Test" alone is never refused for it: its answer says
// super_admin.
//
// Both are counted by the brake of the logins. Neither is kept, logged or audited; the audit has
// the result of the test (settings.ldap_test) and the usual line of the version. Nothing is put in
// force here: the directory is applied when the server restarts.

const (
	codeLDAPTestFailed  = "ldap_test_failed"         // 422: the test of the directory did not succeed
	codeBadCurrent      = "current_password_invalid" // 403
	codeThrottled       = "throttled"                // 429
	codeLDAPBindForeign = "ldap_bind_file_foreign"   // 422: the file of the service account is the secret of another key
	codeDirectoryDown   = "directory_unavailable"    // 503: the directory in place cannot confirm the password
	codeNoPassword      = "no_password"              // 403: an account of the identity provider has no password to confirm

	// weakLDAPNoSuperAdmin is the kind of weakening that lifts codeLDAPNoSuper with confirm_weaker: a
	// kind of the api, not of config.Weakenings, since it is known only after the test; the request confirms it
	// like the others, by naming it (kind, section, detail = the account) in `confirmed`.
	weakLDAPNoSuperAdmin = "ldap_no_super_admin"

	ldapNeedsTestMsg = "a change of auth.ldap needs a test of connection with a real account against the new directory (ldap_test: name and password) and the current password (current_password) of whoever saves"
)

// ldapProof is what a write carries to change auth.ldap. It is a part of the body of the three doors
// (save, rollback, import) and of the route of the test.
type ldapProof struct {
	CurrentPassword string `json:"current_password"`
	LDAPTest        *struct {
		Name     string `json:"name"`
		Password string `json:"password"`
	} `json:"ldap_test"`
}

// present says whether the request carries both parts: whether they are right is the gate's.
func (p ldapProof) present() bool {
	return p.CurrentPassword != "" && p.LDAPTest != nil && p.LDAPTest.Name != "" && p.LDAPTest.Password != ""
}

// confirmCurrent checks the current password of the caller, and answers when it fails.
func (s *Server) confirmCurrent(w http.ResponseWriter, r *http.Request, password string) bool {
	if s.auth == nil {
		s.Fail(w, r, NotFound("no such route"))
		return false
	}
	err := s.auth.ConfirmPassword(r.Context(), r, s.User(r).Name, password)
	switch {
	case err == nil:
		return true
	case errors.Is(err, auth.ErrThrottled):
		writeProblem(w, http.StatusTooManyRequests, settingsProblem{Error: err.Error(), Code: codeThrottled})
	case errors.Is(err, auth.ErrInvalid), errors.Is(err, auth.ErrUnauthenticated):
		writeProblem(w, http.StatusForbidden, settingsProblem{Error: "the current password is not right", Code: codeBadCurrent})
	case errors.Is(err, auth.ErrOIDCNoPassword):
		writeProblem(w, http.StatusForbidden, settingsProblem{Error: "an account of the identity provider has no password to confirm: make this change with the rescue account", Code: codeNoPassword})
	case errors.Is(err, auth.ErrUnavailable):
		s.log.Warn("settings: the directory in place cannot confirm the password of a super administrator", "err", err)
		writeProblem(w, http.StatusServiceUnavailable, settingsProblem{Error: "the directory in place cannot be asked to check the current password: try again, or sign in with the rescue account", Code: codeDirectoryDown})
	default:
		s.Fail(w, r, err)
	}
	return false
}

// directoryOf reads the directory of a document of settings, secrets read, with the checks that a
// save applies (a file outside server.secrets_dir is refused before anything is read).
func (s *Server) directoryOf(v settingsView, text string) (config.LDAP, *settingsProblem) {
	cfg, _, err := config.Compose(v.file, text, config.Options{ReadSecrets: true, SecretsOf: []string{"auth.ldap"}, CheckFiles: true, Previous: v.prev})
	if err != nil {
		p := invalidProblem(err, "auth.ldap")
		return config.LDAP{}, &p
	}
	return cfg.Auth.LDAP, nil
}

// runLDAPTest confirms the current password, reads the candidate directory of text and tests it
// with the account of the proof. ok is false when the answer was written (a wrong password, a
// document that does not read, a brake); the result says what the test saw, successful or not.
func (s *Server) runLDAPTest(w http.ResponseWriter, r *http.Request, v settingsView, text string, proof ldapProof, via string) (auth.DirectoryTest, bool) {
	var res auth.DirectoryTest
	if !s.confirmCurrent(w, r, proof.CurrentPassword) {
		return res, false
	}
	c, problem := s.directoryOf(v, text)
	if problem != nil {
		writeProblem(w, http.StatusUnprocessableEntity, *problem)
		return res, false
	}
	if key := s.foreignBindFile(v, c.BindPasswordFile); key != "" {
		writeProblem(w, http.StatusUnprocessableEntity, settingsProblem{Code: codeLDAPBindForeign, Section: "auth.ldap", Fields: []string{"auth.ldap.bind_password_file"},
			Error: "auth.ldap.bind_password_file names the file of " + key + ": the password of the service account is sent to the address of the directory, and the secrets of the other keys never are; " +
				"write the password of the service account in a file of its own in server.secrets_dir and name that one"})
		return res, false
	}
	res, err := s.auth.TestDirectory(r.Context(), r, c, proof.LDAPTest.Name, proof.LDAPTest.Password)
	if err != nil {
		writeProblem(w, http.StatusTooManyRequests, settingsProblem{Error: err.Error(), Code: codeThrottled})
		return res, false
	}
	// The name is bounded and recorded like the name of a failed login is; the password never.
	s.Audit(r, "settings.ldap_test", store.SettingsAuditTarget, map[string]any{
		"via": via, "url": schemeHost(c.URL), "bind_file": filepath.Base(c.BindPasswordFile), "ok": res.OK, "stage": res.Stage, "account": res.Account, "found": res.Found, "groups": res.Groups, "role": res.Role, "super_admin": res.SuperAdmin})
	return res, true
}

// foreignBindFile answers the key of the configuration in force that names the same file as the candidate
// bind file, "" when it is allowed: the file of auth.ldap in force (the test of what is saved), or a file that
// no other key names (a first setup, a rotation to a new name). The configuration in force is the file and the
// last version of the settings; one that does not read is not a reason to let the secrets go: the file alone is used.
func (s *Server) foreignBindFile(v settingsView, bindFile string) string {
	if bindFile == "" {
		return ""
	}
	cur, _, err := config.Compose(v.file, v.prev, config.Options{})
	if err != nil {
		var err2 error
		if cur, _, err2 = config.Compose(v.file, "", config.Options{}); err2 != nil {
			// The configuration in force is unknown: no file is known to be free.
			return "the configuration in force (it does not read)"
		}
	}
	cand, err := os.Stat(bindFile)
	if err != nil {
		// The file was read a moment ago (directoryOf): gone or changed since, it cannot be checked, and the
		// password read is not sent.
		return "an unknown key (the file changed while it was checked)"
	}
	same := func(path string) bool {
		fi, err := os.Stat(path) // follows links: ..data/ of Kubernetes included
		return err == nil && os.SameFile(cand, fi)
	}
	refs := config.FileRefs(cur)
	for _, p := range refs["auth.ldap.bind_password_file"] {
		if same(p) {
			return ""
		}
	}
	var keys []string
	for key, paths := range refs {
		if slices.ContainsFunc(paths, same) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return strings.Join(keys, ", ")
}

// schemeHost reduces an address to its scheme and host (no port, path, user or query), for the audit.
func schemeHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Hostname()
}

// ldapGate is the last check of a write that changes auth.ldap, after the document was validated
// and the weakenings were confirmed: the current password, then the test. found is what the write
// found to confirm so far; extra is the weakening that the test itself brings (the account that proved the
// directory is not a super administrator in it), which the request had to confirm too. ok is false when the
// write must stop; the answer is written.
func (s *Server) ldapGate(w http.ResponseWriter, r *http.Request, v settingsView, wr write, found []config.Weakening) (res auth.DirectoryTest, extra []config.Weakening, ok bool) {
	if !wr.proof.present() {
		writeProblem(w, http.StatusUnprocessableEntity, settingsProblem{Error: ldapNeedsTestMsg, Code: codeLDAPNeedsTest, Section: "auth.ldap"})
		return res, nil, false
	}
	res, ok = s.runLDAPTest(w, r, v, wr.text, wr.proof, "save")
	if !ok {
		return res, nil, false
	}
	if !res.OK {
		s.log.Warn("settings: the directory test failed, nothing was saved", "stage", res.Stage)
		writeProblem(w, http.StatusUnprocessableEntity, settingsProblem{Error: "the test of the new directory did not succeed: nothing was saved", Code: codeLDAPTestFailed, Section: "auth.ldap", Test: &res})
		return res, nil, false
	}
	if !res.SuperAdmin {
		// What the test found is a weakening like the others: the person could not have confirmed what the
		// test had not told yet, so the answer is the whole list, this entry unconfirmed unless it was shown.
		extra = []config.Weakening{{Kind: weakLDAPNoSuperAdmin, Section: "auth.ldap", Detail: res.Account}}
		all, covered := coveredBy(append(slices.Clone(found), extra...), wr.confirmed)
		if !covered {
			s.log.Warn("settings: the directory test succeeded with an account that is not a super administrator, nothing was saved")
			s.confirmWeakerAgain(w, all, &res)
			return res, nil, false
		}
	}
	return res, extra, true
}

// handleSettingsLDAPTest tests a candidate directory without saving anything, for the button
// "Test": the text of the section as it would be saved, the name and password of a real account, and
// the current password of the caller (the test sends the password of the service account to the
// address of the candidate: it is not offered to a session alone). The answer is 200 and says what
// the test saw: ok, or the stage where it stopped and why; a wrong current password is 403.
func (s *Server) handleSettingsLDAPTest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text *string `json:"text"`
		// Value is the section as JSON, in place of text (see sectionText).
		Value json.RawMessage `json:"value"`
		ldapProof
	}
	if err := decodeSettingsBody(r, &body); err != nil {
		s.Fail(w, r, err)
		return
	}
	switch {
	case body.Text != nil && body.Value != nil:
		s.Fail(w, r, BadRequest("text and value are two ways to say the same thing: send one"))
		return
	case body.Text == nil && body.Value == nil:
		s.Fail(w, r, BadRequest("text or value is required: the section auth.ldap (text empty, or value null: no directory)"))
		return
	case !body.present():
		s.Fail(w, r, BadRequest("ldap_test (name and password) and current_password are required"))
		return
	}
	if err := checkText(strOf(body.Text)); err != nil {
		s.Fail(w, r, err)
		return
	}
	v, err := s.loadSettings(r.Context())
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	if fields, held := v.heldBack["auth.ldap"]; held {
		writeProblem(w, http.StatusUnprocessableEntity, settingsProblem{Error: "auth.ldap is kept in the configuration file, because it writes a secret inline; it cannot be changed from the settings",
			Code: codeKeptInFile, Section: "auth.ldap", Fields: fields})
		return
	}
	sectionText, err := s.sectionText(v, "auth.ldap", body.Text, body.Value)
	if err == nil {
		sectionText, err = config.ReplaceSection(v.prev, "auth.ldap", strings.ReplaceAll(sectionText, "\r\n", "\n"))
	}
	text := sectionText
	if err != nil {
		if errors.Is(err, config.ErrBadValue) {
			s.Fail(w, r, BadRequest(err.Error()))
			return
		}
		writeProblem(w, http.StatusUnprocessableEntity, invalidProblem(err, "auth.ldap"))
		return
	}
	res, ok := s.runLDAPTest(w, r, v, text, body.ldapProof, "test")
	if !ok {
		return
	}
	WriteJSON(w, http.StatusOK, res)
}
