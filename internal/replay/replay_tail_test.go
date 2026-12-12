package replay

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// tailed is a log whose last stable offset is past its last message: the offsets between are
// those of a transaction that was aborted, which a read in read_committed leaves out.
type tailed struct {
	*log
	stable int64
}

func (l tailed) StableOffsets(ctx context.Context, topic string) (map[int32]int64, map[int32]int64, error) {
	starts, _, err := l.log.StableOffsets(ctx, topic)
	return starts, map[int32]int64{4: l.stable}, err
}

// startOn records a replay of the partition 4 of "in" on "out", from a source.
func startOn(t *testing.T, src source.Source, item store.ReplayItem) (*Runner, *store.Store, int64) {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewManual(time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC))
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	filter := func(context.Context, string, source.Record, string, string) (bool, error) { return true, nil }
	r := New("c", src, st, filter, clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	item.Partition = 4
	id, err := r.Start(ctx, store.ReplayJob{Actor: "someone", Source: "in", Target: "out"}, []store.ReplayItem{item})
	if err != nil {
		t.Fatal(err)
	}
	return r, st, id
}

// A range that ends on the messages of an aborted transaction, with the marker past the last
// stable offset, is read to the end: the read says that the log holds nothing more to give up
// to the stable offset, and the position goes there, so that the job ends instead of waiting
// for a message that will never come.
func TestARangeThatEndsOnAbortedMessagesIsReadToTheStableOffset(t *testing.T) {
	src := tailed{log: &log{records: messages(5)}, stable: 7}
	r, st, job := startOn(t, src, store.ReplayItem{From: 0, Until: 7, Messages: 5})
	if worked, err := r.Step(context.Background()); !worked || err != nil {
		t.Fatal(worked, err)
	}
	items, _ := st.ReplayItems(context.Background(), job, 10, 0)
	if got := items[0]; got.Next != 7 || got.DoneMessages != 5 || !got.Finished() {
		t.Fatalf("item: %+v", got)
	}
	// And a range that starts in the aborted stretch has nothing to read, and ends.
	r, st, job = startOn(t, src, store.ReplayItem{From: 5, Until: 7})
	if worked, err := r.Step(context.Background()); !worked || err != nil {
		t.Fatal(worked, err)
	}
	items, _ = st.ReplayItems(context.Background(), job, 10, 0)
	if got := items[0]; got.Next != 7 || got.DoneMessages != 0 || !got.Finished() {
		t.Errorf("a range of aborted messages: %+v", got)
	}
}

// The position never goes past the stable offset: what lies beyond it, a transaction still open,
// is not read yet, and the job waits for it as it does for any silence.
func TestTheEndOfARangeBeyondTheStableOffsetIsWaitedFor(t *testing.T) {
	src := tailed{log: &log{records: messages(5)}, stable: 7}
	r, st, job := startOn(t, src, store.ReplayItem{From: 0, Until: 9, Messages: 5})
	if worked, err := r.Step(context.Background()); !worked || err != nil {
		t.Fatal(worked, err)
	}
	items, _ := st.ReplayItems(context.Background(), job, 10, 0)
	if got := items[0]; got.Next != 7 || got.Finished() {
		t.Fatalf("item: %+v", got)
	}
	if worked, err := r.Step(context.Background()); worked || err == nil || !strings.Contains(err.Error(), "no progress") {
		t.Errorf("the wait: %v %v", worked, err)
	}
}
