package sim

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

func writable(t *testing.T) (*Cluster, *clock.Manual) {
	t.Helper()
	clk := clock.NewManual(time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC))
	c, err := New("small", clk)
	if err != nil {
		t.Fatal(err)
	}
	return c, clk
}

func TestTopicWrites(t *testing.T) {
	c, _ := writable(t)
	ctx := context.Background()
	v := "1"
	if err := c.TopicCreate(ctx, "fresh", 4, 3, map[string]*string{"min.insync.replicas": &v}); err != nil {
		t.Fatal(err)
	}
	topo, err := c.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tp := topo.Topic("fresh")
	if tp == nil || len(tp.Partitions) != 4 || len(tp.Partitions[0].Replicas) != 3 || tp.MinISR != 1 {
		t.Fatalf("created: %+v", tp)
	}
	if err := c.TopicCreate(ctx, "fresh", 1, 1, nil); err == nil {
		t.Error("created twice")
	}
	if err := c.TopicPartitions(ctx, "fresh", 6); err != nil {
		t.Fatal(err)
	}
	two := "2"
	if err := c.TopicAlter(ctx, "fresh", map[string]*string{"min.insync.replicas": &two, "retention.ms": &two}); err != nil {
		t.Fatal(err)
	}
	if err := c.TopicAlter(ctx, "fresh", map[string]*string{"retention.ms": nil}); err != nil {
		t.Fatal(err)
	}
	topo, _ = c.Topology(ctx)
	tp = topo.Topic("fresh")
	if len(tp.Partitions) != 6 || tp.MinISR != 2 || tp.Config["retention.ms"] != "" {
		t.Errorf("altered: %+v", tp)
	}
	if err := c.TopicDelete(ctx, "fresh"); err != nil {
		t.Fatal(err)
	}
	if topo, _ = c.Topology(ctx); topo.Topic("fresh") != nil {
		t.Error("deleted topic still there")
	}
}

func TestProduceIsReadBack(t *testing.T) {
	c, _ := writable(t)
	ctx := context.Background()
	partition, offset, err := c.Produce(ctx, "orders", source.Record{Partition: 3, Key: []byte("k"), Value: []byte(`{"a":1}`)})
	if err != nil || partition != 3 {
		t.Fatalf("produce: %d %d %v", partition, offset, err)
	}
	var got []source.Record
	if err := c.Scan(ctx, "orders", 3, offset, func(r source.Record) bool {
		got = append(got, r)
		return false
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || string(got[0].Key) != "k" || string(got[0].Value) != `{"a":1}` || got[0].Offset != offset {
		t.Errorf("read back: %+v", got)
	}
	sample, _ := c.Offsets(ctx, []string{"orders"}, []string{})
	if sample.End["orders"][3] != offset+1 {
		t.Errorf("end %d after offset %d", sample.End["orders"][3], offset)
	}
	if p, _, err := c.Produce(ctx, "orders", source.Record{Partition: -1, Key: []byte("k")}); err != nil || p < 0 {
		t.Errorf("by key: %d %v", p, err)
	}
}

func TestOffsetWrites(t *testing.T) {
	c, _ := writable(t)
	ctx := context.Background()
	if err := c.OffsetsCommit(ctx, "billing", map[string]map[int32]int64{"orders": {0: 1}}); err == nil {
		t.Error("committed on a group with members")
	}
	if err := c.OffsetsCommit(ctx, "analytics", map[string]map[int32]int64{"orders": {0: 7}}); err != nil {
		t.Fatal(err)
	}
	sample, _ := c.Offsets(ctx, nil, nil)
	if sample.Commits["analytics"]["orders"][0] != 7 {
		t.Errorf("commit: %v", sample.Commits["analytics"]["orders"])
	}
	// A new group only has what was committed.
	if err := c.OffsetsCommit(ctx, "fresh-group", map[string]map[int32]int64{"orders": {1: 9}}); err != nil {
		t.Fatal(err)
	}
	sample, _ = c.Offsets(ctx, nil, nil)
	if got := sample.Commits["fresh-group"]["orders"]; len(got) != 1 || got[1] != 9 {
		t.Errorf("new group: %v", got)
	}
	if err := c.OffsetsDelete(ctx, "fresh-group", map[string][]int32{"orders": {1}}); err != nil {
		t.Fatal(err)
	}
	sample, _ = c.Offsets(ctx, nil, nil)
	if len(sample.Commits["fresh-group"]) != 0 {
		t.Errorf("after delete: %v", sample.Commits["fresh-group"])
	}
	if err := c.OffsetsDelete(ctx, "billing", map[string][]int32{"orders": {0}}); err == nil {
		t.Error("deleted on a group with members")
	}
}

// A message written by hand moves neither the past of the log nor its start
// until it is older than the retention.
func TestProduceKeepsTheHistory(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC))
	c := NewSpec(Spec{Topics: []TopicSpec{{Name: "t", Partitions: 1, RF: 1, RateMsgsPerSec: 10, Retention: time.Hour, Age: 2 * time.Hour}}}, clk)
	ctx := context.Background()
	before := sample(t, c)
	start := before.Start["t"][0]
	old := scanAll(t, c, "t", 0, start)
	_, offset, err := c.Produce(ctx, "t", source.Record{Partition: 0, Value: []byte("x")})
	if err != nil || offset != before.End["t"][0] {
		t.Fatalf("produced at %d, end was %d: %v", offset, before.End["t"][0], err)
	}
	after := sample(t, c)
	if after.Start["t"][0] != start || after.End["t"][0] != offset+1 {
		t.Errorf("start %d to %d, end %d after offset %d", start, after.Start["t"][0], after.End["t"][0], offset)
	}
	again := scanAll(t, c, "t", 0, start)
	for i, r := range old {
		if a := again[i]; a.Offset != r.Offset || a.Timestamp != r.Timestamp || string(a.Value) != string(r.Value) {
			t.Fatalf("offset %d rewritten: %+v, then %+v", r.Offset, r, a)
		}
	}
	clk.Advance(59 * time.Minute)
	if s := sample(t, c).Start["t"][0]; s > offset {
		t.Errorf("deleted before its retention: start %d, offset %d", s, offset)
	}
	clk.Advance(2 * time.Minute)
	if s := sample(t, c).Start["t"][0]; s <= offset {
		t.Errorf("kept past its retention: start %d, offset %d", s, offset)
	}
}

// retention.ms and cleanup.policy, given at creation or altered, rule the
// deletion of the old messages.
func TestRetentionFollowsTheConfig(t *testing.T) {
	c, _ := writable(t)
	ctx := context.Background()
	minute, compact := "60000", "compact"
	if err := c.TopicCreate(ctx, "fresh", 1, 3, map[string]*string{"retention.ms": &minute}); err != nil {
		t.Fatal(err)
	}
	if got := c.byName["fresh"].retention; got != time.Minute {
		t.Errorf("created with %v", got)
	}
	if err := c.TopicCreate(ctx, "kept", 1, 3, map[string]*string{"cleanup.policy": &compact}); err != nil {
		t.Fatal(err)
	}
	if got := c.byName["kept"].retention; got != 0 {
		t.Errorf("compacted with %v", got)
	}
	// clickstream: 5 msgs/s per partition for a day, kept a week.
	s := sample(t, c)
	if s.Start["clickstream"][0] != 0 {
		t.Fatalf("start %d", s.Start["clickstream"][0])
	}
	must(t, c.TopicAlter(ctx, "clickstream", map[string]*string{"retention.ms": &minute}))
	s = sample(t, c)
	if d := s.End["clickstream"][0] - s.Start["clickstream"][0]; d < 250 || d > 350 {
		t.Errorf("a minute of clickstream: %d messages", d)
	}
	must(t, c.TopicAlter(ctx, "clickstream", map[string]*string{"cleanup.policy": &compact}))
	if s = sample(t, c); s.Start["clickstream"][0] != 0 {
		t.Errorf("compacted start: %d", s.Start["clickstream"][0])
	}
	must(t, c.TopicAlter(ctx, "clickstream", map[string]*string{"cleanup.policy": nil}))
	if got := c.byName["clickstream"].retention; got != time.Minute {
		t.Errorf("policy removed: %v", got)
	}
	must(t, c.TopicAlter(ctx, "clickstream", map[string]*string{"retention.ms": nil}))
	if got := c.byName["clickstream"].retention; got != defaultRetention {
		t.Errorf("retention removed: %v", got)
	}
	bad := "soon"
	mustFail(t, c.TopicAlter(ctx, "clickstream", map[string]*string{"retention.ms": &bad}), "retention.ms soon")
}

// A batch is as many writes in order: to the partitions the records name, or to
// those their keys give; a mix of the two is refused before anything is written.
func TestProduceBatch(t *testing.T) {
	c, _ := writable(t)
	ctx := context.Background()
	if err := c.TopicCreate(ctx, "fresh", 3, 1, nil); err != nil {
		t.Fatal(err)
	}
	read := func(partition int32) (out []string) {
		_ = c.Scan(ctx, "fresh", partition, 0, func(r source.Record) bool { out = append(out, string(r.Value)); return true })
		return out
	}
	named := []source.Record{{Partition: 2, Value: []byte("a")}, {Partition: 2, Value: []byte("b")}, {Partition: 0, Value: []byte("c")}}
	if err := c.ProduceBatch(ctx, "fresh", named); err != nil {
		t.Fatal(err)
	}
	if got := read(2); len(got) != 2 || got[0] != "a" || got[1] != "b" || len(read(0)) != 1 || len(read(1)) != 0 {
		t.Errorf("by partition: %v %v %v", read(0), read(1), read(2))
	}
	// By key: the same key always lands on the same partition, in order.
	keyed := []source.Record{{Partition: -1, Key: []byte("k"), Value: []byte("1")}, {Partition: -1, Key: []byte("k"), Value: []byte("2")}}
	if err := c.ProduceBatch(ctx, "fresh", keyed); err != nil {
		t.Fatal(err)
	}
	var total int
	for p := range int32(3) {
		got := read(p)
		total += len(got)
		if n := len(got); n >= 2 && (got[n-2] != "1" || got[n-1] != "2") && p != 2 && p != 0 {
			t.Errorf("partition %d: %v", p, got)
		}
	}
	if total != 5 {
		t.Errorf("%d messages", total)
	}
	if err := c.ProduceBatch(ctx, "fresh", []source.Record{{Partition: 1, Value: []byte("x")}, {Partition: -1, Value: []byte("y")}}); err == nil || len(read(1)) != 0 {
		t.Errorf("a mix: %v", err)
	}
	if err := c.ProduceBatch(ctx, "nowhere", named); err == nil {
		t.Error("an unknown topic")
	}
	if err := c.ProduceBatch(ctx, "fresh", nil); err != nil {
		t.Errorf("nothing: %v", err)
	}
}

// ProduceRecords says for each record where it went, in order; a key decides the partition as the
// Java client does, which is what a preview announces; a record that cannot be written is told with
// the others, whose offsets are given.
func TestProduceRecords(t *testing.T) {
	c, _ := writable(t)
	ctx := context.Background()
	if err := c.TopicCreate(ctx, "fresh", 3, 1, nil); err != nil {
		t.Fatal(err)
	}
	keyed := []source.Record{{Partition: -1, Key: []byte("k"), Value: []byte("1")}, {Partition: -1, Key: []byte("k"), Value: []byte("2")}, {Partition: -1, Key: []byte("other"), Value: []byte("3")}}
	got, err := c.ProduceRecords(ctx, "fresh", keyed)
	if err != nil || len(got) != 3 {
		t.Fatalf("produce: %v %v", got, err)
	}
	for i, w := range got {
		if w.Err != nil || int(w.Partition) != kafkaclient.KeyPartition(keyed[i].Key, 3) {
			t.Errorf("record %d: %+v", i, w)
		}
	}
	if got[1].Partition != got[0].Partition || got[1].Offset != got[0].Offset+1 {
		t.Errorf("the same key, the next offset: %+v %+v", got[0], got[1])
	}
	// A partition that does not exist refuses its record only.
	got, err = c.ProduceRecords(ctx, "fresh", []source.Record{{Partition: 0, Value: []byte("a")}, {Partition: 7, Value: []byte("b")}, {Partition: 0, Value: []byte("c")}})
	if err != nil || got[0].Err != nil || got[1].Err == nil || got[2].Err != nil || got[2].Offset != got[0].Offset+1 {
		t.Errorf("one refused: %+v %v", got, err)
	}
	if _, err := c.ProduceRecords(ctx, "fresh", []source.Record{{Partition: 1, Value: []byte("x")}, {Partition: -1, Value: []byte("y")}}); err == nil {
		t.Error("a mix is refused")
	}
	if _, err := c.ProduceRecords(ctx, "nowhere", keyed); err == nil {
		t.Error("an unknown topic")
	}
}

// A record written with a date keeps it, in the order of the dates, in a compacted topic that holds nothing else:
// the history of a registry that was written to months ago. Produce without a date is as it was.
func TestProduceAtKeepsTheDate(t *testing.T) {
	c, clk := writable(t)
	ctx := context.Background()
	compact := "compact"
	if err := c.TopicCreate(ctx, "_schemas", 1, 3, map[string]*string{"cleanup.policy": &compact}); err != nil {
		t.Fatal(err)
	}
	day := func(m time.Month, d int) time.Time { return time.Date(2025, m, d, 9, 30, 0, 0, time.UTC) }
	for i, at := range []time.Time{day(1, 14), day(3, 2), day(3, 2)} {
		part, off, err := c.ProduceAt(ctx, "_schemas", source.Record{Partition: 0, Key: []byte("k"), Value: []byte{byte(i)}}, at)
		if err != nil || part != 0 || off != int64(i) {
			t.Fatalf("record %d: %d %d %v", i, part, off, err)
		}
	}
	var got []source.Record
	if err := c.Scan(ctx, "_schemas", 0, 0, func(r source.Record) bool { got = append(got, r); return true }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Timestamp != day(1, 14).UnixMilli() || got[1].Timestamp != day(3, 2).UnixMilli() || got[2].Offset != 2 {
		t.Errorf("%+v", got)
	}
	start, stable, err := c.StableOffsets(ctx, "_schemas")
	if err != nil || start[0] != 0 || stable[0] != 3 {
		t.Errorf("bounds %v %v %v", start, stable, err)
	}
	if _, _, err := c.ProduceAt(ctx, "_schemas", source.Record{Partition: 0, Key: []byte("k")}, day(2, 1)); err == nil {
		t.Error("a record dated before the last one was written")
	}
	if _, _, err := c.ProduceAt(ctx, "_schemas", source.Record{Partition: 0, Key: []byte("k")}, clk.Now().Add(time.Hour)); err == nil {
		t.Error("a record dated in the future was written")
	}
	// a record without a date is the time of the write
	if _, off, err := c.Produce(ctx, "_schemas", source.Record{Partition: 0, Key: []byte("k")}); err != nil || off != 3 {
		t.Fatal(off, err)
	}
	got = got[:0]
	c.Scan(ctx, "_schemas", 0, 3, func(r source.Record) bool { got = append(got, r); return true })
	if len(got) != 1 || got[0].Timestamp != clk.Now().UnixMilli() {
		t.Errorf("%+v", got)
	}
}
