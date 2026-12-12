package collector

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/store"
)

func hostRead(group string, pairs ...string) []GroupSeen {
	var ms []MemberSeen
	for i := 0; i+1 < len(pairs); i += 2 {
		ms = append(ms, MemberSeen{ClientID: pairs[i], Host: pairs[i+1]})
	}
	return []GroupSeen{{Name: group, Read: true, Members: ms}}
}

// A silence of the whole collection (no reading for 3 h) is time not observed: a client present on both sides keeps its gap_max,
// and the addresses too.
func TestClientsSilenceIsNotObserved(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0 - 30*dMs)
	for day := int64(0); day <= 8; day++ {
		tr.Observe(t0+day*dMs, hostRead("g", "stay-1", "h-1"))
	}
	tr.muteAfter = 10 * 60 * 1000
	base := t0 + 8*dMs
	tr.Observe(base+hMs, hostRead("g", "stay-1", "h-1"))
	gapC, gapH := tr.groups["g"].rows["stay-1"].GapMaxMs, tr.hosts["h-1"].GapMaxMs
	tr.Observe(base+4*hMs, hostRead("g", "stay-1", "h-1")) // 3 h of silence
	if got := tr.groups["g"].rows["stay-1"].GapMaxMs; got != gapC {
		t.Errorf("the silence counts as an absence of the client: gap_max %d -> %d", gapC, got)
	}
	if got := tr.hosts["h-1"].GapMaxMs; got != gapH {
		t.Errorf("the silence counts as an absence of the address: gap_max %d -> %d", gapH, got)
	}
}

// Mute for 3 h (the clock goes on, the writes of the marks too, nothing is read), then a restart: the 3 h are counted from the
// last reading, not from the last write.
func TestClientsMuteThenRestart(t *testing.T) {
	r := newRig(t)
	r.run(20)
	r.coll.flush(r.ctx)
	rows, err := r.hist.LoadClientSeen(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var before store.ClientSeen
	for _, row := range rows {
		if row.Kind == store.ClientKindSince && row.Grp != "" {
			before = row
		}
	}
	if before.Grp == "" {
		t.Fatalf("no since row: %+v", rows)
	}
	r.clk.Advance(3 * time.Hour)
	r.coll.flush(r.ctx) // the write of the marks goes on while nothing is read
	r.hist.Close()
	r.open()
	rows, err = r.hist.LoadClientSeen(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.Kind == store.ClientKindSince && row.Grp == before.Grp {
			if moved := row.JudgedMs - before.JudgedMs; moved < (3 * time.Hour).Milliseconds() {
				t.Errorf("the mute is not time not observed: judged_ms moved by %d ms", moved)
			}
			return
		}
	}
	t.Fatal("the group lost its follow")
}

// The history is suspended at a due date: nothing is written, nothing is lost, and the next due date writes the rows.
func TestClientsSuspendedDiskLosesNothing(t *testing.T) {
	r := newRig(t)
	r.run(20)
	real := r.coll.putClients
	calls := 0
	r.coll.putClients = func(context.Context, []store.ClientSeen, []store.ClientSeenKey) error {
		calls++
		return store.ErrSuspended
	}
	r.coll.flush(r.ctx)
	r.clk.Advance(2 * time.Hour)
	r.coll.flush(r.ctx)
	if calls == 0 {
		t.Fatal("the suspended write was not tried")
	}
	r.coll.putClients = real
	r.clk.Advance(2 * time.Hour)
	r.coll.flush(r.ctx)
	rows, err := r.hist.LoadClientSeen(r.ctx)
	if err != nil || len(rows) == 0 {
		t.Fatalf("the rows were lost: %v %v", rows, err)
	}
}

// A hard stop during the priming: what was learned after the last write is lost, and the priming resumes at the same point, so
// nothing learned again is said new; once the 24 h are observed, a new name is said.
func TestClientsHardStopWhilePriming(t *testing.T) {
	r := newRig(t)
	t0 := r.clk.Now().UnixMilli()
	tr := NewClientTracker(t0)
	tr.Observe(t0, read("g", "a-1"))
	rows := tr.Dirty()
	rows = append(rows, store.ClientSeen{Kind: store.ClientKindSaved, LastMs: t0})
	if err := r.hist.PutClientSeen(r.ctx, rows, nil); err != nil {
		t.Fatal(err)
	}
	tr.Observe(t0+hMs, read("g", "a-1", "b-1")) // never written: the stop is hard
	r.clk.Advance(time.Hour)
	loaded, err := r.hist.LoadClientSeen(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	now := r.clk.Now().UnixMilli()
	tr2 := NewClientTracker(now)
	tr2.Load(loaded)
	tr2.Resume(now)
	for h := int64(0); h <= 24; h++ { // hourly: the 24 h are observed from the first sight, the hour of the stop not counted
		if d := tr2.Observe(now+h*hMs, read("g", "a-1", "b-1", "c-1")); len(d) != 0 && h < 24 {
			t.Fatalf("hour %d: said new while priming: %+v", h, d)
		}
	}
	said := tr2.Observe(now+25*hMs, read("g", "a-1", "b-1", "c-1", "d-1"))
	if len(said) != 1 || len(said[0].New) != 1 || said[0].New[0] != "d-1" {
		t.Fatalf("the priming did not end: %+v", said)
	}
}

// 90 observed days after the last sight a name is forgotten in memory too, and its key goes to the disk; a group not read for 90
// calendar days goes whole, with its addresses.
func TestClientsForgetIn90Days(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0 - 30*dMs)
	for day := int64(0); day <= 8; day++ {
		tr.Observe(t0+day*dMs, hostRead("g", "stay-1", "h-1", "batch-1", "h-2"))
	}
	for day := int64(9); day <= 100; day++ {
		tr.Observe(t0+day*dMs, hostRead("g", "stay-1", "h-1"))
	}
	keys := tr.Forget(t0 + 100*dMs)
	if tr.groups["g"].rows["batch-1"] != nil || tr.hosts["h-2"] != nil {
		t.Fatal("a name not seen for 90 observed days stays in memory")
	}
	if tr.groups["g"].rows["stay-1"] == nil || tr.hosts["h-1"] == nil {
		t.Fatal("a name in sight was forgotten")
	}
	want := map[store.ClientSeenKey]bool{{Kind: store.ClientKindClient, Grp: "g", Name: "batch-1"}: true, {Kind: store.ClientKindHost, Name: "h-2"}: true}
	for _, k := range keys {
		delete(want, k)
	}
	if len(want) != 0 {
		t.Errorf("keys not given to the disk: %+v (got %+v)", want, keys)
	}
	tr.Forget(t0 + 100*dMs + 91*dMs)
	if len(tr.groups) != 0 || len(tr.hosts) != 0 || tr.hostFollowed {
		t.Errorf("a group not read for 91 days stays: %d groups, %d addresses", len(tr.groups), len(tr.hosts))
	}
}
