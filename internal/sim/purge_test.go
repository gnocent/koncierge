package sim

import (
	"context"
	"strings"
	"testing"
	"time"

	"koncierge/internal/source"
)

// topicBytes sums what the replicas of a topic hold, as the readings say.
func topicBytes(t *testing.T, c *Cluster, topic string) int64 {
	t.Helper()
	topo, err := c.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var sum int64
	for _, s := range topo.ReplicaSizes {
		if s.Topic == topic {
			sum += s.Size
		}
	}
	return sum
}

func startsOf(t *testing.T, c *Cluster, topic string) map[int32]int64 {
	t.Helper()
	s, err := c.Offsets(context.Background(), []string{topic}, []string{})
	if err != nil {
		t.Fatal(err)
	}
	return s.Start[topic]
}

// A purge moves the start of the partitions: the size falls with the messages
// left, a scan begins there, and the retention goes on from it.
func TestRecordsDeleteMovesTheStart(t *testing.T) {
	c, clk := writable(t)
	ctx := context.Background()
	before := topicBytes(t, c, "orders")
	if err := c.RecordsDelete(ctx, "orders", map[int32]int64{0: 400, 2: 500}); err != nil {
		t.Fatal(err)
	}
	got := startsOf(t, c, "orders")
	if got[0] != 400 || got[1] != 0 || got[2] != 500 {
		t.Errorf("starts: %v", got)
	}
	// 100 + 500 + 0 + 500 + 500 + 500 messages are left of 3000.
	if after := topicBytes(t, c, "orders"); after*3000 != before*2100 {
		t.Errorf("size %d, was %d: 2100 messages of 3000 stay", after, before)
	}
	var first int64 = -1
	if err := c.Scan(ctx, "orders", 0, 0, func(r source.Record) bool { first = r.Offset; return false }); err != nil || first != 400 {
		t.Errorf("a scan from 0 begins at %d: %v", first, err)
	}
	if o, err := c.OffsetAfter(ctx, "orders", 0, 0); err != nil || o != 400 {
		t.Errorf("the first offset after the dawn of time: %d %v", o, err)
	}

	// Time goes by: the start never falls back.
	clk.Advance(48 * time.Hour)
	if got := startsOf(t, c, "orders"); got[0] < 400 || got[2] < 500 {
		t.Errorf("starts fell back: %v", got)
	}
}

// What Kafka refuses is told by partition, the others are done.
func TestRecordsDeleteSaysWhatItRefuses(t *testing.T) {
	c, _ := writable(t)
	ctx := context.Background()
	err := c.RecordsDelete(ctx, "orders", map[int32]int64{0: 99999, 1: 10, 77: 1})
	if err == nil || !strings.Contains(err.Error(), "orders/0") || !strings.Contains(err.Error(), "OFFSET_OUT_OF_RANGE") || !strings.Contains(err.Error(), "orders/77") {
		t.Errorf("refusals: %v", err)
	}
	if got := startsOf(t, c, "orders"); got[0] != 0 || got[1] != 10 {
		t.Errorf("starts: %v", got)
	}
	// Not back, nor past what a purge left.
	if err := c.RecordsDelete(ctx, "orders", map[int32]int64{1: 5}); err == nil {
		t.Error("the start went back")
	}
	if err := c.RecordsDelete(ctx, "audit-log", map[int32]int64{0: 1}); err == nil || !strings.Contains(err.Error(), "POLICY_VIOLATION") {
		t.Errorf("a compacted topic: %v", err)
	}
	if err := c.RecordsDelete(ctx, "nope", map[int32]int64{0: 1}); err == nil {
		t.Error("an unknown topic")
	}
}
