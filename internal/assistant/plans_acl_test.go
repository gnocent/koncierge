package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

const localPassword = "a-long-enough-pw"

// addLocal creates a local account with its roles on the clusters that have their own.
func (b *bench) addLocal(name string, role auth.Role, clusters map[string]string) {
	b.t.Helper()
	h, err := auth.HashPassword(localPassword)
	if err != nil {
		b.t.Fatal(err)
	}
	if err := b.st.CreateUser(context.Background(), store.User{Name: name, Role: auth.RoleName(role), Source: auth.SourceLocal, Password: h, Clusters: clusters}); err != nil {
		b.t.Fatal(err)
	}
}

// serveAll serves the routes of b with the panel on the endpoint fake and the MCP server on.
func (b *bench) serveAll(fake *httptest.Server) *httptest.Server {
	Register(b.srv, b.cat, config.Assistant{URL: fake.URL + "/v1", Model: "fake-model", APIKey: "sk-test", MCP: true})
	srv := httptest.NewServer(b.srv)
	b.t.Cleanup(srv.Close)
	return srv
}

// browser is a person signed in to srv.
type browser struct {
	t    *testing.T
	srv  *httptest.Server
	http *http.Client
	csrf string
}

func signIn(t *testing.T, srv *httptest.Server, name string) *browser {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	p := &browser{t: t, srv: srv, http: &http.Client{Jar: jar}}
	body, _ := json.Marshal(map[string]string{"name": name, "password": localPassword})
	resp, err := p.http.Post(srv.URL+"/api/v1/login", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var info api.SessionInfo
	json.NewDecoder(resp.Body).Decode(&info)
	if resp.StatusCode != 200 {
		t.Fatalf("login %s: %d", name, resp.StatusCode)
	}
	p.csrf = info.CSRF
	return p
}

func (p *browser) do(method, path string, body any) (int, string) {
	p.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, p.srv.URL+path, rd)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", p.csrf)
	resp, err := p.http.Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(out)
}

// A bench for the plans on ACLs: atelier opens its security to changes, shut opens actions only, wide has
// no authorizer, silent is read-only.
const aclPlansYAML = `
clusters:
  - {id: atelier, sim: small, actions: {enabled: true, security: true}}
  - {id: shut, sim: small, actions: {enabled: true}}
  - {id: wide, sim: wide, actions: {enabled: true, security: true}}
  - {id: silent, sim: small}
`

// kept reads the plan that a link opens, from the store of the assistant.
func (b *bench) kept(link string) prepared {
	b.t.Helper()
	var p prepared
	code, raw, _ := b.srv.Call(context.Background(), operator, "GET", "/api/v1/assistant/plans/"+planID(b.t, link), nil)
	if code != 200 || json.Unmarshal(raw, &p) != nil {
		b.t.Fatalf("plan of %s: %d %s", link, code, raw)
	}
	return p
}

func TestPlanACL(t *testing.T) {
	b := newBench(t, aclPlansYAML)
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(4)
	ctx := context.Background()
	var before struct{ Total int }
	b.apiGet("/clusters/atelier/security/acls?limit=1", &before)

	// The recipe of a consumer: the link opens the Security screen, and the plan kept is what the form takes.
	out := b.run("plan_acl", `{"cluster":"atelier","recipe":"consumer","principal":"e2e-app","topic":"orders","group":"app-group"}`)
	link, _ := out["link"].(string)
	if !strings.HasPrefix(link, "/c/atelier/security?plan=") || out["kind"] != "acl.create" || out["target"] != "User:e2e-app" {
		t.Fatalf("consumer: %v", out)
	}
	kept := b.kept(link)
	recipe, _ := kept.Body["recipe"].(map[string]any)
	if kept.Cluster != "atelier" || kept.Kind != "acl.create" || recipe["kind"] != "consumer" || recipe["principal"] != "User:e2e-app" || recipe["host"] != "*" ||
		recipe["topic"] != "orders" || recipe["group"] != "app-group" {
		t.Errorf("kept: %+v", kept)
	}
	// Read and Describe on the topic, Read on the group; the preview says who gains what.
	acls := out["acls"].(map[string]any)
	if acls["total"] != 3.0 || acls["left_as_they_are"] != 0.0 || len(acls["first"].([]any)) != 3 {
		t.Errorf("acls: %v", acls)
	}
	rights := out["rights_changed"].(map[string]any)
	var gains []string
	for _, r := range rights["first_rows"].([]any) {
		if row := r.(map[string]any); row["principal"] == "User:e2e-app" && row["resource"] == "topic:orders" {
			gains = texts(row["gains"])
			if row["resources_covered"] != 1.0 {
				t.Errorf("row: %v", row)
			}
		}
	}
	if fmt.Sprint(gains) != "[Read Describe]" || rights["rows_total"].(float64) < 2 {
		t.Errorf("gains %v, rights %v", gains, rights)
	}
	if bl, _ := out["blockers"].([]any); len(bl) != 0 {
		t.Errorf("blockers: %v", bl)
	}
	// The API previews the same plan: the one the form will show.
	var again struct {
		Kind  string
		After struct{ Bindings []json.RawMessage }
	}
	code, raw, _ := b.srv.Call(ctx, operator, "POST", "/api/v1/clusters/atelier/actions/plan", kept.Body)
	json.Unmarshal(raw, &again)
	if code != 200 || again.Kind != "acl.create" || len(again.After.Bindings) != 3 {
		t.Errorf("preview again: %d %s", code, raw)
	}

	// The recipe of a producer, with idempotence and a transactional ID: six entries.
	out = b.run("plan_acl", `{"cluster":"atelier","recipe":"producer","principal":"User:e2e-feed","topic":"payments","idempotent":true,"transactional_id":"feed-tx-","transactional_id_pattern":"prefixed","host":"10.0.0.7"}`)
	if out["acls"].(map[string]any)["total"] != 6.0 || !strings.HasPrefix(out["link"].(string), "/c/atelier/security?plan=") {
		t.Errorf("producer: %v", out)
	}
	if first := out["acls"].(map[string]any)["first"].([]any); !strings.Contains(first[0].(string), "from 10.0.0.7") {
		t.Errorf("host: %v", first)
	}

	// Exact ACLs: the operations in any case, a denial warns.
	out = b.run("plan_acl", `{"cluster":"atelier","principal":"bob","resource_type":"topic","name":"orders","operations":["read","DESCRIBE"],"permission":"deny"}`)
	kept = b.kept(out["link"].(string))
	entries, _ := kept.Body["acls"].([]any)
	if len(entries) != 2 || entries[0].(map[string]any)["operation"] != "Read" || entries[1].(map[string]any)["operation"] != "Describe" ||
		entries[0].(map[string]any)["principal"] != "User:bob" || entries[0].(map[string]any)["permission"] != "deny" || entries[0].(map[string]any)["pattern"] != "literal" {
		t.Errorf("exact entries: %v", entries)
	}
	if !hasNote(out["warnings"], "acl_deny") {
		t.Errorf("a denial without its warning: %v", out["warnings"])
	}
	// The cluster resource has one name.
	out = b.run("plan_acl", `{"cluster":"atelier","principal":"User:ops2","resource_type":"cluster","operations":["Describe"]}`)
	if entries = b.kept(out["link"].(string)).Body["acls"].([]any); entries[0].(map[string]any)["name"] != "kafka-cluster" {
		t.Errorf("cluster: %v", entries)
	}

	// A deletion: the ACLs of ops on every topic, as acls lists them; the preview says who loses what.
	listed := b.run("acls", `{"cluster":"atelier","principal":"User:ops","type":"topic","name":"*"}`)
	e := listed["entries"].([]any)[0].(map[string]any)
	args, _ := json.Marshal(map[string]any{"cluster": "atelier", "action": "delete", "principal": e["principal"], "host": e["host"], "resource_type": e["resource_type"],
		"pattern": e["pattern"], "name": e["name"], "permission": e["permission"], "operations": e["operations"]})
	del := b.run("plan_acl", string(args))
	if del["kind"] != "acl.delete" || del["acls"].(map[string]any)["total"] != float64(len(e["operations"].([]any))) || !strings.HasPrefix(del["link"].(string), "/c/atelier/security?plan=") {
		t.Errorf("delete: %v", del)
	}
	lost := false
	for _, r := range del["rights_changed"].(map[string]any)["first_rows"].([]any) {
		if row := r.(map[string]any); row["principal"] == "User:ops" && row["losses"] != nil {
			lost = true
		}
	}
	if !lost {
		t.Errorf("a deletion that loses nothing: %v", del["rights_changed"])
	}
	// What is not there cannot be deleted: a blocker, said in clear.
	gone := b.run("plan_acl", `{"cluster":"atelier","action":"delete","principal":"User:nobody","resource_type":"topic","name":"orders","operations":["Read"]}`)
	if !hasNote(gone["blockers"], "no_change") {
		t.Errorf("deleting nothing: %v", gone)
	}
	// An entry that Kafka would not take is a blocker, not an error.
	bad := b.run("plan_acl", `{"cluster":"atelier","principal":"User:x","resource_type":"topic","name":"orders","operations":["Fly"]}`)
	if !hasNote(bad["blockers"], "acl_operation") {
		t.Errorf("a wrong operation: %v", bad["blockers"])
	}
	// No authorizer: nothing to write.
	if w := b.run("plan_acl", `{"cluster":"wide","recipe":"producer","principal":"x","topic":"ingest.orders.0000"}`); !hasNote(w["blockers"], "no_authorizer") {
		t.Errorf("wide: %v", w)
	}

	// The arguments: what is missing is said.
	for args, msg := range map[string]string{
		`{"cluster":"atelier","recipe":"consumer","principal":"x","topic":"orders"}`:                                       "group is required",
		`{"cluster":"atelier","recipe":"producer","principal":"x"}`:                                                        "topic is required",
		`{"cluster":"atelier","recipe":"producer","topic":"orders"}`:                                                       "principal is required",
		`{"cluster":"atelier","recipe":"batch","principal":"x","topic":"orders"}`:                                          "producer or consumer",
		`{"cluster":"atelier","action":"delete","recipe":"producer","principal":"x","topic":"orders"}`:                     "to delete",
		`{"cluster":"atelier","principal":"x"}`:                                                                            "give a recipe",
		`{"cluster":"atelier","principal":"x","resource_type":"topic","name":"orders"}`:                                    "name and operations",
		`{"cluster":"atelier","principal":"x","resource_type":"queue","name":"orders","operations":["Read"]}`:              "give a recipe",
		`{"cluster":"atelier","action":"update","principal":"x","resource_type":"topic","name":"o","operations":["Read"]}`: "create or delete",
	} {
		if _, err := b.cat.Run(ctx, b.env(operator), "plan_acl", json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: %v, want %q", args, err, msg)
		}
	}

	// Without actions.security the reason is said; so it is for a cluster open to no action.
	good := `{"recipe":"producer","principal":"x","topic":"orders"}`
	if _, err := b.cat.Run(ctx, b.env(operator), "plan_acl", json.RawMessage(strings.Replace(good, "{", `{"cluster":"shut",`, 1))); err == nil ||
		!strings.Contains(err.Error(), "security") || !strings.Contains(err.Error(), "actions.security") || !strings.Contains(err.Error(), "security_actions_disabled") {
		t.Errorf("shut: %v", err)
	}
	if _, err := b.cat.Run(ctx, b.env(operator), "plan_acl", json.RawMessage(strings.Replace(good, "{", `{"cluster":"silent",`, 1))); err == nil || !strings.Contains(err.Error(), "actions_disabled") {
		t.Errorf("silent: %v", err)
	}
	// A reader reads but prepares nothing, as for the other plans.
	bob := auth.User{Name: "bob", Role: auth.RoleReader}
	if _, err := b.cat.Run(ctx, b.env(bob), "access", json.RawMessage(`{"cluster":"atelier","resource":"topic:orders"}`)); err != nil {
		t.Errorf("a reader reads the rights: %v", err)
	}
	if _, err := b.cat.Run(ctx, b.env(bob), "plan_acl", json.RawMessage(strings.Replace(good, "{", `{"cluster":"atelier",`, 1))); err == nil || !strings.Contains(err.Error(), "operator role required") {
		t.Errorf("reader: %v", err)
	}
	// The plan is its author's.
	if code, _, _ := b.srv.Call(ctx, bob, "GET", "/api/v1/assistant/plans/"+planID(t, link), nil); code != 404 {
		t.Errorf("another person's plan: %d", code)
	}

	// Nothing ran: the ACLs are as they were, and no action is in the journal.
	var after struct{ Total int }
	b.apiGet("/clusters/atelier/security/acls?limit=1", &after)
	if after.Total != before.Total {
		t.Errorf("%d ACLs, there were %d", after.Total, before.Total)
	}
	entriesLog, _ := b.st.Audits(ctx, 100, 0)
	for _, e := range entriesLog {
		if strings.HasPrefix(e.Action, "action.") {
			t.Errorf("an action ran: %+v", e)
		}
	}
}

// hasNote says whether the blockers or warnings of a plan hold the code.
func hasNote(v any, code string) bool {
	list, _ := v.([]any)
	return slices.ContainsFunc(list, func(n any) bool { return n.(map[string]any)["code"] == code })
}

// The assistant never touches a SCRAM account: no tool prepares one, a request for a plan of one is
// refused, and the password that Koncierge makes for an account is in no answer of any tool.
func TestTheAssistantNeverTouchesScram(t *testing.T) {
	b := newBench(t, aclPlansYAML)
	b.collect(4)
	ctx := context.Background()

	// No tool of the catalogue names the actions on accounts, nor takes anything that looks like a secret.
	for _, tool := range b.cat.Tools() {
		def, _ := json.Marshal(map[string]any{"name": tool.Name, "description": tool.Description, "params": tool.Params})
		for _, banned := range []string{"scram.upsert", "scram.delete", `"password"`, `"secret"`, `"salt"`} {
			if strings.Contains(strings.ToLower(string(def)), banned) {
				t.Errorf("%s mentions %s: %s", tool.Name, banned, def)
			}
		}
		if strings.Contains(tool.Name, "scram") {
			t.Errorf("tool %s", tool.Name)
		}
	}

	// A request for a plan of one is refused, by the tool that prepares ACLs, by the catalogue, and by the
	// preparation itself, whatever the tool that would call it.
	for _, kind := range []string{"scram.upsert", "scram.delete"} {
		args, _ := json.Marshal(map[string]any{"cluster": "atelier", "action": kind, "principal": "User:x", "resource_type": "topic", "name": "o", "operations": []string{"Read"}})
		if _, err := b.cat.Run(ctx, b.env(operator), "plan_acl", args); err == nil || !strings.Contains(err.Error(), "SCRAM") {
			t.Errorf("plan_acl %s: %v", kind, err)
		}
		if _, err := b.cat.Run(ctx, b.env(operator), "plan_scram", json.RawMessage(`{"cluster":"atelier","user":"x"}`)); err == nil || !strings.Contains(err.Error(), "unknown tool") {
			t.Errorf("plan_scram: %v", err)
		}
		x := &exec{c: b.cat, ctx: ctx, env: b.env(operator)}
		if _, err := x.prepare("atelier", map[string]any{"kind": kind, "user": "x"}, "/c/atelier/security"); err == nil || !strings.Contains(err.Error(), "never prepared") {
			t.Errorf("prepare %s: %v", kind, err)
		}
	}
	var plans int
	for _, p := range b.cat.plans.plans {
		if strings.HasPrefix(p.Kind, "scram.") {
			plans++
		}
	}
	if plans != 0 {
		t.Errorf("%d plans of accounts kept", plans)
	}

	// The person creates an account with the API: Koncierge makes its password and gives it once. No tool
	// says it, whatever it is asked, and the journal has it nowhere.
	body := map[string]any{"kind": "scram.upsert", "user": "e2e-service"}
	code, raw, _ := b.srv.Call(ctx, operator, "POST", "/api/v1/clusters/atelier/actions/plan", body)
	var plan struct{ Fingerprint string }
	json.Unmarshal(raw, &plan)
	if code != 200 || plan.Fingerprint == "" {
		t.Fatalf("plan of the account: %d %s", code, raw)
	}
	body["fingerprint"] = plan.Fingerprint
	code, raw, _ = b.srv.Call(ctx, operator, "POST", "/api/v1/clusters/atelier/actions/execute", body)
	var done struct{ Result struct{ Password string } }
	json.Unmarshal(raw, &done)
	password := done.Result.Password
	if code != 200 || len(password) < 16 {
		t.Fatalf("account created: %d %s", code, raw)
	}
	samples := map[string]string{
		"list_clusters": `{}`, "next_actions": `{}`, "cluster_status": `{"cluster":"atelier"}`, "list_brokers": `{"cluster":"atelier"}`, "broker_detail": `{"cluster":"atelier","broker":1}`,
		"through": `{"cluster":"atelier","scope":"broker","name":"1"}`, "broker_inside": `{"cluster":"atelier","broker":1}`, "broker_replicas": `{"cluster":"atelier","broker":1}`, "broker_impact": `{"cluster":"atelier","broker":1}`, "brokers_writes": `{"cluster":"atelier"}`, "broker_configuration": `{"cluster":"atelier","broker":1}`,
		"list_topics": `{"cluster":"atelier"}`, "topic_detail": `{"cluster":"atelier","topic":"orders"}`, "list_groups": `{"cluster":"atelier"}`, "groups_board": `{"cluster":"atelier"}`,
		"group_detail": `{"cluster":"atelier","group":"billing"}`, "activity": `{"cluster":"atelier","of":"groups"}`,
		"history": `{"cluster":"atelier","measure":"group_lag","object":"billing"}`, "events": `{"cluster":"atelier"}`, "alerts": `{"cluster":"atelier"}`, "alert_channels": `{"cluster":"atelier"}`, "remedies": `{"cluster":"atelier","issue":"disk_full"}`, "rules": `{"cluster":"atelier"}`, "rule_trial": `{"cluster":"atelier","metric":"group.lag_seconds","op":">","value":600}`, "search": `{"q":"e2e"}`, "moves": `{"cluster":"atelier"}`,
		"broker_metrics": `{"cluster":"atelier","broker":1}`, "flow": `{"cluster":"atelier","level":"topics"}`, "consumer_topology": `{"cluster":"atelier"}`, "streams_apps": `{"cluster":"atelier"}`, "streams_app": `{"cluster":"atelier","app":"orders-enricher"}`,
		"diagnose_group": `{"cluster":"atelier","group":"billing"}`, "diagnose_topic": `{"cluster":"atelier","topic":"orders"}`, "families": `{"cluster":"atelier"}`,
		"group_families": `{"cluster":"atelier"}`, "compare": `{"series":[{"cluster":"atelier","measure":"group_lag","object":"billing"},{"cluster":"atelier","measure":"group_lag","object":"billing","shift":"1h"}]}`, "what_if_lost": `{"cluster":"atelier","scope":"broker","name":"1"}`, "rack_exchanges": `{"cluster":"atelier"}`,
		"guide": `{"query":"scram password account"}`, "open_screen": `{"cluster":"atelier","screen":"topic","topic":"orders"}`,
		"explain_screen": `{"screen":"flow"}`,
		"access":         `{"cluster":"atelier","principal":"e2e-service"}`, "acls": `{"cluster":"atelier","principal":"e2e-service"}`, "quotas": `{"cluster":"atelier","q":"e2e-service"}`,
		"accounts": `{"cluster":"atelier","q":"e2e-service"}`,
		"schemas":  `{"cluster":"atelier","topic":"orders"}`, "compatibility": `{"cluster":"atelier","subject":"orders-value","schema":"\"string\""}`, "connectors": `{"cluster":"atelier"}`, "connect_health": `{"cluster":"atelier"}`, "connect_plugins": `{}`, "connector_history": `{"cluster":"atelier","connector":"orders-source"}`,
		"teams": `{"cluster":"atelier"}`, "notes": `{}`, "plan_acl": `{"cluster":"atelier","recipe":"producer","principal":"e2e-service","topic":"orders"}`,
		"plan_move": `{"cluster":"atelier","broker":2,"drain":true}`, "plan_rebalance": `{"cluster":"atelier"}`, "plan_leaders": `{"cluster":"atelier"}`,
		"chronicle": `{"cluster":"atelier","object":"cluster"}`, "annotations": `{"cluster":"atelier"}`, "plan_annotation": `{"cluster":"atelier","nature":"note","scope":"cluster","from":"-1h","text":"x"}`,
		"plan_alerts_seen": `{"cluster":"atelier"}`, "plan_silence_cluster": `{"cluster":"atelier"}`,
		"operations": `{"cluster":"atelier"}`, "approvals": `{"cluster":"atelier"}`, "replays": `{"cluster":"atelier"}`, "plan_operation": `{"cluster":"atelier","unit":"machine","brokers":[1,2,3,4],"hours":2}`,
		"plan_offsets_reset": `{"cluster":"atelier","group":"billing","to":"latest"}`, "koncierge_health": `{}`, "koncierge_rights": `{}`, "audit": `{"nature":"actions","limit":5}`,
		"plan_group_skip":       `{"cluster":"atelier","group":"billing","topic":"orders","partitions":[0],"count":1}`,
		"plan_topic_config":     `{"cluster":"atelier","topic":"orders","set":{"retention.ms":"86400000"}}`,
		"plan_topic_purge":      `{"cluster":"atelier","topic":"orders","keep_last":10}`,
		"plan_topic_partitions": `{"cluster":"atelier","topic":"orders","total":12}`,
		"plan_topic_copy":       `{"cluster":"atelier","source":"orders","topic":"orders-copy"}`,
		"topics_partitioning":   `{"cluster":"atelier"}`,
		"topics_batching":       `{"cluster":"atelier"}`,
		"topics_growth":         `{"cluster":"atelier","of":"topics"}`,
		"lag_grid":              `{"cluster":"atelier","group":"billing","topic":"orders"}`,
		"plan_group_deletion":   `{"cluster":"atelier","group":"billing"}`, "plan_group_remove_member": `{"cluster":"atelier","group":"billing","instance_id":"pod-1"}`,
		"plan_retry": `{"cluster":"atelier","job":1}`, "plan_cancel_outside": `{"cluster":"atelier"}`, "plan_unthrottle": `{"cluster":"atelier","brokers":[1]}`,
		"plan_offsets_restore": `{"cluster":"atelier","audit_id":1}`,
		"message_drafts":       `{}`, "message_sends": `{}`, "message_prepare": `{"template":"incident","cluster":"atelier","object":"billing"}`,
		"versions": `{"cluster":"atelier","from":"-168h"}`, "restart_ready": `{"cluster":"atelier","broker":1}`, "leadership_away": `{"cluster":"atelier"}`, "cleanup_candidates": `{"cluster":"atelier"}`,
		"config_checks": `{"cluster":"atelier"}`, "morning_check": `{}`, "changes_between": `{"cluster":"atelier","from":"-30s"}`,
		"check_cluster": `{"step":"addresses","cluster":{"bootstrap":["127.0.0.1:1"]}}`, "add_cluster": `{"cluster":{"name":"x","sim":"small"}}`,
		"plan_demote": `{"cluster":"atelier","brokers":[1]}`, "plan_demote_back": `{"cluster":"atelier","job":1,"ready_only":true}`,
		"message_reading": `{"cluster":"atelier","topic":"orders","mode":"last"}`,
		// The dashboard, in the order of the catalogue: set_block makes s1, the gestures use it, undo puts it back.
		"dashboard_read": `{}`, "dashboard_set_block": `{"board":"atelier","block":{"id":"s1","form":"indicator","clusters":["atelier"],"object":"cluster","selection":{"mode":"names","names":["atelier"]},"measure":"cluster_alerts","reduce":"each","window":"now"}}`,
		"dashboard_move": `{"board":"atelier","block_id":"s1","col":0,"row":0}`, "dashboard_resize": `{"board":"atelier","block_id":"s1","w":3,"h":1}`,
		"dashboard_remove": `{"board":"atelier","block_id":"s1"}`, "dashboard_undo": `{"board":"atelier"}`,
	}
	for _, tool := range b.cat.Tools() {
		args, ok := samples[tool.Name]
		if !ok {
			t.Errorf("%s: no sample", tool.Name)
			continue
		}
		out, err := b.cat.Run(ctx, b.env(operator), tool.Name, json.RawMessage(args))
		// These four prepare what the bench has not: a failed job, a reassignment or a throttle of another tool (TestPlanOutside).
		if err != nil && (tool.Name == "plan_retry" || tool.Name == "plan_cancel_outside" || tool.Name == "plan_demote_back") {
			if !strings.Contains(err.Error(), "no failed job") && !strings.Contains(err.Error(), "no reassignment outside") && !strings.Contains(err.Error(), "unknown job") {
				t.Errorf("%s fails for another reason than the missing bench: %v", tool.Name, err)
			}
			continue
		}
		if err != nil && (tool.Name == "check_cluster" || tool.Name == "add_cluster") && strings.Contains(err.Error(), "super administrator") {
			continue // for a super administrator only
		}
		if err != nil && tool.Name == "streams_app" && strings.Contains(err.Error(), "not a Kafka Streams application") {
			continue // the bench has no Streams application
		}
		if err != nil {
			t.Errorf("%s: %v", tool.Name, err)
			continue
		}
		if strings.Contains(string(out), password) {
			t.Errorf("%s gives the password", tool.Name)
		}
	}
	// The account itself is a name and its mechanisms, in the answers of the API as in the journal.
	entriesLog, _ := b.st.Audits(ctx, 100, 0)
	trail, _ := json.Marshal(entriesLog)
	if !strings.Contains(string(trail), "action.scram.upsert") || strings.Contains(string(trail), password) {
		t.Errorf("the journal: %s", trail)
	}
	var users struct{ Items []json.RawMessage }
	b.apiGet("/clusters/atelier/security/users?q=e2e-service", &users)
	if len(users.Items) != 1 {
		t.Errorf("the account: %d", len(users.Items))
	}
}

// TestPlanACLCopies: copy_from prepares the copy of the ACLs of an account, with the server's own calculation, and refuses what
// a copy does not take.
func TestPlanACLCopies(t *testing.T) {
	b := newBench(t, aclPlansYAML)
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(4)
	ctx := context.Background()
	var before struct{ Total int }
	b.apiGet("/clusters/atelier/security/acls?limit=1", &before)

	out := b.run("plan_acl", `{"cluster":"atelier","copy_from":"contractor","principal":"prestataire-2"}`)
	link, _ := out["link"].(string)
	if !strings.HasPrefix(link, "/c/atelier/security?plan=") || out["kind"] != "acl.create" || out["target"] != "User:prestataire-2" {
		t.Fatalf("copy: %v", out)
	}
	cp, _ := b.kept(link).Body["copy"].(map[string]any)
	if cp["from"] != "User:contractor" || cp["to"] != "User:prestataire-2" || len(cp) != 2 {
		t.Errorf("kept copy: %v", cp)
	}
	if n := out["acls"].(map[string]any)["total"]; n == nil || n.(float64) < 1 {
		t.Errorf("a copy that writes nothing: %v", out["acls"])
	}
	if bl, _ := out["blockers"].([]any); len(bl) != 0 {
		t.Errorf("blockers: %v", bl)
	}
	// The same account on both sides, and an account that no ACL names: blockers, said by the server.
	if same := b.run("plan_acl", `{"cluster":"atelier","copy_from":"User:contractor","principal":"contractor"}`); !hasNote(same["blockers"], "copy_same") {
		t.Errorf("same: %v", same)
	}
	if none := b.run("plan_acl", `{"cluster":"atelier","copy_from":"nobody-at-all","principal":"prestataire-2"}`); !hasNote(none["blockers"], "copy_nothing") {
		t.Errorf("none: %v", none)
	}
	// What asks for nothing is not refused.
	if plain := b.run("plan_acl", `{"cluster":"atelier","copy_from":"contractor","principal":"prestataire-2","host":"*","idempotent":false}`); plain["acls"] == nil {
		t.Errorf("defaults given: %v", plain)
	}
	// What a copy does not take is said, and nothing is prepared.
	for args, msg := range map[string]string{
		`{"cluster":"atelier","copy_from":"contractor","principal":"x","recipe":"producer","topic":"orders"}`: "no recipe",
		`{"cluster":"atelier","copy_from":"contractor","principal":"x","resource_type":"topic","name":"o"}`:   "no resource_type",
		`{"cluster":"atelier","copy_from":"contractor","principal":"x","operations":["Read"]}`:                "no operations",
		`{"cluster":"atelier","copy_from":"contractor","principal":"x","action":"delete"}`:                    "delete",
		`{"cluster":"atelier","copy_from":"contractor","principal":"x","host":"10.1.2.3"}`:                    "no host",
		`{"cluster":"atelier","copy_from":"contractor","principal":"x","transactional_id":"tx-1"}`:            "no transactional_id",
		`{"cluster":"atelier","copy_from":"contractor"}`:                                                      "principal is required",
	} {
		if _, err := b.cat.Run(ctx, b.env(operator), "plan_acl", json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: %v, want %q", args, err, msg)
		}
	}
	// Nothing ran.
	var after struct{ Total int }
	b.apiGet("/clusters/atelier/security/acls?limit=1", &after)
	if after.Total != before.Total {
		t.Errorf("%d ACLs, there were %d", after.Total, before.Total)
	}
}
