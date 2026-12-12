package kafkaclient

import (
	"context"
	"sync"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
)

// answers the largest-timestamp request with a date per partition (-1 for an empty one, an error for 2).
func newestFake(t *testing.T) (*Client, *sync.Mutex, map[int32]int64) {
	t.Helper()
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(4, "a"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	var mu sync.Mutex
	asked := map[int32]int64{}
	fc.ControlKey(int16(kmsg.ListOffsets), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.ListOffsetsRequest)
		resp := req.ResponseKind().(*kmsg.ListOffsetsResponse)
		mu.Lock()
		defer mu.Unlock()
		for _, tp := range r.Topics {
			rt := kmsg.NewListOffsetsResponseTopic()
			rt.Topic = tp.Topic
			for _, p := range tp.Partitions {
				asked[p.Partition] = p.Timestamp
				rp := kmsg.NewListOffsetsResponseTopicPartition()
				rp.Partition = p.Partition
				switch p.Partition {
				case 0:
					rp.Timestamp, rp.Offset = -1, -1
				case 2:
					rp.ErrorCode = kerr.UnknownServerError.Code
				case 3:
					rp.ErrorCode = kerr.TopicAuthorizationFailed.Code
				default:
					rp.Timestamp, rp.Offset = 1_700_000_000_000, 41
				}
				rt.Partitions = append(rt.Partitions, rp)
			}
			resp.Topics = append(resp.Topics, rt)
		}
		return resp, nil, true
	})
	cl, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return cl, &mu, asked
}

func TestNewestOfAsksTheLargestTimestampAndKeepsDateAndPosition(t *testing.T) {
	cl, mu, asked := newestFake(t)
	got, partial, err := cl.NewestOf(context.Background(), map[string][]int32{"a": {0, 1, 2}})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	for p, ts := range asked {
		if ts != -3 {
			t.Errorf("partition %d asked at %d, want -3", p, ts)
		}
	}
	if got["a"][1] != (Newest{At: 1_700_000_000_000, Offset: 41}) {
		t.Errorf("partition 1: %+v", got["a"][1])
	}
	if got["a"][0] != (Newest{At: -1, Offset: -1}) {
		t.Errorf("an empty partition must say -1: %+v", got["a"][0])
	}
	if _, ok := got["a"][2]; ok || len(partial) != 1 {
		t.Errorf("the partition in error is absent and said: %v %v", got["a"], partial)
	}
}

func TestOffsetsOfAnEndStillIgnoreTheTimestamp(t *testing.T) {
	cl, _, _ := newestFake(t)
	got, _, err := cl.offsetsAtLeaders(Cycle(context.Background()), []string{"a"}, -1)
	if err != nil || got["a"][1] != 41 {
		t.Fatalf("%v %v", got, err)
	}
}

func TestNewestOfSaysADeniedPartitionAndLeavesOtherFailuresAbsent(t *testing.T) {
	cl, _, _ := newestFake(t)
	got, _, err := cl.NewestOf(context.Background(), map[string][]int32{"a": {1, 2, 3}})
	if err != nil {
		t.Fatal(err)
	}
	if !got["a"][3].Denied || got["a"][3].At != -1 || got["a"][1].Denied {
		t.Errorf("denied: %+v", got["a"])
	}
	if _, ok := got["a"][2]; ok {
		t.Error("another failure must stay absent")
	}
}

// A topic the account may not describe is refused by the metadata, with no partition: its partitions asked are said denied.
func TestNewestOfSaysTheTopicsRefusedByTheMetadata(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(2, "a"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	fc.ControlKey(int16(kmsg.Metadata), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.MetadataRequest)
		resp := req.ResponseKind().(*kmsg.MetadataResponse)
		for _, tp := range r.Topics {
			rt := kmsg.NewMetadataResponseTopic()
			rt.Topic = tp.Topic
			rt.ErrorCode = kerr.TopicAuthorizationFailed.Code
			resp.Topics = append(resp.Topics, rt)
		}
		return resp, nil, true
	})
	cl, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	got, _, err := cl.NewestOf(context.Background(), map[string][]int32{"locked": {0, 5}})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []int32{0, 5} {
		if n := got["locked"][p]; !n.Denied || n.At != -1 || n.Offset != -1 {
			t.Errorf("partition %d: %+v", p, n)
		}
	}
}

// ApiVersions is asked once an hour, not at each slice: the instant of the answer is not moved by the next slice.
func TestNewestOfAsksTheVersionsOnce(t *testing.T) {
	cl, _, _ := newestFake(t)
	parts := map[string][]int32{"a": {1}}
	if _, _, err := cl.NewestOf(context.Background(), parts); err != nil {
		t.Fatal(err)
	}
	first := cl.newestOK.Load()
	if first == 0 {
		t.Fatal("the answer about the versions is not kept")
	}
	if _, _, err := cl.NewestOf(context.Background(), parts); err != nil {
		t.Fatal(err)
	}
	if cl.newestOK.Load() != first {
		t.Error("the versions were asked again")
	}
}
