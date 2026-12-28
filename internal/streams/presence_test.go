package streams

import "testing"

func pmem(id string, parts ...int32) Member {
	return Member{ID: "m-" + id, ClientID: "app-" + id + "-StreamThread-1-consumer", Host: "/hr",
		Assigned: map[string][]int32{"t": parts}}
}

const hr = int64(3600 * 1000)

func TestPresenceSpansAndRebalances(t *testing.T) {
	now := 10 * 24 * hr
	from := now - PresenceWindow
	ivs := []GroupInterval{
		{From: from - 5*hr, To: from + 10*hr, Members: []Member{pmem("0", 0, 1), pmem("1", 2, 3)}},
		{From: from + 10*hr, To: from + 20*hr, Members: []Member{pmem("0", 0, 1, 2, 3)}}, // 1 leaves
		{From: from + 22*hr, To: 0, Members: []Member{pmem("0", 0, 1), pmem("1", 2, 3)}}, // 2 hr of nobody, then 1 is back
	}
	p := PresenceOf(ivs, now, from-5*hr)
	if p.TooShort {
		t.Errorf("history starts before the window: TooShort")
	}
	if len(p.Instances) != 2 || p.Instances[0].ID != "app-0" {
		t.Fatalf("instances: %+v", p.Instances)
	}
	// app-0: one span from the start of the window to the end of the second interval, then one from 22 hr to now
	s0 := p.Instances[0].Spans
	if len(s0) != 2 || s0[0] != (Span{from, from + 20*hr}) || s0[1] != (Span{from + 22*hr, now}) {
		t.Errorf("spans of app-0: %+v", s0)
	}
	s1 := p.Instances[1].Spans
	if len(s1) != 2 || s1[0] != (Span{from, from + 10*hr}) {
		t.Errorf("spans of app-1: %+v", s1)
	}
	// the first interval is before the window: no rebalance for it; departure at 10 hr, arrival at 22 hr
	want := []Rebalance{{from + 10*hr, "departure"}, {from + 22*hr, "arrival"}}
	if len(p.Rebalances) != 2 || p.Rebalances[0] != want[0] || p.Rebalances[1] != want[1] {
		t.Errorf("rebalances: %+v", p.Rebalances)
	}
}

func TestPresenceTooShort(t *testing.T) {
	now := 10 * 24 * hr
	ivs := []GroupInterval{{From: now - 24*hr, To: 0, Members: []Member{pmem("0", 0)}}}
	p := PresenceOf(ivs, now, 0)
	if !p.TooShort || p.Since != now-24*hr {
		t.Errorf("one day of history: %+v", p)
	}
	if got := p.Instances[0].Spans; len(got) != 1 || got[0].From != now-24*hr {
		t.Errorf("the span starts at the history, not at the window: %+v", got)
	}
	if e := PresenceOf(nil, now, 0); !e.TooShort || len(e.Instances) != 0 || e.Instances == nil {
		t.Errorf("no interval: %+v", e)
	}
	// a state change alone is no rebalance
	same := []GroupInterval{{From: now - 30*hr, To: now - 20*hr, Members: []Member{pmem("0", 0)}}, {From: now - 20*hr, Members: []Member{pmem("0", 0)}}}
	if q := PresenceOf(same, now, now-30*hr); len(q.Rebalances) != 0 || len(q.Instances[0].Spans) != 1 {
		t.Errorf("same members: %+v", q)
	}
}

// The machine of an instance is the last one it was seen on; a reading without it does not erase it.
func TestPresenceKeepsTheLastHost(t *testing.T) {
	now := 10 * 24 * hr
	at := func(from int64, host string) GroupInterval {
		m := pmem("0", 0)
		m.Host = host
		return GroupInterval{From: now - from*hr, To: now - (from-1)*hr, Members: []Member{m}}
	}
	p := PresenceOf([]GroupInterval{at(3, "/a"), at(2, "/b"), at(1, "")}, now, 0)
	if len(p.Instances) != 1 || p.Instances[0].Host != "/b" {
		t.Fatalf("%+v", p.Instances)
	}
}

// One client.id set in the configuration names an instance on each machine: the departure of one is seen.
func TestPresenceSeparatesTheMachinesOfOneIdentifier(t *testing.T) {
	now := 10 * 24 * hr
	on := func(host string, p int32) Member {
		m := pmem("0", p)
		m.ID, m.Host = "m-"+host, host
		return m
	}
	p := PresenceOf([]GroupInterval{
		{From: now - 10*hr, To: now - 5*hr, Members: []Member{on("/h1", 0), on("/h2", 1), on("/h3", 2)}},
		{From: now - 5*hr, Members: []Member{on("/h2", 1), on("/h3", 2)}},
	}, now, 0)
	if len(p.Instances) != 3 || p.Instances[0].Host != "/h1" || p.Instances[2].Host != "/h3" || p.Instances[0].Spans[0].To != now-5*hr {
		t.Fatalf("instances: %+v", p.Instances)
	}
	if len(p.Rebalances) != 1 || p.Rebalances[0].Kind != "departure" {
		t.Fatalf("rebalances: %+v", p.Rebalances)
	}
}
