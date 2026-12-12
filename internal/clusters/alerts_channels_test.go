package clusters

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/config"
)

func TestChannelTestRoute(t *testing.T) {
	r := newRig(t)
	code := 200
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { w.WriteHeader(code) }))
	defer hook.Close()
	r.reg.SetAlerts(alerts.New(config.Alerts{Webhook: config.AlertWebhook{URL: hook.URL + "/token-in-the-path"}}, r.server.Store(), r.clk, slog.New(slog.NewTextHandler(io.Discard, nil))))

	status, out := r.post("/api/v1/alerts/channels/test", map[string]any{"channel": "webhook"})
	body := string(out)
	var res alerts.TrialResult
	if err := json.Unmarshal([]byte(body), &res); err != nil || status != 200 || !res.OK {
		t.Fatalf("%d %s", status, body)
	}
	code = 503
	status, raw := r.post("/api/v1/alerts/channels/test", map[string]any{"channel": "webhook"})
	body = string(raw)
	if status != 200 || !strings.Contains(body, `"ok":false`) || !strings.Contains(body, `"reason":"status"`) || !strings.Contains(body, "HTTP 503") {
		t.Errorf("a webhook that answers 503: %d %s", status, body)
	}
	if strings.Contains(body, "token-in-the-path") || strings.Contains(body, hook.URL) {
		t.Errorf("the address of the webhook is in the answer: %s", body)
	}
	if status, _ := r.post("/api/v1/alerts/channels/test", map[string]any{"channel": "mail"}); status != 404 {
		t.Errorf("unknown channel: %d", status)
	}
	var audited int
	r.server.Store().Meta.QueryRow(`SELECT count(*) FROM audit WHERE action = 'alert.test' AND target = 'webhook'`).Scan(&audited)
	if audited != 2 {
		t.Errorf("%d tries in the audit trail", audited)
	}
}

// A reader may not try a channel.
func TestChannelTestNeedsAnOperator(t *testing.T) {
	r := newRolesRig(t)
	bob := r.must("bob", ldaptest.BobPassword) // reads b and d, operates none
	if status, body := bob.do("POST", "/api/v1/alerts/channels/test", map[string]any{"channel": "webhook"}); status != 403 {
		t.Errorf("a reader: %d %s", status, body)
	}
	alice := r.must("alice", ldaptest.AlicePassword)
	if status, body := alice.do("POST", "/api/v1/alerts/channels/test", map[string]any{"channel": "webhook"}); status != 404 {
		t.Errorf("an operator, no channel configured: %d %s", status, body)
	}
}

// The route gives the channels with what they are set to, and follows a change of the setting made while the
// server runs. The destination of a webhook is its host, never its path.
func TestChannelSettingsFollowAHotChange(t *testing.T) {
	r := newRig(t)
	eng := alerts.New(config.Alerts{Webhook: config.AlertWebhook{URL: "https://hooks.example.local:8443/services/T0/B0/token"},
		Mail: config.AlertMail{Addr: "relay:25", From: "k@x", To: []string{"a@x", "b@x"}}}, r.server.Store(), r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.reg.SetAlerts(eng)
	type out struct {
		PublicURL       string `json:"public_url"`
		ChannelSettings []struct {
			Channel     string `json:"channel"`
			Kind        string `json:"kind"`
			Destination string `json:"destination"`
			MinSeverity string `json:"min_severity"`
			ReminderMs  int64  `json:"reminder_ms"`
		} `json:"channel_settings"`
	}
	var got out
	if r.get("/api/v1/alerts", &got) != 200 || len(got.ChannelSettings) != 2 {
		t.Fatalf("%+v", got)
	}
	if c := got.ChannelSettings[0]; c.Channel != "webhook" || c.Destination != "hooks.example.local:8443" || c.MinSeverity != "info" || c.ReminderMs != 0 {
		t.Errorf("webhook: %+v", c)
	}
	if c := got.ChannelSettings[1]; c.Kind != "mail" || c.Destination != "a@x, b@x" {
		t.Errorf("mail: %+v", c)
	}
	eng.SetNotify(config.AlertNotify{PublicURL: "https://k.local", Channels: []config.NotifyChannel{{Channel: "webhook", MinSeverity: "severe", Reminder: config.Delay(15 * time.Minute)}}})
	got = out{}
	r.get("/api/v1/alerts", &got)
	if got.PublicURL != "https://k.local" || got.ChannelSettings[0].MinSeverity != "severe" || got.ChannelSettings[0].ReminderMs != 900000 || got.ChannelSettings[1].MinSeverity != "info" {
		t.Errorf("after the change: %+v", got)
	}
}
