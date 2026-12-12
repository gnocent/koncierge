package fake

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// send sends a request with a body to the fake and gives the status and the body.
func send(t *testing.T, c *Connect, method, path, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	w := httptest.NewRecorder()
	c.ServeHTTP(w, req)
	b, _ := io.ReadAll(w.Result().Body)
	return w.Code, string(b)
}

func TestThePluginsAndTheirValidation(t *testing.T) {
	c := New()
	status, out := send(t, c, "GET", "/connector-plugins", "")
	if status != 200 || !strings.Contains(out, "FileStreamSourceConnector") || !strings.Contains(out, "FileStreamSinkConnector") || strings.Contains(out, "converter") {
		t.Fatalf("plugins: %d %s", status, out)
	}
	if _, out := send(t, c, "GET", "/connector-plugins?connectorsOnly=false", ""); !strings.Contains(out, "JsonConverter") {
		t.Errorf("all: %s", out)
	}
	// The short name of a plugin is taken, as Connect does.
	status, out = send(t, c, "PUT", "/connector-plugins/FileStreamSource/config/validate", `{"connector.class":"FileStreamSource","name":"x","tasks.max":"two"}`)
	var v struct {
		ErrorCount int `json:"error_count"`
		Configs    []struct {
			Definition struct{ Name, Type string }
			Value      struct {
				Name   string
				Errors []string
			}
		}
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil || status != 200 {
		t.Fatalf("validate: %d %s", status, out)
	}
	// topic is missing, tasks.max is not a number.
	if v.ErrorCount != 2 || len(v.Configs) < 5 {
		t.Errorf("validation: %s", out)
	}
	if status, _ := send(t, c, "PUT", "/connector-plugins/no.Such/config/validate", `{}`); status != 400 {
		t.Errorf("unknown plugin: %d", status)
	}
}

func TestACreationAChangeAndARemoval(t *testing.T) {
	c := New()
	good := `{"name":"lines","config":{"connector.class":"org.apache.kafka.connect.file.FileStreamSourceConnector","topic":"t","tasks.max":"2"}}`
	if status, out := send(t, c, "POST", "/connectors", good); status != 201 || !strings.Contains(out, `"type":"source"`) {
		t.Fatalf("create: %d %s", status, out)
	}
	state, tasks, ok := c.State("lines")
	if !ok || state != Running || len(tasks) != 2 {
		t.Errorf("state: %s %v %v", state, tasks, ok)
	}
	if status, out := send(t, c, "POST", "/connectors", good); status != 409 || !strings.Contains(out, "already exists") {
		t.Errorf("again: %d %s", status, out)
	}
	if status, _ := send(t, c, "POST", "/connectors", `{"name":"x","config":{"topic":"t"}}`); status != 400 {
		t.Errorf("no class: %d", status)
	}
	put := `{"connector.class":"org.apache.kafka.connect.file.FileStreamSourceConnector","topic":"other"}`
	if status, _ := send(t, c, "PUT", "/connectors/lines/config", put); status != http.StatusOK {
		t.Errorf("put: %d", status)
	}
	if cfg, _ := c.Config("lines"); cfg["topic"] != "other" || cfg["tasks.max"] != "" {
		t.Errorf("config: %v", cfg)
	}
	// A put on a name that is not there creates it, as Connect does.
	if status, _ := send(t, c, "PUT", "/connectors/fresh/config", put); status != 201 {
		t.Errorf("put new: %d", status)
	}
	if status, _ := send(t, c, "PUT", "/connectors/fresh/config", `{"name":"other","connector.class":"FileStreamSource","topic":"t"}`); status != 400 {
		t.Errorf("a name that does not match: %d", status)
	}
	if status, _ := send(t, c, "DELETE", "/connectors/lines", ""); status != 204 {
		t.Errorf("delete: %d", status)
	}
	if status, _ := send(t, c, "DELETE", "/connectors/lines", ""); status != 404 {
		t.Errorf("delete twice: %d", status)
	}
}
