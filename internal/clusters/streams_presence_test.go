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
