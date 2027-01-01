package clusters

import (
	"fmt"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// A group with no member has no window of reprocessing, whatever it validated before.
func TestAGroupWithNoMemberHasNoReprocessWindow(t *testing.T) {
	read := func(string) (*collector.Reprocess, string) {
		return &collector.Reprocess{Messages: 5, EveryMs: 1000}, ""
	}
	if w, why := reprocessOfGroup(read, &source.Group{Name: "g"}); w != nil || why != collector.ReprocessIdle {
		t.Errorf("no member: %v %q", w, why)
	}
	if w, why := reprocessOfGroup(read, &source.Group{Name: "g", Members: []source.Member{{}}}); w == nil || why != "" {
		t.Errorf("a member: %v %q", w, why)
	}
}

func TestPositionsGetTheirOwnRetentionLeft(t *testing.T) {
	lag := func(n int64) *int64 { return &n }
	const h = int64(3600_000)
	positions := []positionOut{
		{Topic: "a", Partition: 0, Lag: lag(10)}, // age 2 h of 10 h: 8 h left
		{Topic: "a", Partition: 1, Lag: lag(10)}, // age 12 h: reached, 0
		{Topic: "a", Partition: 2, Lag: lag(0)},  // caught up: nothing waits
		{Topic: "a", Partition: 3, Lag: lag(10)}, // not dated yet
		{Topic: "b", Partition: 0, Lag: lag(10)}, // kept for ever
		{Topic: "c", Partition: 0, Lag: lag(10)}, // compacted alone: no retention in the row
		{Topic: "a", Partition: 4, Lag: nil},     // no lag read
		{Topic: "d", Partition: 0, Lag: lag(10)}, // open: older than anything remembered, and a retention in bytes
		{Topic: "e", Partition: 0, Lag: lag(10)}, // read 1 h before done: the estimate (5 h) is what counts
	}
	rows := []diag.GroupLag{{Topic: "a", Retention: 10 * h}, {Topic: "b"}, {Topic: "c", Compacted: true},
		{Topic: "d", Retention: 10 * h, BytesToo: true}, {Topic: "e", Retention: 10 * h}}
	read, done := 100*h, 101*h // done: the reading ends after it began
	dates := func(topic string) map[int32]collector.Bracket {
		switch topic {
		case "d":
			return map[int32]collector.Bracket{0: {Since: read - 3*h, Until: read - 3*h, At: read - 4*h, Open: true}}
		case "e":
			return map[int32]collector.Bracket{0: {Since: done - 5*h, Until: read - 2*h, At: read - 5*h}}
		case "a":
		default:
			return map[int32]collector.Bracket{0: {Since: 0, Until: 0}}
		}
		return map[int32]collector.Bracket{
			0: {Since: done - 2*h, Until: read - 1*h - 1*h, At: read - 2*h},
			1: {Since: done - 12*h, Until: read - 11*h - 1*h, At: read - 12*h},
			2: {Since: read, Until: read, At: read},
		}
	}
	withRetentionLeft(positions, rows, dates, read)
	want := map[int]int64{0: 8 * h, 1: 0, 7: 6 * h, 8: 5 * h}
	if p := positions[7]; !p.RetentionLeftOpen || !p.RetentionBytesToo {
		t.Errorf("open and bytes_too: %+v", p)
	}
	if !positions[7].BehindOpen || positions[0].BehindOpen {
		t.Errorf("the age of an open bracket is a lower bound, a closed one is not: %v %v", positions[7].BehindOpen, positions[0].BehindOpen)
	}
	if p := positions[0]; p.RetentionLeftOpen || p.RetentionBytesToo {
		t.Errorf("a closed bracket, no bytes: %+v", p)
	}
	for i, p := range positions {
		w, has := want[i]
		switch {
		case has && (p.RetentionLeftMs == nil || *p.RetentionLeftMs != w):
			t.Errorf("position %d: %v, want %d", i, p.RetentionLeftMs, w)
		case !has && p.RetentionLeftMs != nil:
			t.Errorf("position %d: %d, want none", i, *p.RetentionLeftMs)
		}
	}
}

// The route of the group serves the time left of each position, from the dates that the collection gives the messages.
func TestTheGroupRouteServesTheRetentionLeftOfItsPositions(t *testing.T) {
	r, at := ageRig(t, 2, nil) // rt is kept 72 h; rg is 10 messages behind, stopped
	type page struct {
		Positions []struct {
			Partition int32  `json:"partition"`
			Left      *int64 `json:"retention_left_ms"`
			Open      bool   `json:"retention_left_open"`
		} `json:"positions"`
	}
	get := func() page {
		var p page
		if status := r.get("/api/v1/clusters/demo/groups/rg", &p); status != 200 {
			t.Fatalf("status %d", status)
		}
		return p
	}
	r.marksSay(at, 2*3600, 4*3600, false) // the message is between 2 and 4 hours old: 68 h left at the latest bound
	p := get()
	if len(p.Positions) != 2 {
		t.Fatalf("positions: %+v", p.Positions)
	}
	for _, po := range p.Positions {
		if po.Left == nil || abs(*po.Left-68*3600_000) > 5000 || po.Open {
			t.Errorf("partition %d: %v open %v, want about 68 h", po.Partition, po.Left, po.Open)
		}
	}
	r.marksSay(at, 2*3600, 4*3600, true)
	for _, po := range get().Positions {
		if !po.Open || po.Left == nil {
			t.Errorf("partition %d: open bracket not said: %v %v", po.Partition, po.Left, po.Open)
		}
	}
	r.c.commitDates = func(string, string) map[int32]collector.Bracket { return nil }
	for _, po := range get().Positions {
		if po.Left != nil {
			t.Errorf("partition %d: a figure without a date of the message", po.Partition)
		}
	}
}

// A group asked at a date says when the capture it stands on was taken, and how often the cluster is read: the screen of a rebalance
// needs both to tell a reading before its end from one after it. Live, only the rhythm.
func TestGroupAtADateSaysWhenItWasRead(t *testing.T) {
	r, first := ageRig(t, 2, nil)
	r.clk.Advance(2 * time.Minute)
	r.c.coll.CollectTopology(r.ctx)
	second := r.c.coll.Latest().Topology.At
	if second <= first*1000 {
		t.Fatalf("the second capture %d is not after the first %d", second, first*1000)
	}
	type answer struct {
		ReadAt  int64 `json:"read_at"`
		EveryMs int64 `json:"every_ms"`
	}
	var past, live answer
	between := first*1000 + 60_000
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/groups/rg?at=%d", between), &past); status != 200 {
		t.Fatalf("at a date: %d", status)
	}
	if past.ReadAt != first*1000 || past.EveryMs <= 0 {
		t.Errorf("at a date: read_at %d (want %d), every_ms %d", past.ReadAt, first*1000, past.EveryMs)
	}
	if status := r.get("/api/v1/clusters/demo/groups/rg", &live); status != 200 {
		t.Fatalf("live: %d", status)
	}
	if live.ReadAt != 0 || live.EveryMs <= 0 {
		t.Errorf("live: read_at %d (want none), every_ms %d", live.ReadAt, live.EveryMs)
	}
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}
