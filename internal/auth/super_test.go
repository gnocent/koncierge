package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/config"
)

const superPassword = "a-long-enough-pw"

// loginAs opens a session for a local account and returns the answer of the login and the cookies.
func loginAs(t *testing.T, svc *Service, name string) (User, *httptest.ResponseRecorder) {
	t.Helper()
	rec := httptest.NewRecorder()
	u, err := svc.Login(context.Background(), rec, loginFrom("10.0.0.1"), name, superPassword)
	if err != nil {
		t.Fatalf("login %s: %v", name, err)
	}
	return u, rec
}

func resolve(t *testing.T, svc *Service, rec *httptest.ResponseRecorder) User {
	t.Helper()
	u, err := svc.Resolve(context.Background(), withSession(rec, http.MethodGet, "/"))
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// The accounts named in auth.super_admins are the super administrators, and nobody else: a local
// account and a directory one alike, whatever the role. It adds to the role, it replaces nothing.
// The name is compared as written: another spelling of it is another account.
func TestWhoIsASuperAdministrator(t *testing.T) {
	cfg := authConfig(ModeLocal)
	cfg.SuperAdmins = []string{"root", "boss"}
	svc, st, _ := newTestService(t, cfg)
	addLocal(t, st, "root", RoleReader, superPassword)
	addLocal(t, st, "boss", RoleOperator, superPassword)
	addLocal(t, st, "plain", RoleOperator, superPassword)
	addLocal(t, st, "Root", RoleOperator, superPassword) // not the account of the file
	for name, want := range map[string]bool{"root": true, "boss": true, "plain": false, "Root": false} {
		u, rec := loginAs(t, svc, name)
		if u.Super != want {
			t.Errorf("%s: login says super=%v", name, u.Super)
		}
		if got := resolve(t, svc, rec); got.Super != want {
			t.Errorf("%s: session says super=%v", name, got.Super)
		}
	}
	if u, _ := loginAs(t, svc, "root"); u.Role != RoleReader || u.Operates() {
		t.Errorf("root, a reader in the database: %+v", u)
	}
	if u, _ := loginAs(t, svc, "boss"); u.Role != RoleOperator || !u.Operates() {
		t.Errorf("boss: %+v", u)
	}
	// Nobody named: nobody is one.
	none, nst, _ := newTestService(t, authConfig(ModeLocal))
	addLocal(t, nst, "admin", RoleOperator, superPassword)
	if u, _ := loginAs(t, none, "admin"); u.Super {
		t.Error("admin is a super administrator with auth.super_admins empty")
	}
}

// A name taken off the file stops being a super administrator at the next start: the services of
// the new configuration read the same database, the sessions already open go on, and are those of
// plain accounts. Nothing in the database remembers the flag.
func TestANameTakenOffTheFileLosesTheRoleAtTheNextStart(t *testing.T) {
	cfg := authConfig(ModeLocal)
	cfg.SuperAdmins = []string{"alice", "bob"}
	svc, st, clk := newTestService(t, cfg)
	addLocal(t, st, "alice", RoleOperator, superPassword)
	addLocal(t, st, "bob", RoleOperator, superPassword)
	_, aliceRec := loginAs(t, svc, "alice")
	_, bobRec := loginAs(t, svc, "bob")
	if !resolve(t, svc, aliceRec).Super || !resolve(t, svc, bobRec).Super {
		t.Fatal("not super administrators before the change")
	}
	// The file no longer names alice; the process restarts.
	next := cfg
	next.SuperAdmins = []string{"bob"}
	restarted := New(next, st, clk, discardLog(), false)
	if u := resolve(t, restarted, aliceRec); u.Super || u.Role != RoleOperator || u.Name != "alice" {
		t.Errorf("alice after the restart: %+v", u)
	}
	if u, _ := loginAs(t, restarted, "alice"); u.Super {
		t.Error("alice logs in as a super administrator after the restart")
	}
	if !resolve(t, restarted, bobRec).Super {
		t.Error("bob, still in the file, lost the role")
	}
	// And the old configuration, were it to come back, gives it back: it is the file that says.
	if !resolve(t, New(cfg, st, clk, discardLog(), false), aliceRec).Super {
		t.Error("the file names alice again and she is not one")
	}
}

// A directory account is a super administrator when the file names it, at the login and at each
// request after; the role the directory gives is checked again as for any account.
func TestADirectoryAccountCanBeASuperAdministrator(t *testing.T) {
	r := newRecheckRig(t, nil)
	r.svc.cfg.SuperAdmins = []string{"alice"}
	r.login("alice", "alice", ldaptest.AlicePassword)
	r.login("bob", "bob", ldaptest.BobPassword)
	u, err := r.svc.Login(context.Background(), httptest.NewRecorder(), loginFrom("10.0.0.1"), "alice", ldaptest.AlicePassword)
	if err != nil || !u.Super {
		t.Errorf("login of alice, named in the file: %+v %v", u, err)
	}
	if u, err := r.viaSession(r.svc, "alice"); err != nil || !u.Super {
		t.Errorf("alice: %+v %v", u, err)
	}
	if u, err := r.viaSession(r.svc, "bob"); err != nil || u.Super {
		t.Errorf("bob: %+v %v", u, err)
	}
}

// A personal token never makes a super administrator, whatever the account.
func TestAPersonalTokenIsNeverASuperAdministrator(t *testing.T) {
	r := newRecheckRig(t, nil)
	r.svc.cfg.SuperAdmins = []string{"alice"}
	r.login("alice", "alice", ldaptest.AlicePassword)
	if u, err := r.viaSession(r.svc, "alice"); err != nil || !u.Super {
		t.Fatalf("session of alice: %+v %v", u, err)
	}
	if u, err := r.viaToken(r.svc, "alice"); err != nil || u.Super || u.Name != "alice" {
		t.Errorf("token of alice: %+v %v", u, err)
	}
}

// Mode none on an address that is not local has no super administrator, whatever the configuration
// holds: nobody is told apart. On a local address the visitor is one (see the next test).
func TestModeNoneHasNoSuperAdministrator(t *testing.T) {
	cfg := authConfig(ModeNone)
	cfg.SuperAdmins = []string{"anonymous"} // refused by the configuration; belt and braces
	svc, st, _ := newTestService(t, cfg)
	addLocal(t, st, "anonymous", RoleOperator, superPassword)
	if Anonymous().Super {
		t.Error("the anonymous caller is a super administrator")
	}
	u, err := svc.Resolve(context.Background(), httptest.NewRequest("GET", "/", nil))
	if err != nil || u.Super {
		t.Errorf("mode none: %+v %v", u, err)
	}
	rec, _ := st.User(context.Background(), "anonymous")
	if me, err := svc.caller(context.Background(), rec); err != nil || me.Super {
		t.Errorf("mode none, caller of an account named in the file: %+v %v", me, err)
	}
	// The configuration itself refuses the pair.
	if _, err := config.Parse([]byte("auth:\n  mode: none\n  super_admins: [root]\n")); err == nil {
		t.Error("auth.super_admins accepted with mode none")
	}
}

// Mode none on a loopback address: the visitor is a super administrator in a session, never with a token.
func TestModeNoneOnALocalAddressHasASuperAdministrator(t *testing.T) {
	svc, _, _ := newTestService(t, authConfig(ModeNone))
	svc.SetLocalListen(true)
	u, err := svc.Resolve(context.Background(), httptest.NewRequest("GET", "/", nil))
	if err != nil || !u.Super || u.Role != RoleOperator {
		t.Errorf("mode none, local: %+v %v", u, err)
	}
	if tu, err := svc.ResolveToken(context.Background(), httptest.NewRequest("GET", "/", nil)); err != nil || tu.Super {
		t.Errorf("mode none, local, token: %+v %v", tu, err)
	}
	svc.SetLocalListen(false)
	if u, err := svc.Resolve(context.Background(), httptest.NewRequest("GET", "/", nil)); err != nil || u.Super {
		t.Errorf("mode none, not local: %+v %v", u, err)
	}
}

// The role is read at each request: a super administrator whose role is taken off (a local account,
// as 'koncierge user role' does it, which ends the sessions) is out at the next request. A directory
// account whose person left the directory is out at the first request after five minutes, as for
// any account; a super administrator named in the file does not escape that.
func TestASuperAdministratorFollowsItsRole(t *testing.T) {
	ctx := context.Background()
	cfg := authConfig(ModeLocal)
	cfg.SuperAdmins = []string{"bob"}
	svc, st, _ := newTestService(t, cfg)
	addLocal(t, st, "bob", RoleOperator, superPassword)
	_, bobRec := loginAs(t, svc, "bob")
	if err := st.UpdateUserRoles(ctx, "bob", "none", nil); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteUserSessions(ctx, "bob", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Resolve(ctx, withSession(bobRec, http.MethodGet, "/")); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("a super administrator without a role: %v", err)
	}

	r := newRecheckRig(t, nil)
	r.svc.cfg.SuperAdmins = []string{"alice"}
	r.login("alice", "alice", ldaptest.AlicePassword)
	r.srv.Remove("uid=alice," + ldaptest.PeopleBase)
	r.clk.Advance(4 * time.Minute)
	if u, err := r.viaSession(r.svc, "alice"); err != nil || !u.Super {
		t.Errorf("4 minutes after she left the directory: %+v %v", u, err)
	}
	r.clk.Advance(2 * time.Minute)
	if _, err := r.viaSession(r.svc, "alice"); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("6 minutes after: %v", err)
	}
}
