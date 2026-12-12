package clusters

import (
	"context"
	"reflect"
	"sync/atomic"
	"testing"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/security"
	"koncierge/internal/source"
)

// askedSource counts every call that is made to the source, whatever it is: a route that must ask nothing of the cluster is
// proved by a count of zero here, not by a list of the calls that someone thought of. It stands between the cluster and everything
// that holds its source (the actions, the collection, the runner of the moves), so it is put there before they are built.
type askedSource struct {
	source.Source
	asked *atomic.Int32
}

func (a askedSource) Topology(ctx context.Context) (*source.Topology, error) {
	a.asked.Add(1)
	return a.Source.Topology(ctx)
}

func (a askedSource) ClusterID(ctx context.Context) (string, error) {
	a.asked.Add(1)
	return a.Source.ClusterID(ctx)
}

func (a askedSource) Offsets(ctx context.Context, topics []string, groups []string) (*source.OffsetsSample, error) {
	a.asked.Add(1)
	return a.Source.Offsets(ctx, topics, groups)
}

func (a askedSource) Scan(ctx context.Context, topic string, partition int32, from int64, fn func(source.Record) bool) error {
	a.asked.Add(1)
	return a.Source.Scan(ctx, topic, partition, from, fn)
}

func (a askedSource) ScanCommitted(ctx context.Context, topic string, partition int32, from int64, fn func(source.Record) bool) error {
	a.asked.Add(1)
	return a.Source.ScanCommitted(ctx, topic, partition, from, fn)
}

func (a askedSource) ScanCommittedTo(ctx context.Context, topic string, partition int32, from int64, stable int64, fn func(source.Record) bool) error {
	a.asked.Add(1)
	return a.Source.ScanCommittedTo(ctx, topic, partition, from, stable, fn)
}

func (a askedSource) StableOffsets(ctx context.Context, topic string) (map[int32]int64, map[int32]int64, error) {
	a.asked.Add(1)
	return a.Source.StableOffsets(ctx, topic)
}

func (a askedSource) Tail(ctx context.Context, topic string, fn func(source.Record) bool) error {
	a.asked.Add(1)
	return a.Source.Tail(ctx, topic, fn)
}

func (a askedSource) OffsetAfter(ctx context.Context, topic string, partition int32, ms int64) (int64, error) {
	a.asked.Add(1)
	return a.Source.OffsetAfter(ctx, topic, partition, ms)
}

func (a askedSource) Producers(ctx context.Context, topics []string) (map[string]map[int32]source.PartitionProducers, error) {
	a.asked.Add(1)
	return a.Source.Producers(ctx, topics)
}

func (a askedSource) Topic(ctx context.Context, name string) (*source.Topic, error) {
	a.asked.Add(1)
	return a.Source.Topic(ctx, name)
}

func (a askedSource) RefreshConfigs() {
	a.asked.Add(1)
	a.Source.RefreshConfigs()
}

func (a askedSource) Features(ctx context.Context) (*kafkaclient.Features, error) {
	a.asked.Add(1)
	return a.Source.Features(ctx)
}

func (a askedSource) TopicConfig(ctx context.Context, topic string) ([]source.ConfigEntry, error) {
	a.asked.Add(1)
	return a.Source.TopicConfig(ctx, topic)
}

func (a askedSource) BrokerConfig(ctx context.Context, id int32) ([]source.ConfigEntry, error) {
	a.asked.Add(1)
	return a.Source.BrokerConfig(ctx, id)
}

func (a askedSource) TopicCreate(ctx context.Context, name string, partitions int32, replication int16, config map[string]*string) error {
	a.asked.Add(1)
	return a.Source.TopicCreate(ctx, name, partitions, replication, config)
}

func (a askedSource) TopicAlter(ctx context.Context, name string, config map[string]*string) error {
	a.asked.Add(1)
	return a.Source.TopicAlter(ctx, name, config)
}

func (a askedSource) TopicPartitions(ctx context.Context, name string, total int) error {
	a.asked.Add(1)
	return a.Source.TopicPartitions(ctx, name, total)
}

func (a askedSource) TopicDelete(ctx context.Context, name string) error {
	a.asked.Add(1)
	return a.Source.TopicDelete(ctx, name)
}

func (a askedSource) RecordsDelete(ctx context.Context, topic string, before map[int32]int64) error {
	a.asked.Add(1)
	return a.Source.RecordsDelete(ctx, topic, before)
}

func (a askedSource) Produce(ctx context.Context, topic string, rec source.Record) (int32, int64, error) {
	a.asked.Add(1)
	return a.Source.Produce(ctx, topic, rec)
}

func (a askedSource) ProduceBatch(ctx context.Context, topic string, recs []source.Record) error {
	a.asked.Add(1)
	return a.Source.ProduceBatch(ctx, topic, recs)
}

func (a askedSource) ProduceRecords(ctx context.Context, topic string, recs []source.Record) ([]source.Written, error) {
	a.asked.Add(1)
	return a.Source.ProduceRecords(ctx, topic, recs)
}

func (a askedSource) OffsetsCommit(ctx context.Context, group string, offsets map[string]map[int32]int64) error {
	a.asked.Add(1)
	return a.Source.OffsetsCommit(ctx, group, offsets)
}

func (a askedSource) OffsetsDelete(ctx context.Context, group string, partitions map[string][]int32) error {
	a.asked.Add(1)
	return a.Source.OffsetsDelete(ctx, group, partitions)
}

func (a askedSource) ReplicasMove(ctx context.Context, moves []source.Move) (map[source.PartitionRef]error, error) {
	a.asked.Add(1)
	return a.Source.ReplicasMove(ctx, moves)
}

func (a askedSource) ReplicasCancel(ctx context.Context, parts []source.PartitionRef) (map[source.PartitionRef]error, error) {
	a.asked.Add(1)
	return a.Source.ReplicasCancel(ctx, parts)
}

func (a askedSource) ReplicasMoving(ctx context.Context) ([]source.PartitionRef, error) {
	a.asked.Add(1)
	return a.Source.ReplicasMoving(ctx)
}

func (a askedSource) LeadersElect(ctx context.Context, parts []source.PartitionRef) (map[source.PartitionRef]error, error) {
	a.asked.Add(1)
	return a.Source.LeadersElect(ctx, parts)
}

func (a askedSource) ThrottleBrokers(ctx context.Context, brokers []int32, rate int64) error {
	a.asked.Add(1)
	return a.Source.ThrottleBrokers(ctx, brokers, rate)
}

func (a askedSource) ThrottleTopics(ctx context.Context, topics map[string]source.TopicThrottle) error {
	a.asked.Add(1)
	return a.Source.ThrottleTopics(ctx, topics)
}

func (a askedSource) ACLs(ctx context.Context) ([]security.ACL, error) {
	a.asked.Add(1)
	return a.Source.ACLs(ctx)
}

func (a askedSource) SCRAMUsers(ctx context.Context) ([]security.SCRAMUser, error) {
	a.asked.Add(1)
	return a.Source.SCRAMUsers(ctx)
}

func (a askedSource) Quotas(ctx context.Context) ([]security.Quota, error) {
	a.asked.Add(1)
	return a.Source.Quotas(ctx)
}

func (a askedSource) ACLsCreate(ctx context.Context, acls []security.ACL) error {
	a.asked.Add(1)
	return a.Source.ACLsCreate(ctx, acls)
}

func (a askedSource) ACLsDelete(ctx context.Context, acls []security.ACL) (int, error) {
	a.asked.Add(1)
	return a.Source.ACLsDelete(ctx, acls)
}

func (a askedSource) SCRAMUpsert(ctx context.Context, user string, mechanism string, iterations int32, password string) error {
	a.asked.Add(1)
	return a.Source.SCRAMUpsert(ctx, user, mechanism, iterations, password)
}

func (a askedSource) SCRAMUpsertDerived(ctx context.Context, user string, secret security.SCRAMSecret) error {
	a.asked.Add(1)
	return a.Source.SCRAMUpsertDerived(ctx, user, secret)
}

func (a askedSource) SCRAMDelete(ctx context.Context, user string, mechanism string) error {
	a.asked.Add(1)
	return a.Source.SCRAMDelete(ctx, user, mechanism)
}

func (a askedSource) QuotaSet(ctx context.Context, entity []security.QuotaEntity, values map[string]float64) error {
	a.asked.Add(1)
	return a.Source.QuotaSet(ctx, entity, values)
}

func (a askedSource) QuotaRemove(ctx context.Context, entity []security.QuotaEntity, keys []string) error {
	a.asked.Add(1)
	return a.Source.QuotaRemove(ctx, entity, keys)
}

func (a askedSource) GroupDelete(ctx context.Context, group string) error {
	a.asked.Add(1)
	return a.Source.GroupDelete(ctx, group)
}

func (a askedSource) MemberRemove(ctx context.Context, group, member, instance string) error {
	a.asked.Add(1)
	return a.Source.MemberRemove(ctx, group, member, instance)
}

func (a askedSource) Close() {
	a.asked.Add(1)
	a.Source.Close()
}

// Every method of the source is counted: a method added to it that this wrapper does not count would let a route ask the cluster
// unseen.
func TestAskedSourceCountsEveryMethod(t *testing.T) {
	typ := reflect.TypeOf((*source.Source)(nil)).Elem()
	for i := range typ.NumMethod() {
		var n atomic.Int32
		w := reflect.ValueOf(askedSource{asked: &n})
		m := typ.Method(i)
		args := make([]reflect.Value, m.Type.NumIn())
		for j := range args {
			args[j] = reflect.Zero(m.Type.In(j))
		}
		func() {
			defer func() { _ = recover() }() // the source behind is nil: the call fails once counted
			if m.Type.IsVariadic() {
				w.MethodByName(m.Name).CallSlice(args)
			} else {
				w.MethodByName(m.Name).Call(args)
			}
		}()
		if n.Load() != 1 {
			t.Errorf("%s is not counted", m.Name)
		}
	}
}
