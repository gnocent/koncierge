package clusters

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"koncierge/internal/alerts"
	"koncierge/internal/config"
)

// A channel says its type, its cap and the names of its headers to everyone; the paths of their files and the
// template only to a super administrator; a value, never.
func TestChannelFieldsByWhoAsks(t *testing.T) {
	r := newRig(t)
	eng := alerts.New(config.Alerts{Webhook: config.AlertWebhook{URL: "https://hooks.example.local/x",
		HeaderFiles: map[string]string{"Authorization": "/run/secrets/tok"}, Headers: map[string]string{"Authorization": "value-123"}}},
		r.server.Store(), r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	eng.SetNotify(config.AlertNotify{Channels: []config.NotifyChannel{{Channel: "webhook", Type: "template", Template: `{"t": "{{.Titre}}"}`, MaxPerHour: 20}}})
	r.reg.SetAlerts(eng)
	h := &handlers{s: r.server, reg: r.reg}
	for _, super := range []bool{false, true} {
		list, err := h.channelSettings(context.Background(), eng, nil, super)
		if err != nil || len(list) != 1 {
			t.Fatalf("%v %v", list, err)
		}
		c := list[0]
		if c.Type != "template" || c.MaxPerHour != 20 || len(c.HeaderNames) != 1 || c.HeaderNames[0] != "Authorization" {
			t.Errorf("super %v: %+v", super, c)
		}
		if has := c.HeaderFiles != nil && c.Template != ""; has != super || (!super && (c.HeaderFiles != nil || c.Template != "")) {
			t.Errorf("super %v: files %v template %q", super, c.HeaderFiles, c.Template)
		}
		if strings.Contains(c.Destination, "value-123") {
			t.Errorf("a value: %+v", c)
		}
	}
}
