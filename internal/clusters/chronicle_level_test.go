package clusters

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/remedy"
	"koncierge/internal/store"
)

type levelEventsFake []store.Event

func (h levelEventsFake) SearchEvents(_ context.Context, from, to int64, f store.EventFilter, limit int, _ *store.EventCursor) ([]store.Event, *store.EventCursor, error) {
	var out []store.Event
	for _, e := range h {
		if e.TsHi >= from && e.TsHi <= to && (len(f.Types) == 0 || slices.Contains(f.Types, e.Type)) && (len(f.Severities) == 0 || slices.Contains(f.Severities, e.Severity)) {
			out = append(out, e)
		}
	}
	if len(out) > limit {
		return out[:limit], &store.EventCursor{}, nil
	}
	return out, nil, nil
}

func TestLevelsKnowsEveryKind(t *testing.T) {
	for _, k := range remedy.Kinds() {
		if _, ok := raisedBy[k]; !ok || !diag.HasLinkClass(k) {
			t.Errorf("%s: not in raisedBy", k)
		}
	}
}

func TestLevels(t *testing.T) {
	const min = int64(60_000)
	at := 1000 * min
	id := int64(0)
	ev := func(typ, sev, subject string, ts int64, details any) store.Event {
		id++
		raw, _ := json.Marshal(details)
		return store.Event{ID: id, Week: "w", Type: typ, Severity: sev, Subject: subject, TsHi: ts, Details: raw}
	}
	hist := levelEventsFake{
		ev(store.EvBrokerLeft, "warn", "7", at, map[string]any{"host": "m1", "rack": "r1"}),         // 1: its machine is lost
		ev(store.EvLeaderChanged, "info", "orders/0", at, nil),                                      // 2: the topic is in alert, not for this
		ev(store.EvISRShrunk, "warn", "orders/1", at, nil),                                          // 3: raised by the topic
		ev(store.EvISRShrunk, "warn", "other/1", at, nil),                                           // 4
		ev(store.EvGroupStateChanged, "info", "g1", at, nil),                                        // 5: the alert opens 11 min later
		ev(store.EvBrokerLeft, "warn", "8", at+100*min, map[string]any{"host": "m2", "rack": "r1"}), // 6: expected, and raised
		ev(store.EvBrokerLeft, "warn", "9", at+200*min, nil),                                        // 7: raised by its own id, alert closed
	}
	eps := []store.Episode{
		{Kind: diag.KindMachineLost, Subject: "m1", Severity: "severe", Opened: at + min},
		{Kind: diag.KindUnderMinISR, Items: []string{"orders"}, Total: 3, Severity: "severe", Opened: at + 2*min},
		{Kind: diag.KindGroupEmptied, Items: []string{"g1"}, Severity: "warn", Opened: at + 11*min},
		{Kind: diag.KindRackLost, Subject: "r1", Severity: "severe", Opened: at + 101*min},
		{Kind: diag.KindBrokerLost, Subject: "9", Severity: "severe", Opened: at + 201*min, Closed: at + 202*min},
	}
	expected := []Expecting{{From: at + 90*min, To: at + 110*min, Is: func(e store.Event) bool { return e.Subject == "8" }}}
	in := LevelsInput{From: at - min, To: at + 300*min, Episodes: eps, Hosts: config.Hosts{}, Expected: expected}
	shift, partial, err := Levels(context.Background(), hist, in)
	if err != nil || partial {
		t.Fatal(partial, err)
	}
	got := map[int64]string{}
	for _, m := range shift {
		got[m.ID] = m.To
	}
	if want := map[int64]string{1: "severe", 3: "severe", 6: LevelExpected, 7: "severe"}; !maps.Equal(got, want) {
		t.Errorf("levels %v, want %v", got, want)
	}

	sevs, moved := shift.Filter([]string{"warn", LevelExpected})
	if !slices.Equal(sevs, []string{"warn"}) || len(moved.In) != 1 || len(moved.Out) != 3 {
		t.Errorf("filter: %v %+v", sevs, moved)
	}
	cells := map[int64]map[string]map[string]int{at: {store.EvBrokerLeft: {"warn": 1}}}
	shift.Apply(cells, at-min, at+min, min, 0)
	if !maps.Equal(cells[at][store.EvBrokerLeft], map[string]int{"severe": 1}) {
		t.Errorf("cells: %v", cells)
	}

	in.Filter = store.EventFilter{Types: []string{store.EvISRShrunk}}
	if only, _, _ := Levels(context.Background(), hist, in); len(only) != 1 || only[0].ID != 3 {
		t.Errorf("under a type: %+v", only)
	}
}

// A flood of changes of the ISR takes neither the departures nor the periods that follow.
func TestLevelsUnderAFlood(t *testing.T) {
	const min = int64(60_000)
	at := 1000 * min
	hist := levelEventsFake{}
	for i := range levelEvents + 1 {
		hist = append(hist, store.Event{ID: int64(i + 10), Week: "w", Type: store.EvISRShrunk, Severity: "warn", Subject: "orders/1", TsHi: at})
	}
	hist = append(hist, store.Event{ID: 1, Week: "w", Type: store.EvBrokerLeft, Severity: "warn", Subject: "7", TsHi: at},
		store.Event{ID: 2, Week: "w", Type: store.EvBrokerLeft, Severity: "warn", Subject: "8", TsHi: at + 100*min})
	eps := []store.Episode{{Kind: diag.KindUnderMinISR, Items: []string{"orders"}, Severity: "severe", Opened: at + min},
		{Kind: diag.KindBrokerLost, Subject: "7", Severity: "severe", Opened: at + min},
		{Kind: diag.KindBrokerLost, Subject: "8", Severity: "severe", Opened: at + 101*min}}
	shift, _, err := Levels(context.Background(), hist, LevelsInput{From: at - min, To: at + 300*min, Episodes: eps})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{1, 2} {
		if !slices.ContainsFunc(shift, func(m Moved) bool { return m.ID == id && m.To == "severe" }) {
			t.Errorf("departure %d is not severe", id)
		}
	}
}
