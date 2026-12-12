package kafkaclient

import (
	"context"
	"encoding/binary"
	"errors"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// batchHeader is the size of the header of a RecordBatch v2 (offset 8, length 4, epoch 4, magic 1, crc 4,
// attributes 2, last offset delta 4, two dates 16, producer 8+2, sequence 4, count of records 4).
const batchHeader = 61

// BatchesBytes is what one Fetch of BatchesOf asks of a partition. Kafka answers a first batch bigger than that
// in whole (documentation of max.partition.fetch.bytes), so a partition may give more, one batch more.
const BatchesBytes = 1 << 20

// BatchCodecs counts batches by compression codec (the three low bits of the attributes: 0 none, 1 gzip, 2 snappy,
// 3 lz4, 4 zstd; anything else is Other).
type BatchCodecs struct{ None, Gzip, Snappy, Lz4, Zstd, Other int64 }

// BatchCount is what the headers of the batches of an answer tell, and nothing of what they hold: numbers only.
// A batch counts as soon as its 61 bytes of header are there, even cut at the end of the answer (its size, and its
// count of records, come from the header). Control batches (transaction markers) are counted apart and are not
// in Batches. Unreadable is set when a header is not one of a batch (magic other than 2, a length too short): the
// count stops there and what follows is not read.
type BatchCount struct {
	Batches, Records, Bytes int64
	Control                 int64
	Codecs                  BatchCodecs
	Cut                     bool
	Unreadable              bool
}

// CountBatches reads the headers of the batches of b, as a Fetch returns them, without decoding a record.
// BatchSizes counts batches by their number of records: exactly up to 255, and above that only their number and their records
// (so that no map or slice is held).
type BatchSizes struct {
	Per               [256]int64
	Over, OverRecords int64
}

// Add notes one batch of that many records.
func (z *BatchSizes) Add(records int64) {
	if records < 256 {
		z.Per[records]++
		return
	}
	z.Over++
	z.OverRecords += records
}

// Merge adds the counts of another partition.
func (z *BatchSizes) Merge(o BatchSizes) {
	for i, n := range o.Per {
		z.Per[i] += n
	}
	z.Over += o.Over
	z.OverRecords += o.OverRecords
}

func CountBatches(b []byte) BatchCount {
	n, _ := CountBatchesPer(b)
	return n
}

// CountBatchesPer is CountBatches that also counts the batches by their number of records (the header says it): the median
// and the spread of the messages per batch come from it.
func CountBatchesPer(b []byte) (BatchCount, BatchSizes) {
	var n BatchCount
	var per BatchSizes
	for len(b) >= batchHeader {
		length := int64(int32(binary.BigEndian.Uint32(b[8:12])))
		if length < batchHeader-12 || b[16] != 2 {
			n.Unreadable = true
			return n, per
		}
		attrs := binary.BigEndian.Uint16(b[21:23])
		records := int64(int32(binary.BigEndian.Uint32(b[57:61])))
		size := length + 12
		if attrs&0x20 != 0 {
			n.Control++
		} else {
			n.Batches++
			n.Records += max(records, 0)
			n.Bytes += size
			per.Add(max(records, 0))
			switch attrs & 7 {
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
		}
		if size > int64(len(b)) {
			n.Cut = true
			return n, per
		}
		b = b[size:]
	}
	return n, per
}

// BatchRead is the answer for one partition: the count of its batches, or why there is none. Denied is a refusal
// of the right to read the topic (TOPIC_AUTHORIZATION_FAILED); Failed is any other failure or silence. Neither
// holds a message, a key or a text.
type BatchRead struct {
	BatchCount
	PerBatch       BatchSizes
	Gain           BatchGain
	Denied, Failed bool
}

// BatchesOf reads, for each partition of a topic, up to BatchesBytes from the offset given and counts the
// headers of the batches it gets (see CountBatches). One Fetch per partition, to its leader, all at once; the
// bytes are dropped as soon as they are counted. The error is for a topic that cannot be located; a partition
// that cannot be read says so in its BatchRead.
func (c *Client) BatchesOf(ctx context.Context, topic string, from map[int32]int64) (map[int32]BatchRead, error) {
	meta, err := c.adm.Metadata(ctx, topic)
	if err != nil {
		return nil, err
	}
	detail, ok := meta.Topics[topic]
	if !ok {
		return nil, errors.New("unknown topic")
	}
	if detail.Err != nil {
		return nil, detail.Err
	}
	out := make(map[int32]BatchRead, len(from))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for partition, offset := range from {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := BatchRead{Failed: true}
			if led, ok := detail.Partitions[partition]; ok && led.Err == nil && led.Leader >= 0 {
				r = c.batchesOne(ctx, c.cl.Broker(int(led.Leader)), topic, detail.ID, partition, offset)
			}
			mu.Lock()
			out[partition] = r
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out, nil
}

type fetcher interface {
	RetriableRequest(ctx context.Context, req kmsg.Request) (kmsg.Response, error)
}

func (c *Client) batchesOne(ctx context.Context, b fetcher, topic string, id [16]byte, partition int32, offset int64) BatchRead {
	req := kmsg.NewPtrFetchRequest()
	req.MaxWaitMillis = int32(500 * time.Millisecond / time.Millisecond)
	req.MinBytes = 1
	req.MaxBytes = BatchesBytes
	rt := kmsg.NewFetchRequestTopic()
	rt.Topic, rt.TopicID = topic, id
	rp := kmsg.NewFetchRequestTopicPartition()
	rp.Partition, rp.FetchOffset, rp.PartitionMaxBytes = partition, offset, BatchesBytes
	rt.Partitions = append(rt.Partitions, rp)
	req.Topics = append(req.Topics, rt)
	resp, err := b.RetriableRequest(ctx, req)
	if err != nil {
		return BatchRead{Failed: true}
	}
	answer, ok := resp.(*kmsg.FetchResponse)
	if !ok || kerr.ErrorForCode(answer.ErrorCode) != nil {
		return BatchRead{Failed: true}
	}
	for _, t := range answer.Topics {
		for _, p := range t.Partitions {
			if p.Partition != partition {
				continue
			}
			switch e := kerr.ErrorForCode(p.ErrorCode); {
			case errors.Is(e, kerr.TopicAuthorizationFailed):
				return BatchRead{Denied: true}
			case e != nil:
				return BatchRead{Failed: true}
			}
			n, per := CountBatchesPer(p.RecordBatches)
			return BatchRead{BatchCount: n, PerBatch: per, Gain: GainOf(p.RecordBatches)}
		}
	}
	return BatchRead{Failed: true}
}
