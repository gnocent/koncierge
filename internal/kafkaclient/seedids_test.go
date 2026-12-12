package kafkaclient

import (
	"context"
	"net"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"

	"koncierge/internal/config"
)

// portOf gives the port of an address "host:port".
func portOf(t *testing.T, addr string) int {
	t.Helper()
	_, p, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(p)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// behindOneSeed is a cluster of three brokers read by a client whose only seed is the address of its last broker, the
// client having read the metadata (it knows its three brokers by their ID). The seed address can then be taken by
// another cluster (RemoveNode frees the port) while the first one lives, which is what a balancer repointed does.
func behindOneSeed(t *testing.T) (first *kfake.Cluster, cl *Client, seed string) {
	t.Helper()
	first, err := kfake.NewCluster(kfake.NumBrokers(3), kfake.ClusterID("first-cluster"), kfake.SeedTopics(1, "a"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(first.Close)
	seed = first.ListenAddrs()[2]
	cl, err = New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: []string{seed}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	if md, err := cl.Metadata(Cycle(context.Background())); err != nil || len(md.Brokers) != 3 {
		t.Fatalf("metadata: %d brokers, %v", len(md.Brokers), err)
	}
	return first, cl, seed
}

// The id at the seed address follows the address: while the client keeps to the brokers it knows by their ID, which are
// the first cluster's, the seed address moved to another cluster answers for it. A seed that answers nothing (the
// address closed, a listener that never answers) says nothing: an empty list, no error, within the budget.
func TestTheSeedsAreAskedForTheIdOfTheCluster(t *testing.T) {
	t.Parallel()
	first, cl, seed := behindOneSeed(t)
	ctx := context.Background()
	if ids := cl.SeedClusterIDs(ctx); !slices.Equal(ids, []string{"first-cluster"}) {
		t.Fatalf("the seeds before: %v", ids)
	}
	if err := first.RemoveNode(2); err != nil {
		t.Fatal(err)
	}
	second, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.Ports(portOf(t, seed)), kfake.ClusterID("second-cluster"))
	if err != nil {
		t.Fatal(err)
	}
	// The client reads the first cluster still, by its brokers 0 and 1, in a cycle as outside.
	for _, c := range []context.Context{ctx, Cycle(ctx)} {
		if id, err := cl.ClusterID(c); err != nil || id != "first-cluster" {
			t.Errorf("the id of the client: %q, %v", id, err)
		}
	}
	if ids := cl.SeedClusterIDs(ctx); !slices.Equal(ids, []string{"second-cluster"}) {
		t.Errorf("the seeds after the address moved: %v", ids)
	}
	// The address in default: closed.
	second.Close()
	start := time.Now()
	if ids := cl.SeedClusterIDs(ctx); len(ids) != 0 || time.Since(start) > seedBudget {
		t.Errorf("the seeds with the address closed: %v in %v", ids, time.Since(start))
	}
	if id, err := cl.ClusterID(Cycle(ctx)); err != nil || id != "first-cluster" {
		t.Errorf("the id of the client then: %q, %v", id, err)
	}
}

// Two seeds that give two clusters give both ids, sorted; two that give the same, one.
func TestTheSeedsGiveDistinctIds(t *testing.T) {
	t.Parallel()
	a, err := kfake.NewCluster(kfake.NumBrokers(2), kfake.ClusterID("b-cluster"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	b, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.ClusterID("a-cluster"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	cl, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: append(a.ListenAddrs(), b.ListenAddrs()...)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	if ids := cl.SeedClusterIDs(context.Background()); !slices.Equal(ids, []string{"a-cluster", "b-cluster"}) {
		t.Errorf("the ids: %v", ids)
	}
}

// A seed that takes the connection and never answers costs the budget, not more, the seeds that answer are heard
// meanwhile, and a context that ends first ends the reading.
func TestASeedThatNeverAnswersCostsTheBudgetOnly(t *testing.T) {
	t.Parallel()
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.ClusterID("first-cluster"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { c.Close() })
		}
	}()
	cl, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: append([]string{l.Addr().String()}, fc.ListenAddrs()...)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	start := time.Now()
	ids := cl.SeedClusterIDs(context.Background())
	if took := time.Since(start); !slices.Equal(ids, []string{"first-cluster"}) || took > seedBudget+2*time.Second {
		t.Errorf("the ids %v in %v", ids, took)
	}
	only, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: []string{l.Addr().String()}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(only.Close)
	start = time.Now()
	if ids := only.SeedClusterIDs(context.Background()); len(ids) != 0 || time.Since(start) > seedBudget+2*time.Second {
		t.Errorf("the ids of a mute seed: %v in %v", ids, time.Since(start))
	}
	short, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start = time.Now()
	if ids := only.SeedClusterIDs(short); len(ids) != 0 || time.Since(start) > 2*time.Second {
		t.Errorf("the ids with a context that ends: %v in %v", ids, time.Since(start))
	}
}
