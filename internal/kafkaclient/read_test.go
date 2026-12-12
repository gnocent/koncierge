package kafkaclient

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
)

// short holds 5 messages and lists an end offset of 10: the scan reads the 5,
// then nothing comes.
func short(t *testing.T) *Client {
	t.Helper()
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "s"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	prod, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.DefaultProduceTopic("s"))
	if err != nil {
		t.Fatal(err)
	}
	defer prod.Close()
	for range 5 {
		if err := prod.ProduceSync(context.Background(), &kgo.Record{Value: []byte("m")}).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}
	fc.ControlKey(int16(kmsg.ListOffsets), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.ListOffsetsRequest)
		resp := req.ResponseKind().(*kmsg.ListOffsetsResponse)
		for _, tp := range r.Topics {
			out := kmsg.NewListOffsetsResponseTopic()
			out.Topic = tp.Topic
			for _, p := range tp.Partitions {
				res := kmsg.NewListOffsetsResponseTopicPartition()
				res.Partition, res.Offset, res.LeaderEpoch = p.Partition, 10, 0
				out.Partitions = append(out.Partitions, res)
			}
			resp.Topics = append(resp.Topics, out)
		}
		return resp, nil, true
	})
	cl, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return cl
}

// A silence before the end offset is no end of the partition.
func TestAScanIdleBeforeTheEndSaysSo(t *testing.T) {
	cl := short(t)
	read := 0
	err := cl.Scan(context.Background(), "s", 0, 0, func(*kgo.Record) bool { read++; return true })
	if !errors.Is(err, ErrScanIdle) || read != 5 {
		t.Errorf("%d read: %v", read, err)
	}
}

// A budget that runs out while a poll waits is no end of the partition either.
func TestAScanOutOfTimeSaysSo(t *testing.T) {
	cl := short(t)
	ctx, cancel := context.WithTimeout(context.Background(), scanIdle/2)
	defer cancel()
	err := cl.Scan(ctx, "s", 0, 0, func(*kgo.Record) bool { return true })
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%v", err)
	}
}

// Reaching the end stays a plain end.
func TestAScanToTheEndIsNoError(t *testing.T) {
	fc, cl := fake(t)
	prod, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.DefaultProduceTopic("a"), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		t.Fatal(err)
	}
	defer prod.Close()
	for range 3 {
		if err := prod.ProduceSync(context.Background(), &kgo.Record{Value: []byte("m")}).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}
	read := 0
	start := time.Now()
	if err := cl.Scan(context.Background(), "a", 0, 0, func(*kgo.Record) bool { read++; return true }); err != nil || read != 3 {
		t.Errorf("%d read: %v", read, err)
	}
	if time.Since(start) >= scanIdle {
		t.Error("the end waited for a silence")
	}
}

// One listing gives the offsets at a date of every partition of several
// topics, the same as the listing partition by partition.
func TestOffsetsAfterListsTopicsAtOnce(t *testing.T) {
	fc, cl := fake(t)
	prod, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		t.Fatal(err)
	}
	defer prod.Close()
	ctx := context.Background()
	for _, topic := range []string{"a", "b"} {
		for p := range int32(2) {
			for range 3 + p {
				if err := prod.ProduceSync(ctx, &kgo.Record{Topic: topic, Partition: p, Value: []byte("m")}).FirstErr(); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	for _, ms := range []int64{0, time.Now().Add(time.Hour).UnixMilli()} {
		got, err := cl.OffsetsAfter(ctx, []string{"a", "b"}, ms)
		if err != nil {
			t.Fatal(err)
		}
		for _, topic := range []string{"a", "b"} {
			for p := range int32(2) {
				want, err := cl.OffsetAfter(ctx, topic, p, ms)
				if err != nil {
					t.Fatal(err)
				}
				if o, ok := got[topic][p]; !ok || o != want {
					t.Errorf("at %d, %s/%d: %d (%v), want %d", ms, topic, p, o, ok, want)
				}
			}
		}
	}
	if got, err := cl.OffsetsAfter(ctx, nil, 0); err != nil || len(got) != 0 {
		t.Errorf("no topic: %v %v", got, err)
	}
}
