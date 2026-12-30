package auth

import (
	"context"
	"errors"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	ber "github.com/go-asn1-ber/asn1-ber"
	"github.com/go-ldap/ldap/v3"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// ldapConfig is the configuration of the test directory, as the config
// package leaves it after defaults and secret reading.
func ldapConfig(s *ldaptest.Server) config.LDAP {
	return config.LDAP{
		URL:                  s.URL,
		CAFile:               s.CAFile,
		BindDN:               ldaptest.ServiceDN,
		BindPassword:         ldaptest.ServicePass,
		UserBaseDN:           ldaptest.PeopleBase,
		UserFilter:           "(uid=%s)",
		UserAttribute:        "uid",
		GroupBaseDN:          ldaptest.GroupBase,
		GroupMemberAttribute: "member",
		OperatorGroups:       []string{ldaptest.OperatorGroupDN},
		ReaderGroups:         []string{strings.ToUpper(ldaptest.ReaderGroupDN)},
	}
}

func ldapAuth(mode string, c config.LDAP) config.Auth {
	a := authConfig(mode)
	a.LDAP = c
	return a
}

func TestLDAPAuthenticate(t *testing.T) {
	srv := ldaptest.Start(t)
	c := ldapConfig(srv)
	uniq := c // groupOfUniqueNames: dave's group
	uniq.GroupMemberAttribute, uniq.ReaderGroups = "uniqueMember", []string{ldaptest.ViewerGroupDN}
	for _, tc := range []struct {
		c          config.LDAP
		user, pw   string
		role       Role
		dn, groups string
	}{
		{c, "alice", ldaptest.AlicePassword, RoleOperator, "uid=alice," + ldaptest.PeopleBase, ldaptest.OperatorGroupDN},
		{c, "bob", ldaptest.BobPassword, RoleReader, "uid=bob," + ldaptest.PeopleBase, ldaptest.ReaderGroupDN}, // DN spelled differently, group in upper case in the config
		{uniq, "dave", ldaptest.DavePassword, RoleReader, "uid=dave," + ldaptest.PeopleBase, ldaptest.ViewerGroupDN},
	} {
		res, err := ldapAuthenticate(tc.c, tc.user, tc.pw)
		if err != nil || res.Role != tc.role || res.UserDN != tc.dn || strings.Join(res.Groups, ";") != tc.groups || res.Name != tc.user {
			t.Errorf("%s: %+v %v", tc.user, res, err)
		}
	}
	for _, tc := range []struct{ name, user, pw string }{
		{"wrong password", "alice", "wrong"},
		{"unknown user", "mallory", "whatever"},
		{"in no koncierge group", "carol", ldaptest.CarolPassword},
		{"filter injection", "*", "whatever"},
		{"filter injection 2", "alice)(uid=*", ldaptest.AlicePassword},
		{"dave through the member attribute", "dave", ldaptest.DavePassword},
	} {
		if _, err := ldapAuthenticate(c, tc.user, tc.pw); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	// An empty password never reaches the directory (it would be an
	// unauthenticated bind, accepted by OpenLDAP).
	before := len(srv.Binds())
	if _, err := ldapAuthenticate(c, "alice", ""); !errors.Is(err, ErrInvalid) {
		t.Errorf("empty password: %v", err)
	}
	if len(srv.Binds()) != before {
		t.Errorf("empty password sent: %v", srv.Binds()[before:])
	}
	for _, b := range srv.Binds() {
		if strings.HasSuffix(b, ":anonymous") {
			t.Errorf("anonymous bind: %s", b)
		}
	}
}

// Without a group base, the groups come from the memberOf attribute of
// the user entry.
func TestLDAPMemberOf(t *testing.T) {
	srv := ldaptest.Start(t)
	c := ldapConfig(srv)
	c.GroupBaseDN = ""
	for _, tc := range []struct {
		user, pw string
		role     Role
	}{{"alice", ldaptest.AlicePassword, RoleOperator}, {"bob", ldaptest.BobPassword, RoleReader}} {
		if res, err := ldapAuthenticate(c, tc.user, tc.pw); err != nil || res.Role != tc.role || len(res.Groups) != 1 {
			t.Errorf("%s: %+v %v", tc.user, res, err)
		}
	}
	if _, err := ldapAuthenticate(c, "carol", ldaptest.CarolPassword); !errors.Is(err, ErrInvalid) {
		t.Errorf("carol: %v", err)
	}
}

// The account is named by the user attribute of the entry found, not by
// the typed name: with a filter on the mail, the mail of alice reaches the
// account alice.
func TestLDAPIdentityFromEntry(t *testing.T) {
	srv := ldaptest.Start(t)
	c := ldapConfig(srv)
	c.UserFilter = "(mail=%s)"
	if res, err := ldapAuthenticate(c, "Alice@example.org", ldaptest.AlicePassword); err != nil || res.Name != "alice" {
		t.Errorf("by mail: %+v %v", res, err)
	}
	c.UserAttribute = "employeeNumber" // the entries have none
	if _, err := ldapAuthenticate(c, "alice@example.org", ldaptest.AlicePassword); !errors.Is(err, ErrInvalid) {
		t.Errorf("entry without the user attribute: %v", err)
	}
}

func TestLDAPStartTLSAndPlain(t *testing.T) {
	srv := ldaptest.Start(t)
	c := ldapConfig(srv)
	c.URL, c.StartTLS = srv.PlainURL, true
	if res, err := ldapAuthenticate(c, "alice", ldaptest.AlicePassword); err != nil || res.Role != RoleOperator {
		t.Errorf("StartTLS: %+v %v", res, err)
	}
	if PlainLDAP(c) {
		t.Error("StartTLS reported as plain")
	}
	c.StartTLS = false
	if !PlainLDAP(c) {
		t.Error("plain LDAP not reported")
	}
	if res, err := ldapAuthenticate(c, "alice", ldaptest.AlicePassword); err != nil || res.Role != RoleOperator {
		t.Errorf("plain: %+v %v", res, err)
	}
	// start_tls is ignored over LDAPS.
	c.URL, c.StartTLS = srv.URL, true
	if res, err := ldapAuthenticate(c, "alice", ldaptest.AlicePassword); err != nil || res.Role != RoleOperator {
		t.Errorf("ldaps with start_tls set: %+v %v", res, err)
	}
}

func TestLDAPInfrastructureErrors(t *testing.T) {
	srv := ldaptest.Start(t)
	other := ldaptest.Start(t) // different CA

	c := ldapConfig(srv)
	c.CAFile = other.CAFile
	if _, err := ldapAuthenticate(c, "alice", ldaptest.AlicePassword); !errors.Is(err, ErrUnavailable) {
		t.Errorf("untrusted certificate: %v", err)
	}
	c.InsecureSkipVerify = true
	if res, err := ldapAuthenticate(c, "alice", ldaptest.AlicePassword); err != nil || res.Role != RoleOperator {
		t.Errorf("insecure_skip_verify: %+v %v", res, err)
	}
	c = ldapConfig(srv)
	c.CAFile = ""
	if _, err := ldapAuthenticate(c, "alice", ldaptest.AlicePassword); !errors.Is(err, ErrUnavailable) {
		t.Errorf("system CAs: %v", err)
	}
	c = ldapConfig(srv)
	c.CAFile = filepath.Join(t.TempDir(), "absent.crt")
	if _, err := ldapAuthenticate(c, "alice", ldaptest.AlicePassword); !errors.Is(err, ErrUnavailable) {
		t.Errorf("missing CA file: %v", err)
	}
	c = ldapConfig(srv)
	c.BindPassword = "nope"
	if _, err := ldapAuthenticate(c, "alice", ldaptest.AlicePassword); !errors.Is(err, ErrUnavailable) {
		t.Errorf("wrong service password: %v", err)
	}
	c = ldapConfig(srv)
	c.URL = "ldaps://127.0.0.1:1"
	if _, err := ldapAuthenticate(c, "alice", ldaptest.AlicePassword); !errors.Is(err, ErrUnavailable) {
		t.Errorf("server down: %v", err)
	}
}

// Login in LDAP mode: accounts recorded with source ldap, role refreshed at
// each login (the sessions of the old role end), local accounts refused, a
// directory outage reported as such and not counted as a failure.
func TestServiceLDAPLogin(t *testing.T) {
	ctx := context.Background()
	srv := ldaptest.Start(t)
	svc, st, _ := newTestService(t, ldapAuth(ModeLDAP, ldapConfig(srv)))
	login := func(s *Service, name, pw string) (User, *httptest.ResponseRecorder, error) {
		rec := httptest.NewRecorder()
		u, err := s.Login(ctx, rec, loginFrom("10.0.0.1"), name, pw)
		return u, rec, err
	}
	u, rec, err := login(svc, "Alice", ldaptest.AlicePassword)
	if err != nil || u.Name != "alice" || u.Role != RoleOperator {
		t.Fatalf("alice: %+v %v", u, err)
	}
	stored, _ := st.User(ctx, "alice")
	if stored.Source != SourceLDAP || stored.Password != "" || stored.Role != "operator" || stored.LastLoginMs == 0 {
		t.Errorf("recorded account: %+v", stored)
	}
	if got, err := svc.Resolve(ctx, withSession(rec, "GET", "/")); err != nil || got.Name != "alice" {
		t.Errorf("resolve: %+v %v", got, err)
	}
	if _, _, err := login(svc, "carol", ldaptest.CarolPassword); !errors.Is(err, ErrInvalid) {
		t.Errorf("carol: %v", err)
	}
	if _, err := st.User(ctx, "carol"); !errors.Is(err, store.ErrNotFound) {
		t.Error("a refused user was recorded")
	}
	// Local accounts do not log in through the directory, and a directory
	// user never takes over a local account of the same name.
	addLocal(t, st, "root", RoleOperator, "a-long-enough-pw")
	if _, _, err := login(svc, "root", "a-long-enough-pw"); !errors.Is(err, ErrInvalid) {
		t.Errorf("local account in LDAP mode: %v", err)
	}
	if err := st.SaveUser(ctx, store.User{Name: "bob", Role: "operator", Source: SourceLocal, Password: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := login(svc, "bob", ldaptest.BobPassword); !errors.Is(err, ErrInvalid) {
		t.Errorf("directory user over a local account: %v", err)
	}
	if b, _ := st.User(ctx, "bob"); b.Source != SourceLocal || b.Password != "x" {
		t.Errorf("local account replaced: %+v", b)
	}
	// A role change in the directory ends the sessions of the old role.
	demoted := ldapConfig(srv)
	demoted.OperatorGroups, demoted.ReaderGroups = nil, []string{ldaptest.OperatorGroupDN}
	svc2 := New(ldapAuth(ModeLDAP, demoted), st, svc.clock, discardLog(), false)
	u2, rec2, err := login(svc2, "alice", ldaptest.AlicePassword)
	if err != nil || u2.Role != RoleReader {
		t.Fatalf("alice demoted: %+v %v", u2, err)
	}
	if _, err := svc2.Resolve(ctx, withSession(rec, "GET", "/")); !errors.Is(err, ErrUnauthenticated) {
		t.Error("session of the old role still open")
	}
	if got, err := svc2.Resolve(ctx, withSession(rec2, "GET", "/")); err != nil || got.Role != RoleReader {
		t.Errorf("new session: %+v %v", got, err)
	}
	// Directory down: ErrUnavailable, not a failed attempt.
	down := ldapConfig(srv)
	down.URL = "ldaps://127.0.0.1:1"
	svc3 := New(ldapAuth(ModeLDAP, down), st, svc.clock, discardLog(), false)
	for i := 0; i < 8; i++ {
		if _, _, err := login(svc3, "alice", ldaptest.AlicePassword); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("directory down, attempt %d: %v", i+1, err)
		}
	}
	log, _ := st.Audits(ctx, 100, 0)
	unavailable := 0
	for _, a := range log {
		if a.Action == "login.ldap_unavailable" {
			unavailable++
		}
	}
	if unavailable != 8 {
		t.Errorf("%d outages audited", unavailable)
	}
}

// A blank name never logs in: for the directory it would be a connection
// test, which succeeds on the service bind alone.
func TestLDAPLoginBlankName(t *testing.T) {
	ctx := context.Background()
	srv := ldaptest.Start(t)
	svc, st, _ := newTestService(t, ldapAuth(ModeLDAP, ldapConfig(srv)))
	for _, name := range []string{"", "   "} {
		for _, pw := range []string{"", "x"} {
			if u, err := svc.Login(ctx, httptest.NewRecorder(), loginFrom("10.0.0.1"), name, pw); !errors.Is(err, ErrInvalid) {
				t.Errorf("name %q, password %q: %+v %v", name, pw, u, err)
			}
		}
	}
	if users, _ := st.Users(ctx); len(users) != 0 {
		t.Errorf("account recorded for a blank name: %+v", users)
	}
	if len(srv.Binds()) != 0 {
		t.Errorf("the directory was contacted: %v", srv.Binds())
	}
}

// The configuration package reads the service password from a file; the
// service uses the value, never the path.
func TestLDAPConfigFromFile(t *testing.T) {
	srv := ldaptest.Start(t)
	pw := filepath.Join(t.TempDir(), "bind.pw")
	if err := os.WriteFile(pw, []byte(ldaptest.ServicePass+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	src := "auth:\n  mode: ldap\n  ldap:\n    url: " + srv.URL + "\n    ca_file: " + filepath.ToSlash(srv.CAFile) +
		"\n    bind_dn: " + ldaptest.ServiceDN + "\n    bind_password_file: " + filepath.ToSlash(pw) +
		"\n    user_base_dn: " + ldaptest.PeopleBase + "\n    group_base_dn: " + ldaptest.GroupBase +
		"\n    operator_groups: [\"" + ldaptest.OperatorGroupDN + "\"]\n"
	cfg, err := config.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if res, err := ldapAuthenticate(cfg.Auth.LDAP, "alice", ldaptest.AlicePassword); err != nil || res.Role != RoleOperator {
		t.Errorf("parsed configuration: %+v %v", res, err)
	}
}

// A directory that accepts the connection and then stalls, before the
// answer to StartTLS or during the TLS handshake, must not hang the login:
// the dial gives up within its timeout.
func TestLDAPStartTLSStalls(t *testing.T) {
	for _, tc := range []struct {
		name   string
		answer bool // the StartTLS request succeeds, then the handshake stalls
	}{{"no answer", false}, {"stalled handshake", true}} {
		t.Run(tc.name, func(t *testing.T) {
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			release := make(chan struct{})
			defer close(release)
			go func() {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				defer c.Close()
				if tc.answer {
					req, err := ber.ReadPacket(c)
					if err != nil || len(req.Children) == 0 {
						return
					}
					resp := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSequence, nil, "LDAP Response")
					resp.AppendChild(ber.NewInteger(ber.ClassUniversal, ber.TypePrimitive, ber.TagInteger, req.Children[0].Value, "MessageID"))
					ext := ber.Encode(ber.ClassApplication, ber.TypeConstructed, ldap.ApplicationExtendedResponse, nil, "Extended Response")
					ext.AppendChild(ber.NewInteger(ber.ClassUniversal, ber.TypePrimitive, ber.TagEnumerated, 0, "resultCode"))
					ext.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, "", "matchedDN"))
					ext.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, "", "diagnosticMessage"))
					resp.AppendChild(ext)
					c.Write(resp.Bytes())
				}
				<-release
			}()
			c := config.LDAP{URL: "ldap://" + ln.Addr().String(), StartTLS: true}
			start := time.Now()
			done := make(chan error, 1)
			go func() {
				conn, err := dialLDAP(c, 300*time.Millisecond)
				if conn != nil {
					conn.Close()
				}
				done <- err
			}()
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("dial succeeded against a stalled directory")
				}
				if d := time.Since(start); d > 5*time.Second {
					t.Errorf("gave up after %s", d)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("dial hangs on a stalled directory")
			}
		})
	}
}

// The right password of a person of the directory with no role is refused but is no failure, as for a local account: the
// person who insists is not throttled, nor the others behind the same address; a wrong password is still counted, and the
// good one never clears the failures of the name.
func TestLDAPGoodPasswordWithoutRoleIsNotCountedAsAFailure(t *testing.T) {
	ctx := context.Background()
	srv := ldaptest.Start(t)
	svc, st, _ := newTestService(t, ldapAuth(ModeLDAP, ldapConfig(srv)))
	login := func(ip, name, pw string) error {
		_, err := svc.Login(ctx, httptest.NewRecorder(), loginFrom(ip), name, pw)
		return err
	}
	for i := range 12 { // the limiter lets 5 failures through
		if err := login("10.0.0.1", "carol", ldaptest.CarolPassword); !errors.Is(err, ErrInvalid) {
			t.Fatalf("attempt %d: %v, want the refusal, not the limit", i+1, err)
		}
	}
	if err := login("10.0.0.1", "alice", ldaptest.AlicePassword); err != nil {
		t.Errorf("alice behind the same address: %v", err)
	}
	// A good password between wrong ones does not reset them.
	for range 4 {
		login("10.0.0.2", "carol", "wrong-wrong-wrong")
	}
	if err := login("10.0.0.2", "carol", ldaptest.CarolPassword); !errors.Is(err, ErrInvalid) {
		t.Fatalf("good password: %v", err)
	}
	login("10.0.0.2", "carol", "wrong-wrong-wrong") // the fifth failure
	if err := login("10.0.0.2", "carol", "wrong-wrong-wrong"); !errors.Is(err, ErrThrottled) {
		t.Errorf("after five wrong passwords: %v, want the limit", err)
	}
	// The audit trail tells the two apart.
	log, err := st.Audits(ctx, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	var noRole, plain int
	for _, e := range log {
		if e.Action != "login.failure" {
			continue
		}
		switch string(e.Details) {
		case `"ldap: no role"`:
			noRole++
		case `"ldap"`:
			plain++
		}
	}
	if noRole != 13 || plain != 5 {
		t.Errorf("audit: %d no role, %d plain, want 13 and 5", noRole, plain)
	}
}
