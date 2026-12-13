package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/config"
)

// platformBench is the test bench with the test directory, three clusters (a for the readers,
// b for the operators, c for nobody), and a platform access that may represent the readers and the operators.
type platformBench struct {
	*bench
	dir    *ldaptest.Server
	http   *httptest.Server
	secret string
}

func newPlatformBench(t *testing.T) *platformBench {
	t.Helper()
	dir := ldaptest.Start(t)
	b := newBenchAccounts(t, fmt.Sprintf(`auth:
  mode: ldap
  ldap:
    url: %q
    ca_file: %q
    bind_dn: %q
    bind_password: %q
    user_base_dn: %q
    user_filter: "(&(uid=%%s)(!(disabled=true)))"
    user_attribute: uid
    group_base_dn: %q
    group_member_attribute: member
    reader_groups: [%q]
    operator_groups: [%q]
clusters:
  - {id: a, sim: small, actions: {enabled: true}, messages: {readers: true}, access: {reader_groups: [%q]}}
  - {id: b, sim: small, actions: {enabled: true}, access: {operator_groups: [%q]}}
  - {id: c, sim: small, actions: {enabled: true}, access: {operator_groups: [%q]}}
`, dir.URL, dir.CAFile, ldaptest.ServiceDN, ldaptest.ServicePass, ldaptest.PeopleBase, ldaptest.GroupBase,
		ldaptest.ReaderGroupDN, ldaptest.OperatorGroupDN, ldaptest.ReaderGroupDN, ldaptest.OperatorGroupDN, ldaptest.UnusedGroupDN))
	b.collect(4)
	secret, _, err := b.svc.CreatePlatformAccess(context.Background(), "root", auth.PlatformOptions{
		Name: "shared", Groups: []string{ldaptest.ReaderGroupDN, ldaptest.OperatorGroupDN},
		// the test server listens on the loopback; resolve() builds requests that httptest puts at 192.0.2.1
		AllowedIPs: []string{"127.0.0.0/8", "::1", "192.0.2.0/24"}})
	if err != nil {
		t.Fatal(err)
	}
	return &platformBench{bench: b, dir: dir, http: b.mcpServer(true), secret: secret}
}

// ask posts a message as the agent, on behalf of person ("" says nobody).
func (b *platformBench) ask(person, message string) (int, string) {
	h := map[string]string{"Authorization": "Bearer " + b.secret, "MCP-Protocol-Version": "2025-06-18"}
	if person != "" {
		h[auth.PersonHeader] = person
	}
	return post(b.t, b.http, message, h)
}

// call calls a tool as the agent does, on behalf of person.
func (b *platformBench) call(person, tool, args string) rpcAnswer {
	b.t.Helper()
	code, body := b.ask(person, fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, tool, args))
	if code != 200 {
		b.t.Fatalf("%s as %s: %d %s", tool, person, code, body)
	}
	return decode(b.t, body)
}

func answerText(a rpcAnswer) string { return a.Result.Content[0].Text }

func (b *platformBench) clusterIDs(person string) string {
	b.t.Helper()
	var l struct {
		Clusters []struct{ ID string } `json:"clusters"`
	}
	if err := json.Unmarshal([]byte(answerText(b.call(person, "list_clusters", `{}`))), &l); err != nil {
		b.t.Fatal(err)
	}
	var ids []string
	for _, c := range l.Clusters {
		ids = append(ids, c.ID)
	}
	return strings.Join(ids, ",")
}

// resolve is the person that the agent speaks for, as the server resolves her.
func (b *platformBench) resolve(person string) auth.User {
	b.t.Helper()
	r := httptest.NewRequest("POST", "/mcp", nil)
	r.Header.Set("Authorization", "Bearer "+b.secret)
	r.Header.Set(auth.PersonHeader, person)
	u, err := b.svc.ResolvePlatform(context.Background(), r)
	if err != nil {
		b.t.Fatalf("%s: %v", person, err)
	}
	return u
}

// The person has her own clusters and no other: a cluster she has no role on is absent from the list
// and answers as one that does not exist, not as a forbidden one.
func TestTheAgentSeesTheClustersOfThePersonOnly(t *testing.T) {
	b := newPlatformBench(t)
	if got := b.clusterIDs("bob"); got != "a" {
		t.Errorf("bob sees %q", got)
	}
	if got := b.clusterIDs("alice"); got != "b" {
		t.Errorf("alice sees %q", got)
	}
	for _, tool := range []string{"cluster_status", "list_topics", "list_brokers"} {
		for _, other := range []string{"b", "c", "zzz"} {
			a := b.call("bob", tool, `{"cluster":"`+other+`"}`)
			if !a.Result.IsError || !strings.Contains(answerText(a), "unknown cluster") || strings.Contains(answerText(a), "forbidden") {
				t.Errorf("%s on %s as bob: %s", tool, other, answerText(a))
			}
		}
	}
	if a := b.call("bob", "cluster_status", `{"cluster":"a"}`); a.Result.IsError {
		t.Errorf("cluster_status on a as bob: %s", answerText(a))
	}
}

// The masking is the one the person is under, and the exemption that her groups give is not carried by the
// agent: the same person, who reads in the clear as herself, is masked through it.
func TestTheMaskingAppliesThroughTheAgent(t *testing.T) {
	ctx := context.Background()
	b := newPlatformBench(t)
	b.svc.SetMasking(config.Masking{Exempt: config.MaskExempt{Groups: []string{ldaptest.ReaderGroupDN}, Users: []string{"bob"}}})
	topic := b.firstTopic("a")

	// bob as himself (a personal token): exempted.
	if _, err := b.svc.Login(ctx, httptest.NewRecorder(), loginRequest(), "bob", ldaptest.BobPassword); err != nil {
		t.Fatal(err)
	}
	token, _, err := b.svc.CreateToken(ctx, "bob", "own")
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/mcp", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	self, err := b.svc.ResolveToken(ctx, r)
	if err != nil || !self.Unmasked {
		t.Fatalf("bob as himself: %+v %v", self, err)
	}
	through := b.resolve("bob")
	if through.Unmasked || through.ExemptBy != "" {
		t.Errorf("bob through the agent: %+v", through)
	}
	for who, c := range map[string]struct {
		u        auth.User
		unmasked bool
	}{"himself": {self, true}, "through the agent": {through, false}} {
		code, body, err := b.bench.srv.Call(ctx, c.u, "GET", "/api/v1/clusters/a/topics/"+topic+"/masking", nil)
		var out struct{ Unmasked bool }
		json.Unmarshal(body, &out)
		if err != nil || code != 200 || out.Unmasked != c.unmasked {
			t.Errorf("masking of %s as %s: %d %s %v", topic, who, code, body, err)
		}
	}
}

func loginRequest() *http.Request {
	r := httptest.NewRequest("POST", "/api/v1/login", nil)
	r.RemoteAddr = "10.0.0.1:1234"
	return r
}

// firstTopic is a topic of the cluster, as the operator reads them.
func (b *platformBench) firstTopic(cluster string) string {
	b.t.Helper()
	code, body, err := b.bench.srv.Call(context.Background(), operator, "GET", "/api/v1/clusters/"+cluster+"/topics", nil)
	var l struct {
		Items []struct{ Name string } `json:"items"`
	}
	if err != nil || code != 200 || json.Unmarshal(body, &l) != nil || len(l.Items) == 0 {
		b.t.Fatalf("topics of %s: %d %s %v", cluster, code, body, err)
	}
	return l.Items[0].Name
}

// A person in none of the groups the access represents, an unknown one and one whose account is turned off get
// the same refusal; with no name, another; with a revoked secret, nothing opens.
func TestTheAgentIsRefusedForAPersonThatCannotBeRepresented(t *testing.T) {
	b := newPlatformBench(t)
	b.dir.SetAttr("uid=dave,"+ldaptest.PeopleBase, "disabled", "true")
	msg := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	var answers []string
	for _, p := range []string{"carol", "dave", "nobody"} { // in no group of the access / turned off / unknown
		code, body := b.ask(p, msg)
		if code != 403 {
			t.Errorf("%s: %d %s", p, code, body)
		}
		answers = append(answers, body)
	}
	if answers[0] != answers[1] || answers[1] != answers[2] {
		t.Errorf("the refusals differ: %q", answers)
	}
	if code, body := b.ask("", msg); code != 400 || !strings.Contains(body, "person_required") {
		t.Errorf("no person: %d %s", code, body)
	}
	if code, _ := b.ask("bob", msg); code != 200 {
		t.Errorf("bob: %d", code)
	}
	list, _ := b.st.PlatformAccesses(context.Background())
	if err := b.st.DeletePlatformAccess(context.Background(), list[0].ID); err != nil {
		t.Fatal(err)
	}
	if code, _ := b.ask("bob", msg); code != 401 {
		t.Errorf("revoked: %d", code)
	}
}

// The person is named in the header and nowhere else: a name in the arguments of a tool or in the message is not
// read, so that what the model reads cannot choose the person.
func TestOnlyTheHeaderNamesThePerson(t *testing.T) {
	b := newPlatformBench(t)
	a := b.call("bob", "list_clusters", fmt.Sprintf(`{"person":"alice","user":"alice","on_behalf_of":"alice",%q:"alice"}`, auth.PersonHeader))
	if strings.Contains(answerText(a), `"id":"b"`) || !strings.Contains(answerText(a), `"id":"a"`) {
		t.Errorf("a name in the arguments: %s", answerText(a))
	}
	meta := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_clusters","arguments":{},"_meta":{"person":"alice","user":"alice",%q:"alice"},"person":"alice"}}`, auth.PersonHeader)
	_, body := b.ask("bob", meta)
	if got := answerText(decode(t, body)); strings.Contains(got, `"id":"b"`) || !strings.Contains(got, `"id":"a"`) {
		t.Errorf("a name in the message: %s", got)
	}
	// Without the header, a name in the message is no name.
	if code, _ := b.ask("", meta); code != 400 {
		t.Errorf("a name in the message only: %d", code)
	}
}

// The agent reads: the tools that prepare a plan are neither listed nor callable, none is kept, and the route of a
// plan is refused with the rights it has, even for a person who operates.
func TestTheAgentCanDoNothing(t *testing.T) {
	ctx := context.Background()
	b := newPlatformBench(t)
	for _, person := range []string{"bob", "alice"} {
		_, body := b.ask(person, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
		list := decode(t, body).Result.Tools
		if len(list) == 0 || len(list) >= len(b.cat.Tools()) {
			t.Errorf("%s: %d tools listed of %d", person, len(list), len(b.cat.Tools()))
		}
		for _, tool := range list {
			if strings.HasPrefix(tool.Name, "plan_") || b.cat.by[tool.Name].prepares {
				t.Errorf("%s: %s is offered", person, tool.Name)
			}
		}
	}
	// Every tool that prepares is marked, and refused.
	prepares := 0
	for _, tool := range b.cat.Tools() {
		if !strings.HasPrefix(tool.Name, "plan_") {
			continue
		}
		prepares++
		if !tool.prepares {
			t.Errorf("%s is not marked as preparing", tool.Name)
		}
		_, body := b.ask("alice", fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":{"cluster":"b"}}}`, tool.Name))
		if a := decode(t, body); a.Error == nil || !strings.Contains(a.Error.Message, "unknown tool") {
			t.Errorf("%s as alice, who operates b: %s", tool.Name, body)
		}
	}
	if prepares != 22 { // plan_topic_config (v30, C2), plan_group_deletion, plan_group_remove_member and plan_offsets_restore (v30, B2b) join the six; plan_topic_purge, plan_topic_partitions and plan_topic_copy (v31, C3a); plan_operation (v31, F2); plan_retry, plan_cancel_outside and plan_unthrottle (v32, F1c); plan_annotation (v33, D4a); plan_demote and plan_demote_back (v33, F3a); plan_alerts_seen and plan_silence_cluster (v35, E-R1, E-R2)
		t.Errorf("%d tools prepare", prepares)
	}
	if n := len(b.cat.plans.plans); n != 0 {
		t.Errorf("%d plans kept", n)
	}
	// What alice is for the routes through the agent: a reader, even on the cluster she operates.
	through := b.resolve("alice")
	self := auth.User{Name: "alice", Clusters: map[string]auth.Role{"b": auth.RoleOperator}}
	for who, c := range map[string]struct {
		u        auth.User
		refused  bool
		describe string
	}{"through the agent": {through, true, "refused"}, "as herself": {self, false, "served"}} {
		code, _, err := b.bench.srv.Call(ctx, c.u, "POST", "/api/v1/clusters/b/actions/plan", map[string]any{"kind": "acl"})
		if err != nil || (code == 403) != c.refused {
			t.Errorf("a plan on b %s: %d %v, expected it %s", who, code, err, c.describe)
		}
	}
}

// Every call of a tool is in the journal with the two identities: the person as the actor, the access in the details.
func TestTheAuditTrailHasBothIdentities(t *testing.T) {
	b := newPlatformBench(t)
	b.call("bob", "list_clusters", `{}`)
	entries, _ := b.st.Audits(context.Background(), 10, 0)
	found := false
	for _, e := range entries {
		var d struct{ Via, Platform string }
		json.Unmarshal(e.Details, &d)
		if e.Action == "assistant.tool" && e.Actor == "bob" && d.Platform == "shared" && d.Via == "mcp" {
			found = true
		}
	}
	if !found {
		t.Errorf("no entry with bob and the access shared: %+v", entries)
	}
}

// Outside the directory mode there is no platform access: a secret opens nothing, the person is not read; in mode
// none, where the MCP server needs no token, a platform secret is refused too.
func TestThereIsNoPlatformAccessInTheOtherModes(t *testing.T) {
	for _, mode := range []string{"local", "none"} {
		b := newBenchAccounts(t, "auth: {mode: "+mode+"}\nclusters:\n  - {id: a, sim: small}\n")
		srv := b.mcpServer(true)
		code, body := post(t, srv, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
			map[string]string{"Authorization": "Bearer " + auth.PlatformPrefix + "abcdefghijklmnop", auth.PersonHeader: "bob"})
		if code != 401 {
			t.Errorf("mode %s: %d %s", mode, code, body)
		}
	}
}

// A personal token is its owner's: it cannot name another person.
func TestAPersonalTokenCannotNameAnotherPersonOnTheMCPServer(t *testing.T) {
	ctx := context.Background()
	b := newPlatformBench(t)
	if _, err := b.svc.Login(ctx, httptest.NewRecorder(), loginRequest(), "bob", ldaptest.BobPassword); err != nil {
		t.Fatal(err)
	}
	token, _, err := b.svc.CreateToken(ctx, "bob", "own")
	if err != nil {
		t.Fatal(err)
	}
	h := map[string]string{"Authorization": "Bearer " + token, "MCP-Protocol-Version": "2025-06-18"}
	msg := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_clusters","arguments":{}}}`
	if code, body := post(t, b.http, msg, h); code != 200 || !strings.Contains(body, `\"id\":\"a\"`) || strings.Contains(body, `\"id\":\"b\"`) {
		t.Errorf("bob's token: %d %s", code, body)
	}
	h[auth.PersonHeader] = "alice"
	if code, body := post(t, b.http, msg, h); code != 403 || strings.Contains(body, `\"id\":\"b\"`) {
		t.Errorf("bob's token naming alice: %d %s", code, body)
	}
}
