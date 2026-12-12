package clusters

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"

	"koncierge/internal/alerts"
	"koncierge/internal/config"
)

// A channel carries its 7 days: zeros when it sent nothing, then the alerts it notified, the day of the injected clock last.
func TestChannelCarriesItsSevenDays(t *testing.T) {
	r := newRig(t)
	eng := alerts.New(config.Alerts{Webhook: config.AlertWebhook{URL: "https://hooks.example.local/x"}},
		r.server.Store(), r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.reg.SetAlerts(eng)
	h := &handlers{s: r.server, reg: r.reg}
	ctx := context.Background()
	list, err := h.channelSettings(ctx, eng, nil, false)
	if err != nil || len(list) != 1 || len(list[0].Days) != 7 || list[0].Days[6].Sent != 0 {
		t.Fatalf("nothing sent: %+v %v", list, err)
	}
	now := r.clk.Now().UnixMilli()
	if _, err := r.server.Store().Meta.ExecContext(ctx, `INSERT INTO alert_episode(id, cluster, alert, kind, severity, opened_ms) VALUES (1, 'demo', 'a', 'k', 'warn', ?)`, now); err != nil {
		t.Fatal(err)
	}
	if err := r.server.Store().RecordDelivery(ctx, 1, "webhook", now-1000, ""); err != nil {
		t.Fatal(err)
	}
	list, err = h.channelSettings(ctx, eng, nil, false)
	if err != nil || list[0].Days[6].Sent != 1 || list[0].Days[6].Failing {
		t.Fatalf("one sent: %+v %v", list[0].Days, err)
	}
	b, _ := json.Marshal(list[0].Days[6])
	if string(b) != `{"sent":1,"failing":false}` {
		t.Fatalf("%s", b)
	}
}
