package clusters

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/alerts"
	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/security"
	"koncierge/internal/store"
)

// serveGovernance serves the clusters of a configuration with local accounts and
// its teams, through the real routes, as serveRoles does.
func serveGovernance(t *testing.T, yaml string) *rolesRig {
	t.Helper()
	ctx := context.Background()
	cfg, err := config.Parse([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	clk := clock.NewManual(t0)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	reg := New(cfg.Clusters)
	reg.SetTeams(cfg.Teams)
	if err := reg.Open(ctx, t.TempDir(), clk, log); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.Close)
	for _, c := range reg.List() {
		c.coll.CollectTopology(ctx)
		c.coll.CollectOffsets(ctx)
	}
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	svc := auth.New(cfg.Auth, st, clk, log, false)
	svc.SetClusters(cfg.Clusters)
	// The engine is not run: it lists the channels that the alerts would use.
	engine := alerts.New(cfg.Alerts, st, clk, log)
	engine.SetTeams(cfg.Teams)
	reg.SetAlerts(engine)
	s := api.New(api.Options{Log: log, Clock: clk, Store: st, Auth: svc})
	Register(s, reg)
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	return &rolesRig{t: t, srv: srv, server: s, st: st, svc: svc}
}

// fetch sends a request and decodes the answer into v when it is a success.
func (p *person) fetch(method, path string, body, v any) int {
	p.r.t.Helper()
	status, out := p.do(method, path, body)
	if v != nil && status/100 == 2 {
		if err := json.NewDecoder(bytes.NewReader([]byte(out))).Decode(v); err != nil {
			p.r.t.Fatalf("%s %s: %v: %s", method, path, err, out)
		}
	}
	return status
}

// The teams of the tests: sales owns orders and clickstream, payments owns
// payments. The simulated cluster small has the topics orders, clickstream,
// payments, audit-log, legacy-events and hot-events; the groups billing,
// analytics, clickstream-agg and payments-svc.
const teamsYAML = `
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
  - {id: a, sim: small}
  - {id: b, sim: small}
`

type teamed struct {
	Name string `json:"name"`
	Team string `json:"team"`
}

func teamsOf(items []teamed) map[string]string {
	out := map[string]string{}
	for _, it := range items {
		out[it.Name] = it.Team
	}
	return out
}

func TestTheTeamIsInTheTopicsAndTheGroups(t *testing.T) {
	r := serveGovernance(t, teamsYAML)
	r.addLocal("admin", auth.RoleOperator, nil)
	p := r.must("admin", localPassword)

	var topics struct {
		Items []teamed `json:"items"`
	}
	if status := p.fetch("GET", "/api/v1/clusters/a/topics", nil, &topics); status != 200 {
		t.Fatalf("topics: %d", status)
	}
	got := teamsOf(topics.Items)
	for topic, want := range map[string]string{"orders": "sales", "clickstream": "sales", "payments": "payments", "audit-log": "", "hot-events": ""} {
		if team, ok := got[topic]; !ok || team != want {
			t.Errorf("team of %s: %q (listed %v), want %q", topic, team, ok, want)
		}
	}

	// The filter: a team, another, and what no team owns.
	listed := func(path string) []string {
		t.Helper()
		var page struct {
			Total int      `json:"total"`
			Items []teamed `json:"items"`
		}
		if status := p.fetch("GET", path, nil, &page); status != 200 {
			t.Fatalf("GET %s: %d", path, status)
		}
		var out []string
		for _, it := range page.Items {
			out = append(out, it.Name)
		}
		slices.Sort(out)
		if page.Total != len(out) {
			t.Errorf("%s: total %d for %d items", path, page.Total, len(out))
		}
		return out
	}
	for path, want := range map[string][]string{
		"/api/v1/clusters/a/topics?team=sales":         {"clickstream", "orders"},
		"/api/v1/clusters/a/topics?team=payments":      {"payments"},
		"/api/v1/clusters/a/topics?team=-":             {"audit-log", "hot-events", "legacy-events"},
		"/api/v1/clusters/a/topics?team=ghost":         nil,
		"/api/v1/clusters/a/topics?team=sales&q=click": {"clickstream"},
		"/api/v1/clusters/a/groups?team=sales":         {"analytics", "billing", "clickstream-agg"},
		"/api/v1/clusters/a/groups?team=payments":      {"payments-svc"},
		"/api/v1/clusters/a/groups?team=-":             nil,
	} {
		if got := listed(path); !slices.Equal(got, want) {
			t.Errorf("GET %s: %v, want %v", path, got, want)
		}
	}

	// The detail of a topic and of a group.
	var topic struct {
		Summary teamed `json:"summary"`
	}
	if status := p.fetch("GET", "/api/v1/clusters/a/topics/orders", nil, &topic); status != 200 || topic.Summary.Team != "sales" {
		t.Errorf("topic: %d %+v", status, topic)
	}
	var group struct {
		Summary teamed `json:"summary"`
	}
	if status := p.fetch("GET", "/api/v1/clusters/a/groups/payments-svc", nil, &group); status != 200 || group.Summary.Team != "payments" {
		t.Errorf("group: %d %+v", status, group)
	}
	var bare struct {
		Summary teamed `json:"summary"`
	}
	if status := p.fetch("GET", "/api/v1/clusters/a/topics/audit-log", nil, &bare); status != 200 || bare.Summary.Name != "audit-log" || bare.Summary.Team != "" {
		t.Errorf("a topic without team: %d %+v", status, bare)
	}
	var clusters struct {
		Items []Summary `json:"items"`
	}
	if status := p.fetch("GET", "/api/v1/clusters", nil, &clusters); status != 200 || len(clusters.Items) == 0 || !slices.Equal(clusters.Items[0].Teams, []string{"sales", "payments"}) {
		t.Errorf("the cluster list names the teams: %d %+v", status, clusters)
	}
}

func TestTheTeamIsInTheSecurity(t *testing.T) {
	r := serveGovernance(t, teamsYAML)
	r.addLocal("admin", auth.RoleOperator, nil)
	p := r.must("admin", localPassword)

	var acls struct {
		Items []struct {
			Principal string `json:"principal"`
			Team      string `json:"team"`
		} `json:"items"`
	}
	if status := p.fetch("GET", "/api/v1/clusters/a/security/acls?limit=1000", nil, &acls); status != 200 || len(acls.Items) == 0 {
		t.Fatalf("acls: %d", status)
	}
	seen := map[string]string{}
	for _, a := range acls.Items {
		seen[a.Principal] = a.Team
	}
	for principal, want := range map[string]string{"User:orders-consumer": "sales", "User:payments-producer": "payments", "User:ops": "", "User:contractor": ""} {
		if team, ok := seen[principal]; !ok || team != want {
			t.Errorf("team of %s: %q (listed %v), want %q", principal, team, ok, want)
		}
	}

	var users struct {
		Items []struct {
			Name string `json:"name"`
			Team string `json:"team"`
		} `json:"items"`
	}
	if status := p.fetch("GET", "/api/v1/clusters/a/security/users", nil, &users); status != 200 {
		t.Fatalf("users: %d", status)
	}
	teams := map[string]string{}
	for _, u := range users.Items {
		teams[u.Name] = u.Team
	}
	if teams["clickstream-producer"] != "sales" || teams["payments-consumer"] != "payments" || teams["ops"] != "" {
		t.Errorf("teams of the accounts: %v", teams)
	}

	var access struct {
		Principal struct {
			Principal string `json:"principal"`
			Team      string `json:"team"`
		} `json:"principal"`
	}
	if status := p.fetch("GET", "/api/v1/clusters/a/security/access?principal=User:payments-producer", nil, &access); status != 200 || access.Principal.Team != "payments" || access.Principal.Principal != "User:payments-producer" {
		t.Errorf("rights of a principal: %d %+v", status, access)
	}
}

func TestWhatEachTeamOwnsOnACluster(t *testing.T) {
	r := serveGovernance(t, teamsYAML)
	r.addLocal("admin", auth.RoleOperator, nil)
	p := r.must("admin", localPassword)
	var out struct {
		Items []struct {
			Name           string   `json:"name"`
			Topics         int      `json:"topics"`
			Groups         int      `json:"groups"`
			Principals     int      `json:"principals"`
			TopicNames     []string `json:"topic_names"`
			GroupNames     []string `json:"group_names"`
			PrincipalNames []string `json:"principal_names"`
			Channels       []string `json:"channels"`
		} `json:"items"`
		None struct {
			Name       string   `json:"name"`
			Topics     int      `json:"topics"`
			Groups     int      `json:"groups"`
			Principals int      `json:"principals"`
			TopicNames []string `json:"topic_names"`
		} `json:"none"`
		Principals string `json:"principals"`
	}
	if status := p.fetch("GET", "/api/v1/clusters/a/teams", nil, &out); status != 200 {
		t.Fatalf("teams: %d", status)
	}
	if len(out.Items) != 2 || out.Items[0].Name != "sales" || out.Items[1].Name != "payments" {
		t.Fatalf("teams, in the order of the file: %+v", out.Items)
	}
	sales, pay := out.Items[0], out.Items[1]
	if sales.Topics != 2 || !slices.Equal(sales.TopicNames, []string{"clickstream", "orders"}) || sales.Groups != 3 || pay.Topics != 1 || pay.Groups != 1 || !slices.Equal(pay.GroupNames, []string{"payments-svc"}) {
		t.Errorf("sales %+v, payments %+v", sales, pay)
	}
	if sales.Principals < 3 || !slices.Contains(sales.PrincipalNames, "User:orders-consumer") || !slices.Contains(pay.PrincipalNames, "User:payments-producer") || slices.Contains(pay.PrincipalNames, "User:ops") {
		t.Errorf("principals: sales %v, payments %v", sales.PrincipalNames, pay.PrincipalNames)
	}
	if out.None.Name != "" || out.None.Topics != 3 || out.None.Groups != 0 || !slices.Contains(out.None.TopicNames, "audit-log") || out.None.Principals == 0 {
		t.Errorf("no team: %+v", out.None)
	}
	if out.Principals != "ok" {
		t.Errorf("state of the principals: %q", out.Principals)
	}
	// Without a global channel or a team's own, none is listed.
	if len(sales.Channels) != 0 {
		t.Errorf("channels: %v", sales.Channels)
	}
	// Only the clusters one sees.
	r.addLocal("carol", auth.RoleNone, map[string]auth.Role{"a": auth.RoleReader})
	if status := r.must("carol", localPassword).fetch("GET", "/api/v1/clusters/b/teams", nil, nil); status != 404 {
		t.Errorf("teams of a cluster not seen: %d", status)
	}
}

// Without teams, nothing says "team", and the lists are what they were.
func TestWithoutTeamsNothingIsOwned(t *testing.T) {
	r := serveGovernance(t, "auth:\n  mode: local\nclusters:\n  - {id: a, sim: small}\n")
	r.addLocal("admin", auth.RoleOperator, nil)
	p := r.must("admin", localPassword)
	for _, path := range []string{
		"/clusters", "/clusters/a/topics", "/clusters/a/topics/orders", "/clusters/a/groups", "/clusters/a/groups/billing",
		"/clusters/a/security/acls?limit=1000", "/clusters/a/security/users", "/clusters/a/security/access?principal=User:ops",
	} {
		status, body := p.do("GET", "/api/v1"+path, nil)
		if status != 200 {
			t.Errorf("GET %s: %d", path, status)
		}
		for _, key := range []string{`"team"`, `"teams"`, `"tags"`, `"description"`} {
			if strings.Contains(body, key) {
				t.Errorf("GET %s says %s without teams or catalogue: %.200s", path, key, body)
			}
		}
	}
	// Everything has no team: "-" lists all, a name lists nothing.
	var all, none struct {
		Total int `json:"total"`
	}
	p.fetch("GET", "/api/v1/clusters/a/topics", nil, &all)
	p.fetch("GET", "/api/v1/clusters/a/topics?team=-", nil, &none)
	if all.Total == 0 || all.Total != none.Total {
		t.Errorf("topics %d, without team %d", all.Total, none.Total)
	}
	var some struct {
		Items []teamed `json:"items"`
		None  struct {
			Topics int `json:"topics"`
		} `json:"none"`
	}
	if status := p.fetch("GET", "/api/v1/clusters/a/teams", nil, &some); status != 200 || len(some.Items) != 0 || some.None.Topics == 0 {
		t.Errorf("teams: %d %+v", status, some)
	}
}

// The alerts list the channels of the teams after the global ones, and the
// teams say which of webhook and mail are their own, never where they lead.
func TestTheChannelsOfTheTeamsAreListed(t *testing.T) {
	r := serveGovernance(t, `
auth:
  mode: local
alerts:
  webhook: {url: 'http://127.0.0.1:9/global-secret'}
  mail: {addr: 'smtp.example:25', from: 'k@example', to: ['oncall@example']}
teams:
  - name: sales
    topics: ['^orders$']
    webhook: {url: 'http://127.0.0.1:9/sales-secret'}
    mail: {to: ['sales@example']}
  - name: payments
    topics: ['^payments$']
    webhook: {url: 'http://127.0.0.1:9/payments-secret'}
  - name: data
    topics: ['^audit-log$']
clusters:
  - {id: a, sim: small}
`)
	r.addLocal("admin", auth.RoleOperator, nil)
	p := r.must("admin", localPassword)
	var list struct {
		Channels []string `json:"channels"`
	}
	if status := p.fetch("GET", "/api/v1/alerts", nil, &list); status != 200 {
		t.Fatalf("alerts: %d", status)
	}
	if want := []string{"webhook", "mail", "team:sales:webhook", "team:sales:mail", "team:payments:webhook"}; !slices.Equal(list.Channels, want) {
		t.Errorf("channels: %v, want %v", list.Channels, want)
	}
	status, body := p.do("GET", "/api/v1/clusters/a/teams", nil)
	if status != 200 {
		t.Fatalf("teams: %d", status)
	}
	if strings.Contains(body, "secret") || strings.Contains(body, "example") {
		t.Errorf("the teams tell where their channels lead: %s", body)
	}
	var out struct {
		Items []struct {
			Name     string   `json:"name"`
			Channels []string `json:"channels"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for _, tm := range out.Items {
		got[tm.Name] = tm.Channels
	}
	if !slices.Equal(got["sales"], []string{"webhook", "mail"}) || !slices.Equal(got["payments"], []string{"webhook"}) || len(got["data"]) != 0 {
		t.Errorf("channels of the teams: %v", got)
	}
}

// The flow of the teams comes with the counts: the rate written by each team, the topics it draws and who reads
// them; without the rates (nil at the collection), flow_state says no_rates and nothing is drawn (teams_flow_test.go).
func TestTeamsAnswerCarriesTheFlow(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    sim: small\n")
	cfg, err := config.Parse([]byte(teamsYAML))
	if err != nil {
		t.Fatal(err)
	}
	r.reg.SetTeams(cfg.Teams)
	type answer struct {
		Items []struct {
			Name string   `json:"name"`
			Rate *float64 `json:"rate"`
		} `json:"items"`
		None struct {
			Rate *float64 `json:"rate"`
		} `json:"none"`
		Flow []struct {
			Name    string  `json:"name"`
			Written float64 `json:"written"`
			Topics  []struct {
				Name string `json:"name"`
			} `json:"topics"`
		} `json:"flow"`
		FlowState string `json:"flow_state"`
	}
	r.run(12)
	var out answer
	if status := r.get("/api/v1/clusters/demo/teams", &out); status != 200 || out.FlowState != "ok" {
		t.Fatalf("teams: %d %+v", status, out)
	}
	if len(out.Flow) != 3 || out.Flow[0].Name != "sales" || out.Flow[1].Name != "payments" || out.Flow[2].Name != "" {
		t.Fatalf("flow: %+v", out.Flow)
	}
	if out.Items[0].Rate == nil || *out.Items[0].Rate != out.Flow[0].Written || out.None.Rate == nil || *out.None.Rate != out.Flow[2].Written {
		t.Errorf("the rate of a team is what its flow writes: %+v", out)
	}
	if len(out.Flow[0].Topics) != 2 || len(out.Flow[2].Topics) != 3 {
		t.Errorf("topics drawn: sales %d, none %d", len(out.Flow[0].Topics), len(out.Flow[2].Topics))
	}
}

// A principal that no ACL names (a SCRAM account without a right) is counted apart; when the ACLs cannot be read, nothing is said.
func TestTeamsCountThePrincipalsWithoutACL(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    sim: small\n")
	cfg, err := config.Parse([]byte(teamsYAML))
	if err != nil {
		t.Fatal(err)
	}
	r.reg.SetTeams(cfg.Teams)
	r.run(12)
	type answer struct {
		Items []struct {
			Name                 string `json:"name"`
			Principals           int    `json:"principals"`
			PrincipalsWithoutACL *int   `json:"principals_without_acl"`
		} `json:"items"`
		None struct {
			Principals           int  `json:"principals"`
			PrincipalsWithoutACL *int `json:"principals_without_acl"`
		} `json:"none"`
	}
	var out answer
	if status := r.get("/api/v1/clusters/demo/teams", &out); status != 200 {
		t.Fatalf("teams: %d", status)
	}
	// What the simulator holds: the accounts and the ACLs, counted here from the routes themselves.
	var acls struct {
		Items []struct {
			Principal string `json:"principal"`
		} `json:"items"`
	}
	var users struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	r.get("/api/v1/clusters/demo/security/acls?limit=1000", &acls)
	r.get("/api/v1/clusters/demo/security/users?limit=1000", &users)
	named := map[string]bool{}
	for _, a := range acls.Items {
		named[a.Principal] = true
	}
	want := 0
	for _, u := range users.Items {
		if !named["User:"+u.Name] {
			want++
		}
	}
	total := 0
	for _, it := range out.Items {
		if it.PrincipalsWithoutACL == nil || *it.PrincipalsWithoutACL > it.Principals {
			t.Fatalf("%s: %+v", it.Name, it)
		}
		total += *it.PrincipalsWithoutACL
	}
	if out.None.PrincipalsWithoutACL == nil {
		t.Fatalf("no team: %+v", out.None)
	}
	if want == 0 {
		t.Fatal("the simulated cluster has no account without ACL: the test counts nothing")
	}
	if total+*out.None.PrincipalsWithoutACL != want {
		t.Errorf("without ACL: teams %d + none %d, accounts that no ACL names %d", total, *out.None.PrincipalsWithoutACL, want)
	}
}

func TestTeamsSayNothingOfTheACLsTheyCannotRead(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    sim: small\n")
	cfg, err := config.Parse([]byte(teamsYAML))
	if err != nil {
		t.Fatal(err)
	}
	r.reg.SetTeams(cfg.Teams)
	r.run(12)
	r.c.src = &refusingRead{Source: r.c.src, err: security.ErrDenied}
	var out struct {
		Items []map[string]any `json:"items"`
		None  map[string]any   `json:"none"`
	}
	if status := r.get("/api/v1/clusters/demo/teams", &out); status != 200 || len(out.Items) == 0 {
		t.Fatalf("teams: %d", status)
	}
	for _, it := range append(out.Items, out.None) {
		if _, there := it["principals_without_acl"]; there {
			t.Errorf("a count without the ACLs: %v", it)
		}
	}
}

func TestTeamsSayTheirPlaceAndTheirLag(t *testing.T) {
	r := objectsRig(t)
	r.run(12)
	type team struct {
		Bytes *int64   `json:"bytes"`
		Rate  *float64 `json:"rate"`
		Late  *int     `json:"late"`
		First *struct {
			Kind, Name string
		} `json:"first"`
	}
	var out struct {
		Items   []team         `json:"items"`
		None    team           `json:"none"`
		Summary map[string]any `json:"summary"`
		Topics  []any          `json:"topics"`
	}
	if status := r.get("/api/v1/clusters/demo/teams", &out); status != 200 {
		t.Fatalf("teams: %d", status)
	}
	sales := out.Items[0]
	if sales.Bytes == nil || *sales.Bytes == 0 || sales.Rate == nil || sales.Late == nil || out.None.First == nil || out.Topics != nil {
		t.Errorf("sales %+v, none %+v", sales, out.None)
	}
	s := out.Summary
	if s["topics"] != 6.0 || s["groups"] != 4.0 || s["none_topics"] != 3.0 || s["no_channel"] != 2.0 || s["bytes"] == nil || s["rate"] == nil || s["principals"] == nil {
		t.Errorf("summary: %v", s)
	}
}

func TestTeamsWithTheirObjects(t *testing.T) {
	r := objectsRig(t)
	r.run(12)
	var out struct {
		Topics []json.RawMessage `json:"topics"`
		Groups []struct {
			Name  string `json:"name"`
			Level string `json:"level"`
			Reads []struct {
				Topic string `json:"topic"`
			} `json:"reads"`
		} `json:"groups"`
	}
	if status := r.get("/api/v1/clusters/demo/teams?objects=true", &out); status != 200 {
		t.Fatalf("teams: %d", status)
	}
	if len(out.Topics) != 6 || len(out.Groups) != 4 {
		t.Fatalf("all of them: %d topics, %d groups", len(out.Topics), len(out.Groups))
	}
	for _, tp := range out.Topics {
		if len(tp) > 140 {
			t.Errorf("a topic weighs %d bytes: %s", len(tp), tp)
		}
	}
	if g := out.Groups[0]; g.Level == "" || len(g.Reads) == 0 {
		t.Errorf("a group: %+v", g)
	}
}
