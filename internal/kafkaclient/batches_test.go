package kafkaclient

import (
	"context"
	"encoding/binary"
	"reflect"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
)

// batch makes a batch header of the attributes and count of records given, with a body so that the whole is size bytes.
func batch(attrs uint16, records int32, size int) []byte {
	b := make([]byte, size)
	binary.BigEndian.PutUint32(b[8:12], uint32(size-12))
	b[16] = 2
	binary.BigEndian.PutUint16(b[21:23], attrs)
	binary.BigEndian.PutUint32(b[57:61], uint32(records))
	return b
}

func cat(parts ...[]byte) []byte {
	var out []byte
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func TestCountBatchesCodecsAndControl(t *testing.T) {
	got := CountBatches(cat(batch(0, 2, 100), batch(1, 3, 100), batch(2, 4, 100), batch(3, 5, 100), batch(4, 6, 100), batch(7, 1, 100), batch(0x20, 1, 80)))
	want := BatchCount{Batches: 6, Records: 21, Bytes: 600, Control: 1, Codecs: BatchCodecs{1, 1, 1, 1, 1, 1}}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestCountBatchesCountsACutBatchOnItsHeader(t *testing.T) {
	whole := cat(batch(0, 2, 100), batch(3, 7, 1000))
	got := CountBatches(whole[:100+70])
	if got.Batches != 2 || got.Records != 9 || got.Bytes != 1100 || !got.Cut || got.Unreadable {
		t.Errorf("a batch cut after its header: %+v", got)
	}
	got = CountBatches(whole[:100+60]) // header incomplete: not counted
	if got.Batches != 1 || got.Cut {
		t.Errorf("a header cut: %+v", got)
	}
}

func TestCountBatchesStopsOnAnUnknownMagicOrLength(t *testing.T) {
	bad := batch(0, 1, 100)
	bad[16] = 1
	got := CountBatches(cat(batch(0, 1, 100), bad, batch(0, 1, 100)))
	if got.Batches != 1 || !got.Unreadable {
		t.Errorf("magic 1: %+v", got)
	}
	short := batch(0, 1, 100)
	binary.BigEndian.PutUint32(short[8:12], 10)
	if got := CountBatches(short); !got.Unreadable || got.Batches != 0 {
		t.Errorf("a length too short: %+v", got)
	}
}

func TestBatchReadHoldsNumbersOnly(t *testing.T) {
	var walk func(reflect.Type)
	walk = func(ty reflect.Type) {
		switch ty.Kind() {
		case reflect.String, reflect.Slice, reflect.Map, reflect.Interface, reflect.Pointer:
			t.Errorf("%s holds a %s", ty, ty.Kind())
		case reflect.Struct:
			for i := 0; i < ty.NumField(); i++ {
				walk(ty.Field(i).Type)
			}
		}
	}
	walk(reflect.TypeOf(BatchRead{}))
}

// batchesFake answers every Fetch with what answer gives for the partition.
func batchesFake(t *testing.T, answer func(p int32) (code int16, data []byte, wait time.Duration)) *Client {
	t.Helper()
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(3, "a"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	fc.ControlKey(int16(kmsg.Fetch), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.FetchRequest)
		resp := req.ResponseKind().(*kmsg.FetchResponse)
		for _, tp := range r.Topics {
			rt := kmsg.NewFetchResponseTopic()
			rt.Topic, rt.TopicID = tp.Topic, tp.TopicID
			for _, p := range tp.Partitions {
				code, data, wait := answer(p.Partition)
				time.Sleep(wait)
				rp := kmsg.NewFetchResponseTopicPartition()
				rp.Partition, rp.ErrorCode, rp.RecordBatches = p.Partition, code, data
				rt.Partitions = append(rt.Partitions, rp)
			}
			resp.Topics = append(resp.Topics, rt)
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

func TestBatchesOfCountsOneFetchPerPartition(t *testing.T) {
	cl := batchesFake(t, func(p int32) (int16, []byte, time.Duration) {
		switch p {
		case 0:
			return 0, cat(batch(0, 2, 100), batch(3, 5, 4<<20)), 0 // a single batch of 4 MiB, whole
		case 1:
			return kerr.TopicAuthorizationFailed.Code, nil, 0
		}
		return kerr.UnknownServerError.Code, nil, 0
	})
	got, err := cl.BatchesOf(context.Background(), "a", map[int32]int64{0: 0, 1: 0, 2: 0})
	if err != nil {
		t.Fatal(err)
	}
	if g := got[0]; g.Batches != 2 || g.Records != 7 || g.Bytes != 100+4<<20 || g.Codecs.Lz4 != 1 || g.Failed || g.Denied {
		t.Errorf("partition 0: %+v", g)
	}
	if !got[1].Denied || got[1].Failed {
		t.Errorf("partition 1 must be denied: %+v", got[1])
	}
	if !got[2].Failed || got[2].Denied {
		t.Errorf("partition 2 must have failed: %+v", got[2])
	}
}

func TestBatchesOfSaysASilentBrokerAsFailed(t *testing.T) {
	cl := batchesFake(t, func(int32) (int16, []byte, time.Duration) { return 0, nil, 3 * time.Second })
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	got, err := cl.BatchesOf(ctx, "a", map[int32]int64{0: 0})
	if err != nil {
		t.Fatal(err)
	}
	if !got[0].Failed {
		t.Errorf("a silence must be a failure: %+v", got[0])
	}
}

// gainBatch makes an uncompressed batch whose records are n repeated bytes (so that they compress well).
func gainBatch(attrs uint16, records int32, n int) []byte {
	b := batch(attrs, records, batchHeader+n)
	for i := batchHeader; i < len(b); i++ {
		b[i] = byte('a' + i%3)
	}
	return b
}

func TestGainOfCompressesOnlyWholeUncompressedBatches(t *testing.T) {
	whole := cat(gainBatch(0, 10, 4000), gainBatch(3, 10, 4000), gainBatch(0x20, 1, 100), gainBatch(0, 5, 2000), gainBatch(0, 5, 3000))
	cut := whole[:len(whole)-100]
	g := GainOf(cut)
	if g.Batches != 2 || g.Sample != 2*batchHeader+6000 {
		t.Fatalf("uncompressed whole batches only: %+v", g)
	}
	if g.Lz4 <= 2*batchHeader || g.Lz4 >= g.Sample || g.Zstd <= 2*batchHeader || g.Zstd >= g.Sample {
		t.Errorf("repeated bytes must shrink and keep the headers: %+v", g)
	}
	if none := GainOf(cat(gainBatch(3, 10, 4000), gainBatch(4, 10, 4000))); none != (BatchGain{}) {
		t.Errorf("compressed batches are not estimated: %+v", none)
	}
}

func TestGainOfStopsAtItsCeiling(t *testing.T) {
	one := gainBatch(0, 1, GainMax/2-batchHeader)
	g := GainOf(cat(one, one, one))
	if g.Batches != 2 || g.Sample != GainMax {
		t.Errorf("the ceiling holds two of three: %+v", g)
	}
}
