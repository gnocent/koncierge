package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/clock"
	"koncierge/internal/clusters"
	"koncierge/internal/config"
	"koncierge/internal/selfwatch"
	"koncierge/internal/store"
)

var t0 = time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)

var operator = auth.User{Name: "alice", Role: auth.RoleOperator}

type bench struct {
	t   *testing.T
	cat *Catalogue
	srv *api.Server
	reg *clusters.Registry
	clk *clock.Manual
	st  *store.Store
	// svc authenticates the callers, when the bench has accounts (newBenchAccounts).
	svc *auth.Service
}

// newBench serves the clusters of yaml, simulated, through the real routes; everybody is
// an operator, as with no authentication.
func newBench(t *testing.T, yaml string) *bench { return newBenchWith(t, yaml, false) }

// newBenchAccounts is newBench with the accounts of the configuration: the callers sign in
// (a session, or a personal token) and have the roles of their account on each cluster.
func newBenchAccounts(t *testing.T, yaml string) *bench { return newBenchWith(t, yaml, true) }

func newBenchWith(t *testing.T, yaml string, accounts bool) *bench {
	t.Helper()
	return newBenchLogged(t, yaml, accounts, io.Discard)
}

// newBenchLogged is newBenchWith whose server writes its traces to logs.
func newBenchLogged(t *testing.T, yaml string, accounts bool, logs io.Writer) *bench {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewManual(t0)
	cfg, err := config.Parse([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	reg := clusters.New(cfg.Clusters)
	reg.SetTeams(cfg.Teams)
	log := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	if err := reg.Open(ctx, t.TempDir(), clk, log); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.Close)
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	var svc *auth.Service
	if accounts {
		svc = auth.New(cfg.Auth, st, clk, log, false)
		svc.SetClusters(cfg.Clusters)
	}
	srv := api.New(api.Options{Log: log, Clock: clk, Store: st, Auth: svc})
	clusters.Register(srv, reg)
	selfwatch.Register(srv, selfwatch.New(clk, reg.SelfInputs))
	return &bench{t: t, cat: New(srv), srv: srv, reg: reg, clk: clk, st: st, svc: svc}
}

// collect reads every cluster n times, 15 seconds apart.
func (b *bench) collect(n int) {
	ctx := context.Background()
	for i := 0; i < n; i++ {
		for _, c := range b.reg.List() {
			if i%2 == 0 {
				c.Collector().CollectTopology(ctx)
			}
			c.Collector().CollectOffsets(ctx)
			c.CollectSchemas(ctx) // the registry is read by the collection, and the tools of the schemas read that
		}
		b.clk.Advance(15 * time.Second)
	}
	// What the routes of Connect show is what the background reading made: the bench makes it (they read nothing themselves).
	for _, c := range b.reg.List() {
		c.ReadConnectNow(ctx)
	}
}

func (b *bench) env(u auth.User) Env { return Env{User: u, Now: b.clk.Now(), Loc: time.UTC} }

// run calls a tool and decodes its answer.
func (b *bench) run(name string, args string) map[string]any {
	b.t.Helper()
	out, err := b.cat.Run(context.Background(), b.env(operator), name, json.RawMessage(args))
	if err != nil {
		b.t.Fatalf("%s %s: %v", name, args, err)
	}
	if len(out) > MaxResult {
		b.t.Fatalf("%s: %d bytes", name, len(out))
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		b.t.Fatalf("%s: %v: %s", name, err, out)
	}
	return m
}

// apiGet asks the API directly, as the oracle.
func (b *bench) apiGet(path string, v any) {
	b.t.Helper()
	code, body, err := b.srv.Call(context.Background(), operator, "GET", "/api/v1"+path, nil)
	if err != nil || code != 200 {
		b.t.Fatalf("GET %s: %d %s %v", path, code, body, err)
	}
	if err := json.Unmarshal(body, v); err != nil {
		b.t.Fatal(err)
	}
}

func names(list any, key string) []string {
	var out []string
	items, _ := list.([]any)
	for _, it := range items {
		if m, ok := it.(map[string]any); ok {
			out = append(out, fmt.Sprint(m[key]))
		}
	}
	return out
}

func TestReadTools(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	b.collect(140) // 35 minutes

	// Every tool answers, valid JSON within its bound, and its schema is
	// valid JSON.
	samples := map[string]string{
		"list_clusters":        `{}`,
		"cluster_status":       `{}`,
		"next_actions":         `{}`,
		"list_brokers":         `{"cluster":"demo"}`,
		"broker_detail":        `{"broker":1}`,
		"broker_inside":        `{"broker":1}`,
		"broker_replicas":      `{"broker":1}`,
		"through":              `{"scope":"broker","name":"1"}`,
		"broker_impact":        `{"broker":1}`,
		"brokers_writes":       `{}`,
		"broker_configuration": `{"broker":1}`,
		"list_topics":          `{}`,
		"topics_partitioning":  `{}`,
		"topics_batching":      `{}`,
		"topics_growth":        `{"of":"topics"}`,
		"lag_grid":             `{"group":"clickstream-agg","topic":"clickstream"}`,
		"topic_detail":         `{"topic":"clickstream"}`,
		"message_reading":      `{"topic":"clickstream","mode":"last","last":50}`,
		"list_groups":          `{}`,
		"groups_board":         `{"by":"host"}`,
		"group_detail":         `{"group":"clickstream-agg"}`,
		"consumer_topology":    `{"side":"brokers"}`,
		"streams_apps":         `{}`,
		"streams_app":          `{"app":"orders-enricher"}`,
		"activity":             `{"of":"groups","from":"-30m"}`,
		"history":              `{"measure":"group_lag","object":"clickstream-agg","from":"-1h"}`,
		"events":               `{}`,
		"alerts":               `{}`,
		"alert_channels":       `{}`,
		"rules":                `{}`,
		"rule_trial":           `{"metric":"group.lag_seconds","op":">","value":600,"for":"10m"}`,
		"remedies":             `{"problem_kind":"disk_full"}`,
		"search":               `{"q":"click"}`,
		"moves":                `{}`,
		"changes_between":      `{"from":"-30s"}`,
		"flow":                 `{"level":"topics","trouble":true}`,
		"broker_metrics":       `{"broker":1}`, // a cluster with no agents says so
		"diagnose_group":       `{"group":"clickstream-agg"}`,
		"diagnose_topic":       `{"topic":"clickstream"}`,
		"families":             `{}`,
		"message_drafts":       `{}`, "message_sends": `{}`, "message_prepare": `{"template":"incident","cluster":"atelier","object":"billing"}`,
		"compare":            `{"series":[{"measure":"group_lag","object":"clickstream-agg"},{"measure":"group_lag","object":"clickstream-agg","shift":"1h"}],"from":"-30m"}`,
		"group_families":     `{}`,
		"what_if_lost":       `{"scope":"broker","name":"1"}`,
		"rack_exchanges":     `{"unit":"msgs"}`,
		"guide":              `{"query":"growing_lag"}`,
		"open_screen":        `{"screen":"topic","topic":"clickstream"}`,
		"explain_screen":     `{"screen":"flow","view":"path"}`,
		"access":             `{"resource":"topic:clickstream"}`,
		"acls":               `{"principal":"ops"}`,
		"quotas":             `{}`,
		"accounts":           `{}`,
		"teams":              `{}`,
		"notes":              `{}`,
		"operations":         `{}`,
		"approvals":          `{}`,
		"replays":            `{}`,
		"chronicle":          `{"object":"cluster"}`,
		"annotations":        `{}`,
		"versions":           `{"from":"-168h"}`,
		"restart_ready":      `{"broker":1}`,
		"leadership_away":    `{}`,
		"cleanup_candidates": `{}`,
		"config_checks":      `{}`, "morning_check": `{}`,
		"check_cluster": `{"step":"addresses","cluster":{"bootstrap":["127.0.0.1:1"]}}`, "add_cluster": `{"cluster":{"name":"x","sim":"small"}}`,
		// A cluster that declares no registry and no Connect: the tools say so.
		"schemas":           `{"topic":"orders"}`,
		"compatibility":     `{"subject":"orders-value","schema":"\"string\""}`,
		"connectors":        `{}`,
		"connector_history": `{"connector":"orders-source","recurrence":true}`,
		"connect_health":    `{}`,
		"connect_plugins":   `{}`,

		// The dashboard of the person, in the order of the catalogue: set_block makes s1, move, resize and remove use it,
		// undo puts it back (tools_dashboard_test.go tests each one).
		"dashboard_read":      `{}`,
		"dashboard_set_block": `{"board":"demo","block":{"id":"s1","form":"indicator","clusters":["demo"],"object":"cluster","selection":{"mode":"names","names":["demo"]},"measure":"cluster_alerts","reduce":"each","window":"now"}}`,
		"dashboard_move":      `{"board":"demo","block_id":"s1","col":0,"row":0}`,
		"dashboard_resize":    `{"board":"demo","block_id":"s1","w":3,"h":1}`,
		"dashboard_remove":    `{"board":"demo","block_id":"s1"}`,
		"dashboard_undo":      `{"board":"demo"}`,

		// Koncierge itself: its health.
		"koncierge_health": `{}`, "koncierge_rights": `{}`, "audit": `{"nature":"actions","limit":5}`,
	}
	for _, tool := range b.cat.Tools() {
		if _, err := json.Marshal(tool.Params); err != nil {
			t.Errorf("%s: schema: %v", tool.Name, err)
		}
		args, ok := samples[tool.Name]
		if strings.HasPrefix(tool.Name, "plan_") {
			continue // TestPlans, on a cluster open to actions
		}
		if !ok {
			t.Errorf("%s: no sample", tool.Name)
			continue
		}
		if tool.Name == "streams_app" { // the bench has no Streams application: the tool says so (tools_streams_test.go has them)
			if _, err := b.cat.Run(context.Background(), b.env(operator), tool.Name, json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), "not a Kafka Streams application") {
				t.Errorf("streams_app on a cluster without application: %v", err)
			}
			continue
		}
		if tool.Name == "check_cluster" || tool.Name == "add_cluster" { // check_cluster: the operator of the bench is refused; add_cluster gives only the link (tools_clusters_test.go runs them)
			if tool.Name == "add_cluster" {
				continue
			}
			if _, err := b.cat.Run(context.Background(), b.env(operator), tool.Name, json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), "super administrator") {
				t.Errorf("%s for an operator: %v", tool.Name, err)
			}
			continue
		}
		if tool.Name == "approvals" { // the bench opens no action: the route of the requests says so (tools_approvals_test.go reads them)
			if _, err := b.cat.Run(context.Background(), b.env(operator), tool.Name, json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), "actions_disabled") {
				t.Errorf("approvals on a cluster that opens no action: %v", err)
			}
			continue
		}
		b.run(tool.Name, args)
	}

	// The fleet: one cluster, its counts and the date.
	fleet := b.run("list_clusters", `{}`)
	if ids := names(fleet["clusters"], "id"); len(ids) != 1 || ids[0] != "demo" || fleet["now"] != b.clk.Now().Format(time.RFC3339) {
		t.Errorf("fleet: %v", fleet)
	}
	// Problems carry the link that highlights them.
	status := b.run("cluster_status", `{}`)
	for _, l := range names(status["problems"], "link") {
		if !strings.HasPrefix(l, "/c/demo?focus=") {
			t.Errorf("problem link %s", l)
		}
	}

	// Topics above a size: the same as the API, one copy of the data.
	var list struct {
		Items []topicItem `json:"items"`
	}
	b.apiGet("/clusters/demo/topics?limit=10000", &list)
	var sizes []int64
	for _, tp := range list.Items {
		sizes = append(sizes, tp.Bytes/int64(max(tp.Replication, 1)))
	}
	threshold := sizes[0] / 2
	want := map[string]bool{}
	for i, tp := range list.Items {
		if sizes[i] >= threshold {
			want[tp.Name] = true
		}
	}
	got := b.run("list_topics", fmt.Sprintf(`{"min_size_bytes":%d,"limit":50}`, threshold))
	gotNames := names(got["topics"], "name")
	if len(gotNames) != len(want) || int(got["matched"].(float64)) != len(want) {
		t.Errorf("min_size_bytes %d: got %v, want %v", threshold, gotNames, want)
	}
	for _, n := range gotNames {
		if !want[n] {
			t.Errorf("min_size_bytes kept %s", n)
		}
	}
	if l := names(got["topics"], "link"); len(l) > 0 && !strings.HasPrefix(l[0], "/c/demo/t/") {
		t.Errorf("topic link %s", l[0])
	}

	// Topics read by more than one group: orders, by billing and analytics.
	shared := b.run("list_topics", `{"min_readers":2}`)
	if n := names(shared["topics"], "name"); len(n) != 1 || n[0] != "orders" {
		t.Errorf("min_readers 2: %v", shared["topics"])
	}
	if g := b.run("list_groups", `{"min_topics":2}`); int(g["matched"].(float64)) != 0 {
		t.Errorf("min_topics 2: %v", g["groups"])
	}

	// Groups that read the most since a date: the same as the route.
	act := b.run("activity", `{"of":"groups","from":"-30m","min":1}`)
	var page struct {
		Items []struct {
			Name     string
			Messages int64
		}
	}
	from := b.clk.Now().Add(-30 * time.Minute).UnixMilli()
	b.apiGet(fmt.Sprintf("/clusters/demo/activity?of=groups&min=1&from=%d", from), &page)
	if gn := names(act["items"], "name"); len(gn) != len(page.Items) || len(gn) == 0 || gn[0] != page.Items[0].Name {
		t.Errorf("activity: %v, route %+v", gn, page.Items)
	}

	// A group late: its readings and the bounds of its delay.
	g := b.run("group_detail", `{"group":"clickstream-agg"}`)
	if r := names(g["readings"], "topic"); len(r) != 1 || r[0] != "clickstream" {
		t.Errorf("readings: %v", g["readings"])
	}
	lagging := b.run("list_groups", `{"min_lag":1}`)
	for _, n := range names(lagging["groups"], "name") {
		if n == "payments-svc" {
			t.Errorf("payments-svc has no lag, listed by min_lag: %v", lagging["groups"])
		}
	}
	// History: points, at most 24, of a measure that moves.
	h := b.run("history", `{"measure":"group_lag","object":"clickstream-agg","from":"-35m"}`)
	if pts, _ := h["points"].([]any); len(pts) == 0 || len(pts) > 24 {
		t.Errorf("history points: %v", h)
	}
	if s := b.run("search", `{"q":"click"}`); !strings.Contains(fmt.Sprint(s["found"]), "/c/demo/t/clickstream") {
		t.Errorf("search: %v", s)
	}
}

// The answers stay within their bound on the widest objects: a topic of
// 1,200 partitions and a group that reads 2,000 topics.
func TestToolsBounded(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: wide\n    sim: wide\n  - id: atelier\n    sim: small\n    actions: {enabled: true, guardrails: {max_partitions: 2000}}\n")
	b.collect(2)
	body := map[string]any{"kind": "topic.create", "topic": "big", "partitions": 1200, "replication": 3}
	_, raw, _ := b.srv.Call(context.Background(), operator, "POST", "/api/v1/clusters/atelier/actions/plan", body)
	var plan struct {
		Fingerprint string `json:"fingerprint"`
		Confirm     string `json:"confirm"`
	}
	json.Unmarshal(raw, &plan)
	body["fingerprint"], body["confirm"] = plan.Fingerprint, plan.Confirm
	if code, raw, _ := b.srv.Call(context.Background(), operator, "POST", "/api/v1/clusters/atelier/actions/execute", body); code != 200 {
		t.Fatalf("create big: %d %s", code, raw)
	}
	b.collect(24)

	big := b.run("topic_detail", `{"cluster":"atelier","topic":"big"}`)
	if big["partitions"].(float64) != 1200 {
		t.Errorf("big: %v", big["partitions"])
	}
	for _, c := range []struct{ tool, args string }{
		{"group_detail", `{"cluster":"wide","group":"ingest"}`},
		{"group_detail", `{"cluster":"wide","group":"archive"}`},
		{"diagnose_group", `{"cluster":"wide","group":"ingest"}`},
		{"diagnose_group", `{"cluster":"wide","group":"archive"}`},
		{"diagnose_topic", `{"cluster":"atelier","topic":"big"}`},
		{"families", `{"cluster":"wide","limit":50}`},
		{"group_families", `{"cluster":"wide","limit":50}`},
		{"list_topics", `{"cluster":"wide","limit":50,"reader_names":true,"max_replication":3}`},
		{"list_groups", `{"cluster":"wide","limit":50,"growing":true}`},
		{"broker_detail", `{"cluster":"wide","broker":1,"changes":true}`},
		{"list_topics", `{"cluster":"wide","limit":50}`},
		{"list_topics", `{"cluster":"atelier","limit":50,"sort":"partitions"}`},
		{"list_groups", `{"cluster":"wide","limit":50}`},
		{"activity", `{"cluster":"wide","of":"topics","limit":50}`},
		{"broker_detail", `{"cluster":"atelier","broker":1,"changes":true,"from":"-72h"}`},
		{"broker_replicas", `{"cluster":"wide","broker":1}`},
		{"broker_configuration", `{"cluster":"wide","broker":1}`},
		{"broker_replicas", `{"cluster":"wide","broker":1,"as":"time","cmp":"hour"}`},
		{"list_brokers", `{"cluster":"wide"}`},
		{"cluster_status", `{"cluster":"wide"}`},
		{"list_clusters", `{}`},
		{"events", `{"cluster":"atelier","limit":60}`},
		{"search", `{"q":"ingest"}`},
		{"lag_grid", `{"cluster":"wide","group":"ingest","topic":"ingest.orders.0000","limit":48}`},
	} {
		b.run(c.tool, c.args)
	}
}

func TestToolErrors(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: a\n    sim: small\n  - id: b\n    sim: small\n")
	b.collect(2)
	ctx := context.Background()
	for _, c := range []struct{ tool, args, want string }{
		{"nope", `{}`, "unknown tool"},
		{"cluster_status", `{}`, "one of: a, b"},
		{"topic_detail", `{"cluster":"a","topic":"missing"}`, "not_found"},
		{"topic_detail", `{"cluster":"a"}`, "topic is required"},
		{"history", `{"cluster":"a","measure":"cpu","object":"x"}`, "measure must be"},
		{"events", `{"cluster":"a","from":"yesterday"}`, "expected a date"},
		{"list_topics", `[1]`, "JSON object"},
	} {
		_, err := b.cat.Run(ctx, b.env(operator), c.tool, json.RawMessage(c.args))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %s: %v, want %q", c.tool, c.args, err, c.want)
		}
	}
	// Dates: a duration before now, and the links of a dated reading.
	at := b.clk.Now().Add(-15 * time.Second).UnixMilli()
	s := b.run("cluster_status", `{"cluster":"a","at":"-15s"}`)
	if l := fmt.Sprint(s["link"]); !strings.Contains(l, "at="+fmt.Sprint(at)) {
		t.Errorf("dated link %s, want at=%d", l, at)
	}
	// An outside assistant gets absolute links.
	env := b.env(operator)
	env.Base = "https://koncierge.example"
	out, err := b.cat.Run(ctx, env, "list_topics", json.RawMessage(`{"cluster":"a","limit":1}`))
	if err != nil || !strings.Contains(string(out), `"link":"https://koncierge.example/c/a/t/`) {
		t.Errorf("absolute links: %s %v", out, err)
	}
}

// lag_grid gives the most late partitions of a group on a topic, folds the others and keeps its columns and its rows within the bounds.
func TestLagGrid(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(140)
	cells := func(m map[string]any) []any { return m["cells"].([]any) }
	g := b.run("lag_grid", `{"group":"clickstream-agg","topic":"clickstream","hours":72,"limit":5}`)
	rows := g["rows"].([]any)
	if len(rows) != 5 || len(cells(rows[0].(map[string]any))) != 24 || g["step_s"].(float64) != 10800 {
		t.Fatalf("5 rows of 24 columns of 3 hours expected: %d rows, step %v", len(rows), g["step_s"])
	}
	rest := g["rest"].(map[string]any)
	if int(rest["count"].(float64)) != 7 || len(cells(rest)) != 24 {
		t.Errorf("the 7 other partitions fold in one row: %v", rest)
	}
	if !strings.HasSuffix(g["link"].(string), "/c/demo/g/clickstream-agg/t/clickstream") || g["thresholds"] != nil {
		t.Errorf("a link and no thresholds: %v", g)
	}
	// The folded row is at least as late as the latest partition it holds, column by column.
	first, last := rows[0].(map[string]any), rows[4].(map[string]any)
	if first["max"].(float64) < last["max"].(float64) {
		t.Errorf("the most late partition comes first: %v then %v", first["max"], last["max"])
	}
	// The folded row is, column by column, the maximum of the rows it holds: read the same grid with every row kept.
	full := b.run("lag_grid", `{"group":"clickstream-agg","topic":"clickstream","hours":72,"limit":48}`)
	fullRows := full["rows"].([]any)
	if len(fullRows) != 12 || full["rest"] != nil {
		t.Fatalf("12 rows and no rest expected: %d, %v", len(fullRows), full["rest"])
	}
	for i, c := range rest["behind"].([]any) {
		var want any
		for _, r := range fullRows[5:] {
			if v, ok := r.(map[string]any)["behind"].([]any)[i].(float64); ok && (want == nil || v > want.(float64)) {
				want = v
			}
		}
		if c != want {
			t.Errorf("column %d: the folded row is %v behind, the worst of its rows is %v", i, c, want)
		}
	}
	for i, c := range cells(rest) {
		var want *float64
		for _, r := range fullRows[5:] {
			if v, ok := cells(r.(map[string]any))[i].(float64); ok && (want == nil || v > *want) {
				want = &v
			}
		}
		got, ok := c.(float64)
		switch {
		case want == nil && c != nil:
			t.Errorf("column %d: the folded row has %v where the folded rows have nothing", i, c)
		case want != nil && (!ok || got != *want):
			t.Errorf("column %d: the folded row has %v, the maximum of its rows is %v", i, c, *want)
		}
	}
	// now of the folded row is the greatest of the rows it holds.
	var wantNow float64
	for _, r := range fullRows[5:] {
		v, ok := r.(map[string]any)["now"].(float64)
		if !ok {
			t.Fatalf("a row without now: %v", r)
		}
		wantNow = max(wantNow, v)
	}
	if rest["now"] != wantNow {
		t.Errorf("now of the folded row: %v, want %v", rest["now"], wantNow)
	}
	// Past the bounds: the rows are those of the topic (12), the columns 24 at most.
	all := b.run("lag_grid", `{"group":"clickstream-agg","topic":"clickstream","hours":500,"limit":500}`)
	if n := len(all["rows"].([]any)); n != 12 || all["rest"] != nil {
		t.Errorf("all 12 partitions and no rest: %d, %v", n, all["rest"])
	}
	if n := len(cells(all["rows"].([]any)[0].(map[string]any))); n != 24 {
		t.Errorf("columns: %d", n)
	}
	if _, err := b.cat.Run(t.Context(), b.env(operator), "lag_grid", []byte(`{"group":"clickstream-agg"}`)); err == nil {
		t.Error("a topic is required")
	}
}

// lag_grid sums by member, machine or topic, gives what was lost on request, and asks for a topic or an axis.
func TestLagGridByAndLost(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(140)
	one := b.run("lag_grid", `{"group":"clickstream-agg","topic":"clickstream","limit":48,"lost":true}`)
	first := one["rows"].([]any)[0].(map[string]any)
	if len(first["produced"].([]any)) != 24 || len(first["read"].([]any)) != 24 || first["lost"] == nil || one["read"].(float64) != 12 {
		t.Errorf("speeds and lost by partition: %v", one)
	}
	g := b.run("lag_grid", `{"group":"clickstream-agg","by":"member","lost":true}`)
	rows := g["rows"].([]any)
	row := rows[0].(map[string]any)
	if g["by"] != "member" || g["topic"] != nil || row["key"] == "" || row["client_id"] == nil || row["host"] == nil || len(row["lag"].([]any)) != 24 || row["lost"] == nil {
		t.Fatalf("by member: %v", g)
	}
	if !strings.HasSuffix(g["link"].(string), "/c/demo/g/clickstream-agg") {
		t.Errorf("link without a topic: %v", g["link"])
	}
	// The mean size of the messages goes with a row; that of rows folded here is not one of theirs, and is left out.
	if row["read_size"] != 512.0 || row["produced_size"] != 512.0 {
		t.Errorf("sizes of the messages: %v read, %v produced, want 512", row["read_size"], row["produced_size"])
	}
	size := 512.0
	sum := lagSums{ReadSize: &size, ReadSizePartial: true, ProducedSize: &size, ProducedSizePartial: true}
	if sum.fold(&lagSums{}, 24); sum.ReadSize != nil || sum.ReadSizePartial || sum.ProducedSize != nil || sum.ProducedSizePartial {
		t.Errorf("a size of folded rows: %+v", sum)
	}
	if with := b.run("lag_grid", `{"group":"clickstream-agg","topic":"clickstream","by":"topic"}`); !strings.HasSuffix(with["link"].(string), "/t/clickstream") || with["rows"].([]any)[0].(map[string]any)["lost"] != nil {
		t.Errorf("by topic, without lost: %v", with)
	}
	// Past the limit, the rows fold in one, summed.
	folded := b.run("lag_grid", `{"group":"billing","by":"member","limit":1}`)
	all := b.run("lag_grid", `{"group":"billing","by":"member","limit":48}`)
	if n := len(all["rows"].([]any)); n != 2 {
		t.Fatalf("billing has 2 members: %d rows", n)
	}
	rest := folded["rest"].(map[string]any)
	second := all["rows"].([]any)[1].(map[string]any)
	if rest["count"].(float64) != 1 || rest["partitions"] != second["partitions"] || rest["now"] != second["now"] {
		t.Errorf("rest %v, want %v", rest, second)
	}
	// q filters what by sums, and only with by.
	one0 := b.run("lag_grid", `{"group":"clickstream-agg","by":"topic","q":"p0"}`)
	if one0["partitions"].(float64) != 1 {
		t.Errorf("q of one partition: %v", one0)
	}
	if _, err := b.cat.Run(t.Context(), b.env(operator), "lag_grid", []byte(`{"group":"clickstream-agg","topic":"clickstream","q":"p0"}`)); err == nil || !strings.Contains(err.Error(), "q comes with by") {
		t.Errorf("q without by: %v", err)
	}
	_, err := b.cat.Run(t.Context(), b.env(operator), "lag_grid", []byte(`{"group":"clickstream-agg"}`))
	if err == nil || !strings.Contains(err.Error(), "topic or by") {
		t.Errorf("neither topic nor by: %v", err)
	}
}

// lag_grid by family gives how many topics each row adds up, the folded row too.
func TestLagGridByFamily(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: wide\n    sim: wide\n    families:\n      rules:\n        - match: '[02468]$'\n          name: even\n        - match: '[13579]$'\n          name: odd\n")
	b.collect(4)
	number := func(m any, key string) float64 {
		n, _ := m.(map[string]any)[key].(float64)
		return n
	}
	all := b.run("lag_grid", `{"group":"ingest","by":"family","limit":48}`)
	rows := all["rows"].([]any)
	if all["by"] != "family" || len(rows) != 2 || all["rest"] != nil || number(rows[0], "topics") < 2 || number(rows[1], "topics") < 2 {
		t.Fatalf("two families of several topics: %v", all)
	}
	folded := b.run("lag_grid", `{"group":"ingest","by":"family","limit":1}`)
	if rest := folded["rest"]; number(rest, "topics") != number(rows[1], "topics") || number(rest, "count") != 1 {
		t.Errorf("the folded row counts its topics: %v, want those of %v", rest, rows[1])
	}
	one := b.run("lag_grid", `{"group":"ingest","by":"topic","limit":1}`)
	if number(one["rows"].([]any)[0], "topics") != 0 || number(one["rest"], "topics") != 0 {
		t.Errorf("topics is of by family only: %v", one)
	}
}
