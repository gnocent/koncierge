package auth

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

const rescuePassword = "the-rescue-password-1"

// rescueRig is a service in directory mode on the test directory, that can be started again on the
// same database with or without the variable KONCIERGE_BOOTSTRAP_PASSWORD.
type rescueRig struct {
	t    *testing.T
	srv  *ldaptest.Server
	st   *store.Store
	clk  *clock.Manual
	cfg  config.Auth
	logs *bytes.Buffer
	svc  *Service
}

func newRescueRig(t *testing.T, supers ...string) *rescueRig {
	t.Helper()
	srv := ldaptest.Start(t)
	cfg := ldapAuth(ModeLDAP, ldapConfig(srv))
	cfg.SuperAdmins = supers
	clk := clock.NewManual(t0)
	st, err := store.Open(context.Background(), t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	r := &rescueRig{t: t, srv: srv, st: st, clk: clk, cfg: cfg, logs: &bytes.Buffer{}}
	r.start("")
	return r
}

// start is a (re)start of the server on the same database, with the variable set to password.
func (r *rescueRig) start(password string) error {
	r.t.Helper()
	r.svc = New(r.cfg, r.st, r.clk, slog.New(slog.NewTextHandler(r.logs, nil)), false)
	return r.svc.Bootstrap(context.Background(), password)
}

func (r *rescueRig) login(name, password string) (User, *httptest.ResponseRecorder, error) {
	rec := httptest.NewRecorder()
	u, err := r.svc.Login(context.Background(), rec, loginFrom("10.0.0.1"), name, password)
	return u, rec, err
}

func (r *rescueRig) audit(action string) int {
	all, _ := r.st.Audits(context.Background(), 200, 0)
	n := 0
	for _, e := range all {
		if e.Action == action {
			n++
		}
	}
	return n
}

// Without the variable nothing changes from what directory mode always did: every login goes to the
// directory, and a local account, "admin" or any other, is refused whatever its password.
func TestTheRescueIsClosedWithoutTheVariable(t *testing.T) {
	r := newRescueRig(t, "admin")
	addLocal(t, r.st, "admin", RoleOperator, rescuePassword) // a local account left from the local mode
	before := len(r.srv.Binds())
	for _, pw := range []string{rescuePassword, "anything"} {
		if _, _, err := r.login("admin", pw); !errors.Is(err, ErrInvalid) {
			t.Errorf("admin / %s: %v", pw, err)
		}
	}
	if len(r.srv.Binds()) == before {
		t.Error("the name admin was not sent to the directory")
	}
	if r.svc.RescueOpen() || r.audit("auth.rescue_open") != 0 || strings.Contains(r.logs.String(), "RESCUE") {
		t.Error("the rescue looks open")
	}
	// A restart with an empty variable is the same.
	if err := r.start(""); err != nil || r.svc.RescueOpen() {
		t.Errorf("empty variable: %v", err)
	}
	if _, _, err := r.login("admin", rescuePassword); !errors.Is(err, ErrInvalid) {
		t.Errorf("after a restart: %v", err)
	}
}

// With the variable the account admin signs in without the directory, with the password of the
// environment; the journal says so at the start, the audit trail at the start and at each login; no
// password is stored.
func TestTheRescueOpensWithTheVariable(t *testing.T) {
	r := newRescueRig(t)
	if err := r.start(rescuePassword); err != nil {
		t.Fatal(err)
	}
	if !r.svc.RescueOpen() || !strings.Contains(r.logs.String(), "level=WARN") || !strings.Contains(r.logs.String(), "RESCUE ACCOUNT OPEN") {
		t.Errorf("the start does not warn:\n%s", r.logs.String())
	}
	u, err := r.st.User(context.Background(), "admin")
	if err != nil || u.Source != SourceLocal || u.Role != string(RoleOperator) || u.Password != "" {
		t.Fatalf("the row: %+v %v", u, err)
	}
	before := len(r.srv.Binds())
	if _, _, err := r.login("admin", "wrong"); !errors.Is(err, ErrInvalid) {
		t.Errorf("wrong password: %v", err)
	}
	if _, _, err := r.login("admin", ldaptest.AlicePassword); !errors.Is(err, ErrInvalid) {
		t.Errorf("a password of the directory: %v", err)
	}
	got, _, err := r.login("Admin", rescuePassword) // the case is not part of the name, as for a local account
	if err != nil || got.Name != "admin" || got.Role != RoleOperator || !got.Rescue || got.Super {
		t.Fatalf("login: %+v %v", got, err)
	}
	if len(r.srv.Binds()) != before {
		t.Error("the directory was asked for the rescue account")
	}
	if r.audit("auth.rescue_open") != 1 || r.audit("login.rescue") != 1 || r.audit("login.failure") != 2 {
		t.Errorf("audit: open %d, rescue logins %d, failures %d", r.audit("auth.rescue_open"), r.audit("login.rescue"), r.audit("login.failure"))
	}
	if strings.Contains(r.logs.String(), rescuePassword) {
		t.Error("the password is in the journal")
	}
	all, _ := r.st.Audits(context.Background(), 200, 0)
	for _, e := range all {
		if strings.Contains(string(e.Details), rescuePassword) || strings.Contains(e.Actor, rescuePassword) {
			t.Errorf("the password is in the audit trail: %+v", e)
		}
	}
	// The brake of the logins counts the failures of the rescue like any other.
	var last error
	for i := 0; i < 10; i++ {
		_, _, last = r.login("admin", "wrong")
	}
	if !errors.Is(last, ErrThrottled) {
		t.Errorf("brake: %v", last)
	}
	// A variable that is too short stops the start, as it does in local mode.
	if err := r.start("short"); err == nil || !strings.Contains(err.Error(), "KONCIERGE_BOOTSTRAP_PASSWORD") {
		t.Errorf("short: %v", err)
	}
}

// A request after the rescue login is served, not only the login: the session of the rescue
// account resolves, with its super status only when auth.super_admins names admin. A restart without
// the variable ends it, and a restart with it does not bring it back.
func TestASessionOfTheRescueResolvesWhileItIsOpen(t *testing.T) {
	for named, want := range map[bool]bool{true: true, false: false} {
		var supers []string
		if named {
			supers = []string{"admin"}
		}
		r := newRescueRig(t, supers...)
		if err := r.start(rescuePassword); err != nil {
			t.Fatal(err)
		}
		_, rec, err := r.login("admin", rescuePassword)
		if err != nil {
			t.Fatal(err)
		}
		me, err := r.svc.Resolve(context.Background(), withSession(rec, "GET", "/"))
		if err != nil || me.Name != "admin" || !me.Rescue || me.Role != RoleOperator || me.Super != want || me.NoAuth {
			t.Fatalf("named %v: %+v %v", named, me, err)
		}
		// The password of this rescue is what confirms a gesture of the super administrator.
		req := loginFrom("10.0.0.2")
		if err := r.svc.ConfirmPassword(context.Background(), req, "admin", "wrong"); !errors.Is(err, ErrInvalid) {
			t.Errorf("confirm, wrong: %v", err)
		}
		if err := r.svc.ConfirmPassword(context.Background(), req, "admin", rescuePassword); err != nil {
			t.Errorf("confirm: %v", err)
		}
		// Started without the variable: the session is refused, the row stays.
		if err := r.start(""); err != nil {
			t.Fatal(err)
		}
		if _, err := r.svc.Resolve(context.Background(), withSession(rec, "GET", "/")); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("without the variable: %v", err)
		}
		if err := r.svc.ConfirmPassword(context.Background(), loginFrom("10.0.0.3"), "admin", rescuePassword); !errors.Is(err, ErrInvalid) {
			t.Errorf("confirm without the variable: %v", err)
		}
		// Started with it again: the old session does not come back; a login does.
		if err := r.start(rescuePassword); err != nil {
			t.Fatal(err)
		}
		if _, err := r.svc.Resolve(context.Background(), withSession(rec, "GET", "/")); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("an old session came back: %v", err)
		}
		if _, _, err := r.login("admin", rescuePassword); err != nil {
			t.Errorf("login again: %v", err)
		}
	}
}

// directoryAdmin turns alice of the test directory into a person named admin (the uid of her entry),
// who logs in by her mail address, as the filter of these tests allows.
func directoryAdmin(r *rescueRig) string {
	r.srv.SetAttr("uid=alice,"+ldaptest.PeopleBase, "uid", "admin")
	r.cfg.LDAP.UserFilter = "(mail=%s)"
	return "alice@example.org"
}

// A person of the directory named admin is not the rescue account, and the rescue account is not
// her: the name admin goes to the rescue while it is open (the directory is not asked for it), a
// person of that name who comes by another login is refused (the row is a local one), and a row of
// the directory under that name keeps the rescue closed.
func TestAPersonOfTheDirectoryNamedAdminIsNotTheRescueAccount(t *testing.T) {
	// Rescue closed: she is a person like any other, and the name in auth.super_admins, which
	// designates the local account, does not make her a super administrator.
	r := newRescueRig(t, "admin")
	mail := directoryAdmin(r)
	r.start("")
	got, rec, err := r.login(mail, ldaptest.AlicePassword)
	if err != nil || got.Name != "admin" || got.Role != RoleOperator || got.Rescue || got.Super {
		t.Fatalf("the person: %+v %v", got, err)
	}
	if me, err := r.svc.Resolve(context.Background(), withSession(rec, "GET", "/")); err != nil || me.Super || me.Rescue {
		t.Errorf("her session: %+v %v", me, err)
	}
	row, _ := r.st.User(context.Background(), "admin")
	if row.Source != SourceLDAP {
		t.Fatalf("her row: %+v", row)
	}

	// The variable is set, and the name belongs to her: the rescue stays closed, nothing is changed.
	if err := r.start(rescuePassword); err != nil {
		t.Fatal(err)
	}
	if r.svc.RescueOpen() || !strings.Contains(r.logs.String(), "NOT open") || r.audit("auth.rescue_refused") != 1 {
		t.Errorf("the rescue opened over a person of the directory:\n%s", r.logs.String())
	}
	if _, _, err := r.login("admin", rescuePassword); !errors.Is(err, ErrInvalid) {
		t.Errorf("the rescue password as the person's: %v", err)
	}
	row, _ = r.st.User(context.Background(), "admin")
	if row.Source != SourceLDAP || row.Password != "" {
		t.Errorf("her row was changed: %+v", row)
	}

	// The reverse: the rescue is open (no such row before), the person is refused by any name, and
	// the row stays the local one with its rights.
	r = newRescueRig(t, "admin")
	mail = directoryAdmin(r)
	if err := r.start(rescuePassword); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.login(mail, ldaptest.AlicePassword); !errors.Is(err, ErrInvalid) {
		t.Errorf("the person while the rescue is open: %v", err)
	}
	if _, _, err := r.login("admin", ldaptest.AlicePassword); !errors.Is(err, ErrInvalid) {
		t.Errorf("the person by the name admin: %v", err)
	}
	row, _ = r.st.User(context.Background(), "admin")
	if row.Source != SourceLocal {
		t.Errorf("the rescue row was taken over: %+v", row)
	}
	me, _, err := r.login("admin", rescuePassword)
	if err != nil || !me.Rescue || !me.Super {
		t.Errorf("the rescue: %+v %v", me, err)
	}
}
