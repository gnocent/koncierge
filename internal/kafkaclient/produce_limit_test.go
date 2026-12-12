package kafkaclient

import (
	"context"
	"crypto/rand"
	"errors"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
)

// The client groups the records that go to one partition in one batch, up to the default limit of a batch (1,000,012 bytes), and
// Kafka compares the batch, not each message, with the max.message.bytes of the topic. A gesture of messages that each fit under the
// limit of the topic could so be refused whole: ProduceRecords asks the topic its limit and has the client cut its batches under it.
func TestProduceRecordsKeepsItsBatchesUnderTheLimitOfTheTopic(t *testing.T) {
	cl, _ := fakeClient(t, 3)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	limit := "20000"
	if err := cl.AlterTopicConfig(ctx, "t", map[string]*string{"max.message.bytes": &limit}); err != nil {
		t.Fatal(err)
	}
	// 100 messages of 15 kB (random: they do not compress) to the same partition: each fits under 20 kB, 66 of them make a batch
	// of a megabyte.
	recs := make([]*kgo.Record, 100)
	for i := range recs {
		v := make([]byte, 15_000)
		_, _ = rand.Read(v)
		recs[i] = &kgo.Record{Topic: "t", Partition: 1, Key: []byte("same-key"), Value: v}
	}
	got, err := cl.ProduceRecords(ctx, recs, true)
	if err != nil || len(got) != len(recs) {
		t.Fatalf("produce: %d results, %v", len(got), err)
	}
	written, refused := 0, 0
	var first error
	for _, w := range got {
		if w.Err == nil {
			written++
			continue
		}
		refused++
		if first == nil {
			first = w.Err
		}
	}
	if written != len(recs) {
		t.Errorf("%d of %d written, %d refused (the first: %v; too large: %v)", written, len(recs), refused, first, errors.Is(first, kerr.MessageTooLarge))
	}
	// In the order they were given, on the partition asked, with consecutive offsets.
	for i, w := range got {
		if w.Err == nil && (w.Partition != 1 || w.Offset != int64(i)) {
			t.Fatalf("record %d: %+v", i, w)
		}
	}
}
