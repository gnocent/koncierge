package kafkaclient

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/kversion"

	"koncierge/internal/config"
)

// elrFake answers DescribeTopicPartitions from a table, as a Kafka 4.4 broker does: topics named
// in the request, a cursor of (topic, partition), at most 2,000 partitions an answer, an error for
// a topic that may not be described. kfake knows the request but has no ELR to give, so the answer
// is written here and goes through the real protocol. It counts the requests.
func elrFake(fc *kfake.Cluster, table map[string]map[int32]ELR, denied map[string]bool) *atomic.Int32 {
	var n atomic.Int32
	fc.ControlKey(int16(kmsg.DescribeTopicPartitions), func(kreq kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		n.Add(1)
		req := kreq.(*kmsg.DescribeTopicPartitionsRequest)
		resp := req.ResponseKind().(*kmsg.DescribeTopicPartitionsResponse)
		names := make([]string, 0, len(req.Topics))
		for _, t := range req.Topics {
			names = append(names, t.Topic)
		}
		sort.Strings(names)
		budget := min(int(req.ResponsePartitionLimit), 2000)
		for _, name := range names {
			if req.Cursor != nil && name < req.Cursor.Topic {
				continue
			}
			rt := kmsg.NewDescribeTopicPartitionsResponseTopic()
			rt.Topic = kmsg.StringPtr(name)
			if denied[name] {
				rt.ErrorCode = kerr.TopicAuthorizationFailed.Code
				resp.Topics = append(resp.Topics, rt)
				continue
			}
			parts, ok := table[name]
			if !ok {
				rt.ErrorCode = kerr.UnknownTopicOrPartition.Code
				resp.Topics = append(resp.Topics, rt)
				continue
			}
			ids := make([]int32, 0, len(parts))
			for id := range parts {
				ids = append(ids, id)
			}
			slices.Sort(ids)
			for _, id := range ids {
				if req.Cursor != nil && name == req.Cursor.Topic && id < req.Cursor.Partition {
					continue
				}
				if budget == 0 {
					next := kmsg.NewDescribeTopicPartitionsResponseNextCursor()
					next.Topic, next.Partition = name, id
					resp.NextCursor = &next
					resp.Topics = append(resp.Topics, rt)
					return resp, nil, true
				}
				budget--
				rp := kmsg.NewDescribeTopicPartitionsResponseTopicPartition()
				rp.Partition = id
				rp.EligibleLeaderReplicas = parts[id].ELR
				rp.LastKnownELR = parts[id].LastKnownELR
				rt.Partitions = append(rt.Partitions, rp)
			}
			resp.Topics = append(resp.Topics, rt)
		}
		return resp, nil, true
	})
	return &n
}

// The five partitions of the mockup (kafka4.html, 3): sound, under the min ISR with an ELR,
// offline with an ELR, offline with none but a last known ELR, offline with the ELR of one broker.
func TestEligibleReplicasOfTheFivePartitionsOfTheMockup(t *testing.T) {
	t.Parallel()
	fc, cl := featuresClient(t, kversion.V4_4_0())
	n := elrFake(fc, map[string]map[int32]ELR{"prod.paiements.ordres-v2": {
		0: {},
		1: {ELR: []int32{2}},
		2: {ELR: []int32{2, 3}},
		3: {LastKnownELR: []int32{1}},
		4: {ELR: []int32{3}},
	}}, nil)
	got, err := cl.EligibleReplicas(context.Background(), []string{"prod.paiements.ordres-v2"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[int32]ELR{
		0: {ELR: []int32{}, LastKnownELR: []int32{}},
		1: {ELR: []int32{2}, LastKnownELR: []int32{}},
		2: {ELR: []int32{2, 3}, LastKnownELR: []int32{}},
		3: {ELR: []int32{}, LastKnownELR: []int32{1}},
		4: {ELR: []int32{3}, LastKnownELR: []int32{}},
	}
	by := got["prod.paiements.ordres-v2"]
	if len(by) != len(want) {
		t.Fatalf("%d partitions read, want %d: %+v", len(by), len(want), by)
	}
	for id, w := range want {
		g := by[id]
		if !slices.Equal(g.ELR, w.ELR) || !slices.Equal(g.LastKnownELR, w.LastKnownELR) || g.ELR == nil || g.LastKnownELR == nil {
			t.Errorf("partition %d: %+v, want %+v (empty, never nil, once read)", id, g, w)
		}
	}
	if n.Load() != 1 {
		t.Errorf("%d requests, want 1", n.Load())
	}
}

// A topic that the account may not describe, or that is gone, is absent from the answer: the
// others come, and no error is raised.
func TestEligibleReplicasLeavesOutARefusedTopic(t *testing.T) {
	t.Parallel()
	fc, cl := featuresClient(t, kversion.V4_4_0())
	elrFake(fc, map[string]map[int32]ELR{
		"open":   {0: {ELR: []int32{1}}},
		"secret": {0: {ELR: []int32{2}}},
	}, map[string]bool{"secret": true})
	got, err := cl.EligibleReplicas(context.Background(), []string{"open", "secret", "gone"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got["secret"]; ok {
		t.Errorf("a refused topic is in the answer: %+v", got["secret"])
	}
	if _, ok := got["gone"]; ok {
		t.Errorf("an unknown topic is in the answer: %+v", got["gone"])
	}
	if o := got["open"][0]; !slices.Equal(o.ELR, []int32{1}) {
		t.Errorf("the topic that was allowed: %+v", got)
	}
}

// More than 2,000 partitions come in several pages, followed by the cursor to the end, with the
// partitions of one topic split across two pages.
func TestEligibleReplicasFollowsTheCursorPastTwoThousandPartitions(t *testing.T) {
	t.Parallel()
	fc, cl := featuresClient(t, kversion.V4_4_0())
	table := map[string]map[int32]ELR{"a": {}, "b": {}}
	for i := range int32(1500) {
		table["a"][i] = ELR{ELR: []int32{i % 3}}
		table["b"][i] = ELR{LastKnownELR: []int32{i % 3}}
	}
	n := elrFake(fc, table, nil)
	got, err := cl.EligibleReplicas(context.Background(), []string{"b", "a"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got["a"]) != 1500 || len(got["b"]) != 1500 {
		t.Fatalf("%d and %d partitions read, want 1500 each", len(got["a"]), len(got["b"]))
	}
	if g := got["b"][1499]; !slices.Equal(g.LastKnownELR, []int32{1499 % 3}) {
		t.Errorf("last partition of the last page: %+v", g)
	}
	if n.Load() != 2 {
		t.Errorf("%d requests for 3,000 partitions, want 2", n.Load())
	}
}

// The real answer of kfake, which pages by 2,000 too, is followed to the end as well: every
// partition is there, with no ELR (kfake has none to give).
func TestEligibleReplicasAgainstThePagingOfKfake(t *testing.T) {
	t.Parallel()
	fc, err := kfake.NewCluster(kfake.NumBrokers(3), kfake.SeedTopics(2002, "big"), kfake.MaxVersions(kversion.V4_4_0()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	cl := newFeaturesClient(t, fc)
	got, err := cl.EligibleReplicas(context.Background(), []string{"big"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got["big"]) != 2002 {
		t.Errorf("%d partitions read, want 2002", len(got["big"]))
	}
}

// A page that is lost ends the reading with an error that says so, and what the first pages gave
// comes back with it.
func TestEligibleReplicasKeepsWhatEarlierPagesGave(t *testing.T) {
	t.Parallel()
	fc, cl := featuresClient(t, kversion.V4_4_0())
	table := map[string]map[int32]ELR{"a": {}}
	for i := range int32(2500) {
		table["a"][i] = ELR{ELR: []int32{1}}
	}
	var calls atomic.Int32
	fc.ControlKey(int16(kmsg.DescribeTopicPartitions), func(kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		if calls.Add(1) == 2 {
			return nil, errors.New("lost"), true
		}
		return nil, nil, false
	})
	elrFake(fc, table, nil)
	got, err := cl.EligibleReplicas(context.Background(), []string{"a"})
	if err == nil || !strings.Contains(err.Error(), "describe topic partitions") {
		t.Fatalf("error %v, want one that names the request", err)
	}
	if len(got["a"]) != 2000 {
		t.Errorf("%d partitions kept, want the 2000 of the first page", len(got["a"]))
	}
}

// A broker whose cursor does not move would be asked for ever: it is an error.
func TestEligibleReplicasStopsOnACursorThatDoesNotMove(t *testing.T) {
	t.Parallel()
	fc, cl := featuresClient(t, kversion.V4_4_0())
	fc.ControlKey(int16(kmsg.DescribeTopicPartitions), func(kreq kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := kreq.(*kmsg.DescribeTopicPartitionsRequest).ResponseKind().(*kmsg.DescribeTopicPartitionsResponse)
		next := kmsg.NewDescribeTopicPartitionsResponseNextCursor()
		next.Topic, next.Partition = "a", 7
		resp.NextCursor = &next
		return resp, nil, true
	})
	if _, err := cl.EligibleReplicas(context.Background(), []string{"a"}); err == nil || !strings.Contains(err.Error(), "cursor") {
		t.Fatalf("error %v, want the cursor that does not move", err)
	}
}

// No topic, no request.
func TestEligibleReplicasOfNoTopicAsksNothing(t *testing.T) {
	t.Parallel()
	fc, cl := featuresClient(t, kversion.V4_4_0())
	n := elrFake(fc, nil, nil)
	got, err := cl.EligibleReplicas(context.Background(), nil)
	if err != nil || len(got) != 0 || n.Load() != 0 {
		t.Errorf("%+v, %v, %d requests", got, err, n.Load())
	}
}

// newFeaturesClient connects a client to a cluster that the test made.
func newFeaturesClient(t *testing.T, fc *kfake.Cluster) *Client {
	t.Helper()
	cl, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return cl
}
