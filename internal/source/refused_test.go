package source

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
)

// A group that a broker refuses is asked for once an hour, not at each cycle (each question is a line in the log of the broker), but it
// stays counted in the errors of the topology between two askings, so that the health of Koncierge keeps saying "refused"; "recheck now"
// makes the next cycle ask again.
func TestARefusedGroupIsAskedForOnceAnHourAndStaysCounted(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "events"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	var refusedAsked, okAsked atomic.Int32
	fc.ControlKey(int16(kmsg.ListGroups), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.ListGroupsResponse)
		for _, name := range []string{"open", "closed"} {
			g := kmsg.NewListGroupsResponseGroup()
			g.Group, g.GroupState = name, "Empty"
			resp.Groups = append(resp.Groups, g)
		}
		return resp, nil, true
	})
	fc.ControlKey(int16(kmsg.DescribeGroups), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.DescribeGroupsResponse)
		for _, name := range req.(*kmsg.DescribeGroupsRequest).Groups {
			g := kmsg.NewDescribeGroupsResponseGroup()
			g.Group, g.State = name, "Empty"
			if name == "closed" {
				refusedAsked.Add(1)
				g.ErrorCode = kerr.GroupAuthorizationFailed.Code
			} else {
				okAsked.Add(1)
			}
			resp.Groups = append(resp.Groups, g)
		}
		return resp, nil, true
	})
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	clk := clock.NewManual(time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC))
	k := NewKafka(cl, KafkaOptions{Clock: clk})
	t.Cleanup(k.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	read := func() *Topology {
		t.Helper()
		topo, err := k.Topology(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return topo
	}
	counted := func(topo *Topology) bool {
		for _, l := range topo.Errors {
			if strings.HasPrefix(l, "members: 1 refused: GROUP_AUTHORIZATION_FAILED") {
				return true
			}
		}
		return false
	}
	for i := 0; i < 3; i++ {
		if topo := read(); !counted(topo) {
			t.Fatalf("reading %d: the refusal is counted in %v", i, topo.Errors)
		}
		clk.Advance(15 * time.Second)
	}
	if refusedAsked.Load() != 1 || okAsked.Load() != 3 {
		t.Errorf("the refused group was asked %d times in 3 cycles, the open one %d", refusedAsked.Load(), okAsked.Load())
	}
	clk.Advance(time.Hour)
	if topo := read(); !counted(topo) || refusedAsked.Load() != 2 {
		t.Errorf("an hour later it is asked again: %d, %v", refusedAsked.Load(), topo.Errors)
	}
	k.RecheckRefused()
	if topo := read(); !counted(topo) || refusedAsked.Load() != 3 {
		t.Errorf("after the recheck it is asked at once: %d, %v", refusedAsked.Load(), topo.Errors)
	}
}

// What a broker refused is not forgotten for a failure that is not a refusal: a coordinator that moves is asked again at the next cycle.
func TestOnlyARefusalByTheACLsIsRemembered(t *testing.T) {
	var m refusedMemo
	now := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	m.note(kindGroup, authorizationRefused(map[string]error{"a": kerr.GroupAuthorizationFailed, "b": kerr.NotCoordinator, "c": nil}), now)
	if _, ok := m.held(kindGroup, "a", now.Add(59*time.Minute)); !ok {
		t.Error("a refusal is held for the hour")
	}
	if _, ok := m.held(kindGroup, "a", now.Add(time.Hour)); ok {
		t.Error("and not beyond")
	}
	for _, n := range []string{"b", "c"} {
		if _, ok := m.held(kindGroup, n, now); ok {
			t.Errorf("%s was not refused by the ACLs", n)
		}
	}
	m.note(kindTopic, map[string]error{"t": kerr.TopicAuthorizationFailed}, now)
	m.unnote(kindTopic, "t")
	if _, ok := m.held(kindTopic, "t", now); ok {
		t.Error("a topic that is listed again is not held")
	}
}
