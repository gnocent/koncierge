package source

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
)

// A batch goes through an idempotent producer, whole and in order, to the
// partitions named or to those the keys give; the headers and the nil key are
// kept as they are.
func TestProduceBatchOnAFakeBroker(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(3, "t"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	// What the producer sends: the producer id of a batch, which is -1 when it is not idempotent.
	var mu sync.Mutex
	var ids []int64
	fc.ControlKey(int16(kmsg.Produce), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		for _, tp := range req.(*kmsg.ProduceRequest).Topics {
			for _, p := range tp.Partitions {
				var b kmsg.RecordBatch
				if err := b.ReadFrom(p.Records); err == nil {
					mu.Lock()
					ids = append(ids, b.ProducerID)
					mu.Unlock()
				}
			}
		}
		return nil, nil, false
	})
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	k := NewKafka(cl, KafkaOptions{})
	t.Cleanup(k.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var named []Record
	for i := range 30 {
		named = append(named, Record{Partition: int32(i % 3), Key: []byte(fmt.Sprintf("k%d", i)), Value: []byte(fmt.Sprintf("v%d", i)), Headers: []Header{{Key: "h", Value: []byte{0xff, byte(i)}}}})
	}
	named[4].Key = nil
	if err := k.ProduceBatch(ctx, "t", named); err != nil {
		t.Fatal(err)
	}
	read := func(p int32) (out []Record) {
		if err := k.Scan(ctx, "t", p, 0, func(r Record) bool { out = append(out, r); return true }); err != nil {
			t.Fatal(err)
		}
		return out
	}
	for p := range int32(3) {
		got := read(p)
		if len(got) != 10 {
			t.Fatalf("partition %d: %d messages", p, len(got))
		}
		for j, rec := range got {
			i := j*3 + int(p)
			if string(rec.Value) != fmt.Sprintf("v%d", i) || len(rec.Headers) != 1 || rec.Headers[0].Value[1] != byte(i) {
				t.Fatalf("partition %d, message %d: %+v", p, j, rec)
			}
			if i == 4 && rec.Key != nil || i != 4 && string(rec.Key) != fmt.Sprintf("k%d", i) {
				t.Fatalf("key of %d: %q", i, rec.Key)
			}
		}
	}
	mu.Lock()
	if len(ids) == 0 {
		t.Fatal("no produce request seen")
	}
	for _, id := range ids {
		if id < 0 {
			t.Errorf("a batch without producer id: not idempotent")
		}
	}
	mu.Unlock()

	// By key: a key always goes to one partition.
	var keyed []Record
	for i := range 12 {
		keyed = append(keyed, Record{Partition: -1, Key: []byte(fmt.Sprintf("key-%d", i%4)), Value: []byte(fmt.Sprintf("n%d", i))})
	}
	if err := k.ProduceBatch(ctx, "t", keyed); err != nil {
		t.Fatal(err)
	}
	where := map[string]int32{}
	n := 0
	for p := range int32(3) {
		for _, rec := range read(p)[10:] {
			n++
			if q, ok := where[string(rec.Key)]; ok && q != p {
				t.Errorf("%s on %d and %d", rec.Key, q, p)
			}
			where[string(rec.Key)] = p
		}
	}
	if n != 12 {
		t.Errorf("%d keyed messages", n)
	}
	// A mix of the two is refused before anything is sent; nothing is a no-op.
	if err := k.ProduceBatch(ctx, "t", []Record{{Partition: 0, Value: []byte("x")}, {Partition: -1, Value: []byte("y")}}); err == nil {
		t.Error("a mix")
	}
	if err := k.ProduceBatch(ctx, "t", nil); err != nil {
		t.Errorf("nothing: %v", err)
	}
	// A topic that does not exist is an error that says how many were written.
	short, stop := context.WithTimeout(ctx, 3*time.Second)
	defer stop()
	if err := k.ProduceBatch(short, "nowhere", keyed); err == nil {
		t.Error("an unknown topic")
	}
}

// ProduceRecords gives the partition and the offset of each record, in order, headers kept, and on a
// key without a partition the one that KeyPartition said; a mix of records with and without a partition
// is refused before anything is written.
func TestProduceRecordsOnAFakeBroker(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(5, "t"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	k := NewKafka(cl, KafkaOptions{})
	t.Cleanup(k.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var keyed []Record
	for i := range 10 {
		keyed = append(keyed, Record{Partition: -1, Key: []byte(fmt.Sprintf("cus-%d", i*31)), Value: []byte(fmt.Sprint(i)), Headers: []Header{{Key: "h", Value: []byte("x")}}})
	}
	got, err := k.ProduceRecords(ctx, "t", keyed)
	if err != nil || len(got) != len(keyed) {
		t.Fatalf("produce: %v %v", got, err)
	}
	for i, w := range got {
		if w.Err != nil || int(w.Partition) != kafkaclient.KeyPartition(keyed[i].Key, 5) {
			t.Errorf("record %d: %+v, KeyPartition %d", i, w, kafkaclient.KeyPartition(keyed[i].Key, 5))
		}
		var seen []Record
		_ = k.Scan(ctx, "t", w.Partition, w.Offset, func(r Record) bool { seen = append(seen, r); return false })
		if len(seen) != 1 || string(seen[0].Value) != fmt.Sprint(i) || len(seen[0].Headers) != 1 {
			t.Errorf("record %d read back at %d/%d: %+v", i, w.Partition, w.Offset, seen)
		}
	}
	if got, err := k.ProduceRecords(ctx, "t", []Record{{Partition: 1, Value: []byte("a")}, {Partition: -1, Value: []byte("b")}}); err == nil {
		t.Errorf("a mix: %+v", got)
	}
}
