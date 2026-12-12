package source

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/kversion"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
)

// shareLagCluster is a fake cluster that lists the groups it is given by type, and answers
// DescribeShareGroupOffsets with what the test says; asked counts those requests.
func shareLagCluster(t *testing.T, versions *kversion.Versions, groups map[string]string, answer func(name string, g *kmsg.DescribeShareGroupOffsetsResponseGroup)) (*Kafka, *atomic.Int32) {
	t.Helper()
	opts := []kfake.Opt{kfake.NumBrokers(1), kfake.SeedTopics(3, "events")}
	if versions != nil {
		opts = append(opts, kfake.MaxVersions(versions))
	}
	fc, err := kfake.NewCluster(opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	fc.ControlKey(int16(kmsg.ListGroups), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.ListGroupsResponse)
		for name, kind := range groups {
			g := kmsg.NewListGroupsResponseGroup()
			g.Group, g.GroupState, g.GroupType = name, "Empty", kind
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
			g.Group, g.State, g.ProtocolType = name, "Empty", "consumer"
			resp.Groups = append(resp.Groups, g)
		}
		return resp, nil, true
	})
	fc.ControlKey(int16(kmsg.ShareGroupDescribe), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.ShareGroupDescribeResponse)
		for _, name := range req.(*kmsg.ShareGroupDescribeRequest).GroupIDs {
			g := kmsg.NewShareGroupDescribeResponseGroup()
			g.GroupID, g.GroupState = name, "Empty"
			resp.Groups = append(resp.Groups, g)
		}
		return resp, nil, true
	})
	var asked atomic.Int32
	fc.ControlKey(int16(kmsg.DescribeShareGroupOffsets), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		asked.Add(1)
		resp := req.ResponseKind().(*kmsg.DescribeShareGroupOffsetsResponse)
		for _, rg := range req.(*kmsg.DescribeShareGroupOffsetsRequest).Groups {
			g := kmsg.NewDescribeShareGroupOffsetsResponseGroup()
			g.GroupID = rg.GroupID
			answer(rg.GroupID, &g)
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
	return k, &asked
}

// The lag of a share group is the Lag of the broker, with its topics read in the answer, in the
// sample next to the commits, which do not hold it; an unreadable one says why.
func TestOffsetsGiveTheLagOfTheShareGroups(t *testing.T) {
	k, asked := shareLagCluster(t, nil, map[string]string{"classic-grp": "classic", "share-empty": "share", "share-denied": "share"},
		func(name string, g *kmsg.DescribeShareGroupOffsetsResponseGroup) {
			switch name {
			case "share-empty":
				for _, p := range []int32{0, 1} {
					tp := kmsg.NewDescribeShareGroupOffsetsResponseGroupTopicPartition()
					tp.Partition, tp.StartOffset, tp.Lag = p, 3, 509+int64(p)
					if len(g.Topics) == 0 {
						g.Topics = append(g.Topics, kmsg.NewDescribeShareGroupOffsetsResponseGroupTopic())
						g.Topics[0].Topic = "events"
					}
					g.Topics[0].Partitions = append(g.Topics[0].Partitions, tp)
				}
			case "share-denied":
				g.ErrorCode = kerr.GroupAuthorizationFailed.Code
			default:
				t.Errorf("the lag of %s was asked: it is no share group", name)
			}
		})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	topo, err := k.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s, err := k.Offsets(ctx, topo.Readable(), topo.GroupNames())
	if err != nil {
		t.Fatal(err)
	}
	empty := s.Share["share-empty"]
	if empty.Unreadable != "" || len(empty.Topics["events"]) != 2 || empty.Topics["events"][0] != (SharePartition{Start: 3, Lag: 509}) || empty.Topics["events"][1].Lag != 510 {
		t.Errorf("share-empty: %+v", empty)
	}
	if denied := s.Share["share-denied"]; denied.Unreadable == "" || len(denied.Topics) != 0 {
		t.Errorf("share-denied: %+v", denied)
	}
	if _, ok := s.Share["classic-grp"]; ok {
		t.Error("a classic group has no share lag")
	}
	if _, ok := s.Commits["share-empty"]; ok && len(s.Commits["share-empty"]) > 0 {
		t.Errorf("a share group has no commit: %+v", s.Commits["share-empty"])
	}
	if asked.Load() != 1 {
		t.Errorf("%d requests for the lag of the share groups, want 1", asked.Load())
	}
}

// On a cluster that has no share group, or no such request (Kafka 3.9), no request more is sent
// and nothing is added to the sample.
func TestOffsetsWithoutShareGroupSendNothingMore(t *testing.T) {
	for name, versions := range map[string]*kversion.Versions{"4.x": nil, "3.9": kversion.V3_9_0()} {
		t.Run(name, func(t *testing.T) {
			k, asked := shareLagCluster(t, versions, map[string]string{"classic-grp": "classic", "old": ""},
				func(string, *kmsg.DescribeShareGroupOffsetsResponseGroup) { t.Error("asked") })
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			topo, err := k.Topology(ctx)
			if err != nil {
				t.Fatal(err)
			}
			s, err := k.Offsets(ctx, topo.Readable(), topo.GroupNames())
			if err != nil {
				t.Fatal(err)
			}
			if s.Share != nil || asked.Load() != 0 {
				t.Errorf("share %+v, %d requests", s.Share, asked.Load())
			}
		})
	}
}

// Asked for share groups on a broker that does not have the request, a group is unreadable with
// that cause: not 0, and not an error of the reading.
func TestOffsetsShareGroupOnABrokerWithoutTheRequest(t *testing.T) {
	k, _ := shareLagCluster(t, kversion.V3_9_0(), map[string]string{"s": "share"}, func(string, *kmsg.DescribeShareGroupOffsetsResponseGroup) {})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	topo, err := k.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s, err := k.Offsets(ctx, topo.Readable(), topo.GroupNames())
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Share["s"]; got.Unreadable == "" || len(got.Topics) != 0 {
		t.Errorf("s: %+v", got)
	}
	for _, e := range s.Errors {
		t.Errorf("an error of the reading: %q", e)
	}
}
