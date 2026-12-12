package store

import (
	"errors"
	"sync"
	"testing"
	"time"

	"koncierge/internal/source"
)

func TestKnownBrokersKeepsTheGone(t *testing.T) {
	e := newHEnv(t)
	topo := baseTopo(hist0.UnixMilli())
	e.ingest(topo, "ok")
	gone := next(topo, time.Minute)
	gone.Brokers = gone.Brokers[:5] // broker 6 left
	e.ingest(gone, "ok")
	known, err := e.h.KnownBrokers(e.ctx, gone.At)
	if err != nil {
		t.Fatal(err)
	}
	if len(known) != 6 || known[6].Host != "kafka-c" || known[6].Rack != "dc-c" {
		t.Errorf("known: %+v", known[6])
	}
	before, err := e.h.KnownBrokers(e.ctx, topo.At-1)
	if err != nil || len(before) != 0 {
		t.Errorf("before the history: %+v %v", before, err)
	}
}

func TestReassignmentIsKept(t *testing.T) {
	e := newHEnv(t)
	topo := baseTopo(hist0.UnixMilli())
	e.ingest(topo, "ok")
	moving := next(topo, time.Minute)
	p := &moving.Topic("orders").Partitions[0]
	p.Adding, p.Removing = []int32{5}, []int32{1}
	e.ingest(moving, "ok")
	e.assertState(moving)
	done := next(moving, time.Minute)
	p = &done.Topic("orders").Partitions[0]
	p.Adding, p.Removing = nil, nil
	e.ingest(done, "ok")
	got, _, err := e.h.StateAt(e.ctx, moving.At)
	if err != nil || got == nil {
		t.Fatalf("state: %v %v", got, err)
	}
	if q := got.Topic("orders").Partitions[0]; len(q.Adding) != 1 || q.Adding[0] != 5 || len(q.Removing) != 1 {
		t.Errorf("reassignment at its date: %+v", q)
	}
	e.reopen()
	again := next(done, time.Minute)
	if _, evs := e.ingest(again, "ok"); len(evs) != 0 {
		t.Errorf("events after a reload: %v", eventTypes(evs))
	}
}

func TestTimelineMarksWhatIsNotHistory(t *testing.T) {
	e := newHEnv(t)
	at := hist0.UnixMilli()
	e.ingest(baseTopo(at), "ok")
	const hour = int64(3600_000)
	got, err := e.h.Timeline(e.ctx, at-2*hour, at+2*hour, 4)
	if err != nil {
		t.Fatal(err)
	}
	want := []bool{true, true, false, true} // before the history, the capture, the future
	for i, b := range got {
		if b.NoHistory != want[i] {
			t.Errorf("slice %d: %+v", i, b)
		}
	}
}

func TestSeriesBlocksReadsAKind(t *testing.T) {
	e := newHEnv(t)
	start := hist0.Unix()
	if err := e.h.PutSeries(e.ctx, "group_lag", []SeriesBlock{
		{Key: "a|t", Start: start, Step: 300, Data: []byte{1}},
		{Key: "b|t", Start: start, Step: 300, Data: []byte{2}},
		{Key: "c|t", Start: start, Step: 60, Data: []byte{3}},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := e.h.SeriesBlocks(e.ctx, "group_lag", 300, start, start+60)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Key != "a|t" || got[1].Key != "b|t" || got[0].Step != 300 {
		t.Errorf("blocks: %+v", got)
	}
}

func TestSeriesSlicesReadsOneStepOfItsWindow(t *testing.T) {
	e := newHEnv(t)
	monday := WeekOf(hist0.UnixMilli()).ToMs / 1000
	if err := e.h.PutSeries(e.ctx, "end", []SeriesBlock{
		{Key: "k", Start: monday - 7200, Step: 15, Data: []byte{1}},
		{Key: "k", Start: monday - 3600, Step: 15, Data: []byte{2}},
		{Key: "k", Start: monday, Step: 15, Data: []byte{3}},
		{Key: "k", Start: monday, Step: 60, Data: []byte{4}},
		{Key: "other", Start: monday, Step: 15, Data: []byte{5}},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := e.h.SeriesSlices(e.ctx, "end", "k", 15, monday-3600, monday+10) // across two files
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Data[0] != 2 || got[1].Data[0] != 3 || got[1].Key != "k" || got[1].Step != 15 {
		t.Errorf("blocks: %+v", got)
	}
}

// A screen asks a new date several times at once: it is read once.
func TestStateAtAskedSeveralTimesAtOnce(t *testing.T) {
	e := newHEnv(t)
	topo := baseTopo(hist0.UnixMilli())
	e.ingest(topo, "ok")
	e.ingest(next(topo, time.Minute), "ok") // the first one is no longer the latest
	got := make([]*source.Topology, 4)
	var wg sync.WaitGroup
	for i := range got {
		wg.Go(func() {
			state, _, err := e.h.StateAt(e.ctx, topo.At)
			if err != nil {
				t.Error(err)
			}
			got[i] = state
		})
	}
	wg.Wait()
	for _, state := range got {
		if state == nil || state != got[0] {
			t.Fatalf("the date was read more than once: %p", got)
		}
	}
}

func TestSeriesBlocksUnderAPrefixReadsOneTopic(t *testing.T) {
	e := newHEnv(t)
	start := hist0.Unix()
	if err := e.h.PutSeries(e.ctx, "end", []SeriesBlock{
		{Key: "orders/0", Start: start, Step: 60, Data: []byte{1}},
		{Key: "orders/10", Start: start, Step: 60, Data: []byte{2}},
		{Key: "orders.v2/0", Start: start, Step: 60, Data: []byte{3}}, // '.' sorts before '/'
		{Key: "orders0", Start: start, Step: 60, Data: []byte{4}},     // '0' sorts just after
		{Key: "ordersz/0", Start: start, Step: 60, Data: []byte{5}},
		{Key: "orders/1", Start: start, Step: 15, Data: []byte{6}},
	}); err != nil {
		t.Fatal(err)
	}
	var keys []string
	err := e.h.EachSeriesBlockUnder(e.ctx, "end", "orders/", 60, start, start+60, func(b SeriesBlock) error {
		keys = append(keys, b.Key)
		return nil
	})
	if err != nil || len(keys) != 2 || keys[0] != "orders/0" || keys[1] != "orders/10" {
		t.Errorf("keys %v, %v", keys, err)
	}
}

func TestFirstCaptureIsTheOldestKept(t *testing.T) {
	e := newHEnv(t)
	if ts, err := e.h.FirstCapture(e.ctx); err != nil || ts != 0 {
		t.Fatalf("without capture: %d %v", ts, err)
	}
	topo := baseTopo(hist0.UnixMilli())
	e.ingest(topo, "ok")
	later := next(topo, 9*24*time.Hour) // another week, so another file
	e.ingest(later, "ok")
	if ts, err := e.h.FirstCapture(e.ctx); err != nil || ts != topo.At {
		t.Errorf("first capture %d (%v), want %d", ts, err, topo.At)
	}
}

// A failed capture read nothing: it does not date the first reading of the topics.
func TestFirstCaptureReadSkipsTheFailedOnes(t *testing.T) {
	e := newHEnv(t)
	if ts, err := e.h.FirstCaptureRead(e.ctx); err != nil || ts != 0 {
		t.Fatalf("without capture: %d %v", ts, err)
	}
	failAt := hist0.UnixMilli()
	if err := e.h.RecordFailure(e.ctx, failAt, errors.New("down")); err != nil {
		t.Fatal(err)
	}
	if ts, err := e.h.FirstCaptureRead(e.ctx); err != nil || ts != 0 {
		t.Fatalf("only a failure: %d %v", ts, err)
	}
	topo := baseTopo(failAt + 2*60_000)
	e.ingest(topo, "ok")
	if ts, err := e.h.FirstCapture(e.ctx); err != nil || ts != failAt {
		t.Errorf("first capture %d (%v), want the failure %d", ts, err, failAt)
	}
	if ts, err := e.h.FirstCaptureRead(e.ctx); err != nil || ts != topo.At {
		t.Errorf("first capture read %d (%v), want %d", ts, err, topo.At)
	}
}
