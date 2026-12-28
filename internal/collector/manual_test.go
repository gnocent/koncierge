package collector

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/offsetstream"
	"koncierge/internal/source"
)

// manualSource adds two groups to the simulator: assign-app, which assigns its partitions itself
// (Empty, no protocol type, no member: what assign() leaves in Kafka), and gone, a coordinated
// group whose members left (it keeps its protocol type). Both commit the offset the test sets on
// the partition 0 of clickstream, far behind its end.
type manualSource struct {
	source.Source
	assign, gone int64
	hidden       bool // assign-app is not in the offsets
	noEnds       bool // the end offsets of clickstream are not read
	// second makes assign-app commit a second topic too, orders, at an offset that never moves.
	second bool
}

func (m *manualSource) Topology(ctx context.Context) (*source.Topology, error) {
	topo, err := m.Source.Topology(ctx)
	if err != nil {
		return nil, err
	}
	topo.Groups = append(topo.Groups,
		source.Group{Name: "assign-app", State: "Empty"},
		source.Group{Name: "gone", State: "Empty", ProtocolType: "consumer"})
	slices.SortFunc(topo.Groups, func(a, b source.Group) int { return strings.Compare(a.Name, b.Name) }) // Topology.Group searches
	return topo, nil
}

func (m *manualSource) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	s, err := m.Source.Offsets(ctx, topics, groups)
	if err != nil {
		return nil, err
	}
	if !m.hidden {
		s.Commits["assign-app"] = map[string]map[int32]int64{"clickstream": {0: m.assign}}
	}
	if m.noEnds {
		delete(s.End, "clickstream")
	}
	s.Commits["gone"] = map[string]map[int32]int64{"clickstream": {0: m.gone}}
	if m.second && !m.hidden {
		s.Commits["assign-app"]["orders"] = map[int32]int64{0: 50}
	}
	return s, nil
}

type manualRig struct {
	*rig
	src *manualSource
}

func newManualRig(t *testing.T, fs *fakeStream) *manualRig {
	r := newRig(t)
	m := &manualRig{rig: r, src: &manualSource{Source: r.sim, assign: 100, gone: 100}}
	if fs != nil {
		r.coll = New(r.cfg, m.src, r.hist, Options{Clock: r.clk, OffsetStream: fs})
	} else {
		r.coll = New(r.cfg, m.src, r.hist, Options{Clock: r.clk})
	}
	r.coll.CollectTopology(r.ctx)
	return m
}

// step takes one capture with the offset that assign-app commits, then lets d pass.
func (m *manualRig) step(offset int64, d time.Duration) {
	m.t.Helper()
	m.src.assign = offset
	m.coll.CollectOffsets(m.ctx)
	m.clk.Advance(d)
}

func (m *manualRig) activity() (diag.Activity, bool) {
	a, ok := m.coll.Live().Manual["assign-app"]
	return a, ok
}

func (m *manualRig) want(state, from string) {
	m.t.Helper()
	a, ok := m.activity()
	if !ok || a.State != state || a.Source != from {
		m.t.Fatalf("assign-app: %+v (judged %v), want %s from %s", a, ok, state, from)
	}
}

// Only the signature of assign() is manual: a coordinated group that emptied is not judged by its
// commits, whatever they do.
func TestOnlyTheGroupWithoutProtocolTypeAndMembersIsManual(t *testing.T) {
	m := newManualRig(t, nil)
	m.step(100, 15*time.Second)
	if _, ok := m.coll.Live().Manual["gone"]; ok {
		t.Fatal("a coordinated group whose members left is not manual")
	}
	if _, ok := m.activity(); !ok {
		t.Fatal("assign-app is manual")
	}
	for _, a := range m.coll.Live().Lags {
		if a.Group == "assign-app" && a.Lag <= 0 {
			t.Fatalf("the test needs a lag: %+v", a)
		}
	}
}

// A position that moves at every capture is a consumer that runs; before two advances were seen
// nothing is told, and the problem stays.
func TestAManualGroupWhoseCommitsMoveIsActive(t *testing.T) {
	m := newManualRig(t, nil)
	m.step(100, 15*time.Second)
	m.want(diag.ActivityUnknown, diag.SourceCaptures)
	m.step(110, 15*time.Second)
	m.want(diag.ActivityUnknown, diag.SourceCaptures) // one advance
	if a, in := m.coll.Live(), m.input(); !stoppedWithLag(in)["assign-app"] || a.Manual["assign-app"].State != diag.ActivityUnknown {
		t.Fatalf("unknown keeps the problem: %v", stoppedWithLag(in))
	}
	m.step(120, 15*time.Second)
	m.want(diag.ActivityActive, diag.SourceCaptures)
	if stoppedWithLag(m.input())["assign-app"] {
		t.Fatal("active: no more stopped with lag")
	}
	if !stoppedWithLag(m.input())["gone"] {
		t.Fatal("the coordinated group that emptied keeps the v14 judgement")
	}
}

// The light judgement, which the count of the stopped groups reads, says of each manual group what the whole of Live says.
func TestTheLightJudgementOfAManualGroupIsTheOneOfLive(t *testing.T) {
	m := newManualRig(t, nil)
	var seen []string
	same := func() {
		t.Helper()
		whole, light := m.coll.Live().Manual, m.coll.ManualActivity()
		if len(whole) != 1 || len(light) != 1 {
			t.Fatalf("judged by Live %v, by the light judgement %v, want assign-app alone", whole, light)
		}
		w, l := whole["assign-app"], light["assign-app"]
		if w.State != l.State || w.Source != l.Source || w.LastAdvance != l.LastAdvance || w.Window != l.Window || w.BeyondEnd != l.BeyondEnd {
			t.Fatalf("Live says %+v, the light judgement %+v", w, l)
		}
		if len(seen) == 0 || seen[len(seen)-1] != l.State {
			seen = append(seen, l.State)
		}
	}
	for i := range 4 {
		m.step(int64(100+10*i), 15*time.Second)
		same()
	}
	for range 4 * 30 { // stopped for half an hour
		m.step(130, 15*time.Second)
	}
	same()
	if want := []string{diag.ActivityUnknown, diag.ActivityActive, diag.ActivityInactive}; !slices.Equal(seen, want) {
		t.Fatalf("the states compared are %v, want %v", seen, want)
	}
}

// A reset moves the position once: it is no activity, however long after.
func TestAResetIsNoActivity(t *testing.T) {
	m := newManualRig(t, nil)
	for range 4 {
		m.step(100, 15*time.Second)
	}
	m.step(900, 15*time.Second) // the reset
	for range 40 {              // ten minutes
		m.step(900, 15*time.Second)
	}
	m.want(diag.ActivityUnknown, diag.SourceCaptures)
	if !stoppedWithLag(m.input())["assign-app"] {
		t.Fatal("a group that was reset is still stopped with lag")
	}
}

// ClearAdvances is what the stream is asked when Koncierge writes positions.
func (f *fakeStream) ClearAdvances(group string, _ time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cleared = append(f.cleared, group)
}

// A reset by Koncierge of a group that stopped is not an advance: the group is forgotten, stays
// unknown (the problem stays) and needs two advances of its own to be active again. The stream is
// told too.
func TestAResetByKonciergeForgetsTheAdvances(t *testing.T) {
	fs := newFakeStream(offsetstream.Failing) // the captures tell
	m := newManualRig(t, fs)
	for i := range 4 {
		m.step(int64(100+10*i), 15*time.Second)
	}
	m.want(diag.ActivityActive, diag.SourceCaptures)
	for range 4 * 30 { // stopped for half an hour
		m.step(130, 15*time.Second)
	}
	m.want(diag.ActivityInactive, diag.SourceCaptures)
	m.coll.ForgetAdvances([]string{"assign-app"}) // Koncierge resets forward, which the next capture sees
	m.step(900, 15*time.Second)
	m.step(900, 15*time.Second)
	m.want(diag.ActivityUnknown, diag.SourceCaptures)
	if !stoppedWithLag(m.input())["assign-app"] {
		t.Fatal("nobody reads: the problem stays")
	}
	if len(fs.cleared) != 1 || fs.cleared[0] != "assign-app" {
		t.Fatalf("the stream was told: %v", fs.cleared)
	}
	m.step(910, 15*time.Second) // the consumer is back
	m.want(diag.ActivityUnknown, diag.SourceCaptures)
	m.step(920, 15*time.Second)
	m.want(diag.ActivityActive, diag.SourceCaptures)
}

// A commit that repeats the same offset is no advance.
func TestTheSameOffsetCommittedAgainIsNoActivity(t *testing.T) {
	m := newManualRig(t, nil)
	for range 60 {
		m.step(100, 15*time.Second)
	}
	m.want(diag.ActivityUnknown, diag.SourceCaptures)
}

// A consumer that commits every 10 minutes is active between two commits, and stopped when twice that
// time has passed without one.
func TestACommitEveryTenMinutesIsActiveBetweenTwo(t *testing.T) {
	m := newManualRig(t, nil)
	m.step(100, 15*time.Second)
	m.step(110, 10*time.Minute) // the first advance
	m.step(120, 15*time.Second) // the second, 10 minutes after
	m.want(diag.ActivityActive, diag.SourceCaptures)
	minutes := func(n int) {
		for range n * 4 {
			m.step(120, 15*time.Second)
		}
	}
	minutes(12) // 12 minutes since the last advance: under twice the interval
	m.want(diag.ActivityActive, diag.SourceCaptures)
	minutes(9) // 21 minutes
	m.want(diag.ActivityInactive, diag.SourceCaptures)
	if !stoppedWithLag(m.input())["assign-app"] {
		t.Fatal("stopped for good: the problem is back")
	}
}

// With the stream live it is the stream that tells, from every commit it read; the captures take
// over when it is not live or does not hold the group.
func TestTheStreamTellsTheActivityWhenItIsLive(t *testing.T) {
	fs := newFakeStream(offsetstream.Live)
	m := newManualRig(t, fs)
	for range 6 { // the captures see a position that moves
		m.step(m.src.assign+10, 15*time.Second)
	}
	now := m.clk.Now()
	m.want(diag.ActivityUnknown, diag.SourceStream) // live and the group not held: it has not committed since it began
	fs.groups["assign-app"] = offsetstream.GroupInfo{Name: "assign-app", LastAdvance: now.Add(-time.Minute), PrevAdvance: now.Add(-2 * time.Minute)}
	m.want(diag.ActivityActive, diag.SourceStream)
	if a, _ := m.activity(); a.LastAdvance != now.Add(-time.Minute).UnixMilli() {
		t.Fatalf("last advance: %+v", a)
	}
	fs.groups["assign-app"] = offsetstream.GroupInfo{Name: "assign-app", LastAdvance: now.Add(-20 * time.Minute), PrevAdvance: now.Add(-21 * time.Minute)}
	m.want(diag.ActivityInactive, diag.SourceStream)
	fs.groups["assign-app"] = offsetstream.GroupInfo{Name: "assign-app", LastAdvance: now.Add(-time.Minute)}
	m.want(diag.ActivityUnknown, diag.SourceStream) // a reset seen by the stream

	for _, c := range []struct {
		name string
		set  func()
	}{
		{"starting", func() { fs.setState(offsetstream.Starting) }},
		{"failing", func() { fs.setState(offsetstream.Failing) }},
		{"capped", func() { fs.setState(offsetstream.Live); fs.capped = now }},
		{"untracked", func() {
			fs.capped = time.Time{}
			fs.groups["assign-app"] = offsetstream.GroupInfo{CommitsUntracked: true}
		}},
	} {
		c.set()
		t.Log(c.name)
		m.want(diag.ActivityActive, diag.SourceCaptures)
	}
}

// input is what the diagnosis reads of the cluster now.
func (m *manualRig) input() diag.Input {
	a := m.coll.Live()
	return diag.Input{Topology: m.coll.Latest().Topology, Lags: a.Lags, Manual: a.Manual}
}

func stoppedWithLag(in diag.Input) map[string]bool {
	out := map[string]bool{}
	for _, iss := range diag.Issues(in) {
		if iss.Kind == diag.KindStoppedWithLag {
			for _, it := range iss.Items {
				out[it.Name] = true
			}
		}
	}
	return out
}

// A group that left the list and came back is a new one: the advances it had before are not kept.
func TestAGroupThatLeftTheListComesBackWithoutAdvances(t *testing.T) {
	m := newManualRig(t, nil)
	for i := range 4 {
		m.step(int64(100+10*i), 15*time.Second)
	}
	m.want(diag.ActivityActive, diag.SourceCaptures)
	m.src.hidden = true
	m.step(130, 15*time.Second)
	m.src.hidden = false
	m.step(140, 15*time.Second)
	m.want(diag.ActivityUnknown, diag.SourceCaptures)
}

// A group held by the stream with no offset stored (the stream is at its ceiling of partitions) has
// no advance to tell: it is judged on the captures, as a group that is not held.
func TestAGroupHeldWithoutStoredPartitionIsJudgedOnTheCaptures(t *testing.T) {
	fs := newFakeStream(offsetstream.Live)
	m := newManualRig(t, fs)
	for range 6 {
		m.step(m.src.assign+10, 15*time.Second)
	}
	fs.groups["assign-app"] = offsetstream.GroupInfo{Name: "assign-app", Partitions: 0, CommitsTotal: 40}
	m.want(diag.ActivityUnknown, diag.SourceStream) // nothing over a limit: no advance since it began
	fs.dropped = offsetstream.Dropped{Partitions: 3}
	m.want(diag.ActivityActive, diag.SourceCaptures)
	fs.groups["assign-app"] = offsetstream.GroupInfo{Name: "assign-app", Partitions: 2, LastAdvance: m.clk.Now().Add(-time.Minute), PrevAdvance: m.clk.Now().Add(-2 * time.Minute)}
	m.want(diag.ActivityActive, diag.SourceStream) // it stores partitions: the stream tells
}

// An end offset not known makes the lag of zero a guess, not an activity: a consumer that died on a
// topic whose ends cannot be read is not "active".
func TestAZeroLagWithUnknownEndsIsNoActivity(t *testing.T) {
	m := newManualRig(t, nil)
	m.src.noEnds = true
	for range 6 {
		m.step(100, 15*time.Second)
	}
	a, ok := m.activity()
	if !ok || a.State != diag.ActivityUnknown {
		t.Fatalf("no end known, no advance: %+v (judged %v)", a, ok)
	}
	m.src.noEnds = false
	m.step(100, 15*time.Second)
	m.want(diag.ActivityUnknown, diag.SourceCaptures) // lag > 0 known, no advance: still unknown
}
