package clusters

import (
	"context"
	"sync/atomic"
	"testing"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// callCounter is a source that counts every call that would reach the cluster, whatever it is for.
type callCounter struct {
	source.Source
	calls atomic.Int64
}

func (s *callCounter) Topology(ctx context.Context) (*source.Topology, error) {
	s.calls.Add(1)
	return s.Source.Topology(ctx)
}
func (s *callCounter) ClusterID(ctx context.Context) (string, error) {
	s.calls.Add(1)
	return s.Source.ClusterID(ctx)
}
func (s *callCounter) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	s.calls.Add(1)
	return s.Source.Offsets(ctx, topics, groups)
}
func (s *callCounter) Scan(ctx context.Context, topic string, p int32, from int64, fn func(source.Record) bool) error {
	s.calls.Add(1)
	return s.Source.Scan(ctx, topic, p, from, fn)
}
func (s *callCounter) ScanCommitted(ctx context.Context, topic string, p int32, from int64, fn func(source.Record) bool) error {
	s.calls.Add(1)
	return s.Source.ScanCommitted(ctx, topic, p, from, fn)
}
func (s *callCounter) ScanCommittedTo(ctx context.Context, topic string, p int32, from, stable int64, fn func(source.Record) bool) error {
	s.calls.Add(1)
	return s.Source.ScanCommittedTo(ctx, topic, p, from, stable, fn)
}
func (s *callCounter) StableOffsets(ctx context.Context, topic string) (map[int32]int64, map[int32]int64, error) {
	s.calls.Add(1)
	return s.Source.StableOffsets(ctx, topic)
}
func (s *callCounter) Tail(ctx context.Context, topic string, fn func(source.Record) bool) error {
	s.calls.Add(1)
	return s.Source.Tail(ctx, topic, fn)
}
func (s *callCounter) OffsetAfter(ctx context.Context, topic string, p int32, ms int64) (int64, error) {
	s.calls.Add(1)
	return s.Source.OffsetAfter(ctx, topic, p, ms)
}
func (s *callCounter) Producers(ctx context.Context, topics []string) (map[string]map[int32]source.PartitionProducers, error) {
	s.calls.Add(1)
	return s.Source.Producers(ctx, topics)
}
func (s *callCounter) Topic(ctx context.Context, name string) (*source.Topic, error) {
	s.calls.Add(1)
	return s.Source.Topic(ctx, name)
}
func (s *callCounter) Features(ctx context.Context) (*kafkaclient.Features, error) {
	s.calls.Add(1)
	return s.Source.Features(ctx)
}
func (s *callCounter) TopicConfig(ctx context.Context, topic string) ([]source.ConfigEntry, error) {
	s.calls.Add(1)
	return s.Source.TopicConfig(ctx, topic)
}
func (s *callCounter) BrokerConfig(ctx context.Context, id int32) ([]source.ConfigEntry, error) {
	s.calls.Add(1)
	return s.Source.BrokerConfig(ctx, id)
}

// The cadre of v29: opening a topic reads no message and asks nothing of the cluster. What the screen
// draws on opening (the strip of the log, the masking that applies) comes from the collection.
func TestOpeningATopicReadsNothing(t *testing.T) {
	r := newRig(t)
	r.run(4)
	src := &callCounter{Source: r.c.src}
	r.c.src = src
	for _, path := range []string{
		"/api/v1/clusters/demo/topics/orders/log",
		"/api/v1/clusters/demo/topics/orders/masking",
		"/api/v1/clusters/demo/topics/orders/messages/estimate?mode=last&last=100",
		"/api/v1/clusters/demo/topics/orders/messages/estimate?mode=tail",
	} {
		if status := r.get(path, nil); status != 200 {
			t.Fatalf("%s: %d", path, status)
		}
	}
	if n := src.calls.Load(); n != 0 {
		t.Errorf("opening a topic called the cluster %d times, want none", n)
	}
	for _, e := range r.audits() {
		if e.Action == "messages.read" || e.Action == "messages.tail" {
			t.Errorf("opening a topic wrote %s to the audit trail", e.Action)
		}
	}
}
