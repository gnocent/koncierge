package collector

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/series"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// A group refused is one group less, not the members of all of them: the
// principal sees every group by its Describe on the cluster, and may describe
// only some.
func TestRefusedGroupLeavesTheOthers(t *testing.T) {
	fc := newFake(t, kfake.NumBrokers(1), kfake.SeedTopics(1, "t"))
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	src := source.NewKafka(cl, source.KafkaOptions{})
	t.Cleanup(src.Close)
	fc.ControlKey(int16(kmsg.ListGroups), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.ListGroupsResponse)
		for name, kind := range map[string]string{"open": "classic", "secret-a": "classic", "hidden-a": "classic", "fresh": "consumer", "secret-b": "consumer", "hidden-b": "consumer"} {
			g := kmsg.NewListGroupsResponseGroup()
			g.Group, g.ProtocolType, g.GroupState, g.GroupType = name, "consumer", "Stable", kind
			resp.Groups = append(resp.Groups, g)
		}
		return resp, nil, true
	})
	// A real Kafka refuses here, before any description; the oracle is
	// TestSecuredCluster.
	host, port, err := net.SplitHostPort(fc.ListenAddrs()[0])
	if err != nil {
		t.Fatal(err)
	}
	portN, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	fc.ControlKey(int16(kmsg.FindCoordinator), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		find := req.(*kmsg.FindCoordinatorRequest)
		resp := req.ResponseKind().(*kmsg.FindCoordinatorResponse)
		for _, key := range find.CoordinatorKeys {
			c := kmsg.NewFindCoordinatorResponseCoordinator()
			c.Key = key
			if strings.HasPrefix(key, "hidden") {
				c.ErrorCode = kerr.GroupAuthorizationFailed.Code
			} else {
				c.NodeID, c.Host, c.Port = 0, host, int32(portN)
			}
			resp.Coordinators = append(resp.Coordinators, c)
		}
		return resp, nil, true
	})
	fc.ControlKey(int16(kmsg.DescribeGroups), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.DescribeGroupsResponse)
		for _, name := range req.(*kmsg.DescribeGroupsRequest).Groups {
			g := kmsg.NewDescribeGroupsResponseGroup()
			g.Group = name
			if strings.HasPrefix(name, "secret") {
				g.ErrorCode = kerr.GroupAuthorizationFailed.Code
			} else {
				g.State, g.ProtocolType, g.Protocol = "Stable", "consumer", "range"
				m := kmsg.NewDescribeGroupsResponseGroupMember()
				m.MemberID, m.ClientID, m.ClientHost = name+"-1", "client", "/10.0.0.1"
				g.Members = append(g.Members, m)
			}
			resp.Groups = append(resp.Groups, g)
		}
		return resp, nil, true
	})
	fc.ControlKey(int16(kmsg.ConsumerGroupDescribe), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.ConsumerGroupDescribeResponse)
		for _, name := range req.(*kmsg.ConsumerGroupDescribeRequest).Groups {
			g := kmsg.NewConsumerGroupDescribeResponseGroup()
			g.Group = name
			if strings.HasPrefix(name, "secret") {
				g.ErrorCode = kerr.GroupAuthorizationFailed.Code
			} else {
				g.State, g.AssignorName = "Stable", "uniform"
				m := kmsg.NewConsumerGroupDescribeResponseGroupMember()
				m.MemberID, m.ClientID, m.ClientHost = name+"-1", "client", "/10.0.0.2"
				tp := kmsg.NewAssignmentTopicPartition()
				tp.Topic, tp.Partitions = "t", []int32{0}
				m.Assignment.TopicPartitions = append(m.Assignment.TopicPartitions, tp)
				g.Members = append(g.Members, m)
			}
			resp.Groups = append(resp.Groups, g)
		}
		return resp, nil, true
	})

	topo, err := src.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	members := map[string]int{}
	for _, g := range topo.Groups {
		members[g.Name] = len(g.Members)
	}
	want := map[string]int{"open": 1, "fresh": 1, "secret-a": 0, "secret-b": 0, "hidden-a": 0, "hidden-b": 0}
	for name, n := range want {
		if members[name] != n {
			t.Errorf("%s: %d members, want %d", name, members[name], n)
		}
	}
	// The list of the groups is whole: none of them may be taken for gone.
	if topo.GroupsIncomplete {
		t.Errorf("incomplete: %v", topo.Errors)
	}
	joined := strings.Join(topo.Errors, "|")
	if strings.Count(joined, "members: 2 refused") != 2 {
		t.Errorf("one line per reading: %v", topo.Errors)
	}
}

// Blocks whose write failed wait for the next one, and only that write clears
// what was said: a capture written meanwhile knows nothing of the series.
func TestFailedSeriesAreWrittenLater(t *testing.T) {
	fc := newFake(t, kfake.NumBrokers(1), kfake.SeedTopics(1, "t"))
	c, _ := onFake(t, fc, nil)
	ctx := context.Background()
	c.CollectTopology(ctx)

	// Only the file of a coming week is out of reach, captures are still written.
	coming := time.Now().Add(14 * 24 * time.Hour)
	blocked := filepath.Join(c.hist.Dir(), store.WeekOf(coming.UnixMilli()).Key+".db")
	if err := os.Mkdir(blocked, 0o750); err != nil {
		t.Fatal(err)
	}
	start := series.SpanStart(coming.Unix(), spanHour)
	c.bufMu.Lock()
	c.fineEnd.Add("t/0", start, 1)
	c.fineEnd.Add("t/0", start+spanHour, 2) // closes the first slice
	c.bufMu.Unlock()
	c.flush(ctx)
	if h := c.Health(); h.StoreError == "" {
		t.Fatalf("a failed write is not said: %+v", h)
	}
	time.Sleep(5 * time.Millisecond)
	c.CollectTopology(ctx)
	if h := c.Health(); h.StoreError == "" {
		t.Errorf("a capture cleared the failure of the series: %+v", h)
	}

	if err := os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	c.flush(ctx)
	if h := c.Health(); h.StoreError != "" {
		t.Errorf("the write went through: %+v", h)
	}
	blocks, err := c.hist.GetSeries(ctx, KindEnd, "t/0", start, start+spanHour)
	if err != nil {
		t.Fatal(err)
	}
	var starts []int64
	for _, b := range blocks {
		starts = append(starts, b.Start)
	}
	if !slices.Equal(starts, []int64{start, start + spanHour}) {
		t.Errorf("stored %v, want the slices at %d and %d", starts, start, start+spanHour)
	}
}
