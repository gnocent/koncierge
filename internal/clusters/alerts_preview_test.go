package clusters

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/auth"
	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/config"
)

func TestChannelPreviewRendersTheExampleOrSaysWhereTheTemplateFails(t *testing.T) {
	r := newRig(t)
	r.reg.SetAlerts(alerts.New(config.Alerts{Webhook: config.AlertWebhook{URL: "https://hooks.example.local/secret-path", Headers: map[string]string{"Authorization": "tok-123"}}}, r.server.Store(), r.clk, slog.New(slog.NewTextHandler(io.Discard, nil))))
	h := &handlers{s: r.server, reg: r.reg}
	post := func(body map[string]any) (int, []byte) {
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		h.channelPreview(w, httptest.NewRequest("POST", "/api/v1/alerts/channels/preview", bytes.NewReader(b)))
		return w.Code, w.Body.Bytes()
	}
	status, out := post(map[string]any{"channel": "webhook", "type": "template", "template": `{"g": "{{.Gravite}}"}`})
	if status != 200 || !strings.Contains(string(out), `"body":"{\"g\": \"severe\"}"`) {
		t.Fatalf("%d %s", status, out)
	}
	status, out = post(map[string]any{"channel": "webhook", "type": "template", "template": "{\"a\": \"{{.Titre}}\",\n\"b\": \"{{.Objets}}\"}"})
	if status != 200 || !strings.Contains(string(out), `"line":2`) || !strings.Contains(string(out), `"known":["Titre"`) {
		t.Errorf("a template that fails: %d %s", status, out)
	}
	for _, kind := range []string{"teams", "mattermost", "generic"} {
		if status, out = post(map[string]any{"type": kind}); status != 200 || strings.Contains(string(out), "tok-123") || strings.Contains(string(out), "secret-path") {
			t.Errorf("%s: %d %s", kind, status, out)
		}
	}
	if status, _ = post(map[string]any{"type": "nope"}); status != 400 {
		t.Errorf("unknown type: %d", status)
	}
}

// The route is for super administrators: whoever else gets 404, as if it did not exist.
func TestChannelPreviewIsForSuperAdministrators(t *testing.T) {
	r := newRolesRig(t)
	alice := r.must("alice", ldaptest.AlicePassword)
	if status, body := alice.do("POST", "/api/v1/alerts/channels/preview", map[string]any{"type": "teams"}); status != 404 {
		t.Errorf("an operator: %d %s", status, body)
	}
}

// The preview also reads as words: the headline of the example and the lines under it.
func TestPreviewGivesItsText(t *testing.T) {
	r := newRig(t)
	r.reg.SetAlerts(alerts.New(config.Alerts{}, r.server.Store(), r.clk, slog.New(slog.NewTextHandler(io.Discard, nil))))
	h := &handlers{s: r.server, reg: r.reg}
	w := httptest.NewRecorder()
	h.channelPreview(w, httptest.NewRequest("POST", "/api/v1/alerts/channels/preview", strings.NewReader(`{"type":"teams"}`)))
	var got struct {
		Text struct {
			Title string
			Lines []string
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	want := "[To handle] kafka-prod-par1: Consumer groups threatened by the retention (3 consumer groups)"
	if got.Text.Title != want || len(got.Text.Lines) != 3 || got.Text.Lines[0] != "A reader is catching up: it should be done around 05:40." || got.Text.Lines[1] != "" || !strings.HasPrefix(got.Text.Lines[2], "Since ") {
		t.Errorf("%q %q", got.Text.Title, got.Text.Lines)
	}
}

// The delay is told by its three parts, none of them for the screen to guess.
func TestAlertsSayTheWorstDelay(t *testing.T) {
	r := serveRoles(t, localClusters)
	r.addLocal("lea", auth.RoleReader, nil)
	r.reg.SetAlerts(alerts.New(config.Alerts{MinDuration: 2 * time.Minute}, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil))))
	status, body := r.must("lea", localPassword).do("GET", "/api/v1/alerts", nil)
	if want := `"delay":{"hold_ms":120000,"watch_ms":30000,"send_ms":5000}`; status != 200 || !strings.Contains(body, want) {
		t.Errorf("%d %s", status, body)
	}
}

// The example of a template is the body it renders, not the text of the other types.
func TestPreviewOfATemplateShowsItsBody(t *testing.T) {
	r := newRig(t)
	r.reg.SetAlerts(alerts.New(config.Alerts{}, r.server.Store(), r.clk, slog.New(slog.NewTextHandler(io.Discard, nil))))
	h := &handlers{s: r.server, reg: r.reg}
	w := httptest.NewRecorder()
	h.channelPreview(w, httptest.NewRequest("POST", "/api/v1/alerts/channels/preview", strings.NewReader(`{"type":"template","template":"{\"seen\": \"{{.Gravite}}\"}"}`)))
	var got struct {
		Body string
		Text struct {
			Title string
			Lines []string
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if got.Text.Title != "" || strings.Join(got.Text.Lines, "\n") != got.Body || !strings.Contains(got.Body, "seen") {
		t.Errorf("%q %q %q", got.Body, got.Text.Title, got.Text.Lines)
	}
}
