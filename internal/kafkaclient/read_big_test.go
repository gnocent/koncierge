package kafkaclient

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// A message above the caps of a fetch (4 MiB for the response, 2 MiB for a partition) is
// still given, whole: a broker answers with the first batch whatever its size, and the
// scan goes on after it, whether the big ones come first, between small ones or last.
func TestAScanReadsMessagesAboveTheFetchCaps(t *testing.T) {
	fc, cl := fake(t)
	prod, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.DefaultProduceTopic("a"),
		kgo.RecordPartitioner(kgo.ManualPartitioner()), kgo.ProducerBatchMaxBytes(16<<20))
	if err != nil {
		t.Fatal(err)
	}
	defer prod.Close()
	sizes := []int{10, 5 << 20, 10, 8 << 20, 3 << 20, 10}
	for i, n := range sizes {
		v := bytes.Repeat([]byte{byte('a' + i)}, n)
		if err := prod.ProduceSync(context.Background(), &kgo.Record{Key: []byte("k"), Value: v}).FirstErr(); err != nil {
			t.Fatalf("message %d: %v", i, err)
		}
	}
	var got []int
	start := time.Now()
	err = cl.Scan(context.Background(), "a", 0, 0, func(r *kgo.Record) bool {
		if len(r.Value) > 0 && r.Value[0] != byte('a'+int(r.Offset)) || len(r.Value) > 0 && r.Value[len(r.Value)-1] != byte('a'+int(r.Offset)) {
			t.Errorf("offset %d: the bytes are not those written", r.Offset)
		}
		got = append(got, len(r.Value))
		return true
	})
	if err != nil || len(got) != len(sizes) {
		t.Fatalf("%d read of %d: %v", len(got), len(sizes), err)
	}
	for i := range sizes {
		if got[i] != sizes[i] {
			t.Errorf("message %d: %d bytes, written %d", i, got[i], sizes[i])
		}
	}
	if time.Since(start) >= scanIdle {
		t.Error("the end waited for a silence")
	}
}
