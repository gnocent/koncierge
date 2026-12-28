package connect

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/connect/fake"
)

// demo serves the demonstration Connect cluster on the network, and gives its client.
func demo(t *testing.T) (*Client, *fake.Connect) {
	t.Helper()
	f := fake.Demo()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c, err := New(config.Connect{Name: "main", URLs: []string{srv.URL}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c, f
}

func byName(list []Connector) map[string]Connector {
	out := map[string]Connector{}
	for _, c := range list {
		out[c.Name] = c
	}
	return out
}

func TestTheConnectorsWithTheirStateAndTheirTasks(t *testing.T) {
	c, _ := demo(t)
	ctx := context.Background()
	info, err := c.Info(ctx)
	if err != nil || info.Version != "3.9.0" || info.KafkaClusterID == "" {
		t.Fatalf("info: %+v %v", info, err)
	}
	list, err := c.Connectors(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, cn := range list {
		names = append(names, cn.Name)
	}
	if want := []string{"audit-sink", "clickstream-archive", "orders-source", "warehouse-sink"}; !slices.Equal(names, want) {
		t.Fatalf("connectors: %v, want %v", names, want)
	}
	by := byName(list)
	src := by["orders-source"]
	if src.Type != Source || src.State != Running || src.Class != "io.confluent.connect.jdbc.JdbcSourceConnector" || len(src.Tasks) != 2 || src.Worker == "" || src.Failed() {
		t.Errorf("orders-source: %+v", src)
	}
	if sink := by["warehouse-sink"]; sink.Type != Sink || sink.State != Running || sink.Failed() {
		t.Errorf("warehouse-sink: %+v", sink)
	}
	if p := by["clickstream-archive"]; p.State != Paused || p.Tasks[0].State != Paused || p.Failed() {
		t.Errorf("clickstream-archive: %+v", p)
	}
	bad := by["audit-sink"]
	if bad.State != Running || bad.FailedTasks() != 1 || !bad.Failed() || bad.Tasks[0].State != Running || bad.Tasks[1].State != Failed || bad.Tasks[1].ID != 1 || bad.Tasks[1].Worker == "" {
		t.Fatalf("audit-sink: %+v", bad)
	}
	if !strings.HasPrefix(bad.Tasks[1].Trace, "org.apache.kafka.connect.errors.ConnectException: Tolerance exceeded") || !strings.Contains(bad.Tasks[1].Trace, "Schema 7 not found") {
		t.Errorf("trace: %q", bad.Tasks[1].Trace)
	}
	if bad.Tasks[0].Trace != "" || bad.Trace != "" {
		t.Errorf("a trace where nothing failed: %+v", bad)
	}
}

func TestAConnectorByItself(t *testing.T) {
	c, _ := demo(t)
	ctx := context.Background()
	one, err := c.Connector(ctx, "warehouse-sink")
	if err != nil || one.Name != "warehouse-sink" || one.Type != Sink || one.Class == "" || len(one.Tasks) != 2 || one.Config["topics"] != "payments" {
		t.Fatalf("warehouse-sink: %+v %v", one, err)
	}
	// What the list says of it is what the detail says.
	list, _ := c.Connectors(ctx)
	if got := byName(list)["warehouse-sink"]; got.State != one.State || got.Tasks[0] != one.Tasks[0] || got.Config["topics"] != one.Config["topics"] {
		t.Errorf("list %+v, detail %+v", got, one)
	}
	if _, err := c.Connector(ctx, "nobody"); !NotFound(err) {
		t.Errorf("unknown connector: %v", err)
	}
	topics, err := c.Topics(ctx, "warehouse-sink")
	if err != nil || !slices.Equal(topics, []string{"payments"}) {
		t.Errorf("topics: %v %v", topics, err)
	}
	if _, err := c.Topics(ctx, "nobody"); !NotFound(err) {
		t.Errorf("topics of an unknown connector: %v", err)
	}
}

func TestTheSecretsOfAConfigurationAreMasked(t *testing.T) {
	got, secrets := MaskConfig(map[string]string{
		"connection.password":            "hunter2",
		"Sasl.JAAS.Config":               "org.apache.kafka.common.security.plain.PlainLoginModule required username=\"u\" password=\"p4ss\";",
		"aws.secret.access.key":          "abcd",
		"auth.token":                     "tok-123",
		"gcp.credentials.json":           "{\"private_key\":\"x\"}",
		"ssl.keystore.PASSWORD":          "ks",
		"connection.url":                 "jdbc:postgresql://db:5432/shop",
		"connection.user":                "connect",
		"empty.password":                 "",
		"reference.password":             "${file:/etc/secrets/db.properties:password}",
		"vault.token":                    "${vault:path/to:token}",
		"not.a.reference.password":       "x${file:/etc/a:b}",
		"mongo.uri":                      "mongodb://root:r00t@mongo:27017/db?authSource=admin",
		"http.uri":                       "https://api.example.com/v1",
		"topics":                         "orders,payments",
		"transforms.mask.field.password": "id",
	})
	for k, want := range map[string]string{
		"connection.password":            Masked,
		"Sasl.JAAS.Config":               Masked,
		"aws.secret.access.key":          Masked,
		"auth.token":                     Masked,
		"gcp.credentials.json":           Masked,
		"ssl.keystore.PASSWORD":          Masked,
		"connection.url":                 "jdbc:postgresql://db:5432/shop",
		"connection.user":                "connect",
		"empty.password":                 "",
		"reference.password":             "${file:/etc/secrets/db.properties:password}",
		"vault.token":                    "${vault:path/to:token}",
		"not.a.reference.password":       Masked,
		"mongo.uri":                      "mongodb://root:" + Masked + "@mongo:27017/db?authSource=admin",
		"http.uri":                       "https://api.example.com/v1",
		"topics":                         "orders,payments",
		"transforms.mask.field.password": Masked, // a name that holds the word: masked, whatever it holds
	} {
		if got[k] != want {
			t.Errorf("%s = %q, want %q", k, got[k], want)
		}
	}
	for _, secret := range []string{"hunter2", "tok-123", "r00t", "org.apache.kafka.common.security.plain.PlainLoginModule required username=\"u\" password=\"p4ss\";"} {
		if !slices.Contains(secrets, secret) {
			t.Errorf("%q is not in the secrets that were hidden: %v", secret, secrets)
		}
	}
	if m, s := MaskConfig(nil); m != nil || s != nil {
		t.Errorf("nil: %v %v", m, s)
	}
	for _, name := range []string{"password", "db.PASSWORD", "my.Secret.key", "x.token.y", "credentials", "sasl.jaas.config"} {
		if !Sensitive(name) {
			t.Errorf("%q should be sensitive", name)
		}
	}
	for _, name := range []string{"connection.url", "topics", "tasks.max", "key.ignore"} {
		if Sensitive(name) {
			t.Errorf("%q should not be sensitive", name)
		}
	}
}

// Nothing the client hands out holds the secret: not the configuration, not the
// tasks, not the traces, even when the failure repeats the password.
func TestNoSecretComesOutOfTheClient(t *testing.T) {
	c, f := demo(t)
	ctx := context.Background()
	f.FailTask("orders-source", 0, "java.sql.SQLException: login failed for connect, password="+fake.Secret+"\nCaused by: org.postgresql.util.PSQLException: FATAL: password authentication failed (token=abc123xyz, secret: s3cr3t-val)")
	f.FailConnector("orders-source", "connection to jdbc:postgresql://connect:"+fake.Secret+"@db.shop.internal:5432/shop refused")
	list, err := c.Connectors(ctx)
	if err != nil {
		t.Fatal(err)
	}
	one, err := c.Connector(ctx, "orders-source")
	if err != nil {
		t.Fatal(err)
	}
	all, _ := json.Marshal([]any{list, one})
	for _, secret := range []string{fake.Secret, "abc123xyz", "s3cr3t-val", "AKIA-demo-secret-access-key"} {
		if strings.Contains(string(all), secret) {
			t.Errorf("the client hands out %q: %s", secret, all)
		}
	}
	src := byName(list)["orders-source"]
	if src.Tasks[0].State != Failed || !strings.Contains(src.Tasks[0].Trace, "login failed for connect, password="+Masked) || !strings.Contains(src.Tasks[0].Trace, "token="+Masked) {
		t.Errorf("trace of the task: %q", src.Tasks[0].Trace)
	}
	if src.State != Failed || !strings.Contains(src.Trace, "refused") || strings.Contains(src.Trace, fake.Secret) {
		t.Errorf("trace of the connector: %q", src.Trace)
	}
}

func TestATraceIsBounded(t *testing.T) {
	long := strings.Repeat("é", maxTrace)
	got := scrub(long, nil)
	if len(got) > maxTrace+len("…") || !strings.HasSuffix(got, "…") || strings.ContainsRune(got, '�') {
		t.Errorf("a trace of %d bytes became %d", len(long), len(got))
	}
	if scrub("", []string{"secret"}) != "" {
		t.Error("the trace of nothing")
	}
	// A short secret would mask words: it is not looked for.
	if got := scrub("the cat sat", []string{"cat"}); got != "the cat sat" {
		t.Errorf("short secret: %q", got)
	}
}

func TestTheStartOfATrace(t *testing.T) {
	if got := TraceStart("org.apache.kafka.connect.errors.ConnectException: Tolerance exceeded\n\tat a.b(C.java:1)\nCaused by: x.Y: first\n\tat z\nCaused by: x.Root: the cause\n\t... 5 more"); got != "org.apache.kafka.connect.errors.ConnectException: Tolerance exceeded ← x.Root: the cause" {
		t.Errorf("with a cause: %q", got)
	}
	if got := TraceStart("  java.lang.Boom: it broke  \n\tat a"); got != "java.lang.Boom: it broke" {
		t.Errorf("without a cause: %q", got)
	}
	if TraceStart("") != "" || TraceStart("\n\n") != "" {
		t.Error("an empty trace")
	}
	if got := TraceStart(strings.Repeat("x", 500)); len([]rune(got)) != 300 || !strings.HasSuffix(got, "…") {
		t.Errorf("a long line: %d", len([]rune(got)))
	}
}

func TestSeveralAddressesAreTriedInOrder(t *testing.T) {
	f := fake.Demo()
	var mu sync.Mutex
	var asked []string
	note := func(who string) {
		mu.Lock()
		asked = append(asked, who)
		mu.Unlock()
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		note("up")
		f.ServeHTTP(w, r)
	}))
	defer up.Close()
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		note("down")
		http.Error(w, "rebalancing", http.StatusServiceUnavailable)
	}))
	defer down.Close()
	c, err := New(config.Connect{Name: "main", URLs: []string{down.URL, up.URL}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Connectors(context.Background()); err != nil {
		t.Fatalf("one address answers: %v", err)
	}
	got := func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := asked
		asked = nil
		return out
	}
	// The list is asked of "down" first, then of "up", which is also asked, once for each class
	// of connector, which settings its plugin types PASSWORD (see passwordNames): nothing more
	// is asked of "down".
	if a := got(); len(a) < 2 || a[0] != "down" || slices.Contains(a[1:], "down") {
		t.Errorf("asked %v", a)
	}
	// The one that answered is asked first the next time, and the classes are not asked again.
	if _, err := c.Info(context.Background()); err != nil {
		t.Fatal(err)
	}
	if a := got(); !slices.Equal(a, []string{"up"}) {
		t.Errorf("next call asked %v", a)
	}
	// None answers: the reason of each is told, and the error says nobody was heard.
	down.Close()
	c2, _ := New(config.Connect{Name: "main", URLs: []string{down.URL, "http://127.0.0.1:1"}}, nil)
	_, err = c2.Info(context.Background())
	if !Unreachable(err) || NotFound(err) || !strings.Contains(err.Error(), "no address answers") || !strings.Contains(err.Error(), "127.0.0.1:1") {
		t.Errorf("unreachable: %v", err)
	}
}

func TestAuthentication(t *testing.T) {
	var mu sync.Mutex
	var seen string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = r.Header.Get("Authorization")
		mu.Unlock()
		w.Write([]byte(`{"version":"3.9.0"}`))
	}))
	defer srv.Close()
	for name, tc := range map[string]struct {
		cfg  config.Connect
		want string
	}{
		"none":  {config.Connect{URLs: []string{srv.URL}}, ""},
		"basic": {config.Connect{URLs: []string{srv.URL}, Username: "kon", Password: "pw"}, "Basic a29uOnB3"},
		"token": {config.Connect{URLs: []string{srv.URL}, Token: "abc"}, "Bearer abc"},
	} {
		c, err := New(tc.cfg, nil)
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.Info(context.Background())
		mu.Lock()
		if err != nil || seen != tc.want {
			t.Errorf("%s: %q, want %q (%v)", name, seen, tc.want, err)
		}
		mu.Unlock()
	}
	if _, err := New(config.Connect{}, nil); err == nil {
		t.Error("no address")
	}
}

func TestTheErrorsOfConnect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/connectors":
			w.WriteHeader(http.StatusConflict)
			w.Write([]byte(`{"error_code":409,"message":"Cannot complete request because of a conflicting operation (e.g. worker rebalance)"}`))
		case "/":
			w.Write([]byte(`<html>not Connect</html>`))
		default:
			http.Error(w, "boom", http.StatusInternalServerError)
		}
	}))
	defer srv.Close()
	c, _ := New(config.Connect{Name: "main", URLs: []string{srv.URL}}, nil)
	ctx := context.Background()
	_, err := c.Connectors(ctx)
	var ce *Error
	if !errors.As(err, &ce) || ce.Status != 409 || !strings.Contains(ce.Message, "worker rebalance") || Unreachable(err) || NotFound(err) {
		t.Errorf("a conflict: %v", err)
	}
	if _, err := c.Info(ctx); err == nil || !strings.Contains(err.Error(), "not what the API says") {
		t.Errorf("an answer that is not JSON: %v", err)
	}
	if _, err := c.Topics(ctx, "x"); !errors.As(err, &ce) || ce.Status != 500 || ce.Message != "boom" {
		t.Errorf("a fault: %v", err)
	}
}

// Right after a change of a connector, Connect refuses a read for an instant: it is asked again, and a refusal that lasts is told.
func TestAReadJustBeforeARebalanceIsAskedAgain(t *testing.T) {
	var asked atomic.Int32
	refused := int32(2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asked.Add(1) <= refused {
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(`{"error_code":500,"message":"Request cannot be completed because a rebalance is expected"}`))
			return
		}
		w.Write([]byte(`{"batch.size":"500"}`))
	}))
	defer srv.Close()
	c, _ := New(config.Connect{Name: "main", URLs: []string{srv.URL}}, nil)
	if cfg, err := c.rawConfig(context.Background(), "x"); err != nil || cfg["batch.size"] != "500" || asked.Load() != 3 {
		t.Errorf("read %v after %d requests (%v)", cfg, asked.Load(), err)
	}
	asked.Store(0)
	refused = 1000
	var ce *Error
	if _, err := c.rawConfig(context.Background(), "x"); !errors.As(err, &ce) || ce.Status != 500 || !strings.Contains(ce.Message, "a rebalance is expected") || asked.Load() != rebalanceTries {
		t.Errorf("a refusal that lasts: %v after %d requests", err, asked.Load())
	}
}

func TestACanceledContextIsNotUnreachable(t *testing.T) {
	c, _ := demo(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := c.Connectors(ctx)
	if err == nil || Unreachable(err) {
		t.Errorf("canceled: %v", err)
	}
}

func TestTLSSettingsAreChecked(t *testing.T) {
	if _, err := New(config.Connect{Name: "main", URLs: []string{"https://c:8083"}, TLS: config.ClientTLS{CAFile: "/nope/ca.pem"}}, nil); err == nil || !strings.Contains(err.Error(), "connect main.tls.ca_file") {
		t.Errorf("a CA that is not there: %v", err)
	}
}

// --- what is asked of Connect --------------------------------------------------

func TestPauseResumeAndRestartChangeTheStateConnectSays(t *testing.T) {
	c, f := demo(t)
	ctx := context.Background()
	state := func(name string) (string, []string) {
		t.Helper()
		cn, err := c.Connector(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		var tasks []string
		for _, tk := range cn.Tasks {
			tasks = append(tasks, tk.State)
		}
		return cn.State, tasks
	}
	if err := c.Pause(ctx, "orders-source"); err != nil {
		t.Fatal(err)
	}
	if s, tasks := state("orders-source"); s != Paused || !slices.Equal(tasks, []string{Paused, Paused}) {
		t.Errorf("paused: %s %v", s, tasks)
	}
	if err := c.Resume(ctx, "orders-source"); err != nil {
		t.Fatal(err)
	}
	if s, tasks := state("orders-source"); s != Running || !slices.Equal(tasks, []string{Running, Running}) {
		t.Errorf("resumed: %s %v", s, tasks)
	}
	// The instance alone leaves the tasks as they are.
	f.FailConnector("audit-sink", "boom")
	if err := c.Restart(ctx, "audit-sink", false, false); err != nil {
		t.Fatal(err)
	}
	if s, tasks := state("audit-sink"); s != Running || !slices.Equal(tasks, []string{Running, Failed}) {
		t.Errorf("the instance alone: %s %v", s, tasks)
	}
	// With the tasks that failed.
	if err := c.Restart(ctx, "audit-sink", true, true); err != nil {
		t.Fatal(err)
	}
	if s, tasks := state("audit-sink"); s != Running || !slices.Equal(tasks, []string{Running, Running}) {
		t.Errorf("the tasks that failed: %s %v", s, tasks)
	}
	// One task.
	f.FailTask("orders-source", 1, "boom")
	if err := c.RestartTask(ctx, "orders-source", 1); err != nil {
		t.Fatal(err)
	}
	if _, tasks := state("orders-source"); !slices.Equal(tasks, []string{Running, Running}) {
		t.Errorf("one task: %v", tasks)
	}
}

// The requests are the ones of the API: the verbs, the paths, the parameters only when they are true.
func TestTheRequestsOfTheActions(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.RequestURI()+" auth="+r.Header.Get("Authorization"))
		mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	c, _ := New(config.Connect{Name: "main", URLs: []string{srv.URL}, Token: "abc"}, nil)
	ctx := context.Background()
	for _, err := range []error{
		c.Pause(ctx, "a/b c"), c.Resume(ctx, "x"),
		c.Restart(ctx, "x", false, false), c.Restart(ctx, "x", true, false), c.Restart(ctx, "x", true, true), c.RestartTask(ctx, "x", 3),
	} {
		if err != nil {
			t.Error(err)
		}
	}
	want := []string{
		"PUT /connectors/a%2Fb%20c/pause auth=Bearer abc",
		"PUT /connectors/x/resume auth=Bearer abc",
		"POST /connectors/x/restart auth=Bearer abc",
		"POST /connectors/x/restart?includeTasks=true auth=Bearer abc",
		"POST /connectors/x/restart?includeTasks=true&onlyFailed=true auth=Bearer abc",
		"POST /connectors/x/tasks/3/restart auth=Bearer abc",
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(seen, want) {
		t.Errorf("requests:\n%s\nwant:\n%s", strings.Join(seen, "\n"), strings.Join(want, "\n"))
	}
}

func TestWhatConnectRefusesToChange(t *testing.T) {
	c, f := demo(t)
	ctx := context.Background()
	var ce *Error
	// Not there: 404, for a connector and for a task.
	if err := c.Pause(ctx, "nobody"); !NotFound(err) {
		t.Errorf("an unknown connector: %v", err)
	}
	if err := c.RestartTask(ctx, "orders-source", 9); !NotFound(err) {
		t.Errorf("an unknown task: %v", err)
	}
	// Rebalancing: 409, with the reason of Connect.
	f.Rebalance(true)
	for name, err := range map[string]error{
		"pause": c.Pause(ctx, "orders-source"), "resume": c.Resume(ctx, "orders-source"),
		"restart": c.Restart(ctx, "orders-source", true, false), "task": c.RestartTask(ctx, "orders-source", 0),
	} {
		if !errors.As(err, &ce) || ce.Status != 409 || !strings.Contains(ce.Message, "worker rebalance") || Unreachable(err) || NotFound(err) {
			t.Errorf("%s during a rebalance: %v", name, err)
		}
	}
	// No address answers: unreachable, as for a read.
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	dead, _ := New(config.Connect{Name: "main", URLs: []string{down.URL}}, nil)
	if err := dead.Restart(ctx, "x", false, false); !Unreachable(err) {
		t.Errorf("no address: %v", err)
	}
}

// The reason Connect gives goes to the audit trail: a password it repeats does not.
func TestTheReasonOfARefusalHoldsNoSecret(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(`{"error_code":500,"message":"Failed to restart: connection refused (password=hunter2secret, user=connect)"}`))
	}))
	defer srv.Close()
	c, _ := New(config.Connect{Name: "main", URLs: []string{srv.URL}}, nil)
	err := c.Restart(context.Background(), "x", false, false)
	if err == nil || strings.Contains(err.Error(), "hunter2secret") || !strings.Contains(err.Error(), "password="+Masked) || !strings.Contains(err.Error(), "Failed to restart") {
		t.Errorf("the reason: %v", err)
	}
}

// A password written inside a value of a setting whose name says nothing, such as
// the address of a JDBC database, is masked too, and so is it in the traces; the
// rest of the value and the other settings stay as they were.
func TestASecretInsideAValueIsMasked(t *testing.T) {
	cfg := map[string]string{
		"sqlserver.url":    "jdbc:sqlserver://db.shop:1433;databaseName=shop;user=connect;password=Sq1-S3cret;encrypt=true",
		"postgres.url":     "jdbc:postgresql://db.shop:5432/shop?user=connect&password=P0stgres-pw&ssl=true",
		"postgres.ssl.url": "jdbc:postgresql://db.shop:5432/shop?sslpassword=Cl1ent-key-pw&sslmode=require",
		"oracle.url":       "jdbc:oracle:thin:scott/Tiger-1234@db.shop:1521:orcl",
		"oracle.service":   "jdbc:oracle:thin:scott/Tiger-5678@//db.shop:1521/svc",
		"oracle.nopass":    "jdbc:oracle:thin:@//db.shop:1521/svc",
		"login.module":     `org.apache.kafka.common.security.plain.PlainLoginModule required username="u" password="j4as-pw";`,
		"colon.style":      "login failed, secret: c0lon-secret-value",
		"by.reference":     "jdbc:postgresql://db.shop/shop?password=${file:/etc/secrets/db.properties:password}",
		// What looks like the word but is not a secret stays.
		"oauth.endpoint": "oauth.token.endpoint.uri=https://idp.example.com/oauth2/token",
		"plain.url":      "jdbc:postgresql://db.shop:5432/shop?user=connect&ssl=true",
		"limits":         "tokens.max=5,passwords.rotated=daily",
		"topics":         "orders,payments",
		"user":           "connect",
	}
	got, secrets := MaskConfig(cfg)
	for k, want := range map[string]string{
		"sqlserver.url":    "jdbc:sqlserver://db.shop:1433;databaseName=shop;user=connect;password=" + Masked + ";encrypt=true",
		"postgres.url":     "jdbc:postgresql://db.shop:5432/shop?user=connect&password=" + Masked + "&ssl=true",
		"postgres.ssl.url": "jdbc:postgresql://db.shop:5432/shop?sslpassword=" + Masked + "&sslmode=require",
		"oracle.url":       "jdbc:oracle:thin:scott/" + Masked + "@db.shop:1521:orcl",
		"oracle.service":   "jdbc:oracle:thin:scott/" + Masked + "@//db.shop:1521/svc",
		"oracle.nopass":    "jdbc:oracle:thin:@//db.shop:1521/svc",
		"login.module":     `org.apache.kafka.common.security.plain.PlainLoginModule required username="u" password="` + Masked + `";`,
		"colon.style":      "login failed, secret: " + Masked,
		"by.reference":     "jdbc:postgresql://db.shop/shop?password=${file:/etc/secrets/db.properties:password}",
		"oauth.endpoint":   "oauth.token.endpoint.uri=https://idp.example.com/oauth2/token",
		"plain.url":        "jdbc:postgresql://db.shop:5432/shop?user=connect&ssl=true",
		"limits":           "tokens.max=5,passwords.rotated=daily",
		"topics":           "orders,payments",
		"user":             "connect",
	} {
		if got[k] != want {
			t.Errorf("%s = %q, want %q", k, got[k], want)
		}
	}
	for _, secret := range []string{"Sq1-S3cret", "P0stgres-pw", "Cl1ent-key-pw", "Tiger-1234", "Tiger-5678", "j4as-pw", "c0lon-secret-value"} {
		if !slices.Contains(secrets, secret) {
			t.Errorf("%q is not among the secrets that were hidden: %v", secret, secrets)
		}
	}
	if slices.Contains(secrets, Masked) {
		t.Error("the mask itself is kept as a secret")
	}
}

// "pwd" is a password as well: the MySQL and ODBC drivers write pwd=..., and a
// setting may be named so. A word that only looks like it (cwd) stays.
func TestAPwdIsMasked(t *testing.T) {
	cfg := map[string]string{
		"mysql.url":          "jdbc:mysql://db.shop:3306/shop?user=connect&pwd=Mysql-pw1&ssl=true",
		"odbc.dsn":           "Driver={SQL Server};Server=db.shop;Uid=sa;Pwd=Od8c-pw-xyz;Encrypt=yes",
		"colon.style":        "login failed, pwd: c0lon-pwd-value",
		"db.pwd":             "Named-pwd-1",
		"db.passwd":          "Named-passwd-3",
		"ssl.truststore.PWD": "Trust-pwd-2",
		"working.dir":        "cwd=/srv/connect",
		"cwd":                "/srv/connect",
		"topics":             "orders,payments",
	}
	got, secrets := MaskConfig(cfg)
	for k, want := range map[string]string{
		"mysql.url":          "jdbc:mysql://db.shop:3306/shop?user=connect&pwd=" + Masked + "&ssl=true",
		"odbc.dsn":           "Driver={SQL Server};Server=db.shop;Uid=sa;Pwd=" + Masked + ";Encrypt=yes",
		"colon.style":        "login failed, pwd: " + Masked,
		"db.pwd":             Masked,
		"db.passwd":          Masked,
		"ssl.truststore.PWD": Masked,
		"working.dir":        "cwd=/srv/connect",
		"cwd":                "/srv/connect",
		"topics":             "orders,payments",
	} {
		if got[k] != want {
			t.Errorf("%s = %q, want %q", k, got[k], want)
		}
	}
	for _, secret := range []string{"Mysql-pw1", "Od8c-pw-xyz", "c0lon-pwd-value", "Named-pwd-1", "Trust-pwd-2"} {
		if !slices.Contains(secrets, secret) {
			t.Errorf("%q is not among the secrets that were hidden: %v", secret, secrets)
		}
	}
	if !Sensitive("db.pwd") || Sensitive("cwd") || Sensitive("working.dir") {
		t.Error("Sensitive: pwd is, cwd is not")
	}
	// In a trace that holds no value of the configuration, the pwd=... written there goes too.
	trace := scrub("login failed for sa, pwd=Tr4ce-pwd-9 (cwd=/srv/connect)", nil)
	if strings.Contains(trace, "Tr4ce-pwd-9") || !strings.Contains(trace, "pwd="+Masked) || !strings.Contains(trace, "cwd=/srv/connect") {
		t.Errorf("trace: %q", trace)
	}
}

// Through the client: the configuration, the tasks and the traces hold none of those
// passwords, even where the failure repeats them.
func TestNoPasswordInsideAValueComesOutOfTheClient(t *testing.T) {
	c, f := demo(t)
	ctx := context.Background()
	f.Add(fake.Spec{Name: "jdbc-source", Type: "source", Tasks: 2, Config: map[string]string{
		"connector.class": "io.example.JdbcSource",
		"connection.url":  "jdbc:sqlserver://db.shop:1433;user=connect;password=Sq1-S3cret",
		"replica.url":     "jdbc:oracle:thin:scott/Tiger-1234@//db.shop:1521/svc",
		"topics":          "orders",
	}})
	f.FailTask("jdbc-source", 0, "java.sql.SQLException: login failed for jdbc:oracle:thin:scott/Tiger-1234@//db.shop:1521/svc\nCaused by: connection to jdbc:sqlserver://db.shop:1433;user=connect;password=Sq1-S3cret refused")
	one, err := c.Connector(ctx, "jdbc-source")
	if err != nil {
		t.Fatal(err)
	}
	list, err := c.Connectors(ctx)
	if err != nil {
		t.Fatal(err)
	}
	all, _ := json.Marshal([]any{one, list})
	for _, secret := range []string{"Sq1-S3cret", "Tiger-1234"} {
		if strings.Contains(string(all), secret) {
			t.Errorf("the client hands out %q: ...%s...", secret, around(string(all), secret))
		}
	}
	if !strings.Contains(one.Tasks[0].Trace, "login failed for jdbc:oracle:thin:scott/"+Masked+"@") {
		t.Errorf("trace of the task: %q", one.Tasks[0].Trace)
	}
	if one.Config["connection.url"] != "jdbc:sqlserver://db.shop:1433;user=connect;password="+Masked {
		t.Errorf("url: %q", one.Config["connection.url"])
	}
}

// around gives a few characters on each side of the first place of a word in a text.
func around(text, word string) string {
	i := strings.Index(text, word)
	if i < 0 {
		return ""
	}
	return text[max(0, i-40):min(len(text), i+len(word)+40)]
}
