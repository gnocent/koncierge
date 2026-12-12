package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// platformRig is a service on the test directory with two clusters that have groups of their own:
// "a" for the readers (bob), "b" for the operators (alice); "c" has none, so the global roles
// apply to it.
type platformRig struct {
	*recheckRig
}

func newPlatformRig(t *testing.T, tune func(*config.LDAP)) *platformRig {
	t.Helper()
	r := newRecheckRig(t, tune)
	r.svc.SetClusters([]config.Cluster{
		{ID: "a", Access: &config.Access{ReaderGroups: []string{ldaptest.ReaderGroupDN}}},
		{ID: "b", Access: &config.Access{OperatorGroups: []string{ldaptest.OperatorGroupDN}}},
		{ID: "c"},
	})
	return &platformRig{r}
}

// access creates a platform access that may represent the given groups.
func (r *platformRig) access(opt PlatformOptions) string {
	r.t.Helper()
	if opt.Name == "" {
		opt.Name = "agent"
	}
	if opt.Groups == nil {
		opt.Groups = []string{ldaptest.ReaderGroupDN, ldaptest.OperatorGroupDN}
	}
	if opt.AllowedIPs == nil {
		opt.AllowedIPs = []string{testNet} // where request() comes from
	}
	secret, _, err := r.svc.CreatePlatformAccess(context.Background(), "root", opt)
	if err != nil {
		r.t.Fatalf("create: %v", err)
	}
	return secret
}

// testNet holds the address of the requests of request() (httptest's 192.0.2.1).
const testNet = "192.0.2.0/24"

// request is a request of the agent that presents secret, on behalf of person ("" says nobody).
func request(secret, person string) *http.Request {
	r := httptest.NewRequest("POST", "/mcp", nil)
	r.Header.Set("Authorization", "Bearer "+secret)
	if person != "" {
		r.Header.Set(PersonHeader, person)
	}
	return r
}

func (r *platformRig) resolve(req *http.Request) (User, error) {
	return r.svc.ResolvePlatform(context.Background(), req)
}

// The secret of an access is shown once, only its hash is stored; the options are checked.
func TestAPlatformAccessIsCreatedWithItsSecretShownOnce(t *testing.T) {
	r := newPlatformRig(t, nil)
	secret, a, err := r.svc.CreatePlatformAccess(context.Background(), "root", PlatformOptions{Name: "agent", Groups: []string{ldaptest.ReaderGroupDN}, AllowedIPs: []string{testNet}})
	if err != nil || !strings.HasPrefix(secret, PlatformPrefix) || a.Name != "agent" || a.CreatedBy != "root" || a.ID == 0 {
		t.Fatalf("create: %q %+v %v", secret, a, err)
	}
	var n int
	r.st.Meta.QueryRow(`SELECT count(*) FROM platform_access WHERE secret_hash = ?`, secret).Scan(&n)
	if n != 0 {
		t.Error("the secret itself is stored")
	}
	if _, err := r.st.PlatformAccessByHash(context.Background(), hashToken(secret)); err != nil {
		t.Errorf("by the hash of the secret: %v", err)
	}
	if strings.HasPrefix(secret, TokenPrefix) {
		t.Error("the secret looks like a personal token")
	}
	for name, o := range map[string]PlatformOptions{
		"no name":        {Groups: []string{ldaptest.ReaderGroupDN}, AllowedIPs: []string{testNet}},
		"long name":      {Name: strings.Repeat("x", 65), Groups: []string{ldaptest.ReaderGroupDN}, AllowedIPs: []string{testNet}},
		"no group":       {Name: "x", AllowedIPs: []string{testNet}},
		"empty group":    {Name: "x", Groups: []string{" "}, AllowedIPs: []string{testNet}},
		"group not a DN": {Name: "x", Groups: []string{"kafka-readers"}, AllowedIPs: []string{testNet}},
		"no address":     {Name: "x", Groups: []string{ldaptest.ReaderGroupDN}},
		"empty address":  {Name: "x", Groups: []string{ldaptest.ReaderGroupDN}, AllowedIPs: []string{}},
		"blank address":  {Name: "x", Groups: []string{ldaptest.ReaderGroupDN}, AllowedIPs: []string{" "}},
		"a name":         {Name: "x", Groups: []string{ldaptest.ReaderGroupDN}, AllowedIPs: []string{"agent.example.org"}},
		"bad prefix":     {Name: "x", Groups: []string{ldaptest.ReaderGroupDN}, AllowedIPs: []string{"10.0.0.0/33"}},
		"everywhere v4":  {Name: "x", Groups: []string{ldaptest.ReaderGroupDN}, AllowedIPs: []string{"0.0.0.0/0"}},
		"everywhere v6":  {Name: "x", Groups: []string{ldaptest.ReaderGroupDN}, AllowedIPs: []string{testNet, "::/0"}},
		"mapped prefix":  {Name: "x", Groups: []string{ldaptest.ReaderGroupDN}, AllowedIPs: []string{"::ffff:10.0.0.0/104"}},
		"with a port":    {Name: "x", Groups: []string{ldaptest.ReaderGroupDN}, AllowedIPs: []string{"10.0.0.1:80"}},
		"too many":       {Name: "x", Groups: []string{ldaptest.ReaderGroupDN}, AllowedIPs: manyAddresses(maxAllowedIPs + 1)},
	} {
		if _, _, err := r.svc.CreatePlatformAccess(context.Background(), "root", o); !errors.Is(err, ErrBadAccess) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, _, err := r.svc.CreatePlatformAccess(context.Background(), "root", PlatformOptions{Name: "agent", Groups: []string{ldaptest.ReaderGroupDN}, AllowedIPs: []string{testNet}}); !errors.Is(err, store.ErrExists) {
		t.Errorf("same name: %v", err)
	}
	// Outside the directory mode the access does not exist.
	local, _, _ := newTestService(t, authConfig(ModeLocal))
	if _, _, err := local.CreatePlatformAccess(context.Background(), "root", PlatformOptions{Name: "x", Groups: []string{ldaptest.ReaderGroupDN}, AllowedIPs: []string{testNet}}); !errors.Is(err, ErrNoPlatform) {
		t.Errorf("local mode: %v", err)
	}
}

// The person is the one the agent names; her rights are those of the directory now, per cluster,
// at most a reader, never exempted from the masking; a cluster she has no role on is hidden.
func TestTheAgentActsWithTheRightsOfThePersonItNames(t *testing.T) {
	r := newPlatformRig(t, nil)
	r.svc.SetMasking(exempt([]string{ldaptest.ReaderGroupDN}, "alice"))
	secret := r.access(PlatformOptions{})

	bob, err := r.resolve(request(secret, "Bob"))
	if err != nil || bob.Name != "bob" || bob.Platform != "agent" || bob.Role != RoleReader || bob.NoAuth || bob.CSRF != "" {
		t.Fatalf("bob: %+v %v", bob, err)
	}
	if bob.RoleOn("a") != RoleReader || bob.RoleOn("b") != RoleNone || bob.RoleOn("c") != RoleReader {
		t.Errorf("bob's roles: %+v", bob)
	}
	// alice operates in the directory: the agent reads for her, never acts.
	alice, err := r.resolve(request(secret, "alice"))
	if err != nil || alice.Name != "alice" || alice.Role != RoleReader || alice.RoleOn("b") != RoleReader || alice.RoleOn("a") != RoleNone || alice.Operates() {
		t.Errorf("alice: %+v %v", alice, err)
	}
	// Exempted from the masking by a group (bob) or by name (alice): not through the agent.
	if bob.Unmasked || alice.Unmasked || bob.ExemptBy != "" || alice.ExemptBy != "" {
		t.Errorf("the agent reads in the clear: %+v %+v", bob, alice)
	}
	// The use of the access is recorded.
	if a, err := r.st.PlatformAccessByHash(context.Background(), hashToken(secret)); err != nil || a.LastUsedMs == 0 {
		t.Errorf("last use: %+v %v", a, err)
	}
}

// A person in none of the groups the access represents, one the directory does not know, and one whose
// account is turned off get the same refusal, and no other tells them apart.
func TestAPersonThatCannotBeRepresentedIsRefusedTheSameWay(t *testing.T) {
	r := newPlatformRig(t, func(c *config.LDAP) { c.UserFilter = "(&(uid=%s)(!(disabled=true)))" })
	secret := r.access(PlatformOptions{Groups: []string{ldaptest.ReaderGroupDN}})
	r.srv.SetAttr("uid=dave,"+ldaptest.PeopleBase, "disabled", "true")

	if _, err := r.resolve(request(secret, "bob")); err != nil {
		t.Fatalf("bob, who is in the group: %v", err)
	}
	var messages []string
	for _, name := range []string{
		"alice",        // operator, but in none of the groups of this access
		"carol",        // in a group that gives no role
		"dave",         // turned off
		"nobody",       // not in the directory
		"alice)(uid=*", // a filter, not a name
	} {
		_, err := r.resolve(request(secret, name))
		if !errors.Is(err, ErrPersonRefused) {
			t.Errorf("%q: %v", name, err)
			continue
		}
		messages = append(messages, err.Error())
	}
	for _, m := range messages {
		if m != messages[0] {
			t.Errorf("the refusals differ: %q and %q", messages[0], m)
		}
	}
	// The groups of the access are a gate, not a ceiling: bob keeps what his groups give on the clusters.
	wide := r.access(PlatformOptions{Name: "wide", Groups: []string{ldaptest.ReaderGroupDN, ldaptest.OperatorGroupDN}})
	if u, err := r.resolve(request(wide, "alice")); err != nil || u.RoleOn("b") != RoleReader {
		t.Errorf("alice through the wide access: %+v %v", u, err)
	}
}

// A person with a role on no cluster at all is refused too, as at a login.
func TestAPersonWithNoRoleAtAllIsRefused(t *testing.T) {
	r := newPlatformRig(t, nil)
	secret := r.access(PlatformOptions{Groups: []string{ldaptest.ViewerGroupDN}})
	if _, err := r.resolve(request(secret, "dave")); !errors.Is(err, ErrPersonRefused) {
		t.Errorf("dave, in the represented group but with no role: %v", err)
	}
}

// A name that a local account has is never represented: the directory entry of the same name is another person.
func TestAPersonWhoseNameALocalAccountHasIsRefused(t *testing.T) {
	r := newPlatformRig(t, nil)
	addLocal(t, r.st, "bob", RoleOperator, "a-long-enough-password")
	secret := r.access(PlatformOptions{})
	if _, err := r.resolve(request(secret, "bob")); !errors.Is(err, ErrPersonRefused) {
		t.Errorf("bob, whose name is a local account: %v", err)
	}
}

// The person is named once, in the header; absent, empty or named twice, it is refused before the directory is asked.
func TestThePersonMustBeNamed(t *testing.T) {
	r := newPlatformRig(t, nil)
	secret := r.access(PlatformOptions{})
	binds := len(r.srv.Binds())
	twice := request(secret, "bob")
	twice.Header.Add(PersonHeader, "alice")
	for name, req := range map[string]*http.Request{
		"absent":            request(secret, ""),
		"blank":             request(secret, "  "),
		"twice":             twice,
		"control character": request(secret, "bob\x00"),
		"too long":          request(secret, strings.Repeat("b", 300)),
	} {
		if _, err := r.resolve(req); !errors.Is(err, ErrPersonRequired) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(r.srv.Binds()) != binds {
		t.Error("the directory was asked about nobody")
	}
}

// Unknown, revoked or misplaced secrets are unauthenticated, as are those of the personal tokens
// and the other way round.
func TestOnlyAPlatformSecretOpensAPlatformAccess(t *testing.T) {
	ctx := context.Background()
	r := newPlatformRig(t, nil)
	r.login("bob", "bob", ldaptest.BobPassword)
	secret := r.access(PlatformOptions{})
	for name, s := range map[string]string{"none": "", "unknown": PlatformPrefix + "nope", "personal token": r.tokens["bob"], "other": "abc"} {
		if _, err := r.resolve(request(s, "bob")); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A personal token cannot name another person: the platform door does not take it, and the door
	// of the tokens does not read the header.
	req := request(r.tokens["bob"], "alice")
	if u, err := r.svc.ResolveToken(ctx, req); err != nil || u.Name != "bob" || u.Platform != "" {
		t.Errorf("personal token naming alice: %+v %v", u, err)
	}
	if _, err := r.svc.ResolveToken(ctx, request(secret, "bob")); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("a platform secret as a personal token: %v", err)
	}
	// Revoked: at once.
	list, _ := r.st.PlatformAccesses(ctx)
	if err := r.st.DeletePlatformAccess(ctx, list[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.resolve(request(secret, "bob")); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("revoked: %v", err)
	}
}

// Outside the directory mode there is no platform access: a secret opens nothing (in mode none, where the
// MCP server needs no token, a platform secret is refused too: it names a person that nobody checks).
func TestThereIsNoPlatformAccessOutsideTheDirectoryMode(t *testing.T) {
	r := newPlatformRig(t, nil)
	secret := r.access(PlatformOptions{})
	for _, mode := range []string{ModeLocal, ModeNone} {
		svc := New(authConfig(mode), r.st, r.clk, discardLog(), false)
		if _, err := svc.ResolvePlatform(context.Background(), request(secret, "bob")); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("mode %s: %v", mode, err)
		}
	}
}

// The groups are read again at most every five minutes, as for a session; what the directory says of
// a person who left is known after that, and an outage of the directory is borne for an hour.
func TestThePersonIsAskedInTheDirectoryAsOftenAsASession(t *testing.T) {
	r := newPlatformRig(t, nil)
	secret := r.access(PlatformOptions{})
	if _, err := r.resolve(request(secret, "bob")); err != nil {
		t.Fatal(err)
	}
	binds := len(r.srv.Binds())
	r.srv.Remove("uid=bob," + ldaptest.PeopleBase)
	r.clk.Advance(4 * time.Minute)
	if _, err := r.resolve(request(secret, "bob")); err != nil {
		t.Errorf("4 minutes after: %v", err)
	}
	if len(r.srv.Binds()) != binds {
		t.Error("the directory was asked within five minutes")
	}
	r.clk.Advance(2 * time.Minute)
	if _, err := r.resolve(request(secret, "bob")); !errors.Is(err, ErrPersonRefused) {
		t.Errorf("6 minutes after, bob having left: %v", err)
	}
	if len(r.srv.Binds()) == binds {
		t.Error("the directory was not asked after five minutes")
	}
	// What was answered about a stranger holds five minutes too: a flood of the same name asks once.
	binds = len(r.srv.Binds())
	for i := 0; i < 5; i++ {
		r.resolve(request(secret, "ghost"))
	}
	if got := len(r.srv.Binds()) - binds; got > 2 {
		t.Errorf("a stranger asked %d times", got)
	}

	// An outage: the last answer serves for an hour, then the person is refused.
	if _, err := r.resolve(request(secret, "alice")); err != nil {
		t.Fatal(err)
	}
	r.svc.cfg.LDAP.URL = "ldaps://127.0.0.1:1"
	r.clk.Advance(10 * time.Minute)
	if _, err := r.resolve(request(secret, "alice")); err != nil {
		t.Errorf("directory down for 10 minutes: %v", err)
	}
	r.clk.Advance(time.Hour)
	if _, err := r.resolve(request(secret, "alice")); !errors.Is(err, ErrPersonRefused) {
		t.Errorf("directory down for more than an hour: %v", err)
	}
	// A person never answered about is refused during the outage.
	if _, err := r.resolve(request(secret, "bob")); !errors.Is(err, ErrPersonRefused) {
		t.Errorf("bob, unknown, directory down: %v", err)
	}
}

func manyAddresses(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("10.1.%d.%d", i/250, i%250+1)
	}
	return out
}

// requestFrom is request() as seen from another connection; an "X-Forwarded-For" header says what
// the client claims, which nothing reads.
func requestFrom(addr, secret, person string, headers map[string]string) *http.Request {
	r := request(secret, person)
	r.RemoteAddr = addr
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	return r
}

// The secret works from the addresses of its list only, whatever their spelling: one address, a CIDR
// prefix, IPv6, an IPv4 address that a dual-stack socket shows as IPv6; from anywhere else it is refused
// with the very error of an unknown secret, and the refusal is audited (the address in it, never the secret).
func TestASecretWorksFromItsAddressesOnly(t *testing.T) {
	ctx := context.Background()
	r := newPlatformRig(t, nil)
	secret := r.access(PlatformOptions{AllowedIPs: []string{"10.1.2.3", " 172.16.0.0/12 ", "2001:db8:1::/48", "fd00::7"}})
	unknown := func() error {
		_, err := r.resolve(requestFrom("10.1.2.3:5", PlatformPrefix+"nope", "bob", nil))
		return err
	}()

	for name, addr := range map[string]string{
		"the address":      "10.1.2.3:4000",
		"in the v4 prefix": "172.31.255.254:1",
		"in the v6 prefix": "[2001:db8:1:ffff::9]:1",
		"the v6 address":   "[fd00::7]:1",
		"v4 as v6":         "[::ffff:10.1.2.3]:1",
		"v4 prefix as v6":  "[::ffff:172.16.0.1]:1",
		"v6 with a zone":   "[fd00::7%eth0]:1",
	} {
		if u, err := r.resolve(requestFrom(addr, secret, "bob", nil)); err != nil || u.Name != "bob" {
			t.Errorf("%s: %+v %v", name, u, err)
		}
	}
	for name, addr := range map[string]string{
		"next address":    "10.1.2.4:1",
		"outside the v4":  "172.32.0.1:1",
		"outside the v6":  "[2001:db8:2::1]:1",
		"next v6 address": "[fd00::8]:1",
		"no port":         "10.1.2.3",
		"nothing":         "",
		"not an address":  "localhost:80",
	} {
		_, err := r.resolve(requestFrom(addr, secret, "bob", nil))
		if !errors.Is(err, ErrUnauthenticated) || err.Error() != unknown.Error() {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The person is not asked about, and the use is not recorded, for a refused address.
	if a, _ := r.st.PlatformAccessByHash(ctx, hashToken(secret)); a.LastUsedMs == 0 {
		t.Error("the allowed requests do not record the use")
	}
	entries, _ := r.st.Audits(ctx, 50, 0)
	n := 0
	for _, e := range entries {
		if e.Action == "platform.refused_address" {
			n++
			if e.Target != "agent" || !strings.Contains(string(e.Details), `"address":`) || strings.Contains(string(e.Details)+e.Target+e.Actor, secret) {
				t.Errorf("audit entry: %+v %s", e, e.Details)
			}
		}
	}
	if n != 7 {
		t.Errorf("%d refusals audited, want 7: %+v", n, entries)
	}
	// An unknown secret is not audited as a refused address (there is no access to name).
	for _, e := range entries {
		if e.Action == "platform.refused_address" && strings.Contains(string(e.Details), "nope") {
			t.Errorf("unknown secret audited: %+v", e)
		}
	}
}

// What the client says of itself is not an address: the connection is, so a forged header neither lets a
// forbidden address in nor keeps an allowed one out.
func TestAForgedForwardingHeaderChangesNothing(t *testing.T) {
	r := newPlatformRig(t, nil)
	secret := r.access(PlatformOptions{AllowedIPs: []string{"10.1.2.3"}})
	forged := map[string]string{"X-Forwarded-For": "10.1.2.3", "X-Real-IP": "10.1.2.3", "Forwarded": "for=10.1.2.3", "X-Forwarded-Host": "10.1.2.3"}
	if _, err := r.resolve(requestFrom("203.0.113.9:1", secret, "bob", forged)); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("forged header from a forbidden address: %v", err)
	}
	liar := map[string]string{"X-Forwarded-For": "203.0.113.9"}
	if u, err := r.resolve(requestFrom("10.1.2.3:1", secret, "bob", liar)); err != nil || u.Name != "bob" {
		t.Errorf("another header from an allowed address: %+v %v", u, err)
	}
}

// The addresses are kept in their canonical spelling, and the list comes back with the record.
func TestTheAddressesOfAnAccessAreKeptCanonical(t *testing.T) {
	r := newPlatformRig(t, nil)
	_, a, err := r.svc.CreatePlatformAccess(context.Background(), "root", PlatformOptions{Name: "agent", Groups: []string{ldaptest.ReaderGroupDN},
		AllowedIPs: []string{" 10.0.0.1 ", "10.1.2.77/16", "2001:DB8::0:1", "::ffff:10.9.9.9", "10.0.0.1"}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"10.0.0.1", "10.1.0.0/16", "2001:db8::1", "10.9.9.9"}
	if !slices.Equal(a.AllowedIPs, want) {
		t.Errorf("addresses: %q, want %q", a.AllowedIPs, want)
	}
	got, _ := r.st.PlatformAccessByHash(context.Background(), a.Hash)
	if !slices.Equal(got.AllowedIPs, want) {
		t.Errorf("stored: %q", got.AllowedIPs)
	}
}
