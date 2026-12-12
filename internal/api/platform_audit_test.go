package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// The journal is read by access: the lines of its door and what was done for the people it spoke for, nothing of another
// access. For an operator (alice here, who operates everywhere) the filter is one more condition on what the caller reads:
// whatever it returns, the journal without it returns too, and whoever the journal is closed to gets the same refusal with
// it. A super administrator who does not operate everywhere reads more with it: see TestASuperAdministratorReadsTheDoorOfAnAccess.
func TestTheAuditTrailIsReadByPlatformAccess(t *testing.T) {
	e := platformEnv(t)
	alice, acsrf, _ := e.login("alice", ldaptest.AlicePassword)
	bob, _, _ := e.login("bob", ldaptest.BobPassword)
	var secrets = map[string]string{}
	for _, name := range []string{"agent", "other"} {
		_, c, b := e.createAccess(alice, acsrf, `{"name":"`+name+`","groups":["`+ldaptest.ReaderGroupDN+`"],"allowed_ips":[`+agentNet+`]}`)
		if c.Secret == "" {
			t.Fatal(b)
		}
		secrets[name] = c.Secret
	}
	if code, _ := e.agent(secrets["agent"], "bob"); code != 200 {
		t.Fatal(code)
	}
	if code, _ := e.agent(secrets["other"], "bob"); code != 200 {
		t.Fatal(code)
	}
	// A refusal of an address, for each.
	e.agentFrom("10.9.0.77", secrets["agent"], "bob", nil)
	e.agentFrom("10.9.0.78", secrets["other"], "bob", nil)

	read := func(path string) []store.AuditEntry {
		t.Helper()
		rec := e.do(call{method: "GET", path: path, cookie: alice})
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		var out []store.AuditEntry
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	all := read("/api/v1/audit")
	var allIDs []int64
	for _, en := range all {
		allIDs = append(allIDs, en.ID)
	}
	got := read("/api/v1/audit?platform=" + url.QueryEscape("agent"))
	actions := map[string]int{}
	for _, en := range got {
		actions[en.Action]++
		if !slices.Contains(allIDs, en.ID) {
			t.Errorf("the entry %d is in the filtered journal and not in the other", en.ID)
		}
		if strings.Contains(string(en.Details), `"other"`) || en.Target == "other" {
			t.Errorf("an entry of another access: %+v", en)
		}
		// What the journal says of an access is its name, the people and the addresses refused: never its groups.
		for _, leak := range []string{"cn=", "10.0.0.0/24"} {
			if strings.Contains(string(en.Details), leak) {
				t.Errorf("%s says %q: %s", en.Action, leak, en.Details)
			}
		}
	}
	want := map[string]int{"platform.create": 1, "assistant.tool": 1, "platform.refused_address": 1}
	for a, n := range want {
		if actions[a] != n {
			t.Errorf("%s in the journal of agent: %d, want %d (%v)", a, actions[a], n, actions)
		}
	}
	if len(got) != 3 {
		t.Errorf("%d entries for agent: %v", len(got), actions)
	}
	if len(read("/api/v1/audit?platform=nobody")) != 0 {
		t.Error("entries for an access that does not exist")
	}
	// A reader is refused as without the filter.
	for _, path := range []string{"/api/v1/audit", "/api/v1/audit?platform=agent"} {
		if rec := e.do(call{method: "GET", path: path, cookie: bob}); rec.Code != 403 {
			t.Errorf("%s as a reader: %d", path, rec.Code)
		}
	}
}

// A super administrator reads the door of an access (its platform.* lines, whose target is its name) whatever the clusters
// she operates, and nothing else of the journal; what was done for a person stays in her scope as an operator. Whoever is
// not a super administrator reads as before, and so does a token or a call in process (Super is taken off them).
func TestASuperAdministratorReadsTheDoorOfAnAccess(t *testing.T) {
	// bob is a reader of the directory, and a super administrator here; alice (an operator everywhere) opens the accesses.
	e := platformEnvFor(t, "alice", "bob")
	alice, acsrf, _ := e.login("alice", ldaptest.AlicePassword)
	bob, bcsrf, _ := e.login("bob", ldaptest.BobPassword)
	_, c, b := e.createAccess(alice, acsrf, `{"name":"agent","groups":["`+ldaptest.ReaderGroupDN+`"],"allowed_ips":[`+agentNet+`]}`)
	if c.Secret == "" {
		t.Fatal(b)
	}
	e.agentFrom("10.9.0.77", c.Secret, "bob", nil)
	ctx := context.Background()
	e.st.Audit(ctx, "bob", "assistant.tool", "a/list_topics", map[string]any{"platform": "agent"})
	e.st.Audit(ctx, "bob", "assistant.tool", "b/list_topics", map[string]any{"platform": "agent"})
	e.st.Audit(ctx, "bob", "topic.create", "a/orders", nil)

	read := func(cookie *http.Cookie, path string, code int) []store.AuditEntry {
		t.Helper()
		rec := e.do(call{method: "GET", path: path, cookie: cookie})
		if rec.Code != code {
			t.Fatalf("%s: %d %s, want %d", path, rec.Code, rec.Body, code)
		}
		var out []store.AuditEntry
		json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	list := func(en []store.AuditEntry) string {
		var s []string
		for _, x := range en {
			s = append(s, x.Action+" "+x.Target)
		}
		sort.Strings(s)
		return strings.Join(s, ", ")
	}
	// What list() says is sorted.
	const delegatedA = "assistant.tool a/list_topics"
	const delegatedB = "assistant.tool b/list_topics"
	const door = "platform.create agent, platform.refused_address agent"
	const path = "/api/v1/audit?platform=agent"

	// A super administrator who operates nothing: the lines of the door, and nothing else; the journal itself stays closed.
	if got := list(read(bob, path, 200)); got != door {
		t.Errorf("super administrator, no cluster: %q, want %q", got, door)
	}
	read(bob, "/api/v1/audit", 403)
	read(bob, "/api/v1/audit?cluster=a", 403)
	if got := read(bob, "/api/v1/audit?platform=nobody", 200); len(got) != 0 {
		t.Errorf("an access that does not exist: %v", got)
	}
	// An operator of the cluster a only: the door, and what was done for a person on a, not on b; the journal is hers on a only.
	e.srv.auth.SetClusters([]config.Cluster{{ID: "a", Access: &config.Access{OperatorGroups: []string{ldaptest.ReaderGroupDN, ldaptest.OperatorGroupDN}}}, {ID: "b"}})
	alice, _, _ = e.login("alice", ldaptest.AlicePassword)
	bob, bcsrf, _ = e.login("bob", ldaptest.BobPassword)
	if got, want := list(read(bob, path, 200)), delegatedA+", "+door; got != want {
		t.Errorf("super administrator, operator of a: %q, want %q", got, want)
	}
	if got := list(read(bob, "/api/v1/audit", 200)); got != delegatedA+", topic.create a/orders" {
		t.Errorf("her journal: %q", got)
	}
	// The door is not a way to a cluster: asked for one, she reads what the cluster says, as an operator of it.
	if got := list(read(bob, path+"&cluster=a", 200)); got != delegatedA {
		t.Errorf("platform and cluster: %q", got)
	}
	// An operator everywhere reads it all, door included.
	if got, want := list(read(alice, path, 200)), delegatedA+", "+delegatedB+", "+door; got != want {
		t.Errorf("operator: %q, want %q", got, want)
	}

	// Not a super administrator: what the scope says and nothing more (bob, once the file names alice only).
	plain := platformEnvFor(t, "alice")
	pa, pcsrf, _ := plain.login("alice", ldaptest.AlicePassword)
	pb, _, _ := plain.login("bob", ldaptest.BobPassword)
	_, pc, pbody := plain.createAccess(pa, pcsrf, `{"name":"agent","groups":["`+ldaptest.ReaderGroupDN+`"],"allowed_ips":[`+agentNet+`]}`)
	if pc.Secret == "" {
		t.Fatal(pbody)
	}
	plain.st.Audit(ctx, "bob", "assistant.tool", "a/list_topics", map[string]any{"platform": "agent"})
	plain.srv.auth.SetClusters([]config.Cluster{{ID: "a", Access: &config.Access{OperatorGroups: []string{ldaptest.ReaderGroupDN}}}, {ID: "b"}})
	pb, _, _ = plain.login("bob", ldaptest.BobPassword)
	rec := plain.do(call{method: "GET", path: path, cookie: pb})
	var got []store.AuditEntry
	json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != 200 || list(got) != delegatedA {
		t.Errorf("a partial operator who is not a super administrator: %d %q", rec.Code, list(got))
	}
	plain.srv.auth.SetClusters(nil)
	pb, _, _ = plain.login("bob", ldaptest.BobPassword)
	if rec := plain.do(call{method: "GET", path: path, cookie: pb}); rec.Code != 403 {
		t.Errorf("a reader who is not a super administrator: %d", rec.Code)
	}

	// A token is not a session, a call in process and a person of an agent are not a super administrator.
	btok := e.createToken(bob, bcsrf, "claude")
	if rec := e.do(call{method: "GET", path: path, header: map[string]string{"Authorization": "Bearer " + btok.Secret}}); rec.Code != 401 {
		t.Errorf("a token: %d", rec.Code)
	}
	for _, u := range []auth.User{{Name: "bob", Role: auth.RoleReader, Super: true}, {Name: "bob", Role: auth.RoleReader, Super: true, Platform: "agent"}} {
		if code, body, err := e.srv.Call(ctx, u, "GET", path, nil); err != nil || code != 403 {
			t.Errorf("in process (platform %q): %d %s %v", u.Platform, code, body, err)
		}
	}
	if code, body := e.agent(c.Secret, "bob"); code != 200 || !strings.Contains(body, `"super":false`) {
		t.Errorf("through the agent: %d %s", code, body)
	}
}

// An access named with a "/" would have the lines of its door in the journal of a cluster: the name is refused, and an
// access that already has such a name can still be revoked.
func TestTheNameOfAnAccessHasNoSeparator(t *testing.T) {
	e := platformEnv(t)
	alice, acsrf, _ := e.login("alice", ldaptest.AlicePassword)
	g := `"groups":["` + ldaptest.ReaderGroupDN + `"],"allowed_ips":[` + agentNet + `]`
	for _, name := range []string{"prod/agent", "a b", "ag\\nent", "agent\\u0007", "é", strings.Repeat("a", 65)} {
		if code, _, b := e.createAccess(alice, acsrf, `{"name":"`+name+`",`+g+`}`); code != 400 || !strings.Contains(b, "letters, digits") {
			t.Errorf("%q: %d %s", name, code, b)
		}
	}
	for _, name := range []string{"Agent_1.x-2", strings.Repeat("a", 64)} {
		if code, _, b := e.createAccess(alice, acsrf, `{"name":"`+name+`",`+g+`}`); code != 201 {
			t.Errorf("%q: %d %s", name, code, b)
		}
	}
	// One made before the rule is revoked all the same.
	id, err := e.st.CreatePlatformAccess(context.Background(), store.PlatformAccess{Name: "prod/old", Hash: "h", CreatedBy: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if rec := e.do(call{method: "DELETE", path: "/api/v1/platform-accesses/" + strconv.FormatInt(id, 10), cookie: alice, csrf: acsrf}); rec.Code != 204 {
		t.Errorf("revoke: %d", rec.Code)
	}
}
