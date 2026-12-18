package replay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// log is a partition of a source: the message of an offset is the n-th of the list.
type log struct {
	source.Source
	mu       sync.Mutex
	records  []source.Record
	start    int64 // the start of the log: the retention took the offsets below
	silent   bool  // the read ends on a silence after the last record
	produced [][]source.Record
	refuse   error
}

func (l *log) Scan(ctx context.Context, topic string, partition int32, from int64, fn func(source.Record) bool) error {
	l.mu.Lock()
	records := l.records
	l.mu.Unlock()
	for o := from; o < int64(len(records)); o++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !fn(records[o]) {
			return nil
		}
	}
	if l.silent {
		return kafkaclient.ErrScanIdle
	}
	return nil
}

// ScanCommitted reads as Scan does: the log holds the messages of committed transactions only.
func (l *log) ScanCommitted(ctx context.Context, topic string, partition int32, from int64, fn func(source.Record) bool) error {
	return l.Scan(ctx, topic, partition, from, fn)
}

func (l *log) StableOffsets(_ context.Context, topic string) (map[int32]int64, map[int32]int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return map[int32]int64{4: l.start}, map[int32]int64{4: int64(len(l.records))}, nil
}

func (l *log) ProduceBatch(_ context.Context, topic string, recs []source.Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.refuse != nil {
		return l.refuse
	}
	l.produced = append(l.produced, recs)
	return nil
}

func (l *log) lots() (sizes []int) {
	for _, lot := range l.produced {
		sizes = append(sizes, len(lot))
	}
	return sizes
}

func messages(n int) []source.Record {
	out := make([]source.Record, n)
	for i := range out {
		out[i] = source.Record{Partition: 4, Offset: int64(i), Timestamp: 1000 + int64(i), Key: []byte(fmt.Sprintf("k%d", i%3)), Value: []byte(fmt.Sprintf("v%d", i))}
	}
	return out
}

type fixture struct {
	t      *testing.T
	st     *store.Store
	src    *log
	runner *Runner
	job    int64
}

// start records a replay of the partition 4 of "in" on "out".
func start(t *testing.T, src *log, item store.ReplayItem, spec store.ReplaySpec, filter Filter) *fixture {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewManual(time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC))
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if filter == nil {
		filter = func(context.Context, string, source.Record, string, string) (bool, error) { return true, nil }
	}
	r := New("c", src, st, filter, clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	item.Partition = 4
	id, err := r.Start(ctx, store.ReplayJob{Actor: "someone", Source: "in", Target: "out", Spec: spec}, []store.ReplayItem{item})
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{t: t, st: st, src: src, runner: r, job: id}
}

func (f *fixture) step() (bool, error) { return f.runner.Step(context.Background()) }

func (f *fixture) item() store.ReplayItem {
	f.t.Helper()
	items, err := f.st.ReplayItems(context.Background(), f.job, 10, 0)
	if err != nil || len(items) != 1 {
		f.t.Fatalf("items: %v %v", items, err)
	}
	return items[0]
}

func (f *fixture) state() store.ReplayJob {
	f.t.Helper()
	j, err := f.st.ReplayJobByID(context.Background(), "c", f.job)
	if err != nil {
		f.t.Fatal(err)
	}
	return j
}

// A long range goes in lots, and the position moves lot by lot, as far as the
// last message of each; the job ends once the range is read.
func TestALongRangeGoesInLots(t *testing.T) {
	src := &log{records: messages(7000)}
	f := start(t, src, store.ReplayItem{From: 0, Until: 7000, Messages: 7000}, store.ReplaySpec{Keep: true}, nil)
	for i, next := range []int64{2000, 4000, 6000, 7000} {
		if worked, err := f.step(); !worked || err != nil {
			t.Fatalf("lot %d: %v %v", i, worked, err)
		}
		if got := f.item(); got.Next != next || got.DoneMessages != next {
			t.Fatalf("lot %d: %+v", i, got)
		}
	}
	if worked, err := f.step(); !worked || err != nil || f.state().State != store.ReplayDone {
		t.Fatalf("end: %v %v %+v", worked, err, f.state())
	}
	if got := src.lots(); len(got) != 4 || got[0] != 2000 || got[3] != 1000 {
		t.Errorf("lots: %v", got)
	}
	// In order, to the partition they came from, with the origin.
	first := src.produced[0][0]
	if first.Partition != 4 || string(first.Value) != "v0" || len(first.Headers) != 1 ||
		string(first.Headers[0].Value) != `{"topic":"in","partition":4,"offset":0,"timestamp":1000}` {
		t.Errorf("first message: %+v", first)
	}
	if worked, _ := f.step(); worked {
		t.Error("a job that is over works")
	}
}

// What the filters drop still moves the position: the next lot does not read it again.
func TestWhatTheFiltersDropIsNotReadAgain(t *testing.T) {
	src := &log{records: messages(3000)}
	third := func(_ context.Context, _ string, rec source.Record, _, _ string) (bool, error) {
		return rec.Offset%3 == 0, nil
	}
	f := start(t, src, store.ReplayItem{From: 100, Until: 2500, Messages: 800}, store.ReplaySpec{}, third)
	if worked, err := f.step(); !worked || err != nil {
		t.Fatal(worked, err)
	}
	got := f.item()
	// Offsets 100 to 2499 hold 800 multiples of 3 (102 to 2499), all in one lot.
	if got.Next != 2500 || got.DoneMessages != 800 {
		t.Fatalf("item: %+v", got)
	}
	first := src.produced[0][0]
	if first.Partition != -1 || string(first.Value) != "v102" {
		t.Errorf("first message: %+v", first)
	}
	// Not bytes of the original only: the key, the value, the headers.
	if want := SizeOf(src.records[102]); got.DoneBytes < want*800/2 {
		t.Errorf("bytes: %d", got.DoneBytes)
	}
}

// A lot refused by the target moves nothing; the same lot goes again after.
func TestALotRefusedIsProducedAgain(t *testing.T) {
	src := &log{records: messages(30), refuse: errors.New("not enough replicas")}
	f := start(t, src, store.ReplayItem{From: 0, Until: 30, Messages: 30}, store.ReplaySpec{}, nil)
	if worked, err := f.step(); worked || err == nil || !strings.Contains(err.Error(), "not enough replicas") {
		t.Fatalf("refused: %v %v", worked, err)
	}
	if got := f.item(); got.Next != 0 || got.DoneMessages != 0 {
		t.Fatalf("item: %+v", got)
	}
	src.refuse = nil
	if worked, err := f.step(); !worked || err != nil {
		t.Fatal(worked, err)
	}
	if got, job := f.item(), f.state(); got.Next != 30 || got.DoneMessages != 30 || job.Reason != "" || job.State != store.ReplayRunning {
		t.Fatalf("item: %+v, job: %+v", got, job)
	}
	if len(src.produced) != 1 || len(src.produced[0]) != 30 {
		t.Errorf("produced: %v", src.lots())
	}
}

// A second replay waits for the first, and the commands refuse what the state does not allow.
func TestOneAtATimeAndTheStatesOfACommand(t *testing.T) {
	ctx := context.Background()
	f := start(t, &log{records: messages(5)}, store.ReplayItem{From: 0, Until: 5, Messages: 5}, store.ReplaySpec{}, nil)
	if _, err := f.runner.Start(ctx, store.ReplayJob{Source: "in", Target: "out"}, []store.ReplayItem{{Partition: 0, Until: 1, Messages: 1}}); !errors.Is(err, store.ErrReplayRunning) {
		t.Fatalf("second start: %v", err)
	}
	if err := f.runner.Resume(ctx, "x", f.job); !errors.Is(err, ErrState) {
		t.Errorf("resume a job that runs: %v", err)
	}
	if err := f.runner.Pause(ctx, "x", f.job); err != nil {
		t.Fatal(err)
	}
	if err := f.runner.Pause(ctx, "x", f.job); !errors.Is(err, ErrState) {
		t.Errorf("pause twice: %v", err)
	}
	if err := f.runner.Cancel(ctx, "x", f.job); err != nil {
		t.Fatal(err)
	}
	if err := f.runner.Resume(ctx, "x", f.job); !errors.Is(err, ErrState) {
		t.Errorf("resume a cancelled job: %v", err)
	}
	if err := f.runner.Cancel(ctx, "x", 99); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown job: %v", err)
	}
	// Another may start now.
	if _, err := f.runner.Start(ctx, store.ReplayJob{Source: "in", Target: "out"}, []store.ReplayItem{{Partition: 0, Until: 1, Messages: 1}}); err != nil {
		t.Errorf("after the cancel: %v", err)
	}
}

// A start that the store refuses (a replay runs) leaves the state of the running one as it is:
// the failures and the silence it counts, and the loop it does not wake.
func TestARefusedStartLeavesTheStateOfTheRunningReplayIntact(t *testing.T) {
	f := start(t, &log{records: messages(5)}, store.ReplayItem{From: 0, Until: 5, Messages: 5}, store.ReplaySpec{}, nil)
	for len(f.runner.wake) > 0 {
		<-f.runner.wake
	}
	since := time.Date(2026, 11, 7, 11, 0, 0, 0, time.UTC)
	f.runner.mu.Lock()
	f.runner.fails, f.runner.behindSince = 2, since
	f.runner.mu.Unlock()
	if _, err := f.runner.Start(context.Background(), store.ReplayJob{Source: "in", Target: "out"}, []store.ReplayItem{{Partition: 0, Until: 1, Messages: 1}}); !errors.Is(err, store.ErrReplayRunning) {
		t.Fatalf("second start: %v", err)
	}
	f.runner.mu.Lock()
	defer f.runner.mu.Unlock()
	if f.runner.fails != 2 || !f.runner.behindSince.Equal(since) {
		t.Errorf("state touched: fails %d, behindSince %v", f.runner.fails, f.runner.behindSince)
	}
	if len(f.runner.wake) != 0 {
		t.Error("the loop was woken by a refused start")
	}
}
