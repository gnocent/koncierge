//go:build bench

package recette

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// Criterion 5 of the v15 on a real connector with secrets in its settings: MirrorSourceConnector, which
// the image of Kafka holds (connect-mirror), made, read and changed by Koncierge on the mini-bench
// banc-consoles/eco. Its connection to the source cluster is given by prefixed settings
// (source.cluster.ssl.key.password, source.cluster.sasl.jaas.config) that its definition does not list: no
// type PASSWORD tells Koncierge that they are secrets, only their name. The oracles are Connect (its
// configuration, its validation, its state) and Kafka (the topic that the connector writes). The facts that
// the run finds out are logged as "fact: ..." lines.

const (
	v15MirrorClass = "org.apache.kafka.connect.mirror.MirrorSourceConnector"

	v15SecretKey    = "Mirror-Key-4f81c2"
	v15SecretKey2   = "Mirror-Key-Again-93d0aa"
	v15SecretJaas   = "Mirror-Jaas-6e17b5"
	v15SecretBad    = "Mirror-Bad-b20e7d"
	v15SecretInvald = "Mirror-Invalid-1c5f08"
)

// v15Validate asks Connect to validate a configuration of a plugin, and gives the errors by field, sorted.
func v15Validate(t *testing.T, class string, cfg map[string]string) []string {
	t.Helper()
	status, raw := ecoHTTP(t, "PUT", ecoConnect+"/connector-plugins/"+class+"/config/validate", "application/json", cfg)
	var out struct {
		Configs []struct {
			Value struct {
				Name   string   `json:"name"`
				Errors []string `json:"errors"`
			} `json:"value"`
		} `json:"configs"`
	}
	if status != 200 || json.Unmarshal(raw, &out) != nil {
		t.Fatalf("validation at Connect: %d %s", status, raw)
	}
	var fields []string
	for _, c := range out.Configs {
		if len(c.Value.Errors) > 0 {
			fields = append(fields, c.Value.Name+": "+strings.Join(c.Value.Errors, "; "))
		}
	}
	slices.Sort(fields)
	return fields
}

// v15MirrorSettings is the configuration of a mirror of a topic from the Kafka of the bench to itself
// (another alias), with the two secrets of the connection to the source.
func v15MirrorSettings(topic, alias, key, jaas string) map[string]string {
	return map[string]string{
		"source.cluster.alias": alias, "target.cluster.alias": alias + "-t",
		"source.cluster.bootstrap.servers": "kafka-eco:9092", "target.cluster.bootstrap.servers": "kafka-eco:9092",
		"source.cluster.ssl.key.password": key,
		"source.cluster.sasl.jaas.config": `org.apache.kafka.common.security.plain.PlainLoginModule required username="mirror" password="` + jaas + `";`,
		"topics":                          topic, "replication.factor": "1", "refresh.topics.interval.seconds": "5",
		"sync.topic.configs.enabled": "false", "sync.topic.acls.enabled": "false", "tasks.max": "1",
		"offset-syncs.topic.replication.factor": "1",
		"key.converter":                         "org.apache.kafka.connect.converters.ByteArrayConverter",
		"value.converter":                       "org.apache.kafka.connect.converters.ByteArrayConverter",
	}
}

// TestEcosystemMirrorSourceOfTheV15 plays C16.1, see the file's comment.
func TestEcosystemMirrorSourceOfTheV15(t *testing.T) {
	b := ecoUp(t)
	t.Logf("fact: image %s, Connect %s", b.image, ecoConnectVersion(t))
	b.topic("v15-mm-src", 1)
	var written []string
	for i := range 5 {
		v := fmt.Sprintf("mirror-%d", i)
		written = append(written, v)
		if err := b.prod.ProduceSync(context.Background(), &kgo.Record{Topic: "v15-mm-src", Partition: 0, Key: []byte("k"), Value: []byte(v)}).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}

	s := start(t, "auth:\n  mode: none\n", ecoCluster("eco", "{enabled: true}"))
	c := s.client()
	c.http.Timeout = 2 * time.Minute
	tp := &tap{next: http.DefaultTransport}
	c.http.Transport = tp
	r := &ecoRun{t: t, b: b, s: s, c: c, tap: tp, image: b.image}
	waitFor(t, "the first reading", 60*time.Second, func() bool {
		var sum summary
		return c.get(r.path("/summary"), &sum) == 200 && sum.Counts.Topics >= 1
	})

	r.mirrorKnown()
	r.mirrorWritten(written)
	r.mirrorFails()
	r.mirrorNoLeaks([]string{v15SecretKey, v15SecretKey2, v15SecretJaas, v15SecretBad, v15SecretInvald})
}

// mirrorKnown: Connect has the plugin on its path, Koncierge lists it.
func (r *ecoRun) mirrorKnown() {
	t := r.t
	t.Logf("--- C16.1: MirrorSourceConnector known")
	status, raw := ecoHTTP(t, "GET", ecoConnect+"/connector-plugins", "", nil)
	if status != 200 || !strings.Contains(string(raw), v15MirrorClass) {
		t.Fatalf("Connect does not list %s (plugin.path): %d %s", v15MirrorClass, status, raw)
	}
	var plugins struct {
		Items []struct {
			Class string `json:"class"`
		} `json:"items"`
	}
	r.getJSON(r.path("/connect-plugins/eco"), &plugins)
	found := false
	for _, p := range plugins.Items {
		found = found || p.Class == v15MirrorClass
	}
	if !found {
		t.Errorf("Koncierge does not list %s among %d plugins", v15MirrorClass, len(plugins.Items))
	}
	var fields struct {
		Items []struct {
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"items"`
	}
	r.getJSON(r.path("/connect-plugins/eco/"+v15MirrorClass+"/fields"), &fields)
	typed := []string{}
	for _, f := range fields.Items {
		if f.Type == "PASSWORD" {
			typed = append(typed, f.Name)
		}
	}
	t.Logf("fact: Connect and Koncierge list %s (the jar connect-mirror of the image is on the path of the plugins); its definition has %d settings, those typed PASSWORD are %v: source.cluster.ssl.key.password and source.cluster.sasl.jaas.config are not among them, only their name says that they are secrets", v15MirrorClass, len(fields.Items), typed)
}

// mirrorWritten: created, read, changed, with the two secrets.
func (r *ecoRun) mirrorWritten(written []string) {
	t, b := r.t, r.b
	t.Logf("--- C16.1: MirrorSourceConnector created, read, changed")
	const name = "v15-mirror"
	settings := v15MirrorSettings("v15-mm-src", "mm", v15SecretKey, v15SecretJaas)
	create := action{"kind": "connector.create", "connect": "eco", "connector": name, "plugin": v15MirrorClass, "settings": settings}

	// A configuration with an error: told by field, as Connect tells it; the secrets in it are nowhere.
	bad := v15MirrorSettings("v15-mm-src", "mm", v15SecretInvald, v15SecretInvald)
	bad["replication.factor"] = "many"
	delete(bad, "source.cluster.alias")
	status, p := r.plan("eco", action{"kind": "connector.create", "connect": "eco", "connector": "v15-bad", "plugin": v15MirrorClass, "settings": bad})
	var fields []string
	for _, n := range p.Blockers {
		if n.Code != "invalid_setting" {
			t.Errorf("a configuration with errors is blocked by %s: %s", n.Code, n.Detail)
		}
		fields = append(fields, n.Detail)
	}
	slices.Sort(fields)
	oracleCfg := map[string]string{"connector.class": v15MirrorClass, "name": "v15-bad"}
	for k, v := range bad {
		oracleCfg[k] = v
	}
	oracle := v15Validate(t, v15MirrorClass, oracleCfg)
	if status != 200 || len(fields) == 0 || !slices.Equal(fields, oracle) {
		t.Errorf("a configuration with errors: %d, Koncierge says %q, Connect says %q", status, fields, oracle)
	}
	if raw, _ := json.Marshal(p); strings.Contains(string(raw), v15SecretInvald) {
		t.Errorf("the plan of a configuration with errors holds a secret: %s", raw)
	}
	t.Logf("fact: a mirror with replication.factor=many and no source alias is blocked by field, as Connect validates it: %q", fields)

	// The one that is right: nothing blocks it, Connect validates it without error.
	good := map[string]string{"connector.class": v15MirrorClass, "name": name}
	for k, v := range settings {
		good[k] = v
	}
	if errs := v15Validate(t, v15MirrorClass, good); len(errs) != 0 {
		t.Fatalf("Connect finds errors in the configuration of the mirror: %q", errs)
	}
	p, _ = r.apply(create)
	if raw, _ := json.Marshal(p); strings.Contains(string(raw), v15SecretKey) || strings.Contains(string(raw), v15SecretJaas) || !strings.Contains(string(raw), v14Masked) {
		t.Errorf("what the plan of the creation says of the secrets: %s", raw)
	}
	v14Running(t, name)
	cfg, _ := v14Config(t, name)
	if cfg["source.cluster.ssl.key.password"] != v15SecretKey || !strings.Contains(cfg["source.cluster.sasl.jaas.config"], v15SecretJaas) {
		t.Errorf("Connect does not hold the secrets of the creation: %v", cfg)
	}
	mirrored := "mm." + "v15-mm-src"
	waitFor(t, "the mirror to copy the five messages", 120*time.Second, func() bool { return b.total(mirrored) == 5 })
	var got []string
	for _, rec := range b.fetch(mirrored, 0) {
		got = append(got, string(rec.Value))
	}
	if !slices.Equal(got, written) {
		t.Errorf("the mirror made by Koncierge copied %q, the source holds %q", got, written)
	}
	waitFor(t, "Koncierge to list the connector", 60*time.Second, func() bool {
		items, _ := r.connectList("")
		return len(items) == 1 && items[0].Name == name && items[0].Health == "RUNNING"
	})
	d := r.connectDetail(name)
	for k, v := range settings {
		want := v
		if ecoSensitive(k) {
			want = v14Masked
		}
		if d.Config[k] != want {
			t.Errorf("Koncierge gives %s = %q, wanted %q", k, d.Config[k], want)
		}
	}
	t.Logf("fact: connector.create made %s (MirrorSource) with the secrets in source.cluster.ssl.key.password and source.cluster.sasl.jaas.config: Connect holds them in the clear and copied the five messages of v15-mm-src into %s; Koncierge shows %q for both", name, mirrored, v14Masked)

	// A setting changed while the secrets come back masked: the secrets at Connect are the same.
	sent := map[string]string{}
	for k, v := range d.Config {
		sent[k] = v
	}
	sent["refresh.topics.interval.seconds"] = "7"
	p, _ = r.apply(action{"kind": "connector.config", "connect": "eco", "connector": name, "settings": sent})
	var after struct {
		Changes []struct {
			Key    string `json:"key"`
			Kind   string `json:"kind"`
			Secret bool   `json:"secret"`
		} `json:"changes"`
	}
	if err := json.Unmarshal(p.After, &after); err != nil || len(after.Changes) != 1 || after.Changes[0].Key != "refresh.topics.interval.seconds" || after.Changes[0].Secret {
		t.Errorf("the changes that the plan shows when the secrets are sent back masked: %s (%v)", p.After, err)
	}
	cfg, _ = v14Config(t, name)
	if cfg["source.cluster.ssl.key.password"] != v15SecretKey || !strings.Contains(cfg["source.cluster.sasl.jaas.config"], v15SecretJaas) || cfg["refresh.topics.interval.seconds"] != "7" {
		t.Errorf("after the change, Connect holds %v", cfg)
	}
	v14Running(t, name)
	t.Logf("fact: connector.config with the two secrets sent back as %s: the only change is refresh.topics.interval.seconds, the secrets at Connect are those of the creation", v14Masked)

	// A secret entered again.
	sent["source.cluster.ssl.key.password"] = v15SecretKey2
	p, _ = r.apply(action{"kind": "connector.config", "connect": "eco", "connector": name, "settings": sent})
	after.Changes = nil
	json.Unmarshal(p.After, &after)
	if len(after.Changes) != 1 || after.Changes[0].Key != "source.cluster.ssl.key.password" || !after.Changes[0].Secret {
		t.Errorf("the changes that the plan shows of a secret entered again: %s", p.After)
	}
	if raw, _ := json.Marshal(p); strings.Contains(string(raw), v15SecretKey2) || strings.Contains(string(raw), v15SecretKey) {
		t.Errorf("the plan of a change of secret holds a secret: %s", raw)
	}
	cfg, _ = v14Config(t, name)
	if cfg["source.cluster.ssl.key.password"] != v15SecretKey2 || !strings.Contains(cfg["source.cluster.sasl.jaas.config"], v15SecretJaas) {
		t.Errorf("after the secret was entered again, Connect holds %v", cfg)
	}
	v14Running(t, name)

	// Masked in part: refused.
	for _, piece := range []string{"pre-" + v14Masked, v14Masked + "-x"} {
		sent["source.cluster.sasl.jaas.config"] = piece
		status, raw := r.c.do("POST", "/api/v1/clusters/eco/actions/plan", action{"kind": "connector.config", "connect": "eco", "connector": name, "settings": sent})
		if status != 400 || v14ErrorCode(raw) != "masked_value" {
			t.Errorf("a masked value changed in part (%q): %d %s", piece, status, raw)
		}
	}
	if cfg, _ = v14Config(t, name); !strings.Contains(cfg["source.cluster.sasl.jaas.config"], v15SecretJaas) {
		t.Errorf("a masked value changed in part touched the secret: %v", cfg)
	}
	t.Logf("fact: a secret entered again is a change shown masked on both sides, Connect holds the new one; the jaas setting sent as %q or %q is refused (masked_value)", "pre-"+v14Masked, v14Masked+"-x")
}

// mirrorFails: a mirror whose source does not answer fails at Connect; what Koncierge shows of the failure
// (the trace, the problem, the events) holds no secret.
func (r *ecoRun) mirrorFails() {
	t := r.t
	t.Logf("--- C16.1: a mirror that fails")
	const name = "v15-mirror-bad"
	settings := v15MirrorSettings("v15-mm-src", "bad", v15SecretBad, v15SecretBad)
	settings["source.cluster.bootstrap.servers"] = "nowhere.invalid:9092"
	r.apply(action{"kind": "connector.create", "connect": "eco", "connector": name, "plugin": v15MirrorClass, "settings": settings})
	failed := func() bool {
		cn, ok := ecoConnectors(t)[name]
		if !ok {
			return false
		}
		if cn.Status.Connector.State == "FAILED" {
			return true
		}
		for _, tk := range cn.Status.Tasks {
			if tk.State == "FAILED" {
				return true
			}
		}
		return false
	}
	waitFor(t, "Connect to fail the mirror of an unknown source", 4*time.Minute, failed)
	waitFor(t, "Koncierge to show the failure", 90*time.Second, func() bool {
		d, ok := r.mirrorDetail(name)
		return ok && d.State == "FAILED"
	})
	d, _ := r.mirrorDetail(name)
	trace := d.Trace
	cn := ecoConnectors(t)[name]
	_, rawStatus := ecoHTTP(t, "GET", ecoConnect+"/connectors/"+name+"/status", "", nil)
	if d.Trace == "" || strings.Contains(string(rawStatus), v15SecretBad) || strings.Contains(trace, v15SecretBad) {
		t.Errorf("the trace of the failure: %d bytes at Koncierge; the secret is in the one of Connect: %v", len(trace), strings.Contains(string(rawStatus), v15SecretBad))
	}
	t.Logf("fact: the mirror of a source that does not answer: Connect says connector %s, tasks [%s] (its trace has %d bytes, the secret is not in it); Koncierge says %s, health %s, %d bytes of trace",
		cn.Status.Connector.State, taskStates(cn.Status.Tasks), len(rawStatus), d.State, d.Health, len(trace))
	var issues struct {
		Items []ecoIssue `json:"items"`
	}
	r.getJSON(r.path("/issues"), &issues)
	r.getJSON(r.path("/events?limit=500"), nil)
}

// mirrorDetail is the detail of a connector with the trace of its own failure, which connectDetail does not read.
// Koncierge serves its last reading of Connect: a 404 says that the connector is not in it yet (ok false), any other
// status but 200 is fatal.
func (r *ecoRun) mirrorDetail(name string) (d struct {
	ecoConnectorDetail
	Trace string `json:"trace"`
}, ok bool) {
	r.t.Helper()
	switch status := r.c.get(r.path("/connect/eco/"+name), &d); status {
	case 200:
		return d, true
	case 404:
		return d, false
	default:
		r.t.Fatalf("GET /connect/eco/%s: %d", name, status)
	}
	return d, false
}

func taskStates(tasks []struct {
	ID    int    `json:"id"`
	State string `json:"state"`
	Trace string `json:"trace"`
}) string {
	var out []string
	for _, tk := range tasks {
		out = append(out, fmt.Sprintf("%d:%s", tk.ID, tk.State))
	}
	return strings.Join(out, " ")
}

// mirrorNoLeaks: no secret in an answer, in the data directory (the SQLite database and its journal
// included), in the log of Koncierge, in the audit.
func (r *ecoRun) mirrorNoLeaks(secrets []string) {
	t := r.t
	t.Logf("--- C16.1: no secret anywhere, the audit")
	var trail []struct {
		Action  string          `json:"action"`
		Details json.RawMessage `json:"details"`
	}
	r.getJSON("/api/v1/audit?cluster=eco&limit=500", &trail)
	seen := map[string]int{}
	for _, e := range trail {
		seen[e.Action]++
		for _, secret := range secrets {
			if bytes.Contains(e.Details, []byte(secret)) {
				t.Errorf("a secret is in the audit entry %s: %s", e.Action, e.Details)
			}
		}
	}
	if seen["action.connector.create"] != 2 || seen["action.connector.config"] != 2 {
		t.Errorf("the audit holds %v", seen)
	}
	t.Logf("fact: the audit holds %d entries: %v", len(trail), seen)
	for _, path := range []string{r.path("/connect"), r.path("/connect/eco/v15-mirror"), r.path("/connect/eco/v15-mirror-bad"), r.path("/issues"), r.path("/events?limit=500"), "/api/v1/alerts"} {
		r.getJSON(path, nil)
	}
	r.tap.mu.Lock()
	for _, resp := range r.tap.seen {
		for _, secret := range secrets {
			if bytes.Contains(resp.body, []byte(secret)) {
				t.Errorf("a secret is in the answer to %s %s", resp.method, resp.path)
			}
		}
	}
	t.Logf("fact: %d responses of the API read", len(r.tap.seen))
	r.tap.mu.Unlock()

	// Connect itself: where does it write them? (For the record, it is not Koncierge.)
	out, _ := exec.Command("docker", "logs", "connect-eco").CombinedOutput()
	for _, secret := range secrets {
		t.Logf("fact: the log of Connect itself holds %q %d times", secret[:strings.LastIndex(secret, "-")], strings.Count(string(out), secret))
	}

	// The files and the log, with Koncierge stopped.
	r.s.cmd.Process.Kill()
	r.s.cmd.Wait()
	hits, files, size := scanFor(r.s.dataDir, secrets)
	t.Logf("fact: %d files of the data directory read (%d bytes)", files, size)
	if files == 0 {
		t.Errorf("no file in the data directory %s", r.s.dataDir)
	}
	if len(hits) > 0 {
		t.Errorf("secrets in the files: %v", hits)
	}
	logged := r.s.log.String()
	for _, secret := range secrets {
		if strings.Contains(logged, secret) {
			t.Errorf("a secret is in the log of Koncierge")
		}
	}
	t.Logf("fact: %d bytes of log read", len(logged))
}
