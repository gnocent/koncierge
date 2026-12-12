package clusters

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/store"
)

// A change that a job explains is not a bar; two others less than five minutes apart make one bar of two; a third more than five
// minutes after the last makes a second bar.
func TestOutsideBarsJoinTheChangesNoJobExplains(t *testing.T) {
	ctx := context.Background()
	base := time.UnixMilli(2_000_000_000)
	clk := clock.NewManual(base)
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	items := []store.MoveItem{{Topic: "orders", Partition: 1, Before: []int32{1}, After: []int32{2}}}
	id, err := st.CreateMoveJob(ctx, store.MoveJob{Cluster: "atelier", Kind: "placement.move", Target: "orders", Actor: "x", Rate: 1}, items)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.MarkMoveItems(ctx, id, items, store.ReachSent); err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Minute)
	if err := st.SetMoveState(ctx, id, store.MoveDone, ""); err != nil {
		t.Fatal(err)
	}
	// Newest first, as a history gives them. The job explains partition 1 only, at the start.
	at := func(d time.Duration) int64 { return base.Add(d).UnixMilli() }
	rep := func(eid int64, p string, d time.Duration) store.Event {
		return store.Event{ID: eid, TsLo: at(d) - 1000, TsHi: at(d), Type: store.EvReplicasChanged, Subject: "orders/" + p, Week: "2026-W48"}
	}
	hist := &fakeHistory{events: []store.Event{
		rep(4, "7", 30*time.Minute), // 6 min after the previous one: a second bar
		rep(3, "6", 24*time.Minute), //
		rep(2, "5", 20*time.Minute), // 4 min before: one bar of two
		rep(1, "1", 30*time.Second), // tied to the job
	}}
	interval := func(string) time.Duration { return 30 * time.Second }
	got, err := outsideBarsOf(ctx, []ChangeSource{{ID: "atelier", History: hist}}, st, interval, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := []OutsideBar{{From: at(20 * time.Minute), To: at(24 * time.Minute), Count: 2}, {From: at(30 * time.Minute), To: at(30 * time.Minute), Count: 1}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("bars %+v, want %+v", got, want)
	}
}
