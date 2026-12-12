package collector

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"

	"koncierge/internal/config"
	"koncierge/internal/offsetstream"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// fakeStream is a stream of __consumer_offsets that says what the test makes it say.
type fakeStream struct {
	mu       sync.Mutex
	state    offsetstream.State
	started  time.Time
	groups   map[string]offsetstream.GroupInfo
	commits  map[string][]offsetstream.PartitionCommit
	rebs     []offsetstream.Rebalance
	seeds    map[string]offsetstream.Membership
	seedAt   map[string]time.Time
	seedN    map[string]int
	observed map[string]string
	seq      uint64
	// dropped, gaps and errs are what the status says; refuse are the groups it has no room for.
	dropped offsetstream.Dropped
	gaps    uint64
	errs    uint64
	refuse  map[string]bool
	// capped is the date from which the stream gives up the offsets, zero when it does not.
	capped time.Time
	// uncapped is when the last cap ended, zero if none did.
	uncapped time.Time
	// cleared are the groups whose advances it was told to forget.
	cleared []string
}

func newFakeStream(state offsetstream.State) *fakeStream {
	return &fakeStream{state: state, started: start, refuse: map[string]bool{}, groups: map[string]offsetstream.GroupInfo{}, commits: map[string][]offsetstream.PartitionCommit{},
		seeds: map[string]offsetstream.Membership{}, seedAt: map[string]time.Time{}, seedN: map[string]int{}, observed: map[string]string{}}
}

func (f *fakeStream) Status() offsetstream.Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	return offsetstream.Status{State: f.state, StartedAt: f.started, Dropped: f.dropped, Gaps: f.gaps, Errors: f.errs,
		Capped: !f.capped.IsZero(), CappedAt: f.capped, UncappedAt: f.uncapped}
}
func (f *fakeStream) Group(name string) (offsetstream.GroupInfo, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	g, ok := f.groups[name]
	return g, ok
}
func (f *fakeStream) Commits(group string) ([]offsetstream.PartitionCommit, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.commits[group]
	return append([]offsetstream.PartitionCommit(nil), c...), ok
}
func (f *fakeStream) RebalancesSince(seq uint64) []offsetstream.Rebalance {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []offsetstream.Rebalance
	for _, r := range f.rebs {
		if r.Seq > seq {
			out = append(out, r)
		}
	}
	return out
}
func (f *fakeStream) Seed(group string, m offsetstream.Membership, at time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seedN[group]++
	if f.refuse[group] {
		return false
	}
	f.seeds[group], f.seedAt[group] = m, at
	gi := f.groups[group]
	gi.Name, gi.Membership, gi.Seeded = group, m, true
	f.groups[group] = gi
	return true
}
func (f *fakeStream) ObserveState(group, state string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.observed[group] = state
}
func (f *fakeStream) Close() {}

func (f *fakeStream) PerMinuteAll() map[string][]uint32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string][]uint32{}
	for n, g := range f.groups {
		if len(g.PerMinute) > 0 {
			out[n] = g.PerMinute
		}
	}
	return out
}

// rebalance adds a rebalance read by the stream.
func (f *fakeStream) rebalance(group string, at time.Time, generation int32, joined, left string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq++
	r := offsetstream.Rebalance{Seq: f.seq, Group: group, At: at, Generation: generation, PreviousGeneration: generation - 1, Members: 2, Protocol: "roundrobin",
		Duration: 3 * time.Second}
	if joined != "" {
		r.Joined = []offsetstream.Member{{ID: joined}}
	}
	if left != "" {
		r.Left = []offsetstream.Member{{ID: left}}
	}
	f.rebs = append(f.rebs, r)
}

// gap is a loss of data, as the stream has it: no group is the reference any more.
func (f *fakeStream) gap() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gaps++
	for name, gi := range f.groups {
		gi.FromStream, gi.Seeded = false, false
		f.groups[name] = gi
	}
}

func (f *fakeStream) setState(s offsetstream.State) {
	f.mu.Lock()
	f.state = s
	f.mu.Unlock()
}

// withStream gives the rig a collector that reads the stream.
func (r *rig) withStream(fs *fakeStream) {
	r.t.Helper()
	r.coll = New(r.cfg, r.sim, r.hist, Options{Clock: r.clk, OffsetStream: fs})
}

// capture reads the topology once and moves on by 30 s.
func (r *rig) capture() int64 {
	r.t.Helper()
	r.coll.CollectTopology(r.ctx)
	at := r.coll.Latest().Topology.At
	r.clk.Advance(30 * time.Second)
	return at
}

// journal lists the events of a type, oldest first.
func (r *rig) journal(types ...string) []store.Event {
	r.t.Helper()
	evs, _, err := r.hist.Events(r.ctx, start.UnixMilli()-1, r.clk.Now().UnixMilli()+1000, types, 1000, nil)
	if err != nil {
		r.t.Fatal(err)
	}
	for i, j := 0, len(evs)-1; i < j; i, j = i+1, j-1 {
		evs[i], evs[j] = evs[j], evs[i]
	}
	return evs
}

func about(evs []store.Event, subject string) []store.Event {
	var out []store.Event
	for _, e := range evs {
		if e.Subject == subject {
			out = append(out, e)
		}
	}
	return out
}

// While the stream is live, the rebalances of a group come from it, each at its date, and the
// captures do not deduce them: never both. Without the stream the captures do, as before.
func TestTheRebalancesOfAGroupComeFromTheStreamWhileItIsLive(t *testing.T) {
	// The control: the captures alone.
	r := newRig(t)
	r.capture()
	r.sim.SetGroupMembers("billing", 3)
	r.capture()
	if got := about(r.journal(store.EvGroupMembersChanged), "billing"); len(got) != 1 {
		t.Fatalf("without the stream the capture deduces the change: %+v", got)
	}

	r = newRig(t)
	fs := newFakeStream(offsetstream.Live)
	r.withStream(fs)
	r.capture() // the first one: the stream was not there before it
	t1 := r.clk.Now().Add(-30 * time.Second)
	r.sim.SetGroupMembers("billing", 3)
	fs.rebalance("billing", t1.Add(12*time.Second), 2, "m3", "m2")
	r.capture()

	if got := r.journal(store.EvGroupMembersChanged, store.EvGroupStateChanged); len(got) != 0 {
		t.Fatalf("the capture deduced what the stream tells: %+v", got)
	}
	got := about(r.journal(store.EvGroupRebalanced), "billing")
	if len(got) != 1 || got[0].TsHi != t1.Add(12*time.Second).UnixMilli() || got[0].TsLo != 0 {
		t.Fatalf("the rebalance of the stream: %+v", got)
	}

	// Taken once: the next capture does not write it again.
	r.capture()
	if got := about(r.journal(store.EvGroupRebalanced), "billing"); len(got) != 1 {
		t.Errorf("written again: %+v", got)
	}
}

// A stream that is not live tells nothing: the captures deduce, and what it reads once it is back
// about the time they deduced is not told twice.
func TestAStreamThatIsNotLiveLeavesTheDeductionToTheCaptures(t *testing.T) {
	r := newRig(t)
	fs := newFakeStream(offsetstream.Failing)
	r.withStream(fs)
	r.capture()
	r.sim.SetGroupMembers("billing", 3)
	r.capture()
	if got := about(r.journal(store.EvGroupMembersChanged), "billing"); len(got) != 1 {
		t.Fatalf("the capture deduces what a failing stream does not tell: %+v", got)
	}

	// The stream is back, and reads the rebalance the captures already told.
	fs.setState(offsetstream.Live)
	fs.rebalance("billing", r.clk.Now().Add(-50*time.Second), 2, "m3", "m2")
	r.sim.SetGroupMembers("billing", 4)
	r.capture() // live now, but it was not at the last capture: this one still deduces
	if got := about(r.journal(store.EvGroupMembersChanged), "billing"); len(got) != 2 {
		t.Fatalf("the capture that follows a failure deduces too: %+v", got)
	}
	if got := r.journal(store.EvGroupRebalanced); len(got) != 0 {
		t.Fatalf("told twice: %+v", got)
	}

	// From then on it tells.
	r.sim.SetGroupMembers("billing", 2)
	fs.rebalance("billing", r.clk.Now().Add(-10*time.Second), 3, "m5", "m4")
	r.capture()
	if got := about(r.journal(store.EvGroupMembersChanged), "billing"); len(got) != 2 {
		t.Errorf("deduced again: %+v", got)
	}
	if got := r.journal(store.EvGroupRebalanced); len(got) != 1 {
		t.Errorf("the rebalance of the stream: %+v", got)
	}
}

// The first capture of a run deduces, however live the stream is: it started a moment ago, and
// what the groups did while Koncierge was stopped is not in it.
func TestTheFirstCaptureOfARunDeduces(t *testing.T) {
	r := newRig(t)
	r.capture()
	r.sim.SetGroupMembers("billing", 3) // while it was stopped
	r.clk.Advance(5 * time.Minute)
	r.open()
	fs := newFakeStream(offsetstream.Live)
	r.withStream(fs)
	r.capture()
	if got := about(r.journal(store.EvGroupMembersChanged), "billing"); len(got) != 1 {
		t.Fatalf("the change of the downtime: %+v", got)
	}
}

// A rebalance dated after the capture that reads it waits for the next one, at its own date.
func TestARebalanceDatedAfterTheCaptureWaitsForTheNextOne(t *testing.T) {
	r := newRig(t)
	fs := newFakeStream(offsetstream.Live)
	r.withStream(fs)
	r.capture()
	r.capture()
	at := r.clk.Now().Add(3 * time.Second) // after the capture about to be made
	fs.rebalance("billing", at, 2, "m3", "m2")
	r.capture()
	if got := r.journal(store.EvGroupRebalanced); len(got) != 0 {
		t.Fatalf("written before its date: %+v", got)
	}
	r.capture()
	got := r.journal(store.EvGroupRebalanced)
	if len(got) != 1 || got[0].TsHi != at.UnixMilli() {
		t.Fatalf("at the next capture, at its date: %+v", got)
	}
}

// The groups of the consumer protocol of KIP-848 write other records than the stream reads, and a
// group whose metadata has a version it does not know is not followed: the captures deduce both.
func TestTheGroupsTheStreamDoesNotReadAreStillDeduced(t *testing.T) {
	r := newRig(t)
	fs := newFakeStream(offsetstream.Live)
	fs.groups["analytics"] = offsetstream.GroupInfo{Name: "analytics", MembersUntracked: true}
	r.coll = New(r.cfg, typed{r.sim, map[string]string{"payments-svc": "consumer"}}, r.hist, Options{Clock: r.clk, OffsetStream: fs})
	r.capture()
	r.capture()
	r.sim.SetGroupMembers("payments-svc", 3)
	r.sim.SetGroupMembers("billing", 3)
	fs.rebalance("billing", r.clk.Now().Add(-10*time.Second), 2, "m3", "m2") // the stream tells the classic group
	r.capture()
	if got := r.journal(store.EvGroupMembersChanged); len(about(got, "payments-svc")) != 1 || len(about(got, "billing")) != 0 {
		t.Fatalf("a group of the new protocol is deduced, a classic one is not: %+v", got)
	}
	// Untracked: the group is left to the captures. It is Empty in the simulator, so give it members.
	if err := r.sim.SetGroupBehaviour("analytics", sim.CaughtUp); err != nil {
		t.Fatal(err)
	}
	r.capture()
	if got := r.journal(store.EvGroupStateChanged); len(about(got, "analytics")) != 1 {
		t.Fatalf("an untracked group is deduced: %+v", got)
	}
}

// typed is a source whose groups have the type given.
type typed struct {
	source.Source
	types map[string]string
}

func (t typed) Topology(ctx context.Context) (*source.Topology, error) {
	topo, err := t.Source.Topology(ctx)
	if err != nil {
		return nil, err
	}
	for i := range topo.Groups {
		if ty, ok := t.types[topo.Groups[i].Name]; ok {
			topo.Groups[i].Type = ty
		}
	}
	return topo, nil
}

// The stream is given the groups as the captures saw them: their state at each capture, and their
// members once, for it to compare the generation it reads with. A group the stream already holds
// is not seeded again while it is live: the record that comes would be taken for one the seed shows.
func TestTheStreamIsGivenWhatTheCapturesSaw(t *testing.T) {
	r := newRig(t)
	fs := newFakeStream(offsetstream.Starting)
	r.withStream(fs)
	r.capture()
	topo := r.coll.Latest().Topology
	g := topo.Group("billing")
	if got := fs.seeds["billing"]; len(got.Members) != 2 || got.Generation != -1 || got.ProtocolType != "consumer" || got.Members[0].ID != g.Members[0].ID ||
		got.Members[0].InstanceID != g.Members[0].InstanceID {
		t.Errorf("the seed of billing: %+v", got)
	}
	if !fs.seedAt["billing"].Equal(time.UnixMilli(topo.At)) {
		t.Errorf("seeded at %v, the capture is at %d", fs.seedAt["billing"], topo.At)
	}
	if fs.observed["billing"] != "Stable" || fs.observed["analytics"] != "Empty" {
		t.Errorf("states: %v", fs.observed)
	}
	if _, ok := fs.seeds["analytics"]; !ok {
		t.Errorf("an empty group is seeded too: it has a membership, none")
	}
	// Live and holding the group: no new seed. Not live: the newest view is the better one.
	fs.setState(offsetstream.Live)
	r.capture()
	if fs.seedN["billing"] != 1 {
		t.Errorf("seeded %d times while the stream holds it", fs.seedN["billing"])
	}
	fs.setState(offsetstream.Failing)
	r.capture()
	if fs.seedN["billing"] != 2 {
		t.Errorf("seeded %d times, once more expected when the stream is not live", fs.seedN["billing"])
	}
}

// The commits of a group come from the stream when it is live and holds them, and the answer says
// from where, and why not otherwise.
func TestTheCommitsOfAGroupSayWhereTheyComeFrom(t *testing.T) {
	r := newRig(t)
	if got := r.coll.GroupCommits("billing", 10); got.Source != CommitsFromCaptures || got.Stream != StreamOff {
		t.Errorf("no stream: %+v", got)
	}
	fs := newFakeStream(offsetstream.Live)
	r.withStream(fs)
	now := r.clk.Now()
	fs.started = now.Add(-10 * time.Minute)
	per := make([]uint32, 15)
	for i := range per {
		per[i] = 4
	}
	per[0], per[14] = 99, 1 // before the stream began, and the minute under way: neither counts in the rate
	fs.groups["billing"] = offsetstream.GroupInfo{Name: "billing", CommitsTotal: 61, LastCommit: now.Add(-2 * time.Second), PerMinute: per, Partitions: 3}
	fs.commits["billing"] = []offsetstream.PartitionCommit{
		{Topic: "orders", Partition: 2, Offset: 30, At: now.Add(-1 * time.Second)},
		{Topic: "orders", Partition: 0, Offset: 10, At: now.Add(-40 * time.Second)},
		{Topic: "orders", Partition: 1, Offset: 20, At: now.Add(-5 * time.Second)},
	}
	got := r.coll.GroupCommits("billing", 2)
	if got.Source != CommitsFromStream || got.Stream != "live" || got.CommitsTotal != 61 || got.LastCommit != now.Add(-2*time.Second).UnixMilli() ||
		got.PartitionsTotal != 3 || len(got.Partitions) != 2 || got.Partitions[0].Partition != 0 || got.Partitions[1].Partition != 1 ||
		got.Since != fs.started.UnixMilli() || got.WindowMinutes != 15 {
		t.Fatalf("live: %+v", got)
	}
	if got.Rate == nil || *got.Rate != 4 {
		t.Errorf("the rate counts the whole minutes since the stream began: %v", got.Rate)
	}

	// A group the stream has not seen commit since it began committed nothing: that is told.
	got = r.coll.GroupCommits("analytics", 10)
	if got.Source != CommitsFromStream || got.CommitsTotal != 0 || got.LastCommit != 0 || len(got.PerMinute) != 15 || got.Rate == nil || *got.Rate != 0 {
		t.Errorf("a silent group: %+v", got)
	}

	// An unknown version of the value: back to the captures.
	fs.groups["payments-svc"] = offsetstream.GroupInfo{Name: "payments-svc", CommitsUntracked: true}
	if got = r.coll.GroupCommits("payments-svc", 10); got.Source != CommitsFromCaptures || !got.Untracked || got.Stream != "live" {
		t.Errorf("untracked: %+v", got)
	}

	// Denied: the captures, and why.
	fs.setState(offsetstream.Denied)
	if got = r.coll.GroupCommits("billing", 10); got.Source != CommitsFromCaptures || got.Stream != "denied" || got.LastCommit != 0 || len(got.Partitions) != 0 {
		t.Errorf("denied: %+v", got)
	}
	if h := r.coll.Health(); h.OffsetStream == nil || h.OffsetStream.State != "denied" {
		t.Errorf("health: %+v", h.OffsetStream)
	}
}

// A stream above the ceiling of the commits holds no offsets: the commits of a group are those of the
// captures, whatever the stream holds of it, and the health says since when. Under the ceiling again, the
// stream is served again.
func TestACappedStreamLeavesTheCommitsToTheCaptures(t *testing.T) {
	r := newRig(t)
	fs := newFakeStream(offsetstream.Live)
	r.withStream(fs)
	now := r.clk.Now()
	fs.groups["billing"] = offsetstream.GroupInfo{Name: "billing", CommitsTotal: 61, LastCommit: now, PerMinute: make([]uint32, 15)}
	fs.commits["billing"] = []offsetstream.PartitionCommit{{Topic: "orders", Partition: 0, Offset: 10, At: now}}
	if h := r.coll.Health(); h.OffsetStream == nil || h.OffsetStream.Capped || h.OffsetStream.CappedAt != 0 {
		t.Errorf("health before: %+v", h.OffsetStream)
	}
	if b, _ := json.Marshal(r.coll.Health().OffsetStream); strings.Contains(string(b), "capped") {
		t.Errorf("capped is shown when the stream is not: %s", b)
	}

	fs.mu.Lock()
	fs.capped = now.Add(-time.Minute)
	fs.mu.Unlock()
	got := r.coll.GroupCommits("billing", 10)
	if got.Source != CommitsFromCaptures || got.Stream != "live" || !got.Capped || len(got.Partitions) != 0 || got.CommitsTotal != 0 || got.Untracked {
		t.Errorf("capped: %+v", got)
	}
	h := r.coll.Health().OffsetStream
	if h == nil || !h.Capped || h.CappedAt != fs.capped.UnixMilli() || h.State != "live" {
		t.Errorf("health capped: %+v", h)
	}

	fs.mu.Lock()
	fs.capped = time.Time{}
	fs.mu.Unlock()
	got = r.coll.GroupCommits("billing", 10)
	if got.Source != CommitsFromStream || got.Capped || got.PartitionsTotal != 1 {
		t.Errorf("under the ceiling again: %+v", got)
	}
}

// After a cap the stream holds the partitions committed since it resumed: the commits it serves are
// right since then, not since the start of the stream, and `since` says so.
func TestTheCommitsOfAStreamThatResumedAfterACapAreSinceTheResume(t *testing.T) {
	r := newRig(t)
	fs := newFakeStream(offsetstream.Live)
	r.withStream(fs)
	now := r.clk.Now()
	fs.groups["billing"] = offsetstream.GroupInfo{Name: "billing", CommitsTotal: 61, LastCommit: now, PerMinute: make([]uint32, 15)}
	fs.commits["billing"] = []offsetstream.PartitionCommit{{Topic: "orders", Partition: 0, Offset: 10, At: now}}
	if got := r.coll.GroupCommits("billing", 10); got.Source != CommitsFromStream || got.Since != fs.started.UnixMilli() {
		t.Errorf("never capped: %+v", got)
	}
	fs.mu.Lock()
	fs.uncapped = fs.started.Add(10 * time.Minute)
	fs.mu.Unlock()
	if got := r.coll.GroupCommits("billing", 10); got.Source != CommitsFromStream || got.Since != fs.uncapped.UnixMilli() {
		t.Errorf("resumed after a cap: since %d, want %d", got.Since, fs.uncapped.UnixMilli())
	}
	// The group the stream holds nothing of is read from the same date.
	if got := r.coll.GroupCommits("idle", 10); got.Source != CommitsFromStream || got.Since != fs.uncapped.UnixMilli() {
		t.Errorf("a group not held: %+v", got)
	}
}

// Without a stream the state of the collection says nothing of one.
func TestNoStreamNoStateOfIt(t *testing.T) {
	r := newRig(t)
	if h := r.coll.Health(); h.OffsetStream != nil {
		t.Errorf("health: %+v", h.OffsetStream)
	}
}

// A cluster that reads Kafka opens its stream with its own connection settings before the first
// capture, and closes it with the collection.
func TestTheCollectionOpensAndClosesItsStream(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(50, offsetstream.Topic))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	r := newRig(t)
	r.cfg.Sim, r.cfg.Bootstrap, r.cfg.ClientID = "", fc.ListenAddrs(), "koncierge"
	r.coll = New(r.cfg, r.sim, r.hist, Options{Clock: r.clk})
	ctx, cancel := context.WithCancel(r.ctx)
	done := make(chan struct{})
	go func() { defer close(done); r.coll.Run(ctx) }()
	deadline := time.Now().Add(20 * time.Second)
	for {
		if s := r.coll.OffsetStream(); s != nil && s.Status().State == offsetstream.Live {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the stream is not live: %+v", r.coll.StreamHealth())
		}
		time.Sleep(50 * time.Millisecond)
	}
	if h := r.coll.Health(); h.OffsetStream == nil || h.OffsetStream.State != "live" {
		t.Errorf("health: %+v", h.OffsetStream)
	}
	cancel()
	<-done
	if r.coll.OffsetStream() != nil {
		t.Error("the stream stays open after the collection")
	}
}

// Turned off by the configuration, a real cluster opens no stream.
func TestTheStreamCanBeTurnedOff(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(50, offsetstream.Topic))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	r := newRig(t)
	off := false
	r.cfg.Sim, r.cfg.Bootstrap, r.cfg.ClientID, r.cfg.Collect = "", fc.ListenAddrs(), "koncierge", config.Collect{TopologyInterval: 30 * time.Second, OffsetsInterval: 15 * time.Second, ConsumerOffsets: &off}
	r.coll = New(r.cfg, r.sim, r.hist, Options{Clock: r.clk})
	ctx, cancel := context.WithCancel(r.ctx)
	done := make(chan struct{})
	go func() { defer close(done); r.coll.Run(ctx) }()
	time.Sleep(300 * time.Millisecond)
	if r.coll.OffsetStream() != nil {
		t.Error("a stream is open")
	}
	cancel()
	<-done
}

// The session timeouts that the stream holds go with the members of a group, by member id; nothing when the
// stream is not live, does not hold the group from its own records, or the group declares none.
func TestSessionTimeoutsComeFromTheStreamMetadata(t *testing.T) {
	r := newRig(t)
	if r.coll.SessionTimeouts("g") != nil {
		t.Fatal("no stream, no timeout")
	}
	fs := newFakeStream(offsetstream.Live)
	r.withStream(fs)
	fs.mu.Lock()
	fs.groups["g"] = offsetstream.GroupInfo{Name: "g", FromStream: true, Membership: offsetstream.Membership{Members: []offsetstream.Member{
		{ID: "m1", SessionTimeoutMs: 45000}, {ID: "m2", InstanceID: "pod-2", SessionTimeoutMs: 10000}, {ID: "m3"}}}}
	fs.groups["seeded"] = offsetstream.GroupInfo{Name: "seeded", Seeded: true, Membership: offsetstream.Membership{Members: []offsetstream.Member{{ID: "x", SessionTimeoutMs: 1}}}}
	fs.mu.Unlock()
	got := r.coll.SessionTimeouts("g")
	if len(got) != 2 || got["m1"] != 45000 || got["m2"] != 10000 {
		t.Errorf("timeouts: %v", got)
	}
	if r.coll.SessionTimeouts("seeded") != nil || r.coll.SessionTimeouts("absent") != nil {
		t.Error("a seeded or unknown group has no declared timeout")
	}
}

// The date of the last commit is the stream's when it holds one: a capture that saw the offsets move later does not
// push it forward. Without the stream, the date of the capture stands.
func TestTheLastCommitOfTheStreamIsNotPushedByACapture(t *testing.T) {
	r := newRig(t)
	captured := r.clk.Now().Add(-time.Second).UnixMilli()
	r.coll.bufMu.Lock()
	r.coll.noteAct(ActivityGroup, "billing", ActivityCommit, captured)
	r.coll.bufMu.Unlock()
	if got := r.coll.GroupCommits("billing", 10); got.Source != CommitsFromCaptures || got.LastCommit != captured {
		t.Errorf("no stream: %+v, want the date of the capture %d", got, captured)
	}
	fs := newFakeStream(offsetstream.Live)
	r.withStream(fs) // a new collector: the capture is dated again
	r.coll.bufMu.Lock()
	r.coll.noteAct(ActivityGroup, "billing", ActivityCommit, captured)
	r.coll.bufMu.Unlock()
	committed := r.clk.Now().Add(-3 * time.Second)
	fs.started = r.clk.Now().Add(-10 * time.Minute)
	fs.groups["billing"] = offsetstream.GroupInfo{Name: "billing", CommitsTotal: 5, LastCommit: committed, PerMinute: make([]uint32, 15), Partitions: 1}
	if got := r.coll.GroupCommits("billing", 10); got.Source != CommitsFromStream || got.LastCommit != committed.UnixMilli() {
		t.Errorf("stream: %+v, want %d and not the capture's %d", got, committed.UnixMilli(), captured)
	}
}
