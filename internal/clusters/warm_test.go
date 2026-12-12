package clusters

import (
	"sync"
	"testing"
	"time"
)

// The memos of the series are filled together by warm, and several calls at once do not fail.
func TestWarmFillsTheMemosOfTheSeries(t *testing.T) {
	r := newRig(t)
	r.run(2)
	snap := r.c.coll.Latest()
	v := &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap}
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.c.warm(r.ctx, v)
		}()
	}
	wg.Wait()
	r.c.cols.mu.Lock()
	writes := r.c.cols.writes
	r.c.cols.mu.Unlock()
	r.c.purges.mu.Lock()
	purges := r.c.purges.rates
	r.c.purges.mu.Unlock()
	r.c.silent.ratesMu.Lock()
	rates := r.c.silent.ratesOK
	r.c.silent.ratesMu.Unlock()
	if len(writes) == 0 || purges == nil || !rates {
		t.Errorf("writes %d, purges %v, rates %v", len(writes), purges != nil, rates)
	}
	if r.c.warming.done != nil {
		t.Errorf("a warming is still in flight")
	}
}

// The diagnosis does not wait for the purge rates, which only the list of the topics reads: a
// slow reading of the starts (the memo is locked while it is read) holds up no input; the rates
// are read in the background, and are there once it ends.
func TestInputDoesNotWaitForThePurgeRates(t *testing.T) {
	r := newRig(t)
	r.run(2)
	snap := r.c.coll.Latest()
	v := &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap}
	r.c.purges.mu.Lock() // a reading of the starts that does not end
	unlocked := false
	unlock := func() {
		if !unlocked {
			unlocked = true
			r.c.purges.mu.Unlock()
		}
	}
	defer unlock()
	done := make(chan error, 1)
	go func() {
		_, err := r.c.input(r.ctx, v)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("input waits for the purge rates")
	}
	unlock()
	deadline := time.Now().Add(5 * time.Second)
	for {
		r.c.purges.mu.Lock()
		ok := r.c.purges.rates != nil
		r.c.purges.mu.Unlock()
		if ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the purge rates are not read in the background")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
