package source

import (
	"context"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/kversion"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
)

// fencedRig is a kfake cluster of three brokers (nodes 0, 1 and 2, the controller, which a test
// does not hide) read through a source that counts its probes. A broker can be hidden: the metadata then leaves it out and its listener goes on
// answering, as the one of a broker cut from its controller does (kfake has no such state, and a
// broker that RemoveNode took away holds the requests of its old connections). DescribeCluster is
// answered from a table, as 4.x does.
type fencedRig struct {
	t      *testing.T
	fc     *kfake.Cluster
	k      *Kafka
	clk    *clock.Manual // the clock of the source: a reading is at a date that the test sets
	probes atomic.Int32
	mu     sync.Mutex
	lns    []net.Listener
	meta   *kmsg.MetadataResponse
	hidden atomic.Pointer[[]int32] // the brokers that the metadata leaves out
	fenced atomic.Pointer[[]int32] // what DescribeCluster marks IsFenced
	// unlisted is the brokers that DescribeCluster does not list at all (unregistered); probeView changes the
	// metadata that a probe is answered (who is at the address of an isolated broker).
	unlisted  atomic.Pointer[[]int32]
	probeView atomic.Pointer[func(*kmsg.MetadataResponse)]
}

func newFencedRig(t *testing.T, v *kversion.Versions) *fencedRig {
	t.Helper()
	r := &fencedRig{t: t}
	fc, err := kfake.NewCluster(kfake.NumBrokers(3), kfake.SeedTopics(1, "orders"), kfake.MaxVersions(v),
		kfake.ListenFn(func(network, address string) (net.Listener, error) {
			ln, err := net.Listen(network, address)
			if err == nil {
				r.mu.Lock()
				r.lns = append(r.lns, ln)
				r.mu.Unlock()
			}
			return ln, err
		}))
	if err != nil {
		t.Fatal(err)
	}
	r.fc = fc
	t.Cleanup(fc.Close)

	// The metadata as the cluster gives it, to hand back without the hidden brokers.
	seed, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...))
	if err != nil {
		t.Fatal(err)
	}
	defer seed.Close()
	if r.meta, err = kmsg.NewPtrMetadataRequest().RequestWith(context.Background(), seed); err != nil {
		t.Fatal(err)
	}
	fc.ControlKey(int16(kmsg.Metadata), func(kreq kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		hidden := r.hidden.Load()
		// A request that names its topics, none of them (the probe that asks who answers), reaches the broker
		// that listens at the address of an isolated broker: it answers its own, stale, view, in which it still
		// stands, unless a test puts another broker or another cluster at that address.
		if kreq.(*kmsg.MetadataRequest).Topics != nil {
			view := r.probeView.Load()
			if view == nil {
				return nil, nil, false
			}
			resp := *r.meta
			resp.Brokers = slices.Clone(r.meta.Brokers)
			resp.SetVersion(kreq.GetVersion())
			(*view)(&resp)
			return &resp, nil, true
		}
		if hidden == nil {
			return nil, nil, false
		}
		resp := *r.meta
		resp.Brokers = slices.DeleteFunc(slices.Clone(r.meta.Brokers), func(b kmsg.MetadataResponseBroker) bool {
			return slices.Contains(*hidden, b.NodeID)
		})
		resp.SetVersion(kreq.GetVersion())
		return &resp, nil, true
	})
	fc.ControlKey(int16(kmsg.DescribeCluster), func(kreq kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		req := kreq.(*kmsg.DescribeClusterRequest)
		resp := req.ResponseKind().(*kmsg.DescribeClusterResponse)
		marked, unlisted := r.fenced.Load(), r.unlisted.Load()
		for id := int32(0); id < 3; id++ {
			if unlisted != nil && slices.Contains(*unlisted, id) {
				continue
			}
			b := kmsg.NewDescribeClusterResponseBroker()
			b.NodeID, b.Host, b.Port = id, "host", 9092
			b.IsFenced = marked != nil && slices.Contains(*marked, id)
			resp.Brokers = append(resp.Brokers, b)
		}
		return resp, nil, true
	})
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	r.clk = clock.NewManual(time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC))
	r.k = NewKafka(cl, KafkaOptions{Clock: r.clk})
	reach := r.k.reach
	r.k.reach = func(ctx context.Context, addr string) bool {
		r.probes.Add(1)
		return reach(ctx, addr)
	}
	return r
}

// after lets d pass between two readings.
func (r *fencedRig) after(d time.Duration) { r.clk.Advance(d) }

// isolate has the metadata leave node n out; its listener goes on answering.
func (r *fencedRig) isolate(n ...int32) { r.hidden.Store(&n) }

// stop closes the listener of node n: nothing answers at its address.
func (r *fencedRig) stop(n int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lns[n].Close()
}

// topology reads one cycle and gives it with the probes it made.
func (r *fencedRig) topology() (*Topology, int) {
	r.t.Helper()
	before := r.probes.Load()
	// A cycle of the collector: the readings of an action do not probe.
	topo, err := r.k.Topology(kafkaclient.Cycle(context.Background()))
	if err != nil {
		r.t.Fatal(err)
	}
	return topo, int(r.probes.Load() - before)
}

func fencedIDs(t *Topology) []int32 {
	var ids []int32
	for _, f := range t.Fenced {
		ids = append(ids, f.ID)
	}
	return ids
}

// A broker that no longer is in the metadata and answers at its address is lost until it has
// answered for fencedAfter since the first reading that did not list it: it is then isolated.
func TestABrokerThatAnswersLongerThanTheDelayIsFenced(t *testing.T) {
	r := newFencedRig(t, kversion.V4_4_0())
	r.fenced.Store(&[]int32{1})
	if topo, probes := r.topology(); len(topo.Fenced) != 0 || probes != 0 {
		t.Fatalf("every broker is listed: fenced %v, %d probes", topo.Fenced, probes)
	}
	r.isolate(1)
	first, probes := r.topology()
	if len(first.Fenced) != 0 || probes != 1 {
		t.Fatalf("first reading without it: fenced %v, %d probes: want none, 1", first.Fenced, probes)
	}
	r.after(fencedAfter - time.Second)
	if topo, probes := r.topology(); len(topo.Fenced) != 0 || probes != 1 {
		t.Fatalf("answering for 29 s: fenced %v, %d probes: want none (lost), 1", topo.Fenced, probes)
	}
	r.after(2 * time.Second)
	second, probes := r.topology()
	if probes != 1 || !slices.Equal(fencedIDs(second), []int32{1}) {
		t.Fatalf("answering for 31 s: fenced %v, %d probes: want [1], 1", second.Fenced, probes)
	}
	f := second.Fenced[0]
	if f.Since != first.At || f.Port == 0 || f.Host == "" {
		t.Errorf("fenced %+v: want since %d and its address", f, first.At)
	}
	if f.IsFenced == nil || !*f.IsFenced {
		t.Errorf("DescribeCluster marks it fenced and IsFenced is %v", f.IsFenced)
	}
	for _, b := range second.Brokers {
		if b.ID == 1 {
			t.Errorf("the fenced broker is still listed: %+v", second.Brokers)
		}
	}
}

// A broker that stops answering before the delay is never isolated, whatever the readings that follow:
// it was a controlled stop that ends.
func TestABrokerThatStopsAnsweringBeforeTheDelayIsNeverFenced(t *testing.T) {
	r := newFencedRig(t, kversion.V4_4_0())
	r.topology()
	r.isolate(1)
	r.topology()
	r.after(5 * time.Second)
	r.topology() // still answers
	r.after(5 * time.Second)
	r.stop(1) // 10 s after the first reading without it
	for _, d := range []time.Duration{0, 21 * time.Second, 40 * time.Second, 5 * time.Minute} {
		r.after(d)
		if topo, _ := r.topology(); len(topo.Fenced) != 0 {
			t.Fatalf("a broker that stopped answering at 10 s is isolated %v later: %v", d, topo.Fenced)
		}
	}
}

// An isolated broker whose probe fails once is lost at once, and the delay is to be run again when it
// answers again (a broker that restarts answers before the controller lists it).
func TestAFencedBrokerThatFailsOneProbeIsLostAtOnce(t *testing.T) {
	r := newFencedRig(t, kversion.V4_4_0())
	r.topology()
	r.isolate(1)
	r.topology()
	r.after(fencedAfter + time.Second)
	if topo, _ := r.topology(); !slices.Equal(fencedIDs(topo), []int32{1}) {
		t.Fatalf("fenced %v: want [1]", topo.Fenced)
	}
	up := true
	r.k.reach = func(context.Context, string) bool { r.probes.Add(1); return up }
	up = false
	r.after(time.Second)
	if topo, _ := r.topology(); len(topo.Fenced) != 0 {
		t.Fatalf("one failed probe: fenced %v, want lost at once", topo.Fenced)
	}
	up = true
	for _, d := range []time.Duration{time.Second, 10 * time.Second, fencedAfter - 11*time.Second - 1} {
		r.after(d)
		if topo, _ := r.topology(); len(topo.Fenced) != 0 {
			t.Fatalf("answering again for less than the delay: fenced %v", topo.Fenced)
		}
	}
	r.after(2 * time.Second)
	if topo, _ := r.topology(); !slices.Equal(fencedIDs(topo), []int32{1}) {
		t.Fatalf("answering for more than the delay: fenced %v, want [1]", topo.Fenced)
	}
}

// IsFenced is a confirmation: a broker that DescribeCluster does not mark is isolated all the same,
// and it is noted false.
func TestIsFencedIsNotRequired(t *testing.T) {
	r := newFencedRig(t, kversion.V4_4_0())
	r.topology()
	r.isolate(0)
	r.topology()
	r.after(fencedAfter + time.Second)
	topo, _ := r.topology()
	if len(topo.Fenced) != 1 || topo.Fenced[0].IsFenced == nil || *topo.Fenced[0].IsFenced {
		t.Errorf("fenced %+v, IsFenced noted false", topo.Fenced)
	}
}

// On Kafka 3.9 DescribeCluster answers in version 1: the broker is isolated by the same rule, and
// IsFenced is not known.
func TestOnKafka39TheSameRuleAppliesAndIsFencedIsUnknown(t *testing.T) {
	r := newFencedRig(t, kversion.V3_9_0())
	r.topology()
	r.isolate(1)
	r.topology()
	r.after(fencedAfter + time.Second)
	topo, _ := r.topology()
	if !slices.Equal(fencedIDs(topo), []int32{1}) {
		t.Fatalf("fenced %v: want [1]", topo.Fenced)
	}
	if topo.Fenced[0].IsFenced != nil {
		t.Errorf("IsFenced %v on a 3.9 cluster: want unknown", *topo.Fenced[0].IsFenced)
	}
}

// A broker that answers one reading and no more is not isolated: it was a broker that was ending
// its start, or a stop.
func TestABrokerThatAnswersOnlyOnceIsNotFenced(t *testing.T) {
	r := newFencedRig(t, kversion.V4_4_0())
	r.topology()
	r.isolate(1)
	if topo, _ := r.topology(); len(topo.Fenced) != 0 {
		t.Fatalf("after one answer: %v", topo.Fenced)
	}
	r.stop(1)
	for range 2 {
		r.after(fencedAfter)
		if topo, probes := r.topology(); len(topo.Fenced) != 0 || probes != 1 {
			t.Fatalf("a broker that stopped: fenced %v, %d probes", topo.Fenced, probes)
		}
	}
}

// A broker that was stopped (its port refuses) stays lost: it is never isolated.
func TestAStoppedBrokerIsNotFenced(t *testing.T) {
	r := newFencedRig(t, kversion.V4_4_0())
	r.topology()
	r.isolate(1)
	r.stop(1)
	for range 3 {
		r.after(fencedAfter)
		if topo, probes := r.topology(); len(topo.Fenced) != 0 || probes != 1 {
			t.Fatalf("fenced %v after %d probes: a stopped broker is lost", topo.Fenced, probes)
		}
	}
}

// A server that takes the connection and never answers ApiVersions, in front of a broker that
// does not run, is no running broker.
func TestAnOpenPortThatDoesNotAnswerIsNotFenced(t *testing.T) {
	r := newFencedRig(t, kversion.V4_4_0())
	r.topology()
	r.mu.Lock()
	addr := r.lns[1].Addr().String()
	r.mu.Unlock()
	r.isolate(1)
	r.stop(1) // the port is free
	// Another process may take the freed port between the stop and the listen: try again for a while, then fail.
	var mute net.Listener
	var err error
	for range 50 {
		if mute, err = net.Listen("tcp", addr); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("the port of the stopped broker stayed taken for 5 s: %v", err)
	}
	defer mute.Close()
	go func() {
		var held []net.Conn
		defer func() {
			for _, c := range held {
				c.Close()
			}
		}()
		for {
			c, err := mute.Accept()
			if err != nil {
				return
			}
			held = append(held, c)
		}
	}()
	for range 3 {
		r.after(fencedAfter)
		if topo, _ := r.topology(); len(topo.Fenced) != 0 {
			t.Fatalf("fenced %v: nothing answered ApiVersions", topo.Fenced)
		}
	}
}

// A broker that is back in the metadata is followed no more, and a new absence starts over.
func TestABrokerBackInTheMetadataIsNoMoreFollowed(t *testing.T) {
	r := newFencedRig(t, kversion.V4_4_0())
	r.topology()
	r.isolate(1)
	r.topology()
	r.after(fencedAfter + time.Second)
	if topo, _ := r.topology(); len(topo.Fenced) != 1 {
		t.Fatalf("fenced %v", topo.Fenced)
	}
	r.hidden.Store(nil) // listed again
	topo, probes := r.topology()
	if len(topo.Fenced) != 0 || probes != 0 || len(r.k.watch.absent) != 0 {
		t.Fatalf("back: fenced %v, %d probes, followed %d", topo.Fenced, probes, len(r.k.watch.absent))
	}
	r.isolate(1)
	r.after(fencedAfter + time.Second)
	if topo, _ := r.topology(); len(topo.Fenced) != 0 {
		t.Errorf("a new absence is isolated at its first answer: %v", topo.Fenced)
	}
}

// A reading probes each absent broker once, and no more: two absent brokers, two probes.
func TestAProbeIsMadeForEachAbsentBrokerOnly(t *testing.T) {
	r := newFencedRig(t, kversion.V4_4_0())
	r.topology()
	r.isolate(0, 1)
	for range 2 {
		if _, probes := r.topology(); probes != 2 {
			t.Fatalf("%d probes for two absent brokers", probes)
		}
		r.after(fencedAfter)
	}
	topo, _ := r.topology()
	if !slices.Equal(fencedIDs(topo), []int32{0, 1}) {
		t.Errorf("fenced %v: want [0 1]", topo.Fenced)
	}
}

// A topology that cannot ask is not failed by the probe: nothing answers, the reading stands.
func TestAProbeThatFailsDoesNotFailTheTopology(t *testing.T) {
	r := newFencedRig(t, kversion.V4_4_0())
	r.topology()
	r.isolate(1)
	r.k.reach = func(context.Context, string) bool { time.Sleep(10 * time.Millisecond); return false }
	topo, err := r.k.Topology(context.Background())
	if err != nil || len(topo.Fenced) != 0 || len(topo.Errors) != 0 {
		t.Errorf("topology %v, fenced %v, errors %v", err, topo.Fenced, topo.Errors)
	}
}

// A broker that has answered no probe for an hour is probed once every ten minutes; the first
// answer brings the normal rhythm back, and two answers isolate it.
func TestASilentBrokerIsProbedLessOften(t *testing.T) {
	r := newFencedRig(t, kversion.V4_4_0())
	clk := clock.NewManual(time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC))
	r.k.opts.Clock = clk
	r.topology()
	r.isolate(1)
	r.stop(1)
	step := func(d time.Duration, want int, what string) {
		t.Helper()
		clk.Advance(d)
		if _, probes := r.topology(); probes != want {
			t.Fatalf("%s: %d probes, want %d", what, probes, want)
		}
	}
	step(time.Minute, 1, "first reading")
	for range 5 {
		step(10*time.Minute, 1, "within the first hour")
	}
	step(10*time.Minute, 1, "at the hour") // the silence reaches an hour, this reading still probes
	step(time.Minute, 0, "slow rhythm, one minute later")
	step(5*time.Minute, 0, "slow rhythm, six minutes later")
	step(4*time.Minute, 1, "slow rhythm, ten minutes later")
	step(time.Minute, 0, "slow rhythm again")
	if len(r.k.watch.absent) != 1 {
		t.Fatalf("followed %d brokers", len(r.k.watch.absent))
	}
	// It answers again (the listener of the node is open once more: the rig answers by a fake).
	r.k.reach = func(context.Context, string) bool { r.probes.Add(1); return true }
	step(10*time.Minute, 1, "slow rhythm, it answers")
	step(time.Minute, 1, "normal rhythm back")
	if topo, _ := r.topology(); !slices.Equal(fencedIDs(topo), []int32{1}) {
		t.Errorf("fenced %v: want [1]", topo.Fenced)
	}
}
