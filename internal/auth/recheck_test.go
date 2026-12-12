package auth

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// recheckRig is a service on the test directory, with a clock to move, and the
// requests of the sessions and the tokens of the accounts that logged in.
type recheckRig struct {
	t        *testing.T
	srv      *ldaptest.Server
	svc      *Service
	st       *store.Store
	clk      *clock.Manual
	sessions map[string]*httptest.ResponseRecorder
	tokens   map[string]string
}

func newRecheckRig(t *testing.T, tune func(*config.LDAP)) *recheckRig {
	t.Helper()
	srv := ldaptest.Start(t)
	c := ldapConfig(srv)
	// carol, in a group that nothing else uses, is a reader too: the account that
	// the directory never touches.
	c.ReaderGroups = append(c.ReaderGroups, ldaptest.UnusedGroupDN)
	if tune != nil {
		tune(&c)
	}
	svc, st, clk := newTestService(t, ldapAuth(ModeLDAP, c))
	return &recheckRig{t: t, srv: srv, svc: svc, st: st, clk: clk, sessions: map[string]*httptest.ResponseRecorder{}, tokens: map[string]string{}}
}

// login logs the account in through the directory and gives it a personal token.
func (r *recheckRig) login(name, login, password string) {
	r.t.Helper()
	ctx := context.Background()
	rec := httptest.NewRecorder()
	if _, err := r.svc.Login(ctx, rec, loginFrom("10.0.0.1"), login, password); err != nil {
		r.t.Fatalf("login %s: %v", name, err)
	}
	raw, _, err := r.svc.CreateToken(ctx, name, "claude")
	if err != nil {
		r.t.Fatal(err)
	}
	r.sessions[name], r.tokens[name] = rec, raw
}

func (r *recheckRig) viaToken(s *Service, name string) (User, error) {
	req := httptest.NewRequest("POST", "/mcp", nil)
	req.Header.Set("Authorization", "Bearer "+r.tokens[name])
	return s.ResolveToken(context.Background(), req)
}

func (r *recheckRig) viaSession(s *Service, name string) (User, error) {
	return s.Resolve(context.Background(), withSession(r.sessions[name], http.MethodGet, "/"))
}

// open says whether the session and the token of the account still work.
func (r *recheckRig) open(name string) (session, token bool) {
	_, serr := r.viaSession(r.svc, name)
	_, terr := r.viaToken(r.svc, name)
	return serr == nil, terr == nil
}

// A directory account is checked in the directory again, at most every five
// minutes (and not before): a person who left it, or who is out of every group that
// gives a role, loses the sessions and the tokens, the stored role of a person
// who stays follows the groups, and an account the directory does not touch
// goes on.
func TestADirectoryAccountIsCheckedAgainAfterFiveMinutes(t *testing.T) {
	ctx := context.Background()
	r := newRecheckRig(t, nil)
	r.login("alice", "alice", ldaptest.AlicePassword)
	r.login("bob", "bob", ldaptest.BobPassword)
	r.login("carol", "carol", ldaptest.CarolPassword)

	// alice left; bob is out of the group of the readers.
	r.srv.Remove("uid=alice," + ldaptest.PeopleBase)
	r.srv.SetAttr(ldaptest.ReaderGroupDN, "member")

	// Within five minutes the directory is not asked: what was stored goes on.
	binds := len(r.srv.Binds())
	r.clk.Advance(4 * time.Minute)
	for _, name := range []string{"alice", "bob", "carol"} {
		if s, tk := r.open(name); !s || !tk {
			t.Errorf("%s, 4 minutes after the login: session %v, token %v", name, s, tk)
		}
	}
	if got := len(r.srv.Binds()); got != binds {
		t.Errorf("the directory was asked within five minutes: %d binds more", got-binds)
	}

	// Past it, the directory is asked, and both go.
	r.clk.Advance(2 * time.Minute)
	for _, name := range []string{"alice", "bob"} {
		if _, err := r.viaToken(r.svc, name); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("token of %s, six minutes after: %v", name, err)
		}
		if _, err := r.viaSession(r.svc, name); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("session of %s, six minutes after: %v", name, err)
		}
		if toks, err := r.st.Tokens(ctx, name); err != nil || len(toks) != 0 {
			t.Errorf("tokens of %s kept: %v %v", name, toks, err)
		}
		if _, err := r.st.SessionByHash(ctx, SessionHash(withSession(r.sessions[name], "GET", "/"))); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("session of %s kept in the store: %v", name, err)
		}
		if u, err := r.st.User(ctx, name); err != nil || u.Role != "none" {
			t.Errorf("stored account of %s: %+v %v", name, u, err)
		}
	}
	// carol was asked about too, and stays.
	if s, tk := r.open("carol"); !s || !tk {
		t.Errorf("carol, who did not move: session %v, token %v", s, tk)
	}
	if got := len(r.srv.Binds()); got == binds {
		t.Error("the directory was not asked after five minutes")
	}
	// The answer holds for five minutes more: no more questions.
	binds = len(r.srv.Binds())
	r.clk.Advance(3 * time.Minute)
	r.open("carol")
	if got := len(r.srv.Binds()); got != binds {
		t.Errorf("asked again after 3 minutes: %d binds more", got-binds)
	}
	// A refused account who comes back with the groups gets a new account state.
	r.srv.SetAttr(ldaptest.ReaderGroupDN, "member", "UID=bob, ou=People, dc=example, dc=org")
	r.login("bob", "bob", ldaptest.BobPassword)
	if s, tk := r.open("bob"); !s || !tk {
		t.Errorf("bob back in his group: session %v, token %v", s, tk)
	}
}

// The role stored for a person who stays follows the directory: lower or higher,
// on the global role and on the clusters that have groups of their own. A service
// that has just started has no memory of any check: it asks at once.
func TestADirectoryRoleIsRefreshedAfterFiveMinutes(t *testing.T) {
	ctx := context.Background()
	r := newRecheckRig(t, nil)
	clusters := []config.Cluster{{ID: "a", Access: access([]string{ldaptest.ReaderGroupDN}, nil)}}
	r.svc.SetClusters(clusters)
	r.login("alice", "alice", ldaptest.AlicePassword)
	if u, err := r.viaToken(r.svc, "alice"); err != nil || u.Role != RoleOperator || u.RoleOn("a") != RoleNone {
		t.Fatalf("alice at the login: %+v %v", u, err)
	}

	// alice goes from the operators to the readers, which are operators of a.
	r.srv.SetAttr(ldaptest.OperatorGroupDN, "member")
	r.srv.SetAttr(ldaptest.ReaderGroupDN, "member", "uid=alice,"+ldaptest.PeopleBase)

	r.clk.Advance(4 * time.Minute)
	if u, err := r.viaToken(r.svc, "alice"); err != nil || u.Role != RoleOperator {
		t.Errorf("token, 4 minutes after: %+v %v", u, err)
	}
	r.clk.Advance(2 * time.Minute)
	u, err := r.viaToken(r.svc, "alice")
	if err != nil || u.Role != RoleReader || u.RoleOn("a") != RoleOperator {
		t.Errorf("token, 6 minutes after: %+v %v", u, err)
	}
	su, err := r.viaSession(r.svc, "alice")
	if err != nil || su.Role != RoleReader || su.RoleOn("a") != RoleOperator {
		t.Errorf("session, 6 minutes after: %+v %v", su, err)
	}
	if rec, _ := r.st.User(ctx, "alice"); rec.Role != "reader" {
		t.Errorf("stored role: %+v", rec)
	}
	if got, _ := r.st.UserClusterRoles(ctx, "alice"); got["a"] != "operator" {
		t.Errorf("stored roles on the clusters: %v", got)
	}

	// Back among the operators: a service that has just started asks at once.
	r.srv.SetAttr(ldaptest.OperatorGroupDN, "member", "uid=alice,"+ldaptest.PeopleBase)
	r.srv.SetAttr(ldaptest.ReaderGroupDN, "member")
	fresh := New(r.svc.cfg, r.st, r.clk, discardLog(), false)
	fresh.SetClusters(clusters)
	if u, err := r.viaToken(fresh, "alice"); err != nil || u.Role != RoleOperator || u.RoleOn("a") != RoleNone {
		t.Errorf("after a restart: %+v %v", u, err)
	}
}

// With nothing to tell the account from the typed name, the check finds the
// person by the user attribute: a filter on the mail (the login is the mail,
// the account the uid) does not make the account vanish.
func TestADirectoryAccountLoggedInByMailIsStillFound(t *testing.T) {
	r := newRecheckRig(t, func(c *config.LDAP) { c.UserFilter = "(mail=%s)" })
	r.login("alice", "alice@example.org", ldaptest.AlicePassword)
	r.clk.Advance(6 * time.Minute)
	if s, tk := r.open("alice"); !s || !tk {
		t.Errorf("alice, six minutes after a login by her mail: session %v, token %v", s, tk)
	}
}

// The check applies the fixed part of user_filter: a person who is still in the
// directory but out of the filter (an account turned off) loses the sessions and
// the tokens, as a login would be refused. The person is still found by the user
// attribute, which is not the login.
func TestADirectoryAccountOutOfTheUserFilterLosesItsSessions(t *testing.T) {
	r := newRecheckRig(t, func(c *config.LDAP) { c.UserFilter = "(&(uid=%s)(objectclass=inetOrgPerson))" })
	r.login("alice", "alice", ldaptest.AlicePassword)
	r.login("bob", "bob", ldaptest.BobPassword)
	r.srv.SetAttr("uid=alice,"+ldaptest.PeopleBase, "objectclass", "disabledPerson")

	r.clk.Advance(6 * time.Minute)
	if s, tk := r.open("alice"); s || tk {
		t.Errorf("alice, out of the filter, six minutes after: session %v, token %v", s, tk)
	}
	if s, tk := r.open("bob"); !s || !tk {
		t.Errorf("bob, still in the filter: session %v, token %v", s, tk)
	}
}

// A filter with the login in a substring cannot be turned into a search by the
// user attribute: it is refused when the configuration is read, not taken for a
// directory that is down.
func TestLDAPLookupRefusesAFilterItCannotApply(t *testing.T) {
	srv := ldaptest.Start(t)
	c := ldapConfig(srv)
	if res, err := ldapLookup(c, "alice"); err != nil || res.Name != "alice" {
		t.Fatalf("alice: %+v %v", res, err)
	}
	c.UserFilter = "(uid=%s*)"
	if _, err := ldapLookup(c, "alice"); err == nil || errors.Is(err, ErrUnavailable) {
		t.Errorf("a filter that cannot be applied: %v, want an error that is not ErrUnavailable", err)
	}
}

// cutDirectory points the service at a listener that takes the connections and
// drops them: the directory does not answer. It counts the tries; the returned
// function brings the directory back.
func (r *recheckRig) cutDirectory(svcs ...*Service) (tries *atomic.Int32, restore func()) {
	r.t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { ln.Close() })
	tries = new(atomic.Int32)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			tries.Add(1)
			c.Close()
		}
	}()
	if len(svcs) == 0 {
		svcs = []*Service{r.svc}
	}
	good := svcs[0].cfg.LDAP.URL
	for _, s := range svcs {
		s.cfg.LDAP.URL = "ldaps://" + ln.Addr().String()
	}
	return tries, func() {
		for _, s := range svcs {
			s.cfg.LDAP.URL = good
		}
	}
}

// A directory that does not answer leaves the last role for an hour after the
// last answer, and the directory is tried again five minutes after, not at every
// request. Past the hour the account is refused (401) but nothing is removed: the
// access is back as soon as the directory answers, and an account that it then
// says gone loses its sessions and its tokens.
func TestADirectoryOutageKeepsTheLastRoleForAnHour(t *testing.T) {
	ctx := context.Background()
	r := newRecheckRig(t, nil)
	r.login("alice", "alice", ldaptest.AlicePassword)
	tries, restore := r.cutDirectory()

	step := func(after time.Duration, wantTries int32) {
		t.Helper()
		r.clk.Advance(after)
		if s, tk := r.open("alice"); !s || !tk {
			t.Errorf("alice, directory down: session %v, token %v", s, tk)
		}
		if got := tries.Load(); got != wantTries {
			t.Errorf("after %v: %d tries of the directory, want %d", after, got, wantTries)
		}
	}
	// The login was the last answer: 5 minutes later the directory is tried.
	step(5*time.Minute, 1)  // due: tried, no answer
	step(4*time.Minute, 1)  // 4 minutes later: not again
	step(2*time.Minute, 2)  // 6 minutes later: tried again
	step(48*time.Minute, 3) // 59 minutes after the last answer: still served
	if u, err := r.st.User(ctx, "alice"); err != nil || u.Role != "operator" {
		t.Errorf("stored role: %+v %v", u, err)
	}

	// 61 minutes after the last answer: refused, and nothing removed.
	r.clk.Advance(2 * time.Minute)
	if _, err := r.viaToken(r.svc, "alice"); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("token, 61 minutes without the directory: %v", err)
	}
	if _, err := r.viaSession(r.svc, "alice"); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("session, 61 minutes without the directory: %v", err)
	}
	if toks, err := r.st.Tokens(ctx, "alice"); err != nil || len(toks) != 1 {
		t.Errorf("tokens after the refusal: %v %v", toks, err)
	}
	if _, err := r.st.SessionByHash(ctx, SessionHash(withSession(r.sessions["alice"], "GET", "/"))); err != nil {
		t.Errorf("session after the refusal: %v", err)
	}
	if u, err := r.st.User(ctx, "alice"); err != nil || u.Role != "operator" {
		t.Errorf("stored role after the refusal: %+v %v", u, err)
	}

	// The directory is back: the access too, at the next try.
	restore()
	r.clk.Advance(5 * time.Minute)
	if s, tk := r.open("alice"); !s || !tk {
		t.Errorf("directory back: session %v, token %v", s, tk)
	}

	// And a person it no longer has loses everything, five minutes after.
	r.srv.Remove("uid=alice," + ldaptest.PeopleBase)
	r.clk.Advance(5 * time.Minute)
	if _, err := r.viaToken(r.svc, "alice"); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("directory back, alice gone: %v", err)
	}
	if toks, err := r.st.Tokens(ctx, "alice"); err != nil || len(toks) != 0 {
		t.Errorf("tokens of a person gone: %v %v", toks, err)
	}
}

// A service that has just started knows no answer of the directory: with the
// directory down it refuses (401, nothing removed) until the first answer.
func TestARestartWithTheDirectoryDownRefusesUntilItAnswers(t *testing.T) {
	ctx := context.Background()
	r := newRecheckRig(t, nil)
	r.login("alice", "alice", ldaptest.AlicePassword)

	fresh := New(r.svc.cfg, r.st, r.clk, discardLog(), false)
	tries, restore := r.cutDirectory(fresh)
	if _, err := r.viaToken(fresh, "alice"); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("token after a restart, directory down: %v", err)
	}
	if _, err := r.viaSession(fresh, "alice"); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("session after a restart, directory down: %v", err)
	}
	if got := tries.Load(); got != 1 {
		t.Errorf("%d tries of the directory, want 1", got)
	}
	if toks, err := r.st.Tokens(ctx, "alice"); err != nil || len(toks) != 1 {
		t.Errorf("tokens after the refusal: %v %v", toks, err)
	}

	// Back: the next try, five minutes after the first, gives the access.
	restore()
	r.clk.Advance(5 * time.Minute)
	if _, err := r.viaToken(fresh, "alice"); err != nil {
		t.Errorf("token, directory back: %v", err)
	}
	if _, err := r.viaSession(fresh, "alice"); err != nil {
		t.Errorf("session, directory back: %v", err)
	}
}

// Only the directory accounts are asked about: the local ones never reach it.
func TestALocalAccountIsNeverCheckedInTheDirectory(t *testing.T) {
	ctx := context.Background()
	svc, st, clk := newTestService(t, authConfig(ModeLocal))
	svc.cfg.LDAP.URL = "ldaps://127.0.0.1:1"
	addLocal(t, st, "root", RoleOperator, "a-long-enough-pw")
	raw, _, err := svc.CreateToken(ctx, "root", "claude")
	if err != nil {
		t.Fatal(err)
	}
	clk.Advance(48 * time.Hour)
	req := httptest.NewRequest("POST", "/mcp", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	if u, err := svc.ResolveToken(ctx, req); err != nil || u.Role != RoleOperator {
		t.Errorf("local token: %+v %v", u, err)
	}
}

// The lookup asks the directory about an account with the service account only:
// no bind as the person, whatever their password; the roles are those of their
// groups; a person the directory does not have is refused, and a directory that
// does not answer is unavailable.
func TestLDAPLookupBindsNoUser(t *testing.T) {
	srv := ldaptest.Start(t)
	c := ldapConfig(srv)
	res, err := ldapLookup(c, "alice")
	if err != nil || res.Role != RoleOperator || res.Name != "alice" {
		t.Fatalf("alice: %+v %v", res, err)
	}
	if res, err := ldapLookup(c, "carol"); !errors.Is(err, errNoGlobalRole) || len(res.Groups) != 1 {
		t.Errorf("carol, in no group that gives a role: %+v %v", res, err)
	}
	if _, err := ldapLookup(c, "nobody"); !errors.Is(err, ErrInvalid) || errors.Is(err, errNoGlobalRole) {
		t.Errorf("an account the directory does not have: %v", err)
	}
	if _, err := ldapLookup(c, ""); !errors.Is(err, ErrInvalid) {
		t.Errorf("a blank name: %v", err)
	}
	for _, b := range srv.Binds() {
		if b != ldaptest.ServiceDN+":ok" {
			t.Errorf("a bind that is not the service account's: %s", b)
		}
	}
	c.URL = "ldaps://127.0.0.1:1"
	if _, err := ldapLookup(c, "alice"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("directory down: %v", err)
	}
}

// A %s that is not the value of a plain equality turns into a literal * in the
// search of the check (go-ldap reads a wildcard behind "=" only): the account
// would never be found. It is a filter that cannot be applied, not an unknown
// account nor a directory that is down.
func TestLDAPLookupRefusesAPercentSBehindAnotherOperator(t *testing.T) {
	srv := ldaptest.Start(t)
	c := ldapConfig(srv)
	for _, f := range []string{"(uid>=%s)", "(uid<=%s)", "(uid~=%s)", "(uid:caseExactMatch:=%s)", "(&(objectclass=inetOrgPerson)(uid>=%s))"} {
		c.UserFilter = f
		if _, err := ldapLookup(c, "alice"); !errors.Is(err, errUserFilter) {
			t.Errorf("%s: %v, want errUserFilter", f, err)
		}
	}
}
