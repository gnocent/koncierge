package kafkaclient

import (
	"context"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// The start of the partitions moves to the offsets asked and Kafka gives it
// back; a refused partition is named, the others are done.
func TestDeleteRecordsMovesTheStart(t *testing.T) {
	fc, cl := fake(t)
	ctx := context.Background()
	prod, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.DefaultProduceTopic("a"), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		t.Fatal(err)
	}
	defer prod.Close()
	for p := range int32(2) {
		for range 5 {
			if err := prod.ProduceSync(ctx, &kgo.Record{Partition: p, Value: []byte("m")}).FirstErr(); err != nil {
				t.Fatal(err)
			}
		}
	}
	starts, err := cl.DeleteRecords(ctx, "a", map[int32]int64{0: 2, 1: 5})
	if err != nil || starts[0] != 2 || starts[1] != 5 {
		t.Fatalf("starts %v: %v", starts, err)
	}
	got, _, err := cl.StartOffsets(ctx, []string{"a"})
	if err != nil || got["a"][0] != 2 || got["a"][1] != 5 {
		t.Errorf("the log starts at %v: %v", got, err)
	}
	// Past the end: Kafka refuses that partition and the other still goes.
	starts, err = cl.DeleteRecords(ctx, "a", map[int32]int64{0: 99, 1: 5})
	if err == nil || !strings.Contains(err.Error(), "a/0") || !strings.Contains(err.Error(), "OFFSET_OUT_OF_RANGE") {
		t.Errorf("past the end: %v", err)
	}
	if _, bad := starts[0]; bad || starts[1] != 5 {
		t.Errorf("starts %v", starts)
	}
}

// The refusal of a topic kept by compaction only says why.
func TestDeleteRecordsSaysWhyAPolicyRefuses(t *testing.T) {
	fc, cl := fake(t)
	fc.Fault(kfake.Fault{Keys: []kmsg.Key{kmsg.DeleteRecords}, Topic: "a", Err: kerr.PolicyViolation, Count: -1})
	_, err := cl.DeleteRecords(context.Background(), "a", map[int32]int64{0: 0})
	if err == nil || !strings.Contains(err.Error(), "POLICY_VIOLATION") || !strings.Contains(err.Error(), "cleanup.policy") || !strings.Contains(err.Error(), "a/0") {
		t.Errorf("policy: %v", err)
	}
}
