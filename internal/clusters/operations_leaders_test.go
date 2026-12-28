package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/operations"
	"koncierge/internal/store"
)

// The journal says when each stop had its leaders back; a finished operation without it gives no march at all.
func TestOperationLeaderStopsLedAt(t *testing.T) {
	ev := func(subject string, ts int64, details string) store.Event {
		return store.Event{Type: store.EvBrokerRestarted, Subject: subject, TsLo: ts, TsHi: ts, Details: []byte(details)}
	}
	const h = int64(3_600_000)
	led := ledFrom([]store.Event{ev("1", 5*h, `{"led_at":18100000}`), ev("1", h, `{"led_at":3700000}`), ev("2", 2*h, `{}`)}, 6*h)
	defs := []operations.UnitDef{{ID: "1", Brokers: []int32{1}}, {ID: "2", Brokers: []int32{2}}}
	before := operations.Snapshot{Leaders: map[int32]int{1: 100, 2: 100}}
	stops := leaderStops(defs, []store.OperationUnit{{Unit: "1", Down: h - 60_000}}, before, led)
	if !slices.Equal(stops, []operations.LeaderStop{{Down: h - 60_000, LedAt: 3_700_000, Leaders: 100}}) || !slices.Equal(allLed(stops), stops) {
		t.Fatalf("led: %+v", stops)
	}
	stops = leaderStops(defs, []store.OperationUnit{{Unit: "1", Down: h - 60_000}, {Unit: "2", Down: 2*h - 60_000}}, before, led)
	if len(stops) != 2 || stops[1].LedAt != 0 || allLed(stops) != nil {
		t.Fatalf("not led: %+v", stops)
	}
}
