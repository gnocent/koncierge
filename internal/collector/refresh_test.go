package collector

import (
	"context"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/source"
)

// parkedIn counts the goroutines that wait in a select inside the function of that
// name (as a stack dump writes it, "(*Cluster).Refresh(").
func parkedIn(frame string) int {
	buf := make([]byte, 1<<16)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			buf = buf[:n]
			break
		}
		buf = make([]byte, 2*len(buf))
	}
	parked := 0
	for _, g := range strings.Split(string(buf), "\n\n") {
		if strings.HasPrefix(g, "goroutine ") && strings.Contains(g, " [select") && strings.Contains(g, frame) {
			parked++
		}
	}
	return parked
}

// held holds the topology readings while armed, until released or ended.
type held struct {
	source.Source
	armed    atomic.Bool
	calls    atomic.Int32 // readings held
	returned atomic.Int32
	release  chan struct{}
}

func newHeld(src source.Source) *held { return &held{Source: src, release: make(chan struct{})} }

func (s *held) Topology(ctx context.Context) (*source.Topology, error) {
	if !s.armed.Load() {
		return s.Source.Topology(ctx)
	}
	s.calls.Add(1)
	defer s.returned.Add(1)
	select {
	case <-s.release:
		return s.Source.Topology(ctx)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// waitFor waits for something that is bound to happen: the limit is there to end a
// test that hangs, not to measure how long it takes, which a loaded machine stretches.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(time.Minute); !ok(); {
		if time.Now().After(end) {
			t.Fatalf("waited for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A refresh asked while one is in flight waits for it: N clicks are not N
// readings of the whole cluster.
func TestRefreshesAreCoalesced(t *testing.T) {
	r := newRig(t)
	src := newHeld(r.sim)
	src.armed.Store(true)
	r.coll.SetSource(src)
	first := make(chan struct{})
	go func() {
		defer close(first)
		r.coll.Refresh(time.Minute, nil)
	}()
	waitFor(t, "a refresh in flight", func() bool { return src.calls.Load() == 1 })
	done, _, own := r.coll.refresh(time.Now().Add(time.Minute), func() bool { return false }, 0)
	if own {
		t.Fatal("a second refresh started next to the one in flight")
	}
	close(src.release)
	<-done
	<-first
	if n := src.calls.Load(); n != 1 {
		t.Errorf("%d readings", n)
	}
	if r.coll.Latest().Offsets == nil {
		t.Error("the offsets were not read")
	}
}

// A refresh ends with Run, which waits for it: the history is closed after Run.
// One asked after the stop reads nothing.
func TestRefreshEndsWithRun(t *testing.T) {
	r := newRig(t)
	src := newHeld(r.sim)
	r.coll.SetSource(src)
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		r.coll.Run(ctx)
	}()
	waitFor(t, "a first reading", func() bool { return r.coll.Latest().Offsets != nil })
	src.armed.Store(true)
	go r.coll.Refresh(time.Minute, nil)
	waitFor(t, "a refresh in flight", func() bool { return src.calls.Load() == 1 })
	cancel()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not end")
	}
	if src.returned.Load() != 1 {
		t.Error("Run ended before the refresh")
	}
	if h := r.coll.Health(); h.TopologyFailures != 0 {
		t.Errorf("a stop counted as a failure: %+v", h)
	}
	r.coll.Refresh(time.Second, nil)
	if n := src.calls.Load(); n != 1 {
		t.Errorf("read after the stop: %d readings", n)
	}
}

// brokenTopology breaks every topology reading.
type brokenTopology struct{ source.Source }

func (brokenTopology) Topology(context.Context) (*source.Topology, error) {
	panic("a fault in a refresh")
}

// A refresh that breaks is a broken cycle, not the end of the process.
func TestBrokenRefreshIsGuarded(t *testing.T) {
	r := newRig(t)
	r.coll.SetSource(brokenTopology{r.sim})
	r.coll.Refresh(5*time.Second, nil)
	if h := r.coll.Health(); h.Panics != 1 {
		t.Errorf("not counted: %+v", h)
	}
}

// A stop in the middle of a topology reading is no failure of the cluster: no
// failed capture in the timeline, no failure counted.
func TestStopDuringTopologyIsNoFailure(t *testing.T) {
	r := newRig(t)
	r.run(2)
	src := newHeld(r.sim)
	src.armed.Store(true)
	r.coll.SetSource(src)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for src.calls.Load() == 0 {
			time.Sleep(5 * time.Millisecond)
		}
		cancel()
	}()
	r.coll.CollectTopology(ctx)
	if h := r.coll.Health(); h.TopologyFailures != 0 || !h.LastTopologyOK {
		t.Errorf("health: %+v", h)
	}
	caps, err := r.hist.Captures(r.ctx, start.UnixMilli(), r.clk.Now().UnixMilli()+1, 1000)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range caps {
		if c.Status == "failed" {
			t.Errorf("failed capture: %+v", c)
		}
	}
}

// A refresh asked while one is in flight began its wait after the reading of that
// one: with no way to tell what the reading saw, it gets one that began after its
// call. The callers that wait together share that one reading: three clicks are
// two readings, not three.
func TestAJoinedRefreshGetsAReadingBegunAfterItsCall(t *testing.T) {
	r := newRig(t)
	src := newHeld(r.sim)
	src.armed.Store(true)
	r.coll.SetSource(src)
	var callers sync.WaitGroup
	call := func() {
		callers.Add(1)
		go func() {
			defer callers.Done()
			r.coll.Refresh(time.Minute, nil)
		}()
	}
	before := parkedIn("(*Cluster).Refresh(")
	call()
	waitFor(t, "a refresh in flight", func() bool { return src.calls.Load() == 1 })
	call()
	call()
	// The two join the one in flight once they wait for it, like the first, in Refresh.
	waitFor(t, "the three callers waiting", func() bool { return parkedIn("(*Cluster).Refresh(") == before+3 })
	if n := src.calls.Load(); n != 1 {
		t.Fatalf("%d readings while one is held: a refresh next to the one in flight", n)
	}
	close(src.release)
	callers.Wait()
	if n := src.calls.Load(); n != 2 {
		t.Errorf("%d readings for a refresh and two that joined it, want 2: the joined ones left with a reading that began before them, or read each for itself", n)
	}
}

// A reading that began after a call serves it when it is already over: a caller slow to
// ask for the next reading, whom the first of the others has served, does not read again.
func TestACallServedByAReadingThatIsOverReadsNothingMore(t *testing.T) {
	r := newRig(t)
	src := newHeld(r.sim)
	src.armed.Store(true)
	close(src.release)
	r.coll.SetSource(src)
	never := func() bool { return false }
	deadline := time.Now().Add(time.Minute)

	// Two calls come before any reading: one of them reads, and it is over.
	done, seq, own := r.coll.refresh(deadline, never, 0)
	if !own {
		t.Fatal("no reading was made for the first call")
	}
	<-done
	// The other asks only now: the reading began after its call, it is over, and it serves.
	again, again1, own := r.coll.refresh(deadline, never, 0)
	if own || again != done || again1 != seq || src.calls.Load() != 1 {
		t.Errorf("a reading over that began after the call: own %v, number %d of %d, %d readings", own, again1, seq, src.calls.Load())
	}
	// A call that comes now is served by a reading that begins now.
	next, nextSeq, own := r.coll.refresh(deadline, never, seq)
	if !own || nextSeq != seq+1 {
		t.Fatalf("a call after the reading: own %v, number %d", own, nextSeq)
	}
	<-next
	if n := src.calls.Load(); n != 2 {
		t.Errorf("%d readings, want 2", n)
	}
}
