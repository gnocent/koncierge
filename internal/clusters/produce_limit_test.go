package clusters

import (
	"fmt"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/source"
)

// batchOnTheWire encodes a message as a batch of one record with the encoder of kmsg (not the formula under test), headers
// and the header of Koncierge included, and gives its size: what the broker compares with max.message.bytes.
func batchOnTheWire(rec source.Record, entry int64) int {
	r := kmsg.Record{Key: rec.Key, Value: rec.Value}
	for _, h := range rec.Headers {
		r.Headers = append(r.Headers, kmsg.Header{Key: h.Key, Value: h.Value})
	}
	r.Headers = append(r.Headers, kmsg.Header{Key: producedHeader, Value: []byte(fmt.Sprintf("act-%d", entry))})
	r.Length = int32(len(r.AppendTo(nil)) - 1) // the length that was written as 0 (one byte) is not part of what it counts
	b := kmsg.RecordBatch{Magic: 2, NumRecords: 1, Records: r.AppendTo(nil)}
	b.Length = int32(len(b.AppendTo(nil)) - 12) // the first offset and the length itself are not counted in the length
	return len(b.AppendTo(nil))
}

// The limit of the topic is compared with what Kafka counts: the batch, its header, the framing of the record and the
// header that Koncierge adds. The messages whose batch is over the limit are blocked at the preview, never let through; the
// ones that fit are let through, the count being long by the digits of the number of the entry of the journal at most.
func TestProduceCountsTheBatchThatKafkaWillCount(t *testing.T) {
	r := produceRig(t)
	limit := "1000"
	r.apply(actionBody{Kind: actTopicConfig, Topic: "orders", Config: map[string]*string{"max.message.bytes": &limit}})
	r.run(2)
	oracle := func(m producedMessage) int {
		rec := recordOf(-1, encoded{value: []byte(m.Value), key: []byte(m.Key)}, m.Headers)
		if m.Key == "" {
			rec.Key = nil
		}
		return batchOnTheWire(rec, 7)
	}
	// What the formula says is what kmsg writes, for the entry that is longest (the count is the upper bound of every entry).
	for _, m := range []producedMessage{{Value: "v"}, {Key: "k", Value: strings.Repeat("v", 200)}, {Key: strings.Repeat("k", 130), Value: strings.Repeat("v", 20000), Headers: map[string]string{"a": "1", "trace-id": strings.Repeat("t", 300)}}} {
		rec := recordOf(-1, encoded{value: []byte(m.Value), key: []byte(m.Key)}, m.Headers)
		if m.Key == "" {
			rec.Key = nil
		}
		if got, want := batchBytes(rec), batchOnTheWire(rec, 9_223_372_036_854_775_807); got != want {
			t.Errorf("batchBytes(%d key, %d value, %d headers) = %d, kmsg writes %d", len(m.Key), len(m.Value), len(m.Headers), got, want)
		}
	}
	// Around the limit: the biggest value that a real batch of 1000 bytes holds, with an entry of the journal of 1 digit.
	biggest := 0
	for n := 800; n < 1100; n++ {
		if oracle(producedMessage{Value: strings.Repeat("x", n)}) <= 1000 {
			biggest = n
		}
	}
	for _, n := range []int{biggest + 1, biggest + 2, 1000 - recordBatchOverhead} { // the last is what the count of before let through
		p := r.plan(actionBody{Kind: actProduce, Topic: "orders", Value: strings.Repeat("x", n)})
		if !p.blockedBy("message_too_large") {
			t.Errorf("a value of %d bytes makes a batch of %d bytes, over the 1000 of the topic, and the preview lets it through", n, oracle(producedMessage{Value: strings.Repeat("x", n)}))
		}
	}
	// The margin: a message that fits by more than the digits of the entry (18 bytes at most) is not refused for them.
	if p := r.plan(actionBody{Kind: actProduce, Topic: "orders", Value: strings.Repeat("x", biggest-18)}); p.blockedBy("message_too_large") {
		t.Errorf("a value of %d bytes fits by 18 bytes or more and is refused: %+v", biggest-18, p.Blockers)
	}
	// With a key and headers of its own, the framing of the key and of every header is counted.
	m := producedMessage{Key: "key-1", Value: strings.Repeat("x", 900), Headers: map[string]string{"trace-id": "t-1", "source": "recette"}}
	if oracle(m) <= 1000 {
		t.Fatalf("the test wants a message over the limit: %d", oracle(m))
	}
	if p := r.plan(actionBody{Kind: actProduce, Topic: "orders", Key: m.Key, Value: m.Value, Headers: m.Headers}); !p.blockedBy("message_too_large") {
		t.Error("a message with a key and headers over the limit by its framing is let through")
	}
}

// Messages that each fit under the limit of the topic pass the preview whatever their sum for a partition: the preview counts
// each message, since the client cuts its batches under the limit (TestProduceRecordsKeepsItsBatchesUnderTheLimitOfTheTopic
// in kafkaclient, which writes them on a fake broker that enforces the limit), and the gesture is written.
func TestProduceMessagesThatEachFitPassWhateverTheirSumForAPartition(t *testing.T) {
	r := produceRig(t)
	limit := "20000"
	r.apply(actionBody{Kind: actTopicConfig, Topic: "orders", Config: map[string]*string{"max.message.bytes": &limit}})
	r.run(2)
	body := actionBody{Kind: actProduce, Topic: "orders", Messages: make([]producedMessage, 60)}
	for i := range body.Messages {
		body.Messages[i] = producedMessage{Key: "same-key", Value: strings.Repeat(string(rune('a'+i%26)), 15_000)}
	}
	p := r.plan(body)
	if len(p.Blockers) != 0 {
		t.Fatalf("each message is 15 kB under a limit of 20 kB: %+v", p.Blockers)
	}
	if status, out := r.executeWith(body, r.planMap(body)); status != 200 {
		t.Errorf("%d %.300s", status, out)
	}
}
