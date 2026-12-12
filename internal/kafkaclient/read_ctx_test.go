package kafkaclient

import (
	"context"
	"errors"
	"testing"

	"github.com/twmb/franz-go/pkg/kgo"
)

// A fetch gives its records in one batch: when the context of the scan ends in the middle of
// it, the records that follow are not given to the callback, and the scan says that the
// context ended (it is no end of the partition).
func TestAScanWhoseContextEndsInABatchGivesNoMoreRecords(t *testing.T) {
	fc, cl := fake(t)
	prod, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.DefaultProduceTopic("a"), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		t.Fatal(err)
	}
	defer prod.Close()
	var batch []*kgo.Record
	for range 8 {
		batch = append(batch, &kgo.Record{Value: []byte("m")})
	}
	if err := prod.ProduceSync(context.Background(), batch...).FirstErr(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	read := 0
	err = cl.Scan(ctx, "a", 0, 0, func(*kgo.Record) bool {
		read++
		if read == 3 {
			cancel() // the budget falls in the middle of the batch
		}
		return true
	})
	if !errors.Is(err, context.Canceled) || read != 3 {
		t.Errorf("%d read: %v", read, err)
	}
}
