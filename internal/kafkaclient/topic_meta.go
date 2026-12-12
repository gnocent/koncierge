package kafkaclient

import (
	"context"
	"sort"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// TopicMetadata reads one topic by its name, nothing else of the cluster: its identifier and its
// partitions. The topic is not made when it is absent (found false, no error); a topic that the
// account may not describe is an error, as Kafka says it.
func (c *Client) TopicMetadata(ctx context.Context, name string) (tm TopicMeta, found bool, err error) {
	req := kmsg.NewPtrMetadataRequest()
	t := kmsg.NewMetadataRequestTopic()
	t.Topic = kmsg.StringPtr(name)
	req.Topics = append(req.Topics, t)
	req.AllowAutoTopicCreation = false
	kresp, err := c.ask(ctx, req, true)
	if err != nil {
		return TopicMeta{}, false, err
	}
	for _, rt := range kresp.(*kmsg.MetadataResponse).Topics {
		if rt.Topic == nil || *rt.Topic != name {
			continue
		}
		switch kerr.ErrorForCode(rt.ErrorCode) {
		case nil:
		case kerr.UnknownTopicOrPartition:
			return TopicMeta{}, false, nil
		default:
			return TopicMeta{}, false, kerr.ErrorForCode(rt.ErrorCode)
		}
		tm = TopicMeta{ID: TopicIDString(rt.TopicID), Internal: rt.IsInternal}
		for _, p := range rt.Partitions {
			tm.Partitions = append(tm.Partitions, PartitionMeta{ID: p.Partition, Leader: p.Leader, LeaderEpoch: p.LeaderEpoch, Replicas: p.Replicas, ISR: p.ISR, OfflineReplicas: p.OfflineReplicas})
		}
		sort.Slice(tm.Partitions, func(i, j int) bool { return tm.Partitions[i].ID < tm.Partitions[j].ID })
		return tm, true, nil
	}
	return TopicMeta{}, false, nil
}
