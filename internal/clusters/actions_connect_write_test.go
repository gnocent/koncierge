package clusters

import (
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/connect"
	connectfake "koncierge/internal/connect/fake"
)

// Secrets that nothing may show, whichever way they come out.
const (
	typedSecret = "t-9f3a-typed-secret-do-not-leak"
	typedKey    = "k-77c1-api-key-do-not-leak"
	urlSecret   = "u-51d0-url-pass-do-not-leak"
)

func fileSourceBody(name string, settings map[string]string) actionBody {
	b := connectBody(actConnectorCreate, name)
	b.Plugin = "org.apache.kafka.connect.file.FileStreamSourceConnector"
	b.Settings = map[string]string{"file": "/tmp/in.txt", "topic": "lines"}
	for k, v := range settings {
		b.Settings[k] = v
	}
	return b
}

// jdbcSinkBody makes a sink with the typed secrets: a password by its name, a key typed PASSWORD by
// the plugin whose name does not say so, and an address with credentials.
func jdbcSinkBody(name string) actionBody {
	b := connectBody(actConnectorCreate, name)
	b.Plugin = "x.VaultSinkConnector"
	b.Settings = map[string]string{
		"topics": "orders", "api.key": typedKey, "connection.password": typedSecret,
		"endpoint": "https://svc:" + urlSecret + "@vault.internal/v1",
	}
	return b
}

func vaultPlugin() connectfake.Plugin {
	return connectfake.Plugin{Class: "x.VaultSinkConnector", Type: "sink", Fields: []connectfake.Field{
		{Name: "api.key", Type: "PASSWORD"}, {Name: "endpoint", Type: "STRING"}, {Name: "topics", Type: "LIST"},
	}}
}

// rawPlan gives the plan as the API sends it, to look for what it must not say.
func (r *rig) rawPlan(body actionBody) string {
	r.t.Helper()
	status, out := r.post("/api/v1/clusters/demo/actions/plan", body)
	if status != 200 {
		r.t.Fatalf("plan %s: %d %s", body.Kind, status, out)
	}
	return string(out)
}

func noSecret(t *testing.T, where, text string, secrets ...string) {
	t.Helper()
	for _, s := range secrets {
		if strings.Contains(text, s) {
			t.Errorf("%s holds %q: %s", where, s, text)
		}
	}
}

// The journal gives the settings of a deleted connector masked: made again from there, the mask is not taken for a secret.
func TestAConnectorIsNotCreatedWithAMask(t *testing.T) {
	f := connectfake.Demo()
	f.AddPlugin(vaultPlugin())
	r := connectActing(t, f)
	for key, value := range map[string]string{"connection.password": connect.Masked, "endpoint": "https://svc:" + connect.Masked + "@vault.internal/v1"} {
		body := jdbcSinkBody("vault-sink")
		body.Settings[key] = value
		status, out := r.post("/api/v1/clusters/demo/actions/plan", body)
		if status != 400 || !strings.Contains(string(out), "masked_secret") || !strings.Contains(string(out), key) {
			t.Errorf("%s: %d %s", key, status, out)
		}
	}
	if _, _, ok := f.State("vault-sink"); ok {
		t.Error("it was created")
	}
}

func TestAConnectorIsCreatedThroughAPreviewThatHoldsNoSecret(t *testing.T) {
	f := connectfake.Demo()
	f.AddPlugin(vaultPlugin())
	r := connectActing(t, f)
	body := jdbcSinkBody("vault-sink")

	raw := r.rawPlan(body)
	noSecret(t, "the plan", raw, typedSecret, typedKey, urlSecret)
	var p planIn
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Blockers) != 0 || p.Destructive || p.Reversible || p.Target != "main/vault-sink" || p.Fingerprint == "" {
		t.Fatalf("plan: %+v", p)
	}
	var after configView
	if err := json.Unmarshal(p.After, &after); err != nil {
		t.Fatal(err)
	}
	// The three secrets show masked, the rest as it is; the connector class is the plugin.
	if after.Plugin != body.Plugin || after.Type != "sink" || after.Settings["topics"] != "orders" || after.Settings["connector.class"] != body.Plugin ||
		after.Settings["api.key"] != "********" || after.Settings["connection.password"] != "********" || after.Settings["endpoint"] != "https://svc:********@vault.internal/v1" {
		t.Errorf("after: %+v", after)
	}
	if string(p.Before) != "" && string(p.Before) != "null" {
		t.Errorf("before: %s", p.Before)
	}
	if _, _, ok := f.State("vault-sink"); ok {
		t.Fatal("the plan created it")
	}

	// The fingerprint covers what is not a secret and not the value of a secret.
	same := jdbcSinkBody("vault-sink")
	same.Settings["api.key"] = "another-key-value"
	if q := r.plan(same); q.Fingerprint != p.Fingerprint {
		t.Error("the fingerprint follows the value of a secret")
	}
	other := jdbcSinkBody("vault-sink")
	other.Settings["topics"] = "payments"
	if q := r.plan(other); q.Fingerprint == p.Fingerprint {
		t.Error("the fingerprint does not follow the settings")
	}

	status, out := r.execute(body, p.Fingerprint, "")
	if status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	noSecret(t, "the answer", string(out), typedSecret, typedKey, urlSecret)
	held, ok := f.Config("vault-sink")
	if !ok || held["api.key"] != typedKey || held["connection.password"] != typedSecret || held["endpoint"] != "https://svc:"+urlSecret+"@vault.internal/v1" {
		t.Fatalf("Connect holds: %v %v", held, ok)
	}
	var done struct{ Result connectView }
	if err := json.Unmarshal(out, &done); err != nil || done.Result.Connector != "vault-sink" || done.Result.State != "RUNNING" || len(done.Result.Tasks) != 1 {
		t.Errorf("answer: %s", out)
	}
	// The list knows it at once, and shows no secret.
	list, _ := json.Marshal(r.connectList(""))
	if !strings.Contains(string(list), "vault-sink") {
		t.Errorf("the list after the creation: %s", list)
	}
	noSecret(t, "the list", string(list), typedSecret, typedKey, urlSecret)
	for _, e := range r.audits() {
		noSecret(t, "the audit "+e.Action, string(e.Details), typedSecret, typedKey, urlSecret)
	}
	a := r.lastAudit()
	if a.Action != "action.connector.create" || a.Target != "demo/main/vault-sink" || !strings.Contains(string(a.Details), `"api.key":"********"`) {
		t.Errorf("audit: %s %s %s", a.Action, a.Target, a.Details)
	}

	// The same name again: the plan says so, and the execution of the old plan is stale or blocked.
	if q := r.plan(body); !q.blockedBy("connector_exists") {
		t.Errorf("a name that exists: %+v", q.Blockers)
	}
	if status, _ := r.execute(body, p.Fingerprint, ""); status != 409 {
		t.Errorf("a second time: %d", status)
	}
}

func TestAConnectorIsRefusedByTheValidationOfItsPlugin(t *testing.T) {
	f := connectfake.Demo()
	r := connectActing(t, f)

	bad := fileSourceBody("lines", map[string]string{"batch.size": "lots"})
	delete(bad.Settings, "topic")
	p := r.plan(bad)
	var details []string
	for _, n := range p.Blockers {
		if n.Code == "invalid_setting" {
			details = append(details, n.Detail)
		}
	}
	if len(details) != 2 || !strings.HasPrefix(details[0], "batch.size: ") && !strings.HasPrefix(details[1], "batch.size: ") ||
		!strings.Contains(strings.Join(details, "|"), `topic: Missing required configuration "topic"`) {
		t.Errorf("blockers: %+v", p.Blockers)
	}
	if status, out := r.execute(bad, p.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_blocked") {
		t.Errorf("execute: %d %s", status, out)
	}
	if _, _, ok := f.State("lines"); ok {
		t.Error("created")
	}

	unknown := fileSourceBody("lines", nil)
	unknown.Plugin = "no.such.Connector"
	if q := r.plan(unknown); !q.blockedBy("unknown_plugin") {
		t.Errorf("unknown plugin: %+v", q.Blockers)
	}
}

func TestACreationThatCannotBeAskedIsRefused(t *testing.T) {
	r := connectActing(t, connectfake.Demo())
	post := func(b actionBody) int {
		status, _ := r.post("/api/v1/clusters/demo/actions/plan", b)
		return status
	}
	noPlugin := fileSourceBody("lines", nil)
	noPlugin.Plugin = ""
	badName := fileSourceBody("a/b", nil)
	classes := fileSourceBody("lines", map[string]string{"connector.class": "other.Class"})
	named := fileSourceBody("lines", map[string]string{"name": "someone-else"})
	noConnect := fileSourceBody("lines", nil)
	noConnect.Connect = ""
	elsewhere := fileSourceBody("lines", nil)
	elsewhere.Connect = "other"
	forTopic := actionBody{Kind: actTopicCreate, Topic: "x", Partitions: 1, Replication: 1, Settings: map[string]string{"a": "b"}}
	forPause := connectBody(actConnectorPause, "orders-source")
	forPause.Plugin = "x"
	for name, c := range map[string]struct {
		body   actionBody
		status int
	}{
		"no plugin": {noPlugin, 400}, "a name with a slash": {badName, 400}, "another class in the settings": {classes, 400},
		"another name in the settings": {named, 400}, "no Connect": {noConnect, 400}, "unknown Connect": {elsewhere, 404},
		"settings on a topic": {forTopic, 400}, "a plugin on a pause": {forPause, 400},
	} {
		if got := post(c.body); got != c.status {
			t.Errorf("%s: %d, want %d", name, got, c.status)
		}
	}
}

func TestAFailedCreationHoldsNoSecret(t *testing.T) {
	f := connectfake.Demo()
	f.AddPlugin(vaultPlugin())
	r := connectActing(t, f)
	body := jdbcSinkBody("vault-sink")
	p := r.plan(body)
	// The workers rebalance between the preview and the confirmation.
	f.Rebalance(true)
	status, out := r.execute(body, p.Fingerprint, "")
	if status != 502 || !strings.Contains(string(out), "action_failed") {
		t.Fatalf("execute: %d %s", status, out)
	}
	noSecret(t, "the answer", string(out), typedSecret, typedKey, urlSecret)
	a := r.lastAudit()
	if a.Action != "action.failed.connector.create" || !strings.Contains(string(a.Details), `"error"`) {
		t.Errorf("audit: %s %s", a.Action, a.Details)
	}
	noSecret(t, "the audit", string(a.Details), typedSecret, typedKey, urlSecret)
}

func TestAConnectorIsDeletedByTypingItsNameAgain(t *testing.T) {
	f := connectfake.Demo()
	r := connectActing(t, f)
	body := connectBody(actConnectorDelete, "orders-source")

	raw := r.rawPlan(body)
	noSecret(t, "the plan", raw, connectfake.Secret)
	var p planIn
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	if !p.Destructive || p.Confirm != "orders-source" || p.Reversible || p.Target != "main/orders-source" || len(p.Blockers) != 0 {
		t.Fatalf("plan: %+v", p)
	}
	// What the journal keeps to make it again: its state, its tasks and its settings, secrets masked.
	var before struct {
		connectView
		Plugin   string
		Settings map[string]string
	}
	if err := json.Unmarshal(p.Before, &before); err != nil {
		t.Fatal(err)
	}
	if before.Connector != "orders-source" || before.State != "RUNNING" || len(before.Tasks) != 2 || before.Plugin != "io.confluent.connect.jdbc.JdbcSourceConnector" ||
		before.Settings["connection.password"] != "********" || before.Settings["topic.prefix"] != "" || before.Settings["connection.user"] != "connect" {
		t.Errorf("before: %+v", before)
	}
	if status, out := r.execute(body, p.Fingerprint, "orders"); status != 400 || !strings.Contains(string(out), "confirm_mismatch") {
		t.Errorf("a wrong name: %d %s", status, out)
	}
	if _, _, ok := f.State("orders-source"); !ok {
		t.Fatal("deleted without its name")
	}
	if status, out := r.execute(body, p.Fingerprint, "orders-source"); status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	if _, _, ok := f.State("orders-source"); ok {
		t.Error("still there")
	}
	for _, it := range r.connectList("").Items {
		if it.Name == "orders-source" {
			t.Error("the list still has it")
		}
	}
	a := r.lastAudit()
	if a.Action != "action.connector.delete" || a.Target != "demo/main/orders-source" || !strings.Contains(string(a.Details), `"connection.password":"********"`) {
		t.Errorf("audit: %s %s %s", a.Action, a.Target, a.Details)
	}
	noSecret(t, "the audit", string(a.Details), connectfake.Secret)
	// A connector that is not there.
	if status, _ := r.post("/api/v1/clusters/demo/actions/plan", body); status != 404 {
		t.Errorf("a second plan: %d", status)
	}
}

// A connector whose configuration was changed by someone else since the preview is not deleted on it.
func TestADeletionOfAConnectorThatChangedIsStale(t *testing.T) {
	f := connectfake.Demo()
	r := connectActing(t, f)
	body := connectBody(actConnectorDelete, "warehouse-sink")
	p := r.plan(body)
	cfg, _ := f.Config("warehouse-sink")
	cfg["insert.mode"] = "insert"
	f.Add(connectfake.Spec{Name: "warehouse-sink", Type: "sink", Tasks: 2, Config: cfg})
	if status, out := r.execute(body, p.Fingerprint, "warehouse-sink"); status != 409 || !strings.Contains(string(out), "plan_stale") {
		t.Errorf("execute: %d %s", status, out)
	}
	if _, _, ok := f.State("warehouse-sink"); !ok {
		t.Error("deleted")
	}
}
