package operations

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

func newWatcher(g *rig, journal func(context.Context, int64) ([]SeenJournal, bool, error)) *Watcher {
	return NewWatcher(WatchDeps{Cluster: "c", Store: g.st, Clock: g.clk, Journal: journal,
		Input: func(context.Context) (diag.Input, bool) { return g.f.input(), g.ok }})
}

func (g *rig) tick(w *Watcher, to int64) {
	g.t.Helper()
	g.f.at = to
	g.clk.Set(time.UnixMilli(to))
	if err := w.Once(context.Background()); err != nil {
		g.t.Fatal(err)
	}
}

func (g *rig) seen() []store.SeenRestart {
	rows, err := g.st.SeenRestarts(context.Background(), "c", 0, 1<<50)
	if err != nil {
		g.t.Fatal(err)
	}
	return rows
}

// Absent when an operation starts: its row goes. Away during an operation and back after it: no row at all.
func TestWatchBoundariesOfAnOperation(t *testing.T) {
	g := newRig(t)
	read := func(context.Context, int64) ([]SeenJournal, bool, error) { return nil, true, nil }
	w := newWatcher(g, read)
	for at := int64(1_000_000); at <= 1_060_000; at += 30_000 {
		g.tick(w, at)
	}
	g.f.stop(3)
	g.tick(w, 1_090_000)
	if rows := g.seen(); len(rows) != 1 || rows[0].Broker != 3 || rows[0].State != SeenDown {
		t.Fatalf("away without operation: %+v", rows)
	}
	g.declare(1_100_000, 1_400_000, "broker")
	g.clk.Set(time.UnixMilli(1_100_000))
	g.step()
	g.tick(w, 1_120_000)
	if rows := g.seen(); len(rows) != 0 {
		t.Fatalf("absent at the start of an operation: the row goes: %+v", rows)
	}
	// Away during the operation, back after its end: nothing is seen.
	g.f.stop(5)
	g.tick(w, 1_150_000)
	g.clk.Set(time.UnixMilli(1_400_000))
	g.step()
	g.f.start(true, 3, 5)
	g.tick(w, 1_430_000)
	g.tick(w, 1_460_000)
	if rows := g.seen(); len(rows) != 0 {
		t.Fatalf("away during an operation, back after it: %+v", rows)
	}
	if _, ok := g.r.Current(); ok {
		t.Fatal("the watch must give no operation state")
	}
}

// The journal failing does not stop the captures and deduces nothing; a Koncierge restarted during the absence says no_before;
// nothing is written when nothing moves.
func TestWatchJournalFailsAndResume(t *testing.T) {
	g := newRig(t)
	fail := func(context.Context, int64) ([]SeenJournal, bool, error) { return nil, false, context.DeadlineExceeded }
	w := newWatcher(g, fail)
	for at := int64(1_000_000); at <= 1_060_000; at += 30_000 {
		g.tick(w, at)
	}
	g.f.stop(3)
	g.tick(w, 1_090_000)
	if rows := g.seen(); len(rows) != 1 {
		t.Fatalf("seen away although the journal failed: %+v", rows)
	}
	w = newWatcher(g, fail) // Koncierge restarted while the broker is away
	g.tick(w, 1_120_000)
	g.f.start(true, 3)
	g.tick(w, 1_150_000)
	rows := g.seen()
	if len(rows) != 1 || rows[0].State != SeenNoBefore || rows[0].Back != 1_150_000 {
		t.Fatalf("no_before: %+v", rows)
	}
	g.tick(w, 1_180_000)
	if again := g.seen(); len(again) != 1 || again[0].State != SeenNoBefore {
		t.Fatalf("nothing moves: %+v", again)
	}
}

// 75 000 partitions: one step of the follow-up stays under a second (a threshold of time: on a slow machine, say it, do not fix it).
func TestWatchStepAt75000Partitions(t *testing.T) {
	g := newRig(t)
	ps := make([]source.Partition, 0, 75_000)
	for p := range 75_000 {
		rep := []int32{int32(p%8) + 1, int32((p+1)%8) + 1, int32((p+2)%8) + 1}
		ps = append(ps, source.Partition{ID: int32(p), Leader: rep[0], Replicas: rep, ISR: append([]int32(nil), rep...)})
	}
	g.f.topics = []source.Topic{{Name: "big", Partitions: ps, MinISR: 1}}
	w := newWatcher(g, func(context.Context, int64) ([]SeenJournal, bool, error) { return nil, true, nil })
	g.tick(w, 1_000_000)
	g.f.stop(3)
	start := time.Now()
	g.tick(w, 1_030_000)
	if d := time.Since(start); d > time.Second {
		t.Fatalf("one step took %s", d)
	}
	if rows := g.seen(); len(rows) != 1 {
		t.Fatalf("%+v", rows)
	}
}

// A broker_restarted written after an operation ended but dated during it opens no row.
func TestWatchJournalDuringAnEndedOperation(t *testing.T) {
	g := newRig(t)
	var js []SeenJournal
	w := newWatcher(g, func(context.Context, int64) ([]SeenJournal, bool, error) { return js, true, nil })
	for at := int64(1_000_000); at <= 1_060_000; at += 30_000 {
		g.tick(w, at)
	}
	g.endedOp(1_100_000, 1_400_000)
	js = []SeenJournal{{Broker: 3, Down: 1_200_000, Back: 1_230_000}}
	g.tick(w, 1_460_000)
	g.tick(w, 1_490_000)
	if rows := g.seen(); len(rows) != 0 {
		t.Fatalf("restart dated during an ended operation: %+v", rows)
	}
	js = []SeenJournal{{Broker: 3, Down: 1_500_000, Back: 1_530_000}}
	g.tick(w, 1_520_000)
	if rows := g.seen(); len(rows) != 1 {
		t.Fatalf("restart after the operation must open a row: %+v", rows)
	}
}

// A write that fails is replayed at the next capture: the memory moved on, so nothing else would produce the row again.
func TestWatchFailedWriteIsReplayed(t *testing.T) {
	g := newRig(t)
	w := newWatcher(g, nil)
	for at := int64(1_000_000); at <= 1_060_000; at += 30_000 {
		g.tick(w, at)
	}
	fail := true
	w.write = func(ctx context.Context, x seenWrite) error {
		if fail {
			return context.DeadlineExceeded
		}
		if x.del {
			return g.st.DeleteSeenRestart(ctx, "c", x.row.Broker, x.row.Down)
		}
		return g.st.PutSeenRestart(ctx, x.row)
	}
	g.f.stop(3)
	g.f.at = 1_090_000
	g.clk.Set(time.UnixMilli(1_090_000))
	if err := w.Once(context.Background()); err == nil {
		t.Fatal("the failing write was not reported")
	}
	if rows := g.seen(); len(rows) != 0 {
		t.Fatalf("written although it failed: %+v", rows)
	}
	fail = false
	g.tick(w, 1_120_000)
	rows := g.seen()
	if len(rows) != 1 || rows[0].Broker != 3 || rows[0].Down == 0 {
		t.Fatalf("the row of the broker away was lost: %+v", rows)
	}
}
