package collector

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/offsetstream"
	"koncierge/internal/security"
	"koncierge/internal/series"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// marker is what every name of the second cluster carries (topics, groups, ACLs, configurations, features, even
// its id): whatever holds it after the return holds something that the second cluster said.
const marker = "other-"

// twin is the address of two clusters with nothing in common, one at a time: the test moves the address from one to
// the other, between two cycles or inside the reading of one. It keeps the features as a source that reads Kafka does
// (from the moment they are read, carried by the topologies after), and forgets them when asked.
type twin struct {
	source.Source // the first cluster, for what no cycle reads
	a, b          *sim.Cluster
	ids           [2]string
	acls          [2][]security.ACL
	feats         [2]*kafkaclient.Features

	mu      sync.Mutex
	onB     bool
	kept    *kafkaclient.Features
	before  func(kind string) // runs at the start of the reading of a kind: the address may move there
	forgets int
	idReads int
	idErr   error          // what the request for the id answers, when set
	reads   map[string]int // the readings of each kind that reached a cluster
}

func (w *twin) move(toB bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.onB = toB
}

// at runs the hook of the reading, then gives the cluster that answers now.
func (w *twin) at(kind string) (*sim.Cluster, int) {
	w.mu.Lock()
	hook := w.before
	w.mu.Unlock()
	if hook != nil {
		hook(kind)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.reads[kind]++
	if w.onB {
		return w.b, 1
	}
	return w.a, 0
}

func (w *twin) Topology(ctx context.Context) (*source.Topology, error) {
	s, i := w.at("topology")
	t, err := s.Topology(ctx)
	if err != nil {
		return nil, err
	}
	t.ClusterID = w.ids[i]
	w.mu.Lock()
	t.Features = w.kept
	w.mu.Unlock()
	return t, nil
}

func (w *twin) ClusterID(context.Context) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.idReads++
	if w.idErr != nil {
		return "", w.idErr
	}
	if w.onB {
		return w.ids[1], nil
	}
	return w.ids[0], nil
}

// Offsets reads what the cluster at the address has: the topics and groups asked are those of the first.
func (w *twin) Offsets(ctx context.Context, topics []string, groups []string) (*source.OffsetsSample, error) {
	s, i := w.at("offsets")
	if i == 1 {
		topics, groups = nil, nil
	}
	return s.Offsets(ctx, topics, groups)
}

func (w *twin) ACLs(context.Context) ([]security.ACL, error) {
	_, i := w.at("acls")
	return slices.Clone(w.acls[i]), nil
}

func (w *twin) Features(context.Context) (*kafkaclient.Features, error) {
	_, i := w.at("features")
	w.mu.Lock()
	defer w.mu.Unlock()
	w.kept = w.feats[i]
	return w.kept, nil
}

func (w *twin) Forget() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.forgets++
	w.kept = nil
}

// movingStream is the stream of the first cluster that moves the address at its first reading of a cycle, and then tells
// what the second cluster's commits make of the groups it follows.
type movingStream struct {
	*fakeStream
	hook func()
}

func (s *movingStream) Status() offsetstream.Status {
	if h := s.hook; h != nil {
		s.hook = nil
		h()
	}
	return s.fakeStream.Status()
}

// historyHolds lists where the files of a history hold a text: the tables of every sqlite file, every text or blob
// column of every row (the blocks of the series are not compressed, their keys are plain), and the raw bytes of the
// files with their journal, for what a row no longer lists but a page still holds.
func historyHolds(t *testing.T, dir, text string) []string {
	t.Helper()
	var found []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(path, "-shm") {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.Contains(raw, []byte(text)) {
			found = append(found, filepath.Base(path)+" (bytes)")
		}
		if filepath.Ext(path) != ".db" {
			return nil
		}
		db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
		if err != nil {
			return err
		}
		defer db.Close()
		tables, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
		if err != nil {
			return err
		}
		var names []string
		for tables.Next() {
			var n string
			if err := tables.Scan(&n); err != nil {
				tables.Close()
				return err
			}
			names = append(names, n)
		}
		tables.Close()
		for _, table := range names {
			rows, err := db.Query(`SELECT * FROM "` + table + `"`)
			if err != nil {
				return err
			}
			cols, _ := rows.Columns()
			for rows.Next() {
				vals := make([]any, len(cols))
				ptrs := make([]any, len(cols))
				for i := range vals {
					ptrs[i] = &vals[i]
				}
				if err := rows.Scan(ptrs...); err != nil {
					rows.Close()
					return err
				}
				for i, v := range vals {
					switch x := v.(type) {
					case string:
						if strings.Contains(x, text) {
							found = append(found, fmt.Sprintf("%s: %s.%s", filepath.Base(path), table, cols[i]))
						}
					case []byte:
						if bytes.Contains(x, []byte(text)) {
							found = append(found, fmt.Sprintf("%s: %s.%s (blob)", filepath.Base(path), table, cols[i]))
						}
					}
				}
			}
			rows.Close()
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// memoryHolds lists what the collector serves or remembers that holds a text: the readings served, the buffers of the
// series, the marks of the ends, the tracks, the reference of the ACLs and the boundary of the commits, and what the
// source kept.
func memoryHolds(c *Cluster, w *twin, text string) []string {
	var found []string
	has := func(where, s string) {
		if strings.Contains(s, text) {
			found = append(found, where)
		}
	}
	snap := c.Latest()
	served := map[string]any{"topology": snap.Topology, "offsets": snap.Offsets, "previous": snap.Previous}
	if c.ClusterChange() == nil { // while the state lasts, the health says which id answers: that is its job
		served["health"] = c.Health()
	}
	for what, v := range served {
		b, _ := json.Marshal(v)
		has("served "+what, string(b))
	}
	c.bufMu.RLock()
	bufs := map[string]*series.Buffer{"fineEnd": c.fineEnd, "fineCommit": c.fineCommit, "coarseEnd": c.coarseEnd, "coarseStart": c.coarseStart,
		"coarseCommit": c.coarseCommit, "gc30": c.gc30, "gc300": c.gc300}
	for _, a := range c.aggKinds() {
		bufs["agg "+a.kind] = a.buf
	}
	for name, b := range bufs {
		has("buffer "+name, strings.Join(b.Keys(), "\n"))
	}
	for k := range c.ends {
		has("ends", k)
	}
	for k := range c.lags {
		has("lags", k)
	}
	for k := range c.topics {
		has("topics", k)
	}
	for k := range c.commitMeans {
		has("commitMeans", k)
	}
	c.bufMu.RUnlock()
	c.commitsMu.Lock()
	for k := range c.commitTrack.total {
		has("commitTrack", k)
	}
	c.commitsMu.Unlock()
	c.acl.mu.Lock()
	for a := range c.acl.held {
		has("acl reference", fmt.Sprintf("%+v", a))
	}
	c.acl.mu.Unlock()
	c.rebal.mu.Lock()
	for k := range c.rebal.groups {
		has("rebal", k)
	}
	c.rebal.mu.Unlock()
	if c.metaTrail.prev != nil {
		b, _ := json.Marshal(c.metaTrail.prev)
		has("metaTrail", string(b))
	}
	w.mu.Lock()
	b, _ := json.Marshal(w.kept)
	has("the features the source kept", string(b))
	w.mu.Unlock()
	return found
}

// newTwin is the address of the first cluster of the rig and of a second with nothing in common.
func newTwin(r *rig) *twin {
	second := sim.NewSpec(sim.Spec{
		Seed: 99, MachinesPerRack: 1, BrokersPerMachine: 1,
		Topics: []sim.TopicSpec{
			{Name: "other-orders", Partitions: 3, RF: 3, RateMsgsPerSec: 40, Config: map[string]string{"compression.type": "other-zstd"}},
			{Name: "other-events", Partitions: 2, RF: 3, RateMsgsPerSec: 10, Config: map[string]string{"cleanup.policy": "other-compact"}},
		},
		Groups: []sim.GroupSpec{{Name: "other-billing", Topics: []string{"other-orders"}}, {Name: "other-audit", Topics: []string{"other-events"}}},
	}, r.clk)
	tw := &twin{Source: r.sim, a: r.sim, b: second, ids: [2]string{"first", "other-second"}, reads: map[string]int{}}
	tw.acls = [2][]security.ACL{
		{aclOf(security.Topic, "orders", "User:billing", security.Read, security.Allow)},
		{aclOf(security.Topic, "other-orders", "User:other-app", security.Read, security.Allow), aclOf(security.Group, "other-billing", "User:other-app", security.Read, security.Allow)},
	}
	tw.feats = [2]*kafkaclient.Features{
		{Levels: map[string]int16{"metadata.version": 20}, MetadataVersion: "4.0-IV3"},
		{Levels: map[string]int16{"other-feature.version": 1}, MetadataVersion: "other-4.4-IV2"},
	}
	return tw
}

// A cluster is replaced at the address by another with nothing in common, and comes back (B8): the address moves between two
// cycles, and inside the reading of each kind of cycle (topology, offsets, ACLs, features, commits of the stream). Nothing
// of the second cluster is left when the first answers again: not in a file of the history, not in what is served, not in
// the buffers and the tracks, not in what the source kept; no event is born of the round trip but the gap of the
// collection; and no file of the history is touched while the state lasts.
func TestARoundTripBetweenTwoClustersOfDisjointContent(t *testing.T) {
	r := newRig(t)
	tw := newTwin(r)
	fs := newFakeStream(offsetstream.Live)
	ms := &movingStream{fakeStream: fs}
	r.coll = New(r.cfg, tw, r.hist, Options{Clock: r.clk, OffsetStream: ms})
	ctx := r.ctx

	// What a round does: 30 s later, the stream has read ten commits more of the group, and every cycle runs.
	var group string
	var commits uint64
	cycles := func() {
		r.coll.CollectFeatures(ctx)
		r.coll.CollectTopology(ctx)
		r.coll.CollectOffsets(ctx)
		r.coll.CollectACLs(ctx)
		r.coll.CollectCommits(ctx)
	}
	round := func() {
		r.clk.Advance(30 * time.Second)
		commits += 10
		fs.total(group, commits, false)
		cycles()
		r.coll.flush(ctx)
		r.coll.prune(ctx, r.clk.Now())
	}
	healthy := func(n int) {
		t.Helper()
		for range n {
			round()
		}
		if h := r.coll.Health(); r.coll.ClusterChange() != nil || !h.LastTopologyOK || !h.LastOffsetsOK || h.StoreError != "" || r.hist.Suspended() {
			t.Fatalf("the first cluster is not healthy: %+v, suspended %v", h, r.hist.Suspended())
		}
	}

	r.coll.CollectTopology(ctx)
	group = r.coll.Latest().Topology.Groups[0].Name
	healthy(4)
	if f := tw.kept; f == nil || f.Level("metadata.version") != 20 {
		t.Fatalf("the features of the first cluster were not read: %+v", f)
	}
	if got := historyHolds(t, r.hist.Dir(), marker); len(got) != 0 {
		t.Fatalf("the marker is in the history of the first cluster alone: %v", got)
	}
	if got := memoryHolds(r.coll, tw, marker); len(got) != 0 {
		t.Fatalf("the marker is in the memory of the first cluster alone: %v", got)
	}
	nonGap := func() (n int) {
		for _, e := range r.journal() {
			if e.Type != store.EvCollectionGap {
				n++
			}
		}
		return n
	}
	events := nonGap()
	served := r.coll.Latest()

	// What must hold once the first cluster answers again, whatever way it left.
	back := func(what string) {
		t.Helper()
		tw.before = nil
		tw.move(false)
		round() // the topology that sees the id ends the state, reads the features, then the topology: the first capture carries them
		if got := r.coll.Latest().Topology.Features; got.Level("metadata.version") != 20 || r.coll.ClusterChange() != nil {
			t.Errorf("%s: the first capture after the return: features %+v, state %+v", what, got, r.coll.ClusterChange())
		}
		healthy(2)
		if got := memoryHolds(r.coll, tw, marker); len(got) != 0 {
			t.Errorf("%s: after the return the collector holds something of the second cluster: %v", what, got)
		}
		if got := r.coll.Latest().Topology.Features; got.Level("metadata.version") != 20 || len(got.Levels) != 1 {
			t.Errorf("%s: the features after the return: %+v", what, got)
		}
		if n := nonGap(); n != events {
			t.Errorf("%s: %d events were born of the round trip: %+v", what, n-events, r.journal())
		}
		if evs := r.aclEvents(); len(evs) != 0 {
			t.Errorf("%s: events of ACLs after the return: %+v", what, evs)
		}
		if pts := commitPoints(t, r, group); len(pts) == 0 {
			t.Errorf("%s: no slice of commits was counted again after the return", what)
		}
	}
	// asked says how many requests for the id the address has had, readings how many readings of each kind reached a cluster.
	asked := func() int { tw.mu.Lock(); defer tw.mu.Unlock(); return tw.idReads }
	readings := func() map[string]int { tw.mu.Lock(); defer tw.mu.Unlock(); return maps.Clone(tw.reads) }

	// (a) The address moves between two cycles: the topology sees it, the history is suspended, and nothing touches a file.
	tw.move(true)
	r.clk.Advance(30 * time.Second)
	r.coll.CollectTopology(ctx)
	ch := r.coll.ClusterChange()
	if ch == nil || ch.Expected != "first" || ch.Received != "other-second" || !r.hist.Suspended() {
		t.Fatalf("(a) the state: %+v, suspended %v", ch, r.hist.Suspended())
	}
	disk, reads, readBefore := files(t, r.hist.Dir()), asked(), readings()
	for range 3 {
		r.clk.Advance(30 * time.Second)
		cycles()
		r.coll.flush(ctx)
		r.coll.prune(ctx, r.clk.Now())
		r.coll.marksAt = time.Time{}
	}
	if got := files(t, r.hist.Dir()); got != disk {
		t.Errorf("(a) a file of the history changed while the state lasts:\n%s\nthen\n%s", disk, got)
	}
	if n := asked() - reads; n != 3 {
		t.Errorf("(a) the address was asked its id %d times in three cycles of the state: only the topology cycle asks, once", n)
	}
	if got := readings(); !maps.Equal(got, readBefore) {
		t.Errorf("(a) the second cluster was read while the state lasts: %v, then %v", readBefore, got)
	}
	if snap := r.coll.Latest(); snap.Topology != served.Topology || snap.Offsets != served.Offsets || snap.Previous != served.Previous {
		t.Errorf("(a) the reading served changed while the state lasts")
	}
	if tw.forgets == 0 {
		t.Errorf("(a) the source was never told to forget")
	}
	if got := historyHolds(t, r.hist.Dir(), marker); len(got) != 0 {
		t.Errorf("(a) the history holds the second cluster: %v", got)
	}
	back("(a)")
	healthy(1)
	served = r.coll.Latest()
	if g := r.gaps(); len(g) != 1 {
		t.Errorf("(a) %d gaps of the collection: %+v", len(g), g)
	}

	// (b) The address moves inside the reading of a cycle: what the cycle read is the second cluster's, and the id read
	// after the reading says so. Each kind, in turn, from a healthy first cluster.
	for _, kind := range []string{"topology", "offsets", "acls", "features", "commits"} {
		healthy(2)
		served = r.coll.Latest()
		move := func() { tw.move(true) }
		switch kind {
		case "commits":
			ms.hook = func() {
				move()
				fs.total(group, 9_000_000, false) // what the stream reads of the second cluster
			}
		default:
			tw.before = func(k string) {
				if k == kind {
					tw.before = nil
					move()
				}
			}
		}
		r.clk.Advance(30 * time.Second)
		commits += 10
		fs.total(group, commits, false)
		switch kind {
		case "topology":
			r.coll.CollectTopology(ctx)
		case "offsets":
			r.coll.CollectOffsets(ctx)
		case "acls":
			r.coll.CollectACLs(ctx)
		case "features":
			r.coll.CollectFeatures(ctx)
		case "commits":
			r.coll.CollectCommits(ctx)
		}
		if got := memoryHolds(r.coll, tw, marker); len(got) != 0 {
			t.Errorf("(b, %s) the cycle kept what it read of the second cluster: %v", kind, got)
		}
		if kind == "commits" {
			if pts := commitPoints(t, r, group); len(pts) > 0 && pts[len(pts)-1].V >= 1_000_000*MetricScale {
				t.Errorf("(b, commits) a slice of the second cluster is counted: %+v", pts[len(pts)-1])
			}
		}
		ch := r.coll.ClusterChange()
		if ch == nil || ch.Received != "other-second" || !r.hist.Suspended() {
			t.Fatalf("(b, %s) the cycle did not see the other cluster: %+v", kind, ch)
		}
		if snap := r.coll.Latest(); snap.Topology != served.Topology || snap.Offsets != served.Offsets {
			t.Errorf("(b, %s) the reading served changed", kind)
		}
		disk, readBefore := files(t, r.hist.Dir()), readings()
		for range 2 {
			r.clk.Advance(30 * time.Second)
			cycles()
			r.coll.flush(ctx)
			r.coll.marksAt = time.Time{}
		}
		if got := files(t, r.hist.Dir()); got != disk {
			t.Errorf("(b, %s) a file of the history changed while the state lasts", kind)
		}
		if got := readings(); !maps.Equal(got, readBefore) {
			t.Errorf("(b, %s) the second cluster was read while the state lasts: %v, then %v", kind, readBefore, got)
		}
		back("(b, " + kind + ")")
		healthy(1)
	}
	if g := r.gaps(); len(g) != 6 {
		t.Errorf("%d gaps of the collection for six round trips: %+v", len(g), g)
	}

	// (c) After all the round trips: the files hold nothing of the second cluster, and the first cluster is as it was.
	r.coll.flush(ctx)
	if got := historyHolds(t, r.hist.Dir(), marker); len(got) != 0 {
		t.Errorf("(c) the history holds the second cluster: %v", got)
	}
	if got := r.coll.Latest().Topology; got == nil || got.Topic("orders") == nil || got.Topic("other-orders") != nil {
		t.Errorf("(c) the topology served is not the first cluster's")
	}
}

// commitPoints is the series of the commits of a group, at 30 s.
func commitPoints(t *testing.T, r *rig, group string) []series.Point {
	t.Helper()
	b, err := r.coll.Series(r.ctx, KindGroupCommits, group, StepCommits, start.Unix()-3600, r.clk.Now().Unix()+3600)
	if err != nil {
		t.Fatal(err)
	}
	return b.Points(start.Unix()-3600, r.clk.Now().Unix()+3600)
}

// An id that cannot be read for several cycles, outside the state of the cluster change, makes the cycles skip what they
// read and leaves everything as it is: the source forgets nothing (a passing failure must not have a large cluster read
// all its configurations again), and once the id reads again, unchanged, the collection goes on.
func TestAnIDThatCannotBeReadForSeveralCyclesForgetsNothing(t *testing.T) {
	r := newRig(t)
	tw := newTwin(r)
	fs := newFakeStream(offsetstream.Live)
	r.coll = New(r.cfg, tw, r.hist, Options{Clock: r.clk, OffsetStream: fs})
	ctx := r.ctx
	round := func() {
		r.clk.Advance(30 * time.Second)
		r.coll.CollectFeatures(ctx)
		r.coll.CollectTopology(ctx)
		r.coll.CollectOffsets(ctx)
		r.coll.CollectACLs(ctx)
		r.coll.CollectCommits(ctx)
	}
	for range 4 {
		round()
	}
	served := r.coll.Latest()
	if tw.forgets != 0 || tw.kept == nil || served.Topology == nil {
		t.Fatalf("before: %d forgets, features %+v", tw.forgets, tw.kept)
	}

	tw.mu.Lock()
	tw.idErr = errors.New("no broker answers")
	tw.mu.Unlock()
	for range 4 {
		round()
	}
	h := r.coll.Health()
	if r.coll.ClusterChange() != nil || r.hist.Suspended() || h.LastTopologyOK || h.LastOffsetsOK || !strings.Contains(h.TopologyError, "cluster id") || !strings.Contains(h.OffsetsError, "cluster id") {
		t.Errorf("during the failure: %+v", h)
	}
	if snap := r.coll.Latest(); snap.Topology != served.Topology || snap.Offsets != served.Offsets {
		t.Errorf("a reading that was not confirmed is served")
	}
	if tw.forgets != 0 || tw.kept == nil {
		t.Errorf("the source forgot %d times on an id that cannot be read, features %+v", tw.forgets, tw.kept)
	}

	tw.mu.Lock()
	tw.idErr = nil
	tw.mu.Unlock()
	round()
	h = r.coll.Health()
	if !h.LastTopologyOK || !h.LastOffsetsOK || r.coll.ClusterChange() != nil {
		t.Errorf("after: %+v", h)
	}
	if snap := r.coll.Latest(); snap.Topology == served.Topology || snap.Offsets == served.Offsets {
		t.Errorf("the collection did not go on")
	}
	if tw.forgets != 0 {
		t.Errorf("the source forgot %d times", tw.forgets)
	}
}
