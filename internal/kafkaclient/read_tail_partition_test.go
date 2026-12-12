package kafkaclient

import (
	"context"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"

	"koncierge/internal/config"
)

// A tail of one partition gives what is written on that partition from now on, and nothing of the others.
func TestTailPartition(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(3, "t"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	cl, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	producer, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(producer.Close)
	write := func(partition int32, value string) {
		t.Helper()
		if err := producer.ProduceSync(context.Background(), &kgo.Record{Topic: "t", Partition: partition, Value: []byte(value)}).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}
	write(1, "before")

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	got := make(chan string, 10)
	done := make(chan error, 1)
	go func() {
		done <- cl.TailPartition(ctx, "t", 1, func(r *kgo.Record) bool {
			got <- string(r.Value) + "@" + string(rune('0'+r.Partition))
			return len(got) < 2
		})
	}()
	// The tail takes the end when it starts: write until it reads.
	deadline := time.After(15 * time.Second)
	for i := 0; ; i++ {
		write(0, "other")
		write(1, "mine")
		select {
		case v := <-got:
			if v != "mine@1" {
				t.Fatalf("a tail of the partition 1 gave %q", v)
			}
			cancel()
			<-done
			return
		case <-time.After(300 * time.Millisecond):
		case <-deadline:
			t.Fatal("nothing read")
		}
	}
}

func TestTailPartitionRefusesNoPartition(t *testing.T) {
	cl := &Client{}
	if err := cl.TailPartition(context.Background(), "t", -1, func(*kgo.Record) bool { return false }); err == nil {
		t.Error("partition -1 is the whole topic: that is Tail")
	}
}
