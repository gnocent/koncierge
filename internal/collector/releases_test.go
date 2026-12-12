package collector

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"testing"
	"time"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// releasesRig is a collector that keeps the versions of its brokers; the topology is read twice.
func releasesRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	st, err := store.Open(r.ctx, t.TempDir(), r.clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	r.coll.relStore = st
	r.run(2)
	return r
}

func (r *rig) releaseEvents() []store.Event {
	r.t.Helper()
	evs, _, err := r.hist.Events(r.ctx, 0, r.clk.Now().UnixMilli()+1000, []string{store.EvBrokerReleaseChanged}, 100, nil)
	if err != nil {
		r.t.Fatal(err)
	}
	return evs
}

// The first reading writes one row per broker, dated at the reading, and no event.
func TestReleasesFirstReadingWritesRowsAndNoEvent(t *testing.T) {
	r := releasesRig(t)
	r.coll.CollectReleases(r.ctx)
	last, err := r.coll.relStore.LastReleases(r.ctx, r.cfg.ID)
	if err != nil || len(last) == 0 {
		t.Fatalf("rows %v, err %v", last, err)
	}
	for id, row := range last {
		if row.Line != "4.0" || row.From != r.clk.Now().UnixMilli() || row.Source != store.ReleaseFromFeatures {
			t.Errorf("broker %d: %+v", id, row)
		}
	}
	if n := len(r.releaseEvents()); n != 0 {
		t.Errorf("%d events for a first reading", n)
	}
}

// The versions are read at the first cycle, then every hour; every minute while the cluster is mixed; at once when a broker came back.
func TestReleasesCadenceWithTheInjectedClock(t *testing.T) {
	r := releasesRig(t)
	if !r.coll.releasesDue(r.clk.Now()) {
		t.Fatal("never read, not due")
	}
	r.coll.CollectReleases(r.ctx)
	r.clk.Advance(ReleasesEvery - time.Second)
	if r.coll.releasesDue(r.clk.Now()) {
		t.Error("due before the hour")
	}
	r.clk.Advance(time.Second)
	if !r.coll.releasesDue(r.clk.Now()) {
		t.Error("not due at the hour")
	}
	// mixed: a minute is enough
	id := r.coll.Latest().Topology.Brokers[0].ID
	if err := r.sim.SetBrokerRelease(id, "3.9"); err != nil {
		t.Fatal(err)
	}
	r.coll.CollectReleases(r.ctx)
	if !r.coll.rel.mixed {
		t.Fatal("two lines known, not mixed")
	}
	r.clk.Advance(ReleasesFast - time.Second)
	if r.coll.releasesDue(r.clk.Now()) {
		t.Error("mixed, due before a minute")
	}
	r.clk.Advance(time.Second)
	if !r.coll.releasesDue(r.clk.Now()) {
		t.Error("mixed, not due at a minute")
	}
	// a return is read at once
	r.coll.CollectReleases(r.ctx)
	r.coll.noteReturns([]store.Event{{Type: store.EvBrokerJoined, Subject: strconv.Itoa(int(id)), TsHi: r.clk.Now().UnixMilli()}})
	if !r.coll.releasesDue(r.clk.Now()) {
		t.Error("a broker came back, not due")
	}
}

// A broker that came back with another line is dated at its return, not at the reading, and the change is told once.
func TestReleasesAReturnDatesTheNewLineAtTheReturn(t *testing.T) {
	r := releasesRig(t)
	r.coll.CollectReleases(r.ctx)
	id := r.coll.Latest().Topology.Brokers[0].ID
	before := r.clk.Now().UnixMilli()
	r.clk.Advance(90 * time.Second)
	returned := r.clk.Now().UnixMilli() - 30_000
	if err := r.sim.SetBrokerRelease(id, "4.1"); err != nil {
		t.Fatal(err)
	}
	details, _ := json.Marshal(map[string]any{"at": returned})
	r.coll.noteReturns([]store.Event{{Type: store.EvBrokerRestarted, Subject: strconv.Itoa(int(id)), TsHi: returned + 5000, Details: details}})
	r.coll.CollectReleases(r.ctx)
	rows, err := r.coll.relStore.(*store.Store).Releases(r.ctx, r.cfg.ID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var got []store.BrokerRelease
	for _, row := range rows {
		if row.Broker == id {
			got = append(got, row)
		}
	}
	if len(got) != 2 || got[0].From != before || got[1].From != returned || got[1].Line != "4.1" {
		t.Fatalf("rows of broker %d: %+v (return %d)", id, got, returned)
	}
	r.coll.CollectReleases(r.ctx) // nothing changes: nothing new
	evs := r.releaseEvents()
	if len(evs) != 1 || evs[0].Subject != strconv.Itoa(int(id)) {
		t.Fatalf("events: %+v", evs)
	}
	var d map[string]any
	_ = json.Unmarshal(evs[0].Details, &d)
	if d["line_before"] != "4.0" || d["line"] != "4.1" {
		t.Errorf("details %v", d)
	}
}

// mute is a source whose broker id does not answer ApiVersions.
type mute struct {
	source.Source
	id int32
}

func (m *mute) Releases(ctx context.Context, ids []int32) []source.Release {
	out := m.Source.(source.ReleaseReader).Releases(ctx, ids)
	for i := range out {
		if out[i].Broker == m.id {
			out[i] = source.Release{Broker: m.id, Err: errors.New("silent")}
		}
	}
	return out
}

// A broker that does not answer keeps its last version, and its return stays to read with its date.
func TestReleasesASilentBrokerKeepsItsVersion(t *testing.T) {
	r := releasesRig(t)
	r.coll.CollectReleases(r.ctx)
	id := r.coll.Latest().Topology.Brokers[0].ID
	r.coll.SetSource(&mute{Source: r.sim, id: id})
	at := r.clk.Now().UnixMilli() - 1000
	r.coll.noteReturns([]store.Event{{Type: store.EvBrokerJoined, Subject: strconv.Itoa(int(id)), TsHi: at}})
	r.coll.CollectReleases(r.ctx)
	last, _ := r.coll.relStore.LastReleases(r.ctx, r.cfg.ID)
	if last[id].Line != "4.0" {
		t.Errorf("version lost: %+v", last[id])
	}
	if d := r.coll.rel.back[id]; d != at {
		t.Errorf("return to read again: %d, want %d", d, at)
	}
}

// The patch of the agent completes the line without an event; an agent that contradicts the protocol loses; a patch that changes
// between two known ones is told.
func TestReleasesTheAgentCompletesTheProtocolAndLosesAgainstIt(t *testing.T) {
	r := releasesRig(t)
	r.coll.CollectReleases(r.ctx)
	id := r.coll.Latest().Topology.Brokers[0].ID
	say := func(v string) {
		r.coll.agents.mu.Lock()
		r.coll.agents.brokers[id] = &brokerRec{BrokerAgent: BrokerAgent{Version: v}}
		r.coll.agents.mu.Unlock()
	}
	row := func() store.BrokerRelease {
		last, _ := r.coll.relStore.LastReleases(r.ctx, r.cfg.ID)
		return last[id]
	}
	say("4.0.1")
	r.coll.CollectReleases(r.ctx)
	if g := row(); g.Patch != "4.0.1" || g.Source != store.ReleaseFromAgent {
		t.Fatalf("patch gained: %+v", g)
	}
	say("3.9.2") // contradicts 4.0: the protocol wins, the patch is lost without event
	r.coll.CollectReleases(r.ctx)
	if g := row(); g.Patch != "" || g.Line != "4.0" || g.Source != store.ReleaseFromFeatures {
		t.Fatalf("agent contradicting: %+v", g)
	}
	say("4.0.1")
	r.coll.CollectReleases(r.ctx)
	say("4.0.2")
	r.coll.CollectReleases(r.ctx)
	if g := row(); g.Patch != "4.0.2" {
		t.Fatalf("patch moved: %+v", g)
	}
	if n := len(r.releaseEvents()); n != 1 {
		t.Errorf("%d events, want 1 (4.0.1 to 4.0.2 only)", n)
	}
}
