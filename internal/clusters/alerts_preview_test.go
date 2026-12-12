package clusters

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"koncierge/internal/alerts"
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
