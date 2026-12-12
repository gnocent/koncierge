package collector

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/offsetstream"
	"koncierge/internal/source"
)

// proofSource gives the simulator the group "app", one member assigned the partitions 0 to 2 of clickstream,
// with the end offsets and the commits that the test sets: nothing else moves them.
type proofSource struct {
	source.Source
	ends, commits map[int32]int64
}

func (s *proofSource) Topology(ctx context.Context) (*source.Topology, error) {
	topo, err := s.Source.Topology(ctx)
	if err != nil {
		return nil, err
	}
	topo.Groups = append(topo.Groups, source.Group{Name: "app", State: "Stable", Type: "classic", ProtocolType: "consumer", Protocol: "range",
		Members: []source.Member{{ID: "m1", ClientID: "app-1", ClientHost: "10.0.0.1", Assigned: map[string][]int32{"clickstream": {0, 1, 2}}}}})
	slices.SortFunc(topo.Groups, func(a, b source.Group) int { return strings.Compare(a.Name, b.Name) })
	return topo, nil
}

func (s *proofSource) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	o, err := s.Source.Offsets(ctx, topics, groups)
	if err != nil {
		return nil, err
	}
	o.End["clickstream"] = maps.Clone(s.ends)
	o.Commits["app"] = map[string]map[int32]int64{"clickstream": maps.Clone(s.commits)}
	return o, nil
}

// proofRig is a collector with a stream that tells the advances of the group "app" as the test records them.
type proofRig struct {
	*rig
	src *proofSource
	fs  *advStream
	// log are the instants of the advances of the group, and at those of each partition.
	log []time.Time
	at  map[int32]time.Time
	// began is the instant of the first tick.
	began time.Time
}

func newProofRig(t *testing.T) *proofRig {
	r := newRig(t)
	p := &proofRig{rig: r, at: map[int32]time.Time{}, began: r.clk.Now()}
	p.src = &proofSource{Source: r.sim, ends: map[int32]int64{0: 1000, 1: 1000, 2: 1000}, commits: map[int32]int64{0: 1000, 1: 1000, 2: 1000}}
	p.fs = &advStream{fakeStream: newFakeStream(offsetstream.Live), advances: map[string][]offsetstream.PartitionAdvance{}}
	r.coll = New(r.cfg, p.src, r.hist, Options{Clock: r.clk, OffsetStream: p.fs})
	r.coll.CollectTopology(r.ctx)
	return p
}

// advanced notes that the position of a partition moved forward now.
func (p *proofRig) advanced(part int32) {
	now := p.clk.Now()
	p.at[part] = now
	if n := len(p.log); n == 0 || !p.log[n-1].Equal(now) {
		p.log = append(p.log, now)
	}
}

// publish tells the stream what was recorded.
func (p *proofRig) publish() {
	p.fs.mu.Lock()
	defer p.fs.mu.Unlock()
	info := offsetstream.GroupInfo{Name: "app", Partitions: 3, CommitsTotal: 100}
	if n := len(p.log); n >= 1 {
		info.LastAdvance = p.log[n-1]
	}
	if n := len(p.log); n >= 2 {
		info.PrevAdvance = p.log[n-2]
	}
	p.fs.groups["app"] = info
	var advs []offsetstream.PartitionAdvance
	for _, part := range slices.Sorted(maps.Keys(p.at)) {
		advs = append(advs, advOf(part, p.at[part]))
	}
	p.fs.advances["app"] = advs
}

// tick reads the offsets, says what the stream knows, and returns what the group is judged to be; then 15 s pass.
func (p *proofRig) tick() diag.Activity {
	p.t.Helper()
	p.coll.CollectOffsets(p.ctx)
	p.publish()
	a := p.coll.Live().Activity["app"]
	p.clk.Advance(15 * time.Second)
	return a
}

// A partition that is little fed and read within seconds is not stalled: a message every 6 minutes on a partition lags
// for one cycle at each of them, and its last advance is 6 minutes old (more than the window of the group) when it does.
// Nothing waits for the group for longer than the window.
func TestAPartitionThatIsLittleFedAndReadPromptlyIsNeverStalled(t *testing.T) {
	p := newProofRig(t)
	count := func(part int32, elapsed time.Duration) int64 { // five messages every 6 minutes, a partition every 2 minutes
		if offset := 2 * time.Minute * time.Duration(part); elapsed >= offset {
			return int64((elapsed-offset)/(6*time.Minute) + 1)
		}
		return 0
	}
	for i := range 4 * 40 {
		elapsed := p.clk.Now().Sub(p.began)
		prev := maps.Clone(p.src.ends)
		for part := range int32(3) {
			p.src.ends[part] = 1000 + 5*count(part, elapsed)
		}
		for part, was := range prev { // the consumer commits within a cycle: what was there one cycle before
			if was > p.src.commits[part] {
				p.src.commits[part] = was
				p.advanced(part)
			}
		}
		a := p.tick()
		if len(a.Stalled) != 0 {
			t.Fatalf("minute %d: %+v of the partitions read within a cycle (ends %v, commits %v)", i/4, a.Stalled, p.src.ends, p.src.commits)
		}
	}
	if a := p.coll.Live().Activity["app"]; a.State == diag.ActivityUnknown {
		t.Fatalf("the test needs a judged group: %+v", a)
	}
}

// A freeze is still told, once the oldest message that waits is older than the window.
func TestAPartitionThatHoldsAnOldMessageIsStalledAfterTheWindow(t *testing.T) {
	p := newProofRig(t)
	p.src.ends[0], p.src.commits[0] = 1500, 1495 // five messages wait since the first cycle, nothing is read of them
	p.advanced(0)
	var stalled []int32
	for i := range 4 * 7 {
		for part := range int32(3) {
			if part == 0 {
				continue
			}
			p.src.ends[part] += 10
			p.src.commits[part] = p.src.ends[part]
			p.advanced(part)
		}
		a := p.tick()
		stalled = stalledParts(a)
		if minute := i / 4; (minute < 5 && len(stalled) != 0) || (minute >= 6 && !slices.Equal(stalled, []int32{0})) {
			t.Fatalf("minute %d: stalled %v", minute, stalled)
		}
	}
	if !slices.Equal(stalled, []int32{0}) {
		t.Fatalf("after 7 minutes: stalled %v", stalled)
	}
}

// A topic that is transactional: a client that commits the last message plus one stops before the marker that closes the
// transaction, which stands one offset above. That makes a lag of one on each partition, for as long as the topic is
// quiet, and nothing frozen. A partition that holds more than one message in its lag, and does not move, still is.
func TestALagOfOneThatDoesNotMoveIsNoFreeze(t *testing.T) {
	p := newProofRig(t)
	p.src.ends = map[int32]int64{0: 1500, 1: 1500, 2: 1500}
	p.src.commits = map[int32]int64{0: 1490, 1: 1499, 2: 1499}
	for part := range int32(3) {
		p.at[part] = p.began
	}
	p.log = []time.Time{p.began.Add(-2 * time.Minute), p.began}
	var a diag.Activity
	for range 4 * 12 {
		a = p.tick()
	}
	if a.State == diag.ActivityUnknown {
		t.Fatalf("the test needs a judged group: %+v", a)
	}
	if got := stalledParts(a); !slices.Equal(got, []int32{0}) {
		t.Fatalf("stalled %v, want the partition 0 only (ten messages wait, the others are at the marker)", got)
	}
}

// The captures tell the topics of each group from the pairs that it is followed on (indexed once by group): the
// result of a group is its own, whatever the others do, and the same as when one group is asked alone (Stalled).
func TestTheStalledTopicsOfACaptureAreThoseOfTheGroupAlone(t *testing.T) {
	m := newManualRig(t, nil)
	m.src.second = true // assign-app commits orders too, at an offset that never moves; "gone" commits clickstream
	for i := range 4 * 10 {
		m.step(int64(100+10*i), 15*time.Second)
	}
	all := m.coll.Live().Activity
	a, ok := all["assign-app"]
	if !ok || a.State != diag.ActivityActive || a.Source != diag.SourceCaptures {
		t.Fatalf("assign-app: %+v", a)
	}
	if len(a.Stalled) != 1 || a.Stalled[0].Topic != "orders" || a.StalledTotal != 1 {
		t.Fatalf("stalled of assign-app: %+v (total %d), want orders alone", a.Stalled, a.StalledTotal)
	}
	alone, total := m.coll.Stalled("assign-app", a, nil)
	if total != 1 || len(alone) != 1 || alone[0] != a.Stalled[0] {
		t.Errorf("asked alone: %+v (total %d), listed with the others: %+v", alone, total, a.Stalled)
	}
	if g := all["gone"]; len(g.Stalled) != 0 {
		t.Errorf("the group without member holds nothing: %+v", g.Stalled)
	}
}
