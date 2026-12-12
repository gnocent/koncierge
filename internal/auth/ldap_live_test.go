package auth

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-ldap/ldap/v3"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// liveConfig is the configuration of the OpenLDAP of the bench.
func liveConfig() config.LDAP {
	return config.LDAP{
		URL:                  "ldap://127.0.0.1:1389",
		BindDN:               "cn=koncierge,ou=services,dc=banc,dc=local",
		BindPassword:         "koncierge-banc",
		UserBaseDN:           "ou=people,dc=banc,dc=local",
		UserFilter:           "(uid=%s)",
		UserAttribute:        "uid",
		GroupBaseDN:          "ou=groups,dc=banc,dc=local",
		GroupMemberAttribute: "member",
		OperatorGroups:       []string{"cn=koncierge-operators,ou=groups,dc=banc,dc=local"},
		ReaderGroups:         []string{"cn=koncierge-readers,ou=groups,dc=banc,dc=local"},
	}
}

// TestLDAPLiveRecheck takes a person out of their group in the OpenLDAP of the
// bench, as its administrator: with the cadences shortened to two seconds, the
// session and the personal token of the person are refused soon after, and the
// others go on.
func TestLDAPLiveRecheck(t *testing.T) {
	if os.Getenv("KONCIERGE_LDAP_LIVE") == "" {
		t.Skip("KONCIERGE_LDAP_LIVE not set")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir(), clock.Real{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	svc := New(ldapAuth(ModeLDAP, liveConfig()), st, clock.Real{}, discardLog(), false)
	svc.recheckEvery, svc.retryEvery = 2*time.Second, 2*time.Second

	sessions, tokens := map[string]*httptest.ResponseRecorder{}, map[string]string{}
	for name, pw := range map[string]string{"alice": "alice-banc", "bob": "bob-banc"} {
		rec := httptest.NewRecorder()
		if _, err := svc.Login(ctx, rec, loginFrom("10.0.0.1"), name, pw); err != nil {
			t.Fatalf("login %s: %v", name, err)
		}
		raw, _, err := svc.CreateToken(ctx, name, "live")
		if err != nil {
			t.Fatal(err)
		}
		sessions[name], tokens[name] = rec, raw
	}
	open := func(name string) (session, token bool) {
		_, serr := svc.Resolve(ctx, withSession(sessions[name], "GET", "/"))
		req := httptest.NewRequest("POST", "/mcp", nil)
		req.Header.Set("Authorization", "Bearer "+tokens[name])
		_, terr := svc.ResolveToken(ctx, req)
		return serr == nil, terr == nil
	}
	if s, tk := open("bob"); !s || !tk {
		t.Fatalf("bob in his group: session %v, token %v", s, tk)
	}

	// bob leaves the readers.
	const bobDN, readers = "uid=bob,ou=people,dc=banc,dc=local", "cn=koncierge-readers,ou=groups,dc=banc,dc=local"
	conn, err := ldap.DialURL(liveConfig().URL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() }) // runs after the restoration below
	if err := conn.Bind("cn=admin,dc=banc,dc=local", "admin-banc"); err != nil {
		t.Fatal(err)
	}
	// A groupOfNames keeps at least one member: another one replaces bob.
	del := ldap.NewModifyRequest(readers, nil)
	del.Replace("member", []string{"uid=nobody,ou=people,dc=banc,dc=local"})
	if err := conn.Modify(del); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		add := ldap.NewModifyRequest(readers, nil)
		add.Replace("member", []string{bobDN})
		if err := conn.Modify(add); err != nil {
			t.Errorf("bob not put back in the readers: %v", err)
		}
	})

	deadline := time.Now().Add(8 * time.Second)
	for {
		s, tk := open("bob")
		if !s && !tk {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("bob, out of his group for 8 s: session %v, token %v", s, tk)
		}
		time.Sleep(500 * time.Millisecond)
	}
	if toks, err := st.Tokens(ctx, "bob"); err != nil || len(toks) != 0 {
		t.Errorf("tokens of bob kept: %v %v", toks, err)
	}
	if s, tk := open("alice"); !s || !tk {
		t.Errorf("alice, who did not move: session %v, token %v", s, tk)
	}
}

// benchYAML is the configuration of the OpenLDAP of the bench, as a file. The password of the
// service account is the one of a local, disposable bench (banc-consoles/compose.yaml).
const benchYAML = `auth:
  mode: ldap
  ldap:
    url: ldap://127.0.0.1:1389
    bind_dn: cn=koncierge,ou=services,dc=banc,dc=local
    bind_password: koncierge-banc
    user_base_dn: ou=people,dc=banc,dc=local
    user_filter: "(uid=%s)"
    group_base_dn: ou=groups,dc=banc,dc=local
    operator_groups:
      - "cn=koncierge-operators,ou=groups,dc=banc,dc=local"
    reader_groups:
      - "cn=koncierge-readers,ou=groups,dc=banc,dc=local"
clusters:
  - {id: banc, sim: small}
`

// TestLDAPLive runs against the OpenLDAP of the Docker bench
// (banc-consoles/compose.yaml) when KONCIERGE_LDAP_LIVE is set.
func TestLDAPLive(t *testing.T) {
	if os.Getenv("KONCIERGE_LDAP_LIVE") == "" {
		t.Skip("KONCIERGE_LDAP_LIVE not set")
	}
	cfg := config.LDAP{
		URL:            "ldap://127.0.0.1:1389",
		BindDN:         "cn=koncierge,ou=services,dc=banc,dc=local",
		BindPassword:   "koncierge-banc",
		UserBaseDN:     "ou=people,dc=banc,dc=local",
		UserFilter:     "(uid=%s)",
		UserAttribute:  "uid",
		GroupBaseDN:    "ou=groups,dc=banc,dc=local",
		OperatorGroups: []string{"cn=koncierge-operators,ou=groups,dc=banc,dc=local"},
		ReaderGroups:   []string{"cn=koncierge-readers,ou=groups,dc=banc,dc=local"},
	}
	cfg.GroupMemberAttribute = "member"
	// A configuration file with the fields of the bench, read as an operator would write it,
	// must work against the bench too.
	file := filepath.Join(t.TempDir(), "koncierge.yaml")
	if err := os.WriteFile(file, []byte(benchYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	if ex, err := config.Load(file); err != nil {
		t.Errorf("bench config: %v", err)
	} else if res, err := ldapAuthenticate(ex.Auth.LDAP, "alice", "alice-banc"); err != nil || res.Role != RoleOperator {
		t.Errorf("bench config: alice: role %q err %v; config %+v", res.Role, err, ex.Auth.LDAP)
	}
	for _, tc := range []struct {
		name, password string
		role           Role
		err            error
	}{
		{"alice", "alice-banc", RoleOperator, nil},
		{"bob", "bob-banc", RoleReader, nil},
		{"bob", "wrong", "", ErrInvalid},
		{"carol", "whatever", "", ErrInvalid},
	} {
		res, err := ldapAuthenticate(cfg, tc.name, tc.password)
		if !errors.Is(err, tc.err) || (err == nil && res.Role != tc.role) {
			t.Errorf("%s/%s: role %q err %v (groups %v, dn %q)", tc.name, tc.password, res.Role, err, res.Groups, res.UserDN)
		}
	}
}
