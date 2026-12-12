package main

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/api"
	"koncierge/internal/clock"
	"koncierge/internal/clusters"
	"koncierge/internal/config"
)

// The type, the template and the cap of a channel reach the running engine, without a restart.
func TestHotNotifyKindAndCapReachTheEngine(t *testing.T) {
	engine := alerts.New(config.Alerts{}, nil, clock.NewManual(time.Now()), slog.New(slog.NewTextHandler(io.Discard, nil)))
	apply, err := hotApplier(clusters.New(nil), engine, nil)(&config.Config{Alerts: config.Alerts{Notify: config.AlertNotify{
		Channels: []config.NotifyChannel{{Channel: "webhook", Type: "mattermost", MaxPerHour: 7}},
	}}}, api.HotChange{Thresholds: true})
	if err != nil {
		t.Fatal(err)
	}
	apply()
	if k, _, n := engine.ChannelKind("webhook"); k != "mattermost" || n != 7 {
		t.Errorf("%s %d", k, n)
	}
}
