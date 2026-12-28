package sim

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/source"
)

func scanAll(t *testing.T, c *Cluster, topic string, partition int32, from int64) []source.Record {
	t.Helper()
	var out []source.Record
	err := c.Scan(context.Background(), topic, partition, from, func(r source.Record) bool {
		out = append(out, r)
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestScanReadsTheLog(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC))
	c, err := New("small", clk)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	sample, err := c.Offsets(ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	end := sample.End["orders"][2]
	if end < 100 {
		t.Fatalf("end of orders/2: %d", end)
	}
	got := scanAll(t, c, "orders", 2, 100)
	if int64(len(got)) != end-100 || got[0].Offset != 100 || got[len(got)-1].Offset != end-1 {
		t.Fatalf("%d records from 100, end %d", len(got), end)
	}
	var v map[string]any
	if err := json.Unmarshal(got[0].Value, &v); err != nil || v["currency"] != "EUR" || string(got[0].Key) != v["customer"] {
		t.Errorf("record: %s %s: %v", got[0].Key, got[0].Value, err)
	}
	again := scanAll(t, c, "orders", 2, 100)
	if string(again[0].Value) != string(got[0].Value) {
		t.Error("the same offset reads differently")
	}
	for i := 1; i < len(got); i++ {
		if got[i].Timestamp < got[i-1].Timestamp {
			t.Fatalf("time goes back at offset %d", got[i].Offset)
		}
	}
	// A stop at the first record, and a read past the end.
	n := 0
	if err := c.Scan(ctx, "orders", 2, 0, func(source.Record) bool { n++; return false }); err != nil || n != 1 {
		t.Errorf("stop: %d %v", n, err)
	}
	if got := scanAll(t, c, "orders", 2, end+10); len(got) != 0 {
		t.Errorf("past the end: %d", len(got))
	}
	if err := c.Scan(ctx, "nope", 0, 0, func(source.Record) bool { return true }); err == nil {
		t.Error("unknown topic read")
	}
}

func TestOffsetAfterADate(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC))
	c, err := New("small", clk)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	got := scanAll(t, c, "orders", 1, 0)
	mid := got[len(got)/2]
	o, err := c.OffsetAfter(ctx, "orders", 1, mid.Timestamp)
	if err != nil {
		t.Fatal(err)
	}
	if o > mid.Offset || scanAll(t, c, "orders", 1, o)[0].Timestamp < mid.Timestamp {
		t.Errorf("offset %d for the date of offset %d", o, mid.Offset)
	}
	if o, _ := c.OffsetAfter(ctx, "orders", 1, 0); o != got[0].Offset {
		t.Errorf("before the log: %d", o)
	}
	if o, _ := c.OffsetAfter(ctx, "orders", 1, clk.Now().Add(time.Hour).UnixMilli()); o != got[len(got)-1].Offset+1 {
		t.Errorf("after the log: %d", o)
	}
}

func TestConfigs(t *testing.T) {
	c, err := New("small", clock.NewManual(time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	cfg, err := c.TopicConfig(ctx, "audit-log")
	if err != nil {
		t.Fatal(err)
	}
	if cfg[0].Key != "cleanup.policy" || cfg[0].Value != "compact" || cfg[0].Source != source.ConfigDynamicTopic {
		t.Errorf("first entry: %+v", cfg[0])
	}
	if _, err := c.TopicConfig(ctx, "nope"); err == nil {
		t.Error("unknown topic")
	}
	b, err := c.BrokerConfig(ctx, 1)
	if err != nil || len(b) == 0 {
		t.Errorf("broker config: %+v %v", b, err)
	}
}

// The messages present at creation are dated before it: the dates grow with
// the offsets and never pass the present, so that OffsetAfter finds them.
func TestMessagesAtCreationAreDatedBeforeIt(t *testing.T) {
	clk := clock.NewManual(t0)
	c := NewSpec(Spec{Topics: []TopicSpec{{Name: "t", Partitions: 1, RF: 1, RateMsgsPerSec: 1, Messages: 10_000, Age: time.Hour}}}, clk)
	got := scanAll(t, c, "t", 0, 0)
	now := clk.Now().UnixMilli()
	for i, r := range got {
		if r.Timestamp > now {
			t.Fatalf("offset %d dated %d ms in the future", r.Offset, r.Timestamp-now)
		}
		if i > 0 && r.Timestamp < got[i-1].Timestamp {
			t.Fatalf("time goes back at offset %d", r.Offset)
		}
	}
	ctx := context.Background()
	for _, r := range []source.Record{got[5000], got[10_000], got[len(got)-10]} {
		o, err := c.OffsetAfter(ctx, "t", 0, r.Timestamp)
		if err != nil || o > r.Offset || got[o].Timestamp < r.Timestamp {
			t.Errorf("offset %d for the date of offset %d: %v", o, r.Offset, err)
		}
	}
}

func TestAWireWritesSomeTopicsInAnotherFormat(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC))
	plain, err := New("small", clk)
	if err != nil {
		t.Fatal(err)
	}
	wired, err := New("small", clk)
	if err != nil {
		t.Fatal(err)
	}
	var asked []string
	wired.SetWire(func(topic string, h uint64, offset int64, key string) ([]byte, bool) {
		asked = append(asked, topic)
		if topic != "orders" {
			return nil, false
		}
		return []byte{0, 0, 0, 0, 3, byte(h), byte(offset), key[0]}, true
	})
	before := scanAll(t, plain, "orders", 2, 100)[:5]
	after := scanAll(t, wired, "orders", 2, 100)[:5]
	again := scanAll(t, wired, "orders", 2, 100)[:5]
	for i := range after {
		if len(after[i].Value) != 8 || after[i].Value[4] != 3 || after[i].Value[7] != 'C' {
			t.Fatalf("value %d: %v", i, after[i].Value)
		}
		// Only the value changes: the key, the place and the date are the same, and so is the next reading.
		if string(after[i].Key) != string(before[i].Key) || after[i].Offset != before[i].Offset || after[i].Timestamp != before[i].Timestamp {
			t.Errorf("record %d: %+v, was %+v", i, after[i], before[i])
		}
		if string(after[i].Value) != string(again[i].Value) {
			t.Errorf("record %d reads differently the second time", i)
		}
	}
	// A topic the wire leaves is read as without it, and a wire that is removed changes nothing more.
	got, want := scanAll(t, wired, "payments", 0, 0)[:5], scanAll(t, plain, "payments", 0, 0)[:5]
	for i := range got {
		if string(got[i].Value) != string(want[i].Value) {
			t.Errorf("payments %d: %s, want %s", i, got[i].Value, want[i].Value)
		}
	}
	wired.SetWire(nil)
	if back := scanAll(t, wired, "orders", 2, 100)[:5]; string(back[0].Value) != string(before[0].Value) {
		t.Errorf("without the wire: %s", back[0].Value)
	}
	if len(asked) == 0 {
		t.Error("the wire was never asked")
	}
}

// A tail of one partition gives that partition's new messages, in order, and no other's.
func TestTailPartition(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC))
	c, err := New("small", clk)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	stop := make(chan struct{})
	defer close(stop)
	go func() { // time goes on, so that the log grows and the tail looks again
		for {
			select {
			case <-stop:
				return
			case <-time.After(5 * time.Millisecond):
				clk.Advance(2 * time.Second)
			}
		}
	}()
	var got []source.Record
	err = c.TailPartition(ctx, "clickstream", 1, func(r source.Record) bool {
		got = append(got, r)
		return len(got) < 20
	})
	if err != nil || len(got) != 20 {
		t.Fatalf("%d records: %v", len(got), err)
	}
	for i, r := range got {
		if r.Partition != 1 || (i > 0 && r.Offset != got[i-1].Offset+1) {
			t.Fatalf("record %d: partition %d, offset %d after %d", i, r.Partition, r.Offset, got[max(0, i-1)].Offset)
		}
	}
	if err := c.TailPartition(ctx, "clickstream", 99, func(source.Record) bool { return false }); err == nil {
		t.Error("a partition that does not exist is followed")
	}
}

// A cluster that is slow to answer a read takes the delay for each fetch of 500 records, and a reading that is stopped does not wait for it.
func TestScanFetchDelay(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC))
	c, err := New("small", clk)
	if err != nil {
		t.Fatal(err)
	}
	c.SetFetchDelay(40 * time.Millisecond)
	// 1,001 records: three fetches.
	start := time.Now()
	n := 0
	err = c.Scan(context.Background(), "clickstream", 0, 0, func(source.Record) bool { n++; return n < 1001 })
	if err != nil || n != 1001 {
		t.Fatalf("%d records, %v", n, err)
	}
	if took := time.Since(start); took < 110*time.Millisecond {
		t.Errorf("three fetches of 40 ms took %v", took)
	}
	// Stopped during the wait of a fetch: it gives up at once.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	c.SetFetchDelay(5 * time.Second)
	start = time.Now()
	if err := c.Scan(ctx, "clickstream", 0, 0, func(source.Record) bool { return true }); err == nil || time.Since(start) > time.Second {
		t.Errorf("a stopped reading: %v after %v", err, time.Since(start))
	}
}

// The records of the simulator say how they were written: the same producer on a partition, the compression of the topic.
func TestRecordMetaSim(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC))
	c, err := New("small", clk)
	if err != nil {
		t.Fatal(err)
	}
	recs := scanAll(t, c, "orders", 1, 0)
	if len(recs) < 2 || !recs[0].Meta.Known || recs[0].Meta.ProducerID < 5000 || recs[0].Meta.Compression != 4 || recs[0].Meta.LeaderEpoch != 1 || recs[0].Meta.TimestampType != 0 {
		t.Fatalf("meta of the first record: %+v", recs[0].Meta)
	}
	if recs[0].Meta != recs[len(recs)-1].Meta {
		t.Errorf("a partition has one producer: %+v and %+v", recs[0].Meta, recs[len(recs)-1].Meta)
	}
	other := scanAll(t, c, "orders", 2, 0)
	if other[0].Meta.ProducerID == recs[0].Meta.ProducerID && other[0].Meta.LeaderEpoch == recs[0].Meta.LeaderEpoch {
		t.Errorf("two partitions have the same producer and leader: %+v", other[0].Meta)
	}
}

// A topic of the simulator brings the type of its settings and the chain of Kafka: its own value, the file of
// the broker (log.retention.hours = 168), then the default of Kafka.
func TestTopicConfigHasTypesAndSynonyms(t *testing.T) {
	c, err := New("small", clock.NewManual(time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := c.TopicConfig(context.Background(), "audit-log")
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]source.ConfigEntry{}
	for _, e := range cfg {
		byKey[e.Key] = e
	}
	ret := byKey["retention.ms"]
	if ret.Type != "LONG" || ret.Value != "604800000" || len(ret.Synonyms) != 2 {
		t.Fatalf("retention.ms of a topic that does not set it: %+v", ret)
	}
	if f := ret.Synonyms[0]; f.Name != "log.retention.hours" || f.Value != "168" || f.Source != source.ConfigStaticBroker {
		t.Errorf("the file of the broker: %+v", f)
	}
	if d := ret.Synonyms[1]; d.Name != "log.retention.ms" || d.Value != "604800000" || d.Source != source.ConfigDefault {
		t.Errorf("the default of Kafka: %+v", d)
	}
	clean := byKey["cleanup.policy"] // set on audit-log
	if clean.Source != source.ConfigDynamicTopic || len(clean.Synonyms) != 2 || clean.Synonyms[0].Name != "cleanup.policy" || clean.Synonyms[1].Name != "log.cleanup.policy" {
		t.Errorf("cleanup.policy: %+v", clean)
	}
	if clean.Type != "LIST" || byKey["min.insync.replicas"].Type != "INT" {
		t.Errorf("types: %q %q", clean.Type, byKey["min.insync.replicas"].Type)
	}
}

// A message is dated when the production reached it: after changes of rate, the last one is dated within a
// mean interval of the clock, and the dates grow with the offsets.
func TestLastMessageIsDatedNow(t *testing.T) {
	c, clk := burstCluster(t, nil)
	for _, step := range []struct {
		rate  float64
		lasts time.Duration
	}{{2, 30 * time.Minute}, {200, 10 * time.Second}} {
		clk.Advance(time.Hour)
		if err := c.SetTopicRate("t", step.rate); err != nil {
			t.Fatal(err)
		}
		clk.Advance(step.lasts)
	}
	for p, end := range sample(t, c).End["t"] {
		got := scanAll(t, c, "t", p, end-2500) // across the change of rate
		last := time.UnixMilli(got[len(got)-1].Timestamp)
		if age := clk.Now().Sub(last); age < 0 || age > 11*time.Millisecond { // 100 msgs/s by partition
			t.Errorf("partition %d: last message dated %s before the clock", p, age)
		}
		for i := 1; i < len(got); i++ {
			if got[i].Timestamp < got[i-1].Timestamp {
				t.Fatalf("partition %d: offset %d is dated before the one before it", p, got[i].Offset)
			}
		}
	}
}
