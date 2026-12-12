package sim

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// retention.bytes cuts the start of the log by segments, as Kafka does: the partition never weighs more than the
// limit plus one segment, and never less than the limit once it has reached it.
func TestRetentionBytesCapsAPartitionAtTheLimitPlusOneSegment(t *testing.T) {
	clk := clock.NewManual(t0)
	const gib = int64(1) << 30
	c := NewSpec(Spec{Topics: []TopicSpec{
		{Name: "big", Partitions: 1, RF: 1, MsgBytes: 1 << 20, Messages: 120 * 1024, RateMsgsPerSec: 1000, Age: 24 * time.Hour, RetentionBytes: 50 * gib, SegmentBytes: gib},
		{Name: "free", Partitions: 1, RF: 1, MsgBytes: 1 << 20, Messages: 120 * 1024, RateMsgsPerSec: 1000, Age: 24 * time.Hour},
		{Name: "kept", Partitions: 1, RF: 1, MsgBytes: 1 << 20, Messages: 120 * 1024, RateMsgsPerSec: 1000, Age: 24 * time.Hour, Compact: true, RetentionBytes: 50 * gib},
	}}, clk)
	ctx := context.Background()
	for step := 0; step < 3; step++ {
		tp, p := c.byName["big"], &c.byName["big"].parts[0]
		size := tp.sizeAt(p, clk.Now())
		if size < 50*gib || size >= 51*gib {
			t.Fatalf("step %d: big weighs %d GiB (%d bytes), want between 50 and 51", step, size/gib, size)
		}
		if tp.startAt(p, clk.Now()) == 0 {
			t.Errorf("step %d: the start of the log did not move", step)
		}
		if got := c.byName["free"].sizeAt(&c.byName["free"].parts[0], clk.Now()); got <= 100*gib {
			t.Errorf("a topic without limit lost data: %d bytes", got)
		}
		if got := c.byName["kept"].startAt(&c.byName["kept"].parts[0], clk.Now()); got != 0 {
			t.Errorf("a compacted topic deleted by size: start %d", got)
		}
		clk.Advance(37 * time.Minute)
	}
	// The setting is read from the configuration of the topic, and an alteration moves the start.
	limit := "10737418240"
	must(t, c.TopicAlter(ctx, "free", map[string]*string{"retention.bytes": &limit}))
	if got := c.byName["free"].sizeAt(&c.byName["free"].parts[0], clk.Now()); got < 10*gib || got >= 11*gib {
		t.Errorf("after the alteration: %d bytes", got)
	}
}
