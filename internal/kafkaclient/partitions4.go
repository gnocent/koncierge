package kafkaclient

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// describePartitionsLimit is the ceiling of partitions in an answer of DescribeTopicPartitions:
// a broker cuts its answer there whatever the request asks (2,000 measured on 4.4.0, as in the
// source of Kafka), and gives a cursor to go on.
const describePartitionsLimit = 2000

// ELR is what a partition says of its eligible leader replicas (KIP-966, Kafka 4.x with the
// feature eligible.leader.replicas.version at 1 or more): the replicas out of the ISR that kept
// every committed record and may lead without loss, and the last ELR known when a partition has
// none left. Both slices are empty, not nil, when the partition was read and holds none.
type ELR struct {
	ELR          []int32
	LastKnownELR []int32
}

// EligibleReplicas reads the ELR of the partitions of the named topics with DescribeTopicPartitions
// v0, following the cursor of the broker to the end. It is a read of the ELR alone: Metadata gives
// the rest. A topic that the account may not describe, that is gone or that comes back in error is
// left out of the answer, and does not fail the others. An error says that a page was lost: what
// the earlier pages gave comes back with it. Kafka 3.9 answers with empty lists: the caller does
// not ask there, the feature tells it so.
func (c *Client) EligibleReplicas(ctx context.Context, topics []string) (map[string]map[int32]ELR, error) {
	names := slices.Compact(slices.Sorted(slices.Values(topics)))
	out := make(map[string]map[int32]ELR, len(names))
	if len(names) == 0 {
		return out, nil
	}
	failed := map[string]bool{}
	var cursor *kmsg.DescribeTopicPartitionsRequestCursor
	for {
		req := kmsg.NewPtrDescribeTopicPartitionsRequest()
		for _, name := range names {
			t := kmsg.NewDescribeTopicPartitionsRequestTopic()
			t.Topic = name
			req.Topics = append(req.Topics, t)
		}
		req.ResponsePartitionLimit = describePartitionsLimit
		req.Cursor = cursor
		kresp, err := c.ask(ctx, req, true)
		if err != nil {
			return out, fmt.Errorf("describe topic partitions: %w", err)
		}
		resp := kresp.(*kmsg.DescribeTopicPartitionsResponse)
		for _, rt := range resp.Topics {
			if rt.Topic == nil {
				continue
			}
			name := *rt.Topic
			if kerr.ErrorForCode(rt.ErrorCode) != nil || failed[name] {
				failed[name] = true
				delete(out, name)
				continue
			}
			for _, rp := range rt.Partitions {
				if kerr.ErrorForCode(rp.ErrorCode) != nil {
					continue
				}
				if out[name] == nil {
					out[name] = map[int32]ELR{}
				}
				out[name][rp.Partition] = ELR{ELR: orEmptyIDs(rp.EligibleLeaderReplicas), LastKnownELR: orEmptyIDs(rp.LastKnownELR)}
			}
		}
		next := resp.NextCursor
		if next == nil {
			return out, nil
		}
		// A cursor that does not move would ask the same page for ever.
		if cursor != nil && cursor.Topic == next.Topic && cursor.Partition == next.Partition {
			return out, errors.New("describe topic partitions: the cursor of the broker does not move")
		}
		cursor = &kmsg.DescribeTopicPartitionsRequestCursor{Topic: next.Topic, Partition: next.Partition}
	}
}

// orEmptyIDs gives a slice that is never nil: that is how a partition read with no ELR differs
// from one that was not read.
func orEmptyIDs(ids []int32) []int32 {
	if ids == nil {
		return []int32{}
	}
	return slices.Clone(ids)
}
