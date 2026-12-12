package kafkaclient

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/kversion"

	"koncierge/internal/config"
)

// In a cycle, the lag of the share groups follows the rule of the commits: the coordinator that said
// nothing in an earlier step of the cycle is not asked (it would cost the delay of a step, every cycle,
// as long as the failure lasts), and its groups are said unreadable with that cause. The others are read.
func TestShareLagLeavesOutTheSilentCoordinatorOfTheCycle(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(3), kfake.SeedTopics(2, "a"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	var mu sync.Mutex
	asked := map[int32][]string{} // coordinator -> groups asked of it
	fc.ControlKey(int16(kmsg.DescribeShareGroupOffsets), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.DescribeShareGroupOffsetsResponse)
		mu.Lock()
		defer mu.Unlock()
		for _, g := range req.(*kmsg.DescribeShareGroupOffsetsRequest).Groups {
			asked[fc.CurrentNode()] = append(asked[fc.CurrentNode()], g.GroupID)
			out := kmsg.NewDescribeShareGroupOffsetsResponseGroup()
			out.GroupID = g.GroupID
			out.Topics = append(out.Topics, topic("a", part(0, 0, 4)))
			resp.Groups = append(resp.Groups, out)
		}
		return resp, nil, true
	})
	cl, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)

	groups := []string{"g1", "g2", "g3", "g4", "g5", "g6", "g7", "g8", "g9"}
	find := kmsg.NewPtrFindCoordinatorRequest()
	find.CoordinatorKeys = groups
	resp, err := cl.cl.Request(context.Background(), find)
	if err != nil {
		t.Fatal(err)
	}
	coordinator := map[string]int32{}
	for _, co := range resp.(*kmsg.FindCoordinatorResponse).Coordinators {
		coordinator[co.Key] = co.NodeID
	}
	silent := coordinator[groups[0]]
	var mine, others []string
	for _, g := range groups {
		if coordinator[g] == silent {
			mine = append(mine, g)
		} else {
			others = append(others, g)
		}
	}
	if len(others) == 0 {
		t.Fatalf("every group has the same coordinator: %v", coordinator)
	}

	ctx := Cycle(context.Background())
	setAside(ctx, silent, context.DeadlineExceeded) // an earlier step of the cycle heard nothing of it
	got := cl.ShareLags(ctx, groups)

	mu.Lock()
	askedSilent := slices.Clone(asked[silent])
	mu.Unlock()
	if len(askedSilent) != 0 {
		t.Errorf("the coordinator set aside was asked for %v", askedSilent)
	}
	for _, g := range mine {
		if !errors.Is(got[g].Err, ErrAside) {
			t.Errorf("%s (coordinator %d, set aside): %v, want the cause ErrAside", g, silent, got[g].Err)
		}
	}
	for _, g := range others {
		if got[g].Err != nil || got[g].Topics["a"][0].Lag != 4 {
			t.Errorf("%s: %+v, read from its own coordinator", g, got[g])
		}
	}
	if n := len(slices.Concat(mine, others)); len(got) != n {
		t.Errorf("%d groups answered, %d asked", len(got), n)
	}

	// Outside a cycle nothing is set aside: every coordinator is asked, as ever.
	mu.Lock()
	clear(asked)
	mu.Unlock()
	out := cl.ShareLags(context.Background(), groups)
	mu.Lock()
	defer mu.Unlock()
	if len(asked[silent]) == 0 || out[mine[0]].Err != nil {
		t.Errorf("outside a cycle: %v, %+v", asked, out[mine[0]])
	}
}

// In a cycle too, Kafka 3.9 does not have the request: the groups are unreadable for that, as outside
// a cycle, and a cluster that has it is read.
func TestShareLagInACycleOnKafka39AndOn4(t *testing.T) {
	_, cl := newFakeShare(t, kversion.V3_9_0(), nil)
	got := cl.ShareLags(Cycle(context.Background()), []string{"g1", "g2"})
	for _, g := range []string{"g1", "g2"} {
		if !errors.Is(got[g].Err, ErrShareUnsupported) || len(got[g].Topics) != 0 {
			t.Errorf("3.9, %s: %+v", g, got[g])
		}
	}
	_, cl = newFakeShare(t, nil, map[string]func(*kmsg.DescribeShareGroupOffsetsResponseGroup){
		"g1": func(g *kmsg.DescribeShareGroupOffsetsResponseGroup) {
			g.Topics = append(g.Topics, topic("a", part(0, 3, 509)))
		},
	})
	got = cl.ShareLags(Cycle(context.Background()), []string{"g1", "g2"})
	if p := got["g1"].Topics["a"][0]; got["g1"].Err != nil || p.Lag != 509 || p.Start != 3 {
		t.Errorf("4.x, g1: %+v", got["g1"])
	}
	if got["g2"].Err != nil || len(got["g2"].Topics) != 0 {
		t.Errorf("4.x, g2 has no state: %+v", got["g2"])
	}
}

// A coordinator that is loading in the search, or in the answer, costs the groups one new try in the
// same call, as for the commits, not a cycle without their lag.
func TestShareLagInACycleAsksAgainAMovedCoordinator(t *testing.T) {
	for name, key := range map[string]kmsg.Key{"search": kmsg.FindCoordinator, "answer": kmsg.DescribeShareGroupOffsets} {
		t.Run(name, func(t *testing.T) {
			fc, err := kfake.NewCluster(kfake.NumBrokers(3), kfake.SeedTopics(2, "a"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(fc.Close)
			var mu sync.Mutex
			failedOnce := false
			fc.ControlKey(int16(kmsg.DescribeShareGroupOffsets), func(req kmsg.Request) (kmsg.Response, error, bool) {
				fc.KeepControl()
				mu.Lock()
				defer mu.Unlock()
				resp := req.ResponseKind().(*kmsg.DescribeShareGroupOffsetsResponse)
				fail := key == kmsg.DescribeShareGroupOffsets && !failedOnce
				failedOnce = failedOnce || fail
				for _, g := range req.(*kmsg.DescribeShareGroupOffsetsRequest).Groups {
					out := kmsg.NewDescribeShareGroupOffsetsResponseGroup()
					out.GroupID = g.GroupID
					if fail {
						out.ErrorCode = kerr.CoordinatorLoadInProgress.Code
					} else {
						out.Topics = append(out.Topics, topic("a", part(0, 0, 4)))
					}
					resp.Groups = append(resp.Groups, out)
				}
				return resp, nil, true
			})
			if key == kmsg.FindCoordinator {
				fc.ControlKey(int16(kmsg.FindCoordinator), func(req kmsg.Request) (kmsg.Response, error, bool) {
					mu.Lock()
					defer mu.Unlock()
					if failedOnce {
						return nil, nil, false
					}
					failedOnce = true
					resp := req.ResponseKind().(*kmsg.FindCoordinatorResponse)
					for _, k := range req.(*kmsg.FindCoordinatorRequest).CoordinatorKeys {
						c := kmsg.NewFindCoordinatorResponseCoordinator()
						c.Key, c.ErrorCode = k, kerr.CoordinatorLoadInProgress.Code
						resp.Coordinators = append(resp.Coordinators, c)
					}
					return resp, nil, true
				})
			}
			cl, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(cl.Close)
			groups := []string{"g1", "g2", "g3", "g4"}
			got := cl.ShareLags(Cycle(context.Background()), groups)
			for _, g := range groups {
				if got[g].Err != nil || got[g].Topics["a"][0].Lag != 4 {
					t.Errorf("%s: %+v", g, got[g])
				}
			}
		})
	}
}
