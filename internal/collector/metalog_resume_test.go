package collector

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/metalog"
	"koncierge/internal/metalog/metalogtest"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// restart is a stop of Koncierge and a start on its data: the reader is closed, the history opened again, a new
// collector reads the same source and the same controller, and starts its reading of the log (StartMetaLog, as Run does).
func (w *metaWorld) restart() {
	w.t.Helper()
	w.coll.StartMetaLog(w.reopen())
}

// reopen is restart without the start of the reading: the collector is new, and the context to start it with is given.
func (w *metaWorld) reopen() context.Context {
	w.t.Helper()
	w.coll.stopMetaLog()
	if err := w.hist.Close(); err != nil {
		w.t.Fatal(err)
	}
	hist, err := store.OpenHistory(w.ctx, w.dir, w.cfg.ID, w.clk, w.cfg.Retention)
	if err != nil {
		w.t.Fatal(err)
	}
	w.hist = hist
	w.coll = New(w.cfg, w.src, w.hist, Options{Clock: w.clk, MetaLog: metaDelays, Log: w.log})
	ctx, cancel := context.WithCancel(w.ctx)
	w.t.Cleanup(func() { cancel(); w.coll.stopMetaLog() })
	return ctx
}

// The events of a stop of Koncierge are dated by the log that the restart reads again from the position the last
// capture kept: a replica out of the ISR while it was down is an isr_shrunk at the date of its record, not between the
// two captures around the stop, and a second stop with nothing new in the log tells nothing twice.
func TestTheEventsOfAStopAreDatedByTheLogReadAgain(t *testing.T) {
	w, _, p, id := ready0(t)
	a, c := p.ISR[0], p.ISR[2]
	last, err := w.hist.LastCapture(w.ctx)
	if err != nil || last == nil {
		t.Fatalf("last capture %+v: %v", last, err)
	}
	w.coll.stopMetaLog() // Koncierge is down: the reader reads nothing
	out := w.clk.Now().Add(100 * time.Second)
	w.ctl.Log().Append(out.UnixMilli(), isrRecord(id, []int32{a, c})) // b leaves the ISR while it is down
	w.src.set(func(tp *source.Topology) { partOf(tp, "orders", 0).ISR = []int32{a, c} })
	w.clk.Advance(3 * time.Minute)
	w.restart()
	w.ready()
	w.capture()
	evs := about(w.journal(store.EvISRShrunk), "orders/0")
	if len(evs) != 1 || !exact(evs[0], out.UnixMilli()) {
		t.Fatalf("events %+v, want one isr_shrunk dated %d (ts_lo = ts_hi): the capture before the stop was at %d", evs, out.UnixMilli(), last.TS)
	}
	if g := w.gaps(); len(g) != 1 {
		t.Errorf("%d collection_gap, want the one that tells the stop: %+v", len(g), g)
	}
	if h := w.coll.Health().MetaLog; h == nil || h.Gaps != 0 || h.State != "live" {
		t.Errorf("health %+v: the reader has not been live with no gap since the restart", h)
	}

	// Another stop, with nothing new in the log: nothing is told twice.
	w.capture()
	w.restart()
	w.ready()
	w.capture()
	w.capture()
	if evs := about(w.journal(store.EvISRShrunk, store.EvISRExpanded), "orders/0"); len(evs) != 1 {
		t.Errorf("events %+v after the second stop, want the one", evs)
	}
}

// A record that the reader had handed over and no capture had taken when Koncierge stopped is read again: the
// position kept is the lowest of what the reader delivered and what waits in the buffer.
func TestARecordNoCaptureTookIsReadAgainAfterAStop(t *testing.T) {
	w := newMetaWorld(t, metaDelays, false)
	w.ready()
	w.capture() // 12:00:00, the clock then goes to 12:00:30
	id := idOf(t, w.peek(), "orders")
	// The leader changes at 12:00:40, after the date of the second capture and before the third: the record comes to
	// the collector in the middle of the second one, which does not take it.
	later := w.clk.Now().Add(10 * time.Second)
	var offset int64
	arrived := false
	w.src.set(func(*source.Topology) {
		if !arrived {
			arrived = true
			w.clk.Advance(10 * time.Second)
			offset = w.ctl.Log().Append(later.UnixMilli(), leaderRecord(id, 2))
			w.settle()
		}
	})
	w.capture()
	w.src.set(nil)
	r, err := w.hist.MetaResume(w.ctx)
	if err != nil || r == nil || !r.Pos.Valid || r.Pos.Offset != offset {
		t.Fatalf("the position kept by the second capture: %+v %v, want the offset %d of the record it left", r, err, offset)
	}
	if h := w.coll.Health().MetaLog; h == nil || h.Offset <= offset {
		t.Fatalf("health %+v: the reader should be past the record", h)
	}

	w.restart()
	w.ready()
	w.src.set(func(tp *source.Topology) { partOf(tp, "orders", 0).Leader = 2 })
	w.capture()
	evs := about(w.journal(store.EvLeaderChanged), "orders/0")
	if len(evs) != 1 || !exact(evs[0], later.UnixMilli()) {
		t.Errorf("events %+v, want one dated %d: the record was read again", evs, later.UnixMilli())
	}
}

// A position that the controller no longer has (a snapshot took what the stop wrote) is the loss that a reader
// that loses data knows: one metadata_log_gap that starts at the last capture, the events of the stop keep the
// bounds of the captures around it, and what follows is dated again.
func TestAPositionThatWasPurgedDuringAStopIsAGapAndTheEventsKeepTheirBounds(t *testing.T) {
	w, _, p, id := ready0(t)
	a, c := p.ISR[0], p.ISR[2]
	last, err := w.hist.LastCapture(w.ctx)
	if err != nil || last == nil {
		t.Fatalf("last capture %+v: %v", last, err)
	}
	w.coll.stopMetaLog()
	out := w.clk.Now().Add(100 * time.Second)
	w.ctl.Log().Append(out.UnixMilli(), isrRecord(id, []int32{a, c}))
	w.ctl.Log().TrimBefore(w.ctl.Log().End()) // the snapshot: the records of the stop are gone
	w.src.set(func(tp *source.Topology) { partOf(tp, "orders", 0).ISR = []int32{a, c} })
	w.clk.Advance(3 * time.Minute)
	w.restart()
	w.ready()
	first := w.capture()
	gaps := w.journal(store.EvMetadataLogGap)
	if len(gaps) != 1 || gaps[0].TsLo != last.TS || gaps[0].TsHi > first {
		t.Fatalf("gaps %+v, want one starting at the last capture %d", gaps, last.TS)
	}
	evs := about(w.journal(store.EvISRShrunk), "orders/0")
	if len(evs) != 1 || !isBounded(evs[0]) || evs[0].TsLo != last.TS || evs[0].TsHi != first {
		t.Errorf("events %+v, want one with the bounds of the captures around the stop (%d, %d)", evs, last.TS, first)
	}
	// The reader goes on from the end of the log, and the log dates what follows.
	b := p.ISR[1]
	at := w.clk.Now().Add(-20 * time.Second)
	w.src.set(func(tp *source.Topology) { partOf(tp, "orders", 0).ISR = []int32{a, b, c} })
	w.record(at, isrRecord(id, []int32{a, b, c}))
	w.capture()
	if evs := about(w.journal(store.EvISRExpanded), "orders/0"); len(evs) != 1 || !exact(evs[0], at.UnixMilli()) {
		t.Errorf("after the gap: %+v, want one dated %d", evs, at.UnixMilli())
	}
}

// The wait for the reader to read the log again is bounded: a controller that does not answer costs the delay, then
// the capture is made as without a position (the events of the stop keep their bounds).
func TestTheWaitForTheLogToBeReadAgainIsBounded(t *testing.T) {
	w, _, _, _ := ready0(t)
	was := metaResumeWait
	metaResumeWait = 300 * time.Millisecond
	t.Cleanup(func() { metaResumeWait = was })
	w.ctl.Mute(true)
	began := time.Now()
	w.restart()
	if d := time.Since(began); d > 5*time.Second {
		t.Errorf("the start waited %v for a mute controller", d)
	}
	w.capture() // not stuck: the capture is made
	if last, err := w.hist.LastCapture(w.ctx); err != nil || last == nil {
		t.Fatalf("no capture: %v", err)
	}
}

// A reader that is not live at a capture leaves no position: a restart then reads from the end of the log, as before.
func TestAReaderThatIsNotLiveKeepsNoPosition(t *testing.T) {
	w, _, _, _ := ready0(t)
	if r, err := w.hist.MetaResume(w.ctx); err != nil || r == nil {
		t.Fatalf("a live reader kept no position: %+v %v", r, err)
	}
	w.ctl.Mute(true)
	w.until("the reader to fail", func(h *MetaLogHealth) bool { return h.State == "failing" })
	w.capture()
	if r, err := w.hist.MetaResume(w.ctx); err != nil || r != nil {
		t.Fatalf("a reader that fails kept a position: %+v %v", r, err)
	}
}

// The position that a capture keeps stands below every record that waits in the buffer, and is none when the buffer
// cannot answer for what a restart would read: a record let go for room, a list that lost its oldest records.
func TestTheFrontierStandsBelowWhatWaitsInTheBuffer(t *testing.T) {
	isr := func(offset int64, p int32) metalog.Change {
		return metalog.Change{Type: metalog.TypePartitionChange, Offset: offset, TopicID: [16]byte{1}, Partition: p, ISR: []int32{1}, Leader: metalog.LeaderUnchanged}
	}
	b := newMetaBuffer()
	if off, ok := b.frontier(90); off != 90 || !ok {
		t.Errorf("an empty buffer: %d %v, want what the reader delivered", off, ok)
	}
	b.add([]metalog.Change{isr(70, 0), isr(75, 1), isr(80, 0)}, 1000)
	if off, ok := b.frontier(90); off != 70 || !ok {
		t.Errorf("records wait: %d %v, want the oldest, 70", off, ok)
	}
	if off, ok := b.frontier(60); off != 60 || !ok {
		t.Errorf("a reader behind them: %d %v, want 60", off, ok)
	}
	cut := newMetaBuffer()
	cut.keep = 2 // a list keeps two records: the third lets the first go
	cut.add([]metalog.Change{isr(1, 0), isr(2, 0), isr(3, 0)}, 1000)
	if _, ok := cut.frontier(90); ok {
		t.Error("a list that lost its oldest records still gives a position")
	}
	full := newMetaBuffer()
	full.max = 2
	full.add([]metalog.Change{isr(1, 0), isr(2, 1), isr(3, 2)}, 1000)
	if _, ok := full.frontier(90); ok {
		t.Error("a buffer that let a record go still gives a position")
	}
}

// A record that a capture took while its topology did not show the value yet is the context of the next one: a
// restart in between reads the log again from before it, so that the record of the stop that tells the same value
// again (a new epoch of the leader, an unregistration after a fencing) is not taken for the date of the change.
func TestARecordTheCaptureTookWithoutItsValueIsReadAgainWithItsContext(t *testing.T) {
	t.Run("a leader told again by a new epoch during the stop", func(t *testing.T) {
		w, _, p, id := ready0(t)
		to := otherOf(p.Replicas, p.Leader)
		first := w.clk.Now().Add(-25 * time.Second)
		w.record(first, leaderRecord(id, to))
		w.capture() // the broker that answers has not applied it yet: the old leader
		w.coll.stopMetaLog()
		w.ctl.Log().Append(w.clk.Now().Add(100*time.Second).UnixMilli(), leaderRecord(id, to))
		w.src.set(func(tp *source.Topology) { partOf(tp, "orders", 0).Leader, partOf(tp, "orders", 0).LeaderEpoch = to, 5 })
		w.clk.Advance(3 * time.Minute)
		w.restart()
		w.ready()
		w.capture()
		evs := about(w.journal(store.EvLeaderChanged), "orders/0")
		if len(evs) != 1 || !isBounded(evs[0]) {
			t.Errorf("events %+v, want one with the bounds of the captures, as without a stop: the record of the stop that tells the leader again is not its date (the first record, at %d, is before them)", evs, first.UnixMilli())
		}
	})
	t.Run("a broker fenced, then unregistered during the stop", func(t *testing.T) {
		w, _, _, _ := ready0(t)
		fenced := w.clk.Now().Add(-25 * time.Second)
		w.record(fenced, metalogtest.BrokerRegistrationChangeRecord(3, 1))
		w.capture() // broker 3 is still listed
		w.coll.stopMetaLog()
		w.ctl.Log().Append(w.clk.Now().Add(100*time.Second).UnixMilli(), metalogtest.UnregisterBrokerRecord(3))
		if err := w.sim.BrokerDown(3); err != nil {
			t.Fatal(err)
		}
		w.clk.Advance(3 * time.Minute)
		w.restart()
		w.ready()
		w.capture()
		evs := about(w.journal(store.EvBrokerLeft), "3")
		if len(evs) != 1 || !isBounded(evs[0]) {
			t.Errorf("events %+v, want one with the bounds of the captures, as without a stop: the unregistration of the stop is not the date (the fencing, at %d, is before them)", evs, fenced.UnixMilli())
		}
	})
}

// The records a capture took lower the position to the oldest of them, and give none when a list of them does not
// begin its story (it lost its oldest records or its context).
func TestThePositionStandsBelowTheOldestRecordTheCaptureTook(t *testing.T) {
	isr := func(offset int64, p int32) metalog.Change {
		return metalog.Change{Type: metalog.TypePartitionChange, Offset: offset, TopicID: [16]byte{1}, Partition: p, ISR: []int32{1}, Leader: metalog.LeaderUnchanged}
	}
	b := newMetaBuffer()
	b.add([]metalog.Change{isr(70, 0), isr(75, 1)}, 1000)
	taken, lost := b.take(1000, 0)
	if off, ok := taken.oldestOffset(90); lost || off != 70 || !ok {
		t.Errorf("taken records: %d %v (lost %v), want the oldest, 70", off, ok, lost)
	}
	if off, ok := (&metaMaps{}).oldestOffset(90); off != 90 || !ok {
		t.Errorf("no record taken: %d %v, want 90", off, ok)
	}
	cut := newMetaBuffer()
	cut.keep = 2
	cut.add([]metalog.Change{isr(1, 0), isr(2, 0), isr(3, 0)}, 1000)
	taken, _ = cut.take(1000, 0)
	if _, ok := taken.oldestOffset(90); ok {
		t.Error("a taken list that lost its oldest records still gives a position")
	}
	ctx := newMetaBuffer()
	ctx.add([]metalog.Change{isr(1, 0)}, 1000)
	ctx.isr[partKey{kafkaclient.TopicIDString([16]byte{1}), 0}].ctxLost = true
	taken, _ = ctx.take(1000, 0)
	if _, ok := taken.oldestOffset(90); ok {
		t.Error("a taken list whose context was let go still gives a position")
	}
}

// A capture that a refresh asks for while the restart waits for the log to be read again is made after the wait: made
// in the middle, it would bound the events of the stop without a word, or clear the position it has not used yet.
func TestACaptureAskedForWhileTheLogIsReadAgainWaitsForIt(t *testing.T) {
	w, _, _, _ := ready0(t)
	was := metaResumeWait
	metaResumeWait = 10 * time.Second
	t.Cleanup(func() { metaResumeWait = was })
	w.ctl.Mute(true) // the reader reads nothing: the wait lasts until it fails (a step of the reader)
	ctx := w.reopen()
	started := make(chan struct{})
	go func() { w.coll.StartMetaLog(ctx); close(started) }()
	w.until("the reader to be opened", func(*MetaLogHealth) bool {
		w.coll.mu.RLock()
		defer w.coll.mu.RUnlock()
		return w.coll.metaLog != nil
	})
	done := make(chan struct{})
	go func() { w.coll.CollectTopology(w.ctx); close(done) }()
	select {
	case <-done:
		t.Fatal("a capture was made while the start waited for the log to be read again")
	case <-time.After(150 * time.Millisecond):
	}
	for _, c := range []chan struct{}{started, done} {
		select {
		case <-c:
		case <-time.After(15 * time.Second):
			t.Fatal("the start or the capture that waited for it never ended")
		}
	}
}

// A restart that finds no position (the reader was not live at the last capture, the buffer overflowed, a list was
// cut) reads the log from its end: it says so, and says that the events of the stop keep their bounds. A first start,
// with no capture before, has nothing to say.
func TestARestartWithNoPositionSaysWhyTheEventsOfTheStopAreBounded(t *testing.T) {
	var logs bytes.Buffer
	w, _, _, _ := ready0(t)
	w.log = slog.New(slog.NewTextHandler(&logs, nil))
	w.ctl.Mute(true)
	w.until("the reader to fail", func(h *MetaLogHealth) bool { return h.State == "failing" })
	w.capture() // keeps no position
	w.ctl.Mute(false)
	w.restart()
	if out := logs.String(); !strings.Contains(out, "level=INFO") || !strings.Contains(out, "kept no position") || !strings.Contains(out, "bounds") {
		t.Errorf("log %q, want an Info line that says the log is read from its end and the events of the stop keep their bounds", out)
	}
	logs.Reset()
	w.ready()
	w.capture() // keeps one
	w.restart()
	if out := logs.String(); strings.Contains(out, "kept no position") {
		t.Errorf("log %q: a position was kept, nothing to say", out)
	}
}
