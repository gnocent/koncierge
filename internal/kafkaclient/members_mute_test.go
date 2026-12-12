package kafkaclient

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
)

// In a cycle, the members of the groups (T3.2) are asked of the coordinators that ListGroups gave, the way those of the share
// groups are: a coordinator that said nothing in an earlier step of the cycle is not asked (franz-go would look for the
// coordinators on any broker, that one included, and wait a step for it), and its groups are said unread with that cause.
func TestMembersInACycleLeaveOutTheSilentCoordinatorOfTheCycle(t *testing.T) {
	for _, kind := range []struct {
		name string
		key  kmsg.Key
		// answer sets the control of the fake and gives what the client asks, in a cycle and outside.
		call func(cl *Client, ctx context.Context, groups map[string]int32) (map[string]GroupView, map[string]error, error)
	}{
		{"classic", kmsg.DescribeGroups, (*Client).MembersAt},
		{"consumer", kmsg.ConsumerGroupDescribe, (*Client).ConsumerMembersAt},
	} {
		t.Run(kind.name, func(t *testing.T) {
			fc, err := kfake.NewCluster(kfake.NumBrokers(3), kfake.SeedTopics(2, "a"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(fc.Close)
			var mu sync.Mutex
			asked := map[int32][]string{} // coordinator -> groups asked of it
			note := func(group string) {
				mu.Lock()
				defer mu.Unlock()
				asked[fc.CurrentNode()] = append(asked[fc.CurrentNode()], group)
			}
			fc.ControlKey(int16(kind.key), func(req kmsg.Request) (kmsg.Response, error, bool) {
				fc.KeepControl()
				switch r := req.(type) {
				case *kmsg.DescribeGroupsRequest:
					resp := r.ResponseKind().(*kmsg.DescribeGroupsResponse)
					for _, name := range r.Groups {
						note(name)
						g := kmsg.NewDescribeGroupsResponseGroup()
						g.Group, g.State, g.ProtocolType = name, "Stable", "consumer"
						resp.Groups = append(resp.Groups, g)
					}
					return resp, nil, true
				case *kmsg.ConsumerGroupDescribeRequest:
					resp := r.ResponseKind().(*kmsg.ConsumerGroupDescribeResponse)
					for _, name := range r.Groups {
						note(name)
						g := kmsg.NewConsumerGroupDescribeResponseGroup()
						g.Group, g.State = name, "Stable"
						resp.Groups = append(resp.Groups, g)
					}
					return resp, nil, true
				}
				return nil, nil, false
			})
			cl, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(cl.Close)

			var names []string
			for i := 1; i <= 9; i++ {
				names = append(names, fmt.Sprintf("g%d", i))
			}
			find := kmsg.NewPtrFindCoordinatorRequest()
			find.CoordinatorKeys = names
			resp, err := cl.cl.Request(context.Background(), find)
			if err != nil {
				t.Fatal(err)
			}
			coordinator := map[string]int32{}
			for _, co := range resp.(*kmsg.FindCoordinatorResponse).Coordinators {
				coordinator[co.Key] = co.NodeID
			}
			silent := coordinator[names[0]]
			var mine, others []string
			for _, g := range names {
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
			got, errs, err := kind.call(cl, ctx, coordinator)
			if err != nil {
				t.Fatalf("err %v", err)
			}
			mu.Lock()
			askedSilent := slices.Clone(asked[silent])
			mu.Unlock()
			if len(askedSilent) != 0 {
				t.Errorf("the coordinator set aside was asked for %v", askedSilent)
			}
			for _, g := range mine {
				if !errors.Is(errs[g], ErrAside) {
					t.Errorf("%s (coordinator %d, set aside): %v, want the cause ErrAside", g, silent, errs[g])
				}
				if _, ok := got[g]; ok {
					t.Errorf("%s was read from a coordinator set aside", g)
				}
			}
			for _, g := range others {
				if v, ok := got[g]; !ok || v.Coordinator != coordinator[g] || errs[g] != nil {
					t.Errorf("%s: %+v, %v; want it read from its coordinator %d", g, v, errs[g], coordinator[g])
				}
			}

			// A cycle that sets every coordinator aside asks none, and says every group unread.
			all := Cycle(context.Background())
			for _, id := range coordinator {
				setAside(all, id, context.DeadlineExceeded)
			}
			mu.Lock()
			clear(asked)
			mu.Unlock()
			got, errs, err = kind.call(cl, all, coordinator)
			mu.Lock()
			n := len(asked)
			mu.Unlock()
			if err != nil || n != 0 || len(got) != 0 || len(errs) != len(names) {
				t.Errorf("every coordinator set aside: %d asked, %d read, %d unread, err %v", n, len(got), len(errs), err)
			}

			// Outside a cycle nothing is set aside: every coordinator is asked, as ever.
			mu.Lock()
			clear(asked)
			mu.Unlock()
			got, errs, err = kind.call(cl, context.Background(), coordinator)
			mu.Lock()
			defer mu.Unlock()
			if err != nil || len(errs) != 0 || len(got) != len(names) || len(asked[silent]) == 0 {
				t.Errorf("outside a cycle: %d read, %v unread, %v asked, err %v", len(got), errs, asked, err)
			}
		})
	}
}
