package collector

import (
	"context"
	"errors"
	"testing"

	"koncierge/internal/source"
)

// ClusterID is the request for the id alone: the answer of the test, counted.
func (s *idSource) ClusterID(context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads++
	if s.idErr != nil {
		return "", s.idErr
	}
	if s.err != nil {
		return "", s.err
	}
	return s.id, nil
}

// Offsets is the sample of the simulator, with the error of the test, and every end offset raised by skew:
// what another cluster at the address would hold.
func (s *idSource) Offsets(ctx context.Context, topics []string, groups []string) (*source.OffsetsSample, error) {
	s.mu.Lock()
	hook := s.inOffsets
	s.mu.Unlock()
	if hook != nil {
		hook()
	}
	s.mu.Lock()
	err, skew := s.offErr, s.skew
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	smp, err := s.Source.Offsets(ctx, topics, groups)
	if smp != nil && skew != 0 {
		for _, parts := range smp.End {
			for p := range parts {
				parts[p] += skew
			}
		}
	}
	return smp, err
}

func (s *idSource) set(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
}

func (s *idSource) idReads() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reads
}

// A reading failed, the address then answers for another cluster, and an offsets cycle falls before the topology
// that would see its id: it asks the id after its reading, keeps nothing, and raises the state, at its own date. What the
// first cluster showed stays what is served, and no point of the other one enters the series.
func TestAnOffsetsCycleBeforeTheTopologyThatSeesTheOtherClusterSamplesNothing(t *testing.T) {
	r, src := newIDRig(t, "first")
	key := source.PartitionKey("orders", 1)
	r.run(8)
	r.coll.flush(r.ctx)
	before := r.coll.Latest()

	src.answer("first", errors.New("connection refused")) // the topology fails: the id is to confirm
	r.coll.CollectTopology(r.ctx)
	r.clk.Advance(15 * 1e9)
	src.answer("second", nil) // the address answers for another cluster, and its offsets are far from the first's
	src.set(func() { src.skew = 1_000_000 })
	at := r.clk.Now().UnixMilli()
	reads := src.idReads()
	r.coll.CollectOffsets(r.ctx)

	if n := src.idReads() - reads; n != 1 {
		t.Errorf("the id was read %d times by the cycle", n)
	}
	ch := r.coll.ClusterChange()
	if ch == nil || ch.Expected != "first" || ch.Received != "second" || ch.Since != at {
		t.Fatalf("the state: %+v (the cycle is at %d)", ch, at)
	}
	if snap := r.coll.Latest(); snap.Offsets != before.Offsets || snap.Previous != before.Previous {
		t.Errorf("the last reading of the offsets is not the first cluster's: at %d, before %d", snap.Offsets.At, before.Offsets.At)
	}
	// The state lasts: the cycles that follow ask nothing, the topology that sees the id keeps the date.
	r.clk.Advance(15 * 1e9)
	r.coll.CollectOffsets(r.ctx)
	r.coll.CollectTopology(r.ctx)
	r.coll.CollectOffsets(r.ctx)
	if n := src.idReads() - reads; n != 2 { // the cycle that raised it, and the topology cycle: the only one that asks during the state
		t.Errorf("the id was read %d times in all, with the state lasting", n)
	}
	if got := r.coll.ClusterChange(); got == nil || got.Since != at {
		t.Errorf("the state after the topology: %+v", got)
	}
	r.coll.flush(r.ctx)
	to := r.clk.Now().Unix()
	fine, err := r.coll.Series(r.ctx, KindEnd, key, StepFine, start.Unix(), to)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range fine.Points(start.Unix(), to) {
		if p.V >= 1_000_000 {
			t.Errorf("a point of the other cluster in the series: %+v", p)
		}
	}
}

// Whatever the readings did before, each cycle that keeps something reads the id once, after its reading: the first
// topology of a base that keeps no id yet is the only one that asks nothing (B8: the request that B7 spared a healthy
// cluster is the price of one rule for every cycle).
func TestAHealthyClusterIsAskedItsIDOncePerCycleThatKeepsSomething(t *testing.T) {
	r, src := newIDRig(t, "first")
	r.run(12) // 6 topologies and 12 offsets cycles, the first topology having no id to compare with
	if n := src.idReads(); n != 17 {
		t.Fatalf("the id was read %d times in a healthy run of 18 cycles", n)
	}
	if h := r.coll.Health(); !h.LastOffsetsOK || h.ClusterChanged != nil {
		t.Errorf("health: %+v", h)
	}
}

// A cycle of offsets that failed read nothing it could keep, so it asks nothing; the one that follows samples after one
// read of the id, as every cycle does, and so does the one after a topology that carried the right id.
func TestAFailedOffsetsCycleAsksNothingAndTheNextOneReadsTheIDOnce(t *testing.T) {
	r, src := newIDRig(t, "first")
	r.run(4)
	reads := src.idReads()
	src.set(func() { src.offErr = errors.New("coordinator not available") })
	r.coll.CollectOffsets(r.ctx)
	if h := r.coll.Health(); h.LastOffsetsOK {
		t.Fatalf("the cycle did not fail: %+v", h)
	}
	if n := src.idReads() - reads; n != 0 {
		t.Errorf("the id was read %d times by a cycle that read nothing", n)
	}
	src.set(func() { src.offErr = nil })
	r.clk.Advance(15 * 1e9)
	last := r.coll.Latest().Offsets
	r.coll.CollectOffsets(r.ctx)
	if n := src.idReads() - reads; n != 1 {
		t.Errorf("the id was read %d times", n)
	}
	if got := r.coll.Latest().Offsets; got == last || got.At <= last.At {
		t.Errorf("no sample was taken after the id was confirmed")
	}
	for range 3 {
		r.clk.Advance(15 * 1e9)
		r.coll.CollectOffsets(r.ctx)
	}
	if n := src.idReads() - reads; n != 4 {
		t.Errorf("the id was read %d times in four cycles that kept a sample", n)
	}

	// A failed topology, then one that carries the right id, then a cycle of offsets: the topology asks once, the
	// cycle of offsets once, and the one that failed nothing.
	reads = src.idReads()
	src.answer("first", errors.New("connection refused"))
	r.coll.CollectTopology(r.ctx)
	src.answer("first", nil)
	r.coll.CollectTopology(r.ctx)
	r.clk.Advance(15 * 1e9)
	r.coll.CollectOffsets(r.ctx)
	if n := src.idReads() - reads; n != 2 {
		t.Errorf("the id was read %d times after a failed topology, a topology and an offsets cycle", n)
	}
}

// A request for the id that fails skips the cycle and leaves the state as it is: nothing is sampled, the health says
// why, and the next cycle asks again. An id that is not given says nothing (frame, recadrage 6): outside the state of
// the cluster change the sample is kept and the state does not move.
func TestAnIDThatCannotBeReadSkipsTheOffsetsCycle(t *testing.T) {
	r, src := newIDRig(t, "first")
	r.run(4)
	src.set(func() { src.offErr = errors.New("coordinator not available") })
	r.coll.CollectOffsets(r.ctx)
	reads := src.idReads()
	src.set(func() { src.offErr = nil; src.idErr = errors.New("no broker answers") })
	before := r.coll.Latest().Offsets
	r.clk.Advance(15 * 1e9)
	r.coll.CollectOffsets(r.ctx)
	if h := r.coll.Health(); h.LastOffsetsOK || h.OffsetsError == "" || r.coll.Latest().Offsets != before {
		t.Errorf("a cycle without an id: %+v", h)
	}
	src.answer("", nil)
	src.set(func() { src.idErr = nil })
	r.clk.Advance(15 * 1e9)
	r.coll.CollectOffsets(r.ctx)
	if r.coll.Latest().Offsets == before || r.coll.ClusterChange() != nil || !r.coll.Health().LastOffsetsOK {
		t.Errorf("a cycle with an empty id did not sample, or raised the state")
	}
	before = r.coll.Latest().Offsets
	if n := src.idReads() - reads; n != 2 {
		t.Errorf("the id was read %d times", n)
	}
	src.answer("first", nil)
	r.clk.Advance(15 * 1e9)
	r.coll.CollectOffsets(r.ctx)
	if got := r.coll.Latest().Offsets; got == before || !r.coll.Health().LastOffsetsOK {
		t.Errorf("no sample once the id is read again")
	}
}

// While a cycle of offsets waits for the cluster, a reading of the topology fails, and the client reconnects to another
// cluster inside the cycle, which ends with no error and a sample that is the other cluster's. The cycle reads the id
// before it keeps the sample: another id raises the state and throws it, so that the last reading stays the first
// cluster's and no point of the other one enters the series.
func TestASampleTakenWhileTheIDBecameUnsureAndChangedIsThrown(t *testing.T) {
	r, src := newIDRig(t, "first")
	key := source.PartitionKey("orders", 1)
	r.run(8)
	r.coll.flush(r.ctx)
	before := r.coll.Latest()
	r.clk.Advance(15 * 1e9)

	src.set(func() {
		src.inOffsets = func() {
			src.set(func() { src.inOffsets = nil })
			src.answer("first", errors.New("connection refused"))
			r.coll.CollectTopology(r.ctx)
			src.answer("second", nil)
			src.set(func() { src.skew = 1_000_000 })
		}
	})
	reads := src.idReads()
	r.coll.CollectOffsets(r.ctx)

	if n := src.idReads() - reads; n != 1 {
		t.Errorf("the id was read %d times", n)
	}
	ch := r.coll.ClusterChange()
	if ch == nil || ch.Expected != "first" || ch.Received != "second" {
		t.Fatalf("the state: %+v", ch)
	}
	if snap := r.coll.Latest(); snap.Offsets != before.Offsets || snap.Previous != before.Previous {
		t.Errorf("the last reading of the offsets changed: at %d, before %d", snap.Offsets.At, before.Offsets.At)
	}
	r.clk.Advance(15 * 1e9)
	r.coll.CollectOffsets(r.ctx) // the state lasts: nothing is asked
	if n := src.idReads() - reads; n != 1 {
		t.Errorf("the id was read %d times with the state lasting", n)
	}
	r.coll.flush(r.ctx)
	to := r.clk.Now().Unix()
	fine, err := r.coll.Series(r.ctx, KindEnd, key, StepFine, start.Unix(), to)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range fine.Points(start.Unix(), to) {
		if p.V >= 1_000_000 {
			t.Errorf("a point of the other cluster in the series: %+v", p)
		}
	}
}

// The same cycle, with the id that did not change: the sample is kept after one read of the id.
func TestASampleTakenWhileTheIDBecameUnsureIsKeptWhenTheIDIsTheSame(t *testing.T) {
	r, src := newIDRig(t, "first")
	r.run(8)
	before := r.coll.Latest()
	r.clk.Advance(15 * 1e9)

	src.set(func() {
		src.inOffsets = func() {
			src.set(func() { src.inOffsets = nil })
			src.answer("first", errors.New("connection refused"))
			r.coll.CollectTopology(r.ctx)
			src.answer("first", nil)
		}
	})
	reads := src.idReads()
	r.coll.CollectOffsets(r.ctx)

	if n := src.idReads() - reads; n != 1 {
		t.Errorf("the id was read %d times", n)
	}
	if got := r.coll.Latest().Offsets; got == before.Offsets || got.At <= before.Offsets.At || r.coll.ClusterChange() != nil {
		t.Errorf("the sample was not kept, or the state was raised")
	}
	for range 3 {
		r.clk.Advance(15 * 1e9)
		r.coll.CollectOffsets(r.ctx)
	}
	if n := src.idReads() - reads; n != 4 {
		t.Errorf("the id was read %d times in four cycles that kept a sample", n)
	}
}

// An id that cannot be read at the end of the cycle throws the sample and leaves the id to confirm, as at its start.
func TestASampleTakenWhileTheIDBecameUnsureIsThrownWhenTheIDCannotBeRead(t *testing.T) {
	r, src := newIDRig(t, "first")
	r.run(8)
	before := r.coll.Latest()
	r.clk.Advance(15 * 1e9)

	src.set(func() {
		src.inOffsets = func() {
			src.set(func() { src.inOffsets = nil })
			src.answer("first", errors.New("connection refused"))
			r.coll.CollectTopology(r.ctx)
			src.set(func() { src.idErr = errors.New("no broker answers") })
		}
	})
	r.coll.CollectOffsets(r.ctx)
	if r.coll.Latest().Offsets != before.Offsets || r.coll.ClusterChange() != nil {
		t.Errorf("the sample was kept, or the state raised")
	}
	if h := r.coll.Health(); h.LastOffsetsOK || h.OffsetsError == "" {
		t.Errorf("health: %+v", h)
	}
	src.answer("first", nil)
	src.set(func() { src.idErr = nil })
	r.clk.Advance(15 * 1e9)
	r.coll.CollectOffsets(r.ctx)
	if r.coll.Latest().Offsets == before.Offsets || !r.coll.Health().LastOffsetsOK {
		t.Errorf("no sample once the id is read again")
	}
}
