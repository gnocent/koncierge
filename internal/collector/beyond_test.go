package collector

import (
	"context"
	"encoding/json"
	"maps"
	"sync"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// beyondSim gives the topic clickstream the ends the test says (the same on its partitions) and the
// group "app" the commits it says, over the simulator: the ends and the commits of a sample come from
// the functions, called with the number of the sample, from 0.
type beyondSim struct {
	source.Source
	mu     sync.Mutex
	n      int
	end    func(n int) int64
	commit func(n int, end int64) map[int32]int64
}

// Topology adds the group "app", one that assigns its partitions itself (no member, no protocol).
func (s *beyondSim) Topology(ctx context.Context) (*source.Topology, error) {
	topo, err := s.Source.Topology(ctx)
	if err != nil {
		return nil, err
	}
	topo.Groups = append(topo.Groups, source.Group{Name: "app", State: "Empty", Type: "classic"})
	topo.Sort()
	return topo, nil
}

func (s *beyondSim) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	o, err := s.Source.Offsets(ctx, topics, groups)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	end := s.end(s.n)
	for p := range o.End["clickstream"] {
		o.End["clickstream"][p] = end
	}
	o.Commits["app"] = map[string]map[int32]int64{"clickstream": maps.Clone(s.commit(s.n, end))}
	s.n++
	return o, nil
}

type beyondRig struct {
	*rig
	src *beyondSim
	// seen are the samples' answers of the position: the offsets beyond the end of the partition 0 and
	// whether they are told, one by sample.
	seen []int64
}

func newBeyondRig(t *testing.T, end func(n int) int64, commit func(n int, end int64) map[int32]int64) *beyondRig {
	t.Helper()
	r := newRig(t)
	src := &beyondSim{Source: r.sim, end: end, commit: commit}
	r.coll = New(r.cfg, src, r.hist, Options{Clock: r.clk})
	r.coll.CollectTopology(r.ctx)
	return &beyondRig{rig: r, src: src}
}

// sample takes n samples of the offsets, 15 s apart, noting what the page of the group says of the
// partition 0 after each.
func (r *beyondRig) sample(n int) {
	r.t.Helper()
	for range n {
		r.coll.CollectOffsets(r.ctx)
		snap := r.coll.Latest()
		b, _ := snap.BeyondEnd("app", "clickstream", 0)
		r.seen = append(r.seen, b)
		r.clk.Advance(15 * time.Second)
	}
}

func (r *beyondRig) events() []store.Event {
	r.t.Helper()
	r.coll.CollectTopology(r.ctx)
	return about(r.journal(store.EvOffsetBeyondEnd), "app")
}

type beyondDetails struct {
	Partitions []struct {
		Topic     string
		Partition int32
		Commit    int64
		End       int64
		Beyond    int64
	}
	PartitionsTotal int   `json:"partitions_total"`
	Beyond          int64 `json:"beyond"`
}

// A group that is up to date on a topic that is written to is above the end it read at almost every
// sample: the ends are read before the commits (source.Kafka.Offsets), and 15 s of production go in
// between. It is never beyond the end: the commit is under the end of the sample that follows.
func TestAGroupUpToDateOnAnActiveTopicIsNeverBeyondTheEnd(t *testing.T) {
	r := newBeyondRig(t,
		func(n int) int64 { return 1_000_000 + int64(n)*15_000 }, // 1000 msg/s
		func(n int, end int64) map[int32]int64 {
			return map[int32]int64{0: end + 500, 1: end + 500, 2: end + 500}
		})
	r.sample(12)
	for i, b := range r.seen {
		if b != 0 {
			t.Errorf("sample %d: %d beyond the end", i, b)
		}
	}
	if got := r.events(); len(got) != 0 {
		t.Fatalf("events: %+v", got)
	}
	a := r.coll.Live().Activity["app"]
	if a.BeyondEnd != 0 || a.State != diag.ActivityActive {
		t.Errorf("judgement: %+v", a)
	}
}

// A commit at the end plus 1000 (essai E3: Kafka accepts it) is told once the end read at the next
// sample is still under it: one event, 1000 beyond the end, and not again while it stays.
func TestACommitBeyondTheEndIsToldOnceWhenConfirmedAtTheNextSample(t *testing.T) {
	r := newBeyondRig(t,
		func(n int) int64 { return 50_000 }, // an idle topic
		func(n int, end int64) map[int32]int64 { return map[int32]int64{0: end + 1000, 1: end, 2: end - 10} })
	r.sample(1)
	if got := r.events(); len(got) != 0 {
		t.Fatalf("told at the first sample, before the next end was read: %+v", got)
	}
	if r.seen[0] != 0 {
		t.Errorf("the page says %d beyond the end before it is confirmed", r.seen[0])
	}
	r.sample(1)
	got := r.events()
	if len(got) != 1 {
		t.Fatalf("events at the sample that confirms: %+v", got)
	}
	if r.seen[1] != 1000 {
		t.Errorf("beyond_end of the position: %d, want 1000", r.seen[1])
	}
	var d beyondDetails
	if err := json.Unmarshal(got[0].Details, &d); err != nil {
		t.Fatal(err)
	}
	if d.PartitionsTotal != 1 || d.Beyond != 1000 || len(d.Partitions) != 1 ||
		d.Partitions[0].Topic != "clickstream" || d.Partitions[0].Partition != 0 || d.Partitions[0].Commit != 51_000 ||
		d.Partitions[0].End != 50_000 || d.Partitions[0].Beyond != 1000 || got[0].Severity != store.SevWarn {
		t.Errorf("details: %s (%s)", got[0].Details, got[0].Severity)
	}
	// It stays three samples: still one event, and the lag is not negative.
	r.sample(3)
	if got := r.events(); len(got) != 1 {
		t.Fatalf("events after three more samples: %+v", got)
	}
	for i, b := range r.seen[1:] {
		if b != 1000 {
			t.Errorf("sample %d: %d beyond the end", i+1, b)
		}
	}
	for _, g := range r.coll.Live().Lags {
		if g.Group == "app" && g.Lag < 0 {
			t.Errorf("negative lag: %+v", g)
		}
	}
}

// A group that goes back under the end and past it again tells it again: once per entry in the state.
func TestBeyondTheEndIsToldAtEachEntryIntoTheStateNotAtEachSample(t *testing.T) {
	var beyond bool
	r := newBeyondRig(t,
		func(n int) int64 { return 50_000 },
		func(n int, end int64) map[int32]int64 {
			if beyond {
				return map[int32]int64{0: end + 1000}
			}
			return map[int32]int64{0: end - 5}
		})
	beyond = true
	r.sample(3)
	if got := r.events(); len(got) != 1 {
		t.Fatalf("first entry: %+v", got)
	}
	beyond = false
	r.sample(2)
	beyond = true
	r.sample(3)
	if got := r.events(); len(got) != 2 {
		t.Fatalf("second entry: %+v", got)
	}
}

// A group with a lag of zero because its commit stands past the end does not run for that: it is judged
// on its advances (here: none seen), not active.
func TestAGroupBeyondTheEndWithNoLagIsNotActive(t *testing.T) {
	r := newBeyondRig(t,
		func(n int) int64 { return 50_000 },
		func(n int, end int64) map[int32]int64 { return map[int32]int64{0: end + 1000} })
	r.sample(3)
	a := r.coll.Live().Activity["app"]
	if a.BeyondEnd != 1 || a.State == diag.ActivityActive {
		t.Fatalf("judgement of a group beyond the end: %+v", a)
	}
	if m := r.coll.Live().Manual["app"]; m.State == diag.ActivityActive || m.BeyondEnd != 1 {
		t.Errorf("a manual group beyond the end: %+v", m)
	}
	for _, g := range r.coll.Live().Lags {
		if g.Group == "app" && g.Lag != 0 {
			t.Errorf("the lag of a partition beyond the end stays 0: %+v", g)
		}
	}
}

// omitApp is a source that leaves the group "app" out of the sample when told to, without an error for it: what a
// listing of the groups that is incomplete gives.
type omitApp struct {
	source.Source
	omit bool
}

func (o *omitApp) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	s, err := o.Source.Offsets(ctx, topics, groups)
	if err == nil && o.omit {
		delete(s.Commits, "app")
	}
	return s, err
}

// A group that a sample does not hold, because the list of the groups is incomplete (GroupsIncomplete: it may still
// exist), keeps its state: it is not past the end for one sample, and again for another that has to confirm it.
func TestAGroupAbsentFromAPartialSampleStaysBeyondTheEnd(t *testing.T) {
	r := newRig(t)
	sim := &beyondSim{Source: r.sim, end: func(n int) int64 { return 50_000 },
		commit: func(n int, end int64) map[int32]int64 { return map[int32]int64{0: end + 1000} }}
	om := &omitApp{Source: sim}
	r.coll = New(r.cfg, om, r.hist, Options{Clock: r.clk})
	r.coll.CollectTopology(r.ctx)
	br := &beyondRig{rig: r, src: sim}
	br.sample(3)
	if a := r.coll.Live().Activity["app"]; a.BeyondEnd != 1 {
		t.Fatalf("the test needs a group beyond the end: %+v", a)
	}
	om.omit = true
	r.coll.Latest().Topology.GroupsIncomplete = true
	br.sample(1)
	if a := r.coll.Live().Activity["app"]; a.BeyondEnd != 1 {
		t.Errorf("a partial listing of the groups: %+v, the state must stand", a)
	}
	// A listing that is complete says the group is gone: the state goes.
	r.coll.Latest().Topology.GroupsIncomplete = false
	br.sample(1)
	if a, held := r.coll.Live().Activity["app"]; held && a.BeyondEnd != 0 {
		t.Errorf("a group gone: %+v", a)
	}
}
