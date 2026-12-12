package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"koncierge/internal/auth/ldaptest"
)

const rescuePw = "the-rescue-password-1"

// The rescue account serves the guarded routes after its login, not only the login: a reader route, an
// operator route, a state-changing one (with its CSRF token) and the routes of the settings when
// auth.super_admins names admin; and, with the directory in place out of reach, it repairs the
// directory: its own password is what confirms the save. No password is kept anywhere.
func TestTheRescueAccountRepairsTheDirectory(t *testing.T) {
	// admin repairs the directory with alice, who must be a super administrator under it too (a save is
	// refused otherwise: see TestADirectoryWithoutAProvenSuperAdministratorIsNotSaved).
	s := newLDAPServer(t, ldapSetup{supers: []string{"admin", "alice"}, rescue: rescuePw, broken: true})
	if _, _, status := s.login("alice", ldaptest.AlicePassword); status != 503 {
		t.Fatalf("the directory in place is out of reach: alice gets %d", status)
	}
	if _, _, status := s.login("admin", "wrong"); status != 401 {
		t.Fatalf("wrong rescue password: %d", status)
	}
	var info SessionInfo
	rec := s.do(call{method: "POST", path: "/api/v1/login", body: `{"name":"admin","password":"` + rescuePw + `"}`})
	decode(t, rec, &info)
	if rec.Code != 200 || !info.Rescue || !info.Super || info.User != "admin" {
		t.Fatalf("login: %d %s", rec.Code, rec.Body.String())
	}
	cookie, csrf, _ := s.login("admin", rescuePw)
	for _, path := range []string{"/api/v1/me/prefs", "/api/v1/audit", "/api/v1/settings", "/api/v1/settings/whoami"} {
		if rec := s.do(call{method: "GET", path: path, cookie: cookie}); rec.Code != 200 {
			t.Errorf("GET %s with the session of the rescue: %d %s", path, rec.Code, rec.Body.String())
		}
	}
	if rec := s.as(cookie, csrf, "PUT", "/api/v1/me/prefs", `{"lang":"fr"}`); rec.Code != 204 {
		t.Errorf("a state-changing request: %d %s", rec.Code, rec.Body.String())
	}
	if got := s.session(cookie); !got.Rescue || !got.Super || got.Mode != "ldap" {
		t.Errorf("session: %+v", got)
	}

	// The repair: the same directory text with another group, tried with a real account, confirmed
	// with the password of the rescue (which is not in the database).
	next := s.section(s.directory.URL, ldaptest.OperatorGroupDN, ldaptest.UnusedGroupDN)
	alice := func(current string) string { return proof(current, "alice", ldaptest.AlicePassword) }
	save := func(current string) *httptest.ResponseRecorder {
		b, _ := json.Marshal(next)
		return s.as(cookie, csrf, "PUT", sections+"auth.ldap", `{"base_version":1,"text":`+string(b)+","+alice(current)+"}")
	}
	if rec := save(ldaptest.AlicePassword); rec.Code != 403 {
		t.Fatalf("the password of a person of the directory: %d %s", rec.Code, rec.Body.String())
	}
	if rec := save(rescuePw); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"status":"saved"`) {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	if v := s.current(); v.ID != 2 || v.Actor != "admin" {
		t.Errorf("version: %+v", v)
	}
	if n := len(s.audits("login.rescue")); n < 2 {
		t.Errorf("%d lines login.rescue", n)
	}

	// Nothing of the rescue password, nor of the passwords tried, is kept.
	all, _ := s.st.Audits(context.Background(), 500, 0)
	raw, _ := json.Marshal(all)
	for _, p := range []string{rescuePw, ldaptest.AlicePassword, ldaptest.ServicePass} {
		if tables := holds(t, s.st, "", p); len(tables) != 0 {
			t.Errorf("%q is in %v", p, tables)
		}
		if strings.Contains(string(raw), p) || strings.Contains(s.logs.String(), p) {
			t.Errorf("%q is in the audit trail or the journal", p)
		}
	}
	if !strings.Contains(s.logs.String(), "RESCUE ACCOUNT OPEN") {
		t.Error("the start did not warn")
	}
}

// Not named in auth.super_admins, the rescue account is an operator and nothing more: it learns that
// it is the rescue, and the settings are not there for it.
func TestTheRescueAccountIsNotASuperAdministratorUnlessNamed(t *testing.T) {
	s := newLDAPServer(t, ldapSetup{supers: []string{"alice"}, rescue: rescuePw})
	cookie, csrf, status := s.login("admin", rescuePw)
	if status != 200 {
		t.Fatalf("login: %d", status)
	}
	if got := s.session(cookie); !got.Rescue || got.Super || got.Role != "operator" {
		t.Errorf("session: %+v", got)
	}
	for _, path := range []string{"/api/v1/settings", "/api/v1/settings/export"} {
		if rec := s.do(call{method: "GET", path: path, cookie: cookie}); rec.Code != 404 {
			t.Errorf("%s: %d", path, rec.Code)
		}
	}
	if rec := s.as(cookie, csrf, "POST", "/api/v1/settings/ldap/test", `{"text":"",`+bobProof+`}`); rec.Code != 404 {
		t.Errorf("the test route: %d", rec.Code)
	}
}

// The banner is told to the super administrators and to the rescue account, while it is open: not to a
// plain person, nor to a caller without a session, nor when the server runs without the variable.
func TestTheSessionSaysThatTheRescueIsOpen(t *testing.T) {
	open := newLDAPServer(t, ldapSetup{supers: []string{"alice"}, rescue: rescuePw})
	alice, _, _ := open.login("alice", ldaptest.AlicePassword)
	bob, _, _ := open.login("bob", ldaptest.BobPassword)
	if !open.session(alice).Rescue || open.session(bob).Rescue || open.session(nil).Rescue {
		t.Errorf("open: alice %v, bob %v, nobody %v", open.session(alice).Rescue, open.session(bob).Rescue, open.session(nil).Rescue)
	}
	closed := newLDAPServer(t, ldapSetup{supers: []string{"alice"}})
	alice, _, _ = closed.login("alice", ldaptest.AlicePassword)
	if closed.session(alice).Rescue {
		t.Error("closed: the banner is shown")
	}
	if _, _, status := closed.login("admin", rescuePw); status != 401 {
		t.Errorf("closed: the rescue login gives %d", status)
	}
}
