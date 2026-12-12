package sim

import (
	"context"
	"errors"
	"testing"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// A batch that stops half way says how many of its records are written, from the first.
func TestAProduceBatchThatStopsHalfWaySaysHowManyAreWritten(t *testing.T) {
	c, _ := writable(t)
	ctx := context.Background()
	if err := c.TopicCreate(ctx, "fresh", 3, 1, nil); err != nil {
		t.Fatal(err)
	}
	// The third record names a partition that the topic does not have.
	err := c.ProduceBatch(ctx, "fresh", []source.Record{{Partition: 0, Value: []byte("a")}, {Partition: 1, Value: []byte("b")}, {Partition: 9, Value: []byte("c")}, {Partition: 2, Value: []byte("d")}})
	var part *kafkaclient.PartialWrite
	if !errors.As(err, &part) || part.Acked != 2 {
		t.Fatalf("error: %v", err)
	}
	var n int
	for p := range int32(3) {
		_ = c.Scan(ctx, "fresh", p, 0, func(source.Record) bool { n++; return true })
	}
	if n != 2 {
		t.Errorf("%d records written", n)
	}
}

// The simulated logs hold no transaction: reading them committed is reading them, and the last
// stable offset is the end.
func TestTheSimulatorReadsCommittedAsItReads(t *testing.T) {
	c, _ := writable(t)
	ctx := context.Background()
	start, stable, err := c.StableOffsets(ctx, "orders")
	if err != nil || len(start) != len(stable) || len(start) == 0 {
		t.Fatalf("%v %v %v", start, stable, err)
	}
	s, _ := c.Offsets(ctx, []string{"orders"}, []string{})
	for p, end := range stable {
		if end != s.End["orders"][p] || start[p] != s.Start["orders"][p] {
			t.Errorf("partition %d: %d..%d, the log is %d..%d", p, start[p], end, s.Start["orders"][p], s.End["orders"][p])
		}
	}
	var plain, committed []int64
	if err := c.Scan(ctx, "orders", 0, stable[0]-5, func(r source.Record) bool { plain = append(plain, r.Offset); return true }); err != nil {
		t.Fatal(err)
	}
	if err := c.ScanCommitted(ctx, "orders", 0, stable[0]-5, func(r source.Record) bool {
		committed = append(committed, r.Offset)
		return !r.Control
	}); err != nil {
		t.Fatal(err)
	}
	if len(plain) != 5 || len(committed) != 5 {
		t.Errorf("plain %v, committed %v", plain, committed)
	}
}
