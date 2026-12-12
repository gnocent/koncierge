package clusters

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"

	"koncierge/internal/alerts"
	"koncierge/internal/config"
)

// A channel says what its cap keeps and until when; with nothing kept the field is absent.
func TestChannelSaysWhatItsCapKeeps(t *testing.T) {
	r := newRig(t)
	eng := alerts.New(config.Alerts{Webhook: config.AlertWebhook{URL: "https://hooks.example.local/x"}},
		r.server.Store(), r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	eng.SetNotify(config.AlertNotify{Channels: []config.NotifyChannel{{Channel: "webhook", MaxPerHour: 1}}})
	r.reg.SetAlerts(eng)
	h := &handlers{s: r.server, reg: r.reg}
	ctx := context.Background()
	list, err := h.channelSettings(ctx, eng, nil, false)
	if err != nil || len(list) != 1 || list[0].Capped != nil {
		t.Fatalf("nothing kept: %+v %v", list, err)
	}
	if b, _ := json.Marshal(list[0]); strings.Contains(string(b), "capped") {
		t.Fatalf("the field is there: %s", b)
	}
	st := r.server.Store()
	for _, until := range []int64{9000, 7000} {
		if _, err := st.Meta.ExecContext(ctx, `INSERT INTO alert_outbox(channel, payload, next_at, held) VALUES ('webhook', '{}', ?, 1)`, until); err != nil {
			t.Fatal(err)
		}
	}
	list, err = h.channelSettings(ctx, eng, nil, false)
	if err != nil || list[0].Capped == nil || list[0].Capped.N != 2 || list[0].Capped.Until != 7000 {
		t.Fatalf("kept: %+v %v", list[0].Capped, err)
	}
	if list[0].Failing != nil {
		t.Fatal("a cap is not a failure")
	}
}
