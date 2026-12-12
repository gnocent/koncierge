package source

import (
	"context"
	"maps"
	"net"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/kversion"
)

// isolatedFor reads the cluster as a broker is cut off and then answers for fencedAfter and a second, and
// gives the topology of that last reading.
func (r *fencedRig) isolatedFor(id int32) *Topology {
	r.topology()
	r.isolate(id)
	r.topology()
	r.after(fencedAfter + time.Second)
	topo, _ := r.topology()
	return topo
}

// The probe says who answers: a broker that answers at the address of the one that left, but is not it (a
// broker that took the address of a removed one), is not an isolated broker, however long it answers.
func TestABrokerThatTookTheAddressOfAnotherIsNotTakenForIt(t *testing.T) {
	r := newFencedRig(t, kversion.V4_4_0())
	// The broker that answers lists itself, at that address, as broker 7: a new broker on the machine of broker 1.
	view := func(resp *kmsg.MetadataResponse) {
		for i := range resp.Brokers {
			if resp.Brokers[i].NodeID == 1 {
				resp.Brokers[i].NodeID = 7
			}
		}
	}
	r.probeView.Store(&view)
	if topo := r.isolatedFor(1); len(topo.Fenced) != 0 {
		t.Fatalf("a broker that does not say it is broker 1 is fenced: %v", topo.Fenced)
	}
	// Once it is the right broker again, the delay starts over: not isolated at the first reading, isolated
	// after the delay.
	r.probeView.Store(nil)
	if topo, _ := r.topology(); len(topo.Fenced) != 0 {
		t.Fatalf("fenced at the first answer of the right broker: %v", topo.Fenced)
	}
	r.after(fencedAfter + time.Second)
	if topo, _ := r.topology(); !slices.Equal(fencedIDs(topo), []int32{1}) {
		t.Fatalf("fenced %v after the delay: want [1]", topo.Fenced)
	}
}

// The same for another cluster: its broker 1 answers at the address of ours, and is not ours.
func TestABrokerOfAnotherClusterAtTheAddressIsNotTakenForIt(t *testing.T) {
	r := newFencedRig(t, kversion.V4_4_0())
	other, err := kfake.NewCluster(kfake.NumBrokers(3), kfake.ClusterID("another-cluster"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(other.Close)
	reach := r.k.reach
	r.k.reach = func(ctx context.Context, _ string) bool { return reach(ctx, other.ListenAddrs()[1]) }
	if topo := r.isolatedFor(1); len(topo.Fenced) != 0 {
		t.Fatalf("a broker of another cluster is fenced: %v", topo.Fenced)
	}
	r.k.reach = reach
	r.after(time.Second)
	r.topology()
	r.after(fencedAfter + time.Second)
	if topo, _ := r.topology(); !slices.Equal(fencedIDs(topo), []int32{1}) {
		t.Fatalf("our own broker 1: fenced %v", topo.Fenced)
	}
}

// A broker that DescribeCluster (version 2) does not list at all has been unregistered: it is lost, not
// isolated, even if its address still answers. The one it lists and marks fenced is confirmed.
func TestABrokerThatTheClusterHasUnregisteredIsNotFenced(t *testing.T) {
	r := newFencedRig(t, kversion.V4_4_0())
	r.unlisted.Store(&[]int32{1})
	if topo := r.isolatedFor(1); len(topo.Fenced) != 0 {
		t.Fatalf("an unregistered broker is fenced: %v", topo.Fenced)
	}
	// Registered again (and marked fenced), it is isolated after the delay it runs again.
	r.unlisted.Store(nil)
	r.fenced.Store(&[]int32{1})
	if topo, _ := r.topology(); len(topo.Fenced) != 0 {
		t.Fatalf("fenced at the first reading after it is registered again: %v", topo.Fenced)
	}
	r.after(fencedAfter + time.Second)
	topo, _ := r.topology()
	if !slices.Equal(fencedIDs(topo), []int32{1}) || topo.Fenced[0].IsFenced == nil || !*topo.Fenced[0].IsFenced {
		t.Fatalf("fenced %+v: want broker 1, confirmed", topo.Fenced)
	}
}

// On Kafka 3.9 (DescribeCluster in version 1: only the brokers of the metadata are listed) a broker that it does
// not list says nothing: the probe alone decides.
func TestOnKafka39ABrokerThatDescribeClusterDoesNotListIsStillFenced(t *testing.T) {
	r := newFencedRig(t, kversion.V3_9_0())
	r.unlisted.Store(&[]int32{1})
	if topo := r.isolatedFor(1); !slices.Equal(fencedIDs(topo), []int32{1}) {
		t.Fatalf("fenced %v: want [1]", topo.Fenced)
	}
}

// A reading made for an action does not probe: it does not wait for the brokers that may not answer, and
// what the collection knows stands.
func TestAnActionDoesNotProbe(t *testing.T) {
	r := newFencedRig(t, kversion.V4_4_0())
	r.topology()
	r.isolate(1)
	r.topology()
	r.after(fencedAfter + time.Second)
	before := r.probes.Load()
	topo, err := r.k.Topology(context.Background())
	if err != nil || r.probes.Load() != before {
		t.Fatalf("an action probed %d times (%v)", r.probes.Load()-before, err)
	}
	if len(topo.Fenced) != 0 {
		t.Errorf("an action read as fenced without a probe: %v", topo.Fenced)
	}
	if topo, probes := r.topology(); probes != 1 || !slices.Equal(fencedIDs(topo), []int32{1}) {
		t.Errorf("the reading of the collection: %d probes, fenced %v", probes, topo.Fenced)
	}
}

// A hundred brokers that nothing refuses (a rack that is lost behind a firewall that drops) do not hold the
// reading beyond the budget of the probes; the ones that were not reached are probed first at the next one, and
// a probe that was not made, or that the budget cut, does not count against a broker: the one that is
// confirmed isolated stays so.
func TestTheProbesOfAReadingHaveABudgetAndTheRestComesFirstNext(t *testing.T) {
	r := newFencedRig(t, kversion.V4_4_0())
	r.topology()
	r.isolate(1)
	r.k.probeFor = 300 * time.Millisecond
	// The isolated broker 1 was confirmed lately: probed last (the others never were).
	now := r.clk.Now()
	r.k.watch.absent = map[int32]*absent{1: {broker: r.k.watch.seen[1], answers: 5, run: now.Add(-time.Hour), lastAnswer: now, probedAt: now, since: 1}}
	for i := range 100 {
		id := int32(1000 + i)
		r.k.watch.absent[id] = &absent{broker: Broker{ID: id, Host: "10.0.0.1", Port: int32(9000 + i)}, lastAnswer: now}
	}
	var mu sync.Mutex
	seen := map[int32]bool{}
	r.k.reach = func(ctx context.Context, addr string) bool {
		_, port, _ := net.SplitHostPort(addr)
		n, _ := strconv.Atoi(port)
		mu.Lock()
		seen[int32(n-9000+1000)] = true
		mu.Unlock()
		select { // a probe that takes its whole delay to fail
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
		return false
	}
	start := time.Now()
	topo, _ := r.topology()
	if d := time.Since(start); d > 700*time.Millisecond {
		t.Errorf("the reading lasted %v with a budget of 300 ms", d)
	}
	mu.Lock()
	first := maps.Clone(seen)
	clear(seen)
	mu.Unlock()
	if len(first) == 0 || len(first) > 60 || first[1] {
		t.Fatalf("%d brokers probed in the first reading (broker 1 probed: %v)", len(first), first[1])
	}
	if !slices.Equal(fencedIDs(topo), []int32{1}) {
		t.Errorf("the isolated broker, not probed for want of budget, is no longer isolated: %v", topo.Fenced)
	}
	if a := r.k.watch.absent[1]; a.answers != 5 || a.run.IsZero() || !a.probedAt.Equal(now) {
		t.Errorf("a broker that was not probed has changed: %+v", a)
	}
	// The ones that were cut by the budget have not been probed (no date): they come first at the next reading.
	done := map[int32]bool{}
	for id, a := range r.k.watch.absent {
		if id >= 1000 && !a.probedAt.IsZero() {
			done[id] = true
		}
	}
	r.after(time.Second)
	r.topology()
	mu.Lock()
	defer mu.Unlock()
	for id := range seen {
		if done[id] {
			t.Errorf("broker %d, probed at the first reading, is probed again before the %d that were not", id, 100-len(done))
		}
	}
	if len(seen) == 0 {
		t.Error("nothing was probed at the second reading")
	}
}
