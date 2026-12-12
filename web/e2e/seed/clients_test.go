package main

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// clientsOf reads the events of the clients of a seeded history, oldest first, and its rows of client_seen.
func clientsOf(t *testing.T, dir string, end time.Time) ([]store.Event, []store.ClientSeen) {
	t.Helper()
	ctx := context.Background()
	hist, err := store.OpenHistory(ctx, dir, "histoire", clock.NewManual(end), config.Retention{Fine: 3 * time.Hour, Coarse: 72 * time.Hour, Aggregates: 15 * 24 * time.Hour, Topology: 15 * 24 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	defer hist.Close()
	evs, _, err := hist.SearchEvents(ctx, 0, end.UnixMilli()+1, store.EventFilter{Types: []string{store.EvGroupClientsChanged}}, 5000, nil)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := hist.LoadClientSeen(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return evs, rows
}

// The seed plays ten days of the simulator through the follow of the clients: the changes are told with their capture, the rows are
// on the disk, and the preset's own cases are there (two new names in checkout-api, gone ones in report-builder).
func TestTheSeedOfTheClientsHoldsTheScenario(t *testing.T) {
	end := time.Date(2026, 11, 27, 12, 30, 0, 0, time.UTC)
	dir := t.TempDir()
	if err := seedClients(context.Background(), dir, "histoire", end); err != nil {
		t.Fatal(err)
	}
	evs, rows := clientsOf(t, dir, end)
	news, gones := map[string]int{}, map[string]int{}
	for _, e := range evs {
		var d struct {
			NewTotal  int `json:"new_total"`
			GoneTotal int `json:"gone_total"`
		}
		if err := json.Unmarshal(e.Details, &d); err != nil {
			t.Fatal(err)
		}
		news[e.Subject] += d.NewTotal
		gones[e.Subject] += d.GoneTotal
	}
	if news["checkout-api"] == 0 {
		t.Errorf("no new name told in checkout-api: %v", news)
	}
	if gones["report-builder"] == 0 {
		t.Errorf("no gone name told in report-builder: %v", gones)
	}
	kinds := map[string]int{}
	for _, r := range rows {
		kinds[r.Kind]++
	}
	for _, k := range []string{store.ClientKindSince, store.ClientKindClient, store.ClientKindHost} {
		if kinds[k] == 0 {
			t.Errorf("no row of kind %s on the disk: %v", k, kinds)
		}
	}
}

// Two seeds of the same day give the same events and the same rows: the clock and the script are the tool's.
func TestTheSeedOfTheClientsIsRepeatable(t *testing.T) {
	end := time.Date(2026, 11, 27, 12, 30, 0, 0, time.UTC)
	var out [2]string
	for i := range out {
		dir := t.TempDir()
		if err := seedClients(context.Background(), dir, "histoire", end); err != nil {
			t.Fatal(err)
		}
		evs, rows := clientsOf(t, dir, end)
		for _, e := range evs {
			out[i] += fmt.Sprintf("%d %d %s %s\n", e.TsLo, e.TsHi, e.Subject, e.Details)
		}
		for _, r := range rows {
			out[i] += fmt.Sprintf("%+v\n", r)
		}
	}
	if out[0] == "" || out[0] != out[1] {
		t.Errorf("two seeds differ:\n%.600s\n%.600s", out[0], out[1])
	}
}
