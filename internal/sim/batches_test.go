package sim

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/kafkaclient"
)

func TestBatchesOf(t *testing.T) {
	now := time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)
	c := NewSpec(Spec{Topics: []TopicSpec{
		{Name: "t", Partitions: 4, RF: 3, RateMsgsPerSec: 60, Age: time.Hour, Even: true, MsgBytes: 1000, Batches: map[int]BatchShape{
			1: {PerBatch: 10, Codec: 4}, 2: {Denied: true}, 3: {PerBatch: 5000, Codec: 1}}},
		{Name: "vide", Partitions: 1, RF: 3},
	}}, clock.NewManual(now))
	ctx := context.Background()
	got, err := c.BatchesOf(ctx, "t", map[int32]int64{0: 0, 1: 0, 2: 0, 3: 0, 9: 0})
	if err != nil {
		t.Fatal(err)
	}
	if g := got[0]; g.Batches == 0 || g.Records == 0 || g.Codecs.None != g.Batches || g.Records > g.Batches*defaultPerBatch {
		t.Errorf("default shape: %+v", g)
	}
	if g := got[1]; g.Codecs.Zstd != g.Batches || g.Records > g.Batches*10 || !g.Cut {
		t.Errorf("small compressed batches fill the fetch and the last is cut: %+v", g)
	}
	if !got[2].Denied {
		t.Errorf("denied: %+v", got[2])
	}
	if g := got[3]; g.Batches != 1 || g.Cut || g.Bytes <= kafkaclient.BatchesBytes || g.Codecs.Gzip != 1 {
		t.Errorf("a first batch bigger than the fetch comes whole: %+v", g)
	}
	if !got[9].Failed {
		t.Errorf("unknown partition: %+v", got[9])
	}
	if v, err := c.BatchesOf(ctx, "vide", map[int32]int64{0: 0}); err != nil || v[0].Batches != 0 || v[0].Failed {
		t.Errorf("empty topic: %+v %v", v, err)
	}
	if _, err := c.BatchesOf(ctx, "autre", map[int32]int64{0: 0}); err == nil {
		t.Error("unknown topic must be an error")
	}
}

func TestBatchesOfGainOnlyForUncompressedBatches(t *testing.T) {
	now := time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)
	c := NewSpec(Spec{Topics: []TopicSpec{
		{Name: "t", Partitions: 2, RF: 3, RateMsgsPerSec: 60, Age: time.Hour, Even: true, MsgBytes: 1000, Batches: map[int]BatchShape{1: {PerBatch: 10, Codec: 4}}},
	}}, clock.NewManual(now))
	got, err := c.BatchesOf(context.Background(), "t", map[int32]int64{0: 0, 1: 0})
	if err != nil {
		t.Fatal(err)
	}
	g := got[0].Gain
	if g.Batches == 0 || g.Sample == 0 || g.Zstd >= g.Lz4 || g.Lz4 >= g.Sample {
		t.Errorf("uncompressed batches: zstd under lz4 under the sample: %+v", g)
	}
	if g.Sample > got[0].Bytes || g.Batches > got[0].Batches {
		t.Errorf("the sample is part of what was read: %+v of %+v", g, got[0].BatchCount)
	}
	if got[1].Gain != (kafkaclient.BatchGain{}) {
		t.Errorf("compressed batches give no gain: %+v", got[1].Gain)
	}
}
