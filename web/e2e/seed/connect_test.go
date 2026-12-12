package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

var connectTypes = []string{"connector.failed", "connector.recovered", "connector.created", "connector.deleted", "connector.config_changed", "connector.state_changed", "connect.gap"}

// journalOf reads every event of Connect of a seeded history, oldest first.
func journalOf(t *testing.T, dir string, end time.Time) []store.Event {
	t.Helper()
	ctx := context.Background()
	hist, err := store.OpenHistory(ctx, dir, "histoire", clock.NewManual(end), config.Retention{Fine: 3 * time.Hour, Coarse: 72 * time.Hour, Aggregates: 15 * 24 * time.Hour, Topology: 15 * 24 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	defer hist.Close()
	evs, _, err := hist.SearchEvents(ctx, 0, end.UnixMilli()+1, store.EventFilter{Types: connectTypes}, 5000, nil)
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(evs)
	return evs
}

type seen struct {
	typ, subject, by, actor string
	details                 map[string]any
}

func decode(evs []store.Event) []seen {
	var out []seen
	for _, e := range evs {
		var d map[string]any
		json.Unmarshal(e.Details, &d)
		out = append(out, seen{e.Type, e.Subject, fmt.Sprint(d["by"]), fmt.Sprint(d["actor"]), d})
	}
	return out
}

// The seed writes what the scenario holds, with the author that the audit trail gives: a person for a gesture of Koncierge,
// outside for what nothing explains, unknown when the audit trail could not be read, and no name for a task that runs again.
func TestTheSeedOfTheConnectHistoryHoldsTheScenarioAndItsAuthors(t *testing.T) {
	end := time.Date(2026, 11, 27, 12, 30, 0, 0, time.UTC) // a Friday
	dir := t.TempDir()
	if err := seedConnect(context.Background(), dir, "histoire", end); err != nil {
		t.Fatal(err)
	}
	all := decode(journalOf(t, dir, end))
	count := map[string]int{}
	by := map[string][]string{}
	for _, e := range all {
		count[e.typ]++
		by[e.typ] = append(by[e.typ], e.by+":"+e.actor)
	}
	for _, typ := range connectTypes {
		if count[typ] == 0 {
			t.Errorf("no %s in the journal: %v", typ, count)
		}
	}
	has := func(typ, who string) bool { return slices.Contains(by[typ], who) }
	for _, c := range []struct{ typ, who string }{
		{"connector.created", "koncierge:anne"}, {"connector.deleted", "koncierge:bob"},
		{"connector.state_changed", "koncierge:anne"}, {"connector.state_changed", "koncierge:bob"}, {"connector.state_changed", "koncierge:carl"},
		{"connector.state_changed", "outside:<nil>"}, {"connector.state_changed", "unknown:<nil>"},
		{"connector.config_changed", "outside:<nil>"}, {"connector.config_changed", "koncierge:anne"},
		{"connector.recovered", "koncierge:anne"}, {"connector.recovered", "koncierge:bob"}, {"connector.recovered", "none_seen:<nil>"},
	} {
		if !has(c.typ, c.who) {
			t.Errorf("%s by %s is not in the journal: %v", c.typ, c.who, by[c.typ])
		}
	}
	// The restart of orders-source that Connect refused explains nothing: no event of that connector is a recovery.
	for _, e := range all {
		if e.subject == "main/orders-source" && e.typ == "connector.recovered" {
			t.Errorf("a gesture that failed was taken for a restart: %+v", e)
		}
	}
	// A masked key is told masked, and no value of a password is in the journal.
	raw := ""
	for _, e := range all {
		b, _ := json.Marshal(e.details)
		raw += string(b)
	}
	if !strings.Contains(raw, `"masked":true`) || strings.Contains(raw, "typed-in-the-clear") || strings.Contains(raw, "pg-p4ssw0rd") {
		t.Errorf("the masked keys: %.400s", raw)
	}
	// The relapse of the Monday and the same cause.
	relapse := false
	for _, e := range all {
		if e.typ == "connector.failed" && e.details["relapse_after_ms"] != nil && e.details["same_trace"] == true {
			relapse = true
		}
	}
	if !relapse {
		t.Error("no relapse with the same trace")
	}
	// The older version's events stand before the first reading.
	if all[0].typ != "connector.failed" || all[0].details["after"] != nil {
		t.Errorf("the first event is not one of the earlier version: %+v", all[0])
	}
	// The state that the server finds is the state the seed ends in: the failure of audit-sink, still there.
	last := all[len(all)-1]
	if last.typ != "connector.failed" || last.subject != "main/audit-sink" {
		t.Errorf("the last event: %+v", last)
	}
}

// Seeding twice gives the same journal.
func TestTheSeedOfTheConnectHistoryIsRepeatable(t *testing.T) {
	end := time.Date(2026, 11, 27, 12, 30, 0, 0, time.UTC)
	var out [2]string
	for i := range out {
		dir := t.TempDir()
		if err := seedConnect(context.Background(), dir, "histoire", end); err != nil {
			t.Fatal(err)
		}
		for _, e := range journalOf(t, dir, end) {
			out[i] += fmt.Sprintf("%d %d %s %s %s\n", e.TsLo, e.TsHi, e.Type, e.Subject, e.Details)
		}
	}
	if out[0] == "" || out[0] != out[1] {
		t.Errorf("two seeds differ:\n%.600s\n%.600s", out[0], out[1])
	}
}
