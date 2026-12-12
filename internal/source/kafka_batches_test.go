package source

import (
	"context"
	"testing"

	"github.com/twmb/franz-go/pkg/kfake"
)

var _ BatchReader = (*Kafka)(nil)

func TestKafkaCountsTheBatchesOfAPartition(t *testing.T) {
	_, k := onFake(t, KafkaOptions{}, kfake.NumBrokers(1), kfake.SeedTopics(1, "t"))
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if _, _, err := k.Produce(ctx, "t", Record{Partition: 0, Value: []byte("v")}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := k.BatchesOf(ctx, "t", map[int32]int64{0: 0})
	if err != nil {
		t.Fatal(err)
	}
	if g := got[0]; g.Failed || g.Denied || g.Records != 3 || g.Batches < 1 {
		t.Errorf("got %+v", g)
	}
	if _, err := k.BatchesOf(ctx, "none", map[int32]int64{0: 0}); err == nil {
		t.Error("an unknown topic must be an error")
	}
}
