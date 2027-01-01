package kafkaclient

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
)

func fake(t *testing.T) (*kfake.Cluster, *Client) {
	t.Helper()
	fc, err := kfake.NewCluster(kfake.NumBrokers(3), kfake.SeedTopics(2, "a", "b"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	cl, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return fc, cl
}

func TestAlterAssignmentsSaysWhatIsRefused(t *testing.T) {
	fc, cl := fake(t)
	var mu sync.Mutex
	seen := map[int32][]int32{}
	fc.ControlKey(int16(kmsg.AlterPartitionAssignments), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.AlterPartitionAssignmentsRequest)
		resp := req.ResponseKind().(*kmsg.AlterPartitionAssignmentsResponse)
		for _, tp := range r.Topics {
			out := kmsg.NewAlterPartitionAssignmentsResponseTopic()
			out.Topic = tp.Topic
			for _, p := range tp.Partitions {
				mu.Lock()
				seen[p.Partition] = p.Replicas
				mu.Unlock()
				res := kmsg.NewAlterPartitionAssignmentsResponseTopicPartition()
				res.Partition = p.Partition
				if p.Partition == 1 {
					res.ErrorCode = kerr.NoReassignmentInProgress.Code
				}
				out.Partitions = append(out.Partitions, res)
			}
			resp.Topics = append(resp.Topics, out)
		}
		return resp, nil, true
	})
	refused, err := cl.AlterAssignments(context.Background(), []Assignment{
		{Topic: "a", Partition: 0, Replicas: []int32{0, 1}},
		{Topic: "a", Partition: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(seen[0], []int32{0, 1}) {
		t.Errorf("sent %v", seen[0])
	}
	if seen[1] != nil {
		t.Errorf("a cancellation names no replicas: %v", seen[1])
	}
	if len(refused) != 1 || !errors.Is(refused["a"][1], kerr.NoReassignmentInProgress) {
		t.Errorf("refused: %v", refused)
	}
}

func TestElectPreferredNeedsAPartition(t *testing.T) {
	fc, cl := fake(t)
	asked := 0
	fc.ControlKey(int16(kmsg.ElectLeaders), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		asked++
		r := req.(*kmsg.ElectLeadersRequest)
		resp := req.ResponseKind().(*kmsg.ElectLeadersResponse)
		for _, tp := range r.Topics {
			out := kmsg.NewElectLeadersResponseTopic()
			out.Topic = tp.Topic
			for _, id := range tp.Partitions {
				res := kmsg.NewElectLeadersResponseTopicPartition()
				res.Partition = id
				switch id {
				case 0:
					res.ErrorCode = kerr.ElectionNotNeeded.Code
				case 1:
					res.ErrorCode = kerr.PreferredLeaderNotAvailable.Code
				}
				out.Partitions = append(out.Partitions, res)
			}
			resp.Topics = append(resp.Topics, out)
		}
		return resp, nil, true
	})
	ctx := context.Background()
	// An empty set would elect on the whole cluster.
	if out, err := cl.ElectPreferred(ctx, nil); err != nil || len(out) != 0 || asked != 0 {
		t.Errorf("nothing asked: %v, %v, %d requests", out, err, asked)
	}
	out, err := cl.ElectPreferred(ctx, map[string][]int32{"a": {0, 1}})
	if err != nil {
		t.Fatal(err)
	}
	if len(out["a"]) != 1 || !errors.Is(out["a"][1], kerr.PreferredLeaderNotAvailable) {
		t.Errorf("refused: %v", out)
	}
}

func TestThrottleTopicsWritesEachItsOwn(t *testing.T) {
	fc, cl := fake(t)
	got := map[string]map[string]*string{}
	fc.ControlKey(int16(kmsg.IncrementalAlterConfigs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.IncrementalAlterConfigsRequest)
		resp := req.ResponseKind().(*kmsg.IncrementalAlterConfigsResponse)
		for _, res := range r.Resources {
			keys := map[string]*string{}
			for _, c := range res.Configs {
				if c.Op == kmsg.IncrementalAlterConfigOpSet {
					keys[c.Name] = c.Value
				} else {
					keys[c.Name] = nil
				}
			}
			got[res.ResourceName] = keys
			out := kmsg.NewIncrementalAlterConfigsResponseResource()
			out.ResourceName, out.ResourceType = res.ResourceName, res.ResourceType
			switch res.ResourceName {
			case "gone":
				out.ErrorCode = kerr.UnknownTopicOrPartition.Code
			case "denied":
				out.ErrorCode = kerr.TopicAuthorizationFailed.Code
			}
			resp.Resources = append(resp.Resources, out)
		}
		return resp, nil, true
	})
	ctx := context.Background()
	err := cl.ThrottleTopics(ctx, map[string]ThrottledReplicas{"a": {Leader: "0:1,0:2", Follower: "0:3"}, "b": {}})
	if err != nil {
		t.Fatal(err)
	}
	if v := got["a"][LeaderThrottleReplicas]; v == nil || *v != "0:1,0:2" {
		t.Errorf("a: %v", got["a"])
	}
	if v, set := got["b"][FollowerThrottleReplicas]; !set || v != nil {
		t.Errorf("b keeps nothing: %v", got["b"])
	}
	if err := cl.ThrottleTopics(ctx, map[string]ThrottledReplicas{"gone": {Leader: "0:1"}}); err != nil {
		t.Errorf("a topic deleted has nothing to throttle: %v", err)
	}
	err = cl.ThrottleTopics(ctx, map[string]ThrottledReplicas{"denied": {Leader: "0:1"}})
	if err == nil || !strings.Contains(err.Error(), "denied") {
		t.Errorf("a refusal is said: %v", err)
	}
}

// An error of the whole request is no "nothing refused": the partitions it
// names were not elected.
func TestElectPreferredSaysAnErrorOfTheRequest(t *testing.T) {
	fc, cl := fake(t)
	fc.ControlKey(int16(kmsg.ElectLeaders), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.ElectLeadersResponse)
		resp.ErrorCode = kerr.RequestTimedOut.Code
		return resp, nil, true
	})
	out, err := cl.ElectPreferred(context.Background(), map[string][]int32{"a": {0, 1}})
	if !errors.Is(err, kerr.RequestTimedOut) {
		t.Errorf("%v, %v", out, err)
	}
}

// A write of throttles says which topics Kafka refused for good (a missing right: the same
// write is refused again), apart from a failure that a new try may mend; the others are
// written all the same.
func TestThrottleTopicsSaysWhatKafkaRefusedForGood(t *testing.T) {
	fc, cl := fake(t)
	written := map[string]bool{}
	fc.ControlKey(int16(kmsg.IncrementalAlterConfigs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.IncrementalAlterConfigsRequest)
		resp := req.ResponseKind().(*kmsg.IncrementalAlterConfigsResponse)
		for _, res := range r.Resources {
			out := kmsg.NewIncrementalAlterConfigsResponseResource()
			out.ResourceName, out.ResourceType = res.ResourceName, res.ResourceType
			switch res.ResourceName {
			case "denied", "denied-too":
				out.ErrorCode = kerr.TopicAuthorizationFailed.Code
			case "slow":
				out.ErrorCode = kerr.RequestTimedOut.Code
			default:
				written[res.ResourceName] = true
			}
			resp.Resources = append(resp.Resources, out)
		}
		return resp, nil, true
	})
	ctx := context.Background()
	err := cl.ThrottleTopics(ctx, map[string]ThrottledReplicas{"a": {Leader: "0:1"}, "denied": {Leader: "0:1"}, "denied-too": {}})
	var refused *TopicsRefused
	if !errors.As(err, &refused) || err != error(refused) {
		t.Fatalf("a refusal alone is the whole error: %T %v", err, err)
	}
	if len(refused.Topics) != 2 || !errors.Is(refused.Topics["denied"], kerr.TopicAuthorizationFailed) || refused.Topics["a"] != nil {
		t.Errorf("refused: %v", refused.Topics)
	}
	if !written["a"] || written["denied"] {
		t.Errorf("written: %v", written)
	}
	// A failure for now comes with it, apart: the caller tries again.
	err = cl.ThrottleTopics(ctx, map[string]ThrottledReplicas{"denied": {}, "slow": {}})
	if !errors.As(err, &refused) || err == error(refused) || !errors.Is(err, kerr.RequestTimedOut) || len(refused.Topics) != 1 {
		t.Errorf("both: %v", err)
	}
	// A failure for now alone is no refusal.
	err = cl.ThrottleTopics(ctx, map[string]ThrottledReplicas{"slow": {}})
	if errors.As(err, &refused) || !errors.Is(err, kerr.RequestTimedOut) {
		t.Errorf("a failure for now: %v", err)
	}
}

// UNKNOWN_SERVER_ERROR, and a code that this client does not know (which it reads as that one), say
// nothing of whether the write was applied or will be: it is no refusal for good, it is tried again. Taken
// for one, the caller would close its work with the throttle left on the topic, or forget that it wrote it.
func TestThrottleTopicsTakesAnUnknownErrorForAFailureForNow(t *testing.T) {
	fc, cl := fake(t)
	fc.ControlKey(int16(kmsg.IncrementalAlterConfigs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.IncrementalAlterConfigsRequest)
		resp := req.ResponseKind().(*kmsg.IncrementalAlterConfigsResponse)
		for _, res := range r.Resources {
			out := kmsg.NewIncrementalAlterConfigsResponseResource()
			out.ResourceName, out.ResourceType = res.ResourceName, res.ResourceType
			switch res.ResourceName {
			case "denied":
				out.ErrorCode = kerr.TopicAuthorizationFailed.Code
			case "odd":
				out.ErrorCode = kerr.UnknownServerError.Code
			case "new":
				out.ErrorCode = 12345 // a code of a Kafka newer than this client
			}
			resp.Resources = append(resp.Resources, out)
		}
		return resp, nil, true
	})
	ctx := context.Background()
	for _, name := range []string{"odd", "new"} {
		err := cl.ThrottleTopics(ctx, map[string]ThrottledReplicas{name: {Leader: "0:1"}})
		var refused *TopicsRefused
		if errors.As(err, &refused) || !errors.Is(err, kerr.UnknownServerError) || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: a failure for now is expected: %T %v", name, err, err)
		}
	}
	// A refusal for good beside it is still told apart, the topic that failed being the caller's to try again.
	err := cl.ThrottleTopics(ctx, map[string]ThrottledReplicas{"denied": {}, "odd": {}})
	var refused *TopicsRefused
	if !errors.As(err, &refused) || err == error(refused) || !errors.Is(err, kerr.UnknownServerError) {
		t.Fatalf("both: %T %v", err, err)
	}
	if len(refused.Topics) != 1 || !errors.Is(refused.Topics["denied"], kerr.TopicAuthorizationFailed) {
		t.Errorf("refused: %v", refused.Topics)
	}
}

func TestAlterAssignmentsKeepsTheTextOfTheBroker(t *testing.T) {
	fc, cl := fake(t)
	var allow []bool
	var mode string
	fc.ControlKey(int16(kmsg.AlterPartitionAssignments), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.AlterPartitionAssignmentsRequest)
		allow = append(allow, r.AllowReplicationFactorChange)
		resp := req.ResponseKind().(*kmsg.AlterPartitionAssignmentsResponse)
		if mode == "global" {
			resp.ErrorCode = kerr.ClusterAuthorizationFailed.Code
			msg := "Cluster authorization failed."
			resp.ErrorMessage = &msg
			return resp, nil, true
		}
		for _, tp := range r.Topics {
			out := kmsg.NewAlterPartitionAssignmentsResponseTopic()
			out.Topic = tp.Topic
			for _, p := range tp.Partitions {
				res := kmsg.NewAlterPartitionAssignmentsResponseTopicPartition()
				res.Partition = p.Partition
				res.ErrorCode = kerr.InvalidReplicationFactor.Code
				msg := "The replication factor is changed from 3 to 2"
				res.ErrorMessage = &msg
				out.Partitions = append(out.Partitions, res)
			}
			resp.Topics = append(resp.Topics, out)
		}
		return resp, nil, true
	})
	refused, err := cl.AlterAssignments(context.Background(), []Assignment{{Topic: "a", Partition: 0, Replicas: []int32{0}}})
	if err != nil {
		t.Fatal(err)
	}
	var rf *Refusal
	if !errors.As(refused["a"][0], &rf) || rf.Code != "INVALID_REPLICATION_FACTOR" || rf.Text != "The replication factor is changed from 3 to 2" {
		t.Errorf("refusal: %#v", refused["a"][0])
	}
	if !errors.Is(refused["a"][0], kerr.InvalidReplicationFactor) {
		t.Errorf("the refusal must unwrap to kerr: %v", refused["a"][0])
	}
	if _, err := cl.AlterAssignments(context.Background(), []Assignment{{Topic: "a", Partition: 0, Replicas: []int32{0, 1}, FactorChange: true}}); err != nil {
		t.Fatal(err)
	}
	if len(allow) != 2 || allow[0] || !allow[1] {
		t.Errorf("AllowReplicationFactorChange per request: %v (false without a move of factor, true with one)", allow)
	}
	mode = "global"
	_, err = cl.AlterAssignments(context.Background(), []Assignment{{Topic: "a", Partition: 0}})
	if !errors.As(err, &rf) || rf.Code != "CLUSTER_AUTHORIZATION_FAILED" || rf.Text != "Cluster authorization failed." {
		t.Errorf("an error of the whole request must be read: %v", err)
	}
}

// Kafka refusing a broker for good comes broker by broker, with its text; a failure for now apart.
func TestThrottleBrokersSaysWhatKafkaRefusedBrokerByBroker(t *testing.T) {
	fc, cl := fake(t)
	fc.ControlKey(int16(kmsg.IncrementalAlterConfigs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.IncrementalAlterConfigsResponse)
		for _, res := range req.(*kmsg.IncrementalAlterConfigsRequest).Resources {
			out := kmsg.NewIncrementalAlterConfigsResponseResource()
			out.ResourceName, out.ResourceType = res.ResourceName, res.ResourceType
			switch res.ResourceName {
			case "2":
				out.ErrorCode = kerr.ClusterAuthorizationFailed.Code
				msg := "no right"
				out.ErrorMessage = &msg
			case "0":
				out.ErrorCode = kerr.RequestTimedOut.Code
			}
			resp.Resources = append(resp.Resources, out)
		}
		return resp, nil, true
	})
	ctx := context.Background()
	err := cl.ThrottleBrokers(ctx, []int32{1, 2}, 0)
	var refused *BrokersRefused
	if !errors.As(err, &refused) || err != error(refused) || len(refused.Brokers) != 1 || !errors.Is(refused.Brokers[2], kerr.ClusterAuthorizationFailed) {
		t.Fatalf("%T %v", err, err)
	}
	var r *Refusal
	if !errors.As(refused.Brokers[2], &r) || r.Code != "CLUSTER_AUTHORIZATION_FAILED" || r.Text != "no right" {
		t.Errorf("%+v", refused.Brokers[2])
	}
	err = cl.ThrottleBrokers(ctx, []int32{2, 0}, 0)
	if !errors.As(err, &refused) || err == error(refused) || !errors.Is(err, kerr.RequestTimedOut) {
		t.Errorf("both: %v", err)
	}
	if err := cl.ThrottleBrokers(ctx, []int32{0}, 0); errors.As(err, &refused) || !errors.Is(err, kerr.RequestTimedOut) {
		t.Errorf("for now: %v", err)
	}
}

func TestAlterAssignmentsRequestKeepsInterleavedTopics(t *testing.T) {
	var list []Assignment
	for i := int32(0); i < 40; i++ { // many topics: the slice reallocates
		for _, n := range []string{"A", "B", fmt.Sprintf("T%d", i)} {
			list = append(list, Assignment{Topic: n, Partition: i, Replicas: []int32{1}})
		}
	}
	req := alterAssignmentsRequest(list)
	got := map[string]int{}
	for _, tp := range req.Topics {
		got[tp.Topic] += len(tp.Partitions)
	}
	if got["A"] != 40 || got["B"] != 40 || len(req.Topics) != 42 {
		t.Fatalf("partitions lost: A=%d B=%d topics=%d", got["A"], got["B"], len(req.Topics))
	}
	small := alterAssignmentsRequest([]Assignment{{Topic: "A", Partition: 0}, {Topic: "B", Partition: 0}, {Topic: "A", Partition: 1}})
	if len(small.Topics[0].Partitions) != 2 || len(small.Topics[1].Partitions) != 1 {
		t.Fatalf("interleaved: %+v", small.Topics)
	}
}

// A partition that Kafka did not elect says its code and the text of its broker, as a refusal.
func TestElectPreferredKeepsTheCodeAndTheTextOfTheBroker(t *testing.T) {
	fc, cl := fake(t)
	fc.ControlKey(int16(kmsg.ElectLeaders), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.ElectLeadersResponse)
		rt := kmsg.NewElectLeadersResponseTopic()
		rt.Topic = "a"
		for i, code := range []int16{kerr.PreferredLeaderNotAvailable.Code, kerr.ElectionNotNeeded.Code} {
			p := kmsg.NewElectLeadersResponseTopicPartition()
			p.Partition, p.ErrorCode = int32(i), code
			if i == 0 {
				p.ErrorMessage = new("not in sync")
			}
			rt.Partitions = append(rt.Partitions, p)
		}
		resp.Topics = append(resp.Topics, rt)
		return resp, nil, true
	})
	out, err := cl.ElectPreferred(context.Background(), map[string][]int32{"a": {0, 1}})
	var r *Refusal
	if err != nil || len(out["a"]) != 1 || !errors.As(out["a"][0], &r) || r.Code != "PREFERRED_LEADER_NOT_AVAILABLE" || r.Text != "not in sync" {
		t.Errorf("%v %v", out, err)
	}
}

// The delay that Kafka is given to elect follows the context: what is left of it less five seconds, thirty at most, one at least.
func TestElectPreferredAsksKafkaForADelayThatFollowsTheContext(t *testing.T) {
	fc, cl := fake(t)
	var mu sync.Mutex
	var asked []int32
	fc.ControlKey(int16(kmsg.ElectLeaders), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		mu.Lock()
		asked = append(asked, req.(*kmsg.ElectLeadersRequest).TimeoutMillis)
		mu.Unlock()
		return req.ResponseKind().(*kmsg.ElectLeadersResponse), nil, true
	})
	for _, c := range []struct {
		left     time.Duration // 0: no deadline
		min, max int32
	}{{0, 30000, 30000}, {60 * time.Second, 30000, 30000}, {20 * time.Second, 14000, 15000}, {3 * time.Second, 1000, 1000}} {
		ctx := context.Background()
		if c.left > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, c.left)
			defer cancel()
		}
		if _, err := cl.ElectPreferred(ctx, map[string][]int32{"a": {0}}); err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		got := asked[len(asked)-1]
		mu.Unlock()
		if got < c.min || got > c.max {
			t.Errorf("left %v: delay asked %d ms, want %d to %d", c.left, got, c.min, c.max)
		}
	}
}
