package operations

import (
	"encoding/json"
	"testing"

	"koncierge/internal/store"
)

func TestExpectedAt(t *testing.T) {
	const min = int64(60_000)
	op := store.Operation{Kind: "rolling_restart", Started: 100 * min, Ended: 200 * min}
	defs := []UnitDef{{ID: "m1", Brokers: []int32{1, 2}}, {ID: "m2", Brokers: []int32{3}}}
	units := []store.OperationUnit{
		{Unit: "m1", Down: 110 * min, Synced: 120 * min},
		{Unit: "m2", Down: 150 * min}, // never synced: down until the operation ended
		{Unit: "gone", Down: 110 * min, Synced: 190 * min},
	}
	ev := func(typ, subject string, at int64, details map[string]any) store.Event {
		raw, _ := json.Marshal(details)
		return store.Event{Type: typ, Subject: subject, TsHi: at, Details: raw}
	}
	removed := func(ids ...int32) map[string]any { return map[string]any{"removed": ids} }
	for _, c := range []struct {
		name string
		ev   store.Event
		want bool
	}{
		{"left while down", ev(store.EvBrokerLeft, "2", 110*min, nil), true},
		{"left long after", ev(store.EvBrokerLeft, "2", 130*min, nil), false},
		{"joined, never synced", ev(store.EvBrokerJoined, "3", 190*min, nil), true},
		{"joined after the end", ev(store.EvBrokerJoined, "3", 210*min, nil), false},
		{"leader in the window", ev(store.EvLeaderChanged, "orders/0", 140*min, nil), true},
		{"leader of a finished operation, later", ev(store.EvLeaderChanged, "orders/0", 300*min, nil), false},
		{"isr shrunk", ev(store.EvISRShrunk, "orders/0", 112*min, removed(1, 2)), true},
		{"isr expanded", ev(store.EvISRExpanded, "orders/0", 118*min, map[string]any{"added": []int32{1}}), true},
		{"isr half in cause", ev(store.EvISRShrunk, "orders/0", 112*min, removed(1, 3)), false},
		{"isr with no broker", ev(store.EvISRShrunk, "orders/0", 112*min, nil), false},
		{"unit gone from the topology", ev(store.EvBrokerLeft, "9", 115*min, nil), false},
		{"offline is never expected", ev(store.EvPartitionOffline, "orders/0", 112*min, map[string]any{"from": 1}), false},
	} {
		if got := ExpectedAt(op, units, defs, c.ev); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	over := []store.OperationUnit{{Unit: "m1", Down: 110 * min, Overlap: true}}
	if ExpectedAt(op, over, defs, ev(store.EvBrokerLeft, "1", 111*min, nil)) {
		t.Error("a unit beyond the parallelism expects nothing")
	}
	// Stopped twice: only the latest dates are kept, the earlier stop stays expected.
	twice := []store.OperationUnit{{Unit: "m1", Down: 150 * min, Synced: 160 * min, Restarts: 2}}
	if !ExpectedAt(op, twice, defs, ev(store.EvBrokerLeft, "1", 111*min, nil)) {
		t.Error("the earlier stop of a unit restarted twice is expected")
	}
	if ExpectedAt(op, twice, defs, ev(store.EvBrokerLeft, "1", 90*min, nil)) {
		t.Error("nothing is expected before the operation")
	}
	if ExpectedAt(store.Operation{Start: 100 * min}, units, defs, ev(store.EvLeaderChanged, "orders/0", 140*min, nil)) {
		t.Error("a programmed operation expects nothing")
	}
	up := store.Operation{Kind: store.OperationVersionUpgrade, Started: 100 * min}
	release := ev(store.EvBrokerReleaseChanged, "1", 140*min, nil)
	if !ExpectedAt(up, nil, nil, release) || ExpectedAt(op, units, defs, release) {
		t.Error("a new release is expected of a version upgrade only")
	}
}

// A unit marked done is no longer followed: what it expects stops at the marking, or at its return when that date is unknown.
func TestExpectedStopsAtTheMarking(t *testing.T) {
	const min = int64(60_000)
	op := store.Operation{Kind: "rolling_restart", Started: 100 * min, Ended: 500 * min}
	defs := []UnitDef{{ID: "m1", Brokers: []int32{1}}}
	for name, u := range map[string]store.OperationUnit{
		"dated":        {Unit: "m1", State: store.UnitMarked, Down: 110 * min, MarkedAt: 130 * min},
		"date unknown": {Unit: "m1", State: store.UnitMarked, Down: 110 * min, Back: 130 * min},
	} {
		units := []store.OperationUnit{u}
		for at, want := range map[int64]bool{120 * min: true, 310 * min: false} {
			ev := store.Event{Type: store.EvBrokerLeft, Subject: "1", TsHi: at}
			if got := ExpectedAt(op, units, defs, ev); got != want {
				t.Errorf("%s, past at %d: %v", name, at/min, got)
			}
			st := State{Op: store.Operation{Kind: op.Kind, Started: op.Started}, Units: units, Defs: defs}
			st.Op.Start, st.Op.End = 100*min, 500*min
			if got := ExpectsEvent(st, ev, 320*min); got != want {
				t.Errorf("%s, live at %d: %v", name, at/min, got)
			}
		}
	}
}
