package collector

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"

	"koncierge/internal/config"
	"koncierge/internal/security"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// idSource is the simulator that answers for the cluster id the test says: the cluster of an address that
// is replaced by another one, or that gives none.
type idSource struct {
	source.Source
	mu   sync.Mutex
	id   string
	acls []security.ACL
	err  error
	// For the tests of the offsets cycle (clusterid_offsets_test.go): the requests for the id that were
	// made, the error of that request and of the offsets, and what the cluster at the address holds more
	// than the one of the simulator in every end offset.
	reads         int
	idErr, offErr error
	skew          int64
	// inOffsets, when set, runs inside the request for the offsets, before it answers: what happens while a cycle is in flight.
	inOffsets func()
}

func (s *idSource) answer(id string, err error, acls ...security.ACL) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.id, s.err, s.acls = id, err, acls
}

func (s *idSource) Topology(ctx context.Context) (*source.Topology, error) {
	s.mu.Lock()
	id, err := s.id, s.err
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	t, err := s.Source.Topology(ctx)
	if t != nil {
		t.ClusterID = id
	}
	return t, err
}

func (s *idSource) ACLs(context.Context) ([]security.ACL, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]security.ACL(nil), s.acls...), nil
}

// files lists the files of a history with their size and date, apart from the shared memory of SQLite, which
// a reader touches.
func files(t *testing.T, dir string) string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(path, "-shm") {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		out = append(out, fmt.Sprintf("%s %d %d", path, fi.Size(), fi.ModTime().UnixNano()))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(out, "\n")
}

func newIDRig(t *testing.T, id string, acls ...security.ACL) (*rig, *idSource) {
	t.Helper()
	r := newRig(t)
	src := &idSource{Source: r.sim, id: id, acls: acls}
	r.coll.SetSource(src)
	return r, src
}

// An address that answers for another cluster: the history of the first takes nothing of it (no capture, no failure,
// no offsets, no series, no marks, no event of ACL, no pruning), its last reading is served and grows stale, and the
// collection starts again, with its gap, once the first cluster answers.
func TestAnotherClusterAtTheAddressSuspendsTheHistory(t *testing.T) {
	a1 := aclOf(security.Topic, "orders", "User:a", security.Read, security.Allow)
	a2 := aclOf(security.Topic, "clickstream", "User:a", security.Read, security.Allow)
	r, src := newIDRig(t, "first", a1)
	key := source.PartitionKey("orders", 1)

	r.run(8)
	r.coll.CollectACLs(r.ctx) // the reference
	r.coll.flush(r.ctx)
	if h := r.coll.Health(); h.ClusterChanged != nil || !h.LastTopologyOK {
		t.Fatalf("before: %+v", h)
	}
	if kept, _ := r.hist.KafkaID(r.ctx); kept != "first" {
		t.Fatalf("the id kept: %q", kept)
	}
	before := r.coll.Latest()
	lastOffsets := before.Offsets.At
	marks, err := r.hist.Marks(r.ctx)
	if err != nil || len(marks) == 0 {
		t.Fatalf("marks: %d, %v", len(marks), err)
	}
	disk := files(t, r.hist.Dir())

	// Another cluster answers at the same address, with the ACLs it has.
	src.answer("second", nil, a1, a2)
	r.run(8)
	ch := r.coll.ClusterChange()
	if ch == nil || ch.Expected != "first" || ch.Received != "second" || ch.Since != before.Topology.At+30_000 {
		t.Fatalf("the state: %+v (the last capture is at %d)", ch, before.Topology.At)
	}
	h := r.coll.Health()
	if h.LastTopologyOK || !strings.Contains(h.TopologyError, "cluster_changed") || h.ClusterChanged != ch {
		t.Errorf("health: %+v", h)
	}
	if snap := r.coll.Latest(); snap.Topology != before.Topology || snap.Offsets != before.Offsets {
		t.Errorf("the reading served changed: %d, %d", snap.Topology.At, snap.Offsets.At)
	}
	// What would write, asked for as the loops do.
	r.coll.CollectOffsets(r.ctx)
	r.coll.CollectACLs(r.ctx)
	r.coll.CollectCommits(r.ctx)
	r.coll.marksAt = time.Time{}
	r.bufEnds("second-cluster-topic")
	r.coll.flush(r.ctx)
	r.coll.prune(r.ctx, r.clk.Now().Add(500*time.Hour))
	// A failure of the reading while the state lasts is not written either, nor a reading without an id.
	src.answer("", nil, a1, a2)
	r.run(2)
	if r.coll.ClusterChange() == nil {
		t.Errorf("an empty id ended the state")
	}
	src.answer("", errors.New("connection refused"))
	r.run(2)
	if r.coll.ClusterChange() == nil {
		t.Errorf("a failure ended the state")
	}
	if got := files(t, r.hist.Dir()); got != disk {
		t.Errorf("the files of the history changed:\n%s\nthen\n%s", disk, got)
	}
	if got, _ := r.hist.Marks(r.ctx); string(got) != string(marks) {
		t.Errorf("the marks changed")
	}
	if evs := r.aclEvents(); len(evs) != 0 {
		t.Errorf("events of ACLs: %+v", evs)
	}
	if kept, _ := r.hist.KafkaID(r.ctx); kept != "first" {
		t.Errorf("the id kept: %q", kept)
	}

	// The first cluster answers again: the id of the history comes back, the state falls, the gap is told.
	src.answer("first", nil, a1)
	r.run(1)
	resumed := r.coll.Latest().Offsets
	r.run(3)
	if h := r.coll.Health(); h.ClusterChanged != nil || !h.LastTopologyOK || h.TopologyError != "" {
		t.Fatalf("after: %+v", h)
	}
	gaps := r.gaps()
	if len(gaps) != 1 || gaps[0].TsLo != before.Topology.At {
		t.Errorf("gap events: %+v (the last capture before is at %d)", gaps, before.Topology.At)
	}
	if resumed == before.Offsets || resumed.At <= lastOffsets {
		t.Fatalf("the offsets did not start again: %d", resumed.At)
	}
	// No point of the series is dated in the interval.
	r.coll.flush(r.ctx)
	fine, err := r.coll.Series(r.ctx, KindEnd, key, StepFine, start.Unix(), r.clk.Now().Unix())
	if err != nil {
		t.Fatal(err)
	}
	from, to := lastOffsets/1000, resumed.At/1000
	for _, p := range fine.Points(start.Unix(), r.clk.Now().Unix()) {
		if p.T > from && p.T < to-int64(StepFine) {
			t.Errorf("a point of the series at %d, in the interval ]%d, %d[", p.T, from, to)
		}
	}
	if evs := r.aclEvents(); len(evs) != 0 {
		t.Errorf("events of ACLs after the return: %+v", evs)
	}
}

// bufEnds puts a mark of an end into the memory of the collector, as a reading of offsets would: what must
// not reach the marks of the history while the state lasts.
func (r *rig) bufEnds(topic string) {
	r.coll.bufMu.Lock()
	defer r.coll.bufMu.Unlock()
	r.coll.ends[topic] = &topicMarks{}
}

// A base that is empty, or a cluster that gives no id, is not in the state; the first id given is kept.
func TestTheFirstContactNeverChangesTheCluster(t *testing.T) {
	r, src := newIDRig(t, "")
	r.run(4)
	if h := r.coll.Health(); h.ClusterChanged != nil || !h.LastTopologyOK {
		t.Fatalf("no id: %+v", h)
	}
	if kept, _ := r.hist.KafkaID(r.ctx); kept != "" {
		t.Fatalf("an empty id was kept: %q", kept)
	}
	src.answer("first", nil)
	r.run(4)
	if h := r.coll.Health(); h.ClusterChanged != nil || !h.LastTopologyOK {
		t.Fatalf("the first id: %+v", h)
	}
	if kept, _ := r.hist.KafkaID(r.ctx); kept != "first" {
		t.Fatalf("the id kept: %q", kept)
	}
	// An empty id afterwards is ignored and ends nothing: the capture is stored.
	src.answer("", nil)
	r.run(4)
	if h := r.coll.Health(); h.ClusterChanged != nil || !h.LastTopologyOK {
		t.Fatalf("an empty id after the first: %+v", h)
	}
	if kept, _ := r.hist.KafkaID(r.ctx); kept != "first" {
		t.Fatalf("the empty id replaced it: %q", kept)
	}
}

// The state is not kept by the memory only: a restart on the other cluster is in it from the first reading.
func TestAnotherClusterAtTheAddressAfterARestart(t *testing.T) {
	r, src := newIDRig(t, "first")
	r.run(4)
	r.coll.flush(r.ctx)
	r.hist.Close()
	r.open()
	src.answer("second", nil)
	r.coll.SetSource(src)
	r.run(2)
	if ch := r.coll.ClusterChange(); ch == nil || ch.Expected != "first" || ch.Received != "second" {
		t.Fatalf("the state: %+v", ch)
	}
	if r.coll.Latest().Topology != nil && r.coll.Latest().Topology.ClusterID == "second" {
		t.Errorf("a reading of the other cluster is served")
	}
}

// The model of a cluster replaced at the same address, on the real client: the second kfake takes the
// port of the first, with another cluster id; the first, back, ends the state.
func TestAnotherKafkaAtTheSameAddress(t *testing.T) {
	first := newFake(t, kfake.NumBrokers(1), kfake.ClusterID("first-cluster"), kfake.SeedTopics(2, "t"))
	addr := first.ListenAddrs()[0]
	var port int
	if _, err := fmt.Sscanf(addr[strings.LastIndex(addr, ":"):], ":%d", &port); err != nil {
		t.Fatal(err)
	}
	c, _ := onFake(t, first, func(cfg *config.Cluster) {
		cfg.Collect = config.Collect{TopologyInterval: 10 * time.Millisecond, OffsetsInterval: 10 * time.Millisecond}
	})
	ctx := context.Background()
	c.CollectTopology(ctx)
	c.CollectOffsets(ctx)
	if h := c.Health(); !h.LastTopologyOK || h.ClusterChanged != nil {
		t.Fatalf("before: %+v", h)
	}
	if kept, _ := c.hist.KafkaID(ctx); kept != "first-cluster" {
		t.Fatalf("the id kept: %q", kept)
	}
	snap := c.Latest()
	first.Close()

	second := newFake(t, kfake.NumBrokers(1), kfake.Ports(port), kfake.ClusterID("second-cluster"), kfake.SeedTopics(2, "other"))
	waitUntil(t, 30*time.Second, "the other cluster", func() bool {
		short, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		c.CollectTopology(short)
		return c.ClusterChange() != nil
	})
	c.flush(ctx) // what the first cluster left in the buffers is its own
	disk := files(t, c.hist.Dir())
	for range 3 {
		c.CollectTopology(ctx)
		c.CollectOffsets(ctx)
		c.flush(ctx)
	}
	ch := c.ClusterChange()
	if ch.Expected != "first-cluster" || ch.Received != "second-cluster" {
		t.Errorf("the state: %+v", ch)
	}
	if now := c.Latest(); now.Topology != snap.Topology || now.Offsets != snap.Offsets {
		t.Errorf("the reading served changed")
	}
	if h := c.Health(); h.LastTopologyOK {
		t.Errorf("health: %+v", h)
	}
	if got := files(t, c.hist.Dir()); got != disk {
		t.Errorf("the files of the history changed")
	}
	second.Close()

	_ = newFake(t, kfake.NumBrokers(1), kfake.Ports(port), kfake.ClusterID("first-cluster"), kfake.SeedTopics(2, "t"))
	waitUntil(t, 30*time.Second, "the first cluster back", func() bool {
		short, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		c.CollectTopology(short)
		if c.ClusterChange() != nil || !c.Health().LastTopologyOK {
			return false
		}
		// The state is lifted and the reading served when the budget may already be spent: what is asserted below is the
		// gap event, which the history writes when it commits the capture, so that is what is waited for.
		gaps, _, _ := c.hist.Events(ctx, 0, time.Now().UnixMilli()+1000, []string{store.EvCollectionGap}, 10, nil)
		return len(gaps) == 1
	})
	evs, _, err := c.hist.Events(ctx, 0, time.Now().UnixMilli()+1000, []string{store.EvCollectionGap}, 10, nil)
	if len(evs) != 1 {
		// What the history holds when the gap is not the one expected. The check below failed twice in thirteen runs of
		// the whole package under the race detector (v18, B8c), never alone and never again since: this says what was
		// stored, should it come back. It asserts nothing.
		caps, cerr := c.hist.Captures(ctx, 0, time.Now().UnixMilli()+1000, 50)
		var rows, types []string
		for _, cp := range caps {
			rows = append(rows, fmt.Sprintf("%d:%s:%s", cp.TS, cp.Status, cp.Error))
		}
		all, _, _ := c.hist.Events(ctx, 0, time.Now().UnixMilli()+1000, nil, 50, nil)
		for _, e := range all {
			types = append(types, e.Type)
		}
		h := c.Health()
		t.Logf("the history then: suspended %v, change %v, topology ok %v (%q, %d failures), now %d, captures (%v) %v, events %v",
			c.hist.Suspended(), c.ClusterChange(), h.LastTopologyOK, h.TopologyError, h.TopologyFailures, time.Now().UnixMilli(), cerr, rows, types)
	}
	if err != nil || len(evs) != 1 {
		t.Errorf("gap events: %d, %v", len(evs), err)
	}
}
