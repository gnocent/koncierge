package store

import (
	"fmt"
	"testing"
	"time"
)

func names(rows []ClientSeen, kind, grp string) map[string]ClientSeen {
	out := map[string]ClientSeen{}
	for _, r := range rows {
		if r.Kind == kind && r.Grp == grp {
			out[r.Name] = r
		}
	}
	return out
}

// The 501st name drops the one of the oldest last sight, never the newcomer; the "since" stays and says when.
func TestClientSeenEvictsTheOldestNotTheNewcomer(t *testing.T) {
	e := newHEnv(t)
	at := e.clk.Now().UnixMilli()
	rows := []ClientSeen{{Kind: ClientKindSince, Grp: "g", FirstMs: at, LastMs: at, JudgedMs: at}}
	for i := 0; i < clientNamesMax; i++ {
		rows = append(rows, ClientSeen{Kind: ClientKindClient, Grp: "g", Name: fmt.Sprintf("c%03d", i), FirstMs: at, LastMs: at + int64(i), JudgedMs: at + int64(i)})
	}
	if err := e.h.PutClientSeen(e.ctx, rows, nil); err != nil {
		t.Fatal(err)
	}
	e.clk.Advance(time.Hour)
	newcomer := ClientSeen{Kind: ClientKindClient, Grp: "g", Name: "zz-new", FirstMs: at + 3_600_000, LastMs: at + 3_600_000, JudgedMs: at + 3_600_000}
	if err := e.h.PutClientSeen(e.ctx, []ClientSeen{newcomer}, nil); err != nil {
		t.Fatal(err)
	}
	e.reopen()
	got, _ := e.h.LoadClientSeen(e.ctx)
	n := names(got, ClientKindClient, "g")
	if len(n) != clientNamesMax {
		t.Fatalf("%d names", len(n))
	}
	if _, ok := n["c000"]; ok {
		t.Error("the oldest stayed")
	}
	if _, ok := n["zz-new"]; !ok {
		t.Error("the newcomer was dropped")
	}
	if s := names(got, ClientKindSince, "g")[""]; s.EvictedMs == 0 || s.FirstMs != at {
		t.Errorf("since %+v", s)
	}
}

func TestClientSeenEvictsAddressesOfTheCluster(t *testing.T) {
	old := clientHostsMax
	clientHostsMax = 3
	defer func() { clientHostsMax = old }()
	e := newHEnv(t)
	at := e.clk.Now().UnixMilli()
	rows := []ClientSeen{{Kind: ClientKindSince, FirstMs: at, LastMs: at, JudgedMs: at}}
	for i := 0; i < 4; i++ {
		rows = append(rows, ClientSeen{Kind: ClientKindHost, Name: fmt.Sprintf("h%d", i), FirstMs: at, LastMs: at + int64(i), JudgedMs: at + int64(i), Grps: `["g"]`})
	}
	if err := e.h.PutClientSeen(e.ctx, rows, nil); err != nil {
		t.Fatal(err)
	}
	e.reopen()
	got, _ := e.h.LoadClientSeen(e.ctx)
	h := names(got, ClientKindHost, "")
	if _, ok := h["h0"]; len(h) != 3 || ok {
		t.Errorf("%v", h)
	}
	if names(got, ClientKindSince, "")[""].EvictedMs == 0 {
		t.Error("no evicted_ms")
	}
}

// A stop of 100 days: the group is forgotten whole, its "since" too, and the address that served only it. A group
// read 89 days ago stays, one read 91 days ago goes. A row seen 90 observed days ago goes, not before.
func TestClientSeenForgets(t *testing.T) {
	day := 24 * time.Hour
	e := newHEnv(t)
	at := e.clk.Now().UnixMilli()
	rows := []ClientSeen{
		{Kind: ClientKindSince, Grp: "old", FirstMs: at, LastMs: at, JudgedMs: at},
		{Kind: ClientKindClient, Grp: "old", Name: "a", FirstMs: at, LastMs: at, JudgedMs: at},
		{Kind: ClientKindHost, Name: "only-old", FirstMs: at, LastMs: at, JudgedMs: at, Grps: `["old"]`},
		{Kind: ClientKindHost, Name: "both", FirstMs: at, LastMs: at, JudgedMs: at, Grps: `["old","live"]`},
		{Kind: ClientKindSince, Grp: "live", FirstMs: at, LastMs: at, JudgedMs: at},
		{Kind: ClientKindClient, Grp: "live", Name: "b", FirstMs: at, LastMs: at, JudgedMs: at},
	}
	if err := e.h.PutClientSeen(e.ctx, rows, nil); err != nil {
		t.Fatal(err)
	}
	// 100 days later the group "live" was read again; "old" was not.
	e.clk.Advance(100 * day)
	now := e.clk.Now().UnixMilli()
	if err := e.h.PutClientSeen(e.ctx, []ClientSeen{
		{Kind: ClientKindSince, Grp: "live", FirstMs: at, LastMs: now, JudgedMs: at},
		{Kind: ClientKindClient, Grp: "live", Name: "b", FirstMs: at, LastMs: now, JudgedMs: now},
		{Kind: ClientKindHost, Name: "both", FirstMs: at, LastMs: now, JudgedMs: now, Grps: `["old","live"]`},
	}, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := e.h.LoadClientSeen(e.ctx)
	if len(names(got, ClientKindClient, "old")) != 0 || len(names(got, ClientKindSince, "old")) != 0 {
		t.Errorf("the group stayed: %+v", got)
	}
	h := names(got, ClientKindHost, "")
	if _, ok := h["only-old"]; ok || h["both"].Grps != `["live"]` {
		t.Errorf("hosts %+v", h)
	}
	if len(names(got, ClientKindClient, "live")) != 1 {
		t.Errorf("%+v", got)
	}
}

func TestClientSeenGroupUnreadFor89And91Days(t *testing.T) {
	day := 24 * time.Hour
	for _, tc := range []struct {
		days time.Duration
		kept bool
	}{{89, true}, {91, false}} {
		e := newHEnv(t)
		at := e.clk.Now().UnixMilli()
		if err := e.h.PutClientSeen(e.ctx, []ClientSeen{
			{Kind: ClientKindSince, Grp: "g", FirstMs: at, LastMs: at, JudgedMs: at},
			{Kind: ClientKindClient, Grp: "g", Name: "a", FirstMs: at, LastMs: at, JudgedMs: at},
			{Kind: ClientKindHost, Name: "h", FirstMs: at, LastMs: at, JudgedMs: at, Grps: `["g"]`},
		}, nil); err != nil {
			t.Fatal(err)
		}
		// The group is refused, then the readings go on: the clock moves, the group is not read, the shift (not observed) is applied by the collector.
		e.clk.Advance(tc.days * day)
		if err := e.h.PutClientSeen(e.ctx, nil, nil); err != nil {
			t.Fatal(err)
		}
		e.reopen()
		got, _ := e.h.LoadClientSeen(e.ctx)
		if kept := len(got) == 3; kept != tc.kept {
			t.Errorf("%d days: %d rows", tc.days, len(got))
		}
	}
}

// 90 observed days: a row whose last sight is older than that on the clock but whose judged_ms was moved on stays.
func TestClientSeenForgetsAfterNinetyObservedDays(t *testing.T) {
	day := 24 * time.Hour
	e := newHEnv(t)
	at := e.clk.Now().UnixMilli()
	// "since" read now (the group lives); "a" last seen 91 days ago on judged_ms, "b" 91 days ago on last_ms but judged 10 days ago.
	now := at + 120*day.Milliseconds()
	e.clk.Advance(120 * day)
	if err := e.h.PutClientSeen(e.ctx, []ClientSeen{
		{Kind: ClientKindSince, Grp: "g", FirstMs: at, LastMs: now, JudgedMs: at},
		{Kind: ClientKindClient, Grp: "g", Name: "a", FirstMs: at, LastMs: now - 91*day.Milliseconds(), JudgedMs: now - 91*day.Milliseconds()},
		{Kind: ClientKindClient, Grp: "g", Name: "b", FirstMs: at, LastMs: now - 91*day.Milliseconds(), JudgedMs: now - 10*day.Milliseconds()},
		{Kind: ClientKindClient, Grp: "g", Name: "c", FirstMs: at, LastMs: now - 89*day.Milliseconds(), JudgedMs: now - 89*day.Milliseconds()},
	}, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := e.h.LoadClientSeen(e.ctx)
	n := names(got, ClientKindClient, "g")
	if _, a := n["a"]; a || len(n) != 2 {
		t.Errorf("%v", n)
	}
}

// G19: the bounds are enforced at the due date of the marks, not by the urgent write that goes with a capture.
func TestClientSeenBoundsAtTheDueDateOnly(t *testing.T) {
	e := newHEnv(t)
	at := e.clk.Now().UnixMilli()
	rows := []ClientSeen{{Kind: ClientKindSince, Grp: "g", FirstMs: at, LastMs: at, JudgedMs: at}}
	for i := 0; i < clientNamesMax+3; i++ {
		rows = append(rows, ClientSeen{Kind: ClientKindClient, Grp: "g", Name: fmt.Sprintf("c%03d", i), FirstMs: at, LastMs: at + int64(i), JudgedMs: at + int64(i)})
	}
	if err := e.h.PutClientSeen(e.ctx, append(rows, ClientSeen{Kind: ClientKindUrgent}), nil); err != nil {
		t.Fatal(err)
	}
	var stored int // read in the table: the load enforces the bounds too
	if err := e.h.marks.QueryRowContext(e.ctx, `SELECT COUNT(*) FROM client_seen WHERE kind = 'client'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != clientNamesMax+3 {
		t.Fatalf("an urgent write evicted: %d names", stored)
	}
	if err := e.h.PutClientSeen(e.ctx, nil, nil); err != nil {
		t.Fatal(err)
	}
	n := names(mustLoad(t, e), ClientKindClient, "g")
	if len(n) != clientNamesMax {
		t.Fatalf("a due write left %d names", len(n))
	}
	if _, ok := n["c002"]; ok {
		t.Error("the oldest stayed")
	}
}
