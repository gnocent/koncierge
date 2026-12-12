package kafkaclient

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
)

func fakeClient(t *testing.T, partitions int) (*Client, *kfake.Cluster) {
	t.Helper()
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(int32(partitions), "t"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	cl, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return cl, fc
}

// Every record is told where it went, in the order they were given, whatever the order of the answers.
func TestProduceRecordsGivesThePartitionAndOffsetOfEachRecord(t *testing.T) {
	cl, _ := fakeClient(t, 4)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var recs []*kgo.Record
	for i := range 12 {
		recs = append(recs, &kgo.Record{Topic: "t", Partition: int32(i % 3), Value: []byte{byte(i)}})
	}
	got, err := cl.ProduceRecords(ctx, recs, true)
	if err != nil || len(got) != len(recs) {
		t.Fatalf("produce: %v %v", got, err)
	}
	next := map[int32]int64{}
	for i, w := range got {
		want := int32(i % 3)
		if w.Err != nil || w.Partition != want || w.Offset != next[want] {
			t.Errorf("record %d: %+v, want partition %d offset %d", i, w, want, next[want])
		}
		next[want]++
	}
}

// A record that Kafka refuses is told with its reason and is not counted written; the others of the
// same call, on partitions that took them, give their offsets: nothing is hidden behind one error.
func TestProduceRecordsSaysWhichRecordsWereRefused(t *testing.T) {
	cl, fc := fakeClient(t, 3)
	fc.Fault(kfake.Fault{Keys: []kmsg.Key{kmsg.Produce}, Topic: "t", Partitions: []int32{1}, Err: kerr.MessageTooLarge, Count: -1})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	recs := []*kgo.Record{
		{Topic: "t", Partition: 0, Value: []byte("a")},
		{Topic: "t", Partition: 1, Value: []byte("b")},
		{Topic: "t", Partition: 2, Value: []byte("c")},
	}
	got, err := cl.ProduceRecords(ctx, recs, true)
	if err != nil || len(got) != 3 {
		t.Fatalf("produce: %v %v", got, err)
	}
	if got[0].Err != nil || got[2].Err != nil || got[0].Partition != 0 || got[2].Partition != 2 {
		t.Errorf("the records that were taken: %+v %+v", got[0], got[2])
	}
	if !errors.Is(got[1].Err, kerr.MessageTooLarge) || got[1].Unsure {
		t.Errorf("the record that was refused: %+v", got[1])
	}
}

// A call that its deadline ends with a request in flight cannot say the record is not written: it is
// unsure, which a refusal of the broker is not.
func TestProduceRecordsSaysUnsureWhenTheBrokerAnswersNothing(t *testing.T) {
	cl, received := silentCluster(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var got []Written
	err := waitsFor(t, func() error {
		var err error
		got, err = cl.ProduceRecords(ctx, []*kgo.Record{{Topic: "t", Partition: 0, Value: []byte("v")}}, true)
		return err
	})
	requestReceived(t, received)
	if err != nil || len(got) != 1 || got[0].Err == nil || !got[0].Unsure {
		t.Errorf("the record: %+v %v", got, err)
	}
}
