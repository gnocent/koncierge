package sim

import (
	"context"
	"fmt"
	"math"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// defaultPerBatch is the number of messages of a batch of a partition that no shape tells.
const defaultPerBatch = 50

// What the records of the demonstration weigh once compressed, in percent of their size (the sample of a real cluster tells its own).
const (
	gainLz4  = 45
	gainZstd = 30
)

// BatchShape fixes how a partition holds its batches: PerBatch messages in each (defaultPerBatch when 0), the Codec of the
// batches (the compression of the attributes, 0 to 4; a partition without shape follows the compression the topic is seeded with), and
// Denied for a topic whose Read right the account lacks (the Fetch is refused).
type BatchShape struct {
	PerBatch int
	Codec    int
	Denied   bool
}

// SetBatches sets the shape of the batches of a partition of a topic; false when it does not exist.
func (c *Cluster) SetBatches(topic string, partition int32, s BatchShape) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, _, err := c.locate(topic, partition)
	if err != nil {
		return false
	}
	p.batches = &s
	return true
}

// BatchesOf counts the batches of the partitions of a topic from the offsets given (source.BatchReader), as one Fetch of
// kafkaclient.BatchesBytes would: whole batches of the shape of the partition, the last one cut when the bytes run out, counted
// on its header. A compressed message weighs 40 % of its size. A partition without a leader has failed; an unknown topic is an error.
func (c *Cluster) BatchesOf(ctx context.Context, topic string, from map[int32]int64) (map[int32]kafkaclient.BatchRead, error) {
	now, err := c.readTime(ctx)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.anyUp() {
		return nil, errNoBroker
	}
	if c.byName[topic] == nil {
		return nil, fmt.Errorf("sim: no topic %q", topic)
	}
	out := make(map[int32]kafkaclient.BatchRead, len(from))
	for id, offset := range from {
		p, tp, err := c.locate(topic, id)
		if err != nil || p.leader < 0 {
			out[id] = kafkaclient.BatchRead{Failed: true}
			continue
		}
		var shape BatchShape
		codec := int(recordMeta(topic, id).Compression)
		if p.batches != nil {
			shape, codec = *p.batches, p.batches.Codec
		}
		if shape.Denied {
			out[id] = kafkaclient.BatchRead{Denied: true}
			continue
		}
		per := tp.perBatchOf(p)
		weight := tp.msgBytes
		if codec != 0 {
			weight = max(weight*2/5, 1)
		}
		left := p.endAt(now) - max(offset, tp.startAt(p, now))
		var n kafkaclient.BatchCount
		var sizes kafkaclient.BatchSizes
		var gain kafkaclient.BatchGain
		// the batches alternate between the two whole numbers around the mean, so that the mean holds
		first := int64(math.Floor(float64(max(offset, 0)) / per))
		for i := int64(0); left > 0; i++ {
			records := min(int64(math.Floor(float64(first+i+1)*per))-int64(math.Floor(float64(first+i)*per)), left)
			size := 61 + records*weight
			// the first batch comes whole, whatever its size; a later one that does not fit is cut, and counted on its header
			n.Cut = n.Batches > 0 && n.Bytes+size > kafkaclient.BatchesBytes
			n.Batches++
			n.Records += records
			sizes.Add(records)
			n.Bytes += size
			if codec == 0 && !n.Cut && n.Bytes <= kafkaclient.GainMax {
				// a whole uncompressed batch: its records weigh gainLz4 and gainZstd of their size once compressed
				body := size - 61
				gain.Batches++
				gain.Sample += size
				gain.Lz4 += 61 + body*gainLz4/100
				gain.Zstd += 61 + body*gainZstd/100
			}
			left -= records
			switch codec {
			case 0:
				n.Codecs.None++
			case 1:
				n.Codecs.Gzip++
			case 2:
				n.Codecs.Snappy++
			case 3:
				n.Codecs.Lz4++
			case 4:
				n.Codecs.Zstd++
			default:
				n.Codecs.Other++
			}
			if n.Cut || n.Bytes >= kafkaclient.BatchesBytes {
				break
			}
		}
		out[id] = kafkaclient.BatchRead{BatchCount: n, PerBatch: sizes, Gain: gain}
	}
	return out, nil
}

var _ source.BatchReader = (*Cluster)(nil)
