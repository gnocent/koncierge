package kafkaclient

import (
	"context"
	"sync"
	"testing"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
)

// The last stable offset of named partitions is asked in read_committed (isolation level 1) at the end of the log, of
// those partitions alone, and what comes back is theirs.
func TestStableOffsetsOfAskAtReadCommittedForTheNamedPartitionsOnly(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(3, "a"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	var mu sync.Mutex
	asked := map[int32]bool{}
	var isolation []int8
	fc.ControlKey(int16(kmsg.ListOffsets), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.ListOffsetsRequest)
		resp := req.ResponseKind().(*kmsg.ListOffsetsResponse)
		mu.Lock()
		defer mu.Unlock()
		isolation = append(isolation, r.IsolationLevel)
		for _, t := range r.Topics {
			rt := kmsg.NewListOffsetsResponseTopic()
			rt.Topic = t.Topic
			for _, p := range t.Partitions {
				asked[p.Partition] = p.Timestamp == -1
				rp := kmsg.NewListOffsetsResponseTopicPartition()
				rp.Partition = p.Partition
				rp.Offset = 100 + int64(p.Partition)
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
	got, partial, err := cl.StableOffsetsOf(context.Background(), map[string][]int32{"a": {1}})
	if err != nil || len(partial) != 0 {
		t.Fatalf("%v %v", err, partial)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 1 || !asked[1] || len(got["a"]) != 1 || got["a"][1] != 101 {
		t.Errorf("asked %v, got %v", asked, got)
	}
	if len(isolation) == 0 || isolation[0] != 1 {
		t.Errorf("isolation levels %v, want read_committed (1)", isolation)
	}
}
