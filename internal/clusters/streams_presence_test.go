package clusters

import (
	"testing"

	"koncierge/internal/source"
	"koncierge/internal/store"
	"koncierge/internal/streams"
)

func TestStreamsPresenceFromGroupIntervals(t *testing.T) {
	const hr = int64(3600 * 1000)
	now := 20 * 24 * hr
	m := func(id string) source.Member {
		return source.Member{ID: "m-" + id, ClientID: "app-" + id + "-StreamThread-1-consumer", ClientHost: "/h", Assigned: map[string][]int32{"t": {0}}}
	}
	spans := []store.GroupSpan{
		{From: now - streams.PresenceWindow, To: now - 100*hr, ProtocolType: "streams", Members: []source.Member{m("0"), m("1")}},
		{From: now - 100*hr, To: now - 90*hr, ProtocolType: "", Members: nil}, // listed, not described: unknown
		{From: now - 90*hr, To: now, ProtocolType: "streams", Members: []source.Member{m("0")}},
	}
	p := streamsPresenceFrom(spans, now-30*24*hr, now)
	if p.TooShort || len(p.Instances) != 2 {
		t.Fatalf("presence: %+v", p)
	}
	if got := p.Instances[1].Spans; len(got) != 1 || got[0].To != now-100*hr {
		t.Errorf("app-1 left before the unknown interval: %+v", got)
	}
	if got := p.Instances[0].Spans; len(got) != 2 {
		t.Errorf("app-0 is absent over the unknown interval: %+v", got)
	}
	if len(p.Rebalances) != 0 {
		t.Errorf("no rebalance is told across an interval that is not known: %+v", p.Rebalances)
	}
	if q := streamsPresenceFrom(spans, now-3*24*hr, now); !q.TooShort {
		t.Errorf("history of 3 days: %+v", q)
	}
}

// The presence counts the rebalances that the journal of the group counts, not the changes it saw between two readings: a baseline
// is no rebalance, and a journal with nothing for the group says nothing.
func TestCountedDatesOfAGroupJournal(t *testing.T) {
	ev := func(at int64, counted bool) store.Event {
		d := `{"counted":false}`
		if counted {
			d = `{"counted":true}`
		}
		return store.Event{Type: store.EvGroupRebalanced, Subject: "app", TsHi: at, Details: []byte(d)}
	}
	got := countedDates([]store.Event{ev(300, true), ev(200, false), ev(100, true)}) // newest first
	if len(got) != 2 || got[0] != 100 || got[1] != 300 {
		t.Errorf("two counted of three, oldest first: %v", got)
	}
	if got := countedDates([]store.Event{ev(100, false)}); got == nil || len(got) != 0 {
		t.Errorf("events and none counted is a 0, not an absence: %#v", got)
	}
	if countedDates(nil) != nil {
		t.Error("no event: the journal says nothing")
	}
}
