package clusters

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	connectfake "koncierge/internal/connect/fake"
)

// foo is a secret that no name says and no plugin types: only secret_settings does.
const foo = "f-3b8e-neutral-name-do-not-leak"

const mirrorClass = "x.MirrorSourceConnector"

// secretSettingsRig joins a fake Connect that has the connector mirror, whose setting
// source.cluster.foo holds foo, on a cluster that names secret_settings (none when names is "").
func secretSettingsRig(t *testing.T, names string) (*rig, *connectfake.Connect) {
	t.Helper()
	f := connectfake.Demo()
	f.AddPlugin(connectfake.Plugin{Class: mirrorClass, Type: "source", Fields: []connectfake.Field{
		{Name: "source.cluster.foo", Type: "STRING"}, {Name: "topics", Type: "LIST"},
	}})
	f.Add(connectfake.Spec{Name: "mirror", Type: "source", Tasks: 1, Config: map[string]string{
		"connector.class": mirrorClass, "source.cluster.foo": foo, "topics": "a",
	}})
	// A connector whose plugin is not installed: Connect does not answer for its class.
	f.Add(connectfake.Spec{Name: "ghost", Type: "source", Tasks: 1, Config: map[string]string{
		"connector.class": "x.NotInstalledConnector", "source.cluster.foo": foo, "topics": "a",
	}})
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	list := ""
	if names != "" {
		list = ", secret_settings: [" + names + "]"
	}
	r := rigWith(t, fmt.Sprintf("clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    actions: {enabled: true}\n    connect: [{name: main, urls: ['%s']%s}]\n", srv.URL, list))
	r.run(2)
	r.c.readConnects(r.ctx, true)
	return r, f
}

// The setting that secret_settings names, whatever the case it is named with, is masked wherever a
// configuration of a connector comes out: the page and the list, the previews of a creation and of a
// change, the journal; and kept when the plugin does not answer. Without the list: in clear, as in v18.
func TestASettingNamedInSecretSettingsComesOutMaskedNowhere(t *testing.T) {
	create := func() actionBody {
		b := connectBody(actConnectorCreate, "mirror-2")
		b.Plugin = mirrorClass
		b.Settings = map[string]string{"source.cluster.foo": foo, "topics": "b"}
		return b
	}
	for _, named := range []string{"source.cluster.foo", "Source.Cluster.FOO"} {
		t.Run(named, func(t *testing.T) {
			r, f := secretSettingsRig(t, named)

			for _, path := range []string{"/api/v1/clusters/demo/connect/main/mirror", "/api/v1/clusters/demo/connect/main/ghost", "/api/v1/clusters/demo/connect"} {
				status, raw := r.rawGet(path)
				if status != 200 {
					t.Fatalf("GET %s: %d", path, status)
				}
				noSecret(t, path, string(raw), foo)
				if path != "/api/v1/clusters/demo/connect" && !strings.Contains(string(raw), `"source.cluster.foo":"********"`) {
					t.Errorf("%s: the setting is not masked: %s", path, raw)
				}
			}

			// The preview and the execution of a creation, the journal.
			body := create()
			raw := r.rawPlan(body)
			noSecret(t, "the creation plan", raw, foo)
			var p planIn
			if err := json.Unmarshal([]byte(raw), &p); err != nil {
				t.Fatal(err)
			}
			var after configView
			if err := json.Unmarshal(p.After, &after); err != nil || after.Settings["source.cluster.foo"] != "********" || after.Settings["topics"] != "b" {
				t.Errorf("after: %s %v", p.After, err)
			}
			status, out := r.execute(body, p.Fingerprint, "")
			if status != 200 {
				t.Fatalf("execute: %d %s", status, out)
			}
			noSecret(t, "the answer", string(out), foo)
			if held, _ := f.Config("mirror-2"); held["source.cluster.foo"] != foo {
				t.Errorf("Connect holds: %v", held)
			}

			// The preview and the execution of a change: the secret that is kept is no change, and
			// a secret entered again is flagged as one.
			read := r.readMasked("mirror")
			if read["source.cluster.foo"] != "********" {
				t.Fatalf("read: %v", read)
			}
			change := configBody(read, "mirror", map[string]string{"topics": "c", "source.cluster.foo": "f-entered-again-do-not-leak"})
			raw = r.rawPlan(change)
			noSecret(t, "the change plan", raw, foo, "f-entered-again-do-not-leak")
			if err := json.Unmarshal([]byte(raw), &p); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(p.After, &after); err != nil {
				t.Fatal(err)
			}
			secret := map[string]bool{}
			for _, ch := range after.Changes {
				secret[ch.Key] = ch.Secret
			}
			if len(secret) != 2 || !secret["source.cluster.foo"] || secret["topics"] {
				t.Errorf("changes: %+v", after.Changes)
			}
			if status, out := r.execute(change, p.Fingerprint, ""); status != 200 {
				t.Fatalf("execute: %d %s", status, out)
			}
			if held, _ := f.Config("mirror"); held["source.cluster.foo"] != "f-entered-again-do-not-leak" {
				t.Errorf("Connect holds: %v", held)
			}
			for _, e := range r.audits() {
				noSecret(t, "the audit "+e.Action, string(e.Details), foo, "f-entered-again-do-not-leak")
			}

			// The plugin does not answer (it is not installed): the creation is blocked, and its
			// preview and its journal still hold no value.
			silent := create()
			silent.Plugin = "x.NotInstalledConnector"
			raw = r.rawPlan(silent)
			noSecret(t, "the plan of a plugin that is silent", raw, foo)
			var q planIn
			if err := json.Unmarshal([]byte(raw), &q); err != nil || !q.blockedBy("unknown_plugin") {
				t.Errorf("silent plugin: %s %v", raw, err)
			}
		})
	}

	// Without the list, the setting is in clear, as it is in v18.
	t.Run("without the list", func(t *testing.T) {
		r, _ := secretSettingsRig(t, "")
		_, raw := r.rawGet("/api/v1/clusters/demo/connect/main/mirror")
		if !strings.Contains(string(raw), foo) {
			t.Errorf("the page: %s", raw)
		}
		if plan := r.rawPlan(create()); !strings.Contains(plan, foo) {
			t.Errorf("the plan: %s", plan)
		}
	})
}

// What the screen reads to hide a value: the server says which settings of a plugin are secrets
// (Field.secret) and which of a plan (after.secrets, also for a setting typed by hand), by the
// test that masks, so that the screen does not decide alone. Without the list: as in v18.
func TestTheServerSaysWhichSettingsAreSecrets(t *testing.T) {
	fieldsOf := func(r *rig) map[string]bool {
		var fields pluginFieldsOut
		if status := r.get("/api/v1/clusters/demo/connect-plugins/main/"+mirrorClass+"/fields", &fields); status != 200 {
			t.Fatalf("fields: %d", status)
		}
		secret := map[string]bool{}
		for _, f := range fields.Items {
			secret[f.Name] = f.Secret
		}
		return secret
	}
	secretsOf := func(r *rig, b actionBody) []string {
		var p planIn
		if err := json.Unmarshal([]byte(r.rawPlan(b)), &p); err != nil {
			t.Fatal(err)
		}
		var after configView
		if err := json.Unmarshal(p.After, &after); err != nil {
			t.Fatal(err)
		}
		return after.Secrets
	}
	create := connectBody(actConnectorCreate, "mirror-2")
	create.Plugin = mirrorClass
	create.Settings = map[string]string{"source.cluster.foo": foo, "topics": "b", "by.hand.password": "x-typed", "by.hand.plain": "y"}

	r, _ := secretSettingsRig(t, "source.cluster.foo")
	if got := fieldsOf(r); !got["source.cluster.foo"] || got["topics"] {
		t.Errorf("fields with the list: %v", got)
	}
	if got := strings.Join(secretsOf(r, create), ","); got != "by.hand.password,source.cluster.foo" {
		t.Errorf("secrets of a creation: %q", got)
	}
	change := configBody(r.readMasked("mirror"), "mirror", map[string]string{"topics": "c", "by.hand.token": "z-typed"})
	if got := strings.Join(secretsOf(r, change), ","); got != "by.hand.token,source.cluster.foo" {
		t.Errorf("secrets of a change: %q", got)
	}

	r, _ = secretSettingsRig(t, "")
	if got := fieldsOf(r); got["source.cluster.foo"] || got["topics"] {
		t.Errorf("fields without the list: %v", got)
	}
	if got := strings.Join(secretsOf(r, create), ","); got != "by.hand.password" {
		t.Errorf("secrets of a creation without the list: %q", got)
	}
}
