package source

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
)

// The source reads a log with transactions as a replay needs: the markers are given as
// such, the aborted messages are left out, and the stable offsets say where a
// transaction still open begins.
func TestTheKafkaSourceReadsCommittedAndTellsTheStableOffsets(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "t"))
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

	rec := func(v string) *kgo.Record { return &kgo.Record{Topic: "t", Partition: 0, Value: []byte(v)} }
	plain, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		t.Fatal(err)
	}
	defer plain.Close()
	transaction := func(id string, end *kgo.TransactionEndTry, values ...string) {
		t.Helper()
		tx, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.TransactionalID(id), kgo.RecordPartitioner(kgo.ManualPartitioner()))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(tx.Close)
		if err := tx.BeginTransaction(); err != nil {
			t.Fatal(err)
		}
		for _, v := range values {
			if err := tx.ProduceSync(ctx, rec(v)).FirstErr(); err != nil {
				t.Fatal(err)
			}
		}
		if end != nil {
			if err := tx.EndTransaction(ctx, *end); err != nil {
				t.Fatal(err)
			}
		}
	}
	commit, abort := kgo.TryCommit, kgo.TryAbort
	if err := plain.ProduceSync(ctx, rec("a"), rec("b")).FirstErr(); err != nil { // 0, 1
		t.Fatal(err)
	}
	transaction("t1", &abort, "dropped-1", "dropped-2") // 2, 3, marker 4
	transaction("t2", &commit, "kept")                  // 5, marker 6
	transaction("t3", nil, "pending")                   // 7

	start, stable, err := k.StableOffsets(ctx, "t")
	if err != nil || start[0] != 0 || stable[0] != 7 {
		t.Fatalf("stable offsets: %v %v %v", start, stable, err)
	}
	end, err := k.Offsets(ctx, []string{"t"}, []string{})
	if err != nil || end.End["t"][0] != 8 {
		t.Fatalf("end: %+v %v", end, err)
	}

	var values []string
	var markers []int64
	if err := k.ScanCommitted(ctx, "t", 0, 0, func(r Record) bool {
		if r.Control {
			markers = append(markers, r.Offset)
			return true
		}
		values = append(values, string(r.Value))
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(values) != "[a b kept]" || fmt.Sprint(markers) != "[4 6]" {
		t.Errorf("values %v, markers %v", values, markers)
	}
	// A topic that is not there has nothing to give, and no error.
	if start, stable, err := k.StableOffsets(ctx, "nowhere"); err != nil || len(start) != 0 || len(stable) != 0 {
		t.Errorf("unknown topic: %v %v %v", start, stable, err)
	}
}
