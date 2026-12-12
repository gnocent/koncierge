package kafkaclient

import (
	"slices"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kmsg"
)

func answerOf(topic string, parts ...kmsg.DescribeProducersResponseTopicPartition) *kmsg.DescribeProducersResponse {
	resp := kmsg.NewPtrDescribeProducersResponse()
	rt := kmsg.NewDescribeProducersResponseTopic()
	rt.Topic = topic
	rt.Partitions = parts
	resp.Topics = append(resp.Topics, rt)
	return resp
}

func partOf(id int32, code int16, ps ...kmsg.DescribeProducersResponseTopicPartitionActiveProducer) kmsg.DescribeProducersResponseTopicPartition {
	p := kmsg.NewDescribeProducersResponseTopicPartition()
	p.Partition, p.ErrorCode, p.ActiveProducers = id, code, ps
	return p
}

func producerOf(id, last, txnStart int64) kmsg.DescribeProducersResponseTopicPartitionActiveProducer {
	p := kmsg.NewDescribeProducersResponseTopicPartitionActiveProducer()
	p.ProducerID, p.LastTimestamp, p.CurrentTxnStartOffset = id, last, txnStart
	return p
}

// An idempotent producer on three partitions is one on each; a transaction open for
// twenty minutes keeps its start offset though its producer left the window; the oldest
// of two open transactions is kept.
func TestProducersByPartition(t *testing.T) {
	const since = 1_000_000
	old := int64(since - 20*60*1000)
	resp := answerOf("orders",
		partOf(0, 0, producerOf(4, since+5, -1)),
		partOf(1, 0, producerOf(4, since+5, -1), producerOf(1003, old, 10)),
		partOf(2, 0, producerOf(4, since+5, -1), producerOf(1004, since+1, 30), producerOf(1005, old, 20)),
	)
	got := foldProducers(map[string][]int32{"orders": {0, 1, 2}}, []*kmsg.DescribeProducersResponse{resp}, since)["orders"]
	if len(got) != 3 {
		t.Fatalf("%d partitions: %+v", len(got), got)
	}
	for _, p := range []int32{0, 1} {
		if !slices.Equal(got[p].Active, []int64{4}) || got[p].Unknown {
			t.Errorf("partition %d: %+v", p, got[p])
		}
	}
	if got[0].OpenTxn != -1 {
		t.Errorf("no transaction on 0: %+v", got[0])
	}
	if got[1].OpenTxn != 10 {
		t.Errorf("a transaction open for 20 minutes is kept: %+v", got[1])
	}
	if !slices.Equal(got[2].Active, []int64{4, 1004}) || got[2].OpenTxn != 20 {
		t.Errorf("partition 2: %+v", got[2])
	}
}

// A partition that answers with an error, or that no leader answered for, is the only one
// unknown: the others of its topic are counted.
func TestAPartitionInErrorIsTheOnlyUnknown(t *testing.T) {
	const since = 1_000
	resp := answerOf("orders",
		partOf(0, 0, producerOf(4, since+1, -1)),
		partOf(1, kerr.LeaderNotAvailable.Code),
		partOf(2, 0, producerOf(5, since+1, 3)),
	)
	// Partition 3 is on a broker that gave nothing.
	got := foldProducers(map[string][]int32{"orders": {0, 1, 2, 3}}, []*kmsg.DescribeProducersResponse{resp}, since)["orders"]
	if len(got) != 4 {
		t.Fatalf("%d partitions", len(got))
	}
	if got[0].Unknown || len(got[0].Active) != 1 || got[2].Unknown || got[2].OpenTxn != 3 {
		t.Errorf("the others are counted: %+v %+v", got[0], got[2])
	}
	if !got[1].Unknown || !got[3].Unknown {
		t.Errorf("the failed ones are unknown: %+v %+v", got[1], got[3])
	}
}
