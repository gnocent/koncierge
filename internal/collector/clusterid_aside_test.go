package collector

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/twmb/franz-go/pkg/kfake"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// The request for the id that confirms a reading (T3.28) does not go to a broker that said nothing: a broker that holds it
// costs the delay of a step (15 s) more to a cycle, whose reading is then refused. These tests play it on the contexts the
// source gets: the source asks, with a real client, a broker that is gone, so that the cycle sets it aside, and it notes the
// set that the contexts of its requests carry.

// asideSource is the source of the tests below: the simulator, whose topology and offsets are read with the context of the
// cycle by a client that has a broker gone (every reading sets it aside, as a cycle does when a broker says nothing), and
// whose request for the id notes the set of the context it is given.
type asideSource struct {
	*idSource
	cl *kafkaclient.Client

	seen    sync.Mutex
	reading []int32   // the set of the last reading of the topology
	sample  []int32   // the set of the last reading of the offsets
	ids     [][]int32 // the set of the context of each request for the id
	inCycle []bool    // and whether that context was one of a cycle
}

// newAsideRig is a rig whose source reads through a client of two brokers, the first of them gone and known to the client.
func newAsideRig(t *testing.T) (*rig, *asideSource) {
	t.Helper()
	r, idsrc := newIDRig(t, "first")
	fc := newFake(t, kfake.NumBrokers(2))
	// The client reaches the second broker only: it learns the first by the metadata, and has no connection to it that
	// would answer after the listener is closed.
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()[1:]})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	if _, err := cl.Metadata(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := fc.RemoveNode(0); err != nil {
		t.Fatal(err)
	}
	src := &asideSource{idSource: idsrc, cl: cl}
	r.coll.SetSource(src)
	return r, src
}

// leaveOut makes the cycle of ctx set the broker that is gone aside, and says the set the cycle then has.
func (s *asideSource) leaveOut(ctx context.Context) []int32 {
	if _, err := s.cl.ClusterID(ctx); err != nil {
		panic(err) // the second broker answers
	}
	return kafkaclient.Mute(ctx)
}

func (s *asideSource) Topology(ctx context.Context) (*source.Topology, error) {
	set := s.leaveOut(ctx)
	s.seen.Lock()
	s.reading = set
	s.seen.Unlock()
	t, err := s.idSource.Topology(ctx)
	if t != nil {
		t.Mute = set
	}
	return t, err
}

func (s *asideSource) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	set := s.leaveOut(ctx)
	s.seen.Lock()
	s.sample = set
	s.seen.Unlock()
	smp, err := s.idSource.Offsets(ctx, topics, groups)
	if smp != nil {
		smp.Mute = set
	}
	return smp, err
}

func (s *asideSource) ClusterID(ctx context.Context) (string, error) {
	s.seen.Lock()
	s.ids = append(s.ids, kafkaclient.Mute(ctx))
	s.inCycle = append(s.inCycle, kafkaclient.InCycle(ctx))
	s.seen.Unlock()
	return s.idSource.ClusterID(ctx)
}

// lastID gives the set of the context of the last request for the id, and whether it was one of a cycle.
func (s *asideSource) lastID(t *testing.T) ([]int32, bool) {
	t.Helper()
	s.seen.Lock()
	defer s.seen.Unlock()
	if len(s.ids) == 0 {
		t.Fatal("the id was not asked")
	}
	return s.ids[len(s.ids)-1], s.inCycle[len(s.inCycle)-1]
}

func (s *asideSource) asked() int {
	s.seen.Lock()
	defer s.seen.Unlock()
	return len(s.ids)
}

// The request for the id that follows the reading of the topology carries the set of the brokers that the reading set aside:
// it is made in the cycle, with the context of the guard (the end of the reading is not its own).
func TestTheRequestForTheIDAfterATopologyReadingCarriesTheBrokersItSetAside(t *testing.T) {
	r, src := newAsideRig(t)
	r.coll.CollectTopology(r.ctx) // the first reading defines the id: nothing is asked
	before := src.asked()
	r.coll.CollectTopology(r.ctx)
	if src.asked() != before+1 {
		t.Fatalf("%d requests for the id after the second reading, want %d", src.asked(), before+1)
	}
	src.seen.Lock()
	reading := slices.Clone(src.reading)
	src.seen.Unlock()
	got, in := src.lastID(t)
	if len(reading) != 1 || !in || !slices.Equal(got, reading) {
		t.Errorf("the reading set %v aside, the request for the id carries %v (in a cycle: %v)", reading, got, in)
	}
}

// The offsets cycle gives the guard its own context: the set it carries is the cycle's, as it was.
func TestTheRequestForTheIDAfterAnOffsetsReadingCarriesTheBrokersItSetAside(t *testing.T) {
	r, src := newAsideRig(t)
	r.coll.CollectTopology(r.ctx)
	before := src.asked()
	r.coll.CollectOffsets(r.ctx)
	if src.asked() != before+1 {
		t.Fatalf("%d requests for the id after the offsets, want %d", src.asked(), before+1)
	}
	src.seen.Lock()
	sample := slices.Clone(src.sample)
	src.seen.Unlock()
	got, in := src.lastID(t)
	if len(sample) != 1 || !in || !slices.Equal(got, sample) {
		t.Errorf("the offsets set %v aside, the request for the id carries %v (in a cycle: %v)", sample, got, in)
	}
}

// A loop that asks the guard outside any cycle (the ACLs, the features) has the request made in a cycle of its own, that
// leaves out the brokers that the last cycles set aside: the topology's, and the offsets'.
func TestTheRequestForTheIDOfALoopOutOfACycleLeavesOutTheBrokersTheLastCyclesSetAside(t *testing.T) {
	collect := map[string]func(*Cluster, context.Context){
		"ACLs":     (*Cluster).CollectACLs,
		"features": (*Cluster).CollectFeatures,
	}
	for name, run := range collect {
		t.Run(name, func(t *testing.T) {
			r, src := newAsideRig(t)
			r.coll.CollectTopology(r.ctx)
			r.coll.CollectOffsets(r.ctx)
			if got := r.coll.Latest().Topology.Mute; !slices.Equal(got, src.reading) || len(got) != 1 {
				t.Fatalf("the topology says %v of the brokers set aside, the reading had %v", got, src.reading)
			}
			before := src.asked()
			run(r.coll, r.ctx)
			if src.asked() != before+1 {
				t.Fatalf("%d requests for the id after the loop, want %d", src.asked(), before+1)
			}
			got, in := src.lastID(t)
			if !in || !slices.Equal(got, src.reading) {
				t.Errorf("the request for the id carries %v (in a cycle: %v), want the brokers set aside by the last cycles: %v", got, in, src.reading)
			}
		})
	}
}

// Without a topology yet there is no broker to leave out: the request is made as it was.
func TestTheRequestForTheIDOfALoopOutOfACycleLeavesOutNoneBeforeATopology(t *testing.T) {
	r, src := newAsideRig(t)
	r.coll.CollectTopology(r.ctx) // the id is kept; the reading of the topology is then forgotten:
	r.coll.mu.Lock()
	r.coll.latest.Topology = nil
	r.coll.mu.Unlock()
	before := src.asked()
	r.coll.CollectACLs(r.ctx)
	if src.asked() != before+1 {
		t.Fatalf("%d requests for the id, want %d", src.asked(), before+1)
	}
	if got, _ := src.lastID(t); len(got) != 0 {
		t.Errorf("the request carries %v, nothing was set aside yet", got)
	}
}

// While the state of the cluster change lasts, the last topology is the first cluster's: the numbers of its brokers that
// were set aside may be those of brokers of the other cluster, that answer. The request for the id is then made without
// leaving any out.
func TestTheRequestForTheIDLeavesOutNoBrokerWhileTheClusterChangeLasts(t *testing.T) {
	r, src := newAsideRig(t)
	r.coll.CollectTopology(r.ctx)
	r.coll.CollectTopology(r.ctx)
	if got := r.coll.Latest().Topology.Mute; len(got) != 1 {
		t.Fatalf("the topology says %v of the brokers set aside, want one", got)
	}
	src.answer("second", nil)
	r.coll.CollectTopology(r.ctx) // another cluster answers: the state begins
	if r.coll.ClusterChange() == nil {
		t.Fatal("the state of the cluster change did not begin")
	}
	before := src.asked()
	r.coll.CollectTopology(r.ctx) // the cycle of the state asks the guard outside any cycle
	if src.asked() != before+1 {
		t.Fatalf("%d requests for the id during the state, want %d", src.asked(), before+1)
	}
	if got, _ := src.lastID(t); len(got) != 0 {
		t.Errorf("the request carries %v of the brokers set aside, those of the first cluster mean nothing for the other", got)
	}
}
