package kafkaclient

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
)

// nodesOf records the broker that receives each request of a key that carries the filter, and keeps the cluster
// answering. kfake tells the broker of a request to the control function (CurrentNode): that is how a test sees
// where a request went.
type nodesOf struct {
	mu    sync.Mutex
	nodes []int32
}

func (n *nodesOf) watch(fc *kfake.Cluster, key kmsg.Key, where func(kmsg.Request) bool) {
	fc.ControlKey(int16(key), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		if where(req) {
			n.mu.Lock()
			n.nodes = append(n.nodes, fc.CurrentNode())
			n.mu.Unlock()
		}
		return nil, nil, false
	})
}

func (n *nodesOf) seen() []int32 {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.nodes)
}

func opinionClient(t *testing.T, brokers int, opts ...kfake.Opt) (*kfake.Cluster, *Client) {
	t.Helper()
	fc, err := kfake.NewCluster(append([]kfake.Opt{kfake.NumBrokers(brokers)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	cl, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return fc, cl
}

func named(req kmsg.Request) bool {
	m, ok := req.(*kmsg.MetadataRequest)
	return ok && len(m.Topics) > 0 && m.Topics[0].Topic != nil
}

// The metadata says which broker answered it: in a cycle the first broker known, out of one the broker the
// client picked.
func TestMetadataSaysWhoAnswered(t *testing.T) {
	t.Parallel()
	_, cl := opinionClient(t, 3, kfake.SeedTopics(1, "a"))
	if _, err := cl.Metadata(context.Background()); err != nil { // knows the brokers
		t.Fatal(err)
	}
	md, err := cl.Metadata(Cycle(context.Background()))
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := md.AnsweredBy(); !ok || id != md.Brokers[0].ID {
		t.Errorf("in a cycle: answered by %d (known %v), want the first broker %d", id, ok, md.Brokers[0].ID)
	}
	md, err = cl.Metadata(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := md.AnsweredBy(); !ok || id < 0 || int(id) >= len(md.Brokers) {
		t.Errorf("out of a cycle: answered by %d (known %v), want one of the brokers", id, ok)
	}
}

// A second opinion goes to a broker other than the first, in a cycle and out of one, and to the broker it
// names: askFrom out of a cycle used to ignore the broker to leave out.
func TestSecondOpinionGoesToAnotherBroker(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		ctx  func() context.Context
	}{
		{"in a cycle", func() context.Context { return Cycle(context.Background()) }},
		{"out of a cycle", context.Background},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fc, cl := opinionClient(t, 3, kfake.SeedTopics(2, "orders"))
			ctx := tc.ctx()
			md, err := cl.Metadata(ctx)
			if err != nil {
				t.Fatal(err)
			}
			first := md.Brokers[0].ID
			if _, err := cl.Metadata(context.Background()); err != nil {
				t.Fatal(err)
			}

			// askFrom leaves the broker out.
			var described nodesOf
			described.watch(fc, kmsg.DescribeCluster, func(kmsg.Request) bool { return true })
			for range 8 {
				if _, got, err := cl.askFrom(ctx, kmsg.NewPtrDescribeClusterRequest(), true, first); err != nil || got == first {
					t.Fatalf("asked but %d: answered by %d, err %v", first, got, err)
				}
			}
			for _, n := range described.seen() {
				if n == first {
					t.Errorf("the request left out of broker %d reached it", first)
				}
			}

			// The brokers to go to, and the one asked by name.
			others := cl.OtherBrokers(ctx, &first, 2)
			if len(others) != 2 || slices.Contains(others, first) || others[0] == others[1] {
				t.Fatalf("other brokers than %d: %v", first, others)
			}
			var byName nodesOf
			byName.watch(fc, kmsg.Metadata, named)
			for _, id := range others {
				views, err := cl.TopicsAt(ctx, id, []string{"orders"})
				if err != nil {
					t.Fatal(err)
				}
				if v := views["orders"]; !v.Known || v.Partitions != 2 || v.ID == "" || v.ID != md.Topics["orders"].ID {
					t.Errorf("broker %d says %+v of orders (%+v)", id, v, md.Topics["orders"])
				}
			}
			if got := byName.seen(); !slices.Equal(got, others) {
				t.Errorf("the requests reached brokers %v, want %v, in that order", got, others)
			}
			if n, err := cl.PartitionsAt(ctx, others[0]); err != nil || n != 2 {
				t.Errorf("total of the partitions: %d, %v, want 2", n, err)
			}
		})
	}
}

// Only the first OpinionSample topics are asked.
func TestTopicsAtAsksNoMoreThanTheSample(t *testing.T) {
	t.Parallel()
	fc, cl := opinionClient(t, 2)
	var asked int
	var mu sync.Mutex
	fc.ControlKey(int16(kmsg.Metadata), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		mu.Lock()
		asked = len(req.(*kmsg.MetadataRequest).Topics)
		mu.Unlock()
		return nil, nil, false
	})
	if _, err := cl.Metadata(context.Background()); err != nil {
		t.Fatal(err)
	}
	var names []string
	for i := range 120 {
		names = append(names, "t"+string(rune('a'+i%26))+string(rune('a'+i/26)))
	}
	views, err := cl.TopicsAt(context.Background(), cl.known.get()[0], names)
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if asked != OpinionSample || len(views) != OpinionSample {
		t.Errorf("asked %d topics and got %d views, want %d", asked, len(views), OpinionSample)
	}
	for _, name := range names[:OpinionSample] {
		if v, ok := views[name]; !ok || v.Known || v.Err != nil {
			t.Errorf("%s: %+v (in the answer: %v), want a topic that the broker does not know", name, v, ok)
		}
	}
}

// One broker only: no other to ask, said by an empty list and no error.
func TestAloneThereIsNoSecondOpinion(t *testing.T) {
	t.Parallel()
	_, cl := opinionClient(t, 1, kfake.SeedTopics(1, "a"))
	for _, ctx := range []context.Context{Cycle(context.Background()), context.Background()} {
		md, err := cl.Metadata(ctx) // the first reading of a client is served by a seed: the first is not known
		if err != nil {
			t.Fatal(err)
		}
		if got := cl.OtherBrokers(ctx, nil, 2); len(got) != 0 {
			t.Errorf("a single broker, the first not known, has others: %v", got)
		}
		md, err = cl.Metadata(ctx)
		if err != nil {
			t.Fatal(err)
		}
		first, ok := md.AnsweredBy()
		if got := cl.OtherBrokers(ctx, &first, 2); len(got) != 0 {
			t.Errorf("a single broker (first %d, known %v) has others: %v", first, ok, got)
		}
	}
}

// In a cycle, a broker that was set aside is not proposed.
func TestOtherBrokersLeavesOutTheOnesSetAside(t *testing.T) {
	t.Parallel()
	_, cl := opinionClient(t, 3, kfake.SeedTopics(1, "a"))
	ctx := Cycle(context.Background())
	md, err := cl.Metadata(ctx)
	if err != nil {
		t.Fatal(err)
	}
	first := md.Brokers[0].ID
	s := muteOf(ctx)
	s.mu.Lock()
	s.aside[md.Brokers[1].ID] = true
	s.mu.Unlock()
	if got := cl.OtherBrokers(ctx, &first, 2); !slices.Equal(got, []int32{md.Brokers[2].ID}) {
		t.Errorf("others %v, want only %d", got, md.Brokers[2].ID)
	}
}

// The other brokers come in order of ID, starting from the one that follows the broker of the reading and wrapping
// round, so that the first asked is not always the same.
func TestOtherBrokersStartAfterTheBrokerOfTheReading(t *testing.T) {
	t.Parallel()
	_, cl := opinionClient(t, 4, kfake.SeedTopics(1, "a"))
	ctx := context.Background()
	md, err := cl.Metadata(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]int32, len(md.Brokers))
	for i, b := range md.Brokers {
		ids[i] = b.ID
	}
	slices.Sort(ids)
	for i, first := range ids {
		var want []int32
		for j := 1; j < len(ids); j++ {
			want = append(want, ids[(i+j)%len(ids)])
		}
		if got := cl.OtherBrokers(ctx, &first, 16); !slices.Equal(got, want) {
			t.Errorf("others than %d: %v, want %v", first, got, want)
		}
	}
	if got := cl.OtherBrokers(ctx, &ids[1], 2); !slices.Equal(got, []int32{ids[2], ids[3]}) {
		t.Errorf("two others than %d: %v", ids[1], got)
	}
}
