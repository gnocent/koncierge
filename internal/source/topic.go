package source

import "context"

// Topic reads one topic by its name, and nothing else of the cluster: the topic as a reading of the
// topology gives it, without its configuration, which TopicConfig lists. Nil when there is no such
// topic. It is what a replay to another cluster reads of that cluster, whose whole topology would
// weigh a hundred thousand partitions.
func (k *Kafka) Topic(ctx context.Context, name string) (*Topic, error) {
	tm, found, err := k.cl.TopicMetadata(ctx, name)
	if err != nil || !found {
		return nil, err
	}
	tp := &Topic{Name: name, ID: tm.ID, Internal: tm.Internal}
	for _, p := range tm.Partitions {
		tp.Partitions = append(tp.Partitions, Partition{ID: p.ID, Leader: p.Leader, LeaderEpoch: p.LeaderEpoch, Replicas: p.Replicas, ISR: p.ISR, Offline: p.OfflineReplicas})
	}
	return tp, nil
}
