//go:build bench

package recette

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

// Criterion 11 of the v21 (T12.2): a real third-party connector with a secret, Debezium for Postgres, read and
// driven by Koncierge on the bench banc-consoles/eco/compose-v21.yaml (Kafka, a Postgres whose log is logical, a
// Kafka Connect worker of Debezium). The connector is made through the REST API of Connect, with
// database.password; then, through the API of Koncierge:
//   - it is listed, running with its task, and its secret is masked (its name, database.password, says it; the plugin
//     types it PASSWORD too, and the fields of the plugin equal what Connect validates; the way by the type alone is
//     not exercised here, the name masks first), the other settings are readable;
//   - rows inserted into Postgres reach the topic of the connector (the rows of Postgres and the messages are the
//     same), and Koncierge sees the topic and its rate;
//   - pause, resume and restart, whose state is read back at Connect (a row inserted during the pause waits; the
//     restart is proved by the replication connection of the slot in Postgres, which is a new one);
//   - the database stopped: what Connect says of the task with its default settings (Debezium retries without
//     end), then, with errors.max.retries=0 (a row inserted after the change reaches the topic first: the task has
//     restarted with it), a task FAILED whose trace names an error of the connection to the database, which
//     Koncierge says (state, trace, problem), and the task restarted by Koncierge once the database is back.
//
// The password is in no answer of Koncierge, no entry of its audit trail, no file of its data directory, no line of
// its log. The oracles are Connect (REST), Postgres (psql in its container) and Kafka (a client of franz-go).
// The facts that the run finds out are logged as "fact: ..." lines.

const (
	v21Compose  = "../banc-consoles/eco/compose-v21.yaml"
	v21Broker   = "localhost:29495"
	v21Connect  = "http://127.0.0.1:28587"
	v21Class    = "io.debezium.connector.postgresql.PostgresConnector"
	v21Name     = "v21-orders"
	v21Topic    = "v21.public.orders"
	v21Postgres = "postgres-eco-v21"
	// The password of the database: Postgres is started with it and the connector holds it.
	v21Secret = "Dbz-Pg-Secret-5a9c31"
)

// v21Bench is the bench of Debezium and the clients that write to Kafka and read it back by themselves.
type v21Bench struct {
	t    *testing.T
	adm  *kadm.Client
	prod *kgo.Client
}

func v21Docker(t *testing.T, stdin string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Env = append(os.Environ(), "KC_V21_DB_PASSWORD="+v21Secret)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func v21Down() {
	cmd := exec.Command("docker", "compose", "-f", v21Compose, "down", "-v", "--remove-orphans")
	cmd.Env = append(os.Environ(), "KC_V21_DB_PASSWORD="+v21Secret)
	cmd.Run()
}

// v21Up starts the bench (one left by an earlier run is removed first), waits for the plugin of Postgres to be
// known by Connect, and removes the bench at the end of the test.
func v21Up(t *testing.T) *v21Bench {
	t.Helper()
	for _, image := range []string{env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0"), env("KC_DEBEZIUM_IMAGE", "quay.io/debezium/connect:3.3"), env("KC_POSTGRES_IMAGE", "pgvector/pgvector:0.8.7-pg18-trixie")} {
		if err := exec.Command("docker", "image", "inspect", image).Run(); err != nil {
			t.Fatalf("the image %s is not here, and images are never pulled", image)
		}
	}
	v21Down()
	t.Cleanup(func() {
		if t.Failed() {
			for _, c := range []string{"connect-eco-v21", v21Postgres, "kafka-eco-v21"} {
				out, _ := exec.Command("docker", "logs", "--tail", "25", c).CombinedOutput()
				t.Logf("docker logs %s:\n%s", c, out)
			}
		}
		v21Down()
	})
	v21Docker(t, "", "compose", "-f", v21Compose, "up", "-d", "--wait", "--pull", "never")
	waitFor(t, "Connect to list the plugin of Postgres", 120*time.Second, func() bool {
		resp, err := http.Get(v21Connect + "/connector-plugins")
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		var buf bytes.Buffer
		buf.ReadFrom(resp.Body)
		return strings.Contains(buf.String(), v21Class)
	})
	prod, err := kgo.NewClient(kgo.SeedBrokers(v21Broker), kgo.ClientID("recette-eco-v21"), kgo.RecordPartitioner(kgo.ManualPartitioner()), kgo.DisableIdempotentWrite())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(prod.Close)
	return &v21Bench{t: t, prod: prod, adm: kadm.NewClient(prod)}
}

// psql runs SQL in the database shop and gives what it printed (unaligned, no header).
func (b *v21Bench) psql(sql string) string {
	b.t.Helper()
	return strings.TrimSpace(v21Docker(b.t, "", "exec", v21Postgres, "psql", "-U", "postgres", "-d", "shop", "-v", "ON_ERROR_STOP=1", "-q", "-At", "-c", sql))
}

func (b *v21Bench) topic(name string) {
	b.t.Helper()
	r, err := b.adm.CreateTopic(context.Background(), 1, 1, nil, name)
	if err == nil {
		err = r.Err
	}
	if err != nil {
		b.t.Fatalf("create topic %s: %v", name, err)
	}
}

// total counts the messages of the topic by its end offset (nothing is deleted on the bench).
func (b *v21Bench) total() int64 {
	b.t.Helper()
	ends, err := b.adm.ListEndOffsets(context.Background(), v21Topic)
	if err != nil {
		b.t.Fatal(err)
	}
	var n int64
	ends.Each(func(o kadm.ListedOffset) { n += o.Offset })
	return n
}

// insert adds one row to the table.
func (b *v21Bench) insert(customer string) {
	b.t.Helper()
	b.psql(fmt.Sprintf("insert into orders(customer, amount) values ('%s', 7.25)", customer))
}

func (b *v21Bench) waitTotal(what string, want int64) {
	b.t.Helper()
	waitFor(b.t, what, 90*time.Second, func() bool { return b.total() == want })
}

// replication gives "pid|backend_start" of the connection of Postgres that streams the logical slot of Debezium (the
// walsender that pg_replication_slots says is active on the slot), or "" when no connection streams it. A task that
// is stopped and started again opens a new one: its pid and its start differ.
func (b *v21Bench) replication() string {
	b.t.Helper()
	return b.psql("select s.active_pid||'|'||r.backend_start from pg_replication_slots s join pg_stat_replication r on r.pid = s.active_pid where s.slot_type = 'logical'")
}

// v21Poll is waitFor with what was last observed in the message of the failure: check says whether the wait is over
// and, if not, what it saw.
func v21Poll(t *testing.T, what string, timeout time.Duration, check func() (done bool, seen string)) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var seen string
	for time.Now().Before(deadline) {
		var done bool
		if done, seen = check(); done {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("timeout (%v) waiting for %s; last observed: %s", timeout, what, seen)
}

func v21Cluster() string {
	return fmt.Sprintf(`  - id: eco
    name: eco
    bootstrap: [%s]
    connect:
      - {name: eco, urls: ["%s"]}
    collect: {topology_interval: 2s, offsets_interval: 2s, config_interval: 2s}
    actions: {enabled: true}
`, v21Broker, v21Connect)
}

// v21Connectors reads the connectors from Connect itself.
func v21Connectors(t *testing.T) map[string]ecoConnectorREST {
	t.Helper()
	status, raw := ecoHTTP(t, "GET", v21Connect+"/connectors?expand=status&expand=info", "", nil)
	var out map[string]ecoConnectorREST
	if status != 200 || json.Unmarshal(raw, &out) != nil {
		t.Fatalf("connectors of Connect: %d %s", status, raw)
	}
	return out
}

// v21States gives the state of the connector and of its first task at Connect, and the trace of the task.
func v21States(t *testing.T) (connector, task, trace string) {
	t.Helper()
	cn := v21Connectors(t)[v21Name]
	if len(cn.Status.Tasks) > 0 {
		task, trace = cn.Status.Tasks[0].State, cn.Status.Tasks[0].Trace
	}
	return cn.Status.Connector.State, task, trace
}

func v21Settings() map[string]string {
	return map[string]string{
		"connector.class": v21Class, "tasks.max": "1",
		"database.hostname": v21Postgres, "database.port": "5432", "database.user": "postgres",
		"database.password": v21Secret, "database.dbname": "shop",
		"topic.prefix": "v21", "table.include.list": "public.orders", "plugin.name": "pgoutput",
		"decimal.handling.mode": "string",
		"key.converter":         "org.apache.kafka.connect.json.JsonConverter", "key.converter.schemas.enable": "false",
		"value.converter": "org.apache.kafka.connect.json.JsonConverter", "value.converter.schemas.enable": "false",
	}
}

// v21Definitions asks Connect to validate an empty configuration of the plugin: its answer lists the definitions of
// the settings, with their type and their default.
func v21Definitions(t *testing.T) map[string][2]string {
	t.Helper()
	status, raw := ecoHTTP(t, "PUT", v21Connect+"/connector-plugins/"+v21Class+"/config/validate", "application/json", map[string]string{"connector.class": v21Class})
	var out struct {
		Configs []struct {
			Definition struct {
				Name    string  `json:"name"`
				Type    string  `json:"type"`
				Default *string `json:"default_value"`
			} `json:"definition"`
		} `json:"configs"`
	}
	if status != 200 || json.Unmarshal(raw, &out) != nil {
		t.Fatalf("validation at Connect: %d %s", status, raw)
	}
	defs := map[string][2]string{}
	for _, c := range out.Configs {
		def := "<none>"
		if c.Definition.Default != nil {
			def = *c.Definition.Default
		}
		defs[c.Definition.Name] = [2]string{c.Definition.Type, def}
	}
	return defs
}

// TestEcosystemDebeziumOfTheV21 plays the criterion 11 of the v21, see the file's comment.
func TestEcosystemDebeziumOfTheV21(t *testing.T) {
	b := v21Up(t)
	_, rawVersion := ecoHTTP(t, "GET", v21Connect+"/", "", nil)
	t.Logf("fact: Kafka image %s, Connect of the image %s, Postgres %s", env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0"), strings.TrimSpace(string(rawVersion)), b.psql("show server_version"))
	if wal := b.psql("show wal_level"); wal != "logical" {
		t.Fatalf("wal_level is %q, Debezium needs logical", wal)
	}
	b.psql("create table orders(id serial primary key, customer text not null, amount numeric(10,2) not null); insert into orders(customer, amount) values ('alice', 12.50), ('bob', 3.00)")
	b.topic(v21Topic)

	s := start(t, "auth:\n  mode: none\n", v21Cluster())
	c := s.client()
	c.http.Timeout = 2 * time.Minute
	tp := &tap{next: http.DefaultTransport}
	c.http.Transport = tp
	r := &ecoRun{t: t, s: s, c: c, tap: tp}
	waitFor(t, "the first reading", 60*time.Second, func() bool {
		var sum summary
		return c.get(r.path("/summary"), &sum) == 200 && sum.Counts.Topics >= 1
	})

	r.v21Listed(b)
	r.v21Rows(b)
	r.v21Drives(b)
	r.v21DatabaseStopped(b)
	r.v21NoLeaks()
}

// v21Listed: the connector made at Connect with its secret is listed, running, its secret masked.
func (r *ecoRun) v21Listed(b *v21Bench) {
	t := r.t
	t.Logf("--- criterion 11: Debezium listed, its secret masked")
	defs := v21Definitions(t)
	var typed []string
	for name, d := range defs {
		if d[0] == "PASSWORD" {
			typed = append(typed, name)
		}
	}
	sort.Strings(typed)
	t.Logf("fact: Debezium %s declares %d settings, those typed PASSWORD are %v; errors.max.retries is %s by default (retries without end), retriable.restart.connector.wait.ms %s",
		"PostgresConnector", len(defs), typed, defs["errors.max.retries"][1], defs["retriable.restart.connector.wait.ms"][1])
	if !slices.Contains(typed, "database.password") {
		t.Fatalf("the plugin does not type database.password PASSWORD: %v", typed)
	}

	status, raw := ecoHTTP(t, "POST", v21Connect+"/connectors", "application/json", map[string]any{"name": v21Name, "config": v21Settings()})
	if status != 201 {
		t.Fatalf("create the connector: %d %s", status, raw)
	}
	waitFor(t, "Koncierge to list the connector running with its task", 120*time.Second, func() bool {
		items, _ := r.connectList("")
		return len(items) == 1 && items[0].Health == "RUNNING" && items[0].TaskStates["RUNNING"] == 1
	})
	items, counts := r.connectList("")
	want := v21Connectors(t)[v21Name]
	states := map[string]int{}
	for _, tk := range want.Status.Tasks {
		states[tk.State]++
	}
	it := items[0]
	if it.Name != v21Name || it.Type != want.Info.Type || it.Type != "source" || it.Class != v21Class || it.State != want.Status.Connector.State || fmt.Sprint(it.TaskStates) != fmt.Sprint(states) || counts["RUNNING"] != 1 {
		t.Errorf("the connector: Koncierge %+v %v, Connect %+v tasks %v", it, counts, want.Status.Connector, states)
	}
	t.Logf("fact: Koncierge lists %s as %s, class %s, state %s, tasks %v, as Connect does", it.Name, it.Type, it.Class, it.State, it.TaskStates)

	// The fields of the plugin, as Koncierge gives them, are those that Connect declares.
	var fields struct {
		Items []struct {
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"items"`
	}
	r.getJSON(r.path("/connect-plugins/eco/"+v21Class+"/fields"), &fields)
	var shown []string
	for _, f := range fields.Items {
		if f.Type == "PASSWORD" {
			shown = append(shown, f.Name)
		}
		if d, ok := defs[f.Name]; !ok || d[0] != f.Type {
			t.Errorf("the field %s: Koncierge says %s, Connect says %v", f.Name, f.Type, d)
		}
	}
	sort.Strings(shown)
	if !slices.Equal(shown, typed) {
		t.Errorf("the settings typed PASSWORD: Koncierge %v, Connect %v", shown, typed)
	}

	// The configuration: that of Connect, but for the password.
	d := r.connectDetail(v21Name)
	cfg := want.Info.Config
	if cfg["database.password"] != v21Secret {
		t.Errorf("Connect does not hold the password that was given (the search for it in Koncierge would prove nothing): %q", cfg["database.password"])
	}
	for k, v := range cfg {
		switch {
		case k == "database.password":
			if d.Config[k] != v14Masked {
				t.Errorf("database.password is %q in Koncierge, wanted %q", d.Config[k], v14Masked)
			}
		case d.Config[k] != v:
			t.Errorf("the setting %s is %q in Koncierge, %q at Connect", k, d.Config[k], v)
		}
	}
	if len(d.Config) != len(cfg) {
		t.Errorf("%d settings in Koncierge, %d at Connect", len(d.Config), len(cfg))
	}
	// Koncierge masks database.password by its name (internal/connect/connect.go, Sensitive); the way by the type
	// that the plugin declares (write.go, maskWith) would give the same answer, and nothing here tells them apart.
	t.Logf("fact: Connect gives database.password in the clear; Koncierge shows %q for it (masked, its name says it; the plugin types it PASSWORD too, but the way by the type alone is not exercised here) and the %d other settings as they are (database.user %q, database.hostname %q, topic.prefix %q)",
		d.Config["database.password"], len(cfg)-1, d.Config["database.user"], d.Config["database.hostname"], d.Config["topic.prefix"])
}

// v21Row is a message of the topic: the row of the table that a Debezium event holds.
type v21Row struct {
	ID       int64
	Customer string
	Amount   string
	Op       string
}

// v21Event reads what a message of the connector holds.
func v21Event(t *testing.T, offset int64, value []byte) v21Row {
	t.Helper()
	var ev struct {
		After struct {
			ID       int64  `json:"id"`
			Customer string `json:"customer"`
			Amount   string `json:"amount"`
		} `json:"after"`
		Op string `json:"op"`
	}
	if err := json.Unmarshal(value, &ev); err != nil {
		t.Fatalf("the message at offset %d is not an event of Debezium: %v\n%.300s", offset, err, value)
	}
	return v21Row{ev.After.ID, ev.After.Customer, ev.After.Amount, ev.Op}
}

// events reads the topic from its start to its end with a client of its own.
func (b *v21Bench) events() []v21Row {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	ends, err := b.adm.ListEndOffsets(ctx, v21Topic)
	if err != nil {
		b.t.Fatal(err)
	}
	end, ok := ends.Lookup(v21Topic, 0)
	if !ok || end.Err != nil {
		b.t.Fatalf("end of %s: %+v", v21Topic, end)
	}
	var out []v21Row
	if end.Offset == 0 {
		return out
	}
	cl, err := kgo.NewClient(kgo.SeedBrokers(v21Broker), kgo.ClientID("recette-eco-v21-read"),
		kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{v21Topic: {0: kgo.NewOffset().AtStart()}}))
	if err != nil {
		b.t.Fatal(err)
	}
	defer cl.Close()
	for ctx.Err() == nil && int64(len(out)) < end.Offset {
		cl.PollFetches(ctx).EachRecord(func(r *kgo.Record) { out = append(out, v21Event(b.t, r.Offset, r.Value)) })
	}
	return out
}

// waitRows waits until every row of Postgres is in the topic (Debezium delivers at least once: a row may be there
// twice) and gives the number of messages that are repeats.
func (b *v21Bench) waitRows(what string) (repeats int) {
	b.t.Helper()
	waitFor(b.t, what, 120*time.Second, func() bool {
		have := map[int64]bool{}
		for _, ev := range b.events() {
			have[ev.ID] = true
		}
		for _, row := range b.rows() {
			if !have[row.ID] {
				return false
			}
		}
		return true
	})
	events := b.events()
	seen := map[int64]bool{}
	for _, ev := range events {
		if seen[ev.ID] {
			repeats++
		}
		seen[ev.ID] = true
	}
	return repeats
}

// rows reads the table from Postgres, sorted by id.
func (b *v21Bench) rows() []v21Row {
	b.t.Helper()
	var out []v21Row
	for _, line := range strings.Split(b.psql("select id||'|'||customer||'|'||amount from orders order by id"), "\n") {
		f := strings.Split(line, "|")
		if len(f) != 3 {
			b.t.Fatalf("a row of Postgres: %q", line)
		}
		id, _ := strconv.ParseInt(f[0], 10, 64)
		out = append(out, v21Row{ID: id, Customer: f[1], Amount: f[2]})
	}
	return out
}

// v21Detail reads the connector through Koncierge for a poll: an answer that is not a 200 is no answer (Connect
// refuses a request for a moment while it rebalances after a change of configuration, and Koncierge says 502).
func (r *ecoRun) v21Detail() (d ecoConnectorDetail, ok bool) {
	r.t.Helper()
	return d, r.c.get(r.path("/connect/eco/"+v21Name), &d) == 200
}

func (r *ecoRun) v21Health() string {
	r.t.Helper()
	d, _ := r.v21Detail()
	return d.Health
}

// v21Summary gives the end offset and the rate of the topic as Koncierge says them.
func (r *ecoRun) v21Summary() (end int64, rate float64) {
	r.t.Helper()
	var out struct {
		Summary struct {
			End  int64   `json:"end"`
			Rate float64 `json:"rate"`
		} `json:"summary"`
	}
	r.getJSON(r.path("/topics/"+v21Topic), &out)
	return out.Summary.End, out.Summary.Rate
}

// v21Rows: the two rows of the table (the snapshot) and rows inserted while Koncierge looks arrive in the topic.
func (r *ecoRun) v21Rows(b *v21Bench) {
	t := r.t
	t.Logf("--- criterion 11: the rows reach the topic, Koncierge sees the topic and its rate")
	b.waitTotal("the two rows of the snapshot in the topic", 2)
	waitFor(t, "Koncierge to list the topic", 60*time.Second, func() bool {
		return r.c.get(r.path("/topics/"+v21Topic), nil) == 200
	})
	// The topic that Connect says the connector writes to.
	waitFor(t, "Koncierge to say the topic of the connector", 90*time.Second, func() bool {
		its, _ := r.connectList("?topic=" + v21Topic)
		return len(its) == 1 && its[0].Name == v21Name
	})
	status, raw := ecoHTTP(t, "GET", v21Connect+"/connectors/"+v21Name+"/topics", "", nil)
	if status != 200 || !strings.Contains(string(raw), `["`+v21Topic+`"]`) {
		t.Errorf("Connect does not say the topic of the connector: %d %s", status, raw)
	}

	// A row every 0.4 s for half a minute, written by psql in the container: the topic grows, and so does its rate.
	const streamed = 60
	var script strings.Builder
	for i := 1; i <= streamed; i++ {
		fmt.Fprintf(&script, "insert into orders(customer, amount) values ('live-%d', %d.50);\n\\! sleep 0.4\n", i, i)
	}
	writer := exec.Command("docker", "exec", "-i", v21Postgres, "psql", "-U", "postgres", "-d", "shop", "-q", "-v", "ON_ERROR_STOP=1")
	writer.Stdin = strings.NewReader(script.String())
	begin := time.Now()
	if err := writer.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the first streamed rows in the topic", 60*time.Second, func() bool { return b.total() >= 6 })
	n0, t0 := b.total(), time.Now()
	var seen float64
	waitFor(t, "Koncierge to give a rate to the topic", 90*time.Second, func() bool {
		_, seen = r.v21Summary()
		return seen > 0
	})
	n1, t1 := b.total(), time.Now()
	oracle := float64(n1-n0) / t1.Sub(t0).Seconds()
	if err := writer.Wait(); err != nil {
		t.Fatalf("the insertions: %v", err)
	}
	// No assertion on the value: the rate that Koncierge gives a topic is the 95th percentile, over the last day, of the
	// rates between two readings of its end offsets, kept up to 300 s (internal/clusters/throughput.go:
	// peak, rateKept), so it is no measure of this half minute and cannot be compared to the oracle. That a rate appears
	// (waited for above) is what the test shows; the oracle is logged for the reader.
	t.Logf("fact: %d rows inserted one every 0.4 s (%v): Koncierge gives the topic a rate of %.2f messages/s once it has two readings (a 95th percentile over the day, not compared), the end offsets of Kafka moved %.2f messages/s over the %v before", streamed, time.Since(begin).Round(time.Second), seen, oracle, t1.Sub(t0).Round(time.Second))

	// What reached the topic is the table: the same rows, the first two read by the snapshot, the others streamed.
	want := b.rows()
	b.waitTotal("every row in the topic", int64(len(want)))
	waitFor(t, "Koncierge to say the end of the topic", 60*time.Second, func() bool {
		end, _ := r.v21Summary()
		return end == int64(len(want))
	})
	msgs := r.messages(v21Topic, 0, "")
	if len(msgs) != len(want) {
		t.Fatalf("Koncierge reads %d messages, Postgres holds %d rows", len(msgs), len(want))
	}
	ops := map[string]int{}
	for i, m := range msgs {
		got := v21Event(t, m.Offset, []byte(m.Value.Text))
		ops[got.Op]++
		if got.ID != want[i].ID || got.Customer != want[i].Customer || got.Amount != want[i].Amount {
			t.Errorf("message %d: %+v, Postgres has %+v", i, got, want[i])
		}
	}
	t.Logf("fact: the %d messages that Koncierge reads are the %d rows of Postgres in order (operations %v: r is the snapshot, c a row inserted); the topic ends at %d", len(msgs), len(want), ops, int64(len(want)))
}

// v21Drives pauses, resumes and restarts the connector by the actions, and reads the state back at Connect.
func (r *ecoRun) v21Drives(b *v21Bench) {
	t := r.t
	t.Logf("--- criterion 11: pause, resume, restart")
	waitState := func(what, state string) {
		t.Helper()
		waitFor(t, what, 90*time.Second, func() bool {
			conn, task, _ := v21States(t)
			return conn == state && task == state
		})
	}
	act := func(kind string, extra action) {
		t.Helper()
		a := action{"kind": kind, "connect": "eco", "connector": v21Name}
		for k, v := range extra {
			a[k] = v
		}
		r.apply(a)
	}
	rows := b.total()
	act("connector.pause", nil)
	waitState("the connector paused at Connect", "PAUSED")
	waitFor(t, "Koncierge to show the connector paused", 60*time.Second, func() bool { return r.v21Health() == "PAUSED" })
	b.insert("while-paused")
	time.Sleep(8 * time.Second)
	if got := b.total(); got != rows {
		t.Errorf("the topic grew from %d to %d during the pause", rows, got)
	}
	act("connector.resume", nil)
	waitState("the connector running again at Connect", "RUNNING")
	b.waitRows("the row inserted during the pause in the topic")
	waitFor(t, "Koncierge to show the connector running", 60*time.Second, func() bool { return r.v21Health() == "RUNNING" })
	t.Logf("fact: connector.pause was read back at Connect as PAUSED/PAUSED, the row inserted during it stayed out of the topic for 8 s and arrived after connector.resume (RUNNING/RUNNING)")

	// The connector is RUNNING before the restart, so that state alone would be read the same without one: what proves
	// it is the connection of Postgres that streams the slot, which the task closes and opens again.
	streaming := b.replication()
	if streaming == "" {
		t.Fatalf("no connection of Postgres streams the logical slot before connector.restart (pg_replication_slots joined to pg_stat_replication gave nothing): Debezium is not streaming")
	}
	act("connector.restart", action{"include_tasks": true})
	v21Poll(t, "the connection that streams the slot to be a new one after connector.restart", 90*time.Second, func() (bool, string) {
		now := b.replication()
		return now != "" && now != streaming, fmt.Sprintf("pid|backend_start of the connection that streams the slot: %q before the restart, %q now", streaming, now)
	})
	renewed := b.replication()
	waitState("the connector running after its restart", "RUNNING")
	b.insert("after-restart")
	b.waitRows("the row inserted after the restart in the topic")
	waitFor(t, "Koncierge to show the connector running", 60*time.Second, func() bool { return r.v21Health() == "RUNNING" })
	t.Logf("fact: connector.restart with its tasks: the connection of Postgres that streams the slot went from %q to %q (a new connection, so the task really restarted), the connector and its task are RUNNING at Connect again, and the row inserted after it arrived", streaming, renewed)
}

// v21DatabaseStopped stops Postgres: what Connect says with its default settings, then a task that fails.
func (r *ecoRun) v21DatabaseStopped(b *v21Bench) {
	t := r.t
	t.Logf("--- criterion 11: the database stopped")

	// The default settings: Debezium retries without end, the task stays RUNNING.
	v21Docker(t, "", "stop", v21Postgres)
	seen := map[string]int{}
	end := time.Now().Add(40 * time.Second)
	for time.Now().Before(end) {
		conn, task, _ := v21States(t)
		seen[conn+"/"+task]++
		time.Sleep(3 * time.Second)
	}
	d := r.connectDetail(v21Name)
	t.Logf("fact: Postgres stopped, errors.max.retries at its default (-1): Connect said (connector/task, samples every 3 s for 40 s) %v; Koncierge says %s with tasks %v", seen, d.Health, d.TaskStates)
	conn, task, _ := v21States(t)
	if d.Health != conn && d.Health != task || d.Health == "" {
		t.Errorf("Koncierge says %s, Connect says connector %s, task %s", d.Health, conn, task)
	}
	v21Docker(t, "", "start", v21Postgres)
	waitFor(t, "Postgres to answer", 120*time.Second, func() bool {
		return exec.Command("docker", "exec", v21Postgres, "pg_isready", "-U", "postgres", "-d", "shop").Run() == nil
	})
	before := time.Now()
	b.insert("after-the-first-stop")
	repeats := b.waitRows("the row of the first stop in the topic")
	t.Logf("fact: with the default settings the task, still RUNNING, went back to the database by itself and the row inserted %v after Postgres was started again reached the topic, nothing was restarted; the topic then holds %d messages for %d rows (%d repeated: Debezium delivers at least once, what Connect had not yet committed before the connection was lost is sent again)", time.Since(before).Round(time.Second), b.total(), len(b.rows()), repeats)

	// With errors.max.retries=0 the first connection error ends the task.
	cfg := v21Connectors(t)[v21Name].Info.Config
	cfg["errors.max.retries"] = "0"
	beforePut := b.replication()
	if beforePut == "" {
		t.Fatalf("no connection of Postgres streams the logical slot before the PUT of errors.max.retries (pg_replication_slots joined to pg_stat_replication gave nothing), the restart of the task could not be told")
	}
	if status, raw := ecoHTTP(t, "PUT", v21Connect+"/connectors/"+v21Name+"/config", "application/json", cfg); status != 200 {
		t.Fatalf("set errors.max.retries: %d %s", status, raw)
	}
	// The states that Connect gives right after the PUT are those from before it (RUNNING), and the task restarts with
	// the new configuration for a moment: the database must not be stopped before that is over, or the task would fail
	// on its start and not on the setting. The task is over its restart when its connection to Postgres is a new one and
	// a row inserted after the PUT reaches the topic.
	v21Poll(t, "the task to have restarted with errors.max.retries=0 (a new connection that streams the slot)", 90*time.Second, func() (bool, string) {
		now := b.replication()
		return now != "" && now != beforePut, fmt.Sprintf("pid|backend_start of the connection that streams the slot: %q before the PUT, %q now", beforePut, now)
	})
	b.insert("after-the-put")
	b.waitRows("the row inserted after the PUT of errors.max.retries=0 in the topic (the task restarted with it)")
	waitFor(t, "the connector running with errors.max.retries=0", 90*time.Second, func() bool {
		conn, task, _ := v21States(t)
		return conn == "RUNNING" && task == "RUNNING"
	})
	waitFor(t, "Koncierge to show the connector running", 60*time.Second, func() bool { return r.v21Health() == "RUNNING" })
	begin := time.Now()
	v21Docker(t, "", "stop", v21Postgres)
	v21Poll(t, "Connect to fail the task after the database was stopped", 120*time.Second, func() (bool, string) {
		conn, task, _ := v21States(t)
		return task == "FAILED", fmt.Sprintf("connector %s, task %q", conn, task)
	})
	conn, task, trace := v21States(t)
	// The trace names the error of the connection, whatever the driver says first.
	var named []string
	for _, marker := range []string{"PSQLException", "Connection refused", "terminating connection", "connection attempt failed", "Broken pipe", "I/O error"} {
		if strings.Contains(trace, marker) {
			named = append(named, marker)
		}
	}
	t.Logf("fact: Postgres stopped with errors.max.retries=0, the task having restarted with it: the task is FAILED at Connect %v after the stop was ordered (docker stop included), the connector itself staying %s; the trace starts %q and names the error of the connection %v", time.Since(begin).Round(100*time.Millisecond), conn, strings.SplitN(trace, "\n", 2)[0], named)
	if trace == "" {
		t.Errorf("Connect gives no trace for the task that failed")
	} else if len(named) == 0 {
		t.Errorf("the trace of the task FAILED names no error of the connection to the database (PSQLException, Connection refused, terminating connection, connection attempt failed, Broken pipe, I/O error), so the failure may not come from the stopped database: %.600s", trace)
	}

	waitFor(t, "Koncierge to show the task failed", 90*time.Second, func() bool {
		d, ok := r.v21Detail()
		return ok && len(d.Tasks) == 1 && d.Tasks[0].State == "FAILED" && d.Health == "FAILED"
	})
	d = r.connectDetail(v21Name)
	if first := strings.SplitN(trace, "\n", 2)[0]; !strings.Contains(d.Tasks[0].Trace, first) {
		t.Errorf("the trace of Koncierge does not say what Connect says (%q): %.400s", first, d.Tasks[0].Trace)
	}
	if items, counts := r.connectList("?state=FAILED"); len(items) != 1 || items[0].Name != v21Name || counts["FAILED"] != 1 {
		t.Errorf("the failed connectors: %+v %v", items, counts)
	}
	waitFor(t, "the problem connector_failed", 90*time.Second, func() bool { return r.issueOf("connector_failed", "eco/"+v21Name) != nil })
	iss := r.issueOf("connector_failed", "eco/"+v21Name)
	if iss.Counts.FailedTasks != 1 || !strings.Contains(iss.Detail, strings.SplitN(trace, "\n", 2)[0]) {
		t.Errorf("the problem: %+v", iss)
	}
	t.Logf("fact: Koncierge says the connector %s (health FAILED, the task FAILED with the trace of Connect) and the problem connector_failed (%s): %.160s", d.State, iss.Severity, iss.Detail)

	// The database is back, the task is restarted by Koncierge.
	v21Docker(t, "", "start", v21Postgres)
	waitFor(t, "Postgres to answer", 120*time.Second, func() bool {
		return exec.Command("docker", "exec", v21Postgres, "pg_isready", "-U", "postgres", "-d", "shop").Run() == nil
	})
	r.apply(action{"kind": "task.restart", "connect": "eco", "connector": v21Name, "task": 0})
	waitFor(t, "the task running again at Connect", 90*time.Second, func() bool {
		conn, task, _ := v21States(t)
		return conn == "RUNNING" && task == "RUNNING"
	})
	waitFor(t, "Koncierge to show the connector running", 60*time.Second, func() bool { return r.v21Health() == "RUNNING" })
	waitFor(t, "the problem to be over", 90*time.Second, func() bool { return r.issueOf("connector_failed", "eco/"+v21Name) == nil })
	b.insert("after-the-failure")
	repeats = b.waitRows("the row inserted after the restart of the task")
	t.Logf("fact: Postgres started again and the task restarted by task.restart: RUNNING at Connect and in Koncierge, the problem over, the row inserted after it in the topic, every row of the table (%d) in the topic, which holds %d messages (%d repeated)", len(b.rows()), b.total(), repeats)
}

// v21NoLeaks: the password is in no answer, no entry of the audit trail, no file, no line of the log.
func (r *ecoRun) v21NoLeaks() {
	t := r.t
	t.Logf("--- criterion 11: the password nowhere")
	var trail []struct {
		Action  string          `json:"action"`
		Target  string          `json:"target"`
		Details json.RawMessage `json:"details"`
	}
	r.getJSON("/api/v1/audit?cluster=eco&limit=500", &trail)
	seen := map[string]int{}
	for _, e := range trail {
		seen[e.Action]++
		if strings.Contains(string(e.Details), v21Secret) || strings.Contains(e.Target, v21Secret) {
			t.Errorf("the password is in the audit entry %s", e.Action)
		}
	}
	t.Logf("fact: the audit trail holds %d entries: %v", len(trail), seen)
	for _, a := range []string{"action.connector.pause", "action.connector.resume", "action.connector.restart", "action.task.restart"} {
		if seen[a] < 1 {
			t.Errorf("the audit trail holds no entry %s", a)
		}
	}
	for _, path := range []string{r.path("/connect"), r.path("/connect/eco/" + v21Name), r.path("/issues"), r.path("/events?limit=500"), r.path("/connect-plugins/eco/" + v21Class + "/fields"), "/api/v1/alerts"} {
		r.getJSON(path, nil)
	}
	r.tap.mu.Lock()
	for _, resp := range r.tap.seen {
		if bytes.Contains(resp.body, []byte(v21Secret)) {
			t.Errorf("the password is in the answer to %s %s", resp.method, resp.path)
		}
	}
	t.Logf("fact: %d responses of the API read", len(r.tap.seen))
	r.tap.mu.Unlock()

	r.s.cmd.Process.Kill()
	r.s.cmd.Wait()
	hits, files, size := scanFor(r.s.dataDir, []string{v21Secret})
	t.Logf("fact: %d files of the data directory read (%d bytes)", files, size)
	if files == 0 {
		t.Errorf("no file in the data directory %s", r.s.dataDir)
	}
	if len(hits) > 0 {
		t.Errorf("the password is in the files: %v", hits)
	}
	if strings.Contains(r.s.log.String(), v21Secret) {
		t.Errorf("the password is in the log of Koncierge")
	}
	t.Logf("fact: %d bytes of log read", r.s.log.Len())
	probe := t.TempDir()
	os.WriteFile(filepath.Join(probe, "x-wal"), []byte("..."+v21Secret+"..."), 0o600)
	if hits, _, _ := scanFor(probe, []string{v21Secret}); len(hits) != 1 {
		t.Errorf("the search of the files does not find a password that is there: %v", hits)
	}
}
