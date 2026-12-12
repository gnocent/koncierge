package clusters

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// While the masking rules are not in force (the database owns them and the start did not load them), what
// shows or writes the contents of the messages is closed for everybody, with a code that says why.
func TestMessagesAndActionsAreClosedWhileTheMaskingIsNotLoaded(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    messages: {readers: true}\n    actions: {enabled: true, produce: true}\n")
	r.run(2)
	topic := "/api/v1/clusters/demo/topics/clickstream"
	reads := []struct{ method, path string }{
		{"GET", topic + "/messages"},
		{"GET", topic + "/messages/export"},
		{"GET", topic + "/tail"},
		{"POST", "/api/v1/clusters/demo/actions/plan"},
		{"POST", "/api/v1/clusters/demo/actions/execute"},
		{"POST", "/api/v1/clusters/demo/approvals/1/approve"},
		{"POST", "/api/v1/clusters/demo/replays/1/resume"},
	}
	call := func(method, path string) (int, string) {
		ctx, cancel := context.WithTimeout(r.ctx, 3*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, method, r.http.URL+path, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return resp.StatusCode, string(b)
	}
	// Open: the reading of the messages answers.
	if code, body := call("GET", topic+"/messages?partition=0&offset=0"); code != http.StatusOK {
		t.Fatalf("the reading is not open before the masking is closed: %d %s", code, body)
	}
	r.server.SetMaskingClosed(true)
	for _, c := range reads {
		code, body := call(c.method, c.path)
		var p struct{ Code string }
		_ = json.Unmarshal([]byte(body), &p)
		if code != http.StatusServiceUnavailable || p.Code != "masking_unavailable" {
			t.Errorf("%s %s: %d %s", c.method, c.path, code, body)
		}
	}
	// What shows no content stays: the shape of the cluster.
	if code := r.get("/api/v1/clusters/demo/topics", nil); code != http.StatusOK {
		t.Errorf("the topics: %d", code)
	}
	r.server.SetMaskingClosed(false)
	if code, body := call("GET", topic+"/messages?partition=0&offset=0"); code != http.StatusOK {
		t.Errorf("the reading did not reopen: %d %s", code, body)
	}
}
