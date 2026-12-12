package store

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func clientRows(at int64) []ClientSeen {
	return []ClientSeen{
		{Kind: ClientKindSince, Grp: "g", FirstMs: at, LastMs: at, JudgedMs: at},
		{Kind: ClientKindClient, Grp: "g", Name: "orders-enricher-4", FirstMs: at, LastMs: at, JudgedMs: at, Days: 2, GapMaxMs: 5, NewMs: 0, GoneMs: 0},
		{Kind: ClientKindHost, Name: "10.0.0.1", FirstMs: at, LastMs: at, JudgedMs: at, Days: 1, Grps: `["g"]`},
	}
}

// A marks.db made after C3b, before the table of the clients, takes it at the next opening, and keeps what it had.
func TestClientSeenMigratesAnOlderMarks(t *testing.T) {
	e := newHEnv(t)
	if err := e.h.PutMarks(e.ctx, []byte("kept")); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`DROP TABLE client_seen`, `PRAGMA user_version = ` + itoa(len(marksSchema)-1)} {
		if _, err := e.h.marks.ExecContext(e.ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	e.reopen()
	if got, _ := e.h.Marks(e.ctx); string(got) != "kept" {
		t.Errorf("marks lost: %q", got)
	}
	if rows, err := e.h.LoadClientSeen(e.ctx); err != nil || len(rows) != 0 {
		t.Errorf("%v %v", rows, err)
	}
}

// Two stops of 3 hours in a row: the shift of the first is kept at the second, and last_ms stays the true date.
func TestClientSeenShiftsEachStopAndKeepsTheLastSight(t *testing.T) {
	e := newHEnv(t)
	at := e.clk.Now().UnixMilli()
	if err := e.h.PutClientSeen(e.ctx, clientRows(at), nil); err != nil {
		t.Fatal(err)
	}
	for i := int64(1); i <= 2; i++ {
		e.clk.Advance(3 * time.Hour)
		e.reopen()
		rows, err := e.h.LoadClientSeen(e.ctx)
		if err != nil || len(rows) != 3 {
			t.Fatalf("%v %v", rows, err)
		}
		for _, r := range rows {
			if r.LastMs != at {
				t.Errorf("stop %d: last_ms of %s moved: %d", i, r.Kind, r.LastMs-at)
			}
			if want := at + i*3*time.Hour.Milliseconds(); r.JudgedMs < want || r.JudgedMs > want+int64(i)*2 {
				t.Errorf("stop %d: judged_ms of %s moved by %d ms, want about %d", i, r.Kind, r.JudgedMs-at, i*3*time.Hour.Milliseconds())
			}
		}
	}
}

// No row changed: the instant of the write moves all the same, and the rows stay as they were.
func TestClientSeenWithNoChangeMovesTheInstant(t *testing.T) {
	e := newHEnv(t)
	at := e.clk.Now().UnixMilli()
	if err := e.h.PutClientSeen(e.ctx, clientRows(at), nil); err != nil {
		t.Fatal(err)
	}
	e.clk.Advance(time.Hour)
	if err := e.h.PutClientSeen(e.ctx, nil, nil); err != nil {
		t.Fatal(err)
	}
	var saved int64
	if err := e.h.marks.QueryRowContext(e.ctx, `SELECT last_ms FROM client_seen WHERE kind = 'saved'`).Scan(&saved); err != nil || saved != e.clk.Now().UnixMilli() {
		t.Fatalf("saved %d %v", saved, err)
	}
	// A restart a minute later: the shift is one minute, not an hour and a minute.
	e.clk.Advance(time.Minute)
	e.reopen()
	rows, _ := e.h.LoadClientSeen(e.ctx)
	if got := rows[0].JudgedMs - at; got > time.Minute.Milliseconds()+5 {
		t.Errorf("shift %d ms", got)
	}
	want := clientRows(at)
	slices.SortFunc(want, func(a, b ClientSeen) int { return strings.Compare(a.Kind, b.Kind) })
	if !slices.EqualFunc(rows, want, func(a, b ClientSeen) bool {
		return a.Kind == b.Kind && a.LastMs == b.LastMs && a.Days == b.Days && a.Grps == b.Grps
	}) {
		t.Errorf("%+v", rows)
	}
}

// G18: an urgent write (the marker row) puts its rows and does not renew the instant of the write; a due write does.
func TestClientSeenUrgentWriteDoesNotRenewTheInstant(t *testing.T) {
	e := newHEnv(t)
	at := e.clk.Now().UnixMilli()
	row := ClientSeen{Kind: ClientKindClient, Grp: "g", Name: "a-1", FirstMs: at, LastMs: at, JudgedMs: at}
	if err := e.h.PutClientSeen(e.ctx, []ClientSeen{row, {Kind: ClientKindSaved, LastMs: at}}, nil); err != nil {
		t.Fatal(err)
	}
	e.clk.Advance(time.Hour)
	row2 := ClientSeen{Kind: ClientKindClient, Grp: "g", Name: "b-1", FirstMs: at, LastMs: at, JudgedMs: at}
	if err := e.h.PutClientSeen(e.ctx, []ClientSeen{row2, {Kind: ClientKindUrgent}}, nil); err != nil {
		t.Fatal(err)
	}
	saved := func() int64 {
		var v int64
		if err := e.h.marks.QueryRowContext(e.ctx, `SELECT last_ms FROM client_seen WHERE kind = 'saved'`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if got := saved(); got != at {
		t.Errorf("saved renewed by an urgent write: %d, want %d", got, at)
	}
	if n := len(names(mustLoad(t, e), ClientKindClient, "g")); n != 2 {
		t.Errorf("%d rows written, want 2", n)
	}
	if err := e.h.PutClientSeen(e.ctx, nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := saved(); got != e.clk.Now().UnixMilli() {
		t.Errorf("saved not renewed by a due write: %d", got)
	}
}

func mustLoad(t *testing.T, e *henv) []ClientSeen {
	t.Helper()
	rows, err := e.h.LoadClientSeen(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}
