package clusters

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/api"
	"koncierge/internal/assistant"
	"koncierge/internal/auth"
	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/connect"
	connectfake "koncierge/internal/connect/fake"
	"koncierge/internal/export"
	"koncierge/internal/store"
)

const connectSim = "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    connect: [{name: main, sim: true}]\n"

// connectOn is a cluster whose Connect is the fake f, joined over HTTP.
func connectOn(t *testing.T, h http.Handler) *rig {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	r := rigWith(t, fmt.Sprintf("clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    connect: [{name: main, urls: ['%s']}]\n", srv.URL))
	r.run(2)
	return r
}

// The simulated Connect, in the process: no network, the connectors of the demonstration.
func connectSimRig(t *testing.T) *rig {
	t.Helper()
	r := rigWith(t, connectSim)
	r.run(2)
	return r
}

func (r *rig) connectList(query string) connectListOut {
	r.t.Helper()
	var out connectListOut
	if status := r.get("/api/v1/clusters/demo/connect"+query, &out); status != 200 {
		r.t.Fatalf("GET /connect%s: %d", query, status)
	}
	return out
}

func connectorNames(items []connectorItem) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, it.Name)
	}
	return out
}

func TestTheConnectorsOfASimulatedConnect(t *testing.T) {
	r := connectSimRig(t)
	r.c.ReadConnectNow(r.ctx)
	list := r.connectList("")
	if len(list.Clusters) != 1 || list.Clusters[0].Name != "main" || !list.Clusters[0].Reachable || list.Clusters[0].Version != "3.9.0" || list.Clusters[0].Connectors != 4 || list.Clusters[0].Failed != 1 || list.Clusters[0].At == 0 {
		t.Errorf("clusters: %+v", list.Clusters)
	}
	// What failed comes first, then the other healths, by name.
	if want := []string{"audit-sink", "clickstream-archive", "orders-source", "warehouse-sink"}; list.Total != 4 || !slices.Equal(connectorNames(list.Items), want) {
		t.Fatalf("connectors: %d %v", list.Total, connectorNames(list.Items))
	}
	if want := map[string]int{"ALL": 4, "FAILED": 1, "PAUSED": 1, "RUNNING": 2, "OTHER": 0}; fmt.Sprint(list.Counts) != fmt.Sprint(want) {
		t.Errorf("counts: %v", list.Counts)
	}
	by := map[string]connectorItem{}
	for _, it := range list.Items {
		by[it.Name] = it
	}
	if a := by["audit-sink"]; a.Connect != "main" || a.Type != "sink" || a.State != "RUNNING" || a.Health != "FAILED" || a.TaskStates["FAILED"] != 1 || a.TaskStates["RUNNING"] != 1 || !slices.Equal(a.Topics, []string{"audit-log"}) || a.Class != "io.confluent.connect.elasticsearch.ElasticsearchSinkConnector" {
		t.Errorf("audit-sink: %+v", a)
	}
	if o := by["orders-source"]; o.Type != "source" || o.Health != "RUNNING" || o.TaskStates["RUNNING"] != 2 || !slices.Equal(o.Topics, []string{"orders"}) || o.Group != "" {
		t.Errorf("orders-source: %+v", o)
	}
	// A paused connector is not a failed one.
	if p := by["clickstream-archive"]; p.State != "PAUSED" || p.Health != "PAUSED" || p.TaskStates["PAUSED"] != 1 {
		t.Errorf("clickstream-archive: %+v", p)
	}
	// The sink whose group the simulated cluster has links to it; the one whose group it has not, does not.
	if w := by["warehouse-sink"]; w.Group != "connect-warehouse-sink" || !slices.Equal(w.Topics, []string{"payments"}) || w.TopicsTotal != 1 {
		t.Errorf("warehouse-sink: %+v", w)
	}
	if by["clickstream-archive"].Group != "" || by["audit-sink"].Group != "" {
		t.Errorf("a group that is not there: %+v %+v", by["clickstream-archive"], by["audit-sink"])
	}
	var g struct{ Name string }
	if status := r.get("/api/v1/clusters/demo/groups/connect-warehouse-sink", &g); status != 200 {
		t.Errorf("the group of the sink: %d", status)
	}
	var sum struct {
		Items []Summary `json:"items"`
	}
	if r.get("/api/v1/clusters", &sum); !sum.Items[0].Connect {
		t.Errorf("summary: %+v", sum.Items[0])
	}
}

func TestTheConnectorsAreFilteredAndPaged(t *testing.T) {
	r := connectSimRig(t)
	r.c.ReadConnectNow(r.ctx)
	for query, want := range map[string][]string{
		"?q=AUDIT":                      {"audit-sink"},
		"?q=jdbc":                       {"orders-source", "warehouse-sink"}, // the class counts
		"?state=FAILED":                 {"audit-sink"},
		"?state=PAUSED":                 {"clickstream-archive"},
		"?state=RUNNING":                {"orders-source", "warehouse-sink"},
		"?state=FAILED,PAUSED":          {"audit-sink", "clickstream-archive"},
		"?state=OTHER":                  {},
		"?topic=orders":                 {"orders-source"},
		"?topic=payments":               {"warehouse-sink"},
		"?topic=nothing":                {},
		"?group=connect-warehouse-sink": {"warehouse-sink"},
		"?group=billing":                {},
		"?connect=main":                 {"audit-sink", "clickstream-archive", "orders-source", "warehouse-sink"},
		"?connect=other":                {},
		"?q=sink&state=RUNNING":         {"warehouse-sink"},
	} {
		if got := connectorNames(r.connectList(query).Items); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", query, got, want)
		}
	}
	// The counts do not follow the filter on the state, so that its blocks can say how many each holds.
	if l := r.connectList("?state=FAILED"); l.Total != 1 || l.Counts["ALL"] != 4 || l.Counts["RUNNING"] != 2 {
		t.Errorf("counts under a state: %d %v", l.Total, l.Counts)
	}
	if l := r.connectList("?q=sink"); l.Counts["ALL"] != 3 || l.Counts["FAILED"] != 1 {
		t.Errorf("counts under a text: %v", l.Counts)
	}
	first, second := r.connectList("?limit=3"), r.connectList("?limit=3&offset=3")
	if first.Total != 4 || len(first.Items) != 3 || second.Offset != 3 || len(second.Items) != 1 || second.Items[0].Name != "warehouse-sink" {
		t.Errorf("pages: %v %v", connectorNames(first.Items), connectorNames(second.Items))
	}
	if none := r.connectList("?q=zzz"); none.Total != 0 || none.Items == nil || len(none.Items) != 0 {
		t.Errorf("nothing: %+v", none)
	}
	if status := r.get("/api/v1/clusters/demo/connect?state=BROKEN", nil); status != 400 {
		t.Errorf("an unknown state: %d", status)
	}
}

func TestOneConnectorWithItsTasksItsConfigurationAndItsTopics(t *testing.T) {
	r := connectSimRig(t)
	r.c.ReadConnectNow(r.ctx)
	var d connectorOut
	if status := r.get("/api/v1/clusters/demo/connect/main/audit-sink", &d); status != 200 {
		t.Fatalf("audit-sink: %d", status)
	}
	if d.Name != "audit-sink" || d.Connect != "main" || d.Health != "FAILED" || d.State != "RUNNING" || len(d.Tasks) != 2 || d.At == 0 {
		t.Fatalf("audit-sink: %+v", d)
	}
	if t0, t1 := d.Tasks[0], d.Tasks[1]; t0.State != "RUNNING" || t0.Trace != "" || t1.State != "FAILED" || t1.ID != 1 || t1.Worker == "" || !strings.Contains(t1.Trace, "Schema 7 not found") || !strings.HasPrefix(t1.Trace, "org.apache.kafka.connect.errors.ConnectException") {
		t.Errorf("tasks: %+v", d.Tasks)
	}
	if d.Config["connector.class"] == "" || d.Config["topics"] != "audit-log" || !slices.Equal(d.AllTopics, []string{"audit-log"}) {
		t.Errorf("config %v, topics %v", d.Config, d.AllTopics)
	}
	// The group of a sink, when the cluster has it.
	var w connectorOut
	r.get("/api/v1/clusters/demo/connect/main/warehouse-sink", &w)
	if w.Group != "connect-warehouse-sink" || w.Type != "sink" || len(w.Tasks) != 2 {
		t.Errorf("warehouse-sink: %+v", w)
	}
	// The detail is read from Connect at the call, not from the last reading.
	if status := r.get("/api/v1/clusters/demo/connect/main/nobody", nil); status != 404 {
		t.Errorf("an unknown connector: %d", status)
	}
	if status := r.get("/api/v1/clusters/demo/connect/other/audit-sink", nil); status != 404 {
		t.Errorf("an unknown Connect cluster: %d", status)
	}
	// A name with a slash is one segment.
	if status := r.get("/api/v1/clusters/demo/connect/main/"+url.PathEscape("a/b"), nil); status != 404 {
		t.Errorf("a name with a slash: %d", status)
	}
}

func TestTheSecretsOfAConfigurationAreMaskedInTheDetail(t *testing.T) {
	r := connectSimRig(t)
	r.c.ReadConnectNow(r.ctx)
	var src, wh, arch connectorOut
	r.get("/api/v1/clusters/demo/connect/main/orders-source", &src)
	r.get("/api/v1/clusters/demo/connect/main/warehouse-sink", &wh)
	r.get("/api/v1/clusters/demo/connect/main/clickstream-archive", &arch)
	if src.Config["connection.password"] != "********" || src.Config["connection.user"] != "connect" || src.Config["connection.url"] != "jdbc:postgresql://db.shop.internal:5432/shop" {
		t.Errorf("orders-source: %v", src.Config)
	}
	// A reference to a secret is not one.
	if wh.Config["connection.password"] != "${file:/etc/connect/secrets/warehouse.properties:password}" {
		t.Errorf("warehouse-sink: %v", wh.Config)
	}
	if arch.Config["aws.secret.access.key"] != "********" || arch.Config["s3.bucket.name"] != "shop-clickstream" {
		t.Errorf("clickstream-archive: %v", arch.Config)
	}
}

func TestWithoutConnectTheRoutesSayNoConnect(t *testing.T) {
	r := newRig(t)
	r.run(2)
	for _, path := range []string{"/connect", "/connect/main/orders-sink"} {
		status, body := r.rawGet("/api/v1/clusters/demo" + path)
		if status != 404 || !strings.Contains(string(body), `"no_connect"`) {
			t.Errorf("GET %s: %d %s", path, status, body)
		}
	}
	if status, body := r.rawGet("/api/v1/clusters/nope/connect"); status != 404 || strings.Contains(string(body), "no_connect") {
		t.Errorf("unknown cluster: %d %s", status, body)
	}
	var sum struct {
		Items []Summary `json:"items"`
	}
	if r.get("/api/v1/clusters", &sum); sum.Items[0].Connect {
		t.Errorf("a cluster without Connect says it has one: %+v", sum.Items[0])
	}
}

// A cluster that the person has no role on is a cluster that does not exist, for Connect as for the rest.
func TestAClusterTheCallerCannotSeeHasNoConnect(t *testing.T) {
	r := connectSimRig(t)
	nobody := auth.User{Name: "bob", Clusters: map[string]auth.Role{"demo": auth.RoleNone}}
	for _, path := range []string{"/api/v1/clusters/demo/connect", "/api/v1/clusters/demo/connect/main/audit-sink"} {
		code, body, err := r.server.Call(r.ctx, nobody, "GET", path, nil)
		if err != nil || code != 404 || strings.Contains(string(body), "no_connect") {
			t.Errorf("GET %s: %d %s %v", path, code, body, err)
		}
	}
	reader := auth.User{Name: "rita", Clusters: map[string]auth.Role{"demo": auth.RoleReader}}
	if code, _, _ := r.server.Call(r.ctx, reader, "GET", "/api/v1/clusters/demo/connect", nil); code != 200 {
		t.Errorf("a reader: %d", code)
	}
}

// pathCounter wraps a handler and counts the requests by path.
type pathCounter struct {
	next http.Handler
	mu   sync.Mutex
	n    map[string]int
}

func newPathCounter(h http.Handler) *pathCounter { return &pathCounter{next: h, n: map[string]int{}} }

func (c *pathCounter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	key := r.URL.Path
	if strings.HasSuffix(key, "/topics") {
		key = "/topics"
	}
	c.n[key]++
	c.mu.Unlock()
	c.next.ServeHTTP(w, r)
}

func (c *pathCounter) count(path string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n[path]
}

// No route asks Connect for anything: the reading of the background asks for the state of all the connectors once
// by 30 s, and for the topics of each one now and then, not at each reading.
func TestConnectIsNotAskedAtEachCall(t *testing.T) {
	h := newPathCounter(connectfake.Demo())
	r := connectOn(t, h)
	for i := 0; i < 3; i++ {
		r.connectList("")
	}
	if n := h.count("/connectors"); n != 0 {
		t.Errorf("the list asked Connect %d times for 3 calls", n)
	}
	r.c.ReadConnectNow(r.ctx)
	for i := 0; i < 3; i++ {
		r.connectList("")
	}
	if n := h.count("/connectors"); n != 1 {
		t.Errorf("the list was asked %d times for 3 calls", n)
	}
	if n := h.count("/topics"); n != 4 {
		t.Errorf("topics asked %d times, once for each of the 4 connectors", n)
	}
	// A reading 31 seconds after reads the state again; the topics are not, for 5 minutes.
	r.clk.Advance(31 * time.Second)
	r.connectList("")
	r.c.ReadConnectNow(r.ctx)
	if n, topics := h.count("/connectors"), h.count("/topics"); n != 2 || topics != 4 {
		t.Errorf("after 31 s: list %d, topics %d", n, topics)
	}
	r.clk.Advance(5 * time.Minute)
	r.connectList("")
	r.c.ReadConnectNow(r.ctx)
	if n, topics := h.count("/connectors"), h.count("/topics"); n != 3 || topics != 8 {
		t.Errorf("after 5 min: list %d, topics %d", n, topics)
	}
	// The detail does not read Connect; with settle, which an operator sends after a gesture, each call reads it once.
	before := h.count("/connectors/audit-sink/status")
	r.get("/api/v1/clusters/demo/connect/main/audit-sink", nil)
	r.get("/api/v1/clusters/demo/connect/main/audit-sink", nil)
	if n := h.count("/connectors/audit-sink/status") - before; n != 0 {
		t.Errorf("the detail was read %d times for 2 calls", n)
	}
	r.get("/api/v1/clusters/demo/connect/main/audit-sink?settle=1", nil)
	r.get("/api/v1/clusters/demo/connect/main/audit-sink?settle=1", nil)
	if n := h.count("/connectors/audit-sink/status") - before; n != 2 {
		t.Errorf("the detail settled was read %d times for 2 calls", n)
	}
}

func issueByID(t *testing.T, r *rig, id string) (issueOut, bool) {
	t.Helper()
	for _, it := range r.issues(0) {
		if it.ID == id {
			return it, true
		}
	}
	return issueOut{}, false
}

// issueOut is an issue as the API gives it, with what the connectors add.
type issueOut struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Severity string `json:"severity"`
	Subject  string `json:"subject"`
	Detail   string `json:"detail"`
	Since    int64  `json:"since"`
	Total    int    `json:"total"`
	Counts   struct {
		FailedTasks int `json:"failed_tasks"`
	} `json:"counts"`
}

// issues reads the problems, now or at a date.
func (r *rig) issues(at int64) []issueOut {
	r.t.Helper()
	path := "/api/v1/clusters/demo/issues"
	if at != 0 {
		path += fmt.Sprintf("?at=%d", at)
	}
	var out struct {
		Items []issueOut `json:"items"`
	}
	if status := r.get(path, &out); status != 200 {
		r.t.Fatalf("GET %s: %d", path, status)
	}
	return out.Items
}

func TestAFailedConnectorIsAProblem(t *testing.T) {
	r := connectSimRig(t)
	r.c.ReadConnectNow(r.ctx)
	iss, ok := issueByID(t, r, "connector_failed:main/audit-sink")
	if !ok {
		t.Fatalf("no problem for the connector: %+v", r.issues(0))
	}
	if iss.Kind != "connector_failed" || iss.Severity != "warn" || iss.Subject != "main/audit-sink" || iss.Counts.FailedTasks != 1 || iss.Total != 1 || iss.Since == 0 {
		t.Errorf("issue: %+v", iss)
	}
	// The start of the trace: what failed and the cause.
	if want := "org.apache.kafka.connect.errors.ConnectException: Tolerance exceeded in error handler ← io.confluent.kafka.schemaregistry.client.rest.exceptions.RestClientException: Schema 7 not found; error code: 40403"; iss.Detail != want {
		t.Errorf("detail %q", iss.Detail)
	}
	// Only the connector that failed is one.
	for _, it := range r.issues(0) {
		if it.Kind == "connector_failed" && it.ID != "connector_failed:main/audit-sink" {
			t.Errorf("another problem: %+v", it)
		}
		if it.Kind == "connect_unreachable" {
			t.Errorf("Connect answers: %+v", it)
		}
	}
	// A problem of now: the issues of a past date do not hold it.
	for _, it := range r.issues(t0.Add(5 * time.Second).UnixMilli()) {
		if it.Kind == "connector_failed" {
			t.Errorf("a connector in the problems of the past: %+v", it)
		}
	}
}

// The problems come by their severity, and the connectors take their place among them.
func TestTheConnectorsTakeTheirPlaceAmongTheProblems(t *testing.T) {
	r := connectSimRig(t)
	r.c.ReadConnectNow(r.ctx)
	if err := r.sim.MachineDown("kafka-b"); err != nil {
		t.Fatal(err)
	}
	r.run(8)
	rank := map[string]int{"severe": 0, "warn": 1, "info": 2}
	items := r.issues(0)
	last := -1
	sawConnector := false
	for _, it := range items {
		if rank[it.Severity] < last {
			t.Errorf("%s (%s) after a less severe problem: %+v", it.ID, it.Severity, items)
		}
		last = rank[it.Severity]
		sawConnector = sawConnector || it.Kind == "connector_failed"
	}
	if !sawConnector || items[0].Severity != "severe" {
		t.Errorf("problems: %+v", items)
	}
}

func (r *rig) events(types ...string) []store.Event {
	r.t.Helper()
	var out struct {
		Items []store.Event `json:"items"`
	}
	path := "/api/v1/clusters/demo/events?limit=100"
	if len(types) > 0 {
		path += "&types=" + strings.Join(types, ",")
	}
	if status := r.get(path, &out); status != 200 {
		r.t.Fatalf("GET %s: %d", path, status)
	}
	return out.Items
}

func TestAConnectorThatFailsAndRecoversIsInTheJournal(t *testing.T) {
	f := connectfake.Demo()
	f.Heal("audit-sink")
	r := connectOn(t, f)
	read := func() {
		r.clk.Advance(31 * time.Second)
		r.run(2) // the captures go on: they date the events
		r.c.readConnects(r.ctx, true)
	}
	r.c.readConnects(r.ctx, true) // the first reading has nothing to compare with
	read()
	if evs := r.events("connector.failed", "connector.recovered"); len(evs) != 0 {
		t.Fatalf("events of a cluster where nothing changed: %+v", evs)
	}

	f.FailTask("audit-sink", 1, connectfake.FailedTrace)
	read()
	evs := r.events("connector.failed", "connector.recovered")
	if len(evs) != 1 {
		t.Fatalf("after the failure: %+v", evs)
	}
	e := evs[0]
	var d map[string]any
	json.Unmarshal(e.Details, &d)
	if e.Type != "connector.failed" || e.Severity != "warn" || e.Subject != "main/audit-sink" || d["connect"] != "main" || d["connector"] != "audit-sink" || d["failed_tasks"] != 1.0 || d["state"] != "RUNNING" ||
		!strings.HasPrefix(fmt.Sprint(d["trace"]), "org.apache.kafka.connect.errors.ConnectException: Tolerance exceeded") || e.TsLo == 0 || e.TsLo >= e.TsHi {
		t.Errorf("failed: %+v %v", e, d)
	}

	// Still failed: nothing more is said.
	read()
	if evs := r.events("connector.failed", "connector.recovered"); len(evs) != 1 {
		t.Fatalf("a failure that goes on: %+v", evs)
	}

	f.Heal("audit-sink")
	read()
	evs = r.events("connector.failed", "connector.recovered")
	if len(evs) != 2 || evs[0].Type != "connector.recovered" || evs[0].Severity != "info" || evs[0].Subject != "main/audit-sink" || evs[1].Type != "connector.failed" {
		t.Fatalf("after the recovery: %+v", evs)
	}

	// The connector itself failing is a failure too, and a new connector that fails is one.
	f.FailConnector("orders-source", "boom")
	f.Add(connectfake.Spec{Name: "late", Type: "sink", Config: map[string]string{"connector.class": "x.Y"}})
	f.FailTask("late", 0, "late boom")
	read()
	evs = r.events("connector.failed")
	subjects := []string{}
	for _, e := range evs {
		subjects = append(subjects, e.Subject)
	}
	slices.Sort(subjects)
	if !slices.Equal(subjects, []string{"main/audit-sink", "main/late", "main/orders-source"}) {
		t.Errorf("failures: %v", subjects)
	}
	// A connector that is running and appears is no event.
	f.Add(connectfake.Spec{Name: "fine", Type: "source", Config: map[string]string{"connector.class": "x.Z"}})
	read()
	if n := len(r.events("connector.failed", "connector.recovered")); n != 4 {
		t.Errorf("%d events, a healthy connector must add none", n)
	}
	// The journal screen groups by capture and type: it takes the new types as it takes the others.
	var groups struct {
		Items []store.EventGroup `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/events/groups?types=connector.failed", &groups); status != 200 || len(groups.Items) == 0 {
		t.Errorf("groups: %d %+v", status, groups)
	}
}

// The export reads the journal as it reads the other events: the new types go to the
// observability stack with their words and their fields.
func TestTheEventsOfConnectorsGoToTheExport(t *testing.T) {
	f := connectfake.Demo()
	f.Heal("audit-sink")
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	r, reg := exportRig(t, fmt.Sprintf("clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    connect: [{name: main, urls: ['%s']}]\n", srv.URL))
	r.run(2)
	r.c.readConnects(r.ctx, true)
	f.FailTask("audit-sink", 0, connectfake.FailedTrace)
	r.clk.Advance(31 * time.Second)
	r.run(2)
	r.c.readConnects(r.ctx, true)
	events, _ := readAll(t, reg.EventFeed(r.server.Store()), streamHistory+"demo", export.Cursor{}, 1000)
	found := false
	for _, e := range events {
		if e.Type != "connector.failed" {
			continue
		}
		found = true
		if e.Cluster != "demo" || e.Subject != "main/audit-sink" || e.Severity != "warn" || !strings.HasPrefix(e.Message, "connector.failed main/audit-sink: org.apache.kafka.connect.errors.ConnectException") ||
			e.Fields["connector"] != "audit-sink" || e.Fields["connect"] != "main" || e.Fields["failed_tasks"] != "1" || !strings.Contains(e.Fields["trace"], "Schema 7 not found") {
			t.Errorf("event: %+v", e)
		}
	}
	if !found {
		t.Errorf("the failure is not in the stream of the export: %d events", len(events))
	}
}

func TestAConnectThatDoesNotAnswerIsAProblemAndKeepsWhatItKnew(t *testing.T) {
	srv := httptest.NewServer(connectfake.Demo())
	r := rigWith(t, fmt.Sprintf("clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    connect: [{name: main, urls: ['%s']}]\n", srv.URL))
	t.Cleanup(srv.Close)
	r.run(2)
	r.c.ReadConnectNow(r.ctx)
	if l := r.connectList(""); l.Total != 4 || !l.Clusters[0].Reachable {
		t.Fatalf("while it answers: %+v", l)
	}
	srv.Close()
	r.clk.Advance(31 * time.Second)
	r.c.ReadConnectNow(r.ctx)
	l := r.connectList("")
	c := l.Clusters[0]
	if c.Reachable || !strings.Contains(c.Err, "no address answers") || c.Version != "3.9.0" || c.Connectors != 4 || l.Total != 4 {
		t.Errorf("once it is silent: %+v total %d", c, l.Total)
	}
	un, ok := issueByID(t, r, "connect_unreachable:main")
	if !ok || un.Severity != "info" || un.Subject != "main" || !strings.Contains(un.Detail, "no address answers") || un.Since == 0 {
		t.Errorf("unreachable: %+v %v", un, ok)
	}
	// What it was known to be is still said: a failed connector does not heal because nobody answers.
	if _, ok := issueByID(t, r, "connector_failed:main/audit-sink"); !ok {
		t.Error("the failed connector left the problems when Connect went silent")
	}
}

func TestAConnectThatNeverAnsweredIs502(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    connect: [{name: main, urls: ['http://127.0.0.1:1']}]\n")
	r.run(2)
	// Never read: the first reading is under way, the page says so and does not fail.
	status, body := r.rawGet("/api/v1/clusters/demo/connect")
	if status != 200 || !strings.Contains(string(body), `"reading":true`) {
		t.Errorf("list before the first reading: %d %s", status, body)
	}
	r.c.ReadConnectNow(r.ctx)
	// Read without success: 200, the Connect cluster unreachable with its reason, and no connector.
	l := r.connectList("")
	if c := l.Clusters[0]; l.Reading || c.Reading || c.Reachable || c.Reason != "unreachable" || !strings.Contains(c.Err, "no address answers") || l.Total != 0 || len(l.Items) != 0 {
		t.Errorf("list after a reading that failed: %+v", l)
	}
	status, body = r.rawGet("/api/v1/clusters/demo/connect/main/anything")
	if status != 502 || !strings.Contains(string(body), `"connect_unreachable"`) {
		t.Errorf("detail: %d %s", status, body)
	}
	if un, ok := issueByID(t, r, "connect_unreachable:main"); !ok || un.Severity != "info" {
		t.Errorf("unreachable: %+v %v", un, ok)
	}
}

// A Connect that answers with an error is not one that is silent.
func TestAConnectThatAnswersWithAnError(t *testing.T) {
	r := connectOn(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/" {
			w.Write([]byte(`{"version":"3.9.0"}`))
			return
		}
		w.WriteHeader(http.StatusConflict)
		w.Write([]byte(`{"error_code":409,"message":"Cannot complete request because of a conflicting operation (e.g. worker rebalance)"}`))
	}))
	r.c.ReadConnectNow(r.ctx)
	status, body := r.rawGet("/api/v1/clusters/demo/connect")
	if status != 200 || !strings.Contains(string(body), `"reason":"rebalancing"`) || !strings.Contains(string(body), "worker rebalance") {
		t.Errorf("list: %d %s", status, body)
	}
	status, body = r.rawGet("/api/v1/clusters/demo/connect/main/x")
	if status != 502 || !strings.Contains(string(body), `"connect_error"`) {
		t.Errorf("detail: %d %s", status, body)
	}
}

// A Connect that cannot be built (a CA that is not there) does not stop the cluster: it says why.
func TestAConnectThatCannotBeBuiltDoesNotStopTheCluster(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    connect: [{name: main, urls: ['https://connect:8083'], tls: {ca_file: /nope/ca.pem}}]\n")
	r.run(2)
	if status := r.get("/api/v1/clusters/demo/topics", nil); status != 200 {
		t.Errorf("topics: %d", status)
	}
	r.c.ReadConnectNow(r.ctx)
	status, body := r.rawGet("/api/v1/clusters/demo/connect")
	if status != 200 || !strings.Contains(string(body), `"reason":"not_started"`) || !strings.Contains(string(body), "ca_file") {
		t.Errorf("list: %d %s", status, body)
	}
	status, body = r.rawGet("/api/v1/clusters/demo/connect/main/x")
	if status != 502 || !strings.Contains(string(body), "not started") {
		t.Errorf("detail: %d %s", status, body)
	}
	if un, ok := issueByID(t, r, "connect_unreachable:main"); !ok || !strings.Contains(un.Detail, "ca_file") {
		t.Errorf("unreachable: %+v %v", un, ok)
	}
}

// --- the alerts ------------------------------------------------------------------

// connectAlertRig plays a connector that fails through an engine that has the
// assistant plugged in, with a webhook as its channel.
func connectAlertRig(t *testing.T, f *connectfake.Connect) (*rig, *alerts.Engine, *webhook) {
	t.Helper()
	r := connectOn(t, f)
	r.c.readConnects(r.ctx, true)
	hook := &webhook{}
	cfg := config.Alerts{MinDuration: time.Minute, Exclude: []string{"no_reader"}, Webhook: config.AlertWebhook{URL: hook.serve(t).URL}}
	eng := alerts.New(cfg, r.server.Store(), r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	eng.SetDiagnoser(assistant.New(r.server).AlertDiagnoser(r.clk.Now))
	return r, eng, hook
}

// confirm observes the problems now, and again after the minimal duration.
func confirmAlerts(t *testing.T, r *rig, eng *alerts.Engine) {
	t.Helper()
	for i := 0; i < 2; i++ {
		issues, known, err := r.c.liveIssues(r.ctx)
		if err != nil || !known {
			t.Fatalf("issues: %v %v", known, err)
		}
		if err := eng.Observe(r.ctx, "demo", issues, known); err != nil {
			t.Fatal(err)
		}
		r.clk.Advance(2 * time.Minute)
	}
	eng.Deliver(r.ctx)
}

const failedConnector = "connector_failed:main/audit-sink"

func TestAFailedConnectorIsAnAlertWithItsTrace(t *testing.T) {
	f := connectfake.Demo()
	r, eng, hook := connectAlertRig(t, f)
	confirmAlerts(t, r, eng)

	start := hook.phase(failedConnector, "start")
	if start == nil {
		t.Fatalf("the webhook did not hear of it: %+v", hook.body)
	}
	if start["kind"] != "connector_failed" || start["severity"] != "warn" || start["subject"] != "main/audit-sink" || start["cluster"] != "demo" {
		t.Errorf("notification: %+v", start)
	}
	diagnosis, _ := start["diagnosis"].(map[string]any)
	if diagnosis == nil || diagnosis["summary"] != "Connector main/audit-sink failed; tasks failed: 1." {
		t.Fatalf("diagnosis: %+v", start["diagnosis"])
	}
	facts := map[string]string{}
	for _, f := range diagnosis["facts"].([]any) {
		m := f.(map[string]any)
		facts[m["label"].(string)] = m["value"].(string)
	}
	if facts["Connector"] != "main/audit-sink" || facts["Failed tasks"] != "1" || !strings.HasPrefix(facts["Trace"], "org.apache.kafka.connect.errors.ConnectException: Tolerance exceeded") || !strings.Contains(facts["Trace"], "Schema 7 not found") {
		t.Errorf("facts: %v", facts)
	}
	if text := start["text"].(string); !strings.Contains(text, "[warn] demo: connector_failed main/audit-sink") || !strings.Contains(text, "\n- Trace: org.apache.kafka.connect") {
		t.Errorf("text: %s", text)
	}
	a := alertNamed(t, r, failedConnector)
	if a.Kind != "connector_failed" || a.Subject != "main/audit-sink" || a.Diagnosis == nil || a.Diagnosis.Unavailable {
		t.Errorf("alert: %+v", a)
	}

	// Healed, the alert ends and the webhook is told.
	f.Heal("audit-sink")
	r.c.readConnects(r.ctx, true)
	confirmAlerts(t, r, eng)
	if hook.phase(failedConnector, "end") == nil {
		t.Errorf("the end was not told: %+v", hook.body)
	}
}

// With the assistant answering in French, the diagnosis is in French.
func TestAFailedConnectorIsDiagnosedInFrench(t *testing.T) {
	f := connectfake.Demo()
	r := connectOn(t, f)
	r.c.readConnects(r.ctx, true)
	issues, _, err := r.c.liveIssues(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range issues {
		if it.ID != failedConnector {
			continue
		}
		d, err := assistant.New(r.server).AlertDiagnoser(r.clk.Now).In("fr").Diagnose(r.ctx, "demo", it)
		if err != nil {
			t.Fatal(err)
		}
		labels := []string{}
		for _, f := range d.Facts {
			labels = append(labels, f.Label)
		}
		if d.Summary != "Le connecteur main/audit-sink est en échec ; tâches en échec : 1." || !slices.Equal(labels, []string{"Connecteur", "Tâches en échec", "Trace"}) {
			t.Errorf("diagnosis: %q %v", d.Summary, labels)
		}
		return
	}
	t.Fatal("the problem is not in the live issues")
}

func TestAConnectThatDoesNotAnswerIsAnAlertToo(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    connect: [{name: main, urls: ['http://127.0.0.1:1']}]\n")
	r.run(8)
	r.c.readConnects(r.ctx, true)
	hook := &webhook{}
	eng := alerts.New(config.Alerts{MinDuration: time.Minute, Exclude: []string{"no_reader"}, Webhook: config.AlertWebhook{URL: hook.serve(t).URL}}, r.server.Store(), r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	eng.SetDiagnoser(assistant.New(r.server).AlertDiagnoser(r.clk.Now))
	confirmAlerts(t, r, eng)
	n := hook.phase("connect_unreachable:main", "start")
	if n == nil || n["severity"] != "info" || n["subject"] != "main" {
		t.Fatalf("notification: %+v", hook.body)
	}
	d, _ := n["diagnosis"].(map[string]any)
	if d == nil || !strings.HasPrefix(d["summary"].(string), "Kafka Connect main does not answer") {
		t.Errorf("diagnosis: %+v", n["diagnosis"])
	}
}

// --- nothing leaks ---------------------------------------------------------------

// filesWith lists the files under dirs that hold the text.
func filesWith(t *testing.T, text string, dirs ...string) []string {
	t.Helper()
	var found []string
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := os.ReadFile(path)
			if err == nil && bytes.Contains(b, []byte(text)) {
				found = append(found, path)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return found
}

// The password of a connector is in no answer of the API, in no file of the
// history or of the store (the journal, the alerts, the audit trail), in no log,
// and in nothing a channel receives - even when the failure repeats it in its trace.
func TestNoSecretOfAConnectorIsAnywhere(t *testing.T) {
	const secret = connectfake.Secret
	f := connectfake.Demo()

	ctx := context.Background()
	clk := clock.NewManual(t0)
	logs := &syncBuffer{}
	log := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	cfg, err := config.Parse([]byte(fmt.Sprintf("clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    connect: [{name: main, urls: ['%s']}]\n", srv.URL)))
	if err != nil {
		t.Fatal(err)
	}
	reg := New(cfg.Clusters)
	histDir, storeDir := t.TempDir(), t.TempDir()
	if err := reg.Open(ctx, histDir, clk, log); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, storeDir, clk)
	if err != nil {
		t.Fatal(err)
	}
	s := api.New(api.Options{Log: log, Clock: clk, Store: st})
	Register(s, reg)
	http1 := httptest.NewServer(s)
	t.Cleanup(http1.Close)
	c, _ := reg.Get("demo")
	r := &rig{t: t, ctx: ctx, clk: clk, c: c, http: http1, server: s}
	hook := &webhook{}
	eng := alerts.New(config.Alerts{MinDuration: time.Minute, Exclude: []string{"no_reader"}, Webhook: config.AlertWebhook{URL: hook.serve(t).URL}}, st, clk, log)
	eng.SetDiagnoser(assistant.New(s).AlertDiagnoser(clk.Now))

	r.run(4)
	r.c.readConnects(ctx, true) // the first reading: orders-source runs
	// It fails, and its failures repeat the password, in the trace of a task and in the one of the connector.
	f.FailTask("orders-source", 0, "org.postgresql.util.PSQLException: FATAL: password authentication failed for user \"connect\" (password="+secret+")\nCaused by: java.io.IOException: jdbc:postgresql://connect:"+secret+"@db.shop.internal:5432/shop")
	f.FailConnector("orders-source", "could not start with "+secret)
	clk.Advance(31 * time.Second)
	r.run(2)
	r.c.readConnects(ctx, true) // the second: an event with its trace, a problem
	confirmAlerts(t, r, eng)    // and an alert, with its diagnosis

	// Everything the API says about the connectors and what they cause.
	paths := []string{
		"/api/v1/clusters", "/api/v1/clusters/demo/connect", "/api/v1/clusters/demo/connect?q=orders", "/api/v1/clusters/demo/issues",
		"/api/v1/clusters/demo/events?limit=500", "/api/v1/clusters/demo/events/groups", "/api/v1/alerts", "/api/v1/audit?limit=500",
	}
	for _, name := range []string{"orders-source", "warehouse-sink", "clickstream-archive", "audit-sink"} {
		paths = append(paths, "/api/v1/clusters/demo/connect/main/"+name)
	}
	secrets := []string{secret, "AKIA-demo-secret-access-key"}
	bodies := ""
	for _, path := range paths {
		status, body := r.rawGet(path)
		if status != 200 {
			t.Errorf("GET %s: %d %s", path, status, body)
		}
		bodies += string(body)
		for _, sec := range secrets {
			if strings.Contains(string(body), sec) {
				t.Errorf("GET %s tells %q: %.400s", path, sec, body)
			}
		}
	}
	// The search is not empty: the failure, its event, its alert and its masked password are there.
	for _, want := range []string{"connector.failed", failedConnector[:len("connector_failed:main/")] + "orders-source", "password=********", "\"connection.password\":\"********\""} {
		if !strings.Contains(bodies, want) {
			t.Errorf("the answers do not hold %q: the search proves nothing", want)
		}
	}
	// What a channel received.
	hook.mu.Lock()
	sent, _ := json.Marshal(hook.body)
	hook.mu.Unlock()
	if len(sent) < 10 {
		t.Error("nothing was sent to the webhook")
	}
	for _, sec := range secrets {
		if strings.Contains(string(sent), sec) {
			t.Errorf("the webhook received %q: %s", sec, sent)
		}
		if strings.Contains(logs.String(), sec) {
			t.Errorf("the log tells %q", sec)
		}
	}
	// The files: the history of the cluster and the store (alerts, audit trail), WAL included.
	reg.Close()
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	for _, sec := range secrets {
		if files := filesWith(t, sec, histDir, storeDir); len(files) > 0 {
			t.Errorf("%q is in %v", sec, files)
		}
	}
	// And the files do hold the events: the search read something.
	if files := filesWith(t, "connector.failed", histDir); len(files) == 0 {
		t.Error("the history files do not hold the event: the search proves nothing")
	}
	if files := filesWith(t, "connector_failed", storeDir); len(files) == 0 {
		t.Error("the store files do not hold the alert: the search proves nothing")
	}
}

// alertNamed reads an alert of the cluster from the API.
func alertNamed(t *testing.T, r *rig, id string) store.Alert {
	t.Helper()
	var out alertsOut
	if status := r.get("/api/v1/alerts?cluster=demo", &out); status != 200 {
		t.Fatalf("alerts: %d", status)
	}
	for _, a := range out.Items {
		if a.ID == id {
			return a
		}
	}
	t.Fatalf("no alert %q among %+v", id, out.Items)
	return store.Alert{}
}

// The topics of a connector are those its settings name and those Connect says it
// works on: sorted, each once, whatever the spaces of the list.
func TestTheTopicsOfAConnectorJoinItsSettingsAndWhatConnectSays(t *testing.T) {
	sink := connect.Connector{Name: "s", Type: connect.Sink, Config: map[string]string{"topics": " orders , payments,,orders"}}
	if got := topicsOfConnector(sink, []string{"audit-log", "orders"}); !slices.Equal(got, []string{"audit-log", "orders", "payments"}) {
		t.Errorf("join: %v", got)
	}
	if got := topicsOfConnector(connect.Connector{Name: "src", Type: connect.Source}, nil); len(got) != 0 {
		t.Errorf("a source that names none: %v", got)
	}
	if g := groupOf(sink); g != "connect-s" {
		t.Errorf("default group %q", g)
	}
	sink.Config["consumer.override.group.id"] = "billing"
	if g := groupOf(sink); g != "billing" {
		t.Errorf("group set by the connector %q", g)
	}
	if g := groupOf(connect.Connector{Name: "src", Type: connect.Source}); g != "" {
		t.Errorf("a source has no group: %q", g)
	}
}

// A change of configuration of a connector goes to the export with the names of its keys, never their values, and
// a failure never takes its whole trace there.
func TestTheEventsOfAConnectorHistoryGoToTheExportWithoutValues(t *testing.T) {
	r, reg := exportRig(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	r.run(2)
	ctx := r.ctx
	hist := r.c.History()
	if _, err := hist.RecordEvent(ctx, store.EvConnectorConfigChange, store.SevInfo, "main/a", 0, map[string]any{
		"connect": "main", "connector": "a", "by": "outside",
		"changed": []map[string]any{{"key": "tasks.max", "before": "1", "after": "7000"}, {"key": "db.password", "masked": true}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := hist.RecordEvent(ctx, store.EvConnectorFailed, store.SevWarn, "main/a", 0, map[string]any{
		"connect": "main", "connector": "a", "trace": "Boom", "trace_full": "Boom\n\tat the whole stack",
	}); err != nil {
		t.Fatal(err)
	}
	events, _ := readAll(t, reg.EventFeed(r.server.Store()), streamHistory+"demo", export.Cursor{}, 1000)
	seen := 0
	for _, e := range events {
		if !strings.HasPrefix(e.Type, "connector.") {
			continue
		}
		seen++
		all := e.Message
		for k, v := range e.Fields {
			all += " " + k + "=" + v
		}
		for _, leak := range []string{"7000", "whole stack", "trace_full"} {
			if strings.Contains(all, leak) {
				t.Errorf("%s leaks %q: %s", e.Type, leak, all)
			}
		}
		if e.Type == store.EvConnectorConfigChange && !strings.Contains(e.Message, "tasks.max, db.password") {
			t.Errorf("the keys are not named: %q", e.Message)
		}
	}
	if seen != 2 {
		t.Errorf("%d events of the connector in the export", seen)
	}
}

// The flow of a connector comes from the series of the collection: the rate of its topic, and for a sink what its group reads
// and its lag; a topic without series says so.
func TestConnectorFlows(t *testing.T) {
	r := connectSimRig(t)
	r.c.ReadConnectNow(r.ctx)
	var w connectorOut
	r.get("/api/v1/clusters/demo/connect/main/warehouse-sink", &w)
	if len(w.AllTopics) == 0 || w.Flows == nil || len(w.Flows) != len(w.AllTopics) {
		t.Fatalf("topics %v, flows %+v", w.AllTopics, w.Flows)
	}
	topic, group := w.AllTopics[0], "connect-warehouse-sink"
	// The rig's own readings stop at its slot: the clock goes beyond, and the window of the flow holds the seeded points only.
	r.goTo(r.clk.Now().Add(2 * time.Hour))
	to := r.clk.Now().Truncate(5 * time.Minute)
	from := to.Add(-10 * time.Minute)
	at := func(base, step int64) func(time.Time) (int64, bool) {
		return func(x time.Time) (int64, bool) { return base + step*int64(x.Sub(from)/(5*time.Minute)), true }
	}
	r.seedRaw("topic_end", topic, from, to, at(1000, 3000))
	r.seedRaw("group_commit", group+"|"+topic, from, to, at(500, 1500))
	r.seedRaw("group_lag", group+"|"+topic, from, to, at(77, 0))
	var got connectorOut
	r.get("/api/v1/clusters/demo/connect/main/warehouse-sink", &got)
	f := got.Flows[0]
	if f.Topic != topic || !f.Read || f.Rate == nil || *f.Rate != 10 || f.Sink == nil || !f.Sink.Read || f.Sink.ReadRate == nil || *f.Sink.ReadRate != 5 || f.Sink.Lag == nil || *f.Sink.Lag != 77 {
		t.Errorf("sink flow: %+v %+v", f, f.Sink)
	}
	// A source has no group; a topic that the collection has no series for is not a rate of zero.
	var src connectorOut
	r.get("/api/v1/clusters/demo/connect/main/orders-source", &src)
	if len(src.Flows) != len(src.AllTopics) {
		t.Fatalf("source: %+v", src.Flows)
	}
	for _, f := range src.Flows {
		if f.Sink != nil || (!f.Read && (f.Rate != nil || f.At != 0)) {
			t.Errorf("source flow: %+v", f)
		}
	}
}
