package clusters

import (
	"net/url"
	"strings"
	"testing"

	connectfake "koncierge/internal/connect/fake"
)

func TestThePluginsAndTheSettingsThatAFormReads(t *testing.T) {
	f := connectfake.Demo()
	f.AddPlugin(connectfake.Plugin{Class: "x.VaultSinkConnector", Type: "sink", Version: "1.2", Fields: []connectfake.Field{
		{Name: "api.key", Type: "PASSWORD", Default: "default-key-do-not-leak", Doc: "The key.\n  On two lines.", Group: "Auth"},
		{Name: "endpoint", Type: "STRING", Required: true},
	}})
	r := connectActing(t, f)

	var plugins pluginsOut
	if status := r.get("/api/v1/clusters/demo/connect-plugins/main", &plugins); status != 200 || plugins.Connect != "main" {
		t.Fatalf("plugins: %d %+v", status, plugins)
	}
	var vault, source bool
	for _, p := range plugins.Items {
		vault = vault || (p.Class == "x.VaultSinkConnector" && p.Type == "sink" && p.Version == "1.2")
		source = source || (p.Class == "org.apache.kafka.connect.file.FileStreamSourceConnector" && p.Type == "source")
	}
	if !vault || !source {
		t.Errorf("plugins: %+v", plugins.Items)
	}

	var fields pluginFieldsOut
	if status := r.get("/api/v1/clusters/demo/connect-plugins/main/"+url.PathEscape("x.VaultSinkConnector")+"/fields", &fields); status != 200 {
		t.Fatalf("fields: %d", status)
	}
	by := map[string]pluginFieldOut{}
	for _, f := range fields.Items {
		by[f.Name] = f
	}
	if k := by["api.key"]; k.Type != "PASSWORD" || k.Default != "********" || k.Doc != "The key. On two lines." || k.Group != "Auth" {
		t.Errorf("api.key: %+v", k)
	}
	if e := by["endpoint"]; e.Type != "STRING" || !e.Required || e.Group != "Common" {
		t.Errorf("endpoint: %+v", e)
	}
	if _, ok := by["connector.class"]; !ok || len(fields.Items) < 5 {
		t.Errorf("the common settings are missing: %+v", fields.Items)
	}
	// What the form reads holds no value: the class that was sent is not one of them, nor the secret default.
	_, out := r.rawGet("/api/v1/clusters/demo/connect-plugins/main/x.VaultSinkConnector/fields")
	raw := string(out)
	if strings.Contains(raw, "default-key-do-not-leak") || strings.Contains(raw, `"value"`) || strings.Contains(raw, `"errors"`) {
		t.Errorf("fields: %s", raw)
	}
}

func TestThePluginsOfAConnectAreRefusedWhereTheyAreNotAsked(t *testing.T) {
	r := connectActing(t, connectfake.Demo())
	if status := r.get("/api/v1/clusters/demo/connect-plugins/main/no.Such/fields", nil); status != 404 {
		t.Errorf("an unknown plugin: %d", status)
	}
	if status := r.get("/api/v1/clusters/demo/connect-plugins/other", nil); status != 404 {
		t.Errorf("an unknown Connect: %d", status)
	}
	// A cluster that is not open to actions prepares no write.
	ro := connectSimRig(t)
	if status := ro.get("/api/v1/clusters/demo/connect-plugins/main", nil); status != 403 {
		t.Errorf("a cluster read-only: %d", status)
	}
}
