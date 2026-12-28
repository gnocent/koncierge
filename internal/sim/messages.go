package sim

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/source"
)

// A simulated log has no stored messages: each record is computed from its
// topic, partition and offset, so that the same offset always reads the same.

var orderStatus = []string{"created", "paid", "shipped", "delivered", "cancelled"}

func mix(topic string, partition int32, offset int64) uint64 {
	h := fnv.New64a()
	h.Write([]byte(topic))
	var b [12]byte
	for i := 0; i < 4; i++ {
		b[i] = byte(partition >> (8 * i))
	}
	for i := 0; i < 8; i++ {
		b[4+i] = byte(offset >> (8 * i))
	}
	h.Write(b[:])
	return h.Sum64()
}

// Wire gives the value of a simulated message the wire format of a Schema
// Registry: it is given the topic, the hash that the content is drawn from, the
// offset and the key, and answers the bytes of the value, or false for a topic
// that keeps its JSON.
type Wire func(topic string, h uint64, offset int64, key string) ([]byte, bool)

// fetchRecords is how many records a fetch of the simulator gives: what SetFetchDelay is told for.
const fetchRecords = 500

// SetFetchDelay makes each fetch of a partition (fetchRecords records) of a read take this long, as a distant broker would; zero
// (the default) answers at once. A reading that is stopped does not wait for the end of it.
func (c *Cluster) SetFetchDelay(d time.Duration) {
	c.mu.Lock()
	c.fetchDelay = d
	c.mu.Unlock()
}

// SetWire has the messages of some topics written in the wire format of a
// registry from now on; nil returns to JSON. A cluster with no wire reads as it
// always did.
func (c *Cluster) SetWire(w Wire) {
	c.mu.Lock()
	c.wire = w
	c.mu.Unlock()
}

// recordMeta is what the batches of a partition say of how they were written: one producer for each partition (an id that the topic
// and the partition give), an epoch and a leader epoch that follow the partition, the compression that the topic is bench-seeded with.
func recordMeta(topic string, partition int32) source.RecordMeta {
	r := mix(topic, partition, -1)
	m := source.RecordMeta{Known: true, ProducerID: 5000 + int64(r%4000), ProducerEpoch: int16(r >> 20 % 3), LeaderEpoch: int32(partition % 4), TimestampType: 0}
	switch topic {
	case "orders":
		m.Compression = 4
	case "payments":
		m.Compression = 3
	case "clickstream":
		m.Compression = 2
	}
	return m
}

// record computes the message of an offset, shaped like the bench seeds it.
func record(topic string, partition int32, offset int64, at time.Time, wire Wire, avg int64) source.Record {
	r := mix(topic, partition, offset)
	out := source.Record{Partition: partition, Offset: offset, Timestamp: at.UnixMilli(), Meta: recordMeta(topic, partition)}
	var key string
	var value any
	switch topic {
	case "orders":
		key = fmt.Sprintf("C%04d", 1+r%400)
		value = map[string]any{"order_id": fmt.Sprintf("O%d", 100000+offset), "customer": key,
			"status": orderStatus[r%uint64(len(orderStatus))], "amount": float64(500+r%90000) / 100, "currency": "EUR"}
	case "payments":
		key = fmt.Sprintf("P%05d", offset)
		value = map[string]any{"payment_id": key, "order_id": fmt.Sprintf("O%d", 100000+r%3000), "ok": r%20 != 0}
	case "legacy-events":
		out.Value = []byte("legacy-" + strconv.FormatInt(offset, 10))
		return out
	default:
		key = fmt.Sprintf("k-%d", r%1000)
		if strings.HasPrefix(topic, "__") { // the topics of Kafka itself hold no business value
			value = map[string]any{"seq": offset, "source": topic}
		}
	}
	out.Key = []byte(key)
	if value != nil {
		out.Value, _ = json.Marshal(value)
	} else {
		out.Value = valueOf(topic, r, offset, at, len(key), avg)
	}
	if wire != nil {
		if b, ok := wire(topic, r, offset, key); ok {
			out.Value = b
		}
	}
	return out
}

// timeOf is the date of an offset at now: its time of production for a
// message written by hand; for a message present at creation, spread before it
// at the rate it was made with; otherwise the millisecond at which the
// production (generatedAt: phases, bursts, noise) reached it, never after now,
// so that it grows with the offset.
func (p *partition) timeOf(offset int64, now time.Time) time.Time {
	k, hand := p.writtenBefore(offset)
	var t time.Time
	switch g := offset - int64(k); {
	case hand:
		t = p.produced[k].at
	case g < p.base:
		t = p.created.Add(-time.Duration(float64(p.base-g) / max(p.rate0, 1) * float64(time.Second)))
	default:
		return p.reachedAt(g, now)
	}
	if t.After(now) {
		return now
	}
	return t
}

// reachedAt is the first millisecond of [creation, now] at which the generated
// log holds more than g messages, now when it never does. Dichotomy:
// generatedAt never goes back.
func (p *partition) reachedAt(g int64, now time.Time) time.Time {
	lo, hi := p.created.UnixMilli(), now.UnixMilli()
	for lo < hi {
		mid := lo + (hi-lo)/2
		if p.generatedAt(time.UnixMilli(mid).UTC()) > g {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	if t := time.UnixMilli(lo).UTC(); t.Before(now) {
		return t
	}
	return now
}

// writtenBefore counts the messages written by hand before offset and says
// whether offset is one of them.
func (p *partition) writtenBefore(offset int64) (int, bool) {
	k := sort.Search(len(p.produced), func(i int) bool { return p.produced[i].rec.Offset >= offset })
	return k, k < len(p.produced) && p.produced[k].rec.Offset == offset
}

// locate reads the bounds of a partition under the lock.
func (c *Cluster) locate(name string, id int32) (*partition, *topic, error) {
	tp := c.byName[name]
	if tp == nil {
		return nil, nil, fmt.Errorf("sim: no topic %q", name)
	}
	i := slices.IndexFunc(tp.parts, func(p partition) bool { return p.id == id })
	if i < 0 {
		return nil, nil, fmt.Errorf("sim: %s has no partition %d", name, id)
	}
	return &tp.parts[i], tp, nil
}

// Scan reads a partition from an offset up to its end.
func (c *Cluster) Scan(ctx context.Context, topic string, partition int32, from int64, fn func(source.Record) bool) error {
	now, err := c.readTime(ctx)
	if err != nil {
		return err
	}
	c.mu.Lock()
	p, tp, err := c.locate(topic, partition)
	if err != nil {
		c.mu.Unlock()
		return err
	}
	if p.leader < 0 {
		c.mu.Unlock()
		return errors.New("sim: no leader for this partition")
	}
	start, end := tp.startAt(p, now), p.endAt(now)
	view := *p
	view.produced = slices.Clone(p.produced)
	wire, delay, avg := c.wire, c.fetchDelay, tp.msgBytes
	c.mu.Unlock()
	for o := max(from, start); o < end; o++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if delay > 0 && (o-max(from, start))%fetchRecords == 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
			}
		}
		var rec source.Record
		if k, ok := view.writtenBefore(o); ok {
			rec = view.produced[k].rec
		} else {
			rec = record(topic, partition, o, view.timeOf(o, now), wire, avg)
		}
		if !fn(rec) {
			return nil
		}
	}
	return nil
}

// ScanCommitted is Scan: the simulated logs hold no transaction.
func (c *Cluster) ScanCommitted(ctx context.Context, topic string, partition int32, from int64, fn func(source.Record) bool) error {
	return c.Scan(ctx, topic, partition, from, fn)
}

// ScanCommittedTo is Scan up to the stable offset given, which is the end here.
func (c *Cluster) ScanCommittedTo(ctx context.Context, topic string, partition int32, from, stable int64, fn func(source.Record) bool) error {
	return c.Scan(ctx, topic, partition, from, func(rec source.Record) bool {
		return rec.Offset < stable && fn(rec)
	})
}

// StableOffsets gives the start and the end of each partition of a topic: no
// transaction is ever open here, the last stable offset is the end.
func (c *Cluster) StableOffsets(ctx context.Context, topic string) (start, stable map[int32]int64, err error) {
	s, err := c.Offsets(ctx, []string{topic}, []string{})
	if err != nil {
		return nil, nil, err
	}
	return s.Start[topic], s.End[topic], nil
}

// tailEvery is the period of a tail on the simulator.
const tailEvery = 500 * time.Millisecond

// Tail reads what is written on a topic from now on, every partition.
func (c *Cluster) Tail(ctx context.Context, topic string, fn func(source.Record) bool) error {
	return c.tail(ctx, topic, -1, fn)
}

// TailPartition is Tail of one partition.
func (c *Cluster) TailPartition(ctx context.Context, topic string, partition int32, fn func(source.Record) bool) error {
	return c.tail(ctx, topic, partition, fn)
}

// tail follows a topic, or one partition of it (partition 0 or more).
func (c *Cluster) tail(ctx context.Context, topic string, only int32, fn func(source.Record) bool) error {
	ends := func() (map[int32]int64, error) {
		s, err := c.Offsets(ctx, []string{topic}, []string{})
		if err != nil {
			return nil, err
		}
		end, ok := s.End[topic]
		if !ok {
			return nil, fmt.Errorf("sim: unknown topic %q", topic)
		}
		if only >= 0 {
			last, ok := end[only]
			if !ok {
				return nil, fmt.Errorf("sim: unknown partition %d of %q", only, topic)
			}
			return map[int32]int64{only: last}, nil
		}
		return end, nil
	}
	next, err := ends()
	if err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-c.clk.After(tailEvery):
		}
		end, err := ends()
		if err != nil {
			return err
		}
		for p, last := range end {
			more := true
			err := c.Scan(ctx, topic, p, next[p], func(r source.Record) bool {
				if r.Offset >= last { // written since: the next turn takes it
					return false
				}
				more = fn(r)
				return more
			})
			if err != nil {
				return err
			}
			if !more {
				return nil
			}
			next[p] = last
		}
	}
}

// OffsetAfter gives the first offset at or after a date.
func (c *Cluster) OffsetAfter(ctx context.Context, topic string, partition int32, ms int64) (int64, error) {
	now, err := c.readTime(ctx)
	if err != nil {
		return 0, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	p, tp, err := c.locate(topic, partition)
	if err != nil {
		return 0, err
	}
	at := time.UnixMilli(ms).UTC()
	start, end := tp.startAt(p, now), p.endAt(now)
	if !at.After(p.timeOf(start, now)) {
		return start, nil
	}
	// Dichotomy: timeOf grows with the offset.
	lo, hi := start, end
	for lo < hi {
		mid := lo + (hi-lo)/2
		if p.timeOf(mid, now).Before(at) {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo, nil
}

// topicKey is a setting of a topic that the simulator knows: its type, the name under which the broker reads it,
// the default of Kafka, and the entry of the file of the broker that gives it a value (the simulator's brokers
// all share it: log.retention.hours = 168, a min ISR).
type topicKey struct {
	key, typ, broker, def string
	fileName, fileValue   string
}

// fileFor gives the value of the topic when the file of the broker sets it: retention.ms comes from the hours.
func (k topicKey) fileFor(v string) string {
	if k.key == "retention.ms" {
		h, _ := strconv.ParseInt(v, 10, 64)
		return strconv.FormatInt(h*3600*1000, 10)
	}
	return v
}

var topicKeys = []topicKey{
	{key: "cleanup.policy", typ: "LIST", broker: "log.cleanup.policy", def: "delete"},
	{key: "retention.ms", typ: "LONG", broker: "log.retention.ms", def: "604800000", fileName: "log.retention.hours", fileValue: "168"},
	{key: "retention.bytes", typ: "LONG", broker: "log.retention.bytes", def: "-1"},
	{key: "segment.bytes", typ: "INT", broker: "log.segment.bytes", def: "1073741824"},
	{key: "min.insync.replicas", typ: "INT", broker: "min.insync.replicas", def: "1", fileName: "min.insync.replicas"},
	{key: "max.message.bytes", typ: "INT", broker: "message.max.bytes", def: "1048588"},
	{key: "compression.type", typ: "STRING", broker: "compression.type", def: "producer"},
}

// TopicConfig lists the configuration of a topic: what is set on it, then
// the broker defaults that matter, each with its type and its chain of synonyms.
func (c *Cluster) TopicConfig(_ context.Context, topic string) ([]source.ConfigEntry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	tp := c.byName[topic]
	if tp == nil {
		return nil, fmt.Errorf("sim: no topic %q", topic)
	}
	var out []source.ConfigEntry
	for _, k := range topicKeys {
		e := source.ConfigEntry{Key: k.key, Value: k.def, Source: source.ConfigDefault, Type: k.typ}
		// The chain of Kafka: the topic, the file of the broker (log.retention.hours = 168), the default of Kafka.
		if v, ok := tp.config[k.key]; ok {
			e.Value, e.Source = v, source.ConfigDynamicTopic
			e.Synonyms = append(e.Synonyms, source.ConfigSynonym{Name: k.key, Value: v, Source: source.ConfigDynamicTopic})
		}
		if k.fileName != "" {
			f := source.ConfigSynonym{Name: k.fileName, Value: k.fileValue, Source: source.ConfigStaticBroker}
			if k.key == "min.insync.replicas" {
				f.Value = strconv.Itoa(int(defaultMinISR))
			}
			e.Synonyms = append(e.Synonyms, f)
			if e.Source == source.ConfigDefault { // the simulator has always called it a default: the chain tells more
				e.Value = k.fileFor(f.Value)
			}
		}
		e.Synonyms = append(e.Synonyms, source.ConfigSynonym{Name: k.broker, Value: k.def, Source: source.ConfigDefault})
		out = append(out, e)
	}
	for key, v := range tp.config { // a key outside the table: set on the topic, no chain
		if !slices.ContainsFunc(topicKeys, func(k topicKey) bool { return k.key == key }) {
			out = append(out, source.ConfigEntry{Key: key, Value: v, Source: source.ConfigDynamicTopic})
		}
	}
	source.SortConfig(out)
	return out, nil
}
