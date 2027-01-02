package assistant

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/security"
)

// The teams of the tests: sales owns orders and clickstream, payments owns
// payments. The simulated cluster small has the topics orders, clickstream,
// payments, audit-log, legacy-events and hot-events; the groups billing,
// analytics, clickstream-agg and payments-svc. wide has no authorizer.
const governanceYAML = `
auth:
  mode: local
teams:
  - name: sales
    topics: ['^(orders|clickstream)$']
    groups: ['^(billing|analytics|clickstream)']
    principals: ['^User:(orders|clickstream)-']
  - name: payments
    topics: ['^payments$']
    groups: ['^payments-']
    principals: ['^User:payments-']
clusters:
  - {id: atelier, sim: small, actions: {enabled: true, security: true}}
  - {id: wide, sim: wide}
`

// The team, the description and the tags are in the detail and the lists of topics and groups.
func TestTheTeamAndTheCatalogueAreInTheTools(t *testing.T) {
	b := newBench(t, governanceYAML)
	b.collect(4)
	ctx := context.Background()
	if code, raw, _ := b.srv.Call(ctx, operator, "PUT", "/api/v1/clusters/atelier/topics/orders/catalog",
		map[string]any{"description": "Orders of the shop", "tags": []string{"pii", "core"}}); code != 200 {
		t.Fatalf("catalogue: %d %s", code, raw)
	}

	d := b.run("topic_detail", `{"cluster":"atelier","topic":"orders"}`)
	if d["team"] != "sales" || d["description"] != "Orders of the shop" || fmt.Sprint(d["tags"]) != "[core pii]" {
		t.Errorf("orders: team %v, description %v, tags %v", d["team"], d["description"], d["tags"])
	}
	d = b.run("topic_detail", `{"cluster":"atelier","topic":"payments"}`)
	if d["team"] != "payments" || d["description"] != nil || d["tags"] != nil {
		t.Errorf("payments: %v %v %v", d["team"], d["description"], d["tags"])
	}
	if d = b.run("topic_detail", `{"cluster":"atelier","topic":"audit-log"}`); d["team"] != nil {
		t.Errorf("audit-log: team %v", d["team"])
	}
	if g := b.run("group_detail", `{"cluster":"atelier","group":"billing"}`); g["team"] != "sales" {
		t.Errorf("billing: team %v", g["team"])
	}
	if g := b.run("group_detail", `{"cluster":"atelier","group":"payments-svc"}`); g["team"] != "payments" {
		t.Errorf("payments-svc: team %v", g["team"])
	}

	// The filters, and the team and the tags of what is listed.
	listed := func(tool, args string) (map[string]any, []string) {
		t.Helper()
		out := b.run(tool, args)
		key := map[string]string{"list_topics": "topics", "list_groups": "groups"}[tool]
		got := names(out[key], "name")
		slices.Sort(got)
		return out, got
	}
	out, got := listed("list_topics", `{"cluster":"atelier","team":"sales","limit":50}`)
	if fmt.Sprint(got) != "[clickstream orders]" || out["matched"] != 2.0 || out["topics_in_cluster"] != nil {
		t.Errorf("topics of sales: %v %v %v", got, out["matched"], out["topics_in_cluster"])
	}
	for _, it := range out["topics"].([]any) {
		if it.(map[string]any)["team"] != "sales" {
			t.Errorf("a topic of sales: %v", it)
		}
	}
	if _, got = listed("list_topics", `{"cluster":"atelier","team":"-","limit":50}`); slices.Contains(got, "orders") || slices.Contains(got, "payments") || !slices.Contains(got, "audit-log") {
		t.Errorf("topics of no team: %v", got)
	}
	out, got = listed("list_topics", `{"cluster":"atelier","tag":"pii"}`)
	if fmt.Sprint(got) != "[orders]" || fmt.Sprint(out["topics"].([]any)[0].(map[string]any)["tags"]) != "[core pii]" {
		t.Errorf("topics tagged pii: %v %v", got, out["topics"])
	}
	if _, got = listed("list_topics", `{"cluster":"atelier","tag":"pii","team":"payments"}`); len(got) != 0 {
		t.Errorf("pii and payments: %v", got)
	}
	out, got = listed("list_groups", `{"cluster":"atelier","team":"sales"}`)
	if fmt.Sprint(got) != "[analytics billing clickstream-agg]" || out["groups_in_cluster"] != nil || out["groups"].([]any)[0].(map[string]any)["team"] != "sales" {
		t.Errorf("groups of sales: %v %v", got, out)
	}
	if _, got = listed("list_groups", `{"cluster":"atelier","team":"payments"}`); fmt.Sprint(got) != "[payments-svc]" {
		t.Errorf("groups of payments: %v", got)
	}
	// Without a filter of team, the whole fleet is told, as before.
	if out, _ = listed("list_topics", `{"cluster":"atelier"}`); out["topics_in_cluster"] == nil {
		t.Errorf("unfiltered: %v", out)
	}
}

func TestTheTeamsTool(t *testing.T) {
	b := newBench(t, governanceYAML)
	b.collect(4)
	var api struct {
		Items []struct {
			Name                       string
			Topics, Groups, Principals int
		}
		None      struct{ Topics, Groups, Principals int }
		FlowState string `json:"flow_state"`
		Flow      []struct {
			Name    string
			Written float64
		}
	}
	b.apiGet("/clusters/atelier/teams", &api)
	out := b.run("teams", `{"cluster":"atelier"}`)
	got := out["teams"].([]any)
	if len(got) != 2 || len(api.Items) != 2 {
		t.Fatalf("teams: %v, API %+v", got, api)
	}
	for i, want := range api.Items {
		g := got[i].(map[string]any)
		if g["name"] != want.Name || int(g["topics"].(float64)) != want.Topics || int(g["groups"].(float64)) != want.Groups || int(g["principals"].(float64)) != want.Principals {
			t.Errorf("team %s: %v, API %+v", want.Name, g, want)
		}
	}
	if sales := got[0].(map[string]any); sales["name"] != "sales" || sales["topics"] != 2.0 || sales["groups"] != 3.0 || sales["principals"].(float64) < 2 || fmt.Sprint(sales["topic_names"]) != "[clickstream orders]" {
		t.Errorf("sales: %v", sales)
	}
	none := out["owned_by_no_team"].(map[string]any)
	if int(none["topics"].(float64)) != api.None.Topics || api.None.Topics == 0 {
		t.Errorf("no team: %v, API %+v", none, api.None)
	}
	// The flow and the rate written come from the same reading as the API's: the state, and each team's written rate.
	if out["flow_state"] != api.FlowState {
		t.Errorf("flow state: %v, API %q", out["flow_state"], api.FlowState)
	}
	if api.FlowState == "ok" {
		flow, _ := out["flow"].([]any)
		if len(flow) != len(api.Flow) {
			t.Fatalf("flow: %v, API %+v", flow, api.Flow)
		}
		for i, want := range api.Flow {
			g := flow[i].(map[string]any)
			if g["written"].(float64) != want.Written {
				t.Errorf("flow %d: %v, API %+v", i, g, want)
			}
			if _, ok := g["topics"].([]any); !ok {
				t.Errorf("flow %d has no topics: %v", i, g)
			}
		}
		if got[0].(map[string]any)["rate"] != api.Flow[0].Written {
			t.Errorf("rate of %v: %v, API %v", got[0].(map[string]any)["name"], got[0].(map[string]any)["rate"], api.Flow[0].Written)
		}
	} else if out["flow_note"] == nil {
		t.Errorf("no rates, and the tool does not say so: %v", out)
	}
	if out["link"] != "/c/atelier/org?tab=teams" {
		t.Errorf("link: %v", out["link"])
	}

	// No team declared: nothing is owned, and the tool says so.
	plain := newBench(t, "clusters:\n  - {id: demo, sim: small}\n")
	plain.collect(2)
	out = plain.run("teams", `{"cluster":"demo"}`)
	if len(out["teams"].([]any)) != 0 || !strings.Contains(out["note"].(string), "No team is declared") {
		t.Errorf("no teams: %v", out)
	}
}

// operations lists the operations of the rights of an API answer by effect.
func operations(rights []struct{ Operation, Effect string }, effect string) []string {
	out := []string{}
	for _, r := range rights {
		if r.Effect == effect {
			out = append(out, r.Operation)
		}
	}
	return out
}

func texts(v any) []string {
	out := []string{}
	list, _ := v.([]any)
	for _, s := range list {
		out = append(out, s.(string))
	}
	return out
}

func TestAccessTool(t *testing.T) {
	b := newBench(t, governanceYAML)
	b.collect(4)

	// The rights of a resource, as the API says them (the oracle).
	var oracle struct {
		Total    int
		Resource struct {
			ACLs       int
			Principals []struct {
				Principal string
				Rights    []struct{ Operation, Effect string }
			}
		}
	}
	b.apiGet("/clusters/atelier/security/access?resource=topic:orders", &oracle)
	out := b.run("access", `{"cluster":"atelier","resource":"topic:orders"}`)
	if out["state"] != "ok" || out["resource"] != "topic:orders" || int(out["principals_total"].(float64)) != oracle.Total || int(out["acls_covering"].(float64)) != oracle.Resource.ACLs {
		t.Fatalf("access to orders: %v, API %+v", out, oracle)
	}
	if out["link"] != "/c/atelier/t/orders?tab=access" || out["super_users_known"] != true {
		t.Errorf("link %v, super users known %v", out["link"], out["super_users_known"])
	}
	listed := out["principals"].([]any)
	if len(listed) != len(oracle.Resource.Principals) {
		t.Fatalf("%d principals, API %d", len(listed), len(oracle.Resource.Principals))
	}
	for i, want := range oracle.Resource.Principals {
		p := listed[i].(map[string]any)
		if p["principal"] != want.Principal || fmt.Sprint(texts(p["allow"])) != fmt.Sprint(operations(want.Rights, "allow")) || fmt.Sprint(texts(p["deny"])) != fmt.Sprint(operations(want.Rights, "deny")) {
			t.Errorf("principal %d: %v, API %+v", i, p, want)
		}
		if !strings.HasPrefix(p["link"].(string), "/c/atelier/security?") || !strings.Contains(p["link"].(string), "tab=principal") {
			t.Errorf("link of %v", p)
		}
	}
	// The producer of orders writes, and everyone reads.
	byName := map[string]map[string]any{}
	for _, p := range listed {
		byName[p.(map[string]any)["principal"].(string)] = p.(map[string]any)
	}
	if p := byName["User:orders-producer"]; p == nil || !slices.Contains(texts(p["allow"]), "Write") {
		t.Errorf("orders-producer: %v", p)
	}

	// A group, the cluster, a resource no ACL covers.
	if g := b.run("access", `{"cluster":"atelier","resource":"group:billing"}`); g["link"] != "/c/atelier/g/billing?view=access" {
		t.Errorf("group link: %v", g["link"])
	}
	if c := b.run("access", `{"cluster":"atelier","resource":"cluster"}`); c["resource"] != "cluster:kafka-cluster" || !strings.HasPrefix(c["link"].(string), "/c/atelier/security?") || !strings.Contains(c["link"].(string), "match=resource") {
		t.Errorf("cluster: %v %v", c["resource"], c["link"])
	}
	none := b.run("access", `{"cluster":"atelier","resource":"transactional_id:zzz"}`)
	if none["no_acl"] != true || !strings.Contains(none["without_acl"].(string), "only the super users") || none["principals"] != nil {
		t.Errorf("no ACL: %v", none)
	}

	// The rights of a principal: a denial and the host a right is bound to are told, and a bare name is a user.
	pr := b.run("access", `{"cluster":"atelier","principal":"contractor"}`)
	if pr["principal"] != "User:contractor" || pr["super_user"] != false || pr["link"] != "/c/atelier/security?principal=User%3Acontractor&tab=principal" {
		t.Errorf("contractor: %v %v %v", pr["principal"], pr["super_user"], pr["link"])
	}
	var denied, hosted bool
	for _, p := range pr["patterns"].([]any) {
		pm := p.(map[string]any)
		if pm["deny"] != nil && slices.Contains(texts(pm["deny"]), "Read") && pm["denied_by"] != nil && strings.Contains(texts(pm["denied_by"])[0], "deny Read on topic") {
			denied = true
		}
		if pm["from_hosts"] != nil && slices.Contains(texts(pm["from_hosts"]), "Write from 10.1.2.3: allow") {
			hosted = true
		}
	}
	if !denied || !hosted {
		t.Errorf("contractor: denial %v, host %v in %v", denied, hosted, pr["patterns"])
	}
	if su := b.run("access", `{"cluster":"atelier","principal":"User:koncierge"}`); su["super_user"] != true {
		t.Errorf("koncierge: %v", su["super_user"])
	}

	// One of resource and principal.
	for _, args := range []string{`{"cluster":"atelier"}`, `{"cluster":"atelier","resource":"topic:orders","principal":"alice"}`} {
		if _, err := b.cat.Run(context.Background(), b.env(operator), "access", json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), "one of them") {
			t.Errorf("%s: %v", args, err)
		}
	}

	// A cluster without authorizer says so: no list of principals that would read as nobody.
	for _, args := range []string{`{"cluster":"wide","resource":"topic:x"}`, `{"cluster":"wide","principal":"alice"}`} {
		w := b.run("access", args)
		if w["state"] != "no_authorizer" || !strings.Contains(w["problem"].(string), "no authorizer") || w["principals"] != nil || w["patterns"] != nil || w["link"] == nil {
			t.Errorf("wide %s: %v", args, w)
		}
	}
	if w := b.run("acls", `{"cluster":"wide"}`); w["state"] != "no_authorizer" || w["entries"] != nil || !strings.Contains(w["problem"].(string), "no authorizer") {
		t.Errorf("acls of wide: %v", w)
	}
}

func TestACLsTool(t *testing.T) {
	b := newBench(t, governanceYAML)
	b.collect(4)
	var oracle struct{ Total int }
	b.apiGet("/clusters/atelier/security/acls?principal=contractor", &oracle)
	out := b.run("acls", `{"cluster":"atelier","principal":"contractor"}`)
	if out["state"] != "ok" || int(out["acls_matched"].(float64)) != oracle.Total || oracle.Total == 0 {
		t.Fatalf("acls of contractor: %v, API %d", out, oracle.Total)
	}
	if out["link"] != "/c/atelier/security?principal=contractor&tab=acls" {
		t.Errorf("link: %v", out["link"])
	}
	// Entries: the operations of one resource, principal, host and permission together.
	total := 0
	var denial, reads map[string]any
	for _, e := range out["entries"].([]any) {
		m := e.(map[string]any)
		total += len(m["operations"].([]any))
		if m["permission"] == "deny" {
			denial = m
		}
		if m["permission"] == "allow" && m["host"] == "*" && slices.Contains(texts(m["operations"]), "Read") {
			reads = m
		}
	}
	// The flow's grouping: one group for the principal, its ACLs, denials and wide rights as the API's flow counts them.
	var flow security.Flow
	b.apiGet("/clusters/atelier/security/flow?principal=contractor", &flow)
	groups, _ := out["by_principal"].([]any)
	if len(groups) != len(flow.Principals) || len(groups) == 0 {
		t.Fatalf("by_principal: %v, flow %+v", out["by_principal"], flow.Principals)
	}
	g := groups[0].(map[string]any)
	if g["principal"] != flow.Principals[0].Name || int(g["acls"].(float64)) != flow.Principals[0].Count || int(g["denies"].(float64)) != flow.Principals[0].Denies || flow.Principals[0].Denies == 0 {
		t.Errorf("group %v, flow %+v", g, flow.Principals[0])
	}
	if total != oracle.Total {
		t.Errorf("entries hold %d operations, the API lists %d ACLs", total, oracle.Total)
	}
	if denial == nil || fmt.Sprint(denial["operations"]) != "[Read]" || denial["resource_type"] != "topic" || denial["principal"] != "User:contractor" {
		t.Errorf("denial: %v", denial)
	}
	if reads == nil || fmt.Sprint(reads["operations"]) != "[Read Describe]" {
		t.Errorf("reads: %v", reads)
	}

	// The filters.
	b.apiGet("/clusters/atelier/security/acls?permission=deny", &oracle)
	only := b.run("acls", `{"cluster":"atelier","permission":"deny"}`)
	if int(only["acls_matched"].(float64)) != oracle.Total {
		t.Errorf("denials: %v, API %d", only["acls_matched"], oracle.Total)
	}
	for _, e := range only["entries"].([]any) {
		if e.(map[string]any)["permission"] != "deny" {
			t.Errorf("an allowance among the denials: %v", e)
		}
	}
	// Covering: the ACLs that reach a topic, wildcards included.
	cov := b.run("acls", `{"cluster":"atelier","type":"topic","name":"orders","covering":true,"principal":"ops"}`)
	if int(cov["acls_matched"].(float64)) < 2 || !strings.Contains(cov["link"].(string), "match=resource") {
		t.Errorf("ACLs of ops covering orders: %v", cov)
	}
}

func TestQuotasTool(t *testing.T) {
	b := newBench(t, governanceYAML)
	b.collect(4)
	var oracle struct{ Total int }
	b.apiGet("/clusters/atelier/security/quotas", &oracle)
	all := b.run("quotas", `{"cluster":"atelier"}`)
	if all["state"] != "ok" || int(all["quotas_matched"].(float64)) != oracle.Total || oracle.Total == 0 {
		t.Fatalf("quotas: %v, API %d", all, oracle.Total)
	}
	var entities []string
	for _, q := range all["quotas"].([]any) {
		entities = append(entities, q.(map[string]any)["entity"].(string))
	}
	for _, want := range []string{"user (default)", "user contractor", "user contractor + client-id etl", "ip 10.9.9.9"} {
		if !slices.Contains(entities, want) {
			t.Errorf("no quota on %q in %v", want, entities)
		}
	}
	var limit float64
	for _, q := range all["quotas"].([]any) {
		if m := q.(map[string]any); m["entity"] == "user contractor" {
			limit = m["limits"].(map[string]any)["producer_byte_rate"].(float64)
		}
	}
	if limit != 1<<20 {
		t.Errorf("producer_byte_rate of contractor: %v", limit)
	}

	b.apiGet("/clusters/atelier/security/quotas?type=ip", &oracle)
	ips := b.run("quotas", `{"cluster":"atelier","type":"ip"}`)
	if int(ips["quotas_matched"].(float64)) != oracle.Total || ips["link"] != "/c/atelier/security?entity=ip&tab=quotas" {
		t.Errorf("ip quotas: %v, API %d", ips, oracle.Total)
	}
	for _, q := range ips["quotas"].([]any) {
		if e := q.(map[string]any)["entity"].(string); !strings.HasPrefix(e, "ip ") {
			t.Errorf("entity %q among the addresses", e)
		}
	}
	by := b.run("quotas", `{"cluster":"atelier","q":"contractor"}`)
	if n := len(by["quotas"].([]any)); n != 2 {
		t.Errorf("quotas of contractor: %d", n)
	}
	if _, err := b.cat.Run(context.Background(), b.env(operator), "quotas", json.RawMessage(`{"cluster":"atelier","type":"queue"}`)); err == nil || !strings.Contains(err.Error(), "invalid type") {
		t.Errorf("type queue: %v", err)
	}
}

// What cannot be read is told as it is, not as a list with nobody in it; and a long list fits.
func TestSecurityReadingsThatFailAreToldAndLongOnesFit(t *testing.T) {
	read := func(state, message string) map[string]any {
		return map[string]any{"state": state, "message": message, "at": t0.UnixMilli(), "settings": map[string]any{"super_users_known": false}, "total": 0, "items": []any{}}
	}
	cases := map[string]string{
		"denied":      "may not read",
		"unsupported": "does not support",
		"error":       "could not read it: broker 3 timed out",
	}
	for state, want := range cases {
		bodies := map[string]any{
			"/clusters/x/security/access": read(state, "broker 3 timed out"),
			"/clusters/x/security/acls":   read(state, "broker 3 timed out"),
			"/clusters/x/security/quotas": read(state, "broker 3 timed out"),
		}
		for tool, args := range map[string]string{"access": `{"cluster":"x","resource":"topic:t"}`, "acls": `{"cluster":"x"}`, "quotas": `{"cluster":"x"}`} {
			out := runFake(t, bodies, tool, args)
			if out["state"] != state || out["problem"] == nil || !strings.Contains(out["problem"].(string), want) {
				t.Errorf("%s, %s: %v", tool, state, out)
			}
			for _, key := range []string{"principals", "entries", "quotas"} {
				if out[key] != nil {
					t.Errorf("%s, %s: %s listed", tool, state, key)
				}
			}
		}
	}

	// 400 principals with long names: the answer fits, and says how many were left out.
	var principals []any
	for i := 0; i < 400; i++ {
		principals = append(principals, map[string]any{"principal": long("User:app", i, 120), "rights": []any{
			map[string]any{"operation": "Read", "effect": "allow", "acls": []any{}}, map[string]any{"operation": "Write", "effect": "allow", "acls": []any{}}}})
	}
	bodies := map[string]any{"/clusters/x/security/access": map[string]any{"state": "ok", "at": t0.UnixMilli(), "settings": map[string]any{"super_users_known": true},
		"total": 400, "resource": map[string]any{"resource_type": "topic", "name": "t", "acls": 400, "principals": principals}}}
	out := runFake(t, bodies, "access", `{"cluster":"x","resource":"topic:t","limit":100}`)
	if out["principals_total"] != 400.0 || out["cut"] == nil || len(out["principals"].([]any)) >= 100 {
		t.Errorf("long list: total %v, cut %v, %d listed", out["principals_total"], out["cut"], len(out["principals"].([]any)))
	}
}

// The tools of the security ask the API as the person: a cluster where it has no role answers as one
// that does not exist, over a personal token as in the panel, and a reader reads but prepares nothing.
func TestSecurityToolsKeepTheRolesOfThePerson(t *testing.T) {
	b := newBenchAccounts(t, `auth: {mode: local}
clusters:
  - {id: a, sim: small, actions: {enabled: true, security: true}}
  - {id: b, sim: small, actions: {enabled: true, security: true}}
  - {id: c, sim: small, actions: {enabled: true, security: true}}
`)
	b.collect(4)
	ctx := context.Background()
	b.addLocal("alice", auth.RoleNone, map[string]string{"a": "operator", "b": "reader", "c": "none"})

	// Over MCP, with a personal token.
	token, _, err := b.svc.CreateToken(ctx, "alice", "claude")
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeLLM{}
	fake.script = func(msgs []map[string]any) (int, string) {
		if msgs[len(msgs)-1]["role"] == "tool" {
			return 200, say("That cluster is not known to you.")
		}
		return 200, callTool("c1", "access", `{"cluster":"c","resource":"topic:orders"}`)
	}
	srv := b.serveAll(fake.serve(t))
	bearer := map[string]string{"Authorization": "Bearer " + token, "MCP-Protocol-Version": "2025-06-18"}
	call := func(tool, args string) rpcAnswer {
		t.Helper()
		_, body := post(t, srv, fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, tool, args), bearer)
		return decode(t, body)
	}
	text := func(a rpcAnswer) string { return a.Result.Content[0].Text }

	list := call("list_clusters", `{}`)
	if s := text(list); !strings.Contains(s, `"id":"a"`) || !strings.Contains(s, `"id":"b"`) || strings.Contains(s, `"id":"c"`) {
		t.Errorf("list_clusters: %s", s)
	}
	zzz := call("access", `{"cluster":"zzz","resource":"topic:orders"}`)
	if !zzz.Result.IsError || !strings.Contains(text(zzz), "unknown cluster") {
		t.Fatalf("a cluster that does not exist: %v", text(zzz))
	}
	for tool, args := range map[string]string{
		"access":       `{"cluster":"c","resource":"topic:orders"}`,
		"acls":         `{"cluster":"c"}`,
		"quotas":       `{"cluster":"c"}`,
		"teams":        `{"cluster":"c"}`,
		"topic_detail": `{"cluster":"c","topic":"orders"}`,
		"plan_acl":     `{"cluster":"c","recipe":"producer","principal":"x","topic":"orders"}`,
	} {
		// The same answer as for a cluster that does not exist: it does not tell that c is there.
		if a := call(tool, args); !a.Result.IsError || text(a) != text(zzz) {
			t.Errorf("%s on c: %v %s, want %s", tool, a.Result.IsError, text(a), text(zzz))
		}
	}
	// b is read, not acted on.
	for tool, args := range map[string]string{"access": `{"cluster":"b","resource":"topic:orders"}`, "acls": `{"cluster":"b","principal":"ops"}`, "quotas": `{"cluster":"b"}`, "teams": `{"cluster":"b"}`} {
		if a := call(tool, args); a.Result.IsError {
			t.Errorf("%s on b: %s", tool, text(a))
		}
	}
	if a := call("plan_acl", `{"cluster":"b","recipe":"producer","principal":"x","topic":"orders"}`); !a.Result.IsError || !strings.Contains(text(a), "operator role required") {
		t.Errorf("plan_acl on b: %s", text(a))
	}
	if a := call("plan_acl", `{"cluster":"a","recipe":"producer","principal":"x","topic":"orders"}`); a.Result.IsError || !strings.Contains(text(a), "/security?plan=") {
		t.Errorf("plan_acl on a: %s", text(a))
	}
	// The role is read at each call: alice loses a, and a is unknown to her.
	if err := b.st.UpdateUserRoles(ctx, "alice", "none", map[string]string{"a": "none", "b": "reader", "c": "none"}); err != nil {
		t.Fatal(err)
	}
	if a := call("access", `{"cluster":"a","resource":"topic:orders"}`); !a.Result.IsError || text(a) != text(zzz) {
		t.Errorf("access on a after the change: %s", text(a))
	}

	// In the panel, with a session.
	p := signIn(t, srv, "alice")
	status, raw := p.do("POST", "/api/v1/assistant/chat", map[string]any{"messages": []map[string]string{{"role": "user", "content": "Who can write to orders on c?"}}, "page": "/c/b", "lang": "en", "tz": "UTC"})
	var ans chatAnswer
	if err := json.Unmarshal([]byte(raw), &ans); err != nil || status != 200 {
		t.Fatalf("chat: %d %s", status, raw)
	}
	if len(ans.Steps) != 1 || ans.Steps[0].Tool != "access" || ans.Steps[0].OK || !strings.Contains(ans.Steps[0].Error, "unknown cluster") {
		t.Errorf("steps: %+v", ans.Steps)
	}
	// The model is not told of c either.
	if sys := fake.requests[0]["messages"].([]any)[0].(map[string]any)["content"].(string); strings.Contains(sys, `"id":"c"`) || !strings.Contains(sys, `"id":"b"`) {
		t.Errorf("the clusters in the prompt: %s", sys)
	}
}

// The touches of a principal are those of the API, told with their limit; when the API gives none,
// the tool says why.
func TestAccessToolGivesTheTouches(t *testing.T) {
	b := newBench(t, governanceYAML)
	b.collect(4)
	var oracle struct {
		Touches *struct {
			Topics, Groups struct{ Covered, Used int }
			Last           int64
		}
		TouchesAbsent string `json:"touches_absent"`
	}
	b.apiGet("/clusters/atelier/security/access?principal=User:contractor", &oracle)
	out := b.run("access", `{"cluster":"atelier","principal":"contractor"}`)
	if oracle.Touches == nil {
		t.Fatalf("the API gives no touches (%s)", oracle.TouchesAbsent)
	}
	tc, ok := out["touches"].(map[string]any)
	if !ok || out["touches_absent"] != nil {
		t.Fatalf("touches: %v", out)
	}
	for key, want := range map[string]struct{ Covered, Used int }{"topics_written": oracle.Touches.Topics, "groups_active": oracle.Touches.Groups} {
		got := tc[key].(map[string]any)
		if int(got["covered"].(float64)) != want.Covered || int(got["used"].(float64)) != want.Used {
			t.Errorf("%s: %v, API %+v", key, got, want)
		}
	}
	if note, _ := tc["note"].(string); !strings.Contains(note, "24 hours") || !strings.Contains(note, "not what this principal did") {
		t.Errorf("limit not told: %v", tc["note"])
	}
	// A resource has no touches.
	if r := b.run("access", `{"cluster":"atelier","resource":"topic:orders"}`); r["touches"] != nil || r["touches_absent"] != nil {
		t.Errorf("touches on a resource: %v", r)
	}
	// Why there are none.
	for reason, want := range map[string]string{"acls_unreadable": "ACLs could not be read", "no_collection": "no measure"} {
		bodies := map[string]any{"/clusters/x/security/access": map[string]any{"state": "ok", "at": t0.UnixMilli(), "settings": map[string]any{"super_users_known": true},
			"total": 0, "principal": map[string]any{"principal": "User:a", "patterns": []any{}}, "touches_absent": reason}}
		o := runFake(t, bodies, "access", `{"cluster":"x","principal":"a"}`)
		if o["touches"] != nil || !strings.Contains(fmt.Sprint(o["touches_absent"]), want) {
			t.Errorf("%s: %v", reason, o)
		}
	}
}

// The accounts tool lists what the API lists, filters like the screen, says when the accounts cannot be
// read, and carries nothing that looks like a secret.
func TestAccountsTool(t *testing.T) {
	b := newBench(t, governanceYAML)
	b.collect(4)
	var oracle struct {
		Total int
		Items []struct {
			Name       string
			Mechanisms []struct {
				Mechanism  string
				Iterations int
			}
			Team     string
			ACLCount *int `json:"acl_count"`
			Quotas   map[string]struct {
				Value float64
				Level string
			}
		}
	}
	b.apiGet("/clusters/atelier/security/users", &oracle)
	if oracle.Total < 2 {
		t.Fatalf("the bench has %d accounts", oracle.Total)
	}
	out := b.run("accounts", `{"cluster":"atelier","limit":100}`)
	list, _ := out["accounts"].([]any)
	if out["state"] != "ok" || int(out["accounts_matched"].(float64)) != oracle.Total || len(list) != len(oracle.Items) || out["link"] != "/c/atelier/security?tab=users" {
		t.Fatalf("accounts: %v, API %d", out, oracle.Total)
	}
	for i, want := range oracle.Items {
		got := list[i].(map[string]any)
		mechs := got["mechanisms"].([]any)
		if got["name"] != want.Name || len(mechs) != len(want.Mechanisms) || (want.Team != "" && got["team"] != want.Team) {
			t.Errorf("account %d: %v, API %+v", i, got, want)
		}
		for j, m := range want.Mechanisms {
			if mm := mechs[j].(map[string]any); mm["mechanism"] != m.Mechanism || int(mm["iterations"].(float64)) != m.Iterations {
				t.Errorf("account %s mechanism %d: %v, API %+v", want.Name, j, mm, m)
			}
		}
		if want.ACLCount == nil || got["acls"] == nil || int(got["acls"].(float64)) != *want.ACLCount {
			t.Errorf("account %s: acls %v, API %v", want.Name, got["acls"], want.ACLCount)
		}
		// An empty quotas says that none applies; it is there whenever the API read the quotas.
		gq, ok := got["quotas"].(map[string]any)
		if !ok || len(gq) != len(want.Quotas) {
			t.Errorf("account %s: quotas %v, API %v", want.Name, got["quotas"], want.Quotas)
		}
		for k, w := range want.Quotas {
			if g, _ := gq[k].(map[string]any); g == nil || g["value"] != w.Value || g["level"] != w.Level {
				t.Errorf("account %s: quota %s %v, API %+v", want.Name, k, gq[k], w)
			}
		}
		for key := range got {
			if !slices.Contains([]string{"name", "mechanisms", "team", "acls", "quotas", "super_user", "admin", "reads", "reads_more", "writes", "writes_more", "review"}, key) {
				t.Errorf("account %s carries %q", want.Name, key)
			}
		}
	}
	if raw, _ := json.Marshal(out); regexp.MustCompile(`(?i)password|secret|salt|stored_?key|server_?key`).Match(raw) {
		t.Errorf("a secret-like field: %s", raw)
	}

	// The filters, as the API takes them; the link keeps them.
	name := oracle.Items[0].Name
	var one struct{ Total int }
	b.apiGet("/clusters/atelier/security/users?q="+name, &one)
	f := b.run("accounts", `{"cluster":"atelier","q":"`+name+`"}`)
	if int(f["accounts_matched"].(float64)) != one.Total || one.Total == 0 || f["link"] != "/c/atelier/security?q="+name+"&tab=users" {
		t.Errorf("q: %v, API %d", f, one.Total)
	}
	var noACL struct {
		Total        int
		WildcardACLs *int `json:"wildcard_acls"`
	}
	b.apiGet("/clusters/atelier/security/users?no_acl=1&mechanism=SCRAM-SHA-256&team=-", &noACL)
	n := b.run("accounts", `{"cluster":"atelier","no_acl":true,"mechanism":"SCRAM-SHA-256","team":"-"}`)
	if int(n["accounts_matched"].(float64)) != noACL.Total || noACL.WildcardACLs == nil || n["note"] == nil || !strings.Contains(n["link"].(string), "no_acl=1") {
		t.Errorf("no_acl: %v, API %+v", n, noACL)
	}
	if _, err := b.cat.Run(context.Background(), b.env(operator), "accounts", json.RawMessage(`{"cluster":"atelier","mechanism":"PLAIN"}`)); err == nil {
		t.Errorf("an unknown mechanism is accepted")
	}

	// Unreadable: said, no list that would read as no account.
	for state, want := range map[string]string{"denied": "may not read", "no_authorizer": "no authorizer", "error": "could not read it"} {
		o := runFake(t, map[string]any{"/clusters/x/security/users": map[string]any{"state": state, "message": "boom", "at": t0.UnixMilli(), "total": 0, "items": []any{}}}, "accounts", `{"cluster":"x"}`)
		if o["state"] != state || o["accounts"] != nil || !strings.Contains(fmt.Sprint(o["problem"]), want) {
			t.Errorf("%s: %v", state, o)
		}
	}
}

// The inventory of the objects that the teams own, as the API serves it, and the principals no ACL names.
func TestTheTeamsToolListsTheObjects(t *testing.T) {
	b := newBench(t, governanceYAML)
	b.collect(4)
	var api struct {
		Items []struct {
			Name                 string
			PrincipalsWithoutACL *int `json:"principals_without_acl"`
		}
		None struct {
			PrincipalsWithoutACL *int `json:"principals_without_acl"`
		}
	}
	b.apiGet("/clusters/atelier/teams", &api)
	plain := b.run("teams", `{"cluster":"atelier"}`)
	if plain["objects"] != nil {
		t.Errorf("objects without being asked: %v", plain["objects"])
	}
	for i, tm := range plain["teams"].([]any) {
		got, there := tm.(map[string]any)["principals_without_acl"]
		if api.Items[i].PrincipalsWithoutACL == nil || !there || int(got.(float64)) != *api.Items[i].PrincipalsWithoutACL {
			t.Errorf("principals_without_acl of %s: %v, API %v", api.Items[i].Name, got, api.Items[i].PrincipalsWithoutACL)
		}
	}
	var oracle struct {
		Total  int
		Counts map[string]int
		None   int
	}
	b.apiGet("/clusters/atelier/teams/objects?type=principal", &oracle)
	out := b.run("teams", `{"cluster":"atelier","objects":"principal","limit":3}`)
	objs := out["objects"].(map[string]any)
	if int(objs["total"].(float64)) != oracle.Total || oracle.Total < 4 || len(objs["items"].([]any)) != 3 || objs["shown"] != 3.0 {
		t.Errorf("objects: %v, API %+v", objs, oracle)
	}
	for _, it := range objs["items"].([]any) {
		if it.(map[string]any)["type"] != "principal" {
			t.Errorf("a principal asked for: %v", it)
		}
	}
	if objs["link"] != "/c/atelier/org?as=objects&tab=teams&type=principal" {
		t.Errorf("link: %v", objs["link"])
	}
	// The facets are the API's: the topics of no team.
	b.apiGet("/clusters/atelier/teams/objects?type=topic&team=-", &oracle)
	out = b.run("teams", `{"cluster":"atelier","objects":"topic","team":"-"}`)
	objs = out["objects"].(map[string]any)
	if int(objs["total"].(float64)) != oracle.Total || int(objs["counts"].(map[string]any)["topic"].(float64)) != oracle.Counts["topic"] || oracle.Total == 0 {
		t.Errorf("topics of no team: %v, API %+v", objs, oracle)
	}
	if _, err := b.cat.Run(context.Background(), b.env(operator), "teams", json.RawMessage(`{"cluster":"atelier","objects":"queue"}`)); err == nil || !strings.Contains(err.Error(), "invalid objects") {
		t.Errorf("invalid objects: %v", err)
	}
	// A team without objects would be ignored: it is refused, with the way to ask.
	if _, err := b.cat.Run(context.Background(), b.env(operator), "teams", json.RawMessage(`{"cluster":"atelier","team":"sales"}`)); err == nil || !strings.Contains(err.Error(), "give objects") {
		t.Errorf("team without objects: %v", err)
	}
}

// Without the ACLs, a team does not say how many principals have none.
func TestTheTeamsToolDoesNotCountWhatItCannotRead(t *testing.T) {
	bodies := map[string]any{"/clusters/x/teams": map[string]any{"items": []any{map[string]any{"name": "sales", "topics": 1, "groups": 0, "principals": 2,
		"topic_names": []any{"a"}, "group_names": []any{}, "principal_names": []any{"User:a"}}},
		"none":       map[string]any{"topics": 0, "groups": 0, "principals": 0, "topic_names": []any{}, "group_names": []any{}, "principal_names": []any{}},
		"principals": "denied", "flow": []any{}, "flow_state": "no_rates"}}
	out := runFake(t, bodies, "teams", `{"cluster":"x"}`)
	if _, there := out["teams"].([]any)[0].(map[string]any)["principals_without_acl"]; there {
		t.Errorf("a count without the ACLs: %v", out["teams"])
	}
}

// The scope of the quotas is the API's, and its exceptions are written as the entities are.
func TestTheQuotasToolSaysWhomEachOneAppliesTo(t *testing.T) {
	b := newBench(t, governanceYAML)
	b.collect(4)
	var api struct {
		Items []struct {
			Entity  []struct{ Type, Name string }
			Applies struct {
				Level      string
				Except     [][]struct{ Type, Name string }
				ExceptMore int `json:"except_more"`
				Nobody     bool
			}
		}
	}
	b.apiGet("/clusters/atelier/security/quotas?limit=1000", &api)
	out := b.run("quotas", `{"cluster":"atelier","limit":100}`)
	rows := out["quotas"].([]any)
	if len(rows) != len(api.Items) || len(rows) == 0 {
		t.Fatalf("quotas: %d, API %d", len(rows), len(api.Items))
	}
	byEntity := map[string]map[string]any{}
	for _, r := range rows {
		m := r.(map[string]any)
		byEntity[m["entity"].(string)] = m["applies"].(map[string]any)
	}
	var withException int
	for _, it := range api.Items {
		parts := []string{}
		for _, e := range it.Entity {
			name := e.Name
			if name == "" {
				name = "(default)"
			}
			parts = append(parts, e.Type+" "+name)
		}
		ap := byEntity[strings.Join(parts, " + ")]
		if ap == nil || ap["level"] != it.Applies.Level || ap["nobody"] != it.Applies.Nobody || len(ap["except"].([]any)) != len(it.Applies.Except) {
			t.Errorf("%v: %v, API %+v", parts, ap, it.Applies)
		}
		if len(it.Applies.Except) > 0 {
			withException++
		}
	}
	// The user contractor has a quota of its own and one with the client-id etl: the second is an exception of the first.
	if c := byEntity["user contractor"]; c["level"] != "user" || fmt.Sprint(c["except"]) != "[user contractor + client-id etl]" {
		t.Errorf("contractor: %v", c)
	}
	if d := byEntity["user (default)"]; d["default"] != true || d["level"] != "user_default" || len(d["except"].([]any)) == 0 {
		t.Errorf("default of the users: %v", d)
	}
	if ip := byEntity["ip 10.9.9.9"]; ip["level"] != "ip" || len(ip["except"].([]any)) != 0 || ip["nobody"] != false {
		t.Errorf("ip: %v", ip)
	}
}

// A quota that nobody reads says so, and an exception beyond five is counted.
func TestTheQuotasToolSaysNobodyAndTheExceptionsLeftOut(t *testing.T) {
	ent := func(typ, name string) []any { return []any{map[string]any{"type": typ, "name": name}} }
	bodies := map[string]any{"/clusters/x/security/quotas": map[string]any{"state": "ok", "at": t0.UnixMilli(), "total": 2, "items": []any{
		map[string]any{"entity": ent("client-id", "web"), "values": map[string]any{"producer_byte_rate": 1},
			"applies": map[string]any{"level": "client", "default": false, "except": []any{}, "except_more": 0, "nobody": true}},
		map[string]any{"entity": ent("user", ""), "values": map[string]any{"producer_byte_rate": 1},
			"applies": map[string]any{"level": "user_default", "default": true, "except": [][]map[string]any{{{"type": "user", "name": "a"}}}, "except_more": 4, "nobody": false}},
	}}}
	out := runFake(t, bodies, "quotas", `{"cluster":"x"}`)
	rows := out["quotas"].([]any)
	if a := rows[0].(map[string]any)["applies"].(map[string]any); a["nobody"] != true || a["level"] != "client" {
		t.Errorf("nobody: %v", a)
	}
	if a := rows[1].(map[string]any)["applies"].(map[string]any); a["except_more"] != 4.0 || fmt.Sprint(a["except"]) != "[user a]" || a["default"] != true {
		t.Errorf("more: %v", a)
	}
}

// The facts of each team reach the tool as the API serves them.
func TestTheTeamsToolSaysTheFacts(t *testing.T) {
	b := newBench(t, governanceYAML)
	b.collect(4)
	out := b.run("teams", `{"cluster":"atelier","objects":"all","team":"sales,payments","limit":100}`)
	sales := out["teams"].([]any)[0].(map[string]any)
	if _, there := sales["bytes"]; !there || sales["late"] == nil || out["summary"].(map[string]any)["topics"] == nil {
		t.Errorf("sales %v, summary %v", sales, out["summary"])
	}
	seen := map[string]bool{}
	for _, it := range out["objects"].(map[string]any)["items"].([]any) {
		o := it.(map[string]any)
		seen[o["team"].(string)] = true
		if o["rule"] == nil || (o["type"] == "topic" && o["bytes"] == nil) {
			t.Errorf("an object: %v", o)
		}
	}
	if !seen["sales"] || !seen["payments"] {
		t.Errorf("several teams: %v", seen)
	}
}

// The tool proposes a rule and the screen to save it on, and writes nothing, whoever asks.
func TestTheTeamsToolProposesAndNeverWrites(t *testing.T) {
	b := newBench(t, governanceYAML)
	b.collect(4)
	for _, tool := range b.cat.Tools() {
		if tool.Name == "teams" && tool.writes {
			t.Fatal("teams writes")
		}
	}
	for _, u := range []auth.User{{Name: "rita", Role: auth.RoleReader}, {Name: "root", Role: auth.RoleOperator, Super: true}} {
		run := func(args string) string {
			out, err := b.cat.Run(context.Background(), b.env(u), "teams", json.RawMessage(args))
			if err != nil {
				t.Fatalf("%s %s: %v", u.Name, args, err)
			}
			raw := out
			return strings.ReplaceAll(string(raw), `\u0026`, "&")
		}
		list := run(`{"cluster":"atelier","objects":"topic","team":"-"}`)
		if !strings.Contains(list, `"proposed":{`) || !strings.Contains(list, "give=topic%3A") || !strings.Contains(list, "rule=%5E") || !strings.Contains(list, "super administrator") {
			t.Errorf("%s: %s", u.Name, list)
		}
		one := run(`{"cluster":"atelier","give":"topic:audit-log","team":"sales"}`)
		if !strings.Contains(one, `"takes":[`) || !strings.Contains(one, `"gains":[`) || !strings.Contains(one, "give=topic%3Aaudit-log&rule=%5Eaudit-") || !strings.Contains(one, "super administrator") {
			t.Errorf("%s: %s", u.Name, one)
		}
	}
	if _, err := b.cat.Run(context.Background(), b.env(operator), "teams", json.RawMessage(`{"cluster":"atelier","pattern":"^a"}`)); err == nil {
		t.Errorf("a pattern without an object")
	}
}

// A rate that is not measured is absent from the flow, not 0.
func TestTheTeamsToolLeavesOutTheFlowRatesItDoesNotKnow(t *testing.T) {
	empty := []any{}
	bodies := map[string]any{"/clusters/x/teams": map[string]any{"items": empty, "none": map[string]any{}, "principals": "ok", "flow_state": "ok",
		"flow": []any{map[string]any{"name": "sales", "written": 0, "written_unknown": true,
			"topics": []any{map[string]any{"name": "a", "rate": 0, "rate_unknown": true}},
			"groups": []any{map[string]any{"name": "g", "rate": 0, "rate_unknown": true, "reads": []any{map[string]any{"topic": "a", "rate": 0, "rate_unknown": true}}}}},
			map[string]any{"name": "pay", "written": 0, "topics": []any{map[string]any{"name": "b", "rate": 0}}, "groups": empty}}}}
	flow, _ := json.Marshal(runFake(t, bodies, "teams", `{"cluster":"x"}`)["flow"])
	want := `[{"groups":[{"name":"g","reads":[{"topic":"a"}]}],"more_groups":0,"more_topics":0,"name":"sales","topics":[{"name":"a"}]},` +
		`{"groups":[],"more_groups":0,"more_topics":0,"name":"pay","topics":[{"name":"b","rate":0}],"written":0}]`
	if string(flow) != want {
		t.Errorf("flow: %s", flow)
	}
}

func TestTheTeamsToolSaysWhatAProposalDoesNotCount(t *testing.T) {
	bodies := map[string]any{"/clusters/x/teams": map[string]any{"items": []any{}, "none": map[string]any{}, "principals": "ok", "flow_state": "no_rates"},
		"/clusters/x/teams/objects": map[string]any{"total": 0, "items": []any{}, "partial": true, "unread": []any{"y"}, "groups_incomplete": []any{"z"}}}
	out := runFake(t, bodies, "teams", `{"cluster":"x","objects":"all","team":"-"}`)
	objs := out["objects"].(map[string]any)
	if objs["partial"] != true || fmt.Sprint(objs["unread"], objs["groups_incomplete"]) != "[y] [z]" || !strings.Contains(out["give_note"].(string), "give") {
		t.Errorf("objects: %v, %v", objs, out["give_note"])
	}
}

// The ACLs come with what the screen draws of them, by row of topics, asked with the same filters; what is not read is not zero.
func TestACLsToolTellsTheRightsByTopic(t *testing.T) {
	b := newBench(t, governanceYAML)
	b.collect(4)
	var screen struct {
		Rows   []security.TopicRow
		Beyond security.Beyond
	}
	b.apiGet("/clusters/atelier/security/rights", &screen)
	out := b.run("acls", `{"cluster":"atelier"}`)
	rows, _ := out["by_topic"].([]any)
	if len(rows) != min(len(screen.Rows), 20) || len(rows) == 0 {
		t.Fatalf("by_topic: %d rows, screen %d", len(rows), len(screen.Rows))
	}
	first := rows[0].(map[string]any)
	if !strings.HasPrefix(first["resource"].(string), screen.Rows[0].Name) {
		t.Errorf("first row %v, screen %v", first, screen.Rows[0].Name)
	}
	if out["open_to_everyone"] == nil || screen.Beyond.Uncovered == nil ||
		out["topics_without_acl"].(map[string]any)["count"] != float64(screen.Beyond.Uncovered.Count) {
		t.Errorf("open %v, without %v, screen %+v", out["open_to_everyone"], out["topics_without_acl"], screen.Beyond.Uncovered)
	}
	if g, _ := out["consumer_groups_named"].(map[string]any); g == nil || g["count"] != float64(screen.Beyond.Groups.Named.Count) || len(g["sample"].([]any)) != len(screen.Beyond.Groups.Named.Sample) {
		t.Errorf("consumer groups named: %v, screen %+v", out["consumer_groups_named"], screen.Beyond.Groups)
	}
	if other := b.run("acls", `{"cluster":"atelier","type":"group"}`); other["by_topic"] != nil {
		t.Errorf("rows of topics on the ACLs of consumer groups: %v", other["by_topic"])
	}

	// 48 rows of long names, the topics not read: the answer fits and nothing is counted.
	var rowsIn []any
	for i := 0; i < 48; i++ {
		var parties []any
		for j := 0; j < 60; j++ {
			parties = append(parties, map[string]any{"principal": long("User:app", j, 120), "effect": "allow"})
		}
		rowsIn = append(rowsIn, map[string]any{"pattern": "literal", "name": long("topic", i, 200), "writers": parties, "readers": parties})
	}
	ok := map[string]any{"state": "ok", "at": t0.UnixMilli(), "total": 0, "items": []any{}}
	cut := runFake(t, map[string]any{"/clusters/x/security/acls": ok,
		"/clusters/x/security/rights": map[string]any{"state": "ok", "at": t0.UnixMilli(), "rows": rowsIn, "rows_more": map[string]any{"rows": 5}}}, "acls", `{"cluster":"x"}`)
	shown := len(cut["by_topic"].([]any))
	if shown == 0 || cut["by_topic_more"] != float64(53-shown) || cut["topics_without_acl"] != nil || cut["topics_not_read"] == nil {
		t.Errorf("cut: %d shown, more %v, %v", shown, cut["by_topic_more"], cut["topics_without_acl"])
	}
	if open := cut["open_to_everyone"].(map[string]any); open["topics_read"] != nil {
		t.Errorf("topics counted without being read: %v", open)
	}
}

// What the screen Accounts says of each account, and nothing of it when the ACLs are not read.
func TestTheAccountsToolSaysWhatTheScreenSays(t *testing.T) {
	ok := map[string]any{"state": "ok", "at": t0.UnixMilli()}
	app := map[string]any{"name": "app", "mechanisms": []any{}, "super_user": nil, "admin": false, "reads": []any{map[string]any{"pattern": "prefixed", "name": "orders."}},
		"reads_more": 2, "writes": []any{}, "review": []any{map[string]any{"reason": "gone_topic", "topic": "old", "more": 1}}}
	idle := map[string]any{"name": "idle", "mechanisms": []any{}, "super_user": false, "reads": []any{}, "writes": []any{}, "review": []any{map[string]any{"reason": "no_acl"}}}
	body := map[string]any{"state": "ok", "at": t0.UnixMilli(), "acls": ok, "total": 2, "items": []any{app, idle},
		"summary": map[string]any{"accounts": 2, "review": map[string]any{"no_acl": 1, "all_rights": 0}}}
	bodies := map[string]any{"/clusters/x/security/users": body}
	out := runFake(t, bodies, "accounts", `{"cluster":"x"}`)
	got := out["accounts"].([]any)[0].(map[string]any)
	if v, there := got["super_user"]; !there || v != nil || fmt.Sprint(got["reads"], got["reads_more"], got["writes"], got["review"]) != "[orders.*] 2 [] [gone_topic: old (and 1 more)]" {
		t.Errorf("account: %v", got)
	}
	if out["all_accounts"] == nil || out["gone_topics_not_told"] == nil {
		t.Errorf("summary: %v, %v", out["all_accounts"], out["gone_topics_not_told"])
	}
	kept := runFake(t, bodies, "accounts", `{"cluster":"x","review":"no_acl"}`)
	if list := kept["accounts"].([]any); len(list) != 1 || kept["accounts_matched"] != 1.0 || list[0].(map[string]any)["name"] != "idle" || !strings.Contains(kept["link"].(string), "review=no_acl") {
		t.Errorf("review filter: %v", kept)
	}

	refused := map[string]any{"state": "ok", "at": t0.UnixMilli(), "acls": map[string]any{"state": "denied", "at": t0.UnixMilli()}, "total": 1,
		"items": []any{map[string]any{"name": "app", "mechanisms": []any{}}}}
	bodies = map[string]any{"/clusters/x/security/users": refused}
	out = runFake(t, bodies, "accounts", `{"cluster":"x"}`)
	got = out["accounts"].([]any)[0].(map[string]any)
	if got["reads"] != nil || got["writes"] != nil || got["review"] != nil || !strings.Contains(fmt.Sprint(out["acls_not_read"]), "may not read") {
		t.Errorf("ACLs refused: %v", out)
	}
	if out = runFake(t, bodies, "accounts", `{"cluster":"x","review":"no_acl"}`); out["accounts"] != nil || out["accounts_matched"] != nil || out["acls_not_read"] == nil {
		t.Errorf("review without the ACLs: %v", out)
	}
}

// Each limit says what hides it, what applies in its absence and whether it depends on the account, as the screen Quotas does.
func TestTheQuotasToolSaysWhatBecomesOfEachLimit(t *testing.T) {
	entity := func(kind, name string) []any { return []any{map[string]any{"type": kind, "name": name}} }
	items := []any{map[string]any{"entity": entity("client-id", "etl"), "values": map[string]any{"producer_byte_rate": 10}, "applies": map[string]any{}, "limits": map[string]any{
		"producer_byte_rate": map[string]any{"value": 10, "masked": map[string]any{"level": "user", "entity": entity("user", "bob")}},
		"consumer_byte_rate": map[string]any{"fallback": map[string]any{"value": 20, "level": "client_default", "entity": entity("client-id", "")}},
		"request_percentage": map[string]any{"by_account": true}}}}
	out := runFake(t, map[string]any{"/clusters/x/security/quotas": map[string]any{"state": "ok", "at": t0.UnixMilli(), "total": 1, "items": items,
		"summary": map[string]any{"quotas": 1, "masked": 1}}}, "quotas", `{"cluster":"x"}`)
	got := out["quotas"].([]any)[0].(map[string]any)
	raw, _ := json.Marshal([]any{got["limits"], got["masked"], got["fallback"], got["by_account"]})
	want := `[{"producer_byte_rate":10},{"producer_byte_rate":{"entity":"user bob","level":"user"}},{"consumer_byte_rate":{"entity":"client-id (default)","level":"client_default","value":20}},["request_percentage"]]`
	if string(raw) != want || out["all_quotas"] == nil {
		t.Errorf("quota: %s, %v", raw, out["all_quotas"])
	}
}

// A thousand accounts with long names: 16 KiB at most, and the cut is said.
func TestTheAccountsToolFits(t *testing.T) {
	var items []any
	for i := 0; i < 400; i++ {
		var rows []any
		for j := 0; j < 5; j++ {
			rows = append(rows, map[string]any{"pattern": "literal", "name": long("topic", j, 240)})
		}
		items = append(items, map[string]any{"name": long("app", i, 200), "mechanisms": []any{}, "reads": rows, "writes": rows, "review": []any{}})
	}
	out := runFake(t, map[string]any{"/clusters/x/security/users": map[string]any{"state": "ok", "at": t0.UnixMilli(), "acls": map[string]any{"state": "ok"}, "total": 400, "items": items}},
		"accounts", `{"cluster":"x","limit":100}`)
	raw, _ := json.Marshal(out)
	if len(raw) > MaxResult || out["cut"] == nil || len(out["accounts"].([]any)) == 0 {
		t.Errorf("%d bytes, cut %v", len(raw), out["cut"])
	}
}

// A principal of super.users keeps its mark: a deny that names it does not apply.
func TestAccessToolSaysWhichPrincipalsAreSuperUsers(t *testing.T) {
	bodies := map[string]any{"/clusters/x/security/access": map[string]any{"state": "ok", "at": t0.UnixMilli(), "settings": map[string]any{"super_users_known": true},
		"total": 1, "resource": map[string]any{"resource_type": "topic", "name": "t", "acls": 1, "principals": []any{map[string]any{"principal": "User:root", "super": true,
			"rights": []any{map[string]any{"operation": "Read", "effect": "deny", "acls": []any{}}}}}}}}
	out := runFake(t, bodies, "access", `{"cluster":"x","resource":"topic:t"}`)
	p := out["principals"].([]any)[0].(map[string]any)
	if p["super"] != true || !strings.Contains(out["note"].(string), "super: named by super.users") {
		t.Errorf("super user: %v, note %v", p, out["note"])
	}
}

// A list of super users that a person declared is never told as read from the brokers, by the three tools that cite it.
func TestTheToolsSayWhenSuperUsersAreDeclaredAndNotRead(t *testing.T) {
	declared := map[string]any{"super_users": true, "allow_everyone": false, "by": "alice", "at": t0.UnixMilli()}
	access := runFake(t, map[string]any{"/clusters/x/security/access": map[string]any{"state": "ok", "at": t0.UnixMilli(),
		"settings": map[string]any{"super_users_known": true, "super_users": []any{"User:root"}, "declared": declared},
		"total":    1, "resource": map[string]any{"resource_type": "topic", "name": "t", "acls": 1, "principals": []any{map[string]any{"principal": "User:root", "super": true}}}}},
		"access", `{"cluster":"x","resource":"topic:t"}`)
	if d, _ := access["declared"].(string); !strings.Contains(d, "declared by alice") || !strings.Contains(d, "not read from the brokers") ||
		access["super_users_declared"] != true || !strings.Contains(access["note"].(string), "declared by alice") {
		t.Errorf("access: declared %v, note %v", access["declared"], access["note"])
	}
	accounts := runFake(t, map[string]any{"/clusters/x/security/users": map[string]any{"state": "ok", "at": t0.UnixMilli(), "declared": declared,
		"total": 1, "items": []any{map[string]any{"name": "root", "mechanisms": []any{}, "super_user": true}}}}, "accounts", `{"cluster":"x"}`)
	if d, _ := accounts["declared"].(string); !strings.Contains(d, "declared by alice") {
		t.Errorf("accounts: %v", accounts["declared"])
	}
	acls := runFake(t, map[string]any{"/clusters/x/security/rights": map[string]any{"state": "ok", "at": t0.UnixMilli(), "declared": declared, "declared_unread": true,
		"rows": []any{}}, "/clusters/x/security/acls": map[string]any{"state": "ok", "at": t0.UnixMilli(), "total": 0, "items": []any{}}}, "acls", `{"cluster":"x"}`)
	if d, _ := acls["declared"].(string); !strings.Contains(d, "declared by alice") || !strings.Contains(d, "could not read") {
		t.Errorf("acls: %v", acls["declared"])
	}
	// Nothing declared, the brokers hide it: the old words, and no "declared".
	hidden := runFake(t, map[string]any{"/clusters/x/security/access": map[string]any{"state": "ok", "at": t0.UnixMilli(), "settings": map[string]any{"super_users_known": false},
		"total": 1, "resource": map[string]any{"resource_type": "topic", "name": "t", "acls": 1, "principals": []any{}}}}, "access", `{"cluster":"x","resource":"topic:t"}`)
	if hidden["declared"] != nil || !strings.Contains(hidden["note"].(string), "not visible to Koncierge") || !strings.Contains(hidden["note"].(string), "/c/x/security?open=settings") {
		t.Errorf("hidden: %v %v", hidden["declared"], hidden["note"])
	}
	unsaid := runFake(t, map[string]any{"/clusters/x/security/users": map[string]any{"state": "ok", "at": t0.UnixMilli(),
		"total": 1, "items": []any{map[string]any{"name": "root", "mechanisms": []any{}, "super_user": nil}}}}, "accounts", `{"cluster":"x"}`)
	if d, _ := unsaid["super_users_hidden"].(string); !strings.Contains(d, "/c/x/security?open=settings") || accounts["super_users_hidden"] != nil {
		t.Errorf("hidden: %v, declared: %v", unsaid["super_users_hidden"], accounts["super_users_hidden"])
	}
	// The declaration could not be read: no one is said to have declared nothing.
	unread := runFake(t, map[string]any{"/clusters/x/security/users": map[string]any{"state": "ok", "at": t0.UnixMilli(), "declared_unread": true,
		"total": 1, "items": []any{map[string]any{"name": "root", "mechanisms": []any{}, "super_user": nil}}}}, "accounts", `{"cluster":"x"}`)
	if d, _ := unread["super_users_hidden"].(string); strings.Contains(d, "no one declared") || !strings.Contains(d, "could not read") {
		t.Errorf("unread: %v", unread["super_users_hidden"])
	}
}

// host gives the ACLs of one address to the letter, host_text those whose host holds a text, and the link keeps both.
func TestACLsToolByHost(t *testing.T) {
	b := newBench(t, governanceYAML)
	b.collect(4)
	for _, c := range []struct{ args, query string }{
		{`"host":"10.1.2.3"`, "host=10.1.2.3"},
		{`"host":"*"`, "host=%2A"},
		{`"host_text":"10.1"`, "host_text=10.1"},
	} {
		var oracle struct{ Total int }
		b.apiGet("/clusters/atelier/security/acls?"+c.query, &oracle)
		out := b.run("acls", `{"cluster":"atelier",`+c.args+`}`)
		if oracle.Total == 0 || int(out["acls_matched"].(float64)) != oracle.Total {
			t.Errorf("%s: %v, API %d", c.args, out["acls_matched"], oracle.Total)
		}
		if link, _ := out["link"].(string); !strings.Contains(link, c.query) {
			t.Errorf("%s: link %v", c.args, out["link"])
		}
	}
	var all struct{ Total int }
	b.apiGet("/clusters/atelier/security/acls", &all)
	var exact struct{ Total int }
	b.apiGet("/clusters/atelier/security/acls?host=10.1.2.3", &exact)
	if exact.Total >= all.Total {
		t.Errorf("host filters nothing: %d of %d", exact.Total, all.Total)
	}
}

// by_team gives the links of the screen by team as the route counts them, and says when they cannot be told.
func TestACLsToolByTeam(t *testing.T) {
	b := newBench(t, governanceYAML)
	b.collect(4)
	var screen struct {
		Topology bool
		From     []security.TeamFrom
		To       []security.TeamTo
		Links    []security.TeamLink
	}
	b.apiGet("/clusters/atelier/security/teams", &screen)
	if !screen.Topology || len(screen.Links) == 0 {
		t.Fatalf("the route draws no link: %+v", screen)
	}
	if plain := b.run("acls", `{"cluster":"atelier"}`); plain["teams"] != nil || plain["teams_not_read"] != nil {
		t.Errorf("teams given without by_team: %v", plain["teams"])
	}
	out := b.run("acls", `{"cluster":"atelier","by_team":true}`)
	teams, _ := out["teams"].(map[string]any)
	if teams == nil || len(teams["links"].([]any)) != len(screen.Links) || len(teams["from"].([]any)) != len(screen.From) || len(teams["to"].([]any)) != len(screen.To) {
		t.Fatalf("teams: %v, route %+v", teams, screen)
	}
	// Each link names its two ends, as open_screen takes them after team:.
	name := func(kind security.TeamKind, name string) string {
		return cmp.Or(map[security.TeamKind]string{security.TeamNone: "-", security.TeamEveryone: "*"}[kind], name)
	}
	kinds := map[security.TeamKind]bool{}
	for i, v := range teams["links"].([]any) {
		got, want := v.(map[string]any), screen.Links[i]
		from, to := screen.From[want.From], screen.To[want.To]
		kinds[from.Kind], kinds[to.Kind] = true, true
		if got["from"] != name(from.Kind, from.Name) || got["to"] != name(to.Kind, to.Name) || got["right"] != want.Right || int(got["topics"].(float64)) != want.Topics || len(got["who"].([]any)) != len(want.Who) {
			t.Errorf("link %d: %v, route %+v", i, got, want)
		}
	}
	if !kinds[security.TeamTeam] || !kinds[security.TeamNone] {
		t.Errorf("the cluster draws too little to tell: %v", kinds)
	}
	if link, _ := out["link"].(string); !strings.Contains(link, "by=team") {
		t.Errorf("link: %v", out["link"])
	}

	// The ACLs or the topics not read, no team declared (the topics are then all of none), and links that do not fit.
	ok := map[string]any{"state": "ok", "at": t0.UnixMilli(), "total": 0, "items": []any{}}
	none := []any{map[string]any{"kind": "none", "accounts": 2, "topics": 3}}
	for want, body := range map[string]map[string]any{
		"The topics of the cluster are not read": {"state": "ok", "at": t0.UnixMilli(), "topology": false, "from": []any{}, "to": []any{}, "links": []any{}},
		"No team is declared":                    {"state": "ok", "at": t0.UnixMilli(), "topology": true, "from": none, "to": none, "links": []any{map[string]any{"from": 0, "to": 0, "right": "read", "topics": 3, "accounts": 2}}},
		"no_authorizer":                          {"state": "no_authorizer", "at": t0.UnixMilli(), "message": "no_authorizer"},
	} {
		got := runFake(t, map[string]any{"/clusters/x/security/acls": ok, "/clusters/x/security/teams": body}, "acls", `{"cluster":"x","by_team":true}`)
		if said, _ := got["teams_not_read"].(string); said == "" || want != "no_authorizer" && !strings.Contains(said, want) || got["teams"] != nil {
			t.Errorf("%s: %q, %v", want, said, got["teams"])
		}
	}
	// Teams are declared and no account has one: said as the screen says it, with the rule it gives for example.
	bare := map[string]any{"state": "ok", "at": t0.UnixMilli(), "topology": true, "all_topics": true, "named": 3, "teamed": 0, "hint": map[string]any{"prefix": "orders-", "accounts": 2, "team": "orders"},
		"from": []any{map[string]any{"kind": "none", "accounts": 3}}, "to": []any{map[string]any{"kind": "team", "name": "orders", "topics": 3}}, "links": []any{}}
	for teamed, want := range map[int]string{0: "start with User:orders- (2 of them) would give them the team orders", 1: ""} {
		bare["teamed"] = teamed
		got := runFake(t, map[string]any{"/clusters/x/security/acls": ok, "/clusters/x/security/teams": bare}, "acls", `{"cluster":"x","by_team":true}`)
		said, _ := got["teams"].(map[string]any)["accounts_without_team"].(string)
		if !strings.Contains(said, want) || (said == "") != (want == "") {
			t.Errorf("%d accounts with a team: %q", teamed, said)
		}
	}
	var links []any
	for i := 0; i < 400; i++ {
		links = append(links, map[string]any{"from": 0, "to": 1, "right": "write", "topics": i, "accounts": 1,
			"who": []any{map[string]any{"principal": long("User:app", i, 120), "pattern": "literal", "name": long("topic", i, 120), "topics": i}}})
	}
	cut := runFake(t, map[string]any{"/clusters/x/security/acls": ok, "/clusters/x/security/teams": map[string]any{"state": "ok", "at": t0.UnixMilli(), "topology": true, "all_topics": true,
		"from": []any{map[string]any{"kind": "team", "name": "a", "accounts": 1}}, "to": []any{map[string]any{"kind": "team", "name": "a", "topics": 1}, map[string]any{"kind": "none", "name": "", "topics": 1}}, "links": links}},
		"acls", `{"cluster":"x","by_team":true}`)
	shown := len(cut["teams"].(map[string]any)["links"].([]any))
	if shown == 0 || cut["teams"].(map[string]any)["links_more"] != float64(400-shown) {
		t.Errorf("cut: %d shown, %v", shown, cut["teams"].(map[string]any)["links_more"])
	}
	// Thirty teams beside the rights of thirty accounts and the rows of the topics leave room for their links; with three hundred
	// the two sides are cut too, and the answer holds.
	for _, n := range []int{30, 300} {
		var from, to, links, accounts, rows []any
		for i := range n {
			from = append(from, map[string]any{"kind": "team", "name": fmt.Sprintf("team-%03d", i), "accounts": 4})
			to = append(to, map[string]any{"kind": "team", "name": fmt.Sprintf("team-%03d", i), "topics": 12})
			links = append(links, map[string]any{"from": i, "to": (i + 1) % n, "right": "read", "topics": 3, "accounts": 1,
				"who": []any{map[string]any{"principal": fmt.Sprintf("User:app-%03d", i), "pattern": "prefixed", "name": "orders.", "topics": 3}}})
		}
		for i := range 30 {
			accounts = append(accounts, map[string]any{"name": fmt.Sprintf("User:app-%03d", i), "count": 9, "denies": 1, "broad": 0})
			rows = append(rows, map[string]any{"pattern": "prefixed", "name": long("family", i, 80), "topics": 9})
		}
		out := runFake(t, map[string]any{
			"/clusters/x/security/acls":   ok,
			"/clusters/x/security/flow":   map[string]any{"state": "ok", "at": t0.UnixMilli(), "principals": accounts},
			"/clusters/x/security/rights": map[string]any{"state": "ok", "at": t0.UnixMilli(), "topology": true, "rows": rows},
			"/clusters/x/security/teams":  map[string]any{"state": "ok", "at": t0.UnixMilli(), "topology": true, "all_topics": true, "from": from, "to": to, "links": links},
		}, "acls", `{"cluster":"x","by_team":true}`)
		teams := out["teams"].(map[string]any)
		shown, sides, topics := len(teams["links"].([]any)), len(teams["from"].([]any)), len(out["by_topic"].([]any))
		if shown < 15 || topics == 0 || (sides == n) != (n == 30) || n == 300 && teams["from_more"] != float64(n-sides) {
			t.Errorf("%d teams: %d links, %d teams told, %d rows of topics, %v more", n, shown, sides, topics, teams["from_more"])
		}
	}
}
