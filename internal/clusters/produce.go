package clusters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/twmb/franz-go/pkg/kbin"

	"koncierge/internal/api"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// The bounds of a gesture of message.produce, and the header that Koncierge adds to what it writes.
const (
	// maxProducedMessages and maxProducedBytes bound a gesture: the messages, and the encoded bytes
	// (keys, values and headers typed, what is sent in the end) of all of them together.
	maxProducedMessages = 100
	maxProducedBytes    = 1 << 20
	// maxActionBody is what the body of a message.produce may weigh: a gesture of maxProducedBytes in JSON,
	// each byte of which may be written as an escape of six. The body of any other action keeps the
	// limit of the API, actionBodyDefault (see decodeAction).
	maxActionBody     = 8 << 20
	actionBodyDefault = 1 << 20
	// producedHeader is the header of every message that Koncierge writes, and tells the readers of the
	// topic that it did not come from an application.
	producedHeader = "koncierge-produced"
	// recordBatchOverhead is the header of a batch of Kafka, as the broker counts it (the 12 bytes of the log
	// included): 8 first offset, 4 length, 4 leader epoch, 1 magic, 4 CRC, 2 attributes, 4 last offset delta,
	// 8 first and 8 max timestamps, 8 producer id, 2 producer epoch, 4 first sequence, 4 number of records.
	recordBatchOverhead = 61
	// stampValueMax is the longest value that the header koncierge-produced can take: "act-" and the number of the
	// entry of the journal, an int64, which the preview does not know yet. Counting the longest never undercounts.
	stampValueMax = len("act-") + 19
)

// batchBytes is what max.message.bytes bounds for a message that goes alone in its batch, as the broker counts it
// (the size of the batch, not of the message): the header of the batch, then the record as franz-go writes it, which is
// a length (varint), the attributes (1 byte), the deltas of the timestamp and of the offset (varints, 0 for the first
// record: 1 byte each), the key and the value each with its length (varint), and the headers, counted and each with the
// lengths of its name and of its value (varints). The headers are the ones typed and the one that Koncierge adds
// (koncierge-produced, whose value is counted at its longest). The batch is not compressed here: a compressed batch is
// never larger, so the count is an upper bound, short by nothing. Several messages that go to one partition share a
// batch only up to the limit of the topic: the client is given that limit when it writes (kafkaclient.ProduceRecords) and
// cuts its batches under it, so that a message that fits alone is never refused for the ones that go with it.
func batchBytes(rec source.Record) int {
	n := 1 + 1 + 1 + // attributes, timestamp delta, offset delta
		kbin.VarintLen(int32(len(rec.Key))) + len(rec.Key) +
		kbin.VarintLen(int32(len(rec.Value))) + len(rec.Value) +
		kbin.VarintLen(int32(len(rec.Headers)+1))
	for _, h := range rec.Headers {
		n += kbin.VarintLen(int32(len(h.Key))) + len(h.Key) + kbin.VarintLen(int32(len(h.Value))) + len(h.Value)
	}
	n += kbin.VarintLen(int32(len(producedHeader))) + len(producedHeader) + kbin.VarintLen(int32(stampValueMax)) + stampValueMax
	return recordBatchOverhead + kbin.VarintLen(int32(n)) + n
}

// producedMessage is one message of a message.produce: the text of its key and of its value, and its
// headers, which are text too.
type producedMessage struct {
	Key     string            `json:"key,omitempty"`
	Value   string            `json:"value,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

// produced gives the messages of a gesture: the list, or the one message of the first form.
func (b actionBody) produced() []producedMessage {
	if b.Messages != nil {
		return b.Messages
	}
	return []producedMessage{{Key: b.Key, Value: b.Value, Headers: b.Headers}}
}

// produceOpen refuses message.produce on a cluster that did not open it: the answer of a closed
// cluster, with a code that says which door.
func (h *handlers) produceOpen(w http.ResponseWriter, r *http.Request, c *Cluster, kind string) bool {
	if kind == actProduce && !c.Cfg.Actions.Produce {
		h.s.Fail(w, r, api.Error(http.StatusForbidden, "produce_actions_disabled", "this cluster does not open the writing of messages: its configuration does not set actions.produce"))
		return false
	}
	return true
}

// checkProduced refuses what a message.produce cannot be made of, and the fields of a message.produce
// on another kind, where they would be ignored.
func checkProduced(b actionBody) error {
	if b.Kind != actProduce {
		if b.Messages != nil {
			return api.BadRequest("messages applies to message.produce, not to " + b.Kind)
		}
		return nil
	}
	if b.Messages != nil {
		if n := len(b.Messages); n < 1 || n > maxProducedMessages {
			return api.Error(http.StatusBadRequest, "produce_batch_size", "a gesture writes 1 to "+strconv.Itoa(maxProducedMessages)+" messages, not "+strconv.Itoa(n))
		}
		if b.Key != "" || b.Value != "" || b.Headers != nil {
			return api.BadRequest("messages, or key, value and headers: not both")
		}
	}
	return nil
}

// recordOf is the record that a message makes: its headers in the order of their names, as the same
// every time (some consumers read them by position).
func recordOf(partition int32, e encoded, headers map[string]string) source.Record {
	rec := source.Record{Partition: partition, Value: e.value, Key: e.key}
	for _, k := range slices.Sorted(maps.Keys(headers)) {
		rec.Headers = append(rec.Headers, source.Header{Key: k, Value: []byte(headers[k])})
	}
	return rec
}

func planProduce(ctx context.Context, c *Cluster, topo *source.Topology, b actionBody, masked bool) (*prepared, error) {
	tp, err := existing(topo, b.Topic)
	if err != nil {
		return nil, err
	}
	p := &prepared{plan: planOut{Target: b.Topic}}
	partition := int32(-1)
	if b.Partition != nil {
		partition = *b.Partition
		if partition < 0 || int(partition) >= len(tp.Partitions) {
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "unknown_partition", Detail: strconv.Itoa(int(partition))})
		}
	}
	// The limit of a message that the topic sets itself: the broker refuses a batch above it (see batchBytes
	// for what is counted). A topic that does not set it takes the default of its broker, which is not known
	// here: nothing is promised then.
	maxMessage, _ := strconv.Atoi(tp.Config["max.message.bytes"])
	list := b.Messages != nil
	enc := newProduceEncoder(ctx, c, p, b)
	var recs []source.Record
	var shown []map[string]any
	var sums []map[string]string // what only the one who previews reads (see digested)
	total := 0
	for i, m := range b.produced() {
		var index *int
		if list {
			index = &i
		}
		e := enc.encode(ctx, index, m)
		for name := range m.Headers {
			if strings.EqualFold(name, producedHeader) {
				// It can only come from the server: it carries the entry of the journal.
				p.plan.Blockers = append(p.plan.Blockers, note{Code: "produce_header_reserved", Detail: producedHeader + " is added by Koncierge: it cannot be typed", Index: index})
			}
		}
		rec := recordOf(partition, e, m.Headers)
		headerSize := 0
		for _, h := range rec.Headers {
			headerSize += len(h.Key) + len(h.Value)
		}
		size := len(rec.Key) + len(rec.Value) + headerSize
		total += size
		if wire := batchBytes(rec); maxMessage > 0 && wire > maxMessage {
			// Whoever is not the author reads the size rounded (see roundedWire).
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "message_too_large", Detail: strconv.Itoa(wire) + " bytes, max.message.bytes of the topic " + strconv.Itoa(maxMessage), safe: roundedWire(wire, maxMessage), Index: index})
		}
		// Where the message goes, as the client will write it: the partition chosen, else the one the
		// key decides (as the Java client hashes it), else the client's own choice, which is not
		// promised: -1.
		shownPartition, by := int(partition), "chosen"
		switch {
		case partition >= 0:
		case rec.Key != nil:
			shownPartition, by = kafkaclient.KeyPartition(rec.Key, len(tp.Partitions)), "key"
		default:
			shownPartition, by = -1, "client"
		}
		// No digest of the key or of the value here: it is added where it may be (see digested, journalAfter).
		s := map[string]any{"key": m.Key, "size": len(rec.Value), "partition": shownPartition, "partition_by": by,
			"key_size": len(rec.Key), "header_size": headerSize, "bytes": size, "conformity": e.conformity}
		if list {
			s["index"] = i
		}
		if e.valueInfo != nil {
			s["value_schema"] = e.valueInfo
		}
		if e.keyInfo != nil {
			s["key_schema"] = e.keyInfo
		}
		sums = append(sums, digestsOf(rec, e))
		recs, shown = append(recs, rec), append(shown, s)
	}
	if total > maxProducedBytes {
		return nil, api.Error(http.StatusBadRequest, "produce_batch_bytes", "a gesture writes "+strconv.Itoa(maxProducedBytes)+" bytes at most, encoded, keys, values and headers together: this one is "+strconv.Itoa(total))
	}
	// The preview of the first form is the one message; that of a list is the gesture, and says that
	// Kafka writes it message by message.
	var whole map[string]any
	if list {
		whole = map[string]any{"count": len(shown), "bytes": total, "atomic": false, "partitions": len(tp.Partitions), "header": producedHeader, "header_value": "audit_entry"}
		if maxMessage > 0 {
			whole["max_message_bytes"] = maxMessage
		}
		if enc.value != nil && enc.value.info != nil {
			whole["value_schema"] = enc.value.info
		}
		if enc.key != nil && enc.key.info != nil {
			whole["key_schema"] = enc.key.info
		}
		if len(shown) > 1 {
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "not_atomic", Detail: "the messages are written one by one: a failure in the middle leaves the ones before it written"})
		}
	}
	// assemble is the `after` that these summaries of the messages make.
	assemble := func(msgs []map[string]any) any {
		if !list {
			return msgs[0]
		}
		a := maps.Clone(whole)
		a["messages"] = msgs
		return a
	}
	// What each reader and each record has of the summaries (see digested): the preview (no digest), the one of the person who
	// types the gesture (the key, the digests), the journal and the preview that a request keeps.
	digests := digested(shown, sums)
	p.plan.After = assemble(shown)
	authorAfter := assemble(digests)
	p.journal, p.kept = journalAfter(assemble, shown, digests, enc.key != nil, masked)
	p.forAuthor = func(pl planOut) planOut {
		pl.After = authorAfter
		return pl
	}
	p.content = func(ctx context.Context, mv *maskView) []producedContent {
		return readProduced(ctx, c, b.Topic, b.produced(), recs, mv)
	}
	p.basis = map[string]any{"topic": tp.ID + "/" + strconv.Itoa(len(tp.Partitions)), "schemas": enc.basis}
	p.runAudited = func(ctx context.Context, entry int64) (any, error) {
		// The header goes on every record, after the ones typed: the number of the entry of the journal,
		// never the name of the person.
		stamp := source.Header{Key: producedHeader, Value: []byte("act-" + strconv.FormatInt(entry, 10))}
		sent := make([]source.Record, len(recs))
		for i, rec := range recs {
			sent[i] = rec
			sent[i].Headers = append(slices.Clone(rec.Headers), stamp)
		}
		recs := sent
		if !list {
			part, offset, err := c.src.Produce(ctx, b.Topic, recs[0])
			if err != nil {
				// Kafka may have written it all the same, unless it says it refused it.
				return nil, uncertain(err)
			}
			return map[string]any{"partition": part, "offset": offset}, nil
		}
		written, err := c.src.ProduceRecords(ctx, b.Topic, recs)
		if err != nil {
			return nil, err // nothing was written
		}
		out := outcomeOf(written, shown)
		if out.Written == 0 && out.Unknown == 0 {
			return out, fmt.Errorf("no message was written, Kafka refused them all: %s", out.firstError())
		}
		return out, nil
	}
	return p, nil
}

// digestsOf is the digest of what is sent of a message: of its value ("value"), and of the bytes that a schema made of each side
// that has one ("value_schema", "key_schema").
func digestsOf(rec source.Record, e encoded) map[string]string {
	sum := func(b []byte) string {
		h := sha256.Sum256(b)
		return hex.EncodeToString(h[:])
	}
	out := map[string]string{"value": sum(rec.Value)}
	if e.valueInfo != nil {
		out["value_schema"] = sum(rec.Value)
	}
	if e.keyInfo != nil {
		out["key_schema"] = sum(rec.Key)
	}
	return out
}

// digested is the summaries of the messages with, for each, the sha256 of its value and, for each side that a schema encodes, the
// sha256 of the bytes sent. The person who types the gesture reads them in the answer to their own preview, to check what goes out
// against what they hold.
func digested(shown []map[string]any, sums []map[string]string) []map[string]any {
	out := make([]map[string]any, len(shown))
	for i := range shown {
		m := maps.Clone(shown[i])
		m["sha256"] = sums[i]["value"]
		for _, side := range []string{"value_schema", "key_schema"} {
			if info, ok := m[side].(map[string]any); ok && sums[i][side] != "" {
				info = maps.Clone(info)
				info["sha256"] = sums[i][side]
				m[side] = info
			}
		}
		out[i] = m
	}
	return out
}

// contentWithheld is what an entry of the journal, or a preview that a request keeps, says when the topic is masked: the key and the
// digests are not kept (see journalAfter). A stable field, which the screen of the journal tells in words.
const contentWithheld = "masking"

// journalAfter gives the `after` that the journal keeps and the one that a request keeps of its preview. The decision is taken
// when the entry is written, on the rules of the masking in force then: a rule added later does not rewrite the journal.
//   - No rule of the masking aims at the topic (not for anyone): there is nothing to protect, and the journal keeps what it did before
//     the corrections of the review: the key typed (not when a schema encodes it: the digest of what was sent stands for it) and the
//     sha256 of each message. A request keeps the digests too, and not the key: its content is erased once it is decided.
//   - A rule aims at the topic, on the key, the value or a header: neither the key nor a digest, for everyone who reads the
//     journal would read them, and a field that has few values would be found again from a digest; `content_withheld` says so.
func journalAfter(assemble func([]map[string]any) any, shown, digests []map[string]any, keyEncoded, masked bool) (journal, kept any) {
	if masked {
		mark := func(a any) any {
			m := maps.Clone(a.(map[string]any))
			m["content_withheld"] = contentWithheld
			return m
		}
		return mark(assemble(withoutKeys(shown))), mark(assemble(shown))
	}
	if keyEncoded {
		return assemble(withoutKeys(digests)), assemble(digests)
	}
	return assemble(digests), assemble(digests)
}

// producedResult is what became of one message of a gesture.
type producedResult struct {
	Index int `json:"index"`
	// State is written (acknowledged by Kafka, at Partition and Offset), refused (Kafka did not take it,
	// Error says why) or unknown (no answer: Kafka may have written it all the same).
	State string `json:"state"`
	// Partition is where the message is, when written; else where the preview said it goes, when it said.
	Partition *int32 `json:"partition,omitempty"`
	Offset    *int64 `json:"offset,omitempty"`
	Error     string `json:"error,omitempty"`
}

// producedOutcome is the result of a gesture of several messages: the messages Kafka acknowledged with
// their partition and offset, and the ones it did not. Status is "written" when all are, "partial"
// when some are not: the gesture is neither a success nor an error, and the messages written stay
// written.
type producedOutcome struct {
	Status   string           `json:"status"`
	Total    int              `json:"total"`
	Written  int              `json:"written"`
	Refused  int              `json:"refused"`
	Unknown  int              `json:"unknown"`
	Messages []producedResult `json:"messages"`
}

func outcomeOf(written []source.Written, shown []map[string]any) *producedOutcome {
	out := &producedOutcome{Total: len(written), Messages: make([]producedResult, len(written))}
	for i, w := range written {
		m := producedResult{Index: i}
		switch {
		case w.Err == nil:
			part, offset := w.Partition, w.Offset
			m.State, m.Partition, m.Offset = "written", &part, &offset
			out.Written++
		default:
			m.State, m.Error = "refused", w.Err.Error()
			if w.Unsure {
				m.State = "unknown"
				out.Unknown++
			} else {
				out.Refused++
			}
			if part, ok := shown[i]["partition"].(int); ok && part >= 0 {
				p := int32(part)
				m.Partition = &p
			}
		}
		out.Messages[i] = m
	}
	out.Status = "written"
	if out.Written < out.Total {
		out.Status = "partial"
	}
	return out
}

func (o *producedOutcome) firstError() string {
	for _, m := range o.Messages {
		if m.Error != "" {
			return "message " + strconv.Itoa(m.Index) + ": " + m.Error
		}
	}
	return ""
}

// warning is what the answer says besides the result of a gesture that Kafka took in part: the numbers,
// so that no one reads a success.
func (o *producedOutcome) warning() *note {
	return &note{Code: "partial_write", Detail: fmt.Sprintf("%d of %d messages written; %d refused, %d with no answer (they may be written): the ones written stay written, and writing the gesture again would write them twice",
		o.Written, o.Total, o.Refused, o.Unknown)}
}

// short is what a request for approval keeps of the result: the numbers, not the messages.
func (o *producedOutcome) short() string {
	return fmt.Sprintf(`{"status":%q,"total":%d,"written":%d,"refused":%d,"unknown":%d}`, o.Status, o.Total, o.Written, o.Refused, o.Unknown)
}

// Partial makes a gesture of messages that Kafka took in part a partial result; a gesture written whole is not one.
func (o *producedOutcome) Partial() *partialEnd {
	if o.Status != "partial" {
		return nil
	}
	return &partialEnd{State: "partial", Warning: o.warning()}
}

// withoutKeys is what the journal and the requests keep of the summaries of the messages: the key typed leaves, whether or
// not a schema encodes it. A rule of the masking may aim at the key, and everyone who reads the journal would read it.
func withoutKeys(shown []map[string]any) []map[string]any {
	out := make([]map[string]any, len(shown))
	for i, s := range shown {
		out[i] = maps.Clone(s)
		delete(out[i], "key")
	}
	return out
}
