package kafkaclient

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// The keys of a throttle, as kafka-reassign-partitions.sh sets them: a rate on
// the brokers, and on each topic the replicas it applies to.
const (
	LeaderThrottleRate       = "leader.replication.throttled.rate"
	FollowerThrottleRate     = "follower.replication.throttled.rate"
	LeaderThrottleReplicas   = "leader.replication.throttled.replicas"
	FollowerThrottleReplicas = "follower.replication.throttled.replicas"
)

// throttleBatch bounds the topics of a request of throttles.
const throttleBatch = 1000

// Assignment is where the replicas of a partition go; none cancels its move.
// FactorChange says that the move may change the replication factor (a job of
// replication): a request with no such move forbids it, where Kafka (4.1 and
// later) refuses the partition by itself.
type Assignment struct {
	Topic        string
	Partition    int32
	Replicas     []int32
	FactorChange bool
}

// alterAssignmentsRequest groups the assignments by topic. The topics are
// found by index: a pointer into req.Topics would go stale at the next append.
func alterAssignmentsRequest(list []Assignment) *kmsg.AlterPartitionAssignmentsRequest {
	req := kmsg.NewPtrAlterPartitionAssignmentsRequest()
	req.AllowReplicationFactorChange = false // the default of kmsg is true
	index := map[string]int{}
	for _, a := range list {
		i, ok := index[a.Topic]
		if !ok {
			rt := kmsg.NewAlterPartitionAssignmentsRequestTopic()
			rt.Topic = a.Topic
			req.Topics = append(req.Topics, rt)
			i = len(req.Topics) - 1
			index[a.Topic] = i
		}
		p := kmsg.NewAlterPartitionAssignmentsRequestTopicPartition()
		p.Partition, p.Replicas = a.Partition, a.Replicas
		req.Topics[i].Partitions = append(req.Topics[i].Partitions, p)
		req.AllowReplicationFactorChange = req.AllowReplicationFactorChange || a.FactorChange
	}
	return req
}

// AlterAssignments starts or cancels moves. What Kafka refuses comes back by
// topic and partition, as *Refusal (the code and the text of the broker); err
// says that nothing was taken. The request is raw: kadm drops the message of
// the broker and the error of the whole request.
func (c *Client) AlterAssignments(ctx context.Context, list []Assignment) (map[string]map[int32]error, error) {
	req := alterAssignmentsRequest(list)
	resp, err := req.RequestWith(ctx, c.cl)
	if err != nil {
		return nil, err
	}
	if r := NewRefusal(resp.ErrorCode, resp.ErrorMessage); r != nil {
		return nil, r
	}
	out := map[string]map[int32]error{}
	for _, t := range resp.Topics {
		for _, p := range t.Partitions {
			if r := NewRefusal(p.ErrorCode, p.ErrorMessage); r != nil {
				if out[t.Topic] == nil {
					out[t.Topic] = map[int32]error{}
				}
				out[t.Topic][p.Partition] = r
			}
		}
	}
	return out, nil
}

// electTimeout is the delay that Kafka is given to elect: what is left of the context less five seconds, to hear its
// answer before the context ends, thirty seconds at most (Kafka's own is 60) and one at least.
func electTimeout(ctx context.Context) int32 {
	d := 30 * time.Second
	if dl, ok := ctx.Deadline(); ok {
		d = min(d, time.Until(dl)-5*time.Second)
	}
	return int32(max(d, time.Second).Milliseconds())
}

// ElectPreferred gives the partitions back to their first replica. One that
// has it already is no failure. The request is raw: kadm says of an error of
// the whole request only a refusal of rights, and a controller that answers
// NOT_CONTROLLER or a timeout would read as nothing refused.
func (c *Client) ElectPreferred(ctx context.Context, parts map[string][]int32) (map[string]map[int32]error, error) {
	out := map[string]map[int32]error{}
	if len(parts) == 0 { // an empty set would mean every partition
		return out, nil
	}
	req := kmsg.NewPtrElectLeadersRequest()
	req.ElectionType = int8(kadm.ElectPreferredReplica)
	req.TimeoutMillis = electTimeout(ctx)
	for _, topic := range slices.Sorted(maps.Keys(parts)) {
		t := kmsg.NewElectLeadersRequestTopic()
		t.Topic, t.Partitions = topic, parts[topic]
		req.Topics = append(req.Topics, t)
	}
	resp, err := req.RequestWith(ctx, c.cl)
	if err != nil {
		return nil, err
	}
	// A refusal keeps the code and the text of the broker, to say what was refused and why.
	if r := NewRefusal(resp.ErrorCode, nil); r != nil {
		return nil, r
	}
	for _, t := range resp.Topics {
		for _, p := range t.Partitions {
			if r := NewRefusal(p.ErrorCode, p.ErrorMessage); r != nil && !errors.Is(r, kerr.ElectionNotNeeded) {
				if out[t.Topic] == nil {
					out[t.Topic] = map[int32]error{}
				}
				out[t.Topic][p.Partition] = r
			}
		}
	}
	return out, nil
}

// ThrottleBrokers sets the rate of the replication throttled on brokers, in
// bytes per second; 0 removes it.
func (c *Client) ThrottleBrokers(ctx context.Context, brokers []int32, rate int64) error {
	if len(brokers) == 0 {
		return nil
	}
	alter := make([]kadm.AlterConfig, 0, 2)
	for _, key := range []string{LeaderThrottleRate, FollowerThrottleRate} {
		if rate == 0 {
			alter = append(alter, kadm.AlterConfig{Op: kadm.DeleteConfig, Name: key})
			continue
		}
		v := strconv.FormatInt(rate, 10)
		alter = append(alter, kadm.AlterConfig{Op: kadm.SetConfig, Name: key, Value: &v})
	}
	rs, err := c.adm.AlterBrokerConfigs(ctx, alter, brokers...)
	if err != nil {
		return err
	}
	var failed error
	refused := map[int32]error{}
	for _, r := range rs {
		if r.Err == nil {
			continue
		}
		id, perr := strconv.ParseInt(r.Name, 10, 32)
		var ke *kerr.Error
		if perr != nil || !errors.As(r.Err, &ke) || kerr.IsRetriable(r.Err) || errors.Is(r.Err, kerr.UnknownServerError) {
			// A code that is not Kafka's, a try that may be mended, UNKNOWN_SERVER_ERROR (which says nothing of the write):
			// not a refusal for good.
			failed = cmp.Or(failed, fmt.Errorf("broker %s: %w", r.Name, r.Err))
			continue
		}
		refused[int32(id)] = NewRefusal(ke.Code, &r.ErrMessage)
	}
	switch {
	case len(refused) == 0:
		return failed
	case failed == nil:
		return &BrokersRefused{Brokers: refused}
	}
	return errors.Join(failed, &BrokersRefused{Brokers: refused})
}

// BrokersRefused is the error of a write of rates that Kafka refused for some brokers for good, a right missing for
// instance, broker by broker; the other brokers of the request were written.
type BrokersRefused struct {
	Brokers map[int32]error
}

func (e *BrokersRefused) Error() string {
	var parts []string
	for _, id := range slices.Sorted(maps.Keys(e.Brokers)) {
		parts = append(parts, fmt.Sprintf("broker %d: %v", id, e.Brokers[id]))
	}
	return strings.Join(parts, "; ")
}

func (e *BrokersRefused) Unwrap() []error {
	var errs []error
	for _, id := range slices.Sorted(maps.Keys(e.Brokers)) {
		errs = append(errs, e.Brokers[id])
	}
	return errs
}

// ThrottledReplicas names the replicas a topic throttles, as partition:broker
// lists; both empty removes the keys.
type ThrottledReplicas struct {
	Leader, Follower string
}

// TopicsRefused is the error of a write of throttles that Kafka refused for some
// topics for good, a right missing for instance: a new try is refused the same,
// and the other topics of the request were written.
type TopicsRefused struct {
	Topics map[string]error
}

func (e *TopicsRefused) Error() string {
	var parts []string
	for _, name := range slices.Sorted(maps.Keys(e.Topics)) {
		parts = append(parts, fmt.Sprintf("topic %s: %v", name, e.Topics[name]))
	}
	return strings.Join(parts, "; ")
}

func (e *TopicsRefused) Unwrap() []error {
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(e.Topics)) {
		errs = append(errs, e.Topics[name])
	}
	return errs
}

// ThrottleTopics writes the replicas throttled on topics, by a raw request: each
// topic has its own values, and kadm gives one set of values to all. A topic
// deleted meanwhile has nothing left to throttle. What Kafka refuses for good
// comes as a *TopicsRefused, alone when nothing else failed, so that the caller
// tells it from a failure that a new try may mend: an error that Kafka does not
// say (UNKNOWN_SERVER_ERROR, or a code unknown to this client) is one of those,
// the write may have been applied.
func (c *Client) ThrottleTopics(ctx context.Context, topics map[string]ThrottledReplicas) error {
	names := slices.Sorted(maps.Keys(topics))
	var failed error
	refused := map[string]error{}
	for part := range slices.Chunk(names, throttleBatch) {
		req := kmsg.NewPtrIncrementalAlterConfigsRequest()
		for _, name := range part {
			r := kmsg.NewIncrementalAlterConfigsRequestResource()
			r.ResourceType, r.ResourceName = kmsg.ConfigResourceTypeTopic, name
			r.Configs = append(r.Configs, throttleEntry(LeaderThrottleReplicas, topics[name].Leader), throttleEntry(FollowerThrottleReplicas, topics[name].Follower))
			req.Resources = append(req.Resources, r)
		}
		for _, sh := range c.cl.RequestSharded(ctx, req) {
			if sh.Err != nil {
				failed = cmp.Or(failed, sh.Err)
				continue
			}
			resp, ok := sh.Resp.(*kmsg.IncrementalAlterConfigsResponse)
			if !ok {
				continue
			}
			for _, r := range resp.Resources {
				err := kerr.ErrorForCode(r.ErrorCode)
				switch {
				case err == nil, errors.Is(err, kerr.UnknownTopicOrPartition):
				case kerr.IsRetriable(err), errors.Is(err, kerr.UnknownServerError):
					// UNKNOWN_SERVER_ERROR, which a code this client does not know comes as, says
					// nothing of whether the write was applied: it is tried again, not given up.
					failed = cmp.Or(failed, fmt.Errorf("topic %s: %w", r.ResourceName, err))
				default:
					refused[r.ResourceName] = NewRefusal(r.ErrorCode, r.ErrorMessage)
				}
			}
		}
	}
	switch {
	case len(refused) == 0:
		return failed
	case failed == nil:
		return &TopicsRefused{Topics: refused}
	}
	return errors.Join(failed, &TopicsRefused{Topics: refused})
}

func throttleEntry(key, value string) kmsg.IncrementalAlterConfigsRequestResourceConfig {
	e := kmsg.NewIncrementalAlterConfigsRequestResourceConfig()
	e.Name, e.Op = key, kmsg.IncrementalAlterConfigOpDelete
	if value != "" {
		e.Op, e.Value = kmsg.IncrementalAlterConfigOpSet, &value
	}
	return e
}

// clusterRights lists what the principal may do on the cluster.
func (c *Client) clusterRights(ctx context.Context) ([]kadm.ACLOperation, error) {
	req := kmsg.NewPtrDescribeClusterRequest()
	req.IncludeClusterAuthorizedOperations = true
	resp, err := req.RequestWith(ctx, c.cl)
	if err != nil {
		return nil, err
	}
	if err := kerr.ErrorForCode(resp.ErrorCode); err != nil {
		return nil, err
	}
	// The lowest value is the default of the field: the cluster did not answer, which is
	// not a refusal (an empty list is one).
	if resp.ClusterAuthorizedOperations == math.MinInt32 {
		return nil, errRightsNotGiven
	}
	return kadm.DecodeACLOperations(resp.ClusterAuthorizedOperations), nil
}

var errRightsNotGiven = errors.New("the cluster did not say what the account may do on it")
