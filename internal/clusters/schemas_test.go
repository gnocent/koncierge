package clusters

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"koncierge/internal/auth"
	connectfake "koncierge/internal/connect/fake"
	"koncierge/internal/registry/fake"
	"koncierge/internal/store"
)

const schemasSim = "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    schema_registry: {sim: true}\n"

// schemasRig serves a simulated cluster whose registry is the demonstration
// one, in the process.
func schemasRig(t *testing.T) *rig {
	t.Helper()
	r := rigWith(t, schemasSim)
	r.run(2)
	return r
}

func subjectNames(items []schemaItem) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Subject)
	}
	return out
}

func TestTheSubjectsOfTheRegistry(t *testing.T) {
	r := schemasRig(t)
	var list schemasOut
	if status := r.get("/api/v1/clusters/demo/schemas", &list); status != 200 {
		t.Fatalf("schemas: %d", status)
	}
	want := []string{"audit-log-value", "clickstream-value", "common-money", "hot-events-value", "orders-key", "orders-value", "payments-key", "payments-value"}
	if list.Total != 8 || !slices.Equal(subjectNames(list.Items), want) {
		t.Fatalf("subjects: %d %v", list.Total, subjectNames(list.Items))
	}
	if list.GlobalLevel != "BACKWARD" || list.Mode != "READWRITE" {
		t.Errorf("global level %q, mode %q", list.GlobalLevel, list.Mode)
	}
	by := map[string]schemaItem{}
	for _, it := range list.Items {
		by[it.Subject] = it
	}
	for subject, w := range map[string]schemaItem{
		"orders-value":      {Type: "AVRO", Version: 2, Level: "BACKWARD"},
		"orders-key":        {Type: "AVRO", Version: 1, Level: "BACKWARD"},
		"payments-value":    {Type: "PROTOBUF", Version: 1, Level: "BACKWARD"},
		"clickstream-value": {Type: "JSON", Version: 1, Level: "BACKWARD"},
		"audit-log-value":   {Type: "AVRO", Version: 1, Level: "FULL"}, // its own level
	} {
		got := by[subject]
		if got.Type != w.Type || got.Version != w.Version || got.Level != w.Level || got.ID == 0 || got.Err != "" {
			t.Errorf("%s: %+v, want %+v", subject, got, w)
		}
	}
	if by["orders-value"].ID == by["orders-key"].ID {
		t.Error("two schemas with the same identifier")
	}
}

func TestTheSubjectsAreFilteredAndPaged(t *testing.T) {
	r := schemasRig(t)
	var list schemasOut
	if status := r.get("/api/v1/clusters/demo/schemas?q=ORDERS", &list); status != 200 || list.Total != 2 || !slices.Equal(subjectNames(list.Items), []string{"orders-key", "orders-value"}) {
		t.Errorf("filter: %d %d %v", status, list.Total, subjectNames(list.Items))
	}
	// The total is the one of the filter, the pages walk through it.
	var first, second schemasOut
	r.get("/api/v1/clusters/demo/schemas?limit=3", &first)
	r.get("/api/v1/clusters/demo/schemas?limit=3&offset=3", &second)
	if first.Total != 8 || len(first.Items) != 3 || second.Offset != 3 || len(second.Items) != 3 || first.Items[2].Subject == second.Items[0].Subject {
		t.Errorf("pages: %+v %+v", subjectNames(first.Items), subjectNames(second.Items))
	}
	var none schemasOut
	if status := r.get("/api/v1/clusters/demo/schemas?q=nothing-like-that", &none); status != 200 || none.Total != 0 || none.Items == nil || len(none.Items) != 0 {
		t.Errorf("nothing: %d %+v", status, none)
	}
	// A page is bounded: each subject costs the registry calls.
	if status := r.get("/api/v1/clusters/demo/schemas?limit=1001", nil); status != 400 {
		t.Errorf("a page of 501: %d", status)
	}
	if status := r.get("/api/v1/clusters/demo/schemas?limit=1000", nil); status != 200 {
		t.Errorf("a page of 500: %d", status)
	}
}

func TestASubjectWithItsVersionsReferencesAndLevels(t *testing.T) {
	r := schemasRig(t)
	var orders subjectOut
	if status := r.get("/api/v1/clusters/demo/schemas/orders-value", &orders); status != 200 {
		t.Fatalf("orders-value: %d", status)
	}
	if orders.Type != "AVRO" || !slices.Equal(orders.Versions, []int{1, 2}) || orders.Version != 2 || orders.ID == 0 || len(orders.References) != 0 {
		t.Errorf("orders-value: %+v", orders)
	}
	// It follows the global level: nothing of its own.
	if orders.Level != (levelOut{Global: "BACKWARD", Effective: "BACKWARD"}) {
		t.Errorf("level of orders-value: %+v", orders.Level)
	}
	var audit subjectOut
	r.get("/api/v1/clusters/demo/schemas/audit-log-value", &audit)
	if audit.Level != (levelOut{Subject: "FULL", Global: "BACKWARD", Effective: "FULL"}) {
		t.Errorf("level of audit-log-value: %+v", audit.Level)
	}
	var pay subjectOut
	r.get("/api/v1/clusters/demo/schemas/payments-value", &pay)
	if pay.Type != "PROTOBUF" || len(pay.References) != 1 || pay.References[0].Subject != "common-money" || pay.References[0].Version != 1 || pay.References[0].Name != "common/money.proto" {
		t.Errorf("payments-value: %+v", pay)
	}
	if status := r.get("/api/v1/clusters/demo/schemas/nobody", nil); status != 404 {
		t.Errorf("unknown subject: %d", status)
	}
}

func TestAVersionWithItsSchemaRawAndLaidOut(t *testing.T) {
	r := schemasRig(t)
	var v1, v2, latest versionOut
	r.get("/api/v1/clusters/demo/schemas/orders-value/versions/1", &v1)
	r.get("/api/v1/clusters/demo/schemas/orders-value/versions/2", &v2)
	r.get("/api/v1/clusters/demo/schemas/orders-value/versions/latest", &latest)
	if v1.Version != 1 || v2.Version != 2 || latest.Version != 2 || latest.ID != v2.ID || latest.Schema != v2.Schema || v1.ID == v2.ID || v1.Subject != "orders-value" || v1.Type != "AVRO" {
		t.Fatalf("versions: %+v %+v %+v", v1, v2, latest)
	}
	// The raw schema is the registry's, on one line; the laid-out one is indented, line by line.
	if strings.Contains(v2.Schema, "\n") || !strings.Contains(v2.Formatted, "\n    {\n      \"name\": \"channel\",") || strings.Contains(v1.Formatted, "channel") {
		t.Errorf("schema %q\nformatted %s", v2.Schema, v2.Formatted)
	}
	if len(strings.Split(v2.Formatted, "\n")) <= len(strings.Split(v1.Formatted, "\n")) {
		t.Error("the second version is not longer than the first")
	}
	// A Protobuf definition is shown as it was written, with its references.
	var pay versionOut
	r.get("/api/v1/clusters/demo/schemas/payments-value/versions/1", &pay)
	if pay.Type != "PROTOBUF" || pay.Formatted != pay.Schema || !strings.Contains(pay.Schema, "import \"common/money.proto\"") || len(pay.References) != 1 {
		t.Errorf("protobuf: %+v", pay)
	}
	// The messages a message.produce can choose among; none for the other types.
	if !slices.Equal(pay.Messages, []string{"shop.payments.Payment"}) || len(v1.Messages) != 0 {
		t.Errorf("messages: %v of the Protobuf, %v of the Avro", pay.Messages, v1.Messages)
	}
	for path, want := range map[string]int{
		"orders-value/versions/9":    404,
		"nobody/versions/1":          404,
		"orders-value/versions/zero": 400,
		"orders-value/versions/0":    400,
		"orders-value/versions/-1":   400,
	} {
		if status := r.get("/api/v1/clusters/demo/schemas/"+path, nil); status != want {
			t.Errorf("%s: %d, want %d", path, status, want)
		}
	}
}

func TestTheSubjectsOfATopic(t *testing.T) {
	r := schemasRig(t)
	type body struct {
		Items []topicSchemaOut `json:"items"`
	}
	roles := func(topic string) []string {
		var b body
		if status := r.get("/api/v1/clusters/demo/topics/"+topic+"/schemas", &b); status != 200 || b.Items == nil {
			t.Fatalf("%s: %d %+v", topic, status, b)
		}
		var out []string
		for _, it := range b.Items {
			out = append(out, fmt.Sprintf("%s=%s:%s v%d", it.Role, it.Subject, it.Type, it.Version))
		}
		return out
	}
	if got := roles("orders"); !slices.Equal(got, []string{"key=orders-key:AVRO v1", "value=orders-value:AVRO v2"}) {
		t.Errorf("orders: %v", got)
	}
	if got := roles("payments"); !slices.Equal(got, []string{"key=payments-key:AVRO v1", "value=payments-value:PROTOBUF v1"}) {
		t.Errorf("payments: %v", got)
	}
	// Only the subjects that exist; none is not an error.
	if got := roles("audit-log"); !slices.Equal(got, []string{"value=audit-log-value:AVRO v1"}) {
		t.Errorf("audit-log: %v", got)
	}
	if got := roles("legacy-events"); len(got) != 0 {
		t.Errorf("legacy-events: %v", got)
	}
}

// Without the section, the routes of the registry say so, and nothing else tells.
func TestWithoutARegistryTheRoutesSayNoSchemaRegistry(t *testing.T) {
	r := newRig(t)
	r.run(2)
	for _, path := range []string{
		"/schemas", "/schemas/orders-value", "/schemas/orders-value/versions/1", "/schemas/orders-value/versions/latest", "/topics/orders/schemas",
	} {
		status, body := r.rawGet("/api/v1/clusters/demo" + path)
		if status != 404 || !strings.Contains(string(body), `"no_schema_registry"`) {
			t.Errorf("GET %s: %d %s", path, status, body)
		}
	}
	// The other 404s keep their own code.
	if status, body := r.rawGet("/api/v1/clusters/nope/schemas"); status != 404 || strings.Contains(string(body), "no_schema_registry") {
		t.Errorf("unknown cluster: %d %s", status, body)
	}
}

// The answers of a cluster are the same with and without a registry, or without
// and with Kafka Connect whose connectors all run, but for the flag that tells
// the interface to show the schemas or the connectors, and the connectors that write into the topics of the flow.
func TestAClusterAnswersTheSameWithAndWithoutARegistry(t *testing.T) {
	plain := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	with := rigWith(t, schemasSim)
	healthy := connectfake.Demo()
	healthy.Heal("audit-sink")
	srv := httptest.NewServer(healthy)
	t.Cleanup(srv.Close)
	withConnect := rigWith(t, fmt.Sprintf("clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    connect: [{name: main, urls: ['%s']}]\n", srv.URL))
	plain.run(6)
	with.run(6)
	withConnect.run(6)
	withConnect.c.readConnects(withConnect.ctx, true) // what it says of the problems is what it read
	paths := []string{
		"/api/v1/clusters", "/api/v1/clusters/demo/summary", "/api/v1/clusters/demo/brokers", "/api/v1/clusters/demo/topics",
		"/api/v1/clusters/demo/topics/orders", "/api/v1/clusters/demo/groups", "/api/v1/clusters/demo/groups/billing",
		"/api/v1/clusters/demo/issues", "/api/v1/clusters/demo/flow", "/api/v1/clusters/demo/map", "/api/v1/clusters/demo/security",
		"/api/v1/clusters/demo/security/acls?limit=1000", "/api/v1/clusters/demo/events",
		// Not orders, payments nor clickstream: a simulated registry has them written in
		// its wire format (decoded_test.go), the other topics are the same with it.
		"/api/v1/clusters/demo/topics/audit-log/messages?partition=0&limit=5",
		"/api/v1/clusters/demo/topics/legacy-events/messages?partition=0&limit=5",
	}
	for _, path := range paths {
		a, b, c := plain.rawGetOK(path), with.rawGetOK(path), withConnect.rawGetOK(path)
		if path == "/api/v1/clusters" {
			if strings.Contains(a, "schema_registry") || strings.Contains(a, `"connect"`) {
				t.Errorf("a cluster without a registry nor Connect says it has one: %s", a)
			}
			b = strings.Replace(b, `,"schema_registry":true`, "", 1)
			c = strings.Replace(c, `,"connect":true`, "", 1)
		}
		if path == "/api/v1/clusters/demo/flow" {
			// The producers of a topic name the source connectors that write into it.
			writers := `,"writers":{"count":1,"items":[{"connect":"main","name":"orders-source"}]}`
			if !strings.Contains(c, writers) {
				t.Errorf("the flow does not name the source connector: %.300s", c)
			}
			c = strings.Replace(c, writers, "", 1)
		}
		if a != b {
			t.Errorf("GET %s differs:\n without %s\n with a registry %s", path, apart(a, b), apart(b, a))
		}
		if a != c {
			t.Errorf("GET %s differs:\n without %s\n with Connect %s", path, apart(a, c), apart(c, a))
		}
	}
}

// apart is what a says around the first place where it differs from b.
func apart(a, b string) string {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	return a[max(0, i-200):min(len(a), i+200)]
}

func (r *rig) rawGetOK(path string) string {
	r.t.Helper()
	status, body := r.rawGet(path)
	if status != 200 {
		r.t.Fatalf("GET %s: %d %s", path, status, body)
	}
	return string(body)
}

func TestTheClusterSaysItHasARegistry(t *testing.T) {
	r := schemasRig(t)
	var list struct {
		Items []Summary `json:"items"`
	}
	if r.get("/api/v1/clusters", &list); !list.Items[0].SchemaRegistry {
		t.Errorf("summary: %+v", list.Items[0])
	}
}

// httpRegistry serves the demonstration registry over HTTP behind a wrapper and
// gives a cluster whose registry is there, with extra lines of its section.
func httpRegistry(t *testing.T, wrap func(http.Handler) http.Handler, extra string) (*rig, *httptest.Server) {
	t.Helper()
	var h http.Handler = fake.Demo()
	if wrap != nil {
		h = wrap(h)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	r := rigWith(t, fmt.Sprintf("clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    schema_registry:\n      urls: ['%s']\n%s", srv.URL, extra))
	r.run(2)
	return r, srv
}

func TestTheRegistryIsJoinedOverHTTPWithItsCredentials(t *testing.T) {
	var (
		mu   sync.Mutex
		seen []string
	)
	r, _ := httpRegistry(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			mu.Lock()
			seen = append(seen, req.Header.Get("Authorization"))
			mu.Unlock()
			next.ServeHTTP(w, req)
		})
	}, "      username: kon\n      password: Pa55-secret\n")
	var list schemasOut
	if status := r.get("/api/v1/clusters/demo/schemas?q=orders", &list); status != 200 || list.Total != 2 {
		t.Fatalf("schemas: %d %+v", status, list)
	}
	mu.Lock()
	defer mu.Unlock()
	if want := "Basic " + base64.StdEncoding.EncodeToString([]byte("kon:Pa55-secret")); len(seen) == 0 || seen[0] != want {
		t.Errorf("credentials sent: %v, want %s", seen, want)
	}
}

// A secret of the section is in no answer: not the data, not the summary, not
// the reason a registry is refused or silent.
func TestTheSecretsOfTheRegistryAreNeverRendered(t *testing.T) {
	const password, token = "Pa55-secret-value", "tok-secret-value"
	secrets := []string{password, token, base64.StdEncoding.EncodeToString([]byte("kon:" + password))} // and the header that carries them
	paths := []string{
		"/api/v1/clusters", "/api/v1/clusters/demo/schemas", "/api/v1/clusters/demo/schemas/orders-value",
		"/api/v1/clusters/demo/schemas/orders-value/versions/1", "/api/v1/clusters/demo/topics/orders/schemas", "/api/v1/clusters/demo/schemas/nobody",
	}
	check := func(name string, r *rig) {
		t.Helper()
		for _, path := range paths {
			_, body := r.rawGet(path)
			for _, s := range secrets {
				if strings.Contains(string(body), s) {
					t.Errorf("%s: GET %s tells %q: %s", name, path, s, body)
				}
			}
		}
	}
	// A registry that answers, with a password and with a token.
	r, _ := httpRegistry(t, nil, "      username: kon\n      password: "+password+"\n")
	check("password", r)
	r, _ = httpRegistry(t, nil, "      token: "+token+"\n")
	check("token", r)
	// One that refuses, and one that nobody answers for.
	refusing, _ := httpRegistry(t, func(http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			http.Error(w, `{"error_code":401,"message":"bad credentials for kon"}`, http.StatusUnauthorized)
		})
	}, "      username: kon\n      password: "+password+"\n")
	check("refusing", refusing)
	status, body := refusing.rawGet("/api/v1/clusters/demo/schemas")
	if status != 502 || !strings.Contains(string(body), `"schema_registry_error"`) || !strings.Contains(string(body), "HTTP 401") || !strings.Contains(string(body), "bad credentials") {
		t.Errorf("a registry that refuses: %d %s", status, body)
	}
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	silent := rigWith(t, fmt.Sprintf("clusters:\n  - id: demo\n    sim: small\n    schema_registry: {urls: ['%s'], username: kon, password: %s}\n", down.URL, password))
	silent.run(2)
	check("silent", silent)
}

func TestARegistryThatDoesNotAnswerIsABadGatewayWithItsReason(t *testing.T) {
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	r := rigWith(t, fmt.Sprintf("clusters:\n  - id: demo\n    sim: small\n    schema_registry: {urls: ['%s']}\n", down.URL))
	r.run(2)
	for _, path := range []string{"/schemas", "/schemas/orders-value", "/schemas/orders-value/versions/1", "/topics/orders/schemas"} {
		status, body := r.rawGet("/api/v1/clusters/demo" + path)
		if status != 502 || !strings.Contains(string(body), `"schema_registry_unreachable"`) || !strings.Contains(string(body), down.URL) || !strings.Contains(string(body), "refused") {
			t.Errorf("GET %s: %d %s", path, status, body)
		}
	}
	// The rest of the cluster does not depend on it.
	if status := r.get("/api/v1/clusters/demo/topics", nil); status != 200 {
		t.Errorf("topics: %d", status)
	}
	var list struct {
		Items []Summary `json:"items"`
	}
	if r.get("/api/v1/clusters", &list); !list.Items[0].SchemaRegistry {
		t.Error("the cluster says no more that it has a registry")
	}
}

func TestARegistryThatCannotBeBuiltDoesNotStopTheCluster(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    sim: small\n    schema_registry:\n      urls: ['https://registry.invalid:8081']\n      tls: {ca_file: /nowhere/ca.pem}\n")
	r.run(2)
	if status := r.get("/api/v1/clusters/demo/topics", nil); status != 200 {
		t.Errorf("topics: %d", status)
	}
	status, body := r.rawGet("/api/v1/clusters/demo/schemas")
	if status != 502 || !strings.Contains(string(body), "ca_file") {
		t.Errorf("schemas: %d %s", status, body)
	}
}

// A registry that is slow on some subject, or that lost one since the list, does
// not take the whole page down.
func TestASubjectThatLeftTheRegistryIsTold(t *testing.T) {
	r, _ := httpRegistry(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if strings.HasPrefix(req.URL.Path, "/subjects/orders-key/") {
				http.Error(w, `{"error_code":40401,"message":"Subject 'orders-key' not found."}`, http.StatusNotFound)
				return
			}
			next.ServeHTTP(w, req)
		})
	}, "")
	var list schemasOut
	if status := r.get("/api/v1/clusters/demo/schemas?q=orders", &list); status != 200 || len(list.Items) != 2 {
		t.Fatalf("schemas: %d %+v", status, list)
	}
	if list.Items[0].Subject != "orders-key" || !strings.Contains(list.Items[0].Err, "not found") || list.Items[1].Err != "" || list.Items[1].Version != 2 {
		t.Errorf("items: %+v", list.Items)
	}
}

// A person who has no role on a cluster is told it does not exist, whatever its registry.
func TestTheRegistryOfAClusterThatIsNotSeenIsNotSeen(t *testing.T) {
	r := serveRoles(t, `
auth:
  mode: local
clusters:
  - {id: a, sim: small, schema_registry: {sim: true}}
  - {id: b, sim: small, schema_registry: {sim: true}}
`)
	r.addLocal("carol", auth.RoleNone, map[string]auth.Role{"a": auth.RoleReader})
	carol := r.must("carol", localPassword)
	_, unknown := carol.do("GET", "/api/v1/clusters/zzz/schemas", nil)
	for _, path := range []string{"/schemas", "/schemas/orders-value", "/schemas/orders-value/versions/1", "/topics/orders/schemas"} {
		if status, body := carol.do("GET", "/api/v1/clusters/b"+path, nil); status != 404 || body != unknown {
			t.Errorf("GET b%s: %d %s", path, status, body)
		}
		if status, _ := carol.do("GET", "/api/v1/clusters/a"+path, nil); status != 200 {
			t.Errorf("GET a%s: %d", path, status)
		}
	}
}

// A subject of the list tells its own level, its versions, and what the history of the cluster knows of its last change.
func TestTheSubjectsTellTheirOwnLevelVersionsAndLastChange(t *testing.T) {
	r := schemasRig(t)
	if r.c.hist == nil {
		t.Skip("no history in this rig")
	}
	put := func(c store.SchemaChange) {
		t.Helper()
		if _, err := r.c.hist.UpsertSchemaChange(r.ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	// later than what the first readings of the collection wrote
	base := r.clk.Now().UnixMilli() + 3_600_000
	put(store.SchemaChange{Subject: "orders-value", Kind: store.SchemaRegistered, Version: 50, SchemaID: 12, AtMs: base + 2000, Source: store.SchemaSourceGesture, Actor: "alice"})
	put(store.SchemaChange{Subject: "orders-key", Kind: store.SchemaRegistered, Version: 50, SchemaID: 11, AtMs: base + 1000, Source: store.SchemaSourceSeen, LoMs: base})
	var list schemasOut
	if status := r.get("/api/v1/clusters/demo/schemas", &list); status != 200 {
		t.Fatalf("schemas: %d", status)
	}
	by := map[string]schemaItem{}
	for _, it := range list.Items {
		by[it.Subject] = it
	}
	if o := by["orders-value"]; o.Own != "" || o.Versions != 2 || o.ChangedAt != base+2000 || o.Unsigned {
		t.Errorf("orders-value: %+v", o)
	}
	if o := by["orders-key"]; o.ChangedAt != base+1000 || !o.Unsigned {
		t.Errorf("orders-key: %+v", o)
	}
	if a := by["audit-log-value"]; a.Own != "FULL" || a.Level != "FULL" || a.Versions != 1 {
		t.Errorf("audit-log-value: %+v", a)
	}
}
