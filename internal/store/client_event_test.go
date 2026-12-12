package store

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

// A group whose clients changed is one event with its capture: 20 names at most each, whole counts, the group as subject, the
// date between the last reading of the group and the capture.
func TestClientChangeIsWrittenWithItsCapture(t *testing.T) {
	e, first := exactEnv(t)
	second := next(first, 30*time.Second)
	var many []string
	for i := 0; i < 25; i++ {
		many = append(many, fmt.Sprintf("job-%02d", i))
	}
	_, evs := e.ingestWith(second, &Exact{ClientChanges: []ClientChange{
		{At: second.At, LastReadMs: first.At, Group: "billing", New: many, NewTotal: 25, Gone: []string{"old-1"}, GoneTotal: 1},
		{At: second.At, Group: "empty"}, // nothing changed: nothing written
	}})
	wantEvents(t, evs, EvGroupClientsChanged)
	ev := evs[0]
	if ev.Subject != "billing" || ev.Severity != SevInfo || ev.TsLo != first.At || ev.TsHi != second.At {
		t.Fatalf("event %+v", ev)
	}
	var raw map[string]any
	if err := json.Unmarshal(ev.Details, &raw); err != nil {
		t.Fatal(err)
	}
	if n := len(raw["new"].([]any)); n != 20 {
		t.Errorf("%d names listed, want 20", n)
	}
	if raw["new_total"] != 25.0 || raw["gone_total"] != 1.0 || raw["span_ms"] != float64(second.At-first.At) {
		t.Errorf("details %s", ev.Details)
	}
}

// W1: one_reading tells that the arrival is bounded by one reading; it is absent for a longer gap and for a first reading (ts_lo 0).
func TestClientChangeSaysOneReading(t *testing.T) {
	for _, c := range []struct {
		name string
		one  bool
		last bool // the group has a previous reading
		want bool
	}{{"one reading", true, true, true}, {"longer gap", false, true, false}, {"first reading", true, false, false}} {
		t.Run(c.name, func(t *testing.T) {
			e, first := exactEnv(t)
			second := next(first, 30*time.Second)
			ch := ClientChange{At: second.At, Group: "billing", New: []string{"a-1"}, NewTotal: 1, OneReading: c.one}
			if c.last {
				ch.LastReadMs = first.At
			}
			_, evs := e.ingestWith(second, &Exact{ClientChanges: []ClientChange{ch}})
			wantEvents(t, evs, EvGroupClientsChanged)
			var raw map[string]any
			if err := json.Unmarshal(evs[0].Details, &raw); err != nil {
				t.Fatal(err)
			}
			if _, got := raw["one_reading"]; got != c.want {
				t.Errorf("one_reading present %v, want %v: %s", got, c.want, evs[0].Details)
			}
		})
	}
}

// The event of names gone says the shortest and the longest span they were seen over, and says nothing of it when none is gone.
func TestClientChangeSaysTheSpansOfTheGone(t *testing.T) {
	e, first := exactEnv(t)
	second := next(first, 30*time.Second)
	_, evs := e.ingestWith(second, &Exact{ClientChanges: []ClientChange{
		{At: second.At, LastReadMs: first.At, Group: "billing", Gone: []string{"a-1", "b-1"}, GoneTotal: 2, GoneMinMs: 7 * 86_400_000, GoneMaxMs: 9 * 86_400_000},
		{At: second.At, LastReadMs: first.At, Group: "orders", New: []string{"c-1"}, NewTotal: 1},
	}})
	wantEvents(t, evs, EvGroupClientsChanged, EvGroupClientsChanged)
	for _, ev := range evs {
		var raw map[string]any
		if err := json.Unmarshal(ev.Details, &raw); err != nil {
			t.Fatal(err)
		}
		_, lo := raw["gone_min_ms"]
		_, hi := raw["gone_max_ms"]
		if ev.Subject == "billing" && (raw["gone_min_ms"] != float64(7*86_400_000) || raw["gone_max_ms"] != float64(9*86_400_000)) {
			t.Errorf("billing: %s", ev.Details)
		}
		if ev.Subject == "orders" && (lo || hi) {
			t.Errorf("orders says spans without a name gone: %s", ev.Details)
		}
	}
}
