package source

import (
	"context"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
)

// The capture of a group of the consumer protocol (KIP-848) carries its epoch and its state, which
// the diagnosis reads to see it rebalance; a classic group has no epoch.
func TestTheCaptureOfAConsumerGroupCarriesItsEpoch(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "events"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	fc.ControlKey(int16(kmsg.ListGroups), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.ListGroupsResponse)
		for name, kind := range map[string]string{"new-proto": "consumer", "old-proto": "classic"} {
			g := kmsg.NewListGroupsResponseGroup()
			g.Group, g.GroupState, g.GroupType = name, "Stable", kind
			if kind == "classic" {
				g.ProtocolType = "consumer"
			}
			resp.Groups = append(resp.Groups, g)
		}
		return resp, nil, true
	})
	fc.ControlKey(int16(kmsg.DescribeGroups), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.DescribeGroupsResponse)
		for _, name := range req.(*kmsg.DescribeGroupsRequest).Groups {
			g := kmsg.NewDescribeGroupsResponseGroup()
			g.Group, g.State, g.ProtocolType, g.Protocol = name, "Stable", "consumer", "range"
			resp.Groups = append(resp.Groups, g)
		}
		return resp, nil, true
	})
	fc.ControlKey(int16(kmsg.ConsumerGroupDescribe), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.ConsumerGroupDescribeResponse)
		for _, name := range req.(*kmsg.ConsumerGroupDescribeRequest).Groups {
			g := kmsg.NewConsumerGroupDescribeResponseGroup()
			g.Group, g.State, g.Epoch, g.AssignorName = name, "Assigning", 23, "uniform"
			resp.Groups = append(resp.Groups, g)
		}
		return resp, nil, true
	})
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	k := NewKafka(cl, KafkaOptions{})
	t.Cleanup(k.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	topo, err := k.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if g := topo.Group("new-proto"); g == nil || g.Epoch != 23 || g.State != "Assigning" {
		t.Errorf("consumer group: %+v, want epoch 23 and state Assigning", g)
	}
	if g := topo.Group("old-proto"); g == nil || g.Epoch != 0 {
		t.Errorf("classic group: %+v, want no epoch", g)
	}
}
