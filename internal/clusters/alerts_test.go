package clusters

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

type alertsOut struct {
	Items    []store.Alert   `json:"items"`
	Silences []store.Silence `json:"silences"`
	Channels []string        `json:"channels"`
}

// The problems of the home screen become alerts, the same ones.
func TestAlertsFollowTheIssues(t *testing.T) {
	r := newRig(t)
	reg := r.c
	r.run(8)
	eng := alerts.New(config.Alerts{MinDuration: time.Minute, Exclude: []string{"no_reader"}}, r.server.Store(), r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := r.sim.MachineDown("kafka-b"); err != nil {
		t.Fatal(err)
	}
	r.run(8)
	issues, known, err := reg.liveIssues(r.ctx)
	if err != nil || !known {
		t.Fatalf("issues: %v %v", known, err)
	}
	if err := eng.Observe(r.ctx, "demo", issues, known); err != nil {
		t.Fatal(err)
	}
	var out alertsOut
	if status := r.get("/api/v1/alerts?cluster=demo", &out); status != 200 {
		t.Fatalf("alerts: %d", status)
	}
	found := false
	for _, a := range out.Items {
		found = found || a.ID == "machine_lost:kafka-b"
		if a.Kind == "no_reader" {
			t.Errorf("excluded: %+v", a)
		}
	}
	if !found {
		t.Errorf("no alert on the machine: %+v", out.Items)
	}
	if status := r.get("/api/v1/alerts?cluster=nope", nil); status != 404 {
		t.Errorf("unknown cluster: %d", status)
	}
}

func TestSilenceRoutes(t *testing.T) {
	r := newRig(t)
	status, body := r.post("/api/v1/alerts/silences", map[string]any{"cluster": "demo", "object": " kafka-b ", "minutes": 60, "reason": "maintenance"})
	if status != 201 {
		t.Fatalf("add: %d %s", status, body)
	}
	var out alertsOut
	r.get("/api/v1/alerts?cluster=demo", &out)
	if len(out.Silences) != 1 || out.Silences[0].Object != "kafka-b" || out.Silences[0].Reason != "maintenance" {
		t.Fatalf("silences: %+v", out.Silences)
	}
	for _, bad := range []map[string]any{
		{"cluster": "nope", "minutes": 60},
		{"cluster": "demo", "minutes": 0},
		{"cluster": "demo", "minutes": 99999},
	} {
		if status, _ := r.post("/api/v1/alerts/silences", bad); status == 201 {
			t.Errorf("accepted: %+v", bad)
		}
	}
	entries, _ := r.server.Store().AuditsOf(r.ctx, "demo/", 10, 0)
	if len(entries) != 1 || entries[0].Action != "alert.silence" || !strings.Contains(entries[0].Target, "kafka-b") {
		t.Errorf("journal: %+v", entries)
	}

	req, _ := http.NewRequest(http.MethodDelete, fmt.Sprintf("%s/api/v1/alerts/silences/%d", r.http.URL, out.Silences[0].ID), nil)
	req.Header.Set("X-Requested-With", "koncierge")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 204 {
		t.Fatalf("delete: %d", resp.StatusCode)
	}
	r.get("/api/v1/alerts?cluster=demo", &out)
	if len(out.Silences) != 0 {
		t.Errorf("still there: %+v", out.Silences)
	}
	r.clk.Advance(time.Hour)
}

// A silence over is not listed any more.
func TestSilenceEnds(t *testing.T) {
	r := newRig(t)
	if status, _ := r.post("/api/v1/alerts/silences", map[string]any{"cluster": "demo", "minutes": 10}); status != 201 {
		t.Fatalf("add: %d", status)
	}
	r.clk.Advance(11 * time.Minute)
	var out alertsOut
	r.get("/api/v1/alerts", &out)
	if len(out.Silences) != 0 {
		t.Errorf("past its end: %+v", out.Silences)
	}
}
