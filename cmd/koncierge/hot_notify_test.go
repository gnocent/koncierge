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

// A change of alerts.notify is put in force in the running engine, without a restart.
func TestHotNotifyReachesTheEngine(t *testing.T) {
	engine := alerts.New(config.Alerts{}, nil, clock.NewManual(time.Now()), slog.New(slog.NewTextHandler(io.Discard, nil)))
	apply, err := hotApplier(clusters.New(nil), engine, nil)(&config.Config{Alerts: config.Alerts{Notify: config.AlertNotify{
		PublicURL: "https://k.example.local/",
		Channels:  []config.NotifyChannel{{Channel: "webhook", MinSeverity: "severe", Reminder: config.Delay(15 * time.Minute)}},
	}}}, api.HotChange{Thresholds: true})
	if err != nil {
		t.Fatal(err)
	}
	apply()
	if got := engine.PublicURL(); got != "https://k.example.local" {
		t.Errorf("public url %q", got)
	}
	if min, rem := engine.ChannelSetting("webhook"); min != "severe" || rem != 15*time.Minute {
		t.Errorf("webhook: %s %s", min, rem)
	}
	if min, rem := engine.ChannelSetting("mail"); min != "info" || rem != 0 {
		t.Errorf("a channel with no setting: %s %s", min, rem)
	}
}

// A change of alerts.procedures is put in force in the registry, without a restart.
func TestHotProceduresReachTheRegistry(t *testing.T) {
	engine := alerts.New(config.Alerts{}, nil, clock.NewManual(time.Now()), slog.New(slog.NewTextHandler(io.Discard, nil)))
	reg := clusters.New(nil)
	apply, err := hotApplier(reg, engine, nil)(&config.Config{Alerts: config.Alerts{Procedures: []config.Procedure{{Label: "Wiki", URL: "https://w.local/k"}}}},
		api.HotChange{Thresholds: true, Procedures: true})
	if err != nil {
		t.Fatal(err)
	}
	apply()
	if got := reg.ProceduresFor("disk_full"); len(got) != 1 || got[0].Label != "Wiki" {
		t.Errorf("%+v", got)
	}
}
