package clusters

import (
	"context"
	"fmt"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

func batchTopic(name string, parts int, cleanup string) (*source.Topic, *source.OffsetsSample) {
	tp := &source.Topic{Name: name, Config: map[string]string{"cleanup.policy": cleanup}}
	off := &source.OffsetsSample{End: map[string]map[int32]int64{name: {}}, Start: map[string]map[int32]int64{name: {}}}
	for i := 0; i < parts; i++ {
		tp.Partitions = append(tp.Partitions, source.Partition{ID: int32(i)})
		off.End[name][int32(i)] = 1_000_000
		off.Start[name][int32(i)] = 0
	}
	return tp, off
}

func TestBatchPlanTakesTheEightMostWrittenAndBoundsThePosition(t *testing.T) {
	tp, off := batchTopic("t", 12, "delete")
	sizes := map[source.PartitionRef]int64{}
	rates := map[string]float64{}
	for i := int32(0); i < 12; i++ {
		sizes[source.PartitionRef{Topic: "t", Partition: i}] = 1000 * 1_000_000 // 1000 bytes a message
		rates[source.PartitionKey("t", i)] = float64(i)
	}
	off.Start["t"][11] = 999_500 // 500 messages held: the start bounds the position
	sizes[source.PartitionRef{Topic: "t", Partition: 11}] = 1000 * 500
	from, _, compacted := batchPlan(tp, off, sizes, rates)
	if compacted || len(from) != 8 {
		t.Fatalf("partitions %v compacted %v", from, compacted)
	}
	for _, id := range []int32{4, 5, 6, 7, 8, 9, 10, 11} {
		if _, ok := from[id]; !ok {
			t.Errorf("partition %d (rate %d) not taken: %v", id, id, from)
		}
	}
	// 1 MiB over 1000 bytes: 1049 positions before the end.
	if want := int64(1_000_000 - (1<<20+999)/1000); from[10] != want {
		t.Errorf("position %d, want %d", from[10], want)
	}
	if from[11] != off.Start["t"][11] {
		t.Errorf("position %d under the start %d", from[11], off.Start["t"][11])
	}
}

func TestBatchPlanOfACompactedTopicUsesTheBytesPerPosition(t *testing.T) {
	tp, off := batchTopic("c", 2, "compact")
	off.Start["c"][1] = 500_000 // 500,000 positions
	sizes := map[source.PartitionRef]int64{
		{Topic: "c", Partition: 0}: 1_000_000 * 100, // 100 bytes a position
		{Topic: "c", Partition: 1}: 500_000 * 1000,  // 1000 bytes a position
	}
	from, _, compacted := batchPlan(tp, off, sizes, nil)
	if !compacted {
		t.Fatal("not compacted")
	}
	if want := int64(1_000_000 - (1<<20+99)/100); from[0] != want {
		t.Errorf("partition 0 at %d, want %d", from[0], want)
	}
	if want := int64(1_000_000 - (1<<20+999)/1000); from[1] != want {
		t.Errorf("partition 1 at %d, want %d", from[1], want)
	}
}

func TestBatchMemoKeepsTwoHundredTopics(t *testing.T) {
	var m batchMemo
	for i := 0; i < 250; i++ {
		m.put(&batchesOut{Topic: fmt.Sprintf("t%03d", i), At: int64(i)})
	}
	if len(m.kept) != batchTopicsKept || m.get("t000") != nil || m.get("t249") == nil {
		t.Errorf("kept %d, first %v, last %v", len(m.kept), m.get("t000"), m.get("t249"))
	}
}

// slowBatches is a source that reads batches until its context ends.
type slowBatches struct{ source.Source }

func (slowBatches) BatchesOf(ctx context.Context, _ string, _ map[int32]int64) (map[int32]kafkaclient.BatchRead, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

// The reading stops after its own delay, whatever the context of the caller that started it.
func TestReadBatchesEndsAtItsOwnDelay(t *testing.T) {
	old := batchTimeout
	batchTimeout = 50 * time.Millisecond
	defer func() { batchTimeout = old }()
	tp, off := batchTopic("t", 2, "delete")
	c := &Cluster{src: slowBatches{}}
	c.rates.means = map[string]float64{} // the rates are already read
	v := &view{Live: true, Topology: &source.Topology{}, Snapshot: collector.Snapshot{Offsets: off}}
	done := make(chan error, 1)
	go func() {
		_, err := c.readBatches(context.Background(), tp, v, 1, "me")
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a reading that never answers must end in an error")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the reading has no delay of its own")
	}
}
