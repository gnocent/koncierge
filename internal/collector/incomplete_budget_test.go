package collector

import (
	"context"
	"errors"
	"testing"
	"time"

	"koncierge/internal/source"
)

func TestPreviewTimesFollowTheLastReading(t *testing.T) {
	s := time.Second
	for _, tc := range []struct{ d, each, total, budget time.Duration }{
		{0, 5 * s, 10 * s, 30 * s},
		{1 * s, 5 * s, 10 * s, 30 * s},
		{2500 * time.Millisecond, 5 * s, 10 * s, 30 * s},
		{7 * s, 14 * s, 28 * s, 45 * s},
		{15 * s, 15 * s, 30 * s, 55 * s},
		{20 * s, 12500 * time.Millisecond, 25 * s, 55 * s},
		{60 * s, 5 * s, 10 * s, 55 * s},
	} {
		each, total := previewTimes(tc.d)
		if each != tc.each || total != tc.total {
			t.Errorf("d=%v: each %v total %v, want %v %v", tc.d, each, total, tc.each, tc.total)
		}
		c := &Cluster{readTook: tc.d}
		if got := c.ActionBudget(30 * s); got != tc.budget {
			t.Errorf("d=%v: budget %v, want %v", tc.d, got, tc.budget)
		}
	}
}

// downSource fails to read the topology.
type downSource struct{ source.Source }

func (downSource) Topology(context.Context) (*source.Topology, error) {
	return nil, errors.New("unreachable")
}

// A failed reading says nothing of the time that a reading takes: the duration of the last success stays.
func TestAFailedReadingKeepsTheTimeOfTheLastSuccess(t *testing.T) {
	r := newRig(t)
	r.coll.CollectTopology(r.ctx)
	r.coll.mu.Lock()
	r.coll.readTook = 7 * time.Second
	r.coll.mu.Unlock()
	r.coll.SetSource(downSource{r.sim})
	r.coll.CollectTopology(r.ctx)
	if got := r.coll.ReadTook(); got != 7*time.Second || r.coll.Health().LastTopologyOK {
		t.Fatalf("after a failed reading: %v, last reading ok %v", got, r.coll.Health().LastTopologyOK)
	}
	r.coll.SetSource(r.sim)
	r.coll.CollectTopology(r.ctx)
	if got := r.coll.ReadTook(); got == 7*time.Second {
		t.Fatal("a reading that succeeds did not write its duration")
	}
}
