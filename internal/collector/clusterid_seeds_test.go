package collector

import (
	"context"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/store"
)

// movedAddress is a first cluster of three brokers read through its last broker's address alone, which a second cluster
// takes (RemoveNode frees the port, the second kfake listens on it) while the first one lives: the client of the collector
// knows its brokers by their ID and keeps reading the first cluster, as it does behind a balancer that is repointed. The
// collector has read the first cluster once.
func movedAddress(t *testing.T) (c *Cluster, first *kfake.Cluster, port int) {
	t.Helper()
	first = newFake(t, kfake.NumBrokers(3), kfake.ClusterID("first-cluster"), kfake.SeedTopics(2, "t"))
	seed := first.ListenAddrs()[2]
	_, p, err := net.SplitHostPort(seed)
	if err != nil {
		t.Fatal(err)
	}
	if port, err = strconv.Atoi(p); err != nil {
		t.Fatal(err)
	}
	c, _ = onFake(t, first, func(cfg *config.Cluster) { cfg.Bootstrap = []string{seed} })
	ctx := context.Background()
	c.CollectTopology(ctx)
	c.CollectOffsets(ctx)
	if h := c.Health(); !h.LastTopologyOK || h.ClusterChanged != nil {
		t.Fatalf("before: %+v", h)
	}
	if kept, _ := c.hist.KafkaID(ctx); kept != "first-cluster" {
		t.Fatalf("the id kept: %q", kept)
	}
	return c, first, port
}

// The address of the seed answers for another cluster while the brokers the client knows still answer for the first: the
// client says "the same" (B8g: the guard asks the seed addresses too, at the topology cycle), the state is raised at the
// next topology cycle, and what that cycle read is kept nowhere. The address back at the first cluster ends it at the
// next one, with its gap.
func TestAnAddressMovedWhileTheClientStaysOnTheFirstClusterRaisesTheState(t *testing.T) {
	c, first, port := movedAddress(t)
	ctx := context.Background()
	snap := c.Latest()
	c.flush(ctx)
	before, err := c.hist.Captures(ctx, 0, time.Now().UnixMilli()+1000, 50)
	if err != nil || len(before) == 0 {
		t.Fatalf("captures: %d, %v", len(before), err)
	}

	if err := first.RemoveNode(2); err != nil {
		t.Fatal(err)
	}
	second := newFake(t, kfake.NumBrokers(1), kfake.Ports(port), kfake.ClusterID("second-cluster"), kfake.SeedTopics(2, "other"))
	if id, err := c.src.ClusterID(kafkaclient.Cycle(ctx)); err != nil || id != "first-cluster" {
		t.Fatalf("the client has to be on the first cluster still: %q, %v", id, err)
	}
	c.CollectTopology(ctx)
	ch := c.ClusterChange()
	if ch == nil || ch.Expected != "first-cluster" || ch.Received != "second-cluster" {
		t.Fatalf("the state after one topology cycle: %+v", ch)
	}
	if !c.hist.Suspended() {
		t.Errorf("the history is not suspended")
	}
	if h := c.Health(); h.LastTopologyOK || h.ClusterChanged == nil {
		t.Errorf("health: %+v", h)
	}
	if now := c.Latest(); now.Topology != snap.Topology || now.Offsets != snap.Offsets {
		t.Errorf("the reading served changed")
	}
	c.flush(ctx)
	disk := files(t, c.hist.Dir())
	gen, _ := c.begin()
	for range 2 {
		c.CollectTopology(ctx)
		c.CollectOffsets(ctx)
		c.flush(ctx)
	}
	if ch := c.ClusterChange(); ch == nil || ch.Received != "second-cluster" {
		t.Errorf("the state later: %+v", ch)
	}
	if got := files(t, c.hist.Dir()); got != disk {
		t.Errorf("the files of the history changed")
	}
	// The client says the first cluster, the seed the second: the state stands, it is not left and raised again by the
	// reading that follows an exit (which would resume the history, restart the readers and declare a gap each cycle).
	if now, _ := c.begin(); now != gen {
		t.Errorf("the state was left and raised again: generation %d, then %d", gen, now)
	}
	after, err := c.hist.Captures(ctx, 0, time.Now().UnixMilli()+1000, 50)
	if err != nil || len(after) != len(before) {
		t.Errorf("captures: %d before, %d after the cycle that saw the other cluster, %v", len(before), len(after), err)
	}

	// The address comes back to the first cluster, whose brokers never left.
	second.Close()
	if _, _, err := first.AddNode(2, port); err != nil {
		t.Fatal(err)
	}
	c.CollectTopology(ctx)
	if ch := c.ClusterChange(); ch != nil {
		t.Fatalf("the state after the address came back: %+v", ch)
	}
	c.flush(ctx)
	if h := c.Health(); !h.LastTopologyOK {
		t.Errorf("health after the return: %+v", h)
	}
	evs, _, err := c.hist.Events(ctx, 0, time.Now().UnixMilli()+1000, []string{store.EvCollectionGap}, 10, nil)
	if err != nil || len(evs) != 1 {
		t.Errorf("gap events: %d, %v", len(evs), err)
	}
}

// A seed that takes the connection and says nothing does not stop the collection and raises nothing: the client alone
// decides, and the topology cycle is held no longer than the short budget of the seeds.
func TestAMuteSeedDoesNotStopTheCollection(t *testing.T) {
	fc := newFake(t, kfake.NumBrokers(1), kfake.ClusterID("first-cluster"), kfake.SeedTopics(2, "t"))
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { conn.Close() })
		}
	}()
	c, _ := onFake(t, fc, func(cfg *config.Cluster) { cfg.Bootstrap = append([]string{l.Addr().String()}, fc.ListenAddrs()...) })
	ctx := context.Background()
	for i := range 2 {
		began := time.Now()
		c.CollectTopology(ctx)
		c.CollectOffsets(ctx)
		if took := time.Since(began); took > 20*time.Second {
			t.Errorf("cycle %d took %v", i, took)
		}
		if h := c.Health(); !h.LastTopologyOK || h.ClusterChanged != nil || h.TopologyError != "" {
			t.Fatalf("cycle %d: %+v", i, h)
		}
	}
	if c.hist.Suspended() {
		t.Errorf("the history is suspended")
	}
	caps, err := c.hist.Captures(ctx, 0, time.Now().UnixMilli()+1000, 50)
	if err != nil || len(caps) < 2 {
		t.Errorf("captures: %d, %v", len(caps), err)
	}
}
