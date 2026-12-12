package kafkaclient

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"context"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// Validation is what Kafka said, with ValidateOnly, of a write that was not made: what it
// refuses for good, by topic or broker, as *Refusal (the code and the text of the broker).
// What it accepts is not listed.
type Validation struct {
	Topics  map[string]error
	Brokers map[int32]error
}

// Refused says that Kafka refuses something.
func (v *Validation) Refused() bool { return len(v.Topics) > 0 || len(v.Brokers) > 0 }

// ValidateThrottles asks Kafka, by IncrementalAlterConfigs with ValidateOnly (nothing is
// written), whether it takes the throttles of topics (their replicas, empty values remove
// them) and of brokers (the rate, 0 removes it). The request is raw: kadm drops the message
// of the broker. The answer holds what Kafka refuses for good (a right missing, a policy of
// the cluster); err says what it could not judge (a failure that a new try may mend, a
// shard that did not answer, a code unknown to this client), with the refusals found so far.
// A topic deleted meanwhile has nothing to refuse.
func (c *Client) ValidateThrottles(ctx context.Context, topics map[string]ThrottledReplicas, brokers []int32, rate int64) (*Validation, error) {
	out := &Validation{Topics: map[string]error{}, Brokers: map[int32]error{}}
	var failed error
	chunk := func(req *kmsg.IncrementalAlterConfigsRequest) {
		req.ValidateOnly = true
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
					failed = cmp.Or(failed, fmt.Errorf("%s %s: %w", resourceKind(r.ResourceType), r.ResourceName, err))
				case r.ResourceType == kmsg.ConfigResourceTypeBroker:
					if id, perr := strconv.ParseInt(r.ResourceName, 10, 32); perr == nil {
						out.Brokers[int32(id)] = NewRefusal(r.ErrorCode, r.ErrorMessage)
					}
				default:
					out.Topics[r.ResourceName] = NewRefusal(r.ErrorCode, r.ErrorMessage)
				}
			}
		}
	}
	names := slices.Sorted(maps.Keys(topics))
	for part := range slices.Chunk(names, throttleBatch) {
		req := kmsg.NewPtrIncrementalAlterConfigsRequest()
		for _, name := range part {
			r := kmsg.NewIncrementalAlterConfigsRequestResource()
			r.ResourceType, r.ResourceName = kmsg.ConfigResourceTypeTopic, name
			r.Configs = append(r.Configs, throttleEntry(LeaderThrottleReplicas, topics[name].Leader), throttleEntry(FollowerThrottleReplicas, topics[name].Follower))
			req.Resources = append(req.Resources, r)
		}
		chunk(req)
	}
	value := ""
	if rate > 0 {
		value = strconv.FormatInt(rate, 10)
	}
	for part := range slices.Chunk(brokers, throttleBatch) {
		req := kmsg.NewPtrIncrementalAlterConfigsRequest()
		for _, id := range part {
			r := kmsg.NewIncrementalAlterConfigsRequestResource()
			r.ResourceType, r.ResourceName = kmsg.ConfigResourceTypeBroker, strconv.Itoa(int(id))
			r.Configs = append(r.Configs, throttleEntry(LeaderThrottleRate, value), throttleEntry(FollowerThrottleRate, value))
			req.Resources = append(req.Resources, r)
		}
		chunk(req)
	}
	return out, failed
}

func resourceKind(t kmsg.ConfigResourceType) string {
	if t == kmsg.ConfigResourceTypeBroker {
		return "broker"
	}
	return "topic"
}

// AlterAllowed says whether the principal may Alter the cluster, which the reassignments
// need (Kafka validates no reassignment: this is the one right it lets us read).
func (c *Client) AlterAllowed(ctx context.Context) (bool, error) {
	rights, err := c.clusterRights(ctx)
	if err != nil {
		return false, err
	}
	return slices.Contains(rights, kadm.OpAlter), nil
}
