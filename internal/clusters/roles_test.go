package clusters

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// rolesRig serves four simulated clusters behind the test directory, through
// the real routes and the real authentication.
//
//	a   operators: the group of alice
//	b   readers: the groups of alice and bob
//	c   operators: the group of carol (the "others")
//	d   no groups of its own: the global ones (readers: the group of bob)
type rolesRig struct {
	t      *testing.T
	srv    *httptest.Server
	server *api.Server
	st     *store.Store
	svc    *auth.Service
	reg    *Registry
	clk    *clock.Manual
	dir    string // the data directory of the store
}

func newRolesRig(t *testing.T) *rolesRig {
	t.Helper()
	dir := ldaptest.Start(t)
	return serveRoles(t, fmt.Sprintf(`
auth:
  mode: ldap
  ldap:
    url: %s
    ca_file: %s
    bind_dn: %s
    bind_password: %s
    user_base_dn: %s
    group_base_dn: %s
    reader_groups: ["%[7]s"]
clusters:
  - id: a
    sim: small
    actions: {enabled: true}
    access: {operator_groups: ["%[8]s"]}
  - id: b
    sim: small
    actions: {enabled: true}
    access: {reader_groups: ["%[8]s", "%[7]s"]}
  - id: c
    sim: small
    actions: {enabled: true}
    access: {operator_groups: ["%[9]s"]}
  - id: d
    sim: small
`, dir.URL, filepath.ToSlash(dir.CAFile), ldaptest.ServiceDN, ldaptest.ServicePass, ldaptest.PeopleBase, ldaptest.GroupBase,
		ldaptest.ReaderGroupDN, ldaptest.OperatorGroupDN, ldaptest.UnusedGroupDN))
}

// serveRoles serves the clusters of a configuration, with its authentication.
func serveRoles(t *testing.T, yaml string) *rolesRig {
	t.Helper()
	ctx := context.Background()
	cfg, err := config.Parse([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	clk := clock.NewManual(t0)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	reg := New(cfg.Clusters)
	reg.SetMasking(cfg.Masking.Rules)
	if err := reg.Open(ctx, t.TempDir(), clk, log); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.Close)
	for _, c := range reg.List() {
		c.coll.CollectTopology(ctx)
		c.coll.CollectOffsets(ctx)
	}
	dir := t.TempDir()
	st, err := store.Open(ctx, dir, clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	svc := auth.New(cfg.Auth, st, clk, log, false)
	svc.SetClusters(cfg.Clusters)
	svc.SetMasking(cfg.Masking)
	s := api.New(api.Options{Log: log, Clock: clk, Store: st, Auth: svc})
	Register(s, reg)
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	return &rolesRig{t: t, srv: srv, server: s, st: st, svc: svc, reg: reg, clk: clk, dir: dir}
}

// person is a browser logged in as someone.
type person struct {
	r    *rolesRig
	http *http.Client
	csrf string
}

func (r *rolesRig) login(name, password string) (*person, int) {
	r.t.Helper()
	jar, _ := cookiejar.New(nil)
	p := &person{r: r, http: &http.Client{Jar: jar}}
	body, _ := json.Marshal(map[string]string{"name": name, "password": password})
	resp, err := p.http.Post(r.srv.URL+"/api/v1/login", "application/json", bytes.NewReader(body))
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	var info api.SessionInfo
	json.NewDecoder(resp.Body).Decode(&info)
	p.csrf = info.CSRF
	return p, resp.StatusCode
}

func (r *rolesRig) must(name, password string) *person {
	r.t.Helper()
	p, status := r.login(name, password)
	if status != 200 {
		r.t.Fatalf("login %s: %d", name, status)
	}
	return p
}

func (p *person) do(method, path string, body any) (int, string) {
	p.r.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, p.r.srv.URL+path, rd)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", p.csrf)
	resp, err := p.http.Do(req)
	if err != nil {
		p.r.t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(out)
}

// seen lists the ids of the clusters a person is shown, with their roles.
func (p *person) seen() map[string]auth.Role {
	p.r.t.Helper()
	status, out := p.do("GET", "/api/v1/clusters", nil)
	if status != 200 {
		p.r.t.Fatalf("clusters: %d %s", status, out)
	}
	var list struct {
		Items []Summary `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		p.r.t.Fatal(err)
	}
	roles := map[string]auth.Role{}
	for _, c := range list.Items {
		roles[c.ID] = c.Role
	}
	return roles
}

var newTopic = actionBody{Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 1}

// alice operates a, reads b and has nothing on c: c answers as a cluster that
// does not exist, on every route, and b refuses the plans.
func TestRolesByClusterOfADirectoryAccount(t *testing.T) {
	checkAlice(t, newRolesRig(t).must("alice", ldaptest.AlicePassword))
}

// checkAlice checks the answers for a person who operates a, reads b and has
// nothing on c, in a rig whose clusters are a, b and c (and maybe more).
func checkAlice(t *testing.T, alice *person) {
	t.Helper()
	if got := alice.seen(); !slices.Equal(slices.Sorted(maps.Keys(got)), []string{"a", "b"}) || got["a"] != auth.RoleOperator || got["b"] != auth.RoleReader {
		t.Errorf("clusters of alice: %v", got)
	}
	// What a cluster that does not exist answers, the hidden one answers too.
	_, unknown := alice.do("GET", "/api/v1/clusters/zzz/summary", nil)
	if !strings.Contains(unknown, `"unknown cluster"`) || !strings.Contains(unknown, `"not_found"`) {
		t.Fatalf("unknown cluster: %s", unknown)
	}
	for _, path := range []string{
		"/clusters/c/summary", "/clusters/c/brokers", "/clusters/c/topics", "/clusters/c/topics/orders", "/clusters/c/topics/orders/messages",
		"/clusters/c/groups", "/clusters/c/issues", "/clusters/c/map", "/clusters/c/flow", "/clusters/c/moves", "/clusters/c/series", "/alerts?cluster=c",
	} {
		if status, body := alice.do("GET", "/api/v1"+path, nil); status != 404 || body != unknown {
			t.Errorf("GET %s: %d %s", path, status, body)
		}
	}
	for _, path := range []string{"/clusters/c/actions/plan", "/clusters/c/actions/execute", "/clusters/c/refresh", "/clusters/c/moves/1/pause"} {
		if status, body := alice.do("POST", "/api/v1"+path, newTopic); status != 404 || body != unknown {
			t.Errorf("POST %s: %d %s", path, status, body)
		}
	}
	if status, body := alice.do("POST", "/api/v1/alerts/silences", map[string]any{"cluster": "c", "minutes": 5}); status != 404 || body != unknown {
		t.Errorf("silence on c: %d %s", status, body)
	}
	// b is read, not acted on: the same refusal as everywhere for a reader.
	if status, body := alice.do("GET", "/api/v1/clusters/b/topics", nil); status != 200 {
		t.Errorf("topics of b: %d %s", status, body)
	}
	for _, path := range []string{"/clusters/b/actions/plan", "/clusters/b/actions/execute", "/clusters/b/moves/1/pause"} {
		if status, body := alice.do("POST", "/api/v1"+path, newTopic); status != 403 || !strings.Contains(body, "forbidden") {
			t.Errorf("POST %s: %d %s", path, status, body)
		}
	}
	if status, body := alice.do("POST", "/api/v1/alerts/silences", map[string]any{"cluster": "b", "minutes": 5}); status != 403 {
		t.Errorf("silence on b: %d %s", status, body)
	}
	// a is hers.
	if status, body := alice.do("POST", "/api/v1/clusters/a/actions/plan", newTopic); status != 200 {
		t.Errorf("plan on a: %d %s", status, body)
	}
	if status, body := alice.do("POST", "/api/v1/alerts/silences", map[string]any{"cluster": "a", "minutes": 5}); status != 201 {
		t.Errorf("silence on a: %d %s", status, body)
	}
	// The session itself: no global role for her, and her roles by cluster.
	_, body := alice.do("GET", "/api/v1/session", nil)
	var session map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &session); err != nil {
		t.Fatalf("session of alice: %v %s", err, body)
	}
	if _, global := session["role"]; global || !strings.Contains(string(session["cluster_roles"]), `{"cluster":"a","role":"operator"}`) {
		t.Errorf("session of alice: %s", body)
	}
}

// The lists that cross the clusters show the visible ones only: the alerts and
// the silences, the search, the journal.
func TestCrossClusterListsAreFilteredByRole(t *testing.T) {
	r := newRolesRig(t)
	ctx := context.Background()
	for _, id := range []string{"a", "b", "c", "d"} {
		if err := r.st.PutAlert(ctx, store.Alert{Cluster: id, ID: "k", Kind: "k", Severity: "warn", Since: 1}); err != nil {
			t.Fatal(err)
		}
		if _, err := r.st.AddSilence(ctx, store.Silence{Cluster: id, Until: t0.UnixMilli() + 3_600_000, Author: "x"}); err != nil {
			t.Fatal(err)
		}
		r.st.Audit(ctx, "x", "action.topic.create", id+"/t", nil)
	}
	r.st.Audit(ctx, "x", "login", "", nil)
	r.st.Audit(ctx, "x", "login.failure", "10.0.0.1", nil)

	clustersOf := func(p *person, path string) []string {
		t.Helper()
		status, body := p.do("GET", path, nil)
		if status != 200 {
			t.Fatalf("GET %s: %d %s", path, status, body)
		}
		var out struct {
			Items    []struct{ Cluster string }
			Silences []struct{ Cluster string }
		}
		json.Unmarshal([]byte(body), &out)
		var ids []string
		for _, a := range out.Items {
			ids = append(ids, "alert:"+a.Cluster)
		}
		for _, s := range out.Silences {
			ids = append(ids, "silence:"+s.Cluster)
		}
		slices.Sort(ids)
		return ids
	}
	alice := r.must("alice", ldaptest.AlicePassword)
	if got := clustersOf(alice, "/api/v1/alerts"); !slices.Equal(got, []string{"alert:a", "alert:b", "silence:a", "silence:b"}) {
		t.Errorf("alerts of alice: %v", got)
	}
	// Bob reads b and d (the global readers), nothing else.
	bob := r.must("bob", ldaptest.BobPassword)
	if got := clustersOf(bob, "/api/v1/alerts"); !slices.Equal(got, []string{"alert:b", "alert:d", "silence:b", "silence:d"}) {
		t.Errorf("alerts of bob: %v", got)
	}
	// The search finds a topic of a and b, not of c.
	hits := func(p *person) []string {
		t.Helper()
		status, body := p.do("GET", "/api/v1/search?q=a", nil)
		if status != 200 {
			t.Fatalf("search: %d %s", status, body)
		}
		var out struct{ Items []struct{ Cluster string } }
		json.Unmarshal([]byte(body), &out)
		var ids []string
		for _, h := range out.Items {
			if !slices.Contains(ids, h.Cluster) {
				ids = append(ids, h.Cluster)
			}
		}
		slices.Sort(ids)
		return ids
	}
	if got := hits(alice); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("search of alice: %v", got)
	}
	if got := hits(bob); !slices.Equal(got, []string{"b", "d"}) {
		t.Errorf("search of bob: %v", got)
	}
	// The journal: alice reads the entries of a, the one cluster she operates;
	// bob operates nothing; carol reads the entries of c.
	journal := func(p *person, query string) []string {
		t.Helper()
		status, body := p.do("GET", "/api/v1/audit"+query, nil)
		if status != 200 {
			t.Fatalf("audit%s: %d %s", query, status, body)
		}
		var out []struct{ Target string }
		json.Unmarshal([]byte(body), &out)
		var targets []string
		for _, e := range out {
			if strings.HasPrefix(e.Target, "a/") || strings.HasPrefix(e.Target, "b/") || strings.HasPrefix(e.Target, "c/") || strings.HasPrefix(e.Target, "d/") {
				targets = append(targets, e.Target)
			}
		}
		slices.Sort(targets)
		return targets
	}
	if got := journal(alice, ""); !slices.Equal(got, []string{"a/t"}) {
		t.Errorf("journal of alice: %v", got)
	}
	// The journal of a cluster is for its operators: a reader is refused, and
	// who does not see the cluster is told it is not there.
	if status, _ := alice.do("GET", "/api/v1/audit?cluster=b", nil); status != 403 {
		t.Errorf("journal of b for alice: %d", status)
	}
	if status, body := alice.do("GET", "/api/v1/audit?cluster=c", nil); status != 404 || !strings.Contains(body, "unknown cluster") {
		t.Errorf("journal of c for alice: %d %s", status, body)
	}
	if got := journal(alice, "?cluster=a"); !slices.Equal(got, []string{"a/t"}) {
		t.Errorf("journal of a for alice: %v", got)
	}
	if status, _ := bob.do("GET", "/api/v1/audit", nil); status != 403 {
		t.Errorf("journal of bob: %d", status)
	}
	carol := r.must("carol", ldaptest.CarolPassword)
	if got := journal(carol, ""); !slices.Equal(got, []string{"c/t"}) {
		t.Errorf("journal of carol: %v", got)
	}
	// Whoever has no role anywhere is not let in: dave is in no group.
	if _, status := r.login("dave", ldaptest.DavePassword); status != 401 {
		t.Errorf("dave in no group: %d", status)
	}
}

// A person with groups on one cluster only logs in and sees that cluster.
func TestAGroupOfOneClusterIsEnoughToLogIn(t *testing.T) {
	r := newRolesRig(t)
	carol := r.must("carol", ldaptest.CarolPassword)
	if got := carol.seen(); !slices.Equal(slices.Sorted(maps.Keys(got)), []string{"c"}) || got["c"] != auth.RoleOperator {
		t.Errorf("clusters of carol: %v", got)
	}
	if status, _ := carol.do("POST", "/api/v1/clusters/c/actions/plan", newTopic); status != 200 {
		t.Errorf("plan on c: %d", status)
	}
	for _, id := range []string{"a", "b", "d"} {
		if status, _ := carol.do("GET", "/api/v1/clusters/"+id+"/topics", nil); status != 404 {
			t.Errorf("topics of %s: %d", id, status)
		}
	}
}

// What the roles mean for the assistant, which calls the API as the person.
func TestTheCallOfAnAssistantKeepsTheRoles(t *testing.T) {
	r := newRolesRig(t)
	ctx := context.Background()
	alice := auth.User{Name: "alice", Clusters: map[string]auth.Role{"a": auth.RoleOperator, "b": auth.RoleReader, "c": auth.RoleNone}}
	code, body, err := r.server.Call(ctx, alice, "GET", "/api/v1/clusters", nil)
	if err != nil || code != 200 || strings.Contains(string(body), `"id":"c"`) || !strings.Contains(string(body), `"id":"b"`) {
		t.Errorf("clusters: %d %s %v", code, body, err)
	}
	if code, _, _ := r.server.Call(ctx, alice, "GET", "/api/v1/clusters/c/topics", nil); code != 404 {
		t.Errorf("topics of c: %d", code)
	}
	if code, _, _ := r.server.Call(ctx, alice, "POST", "/api/v1/clusters/c/actions/plan", newTopic); code != 404 {
		t.Errorf("plan on c: %d", code)
	}
	if code, _, _ := r.server.Call(ctx, alice, "POST", "/api/v1/clusters/b/actions/plan", newTopic); code != 403 {
		t.Errorf("plan on b: %d", code)
	}
	// The diagnosis of the alerts reads as a reader of everything.
	system := auth.User{Name: "koncierge", Role: auth.RoleReader}
	if code, _, _ := r.server.Call(ctx, system, "GET", "/api/v1/clusters/c/topics", nil); code != 200 {
		t.Errorf("topics of c for the system: %d", code)
	}
}

const localPassword = "a-long-enough-pw"

// addLocal creates a local account with a role, and roles on clusters.
func (r *rolesRig) addLocal(name string, role auth.Role, onClusters map[string]auth.Role) {
	r.t.Helper()
	h, err := auth.HashPassword(localPassword)
	if err != nil {
		r.t.Fatal(err)
	}
	roles := map[string]string{}
	for id, role := range onClusters {
		roles[id] = auth.RoleName(role)
	}
	if err := r.st.CreateUser(context.Background(), store.User{Name: name, Role: auth.RoleName(role), Source: auth.SourceLocal, Password: h, Clusters: roles}); err != nil {
		r.t.Fatal(err)
	}
}

const localClusters = `
auth:
  mode: local
clusters:
  - {id: a, sim: small, actions: {enabled: true}}
  - {id: b, sim: small, actions: {enabled: true}}
  - {id: c, sim: small, actions: {enabled: true}}
`

// A local account whose roles on the clusters are set for it gets the same
// answers as the directory account: operator of a, reader of b, nothing of c.
func TestRolesByClusterOfALocalAccount(t *testing.T) {
	r := serveRoles(t, localClusters)
	r.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator, "b": auth.RoleReader, "c": auth.RoleNone})
	checkAlice(t, r.must("alice", localPassword))
	// The same account with a global role and one cluster taken away.
	r.addLocal("bob", auth.RoleOperator, map[string]auth.Role{"b": auth.RoleReader, "c": auth.RoleNone})
	bob := r.must("bob", localPassword)
	if got := bob.seen(); got["a"] != auth.RoleOperator || got["b"] != auth.RoleReader || len(got) != 2 {
		t.Errorf("clusters of bob: %v", got)
	}
}

// Without groups of their own or roles set for the account, the role of the
// summary of each cluster is the global role of the account, and the routes
// answer as they always did.
func TestWithoutGroupsOrOverridesTheGlobalRoleApplies(t *testing.T) {
	r := serveRoles(t, localClusters)
	r.addLocal("erin", auth.RoleReader, nil)
	r.addLocal("frank", auth.RoleOperator, nil)
	for name, role := range map[string]auth.Role{"erin": auth.RoleReader, "frank": auth.RoleOperator} {
		p := r.must(name, localPassword)
		if got := p.seen(); !maps.Equal(got, map[string]auth.Role{"a": role, "b": role, "c": role}) {
			t.Errorf("clusters of %s: %v", name, got)
		}
		_, session := p.do("GET", "/api/v1/session", nil)
		if !strings.Contains(session, `"role":"`+string(role)+`"`) {
			t.Errorf("session of %s: %s", name, session)
		}
		for _, id := range []string{"a", "b", "c"} {
			if status, _ := p.do("GET", "/api/v1/clusters/"+id+"/topics", nil); status != 200 {
				t.Errorf("%s: topics of %s: %d", name, id, status)
			}
			want := 200
			if role == auth.RoleReader {
				want = 403
			}
			if status, _ := p.do("POST", "/api/v1/clusters/"+id+"/actions/plan", newTopic); status != want {
				t.Errorf("%s: plan on %s: %d, want %d", name, id, status, want)
			}
		}
		if status, _ := p.do("GET", "/api/v1/clusters/zzz/topics", nil); status != 404 {
			t.Errorf("%s: unknown cluster: %d", name, status)
		}
		wantAudit := 200
		if role == auth.RoleReader {
			wantAudit = 403
		}
		if status, _ := p.do("GET", "/api/v1/audit", nil); status != wantAudit {
			t.Errorf("%s: journal: %d, want %d", name, status, wantAudit)
		}
	}
	// Without authentication, everybody is an operator of every cluster.
	open := newRig(t)
	var list struct {
		Items []Summary `json:"items"`
	}
	if status := open.get("/api/v1/clusters", &list); status != 200 || len(list.Items) != 1 || list.Items[0].Role != auth.RoleOperator {
		t.Errorf("mode none: %d %+v", status, list)
	}
}

// Every route about a cluster hides it, whichever it is: the list is the one
// of the server, so that a route added later is checked too.
func TestEveryRouteOfAClusterHidesIt(t *testing.T) {
	r := newRolesRig(t)
	alice := r.must("alice", ldaptest.AlicePassword)
	_, unknown := alice.do("GET", "/api/v1/clusters/zzz/summary", nil)
	placeholder := regexp.MustCompile(`\{[a-z]+\}`)
	checked := 0
	for _, pattern := range r.server.Patterns() {
		method, path, _ := strings.Cut(pattern, " ")
		if !strings.HasPrefix(path, "/api/v1/clusters/{id}") {
			continue
		}
		path = placeholder.ReplaceAllStringFunc(strings.Replace(path, "{id}", "c", 1), func(string) string { return "x" })
		var body any
		if method != "GET" {
			body = map[string]string{}
		}
		if status, got := alice.do(method, path, body); status != 404 || got != unknown {
			t.Errorf("%s: %d %s", pattern, status, got)
		}
		checked++
	}
	// The routes about a cluster are many; a count far under means the loop looked at nothing.
	if checked < 30 {
		t.Errorf("%d routes checked", checked)
	}
}
