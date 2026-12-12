package auth

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

func TestRoleOnAndOperates(t *testing.T) {
	u := User{Name: "alice", Role: RoleReader, Clusters: map[string]Role{"a": RoleOperator, "c": RoleNone}}
	for cluster, want := range map[string]Role{"a": RoleOperator, "b": RoleReader, "c": RoleNone, "unknown": RoleReader} {
		if got := u.RoleOn(cluster); got != want {
			t.Errorf("role on %s: %q, want %q", cluster, got, want)
		}
	}
	for name, tc := range map[string]struct {
		u    User
		want bool
	}{
		"global operator":              {User{Role: RoleOperator}, true},
		"global operator, cut short":   {User{Role: RoleOperator, Clusters: map[string]Role{"a": RoleReader}}, true},
		"operator of one cluster only": {User{Clusters: map[string]Role{"a": RoleReader, "b": RoleOperator}}, true},
		"reader":                       {User{Role: RoleReader, Clusters: map[string]Role{"a": RoleReader}}, false},
		"nothing":                      {User{}, false},
		"anonymous":                    {Anonymous(), true},
	} {
		if got := tc.u.Operates(); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	if anon := Anonymous(); anon.RoleOn("any") != RoleOperator {
		t.Errorf("anonymous: %q", anon.RoleOn("any"))
	}
}

func TestParseRole(t *testing.T) {
	for in, want := range map[string]struct {
		role Role
		ok   bool
	}{
		"reader": {RoleReader, true}, "operator": {RoleOperator, true}, "none": {RoleNone, true},
		"": {RoleNone, false}, "admin": {RoleNone, false}, "Reader": {RoleNone, false},
	} {
		if role, ok := ParseRole(in); role != want.role || ok != want.ok {
			t.Errorf("%q: %q %v", in, role, ok)
		}
	}
	for _, r := range []Role{RoleReader, RoleOperator, RoleNone} {
		if back, ok := ParseRole(RoleName(r)); !ok || back != r {
			t.Errorf("%q: spelled %q, read %q %v", r, RoleName(r), back, ok)
		}
	}
}

// resolved logs in and gives the caller of a request with the session.
func resolved(t *testing.T, svc *Service, name, password string) (User, *httptest.ResponseRecorder) {
	t.Helper()
	ctx := context.Background()
	rec := httptest.NewRecorder()
	if _, err := svc.Login(ctx, rec, loginFrom("10.0.0.1"), name, password); err != nil {
		t.Fatalf("login %s: %v", name, err)
	}
	u, err := svc.Resolve(ctx, withSession(rec, "GET", "/"))
	if err != nil {
		t.Fatalf("resolve %s: %v", name, err)
	}
	return u, rec
}

// A local account has a global role, none included, and the roles that were set
// for it on some clusters: the session and the personal tokens carry them, and
// the tokens follow a change.
func TestLocalAccountRolesOnClusters(t *testing.T) {
	ctx := context.Background()
	svc, st, _ := newTestService(t, authConfig(ModeLocal))
	h, err := HashPassword("a-long-enough-pw")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateUser(ctx, store.User{Name: "alice", Role: "none", Source: SourceLocal, Password: h,
		Clusters: map[string]string{"a": "operator", "b": "reader", "c": "none"}}); err != nil {
		t.Fatal(err)
	}
	u, rec := resolved(t, svc, "alice", "a-long-enough-pw")
	if u.Role != RoleNone || u.RoleOn("a") != RoleOperator || u.RoleOn("b") != RoleReader || u.RoleOn("c") != RoleNone || u.RoleOn("d") != RoleNone || u.CSRF == "" {
		t.Errorf("session: %+v", u)
	}
	// The login itself answers with the same.
	login, err := svc.Login(ctx, httptest.NewRecorder(), loginFrom("10.0.0.2"), "alice", "a-long-enough-pw")
	if err != nil || !maps.Equal(login.Clusters, u.Clusters) || login.Role != RoleNone || login.Name != "alice" {
		t.Errorf("login: %+v %v", login, err)
	}
	// A token follows what the account is worth now.
	raw, _, err := svc.CreateToken(ctx, "alice", "claude")
	if err != nil {
		t.Fatal(err)
	}
	bearer := func() *http.Request {
		r := httptest.NewRequest("POST", "/mcp", nil)
		r.Header.Set("Authorization", "Bearer "+raw)
		return r
	}
	tu, err := svc.ResolveToken(ctx, bearer())
	if err != nil || tu.RoleOn("a") != RoleOperator || tu.RoleOn("b") != RoleReader || tu.RoleOn("c") != RoleNone || tu.CSRF != "" {
		t.Fatalf("token: %+v %v", tu, err)
	}
	if err := st.UpdateUserRoles(ctx, "alice", "reader", map[string]string{"a": "reader", "b": "none"}); err != nil {
		t.Fatal(err)
	}
	tu, err = svc.ResolveToken(ctx, bearer())
	if err != nil || tu.Role != RoleReader || tu.RoleOn("a") != RoleReader || tu.RoleOn("b") != RoleNone || tu.RoleOn("c") != RoleReader {
		t.Errorf("token after the change: %+v %v", tu, err)
	}
	if su, err := svc.Resolve(ctx, withSession(rec, "GET", "/")); err != nil || su.RoleOn("a") != RoleReader || su.RoleOn("b") != RoleNone {
		t.Errorf("session after the change: %+v %v", su, err)
	}
	// A spelling that the program does not know is no role: never more than that.
	if err := st.UpdateUserRoles(ctx, "alice", "operator", map[string]string{"a": "admin"}); err != nil {
		t.Fatal(err)
	}
	if su, err := svc.Resolve(ctx, withSession(rec, "GET", "/")); err != nil || su.RoleOn("a") != RoleNone || su.RoleOn("b") != RoleOperator {
		t.Errorf("unknown spelling: %+v %v", su, err)
	}
	// The roles of the other accounts are theirs.
	addLocal(t, st, "bob", RoleReader, "a-long-enough-pw")
	if bu, _ := resolved(t, svc, "bob", "a-long-enough-pw"); bu.Clusters != nil || bu.RoleOn("a") != RoleReader {
		t.Errorf("bob: %+v", bu)
	}
}

// ldapRolesService is a service on the test directory, for the clusters given
// and the global groups of readers.
func ldapRolesService(t *testing.T, srv *ldaptest.Server, clusters []config.Cluster, global ...string) (*Service, *store.Store) {
	t.Helper()
	c := ldapConfig(srv)
	c.OperatorGroups, c.ReaderGroups = nil, global
	svc, st, _ := newTestService(t, ldapAuth(ModeLDAP, c))
	svc.SetClusters(clusters)
	return svc, st
}

func access(operators, readers []string) *config.Access {
	return &config.Access{OperatorGroups: operators, ReaderGroups: readers}
}

func TestLDAPRolesOnClusters(t *testing.T) {
	ctx := context.Background()
	srv := ldaptest.Start(t)
	clusters := []config.Cluster{
		{ID: "a", Access: access([]string{ldaptest.OperatorGroupDN}, nil)},
		{ID: "b", Access: access(nil, []string{ldaptest.OperatorGroupDN})},
		{ID: "c", Access: access([]string{ldaptest.UnusedGroupDN}, nil)},
		{ID: "d"},
	}
	svc, st := ldapRolesService(t, srv, clusters, ldaptest.ReaderGroupDN)

	// alice: operator of a, reader of b, nothing of c, and nothing of d, which
	// has the global roles and she is in none of those groups.
	alice, aliceSession := resolved(t, svc, "alice", ldaptest.AlicePassword)
	if alice.Role != RoleNone || alice.RoleOn("a") != RoleOperator || alice.RoleOn("b") != RoleReader || alice.RoleOn("c") != RoleNone || alice.RoleOn("d") != RoleNone {
		t.Errorf("alice: %+v", alice)
	}
	if got, _ := st.UserClusterRoles(ctx, "alice"); !maps.Equal(got, map[string]string{"a": "operator", "b": "reader", "c": "none"}) {
		t.Errorf("roles stored for alice: %v", got)
	}
	if rec, _ := st.User(ctx, "alice"); rec.Role != "none" || rec.Source != SourceLDAP {
		t.Errorf("alice: %+v", rec)
	}
	// bob: reader of d, the global role; the clusters with groups of their own
	// ignore it.
	bob, _ := resolved(t, svc, "bob", ldaptest.BobPassword)
	if bob.Role != RoleReader || bob.RoleOn("a") != RoleNone || bob.RoleOn("b") != RoleNone || bob.RoleOn("c") != RoleNone || bob.RoleOn("d") != RoleReader {
		t.Errorf("bob: %+v", bob)
	}
	// carol: in a group of c only, which is enough to come in.
	carol, _ := resolved(t, svc, "carol", ldaptest.CarolPassword)
	if carol.Role != RoleNone || carol.RoleOn("c") != RoleOperator || carol.RoleOn("a") != RoleNone {
		t.Errorf("carol: %+v", carol)
	}
	// dave is in no group at all: refused, and not recorded.
	if _, err := svc.Login(ctx, httptest.NewRecorder(), loginFrom("10.0.0.1"), "dave", ldaptest.DavePassword); !errors.Is(err, ErrInvalid) {
		t.Errorf("dave: %v", err)
	}
	if _, err := st.User(ctx, "dave"); !errors.Is(err, store.ErrNotFound) {
		t.Error("a refused user was recorded")
	}
	// A person who is in none of the groups of the clusters and of auth.ldap is
	// refused as before.
	plain, _ := ldapRolesService(t, srv, []config.Cluster{{ID: "a", Access: access([]string{ldaptest.OperatorGroupDN}, nil)}}, ldaptest.ReaderGroupDN)
	if _, err := plain.Login(ctx, httptest.NewRecorder(), loginFrom("10.0.0.1"), "carol", ldaptest.CarolPassword); !errors.Is(err, ErrInvalid) {
		t.Errorf("carol, with nothing for her: %v", err)
	}

	// The same groups again: the sessions stay.
	if _, err := svc.Login(ctx, httptest.NewRecorder(), loginFrom("10.0.0.3"), "alice", ldaptest.AlicePassword); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Resolve(ctx, withSession(aliceSession, "GET", "/")); err != nil {
		t.Errorf("session of alice after a login that changes nothing: %v", err)
	}

	// A token follows the roles of its account.
	raw, _, err := svc.CreateToken(ctx, "alice", "claude")
	if err != nil {
		t.Fatal(err)
	}
	token := func(s *Service) (User, error) {
		r := httptest.NewRequest("POST", "/mcp", nil)
		r.Header.Set("Authorization", "Bearer "+raw)
		return s.ResolveToken(ctx, r)
	}
	if tu, err := token(svc); err != nil || tu.RoleOn("a") != RoleOperator || tu.RoleOn("c") != RoleNone {
		t.Errorf("token of alice: %+v %v", tu, err)
	}

	// The groups of the clusters change: alice, now reader of a, is logged out
	// of her old sessions, and the token follows. The new cluster e, which
	// nobody has logged in since it got its groups, is none for everybody.
	changed := []config.Cluster{
		{ID: "a", Access: access(nil, []string{ldaptest.OperatorGroupDN})},
		{ID: "b", Access: access(nil, []string{ldaptest.OperatorGroupDN})},
		{ID: "c", Access: access([]string{ldaptest.UnusedGroupDN}, nil)},
		{ID: "d"},
		{ID: "e", Access: access([]string{ldaptest.OperatorGroupDN}, nil)},
	}
	svc.SetClusters(changed)
	if bu, err := svc.Resolve(ctx, withSession(aliceSession, "GET", "/")); err != nil || bu.RoleOn("e") != RoleNone || bu.RoleOn("a") != RoleOperator {
		t.Errorf("session of alice before she logs in again: %+v %v", bu, err)
	}
	if tu, err := token(svc); err != nil || tu.RoleOn("e") != RoleNone {
		t.Errorf("token of alice before she logs in again: %+v %v", tu, err)
	}
	again, againSession := resolved(t, svc, "alice", ldaptest.AlicePassword)
	if again.RoleOn("a") != RoleReader || again.RoleOn("e") != RoleOperator {
		t.Errorf("alice again: %+v", again)
	}
	if _, err := svc.Resolve(ctx, withSession(aliceSession, "GET", "/")); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("session of the old roles still open: %v", err)
	}
	if _, err := svc.Resolve(ctx, withSession(againSession, "GET", "/")); err != nil {
		t.Errorf("new session: %v", err)
	}
	if tu, err := token(svc); err != nil || tu.RoleOn("a") != RoleReader || tu.RoleOn("e") != RoleOperator {
		t.Errorf("token after the change: %+v %v", tu, err)
	}
	// A cluster that loses its groups goes back to the global role (none for alice).
	svc.SetClusters(changed[:1])
	if tu, err := token(svc); err != nil || tu.RoleOn("b") != RoleNone || tu.RoleOn("e") != RoleNone || tu.RoleOn("a") != RoleReader {
		t.Errorf("token after the groups of b and e went: %+v %v", tu, err)
	}
}
