package collector

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// featured counts the readings of the features and answers them as scripted.
type featured struct {
	source.Source
	reads atomic.Int32
	mu    sync.Mutex
	err   error
	kept  *kafkaclient.Features
}

func (f *featured) Features(ctx context.Context) (*kafkaclient.Features, error) {
	f.reads.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.kept, f.err
}

// The features are read once before the first topology, then every hour, and a cluster that does not
// answer raises nothing: no problem, no failure of the collection.
func TestTheFeaturesAreReadAtStartThenEveryHourAndAFailureRaisesNothing(t *testing.T) {
	r := newRig(t)
	src := &featured{Source: r.sim, err: errors.New("api versions: broker 1 is silent")}
	r.coll.SetSource(src)
	r.coll.CollectFeatures(r.ctx)
	if n := src.reads.Load(); n != 1 {
		t.Fatalf("%d readings, want 1", n)
	}
	r.run(2)
	if h := r.coll.Health(); !h.LastTopologyOK || !h.LastOffsetsOK || h.Panics != 0 {
		t.Errorf("health after a silent reading of the features: %+v", h)
	}

	ctx, cancel := context.WithCancel(r.ctx)
	var wg sync.WaitGroup
	r.coll.startFeaturesLoop(ctx, &wg)
	r.clk.BlockUntil(1)
	r.clk.Advance(FeaturesEvery - time.Minute)
	time.Sleep(50 * time.Millisecond)
	if n := src.reads.Load(); n != 1 {
		t.Errorf("%d readings before the hour, want 1", n)
	}
	r.clk.Advance(time.Minute)
	deadline := time.Now().Add(5 * time.Second)
	for src.reads.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := src.reads.Load(); n != 2 {
		t.Errorf("%d readings after the hour, want 2", n)
	}
	cancel()
	wg.Wait()
}

// downTopology is a source whose topology can be made to fail.
type downTopology struct {
	*featured
	down atomic.Bool
}

func (d *downTopology) Topology(ctx context.Context) (*source.Topology, error) {
	if d.down.Load() {
		return nil, errors.New("metadata: nobody answers")
	}
	return d.featured.Source.Topology(ctx)
}

// A Koncierge started while the cluster cannot be reached has read no features: each topology reading that
// succeeds reads them again, until they are read; the hour is the pace once they are. A topology that fails
// does not ask for them.
func TestFeaturesNeverReadAreAskedAgainAtEachTopologyCycleThatSucceeds(t *testing.T) {
	r := newRig(t)
	f := &featured{Source: r.sim, err: errors.New("api versions: broker 1 is silent")}
	src := &downTopology{featured: f}
	src.down.Store(true)
	r.coll.SetSource(src)
	r.coll.CollectFeatures(r.ctx) // the start: the cluster is down
	r.coll.topologyCycle(r.ctx)
	if n := f.reads.Load(); n != 1 {
		t.Fatalf("%d readings while the topology fails, want only the first", n)
	}
	// The cluster is back, the features still fail once, then they answer.
	src.down.Store(false)
	r.coll.topologyCycle(r.ctx)
	r.coll.topologyCycle(r.ctx)
	if n := f.reads.Load(); n != 3 {
		t.Fatalf("%d readings after two topology cycles that succeed, want 3", n)
	}
	f.mu.Lock()
	f.err, f.kept = nil, &kafkaclient.Features{Levels: map[string]int16{"metadata.version": 33}}
	f.mu.Unlock()
	r.coll.topologyCycle(r.ctx)
	if n := f.reads.Load(); n != 4 {
		t.Fatalf("%d readings once the cluster answers them, want 4", n)
	}
	for range 3 {
		r.coll.topologyCycle(r.ctx)
	}
	if n := f.reads.Load(); n != 4 {
		t.Errorf("%d readings: read once, they wait for the hour", n)
	}
}
