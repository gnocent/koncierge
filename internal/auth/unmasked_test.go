package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/config"
)

const bobMember = "UID=bob, ou=People, dc=example, dc=org"

func exempt(groups []string, users ...string) config.Masking {
	return config.Masking{Exempt: config.MaskExempt{Groups: groups, Users: users}}
}

// aliceInReaders puts alice (operator) in the readers group too, which the tests
// use as the group of the exemption: leaving it changes her exemption, not her role.
func aliceInReaders(r *recheckRig) {
	r.srv.SetAttr(ldaptest.ReaderGroupDN, "member", bobMember, "uid=alice,"+ldaptest.PeopleBase)
}

func (r *recheckRig) unmasked(name string) bool {
	r.t.Helper()
	s, err := r.viaSession(r.svc, name)
	if err != nil {
		r.t.Fatalf("session of %s: %v", name, err)
	}
	tk, err := r.viaToken(r.svc, name)
	if err != nil {
		r.t.Fatalf("token of %s: %v", name, err)
	}
	if s.Unmasked != tk.Unmasked {
		r.t.Errorf("%s: session says %v, token %v", name, s.Unmasked, tk.Unmasked)
	}
	return s.Unmasked
}

// A member of a group of masking.exempt.groups reads in the clear, at the login
// and through the session and the token; the others do not. The groups are
// compared as DNs (case and spacing), like those of access.
func TestAMemberOfAnExemptGroupIsUnmasked(t *testing.T) {
	r := newRecheckRig(t, nil)
	r.svc.SetMasking(exempt([]string{"CN=Kafka-Readers, ou=groups, dc=example, dc=org"}))
	aliceInReaders(r)
	rec := httptest.NewRecorder()
	u, err := r.svc.Login(context.Background(), rec, loginFrom("10.0.0.1"), "alice", ldaptest.AlicePassword)
	if err != nil || !u.Unmasked {
		t.Fatalf("login of a member of the group: %+v %v", u, err)
	}
	r.login("alice", "alice", ldaptest.AlicePassword)
	r.login("carol", "carol", ldaptest.CarolPassword)
	if !r.unmasked("alice") {
		t.Error("alice, member of the exempt group, is masked")
	}
	if r.unmasked("carol") {
		t.Error("carol, in no exempt group, is unmasked")
	}
	if rec, err := r.st.User(context.Background(), "alice"); err != nil || !rec.Unmasked {
		t.Errorf("stored account of alice: %+v %v", rec, err)
	}
}

// The exemption follows the role: it is read again every five minutes, a person
// taken out of the group loses it then (and keeps her role), and through an
// outage of the directory it stands for the hour of grace, like the role.
func TestTheExemptionIsCheckedAgainWithTheRole(t *testing.T) {
	r := newRecheckRig(t, nil)
	r.svc.SetMasking(exempt([]string{ldaptest.ReaderGroupDN}))
	aliceInReaders(r)
	r.login("alice", "alice", ldaptest.AlicePassword)
	if !r.unmasked("alice") {
		t.Fatal("alice is masked at the login")
	}

	r.srv.SetAttr(ldaptest.ReaderGroupDN, "member", bobMember)
	r.clk.Advance(4 * time.Minute)
	if !r.unmasked("alice") {
		t.Error("the exemption went before the five minutes")
	}
	r.clk.Advance(2 * time.Minute)
	if r.unmasked("alice") {
		t.Error("alice, out of the group for six minutes, is still unmasked")
	}
	u, _ := r.viaToken(r.svc, "alice")
	if u.Role != RoleOperator {
		t.Errorf("alice lost her role with the exemption: %+v", u)
	}
	if rec, _ := r.st.User(context.Background(), "alice"); rec.Unmasked {
		t.Errorf("the account still says unmasked: %+v", rec)
	}

	// Back in the group, then the directory goes down: the exemption stands for
	// the hour after the last answer, and no longer than the access itself.
	aliceInReaders(r)
	r.clk.Advance(5 * time.Minute)
	if !r.unmasked("alice") {
		t.Fatal("alice, back in the group, is masked")
	}
	r.srv.SetAttr(ldaptest.ReaderGroupDN, "member", bobMember)
	_, restore := r.cutDirectory()
	r.clk.Advance(30 * time.Minute)
	if !r.unmasked("alice") {
		t.Error("the exemption went during the grace of the outage")
	}
	r.clk.Advance(31 * time.Minute)
	if _, err := r.viaToken(r.svc, "alice"); err == nil {
		t.Error("served past the grace of the outage")
	}
	restore()
	r.clk.Advance(5 * time.Minute)
	if r.unmasked("alice") {
		t.Error("directory back: alice is still unmasked")
	}
}

// A change of the configuration, at a restart, is taken at once: a group that no
// longer exempts is not served from the base (the service asks the directory
// again after a start), and a name taken off the list exempts no more, whatever
// the account of the base says.
func TestARestartTakesTheNewExemptionList(t *testing.T) {
	r := newRecheckRig(t, nil)
	r.svc.SetMasking(exempt([]string{ldaptest.UnusedGroupDN}, "bob"))
	r.login("bob", "bob", ldaptest.BobPassword)
	r.login("carol", "carol", ldaptest.CarolPassword)
	if !r.unmasked("bob") || !r.unmasked("carol") {
		t.Fatal("bob (named) and carol (group) must be unmasked")
	}
	if rec, _ := r.st.User(context.Background(), "carol"); !rec.Unmasked {
		t.Fatalf("carol is not stored as unmasked: %+v", rec)
	}
	if rec, _ := r.st.User(context.Background(), "bob"); rec.Unmasked {
		t.Fatalf("a named account is stored as unmasked: %+v", rec)
	}

	fresh := New(r.svc.cfg, r.st, r.clk, discardLog(), false)
	fresh.SetClusters(nil)
	fresh.SetMasking(exempt(nil))
	for _, name := range []string{"bob", "carol"} {
		if u, err := r.viaToken(fresh, name); err != nil || u.Unmasked {
			t.Errorf("%s after a restart without the exemption: %+v %v", name, u, err)
		}
	}
	// And one that keeps the name only exempts the name.
	named := New(r.svc.cfg, r.st, r.clk, discardLog(), false)
	named.SetMasking(exempt(nil, "BOB"))
	if u, err := r.viaToken(named, "bob"); err != nil || !u.Unmasked {
		t.Errorf("bob, named in another case: %+v %v", u, err)
	}
}

// A local account is exempted by its name only, whatever the groups say; the
// token of an exempted account carries the exemption; a name taken off the list
// exempts no more after a restart.
func TestALocalAccountIsUnmaskedByItsName(t *testing.T) {
	ctx := context.Background()
	svc, st, clk := newTestService(t, authConfig(ModeLocal))
	svc.SetMasking(exempt([]string{ldaptest.OperatorGroupDN}, "Alice"))
	addLocal(t, st, "alice", RoleReader, "alice password 1")
	addLocal(t, st, "bob", RoleOperator, "bob password 1")

	login := func(s *Service, name, pw string) (User, *httptest.ResponseRecorder) {
		t.Helper()
		rec := httptest.NewRecorder()
		u, err := s.Login(ctx, rec, loginFrom("10.0.0.1"), name, pw)
		if err != nil {
			t.Fatalf("login %s: %v", name, err)
		}
		return u, rec
	}
	au, arec := login(svc, "alice", "alice password 1")
	bu, _ := login(svc, "bob", "bob password 1")
	if !au.Unmasked || bu.Unmasked {
		t.Errorf("at the login: alice %v, bob %v", au.Unmasked, bu.Unmasked)
	}
	su, err := svc.Resolve(ctx, withSession(arec, http.MethodGet, "/"))
	if err != nil || !su.Unmasked {
		t.Errorf("session of alice: %+v %v", su, err)
	}
	raw, _, err := svc.CreateToken(ctx, "alice", "claude")
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/mcp", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	if tu, err := svc.ResolveToken(ctx, req); err != nil || !tu.Unmasked {
		t.Errorf("token of alice: %+v %v", tu, err)
	}

	// Restart without the name.
	fresh := New(svc.cfg, st, clk, discardLog(), false)
	fresh.SetMasking(exempt([]string{ldaptest.OperatorGroupDN}))
	if su, err := fresh.Resolve(ctx, withSession(arec, http.MethodGet, "/")); err != nil || su.Unmasked {
		t.Errorf("session of alice after the name was taken off: %+v %v", su, err)
	}
	if tu, err := fresh.ResolveToken(ctx, req); err != nil || tu.Unmasked {
		t.Errorf("token of alice after the name was taken off: %+v %v", tu, err)
	}
}

// Nobody is exempted without authentication, not even the account called
// anonymous.
func TestAnonymousIsNeverUnmasked(t *testing.T) {
	if Anonymous().Unmasked {
		t.Error("Anonymous() is unmasked")
	}
	svc, _, _ := newTestService(t, authConfig(ModeNone))
	svc.SetMasking(exempt([]string{ldaptest.OperatorGroupDN}, "anonymous"))
	u, err := svc.Resolve(context.Background(), httptest.NewRequest("GET", "/", nil))
	if err != nil || u.Unmasked || !u.NoAuth {
		t.Errorf("mode none: %+v %v", u, err)
	}
	req := httptest.NewRequest("POST", "/mcp", nil)
	if u, err := svc.ResolveToken(context.Background(), req); err != nil || u.Unmasked {
		t.Errorf("mode none, token: %+v %v", u, err)
	}
}
