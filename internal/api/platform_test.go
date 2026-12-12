package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/config"
)

// platformEnv is a directory-mode server with the MCP server on and a route behind HandleBearer that answers who
// calls it. alice (operator) is the super administrator of these tests, named in auth.super_admins.
func platformEnv(t *testing.T) *env { return platformEnvFor(t, "alice") }

// platformEnvFor is platformEnv with the given super administrators.
func platformEnvFor(t *testing.T, supers ...string) *env {
	srv := ldaptest.Start(t)
	cfg := authConfig(auth.ModeLDAP)
	cfg.SuperAdmins = supers
	cfg.LDAP = config.LDAP{URL: srv.URL, CAFile: srv.CAFile, BindDN: ldaptest.ServiceDN, BindPassword: ldaptest.ServicePass,
		UserBaseDN: ldaptest.PeopleBase, UserFilter: "(uid=%s)", UserAttribute: "uid", GroupBaseDN: ldaptest.GroupBase,
		GroupMemberAttribute: "member", OperatorGroups: []string{ldaptest.OperatorGroupDN}, ReaderGroups: []string{ldaptest.ReaderGroupDN}}
	e := newEnv(t, cfg, Options{Assistant: AssistantInfo{MCP: true}})
	e.srv.HandleBearer("POST /mcp", func(w http.ResponseWriter, r *http.Request) {
		u := e.srv.User(r)
		e.srv.Audit(r, "assistant.tool", "list_clusters", map[string]any{"via": "mcp"})
		WriteJSON(w, http.StatusOK, map[string]any{"user": u.Name, "role": string(u.Role), "platform": u.Platform, "super": u.Super})
	})
	return e
}

type created struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Secret string `json:"secret"`
}

func (e *env) createAccess(cookie *http.Cookie, csrf, body string) (int, created, string) {
	e.t.Helper()
	rec := e.do(call{method: "POST", path: "/api/v1/platform-accesses", body: body, cookie: cookie, csrf: csrf})
	var c created
	json.Unmarshal(rec.Body.Bytes(), &c)
	return rec.Code, c, rec.Body.String()
}

// agentNet is where the agent of these tests is allowed to come from, and where do() puts it by default (10.0.0.9).
const agentNet = `"10.0.0.0/24"`

func (e *env) agent(secret, person string) (int, string) {
	return e.agentFrom("", secret, person, nil)
}

// agentFrom is agent() from the address addr ("" for the default one; an IPv6 address in brackets), with more headers.
func (e *env) agentFrom(addr, secret, person string, more map[string]string) (int, string) {
	h := map[string]string{"Content-Type": "application/json"}
	if secret != "" {
		h["Authorization"] = "Bearer " + secret
	}
	if person != "" {
		h[auth.PersonHeader] = person
	}
	for k, v := range more {
		h[k] = v
	}
	rec := e.do(call{method: "POST", path: "/mcp", body: `{}`, header: h, addr: addr})
	return rec.Code, rec.Body.String()
}

// Only a super administrator creates, lists and revokes the accesses; whoever is not one is told that the route is
// not there; the secret is in the answer to the creation only.
func TestOnlyASuperAdministratorManagesThePlatformAccesses(t *testing.T) {
	e := platformEnv(t)
	alice, acsrf, _ := e.login("alice", ldaptest.AlicePassword)
	bob, bcsrf, _ := e.login("bob", ldaptest.BobPassword)
	body := `{"name":"agent","groups":["` + ldaptest.ReaderGroupDN + `"],"allowed_ips":[` + agentNet + `]}`

	if code, _, b := e.createAccess(bob, bcsrf, body); code != 404 {
		t.Errorf("bob creates: %d %s", code, b)
	}
	for _, c := range []call{
		{method: "GET", path: "/api/v1/platform-accesses", cookie: bob},
		{method: "DELETE", path: "/api/v1/platform-accesses/1", cookie: bob, csrf: bcsrf},
	} {
		if rec := e.do(c); rec.Code != 404 {
			t.Errorf("bob %s %s: %d", c.method, c.path, rec.Code)
		}
	}
	if rec := e.do(call{method: "GET", path: "/api/v1/platform-accesses"}); rec.Code != 401 {
		t.Errorf("no session: %d", rec.Code)
	}
	code, c, b := e.createAccess(alice, acsrf, body)
	if code != 201 || !strings.HasPrefix(c.Secret, auth.PlatformPrefix) || c.Name != "agent" || c.ID == 0 || !strings.Contains(b, `"allowed_ips":["10.0.0.0/24"]`) || strings.Contains(b, "cert_") {
		t.Fatalf("alice creates: %d %s", code, b)
	}
	rec := e.do(call{method: "GET", path: "/api/v1/platform-accesses", cookie: alice})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"name":"agent"`) || !strings.Contains(rec.Body.String(), `"allowed_ips":["10.0.0.0/24"]`) || strings.Contains(rec.Body.String(), c.Secret) || strings.Contains(rec.Body.String(), "hash") {
		t.Errorf("list: %d %s", rec.Code, rec.Body.String())
	}
	// The options are checked; the addresses are required.
	g := `"groups":["` + ldaptest.ReaderGroupDN + `"]`
	for name, body := range map[string]string{
		"no groups":     `{"name":"x","allowed_ips":[` + agentNet + `]}`,
		"empty groups":  `{"name":"x","groups":[],"allowed_ips":[` + agentNet + `]}`,
		"no name":       `{` + g + `,"allowed_ips":[` + agentNet + `]}`,
		"no addresses":  `{"name":"x",` + g + `}`,
		"empty list":    `{"name":"x",` + g + `,"allowed_ips":[]}`,
		"null list":     `{"name":"x",` + g + `,"allowed_ips":null}`,
		"bad address":   `{"name":"x",` + g + `,"allowed_ips":["10.0.0.1","agent.example.org"]}`,
		"everywhere":    `{"name":"x",` + g + `,"allowed_ips":["0.0.0.0/0"]}`,
		"a certificate": `{"name":"x",` + g + `,"allowed_ips":[` + agentNet + `],"cert_sha256":"` + strings.Repeat("a", 64) + `"}`, // no such binding any more: refused, not ignored
		"unknown field": `{"name":"x",` + g + `,"allowed_ips":[` + agentNet + `],"role":"operator"}`,
	} {
		if code, _, b := e.createAccess(alice, acsrf, body); code != 400 {
			t.Errorf("%s: %d %s", name, code, b)
		}
	}
	if code, _, _ := e.createAccess(alice, acsrf, body); code != 409 {
		t.Errorf("same name: %d", code)
	}
	// Revoked: the agent is refused at once.
	if code, _ := e.agent(c.Secret, "bob"); code != 200 {
		t.Fatalf("agent before the revocation: %d", code)
	}
	if rec := e.do(call{method: "DELETE", path: "/api/v1/platform-accesses/" + strconv.FormatInt(c.ID, 10), cookie: alice, csrf: acsrf}); rec.Code != 204 {
		t.Errorf("revoke: %d", rec.Code)
	}
	if code, _ := e.agent(c.Secret, "bob"); code != 401 {
		t.Errorf("agent after the revocation: %d", code)
	}
	if rec := e.do(call{method: "DELETE", path: "/api/v1/platform-accesses/" + strconv.FormatInt(c.ID, 10), cookie: alice, csrf: acsrf}); rec.Code != 404 {
		t.Errorf("revoke twice: %d", rec.Code)
	}
	var actions []string
	entries, _ := e.st.Audits(context.Background(), 20, 0)
	for _, en := range entries {
		actions = append(actions, en.Action+" "+en.Target+" "+string(en.Details))
	}
	if got := strings.Join(actions, "\n"); !strings.Contains(got, "platform.create agent") || !strings.Contains(got, "platform.revoke agent") || strings.Contains(got, c.Secret) {
		t.Errorf("audit: %s", got)
	}
}

// The routes of the accesses are behind the Super guard, which only a session of a super administrator named in the
// file passes: the others are told that the route is not there, as for a path that is not a route. Not a personal
// token (not even the one of the super administrator), not a call in process, not a person that an agent speaks for.
func TestThePlatformRoutesAreBehindTheSuperGuard(t *testing.T) {
	e := platformEnv(t)
	const path = "/api/v1/platform-accesses"
	alice, acsrf, _ := e.login("alice", ldaptest.AlicePassword)
	bob, _, _ := e.login("bob", ldaptest.BobPassword)
	absent := e.do(call{method: "GET", path: "/api/v1/nothing-here", cookie: bob})

	// The super administrator of the file: 200, and the plain session of anybody else: 404, the words of an absent route.
	if rec := e.do(call{method: "GET", path: path, cookie: alice}); rec.Code != 200 {
		t.Errorf("super administrator: %d %s", rec.Code, rec.Body.String())
	}
	rec := e.do(call{method: "GET", path: path, cookie: bob})
	if rec.Code != 404 || rec.Body.String() != absent.Body.String() {
		t.Errorf("reader: %d %s (an absent route says %s)", rec.Code, rec.Body.String(), absent.Body.String())
	}
	// Alice has a token: it opens the MCP door, not this route; and she is not a super administrator there.
	tok := e.createToken(alice, acsrf, "claude")
	bearer := map[string]string{"Authorization": "Bearer " + tok.Secret}
	if rec := e.do(call{method: "GET", path: path, header: bearer}); rec.Code != 401 {
		t.Errorf("super administrator's token: %d %s", rec.Code, rec.Body.String())
	}
	if code, body := e.agent(tok.Secret, ""); code != 200 || !strings.Contains(body, `"super":false`) {
		t.Errorf("super administrator's token on the MCP door: %d %s", code, body)
	}
	// A call in process (the assistant, the MCP server) is refused, whoever it is made for.
	for _, u := range []auth.User{{Name: "alice", Role: auth.RoleOperator, Super: true}, {Name: "alice", Role: auth.RoleReader, Super: true, Platform: "agent"}} {
		for _, m := range []string{"GET", "POST"} {
			if code, body, err := e.srv.Call(context.Background(), u, m, path, map[string]any{"name": "x"}); err != nil || code != 404 {
				t.Errorf("in process %s %s (platform %q): %d %s %v", m, path, u.Platform, code, body, err)
			}
		}
	}
	// Every route of the accesses answers a reader with something else than a success.
	for _, p := range e.srv.Patterns() {
		if strings.Contains(p, "platform-accesses") {
			if rec := e.do(call{method: strings.Fields(p)[0], path: strings.ReplaceAll(strings.Fields(p)[1], "{id}", "1"), cookie: bob}); rec.Code == 200 {
				t.Errorf("%s answers a reader", p)
			}
		}
	}
}

// A delegated person is never a super administrator, whatever the file says of her name: alice is one, but not
// through the agent.
func TestAPersonThroughTheAgentIsNeverASuperAdministrator(t *testing.T) {
	e := platformEnv(t)
	const path = "/api/v1/platform-accesses"
	alice, acsrf, _ := e.login("alice", ldaptest.AlicePassword)
	if rec := e.do(call{method: "GET", path: path, cookie: alice}); rec.Code != 200 {
		t.Fatalf("alice is not a super administrator in this test: %d", rec.Code)
	}
	bob, _, _ := e.login("bob", ldaptest.BobPassword)
	// Alice herself, through the agent: neither the secret as a bearer nor the person as a
	// header opens the route, and the person is no super administrator on the MCP door.
	_, c, _ := e.createAccess(alice, acsrf, `{"name":"agent","groups":["`+ldaptest.OperatorGroupDN+`"],"allowed_ips":[`+agentNet+`]}`)
	hdr := map[string]string{"Authorization": "Bearer " + c.Secret, auth.PersonHeader: "alice"}
	for _, m := range []string{"GET", "POST", "DELETE"} {
		if rec := e.do(call{method: m, path: path + "/1", header: hdr}); rec.Code/100 == 2 {
			t.Errorf("agent %s: %d", m, rec.Code)
		}
	}
	if rec := e.do(call{method: "GET", path: path, header: hdr}); rec.Code != 401 {
		t.Errorf("agent on the list: %d %s", rec.Code, rec.Body.String())
	}
	if code, body := e.agent(c.Secret, "alice"); code != 200 || !strings.Contains(body, `"user":"alice"`) || !strings.Contains(body, `"super":false`) || !strings.Contains(body, `"role":"reader"`) {
		t.Errorf("alice through the agent: %d %s", code, body)
	}
	// With the cookie of a super administrator next to the agent's headers, it is the session that decides: the agent's
	// secret adds nothing and takes nothing away.
	if rec := e.do(call{method: "GET", path: path, header: hdr, cookie: bob}); rec.Code != 404 {
		t.Errorf("reader's cookie with the agent's headers: %d", rec.Code)
	}
}

// The secret works from the addresses of its list only. From any other it is refused as a secret that nobody knows
// (the very answer), and a forwarding header, which the client writes, changes nothing.
func TestTheAgentIsRefusedFromAnotherAddress(t *testing.T) {
	e := platformEnv(t)
	alice, acsrf, _ := e.login("alice", ldaptest.AlicePassword)
	_, c, b := e.createAccess(alice, acsrf, `{"name":"agent","groups":["`+ldaptest.ReaderGroupDN+`"],"allowed_ips":["10.0.0.9","192.168.4.0/24","2001:db8:7::/48","fd00::5"]}`)
	if c.Secret == "" {
		t.Fatal(b)
	}
	_, unknownBody := e.agentFrom("10.0.0.9", auth.PlatformPrefix+"nope", "bob", nil)
	for name, addr := range map[string]string{"the address": "10.0.0.9", "the prefix": "192.168.4.77", "the v6 prefix": "[2001:db8:7:1::2]", "the v6 address": "[fd00::5]"} {
		if code, body := e.agentFrom(addr, c.Secret, "bob", nil); code != 200 || !strings.Contains(body, `"user":"bob"`) {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	forged := map[string]string{"X-Forwarded-For": "10.0.0.9", "X-Real-IP": "10.0.0.9", "Forwarded": "for=10.0.0.9"}
	for name, addr := range map[string]string{"another address": "10.0.0.10", "another prefix": "192.168.5.1", "another v6": "[2001:db8:8::1]", "the proxy next door": "10.9.9.9"} {
		code, body := e.agentFrom(addr, c.Secret, "bob", nil)
		if code != 401 || body != unknownBody {
			t.Errorf("%s: %d %s (an unknown secret says %d %s)", name, code, body, 401, unknownBody)
		}
		// Claiming the allowed address in a header does not let anybody in.
		if code, body := e.agentFrom(addr, c.Secret, "bob", forged); code != 401 || body != unknownBody {
			t.Errorf("%s with a forged header: %d %s", name, code, body)
		}
	}
	// And the header does not keep an allowed address out, nor changes who is served.
	if code, body := e.agentFrom("10.0.0.9", c.Secret, "bob", map[string]string{"X-Forwarded-For": "203.0.113.50"}); code != 200 || !strings.Contains(body, `"user":"bob"`) {
		t.Errorf("allowed address with another header: %d %s", code, body)
	}
	// The refusals are in the audit trail, with the address.
	entries, _ := e.st.Audits(context.Background(), 50, 0)
	n := 0
	for _, en := range entries {
		if en.Action == "platform.refused_address" && en.Target == "agent" && strings.Contains(string(en.Details), `"address":"10.0.0.10"`) {
			n++
		}
	}
	// Once per access and address in a while, not for each request (the second is from the same address, with a
	// forged header): the table is not filled by a loop.
	if n != 1 {
		t.Errorf("refusals of 10.0.0.10 in the audit trail: %d: %+v", n, entries)
	}
}

// Outside the directory mode the routes say it, and a platform secret opens nothing.
func TestPlatformAccessesDoNotExistOutsideTheDirectoryMode(t *testing.T) {
	cfg := authConfig(auth.ModeLocal)
	cfg.SuperAdmins = []string{"root"}
	e := newEnv(t, cfg, Options{Assistant: AssistantInfo{MCP: true}})
	e.addLocal("root", auth.RoleOperator)
	e.srv.HandleBearer("POST /mcp", func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, 200, map[string]string{"user": e.srv.User(r).Name})
	})
	cookie, csrf, _ := e.login("root", testPassword)
	if code, _, b := e.createAccess(cookie, csrf, `{"name":"x","groups":["cn=g,dc=x"],"allowed_ips":["10.0.0.9"]}`); code != 409 || !strings.Contains(b, "ldap") {
		t.Errorf("create in local mode: %d %s", code, b)
	}
	if code, _ := e.agent(auth.PlatformPrefix+"abcdef", "root"); code != 401 {
		t.Errorf("platform secret in local mode: %d", code)
	}
	// Mode none: the MCP server needs no token, but a platform secret still means nothing.
	n := newEnv(t, authConfig(auth.ModeNone), Options{Assistant: AssistantInfo{MCP: true}})
	n.srv.HandleBearer("POST /mcp", func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, 200, map[string]string{"user": n.srv.User(r).Name})
	})
	if code, _ := n.agent(auth.PlatformPrefix+"abcdef", "bob"); code != 401 {
		t.Errorf("platform secret in mode none: %d", code)
	}
}

// The agent says whom it asks for, once; the answer is for her, with the access in the audit trail next to her name; a
// refused person and a missing name are told apart from a bad secret.
func TestTheAgentSpeaksForAPerson(t *testing.T) {
	e := platformEnv(t)
	alice, acsrf, _ := e.login("alice", ldaptest.AlicePassword)
	_, c, _ := e.createAccess(alice, acsrf, `{"name":"shared","groups":["`+ldaptest.ReaderGroupDN+`"],"allowed_ips":[`+agentNet+`]}`)

	code, body := e.agent(c.Secret, "bob")
	if code != 200 || !strings.Contains(body, `"user":"bob"`) || !strings.Contains(body, `"role":"reader"`) || !strings.Contains(body, `"platform":"shared"`) {
		t.Errorf("bob through the agent: %d %s", code, body)
	}
	if code, _ := e.agent(c.Secret, ""); code != 400 {
		t.Errorf("no person: %d", code)
	}
	var refusals []string
	for _, p := range []string{"alice", "carol", "nobody"} {
		code, b := e.agent(c.Secret, p)
		if code != 403 {
			t.Errorf("%s: %d %s", p, code, b)
		}
		refusals = append(refusals, b)
	}
	if refusals[0] != refusals[1] || refusals[1] != refusals[2] {
		t.Errorf("the refusals differ: %q", refusals)
	}
	if code, _ := e.agent("", "bob"); code != 401 {
		t.Errorf("no secret: %d", code)
	}
	// The audit trail of the call has both identities: the person as the actor, the access in the details.
	entries, _ := e.st.Audits(context.Background(), 50, 0)
	found := false
	for _, en := range entries {
		if en.Action == "assistant.tool" && en.Actor == "bob" && strings.Contains(string(en.Details), `"platform":"shared"`) && strings.Contains(string(en.Details), `"via":"mcp"`) {
			found = true
		}
	}
	if !found {
		t.Errorf("no entry with both identities: %+v", entries)
	}
}

// A personal token names no other person: the header is refused, not ignored, so that an agent that mistakes its door is told.
func TestAPersonalTokenCannotNameAnotherPerson(t *testing.T) {
	e := platformEnv(t)
	bob, bcsrf, _ := e.login("bob", ldaptest.BobPassword)
	tok := e.createToken(bob, bcsrf, "bob's")
	if code, body := e.agent(tok.Secret, ""); code != 200 || !strings.Contains(body, `"user":"bob"`) || !strings.Contains(body, `"platform":""`) {
		t.Fatalf("bob's token: %d %s", code, body)
	}
	if code, body := e.agent(tok.Secret, "alice"); code != 403 || strings.Contains(body, "alice\"") {
		t.Errorf("bob's token naming alice: %d %s", code, body)
	}
	// A bad token that names someone is simply unauthenticated.
	if code, _ := e.agent(auth.TokenPrefix+"nope", "alice"); code != 401 {
		t.Errorf("bad token naming alice: %d", code)
	}
}

// The audit trail, which every global operator reads, has the name of an access and how many addresses and groups it
// has, never the addresses nor the groups.
func TestTheCreationOfAnAccessIsAuditedWithCountsOnly(t *testing.T) {
	e := platformEnv(t)
	alice, acsrf, _ := e.login("alice", ldaptest.AlicePassword)
	_, c, b := e.createAccess(alice, acsrf, `{"name":"agent","groups":["`+ldaptest.ReaderGroupDN+`","`+ldaptest.OperatorGroupDN+`"],"allowed_ips":["10.0.0.9","192.168.4.0/24","fd00::5"]}`)
	if c.Secret == "" {
		t.Fatal(b)
	}
	entries, _ := e.st.Audits(context.Background(), 20, 0)
	found := false
	for _, en := range entries {
		if en.Action != "platform.create" {
			continue
		}
		found = true
		d := string(en.Details)
		if en.Target != "agent" || !strings.Contains(d, `"allowed_ips":3`) || !strings.Contains(d, `"groups":2`) {
			t.Errorf("the line: %s %s", en.Target, d)
		}
		for _, leak := range []string{"10.0.0.9", "192.168.4", "fd00", "cn=", "kafka"} {
			if strings.Contains(d, leak) {
				t.Errorf("the line holds %q: %s", leak, d)
			}
		}
	}
	if !found {
		t.Error("no line platform.create")
	}
}

// A person who is refused again and again is answered 429 for herself alone (the people who are legitimate
// are served meanwhile); many distinct names tried with the secret brake the names that are new, never the
// person served lately; then every one is served again.
func TestTheAgentThatProbesThePeopleIsBraked(t *testing.T) {
	e := platformEnv(t)
	alice, acsrf, _ := e.login("alice", ldaptest.AlicePassword)
	_, c, _ := e.createAccess(alice, acsrf, `{"name":"agent","groups":["`+ldaptest.ReaderGroupDN+`"],"allowed_ips":[`+agentNet+`]}`)
	if code, body := e.agent(c.Secret, "bob"); code != 200 {
		t.Fatalf("bob: %d %s", code, body)
	}
	// Alice is in none of the groups of the access, and insists.
	code := 0
	for i := 0; i < 40 && code != 429; i++ {
		var body string
		code, body = e.agent(c.Secret, "alice")
		if code != 403 && code != 429 {
			t.Fatalf("alice %d: %d %s", i, code, body)
		}
		if code == 429 && !strings.Contains(body, `"code":"throttled"`) {
			t.Errorf("the answer: %s", body)
		}
	}
	if code != 429 {
		t.Fatal("alice never braked")
	}
	if code, body := e.agent(c.Secret, "bob"); code != 200 {
		t.Errorf("a real person while another is braked: %d %s", code, body)
	}
	if code, _ := e.agent(c.Secret, "nobody"); code != 403 {
		t.Errorf("a new name while alice is braked: %d", code)
	}
	// Distinct names: the new ones are braked in the end, the person served is not.
	for i := 0; i < 40 && code != 429; i++ {
		code, _ = e.agent(c.Secret, "nobody"+strconv.Itoa(i))
	}
	if code != 429 {
		t.Fatal("the enumeration never braked")
	}
	if code, body := e.agent(c.Secret, "bob"); code != 200 {
		t.Errorf("a real person during the enumeration: %d %s", code, body)
	}
	e.clk.Advance(6 * time.Minute)
	if code, body := e.agent(c.Secret, "bob"); code != 200 {
		t.Errorf("after the delay: %d %s", code, body)
	}
}
