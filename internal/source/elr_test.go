package source

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/kversion"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
)

// elrCluster is a kfake cluster of three brokers that holds the topic "orders" (five partitions),
// whose min ISR is one more than the replicas it has: every partition is under it. kfake cannot fix the ELR of a partition: DescribeTopicPartitions is answered here
// from a table, through the real protocol, and the requests are counted. A topic of the denied set
// is refused.
func elrCluster(t *testing.T, v *kversion.Versions, table map[string][]kafkaclient.ELR, denied ...string) (*Kafka, *atomic.Int32) {
	t.Helper()
	fc, err := kfake.NewCluster(kfake.NumBrokers(3), kfake.SeedTopics(5, "orders"), kfake.MaxVersions(v),
		kfake.BrokerConfigs(map[string]string{"min.insync.replicas": "4"}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	var asked atomic.Int32
	fc.ControlKey(int16(kmsg.DescribeTopicPartitions), func(kreq kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		asked.Add(1)
		req := kreq.(*kmsg.DescribeTopicPartitionsRequest)
		resp := req.ResponseKind().(*kmsg.DescribeTopicPartitionsResponse)
		for _, rq := range req.Topics {
			rt := kmsg.NewDescribeTopicPartitionsResponseTopic()
			rt.Topic = kmsg.StringPtr(rq.Topic)
			parts, known := table[rq.Topic]
			switch {
			case slices.Contains(denied, rq.Topic):
				rt.ErrorCode = kerr.TopicAuthorizationFailed.Code
			case !known:
				rt.ErrorCode = kerr.UnknownTopicOrPartition.Code
			}
			for i, p := range parts {
				if rt.ErrorCode != 0 {
					break
				}
				rp := kmsg.NewDescribeTopicPartitionsResponseTopicPartition()
				rp.Partition = int32(i)
				rp.EligibleLeaderReplicas, rp.LastKnownELR = p.ELR, p.LastKnownELR
				rt.Partitions = append(rt.Partitions, rp)
			}
			resp.Topics = append(resp.Topics, rt)
		}
		return resp, nil, true
	})
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return NewKafka(cl, KafkaOptions{}), &asked
}

// mockup is the table of the mockup (kafka4.html, 3): sound, under the min ISR with an ELR,
// offline with one, offline with none but a last known ELR, offline with the ELR of one broker.
var mockup = []kafkaclient.ELR{
	{},
	{ELR: []int32{2}},
	{ELR: []int32{2, 3}},
	{LastKnownELR: []int32{1}},
	{ELR: []int32{3}},
}

// The partitions of a topic under its min ISR carry the ELR that the broker gives, the five cases
// of the mockup; a partition that was asked and holds none has an empty ELR, not nil.
func TestTheTopologyCarriesTheELROfTheDegradedTopics(t *testing.T) {
	k, asked := elrCluster(t, kversion.V4_4_0(), map[string][]kafkaclient.ELR{"orders": mockup})
	ctx := context.Background()
	if _, err := k.Features(ctx); err != nil {
		t.Fatal(err)
	}
	topo, err := k.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tp := topo.Topic("orders")
	if tp == nil || tp.MinISR != 4 || len(tp.Partitions) != 5 {
		t.Fatalf("orders: %+v", tp)
	}
	// The minimum is bounded to the three copies, which the cluster holds in sync: nothing is degraded, nothing is asked.
	if asked.Load() != 0 {
		t.Fatalf("%d requests for a topic that holds its minimum, want none", asked.Load())
	}
	// A broker stops: every partition has one copy less in sync than the three that its minimum needs.
	for i := range tp.Partitions {
		p := &tp.Partitions[i]
		p.ISR = p.ISR[:len(p.ISR)-1]
	}
	k.readELR(ctx, topo)
	for i, p := range tp.Partitions {
		w := mockup[i]
		if !slices.Equal(p.ELR, w.ELR) || !slices.Equal(p.LastKnownELR, w.LastKnownELR) || p.ELR == nil || p.LastKnownELR == nil {
			t.Errorf("partition %d: ELR %v last %v, want %v %v (empty, not nil)", i, p.ELR, p.LastKnownELR, w.ELR, w.LastKnownELR)
		}
	}
	if asked.Load() != 1 {
		t.Errorf("%d requests, want 1", asked.Load())
	}
}

// A topic that the account may not describe is left as it was: nil ELR, not asked, and no error of
// the topology.
func TestARefusedTopicKeepsNoELRAndDoesNotFailTheTopology(t *testing.T) {
	k, _ := elrCluster(t, kversion.V4_4_0(), map[string][]kafkaclient.ELR{"orders": mockup}, "orders")
	ctx := context.Background()
	if _, err := k.Features(ctx); err != nil {
		t.Fatal(err)
	}
	topo, err := k.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range topo.Topic("orders").Partitions {
		if p.ELR != nil || p.LastKnownELR != nil {
			t.Errorf("partition %d of a refused topic: %v %v", p.ID, p.ELR, p.LastKnownELR)
		}
	}
	for _, e := range topo.Errors {
		t.Errorf("the topology says: %s", e)
	}
}

// Without the feature at 1 or more, nothing is asked: on a 3.9 cluster, with the feature at 0
// (a 4.x cluster that did not finalize it), or when the features were never read.
func TestNoELRIsAskedWithoutTheFeature(t *testing.T) {
	table := map[string][]kafkaclient.ELR{"orders": mockup}
	cases := map[string]struct {
		v        *kversion.Versions
		readThem bool
		finalize bool // false: the feature is taken off the features that the source keeps
	}{
		"kafka 3.9":           {kversion.V3_9_0(), true, true},
		"feature at 0":        {kversion.V4_4_0(), true, false},
		"features never read": {kversion.V4_4_0(), false, true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			k, asked := elrCluster(t, c.v, table)
			ctx := context.Background()
			if c.readThem {
				f, err := k.Features(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if !c.finalize {
					// The feature is not finalized: it is not in the list, which is a level of 0.
					delete(f.Levels, ELRFeature)
				}
			}
			topo, err := k.Topology(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if asked.Load() != 0 {
				t.Errorf("%d requests, want none", asked.Load())
			}
			for _, p := range topo.Topic("orders").Partitions {
				if p.ELR != nil || p.LastKnownELR != nil {
					t.Errorf("partition %d: %v %v", p.ID, p.ELR, p.LastKnownELR)
				}
			}
		})
	}
}

// No request either when no partition is degraded.
func TestNoELRIsAskedWhenNoPartitionIsDegraded(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(3), kfake.SeedTopics(3, "orders"), kfake.MaxVersions(kversion.V4_4_0()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	var asked atomic.Int32
	fc.ControlKey(int16(kmsg.DescribeTopicPartitions), func(kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		asked.Add(1)
		return nil, nil, false
	})
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	k := NewKafka(cl, KafkaOptions{})
	ctx := context.Background()
	if _, err := k.Features(ctx); err != nil {
		t.Fatal(err)
	}
	topo, err := k.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !topo.FeatureAtLeast(ELRFeature, 1) || asked.Load() != 0 {
		t.Errorf("feature %v, %d requests, want the feature and none", topo.FeatureAtLeast(ELRFeature, 1), asked.Load())
	}
}

// A partition without a leader, or under the min ISR (one at least), is degraded; one that is
// sound, or at the min ISR, is not.
func TestWhatIsDegraded(t *testing.T) {
	sound := Partition{Leader: 1, ISR: []int32{1, 2, 3}}
	for name, c := range map[string]struct {
		tp   Topic
		want bool
	}{
		"sound":              {Topic{MinISR: 2, Partitions: []Partition{sound}}, false},
		"at the min ISR":     {Topic{MinISR: 2, Partitions: []Partition{{Leader: 1, ISR: []int32{1, 2}}}}, false},
		"under the min ISR":  {Topic{MinISR: 2, Partitions: []Partition{sound, {Leader: 1, ISR: []int32{1}}}}, true},
		"offline":            {Topic{MinISR: 1, Partitions: []Partition{{Leader: -1}}}, true},
		"min ISR unknown":    {Topic{Partitions: []Partition{{Leader: 1, ISR: []int32{1}}}}, false},
		"empty ISR, unknown": {Topic{Partitions: []Partition{{Leader: 1}}}, true},
	} {
		if got := degraded(&c.tp, false); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
