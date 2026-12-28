package clusters

import (
	"errors"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/selfwatch"
)

func selfSource(in selfwatch.ClusterInput, s selfwatch.Source) selfwatch.SourceInput {
	for _, x := range in.Sources {
		if x.Source == s {
			return x
		}
	}
	return selfwatch.SourceInput{}
}

// The accessor gives what the collection says, as plain values: a healthy simulated cluster is in time, a silent broker
// is named, and nothing is asked of the cluster.
func TestSelfStateReadsTheCollection(t *testing.T) {
	r := newMuteRig(t)
	r.topology()
	r.offsets()
	in := r.c.SelfInput()
	if in.ID != "demo" || !in.Sim || in.Lost || !in.Started || len(in.Sources) != len(selfwatch.Sources) {
		t.Fatalf("cluster: %+v", in)
	}
	md, off := selfSource(in, selfwatch.SrcMetadata), selfSource(in, selfwatch.SrcOffsets)
	if !md.Configured || !md.Tried || md.OKAtMs == 0 || md.EveryMs != 30_000 || len(md.Muted) != 0 {
		t.Errorf("metadata: %+v", md)
	}
	if !off.Configured || off.OKAtMs == 0 || off.EveryMs != 15_000 {
		t.Errorf("offsets: %+v", off)
	}
	for _, s := range []selfwatch.Source{selfwatch.SrcMetaLog, selfwatch.SrcAgents, selfwatch.SrcConnect, selfwatch.SrcRegistry} {
		if selfSource(in, s).Configured {
			t.Errorf("%s configured on a cluster without it", s)
		}
	}

	r.topology([]int32{2})
	md = selfSource(r.c.SelfInput(), selfwatch.SrcMetadata)
	if len(md.Muted) != 1 || md.Muted[0] != 2 {
		t.Errorf("the silent broker is not named: %+v", md)
	}
	// Judged: partial, with the cause "broker mute".
	h := selfwatch.Evaluate(r.clk.Now().UnixMilli(), r.c.SelfInput())
	if c := h.Cells[0]; c.State != selfwatch.StatePartial || c.Cause != selfwatch.CauseBrokerMute {
		t.Errorf("judged: %+v", c)
	}
}

// A refusal that the topology reports in its errors is a right that is missing; a failed cycle keeps the date of the
// last one that came.
func TestSelfStateFailureAndRefusal(t *testing.T) {
	r := newRig(t)
	r.c.coll.CollectTopology(r.ctx)
	okAt := r.c.coll.Latest().Topology.At
	r.c.health = func() collector.Health {
		return collector.Health{LastTopologyAt: okAt + 60_000, LastTopologyOK: false, TopologyError: "dial tcp: refused", TopologyFailures: 2,
			LastOffsetsAt: okAt, LastOffsetsOK: true, OffsetsErrors: []string{"commits: GROUP_AUTHORIZATION_FAILED: Not authorized to access group."}}
	}
	in := r.c.SelfInput()
	md, off := selfSource(in, selfwatch.SrcMetadata), selfSource(in, selfwatch.SrcOffsets)
	if md.Err == "" || md.OKAtMs != okAt || md.Failures != 2 {
		t.Errorf("metadata: %+v", md)
	}
	if len(off.Refused) != 1 || off.Refused[0].String() != "Describe on Group" || off.Partial != 0 {
		t.Errorf("offsets: %+v", off)
	}
	r.c.health = func() collector.Health {
		return collector.Health{ClusterChanged: &collector.ClusterChange{Expected: "a", Received: "b"}}
	}
	if !r.c.SelfInput().Lost {
		t.Error("a cluster that changed is lost")
	}
}

// A cluster that did not start is lost, and says so without a collector.
func TestSelfStateNotStarted(t *testing.T) {
	r := newRig(t)
	c := &Cluster{Cfg: r.c.Cfg, err: errors.New("boom")}
	in := c.SelfInput()
	if !in.Lost || in.Started {
		t.Errorf("%+v", in)
	}
	if h := selfwatch.Evaluate(1_000_000, in); h.Level != selfwatch.LevelBad || h.Cells[0].State != selfwatch.StateLost {
		t.Errorf("%+v", h)
	}
}

// A cluster that replays its past runs its clock sim_speed times faster: the age of a reading is the time that really passed since it, not
// the one of the replay (ten seconds on the real clock are ten minutes on the scaled one at 60 times).
func TestSelfStateAgeOfAReplayIsInRealTime(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    sim_replay: 2h\n    sim_speed: 60\n")
	r.c.coll.CollectTopology(r.ctx)
	r.clk.Advance(10 * time.Second)
	in := r.c.SelfInput()
	md := selfSource(in, selfwatch.SrcMetadata)
	if md.OKAtMs == 0 {
		t.Fatalf("no reading: %+v", md)
	}
	h := selfwatch.Evaluate(r.clk.Now().UnixMilli(), in)
	if c := h.Cells[0]; c.AgeMs != 10_000 || c.State != selfwatch.StateOK {
		t.Errorf("age %d ms (state %s), want 10000 ms of real time", c.AgeMs, c.State)
	}
}

// A gap of the log of the metadata colours its cell while it is recent (the last hour), not for ever.
func TestSelfStateAGapOfTheMetadataLogFadesAfterAnHour(t *testing.T) {
	r := newRig(t)
	r.c.coll.CollectTopology(r.ctx)
	now := r.clk.Now()
	gapAt := now.Add(-10 * time.Minute).UnixMilli()
	r.c.health = func() collector.Health {
		h := r.c.coll.Health()
		h.MetaLog = &collector.MetaLogHealth{State: "live", CaughtUpAt: now.UnixMilli(), Gaps: 1, LastGapAt: gapAt}
		return h
	}
	if ml := selfSource(r.c.SelfInput(), selfwatch.SrcMetaLog); ml.Partial != 1 {
		t.Errorf("a gap of ten minutes ago does not colour the cell: %+v", ml)
	}
	r.clk.Advance(2 * time.Hour)
	if ml := selfSource(r.c.SelfInput(), selfwatch.SrcMetaLog); ml.Partial != 0 {
		t.Errorf("a gap of two hours ago still colours the cell: %+v", ml)
	}
}

// The agents of a cluster are listed one by one (a square per broker), with the name of the broker.
func TestSelfStateListsTheAgentsOneByOne(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(2)
	a := selfSource(r.c.SelfInput(), selfwatch.SrcAgents)
	if !a.Configured || a.Total == 0 || len(a.Agents) != a.Total {
		t.Fatalf("%d agents listed of %d: %+v", len(a.Agents), a.Total, a)
	}
	for _, d := range a.Agents {
		if d.Name == "" || d.State == "" {
			t.Errorf("an agent without a name or a state: %+v", d)
		}
	}
}

// The first capture dates the history of a cluster: none yet on a new one, the oldest one kept on an old one, whatever
// the Monday of its week file.
func TestSelfStorageDatesTheHistoryByItsFirstCapture(t *testing.T) {
	r := newRig(t)
	of := func() selfwatch.ClusterStorage {
		t.Helper()
		st := r.reg.SelfStorage()
		if len(st) != 1 {
			t.Fatalf("%+v", st)
		}
		return st[0]
	}
	if st := of(); st.FirstMs != 0 || st.KeepMs != (15*24*time.Hour).Milliseconds() {
		t.Errorf("a new cluster: %d %d", st.FirstMs, st.KeepMs)
	}
	r.c.coll.CollectTopology(r.ctx)
	first := r.c.coll.Latest().Topology.At
	if st := of(); st.FirstMs != first {
		t.Errorf("first capture: %d, want %d", st.FirstMs, first)
	}
	r.clk.Advance(10 * 24 * time.Hour)
	r.c.coll.CollectTopology(r.ctx)
	if st := of(); st.FirstMs != first {
		t.Errorf("an old cluster: %d, want %d", st.FirstMs, first)
	}
}
