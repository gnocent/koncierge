package clusters

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The last write is the last instant the end offset rose, dated at the first
// point of the series that shows it; a point seen again, a lower one (a log
// that started over) and a decrease give no write.
func TestAWriteMarkDatesTheLastIncrease(t *testing.T) {
	var m writeMark
	for _, pt := range [][2]int64{{0, 10}, {15, 10}, {30, 15}, {45, 15}, {45, 99}, {30, 200}, {60, 12}} {
		m.add(pt[0], pt[1])
	}
	if m.n != 5 || m.first != 0 || m.change != 30 {
		t.Errorf("%d points from %d, last increase at %d", m.n, m.first, m.change)
	}
	m.add(75, 13)
	if m.change != 75 {
		t.Errorf("a write after a decrease: %d", m.change)
	}
	var none writeMark
	none.add(0, 5)
	none.add(15, 5)
	if none.change != 0 || none.n != 2 {
		t.Errorf("a flat series: %+v", none)
	}
}

func mark(first, last, change int64, n int) *writeMark {
	return &writeMark{first: first, last: last, change: change, n: n}
}

// The date of the last write of a topic or of a partition, in the words of the
// cadre: unknown when an end is missing or the data cover less than one
// reading; never when every end is 0; open (at least since) when the data show
// no write.
func TestTheLastWriteOfATopic(t *testing.T) {
	known := func(end int64, m *writeMark) partWrite { return partWrite{end: end, known: true, mark: m} }
	for _, c := range []struct {
		name  string
		parts []partWrite
		topic *writeMark
		want  lastWrite
	}{
		{"no partition", nil, nil, lastWrite{}},
		{"the latest of the partitions", []partWrite{known(10, mark(0, 90, 60, 7)), known(10, mark(0, 90, 75, 7))}, nil, lastWrite{At: 75_000}},
		{"an end missing", []partWrite{known(10, mark(0, 90, 60, 7)), {mark: mark(0, 90, 75, 7)}}, nil, lastWrite{}},
		{"every end at 0", []partWrite{known(0, mark(0, 90, 0, 7)), known(0, nil)}, nil, lastWrite{Never: true}},
		{"one end at 0 only", []partWrite{known(0, mark(0, 90, 0, 7)), known(5, mark(0, 90, 30, 7))}, nil, lastWrite{At: 30_000}},
		{"less than a reading", []partWrite{known(10, mark(90, 90, 0, 1))}, nil, lastWrite{}},
		{"no series at all", []partWrite{known(10, nil)}, nil, lastWrite{}},
		{"no write seen: open at the start of the data", []partWrite{known(10, mark(20, 200, 0, 12)), known(10, mark(30, 200, 0, 11))}, nil, lastWrite{At: 30_000, Open: true}},
		{"one partition without enough data", []partWrite{known(10, mark(20, 200, 0, 12)), known(10, mark(200, 200, 0, 1))}, nil, lastWrite{}},
		{"the topic series dates what the fine ones no longer reach", []partWrite{known(10, mark(20, 200, 0, 12))}, mark(0, 200, 100, 40), lastWrite{At: 100_000}},
		{"the topic series sees no write either: open at its start", []partWrite{known(10, mark(500, 700, 0, 12))}, mark(0, 700, 0, 40), lastWrite{At: 0, Open: true}},
		{"the topic series alone covers: open at its start", []partWrite{known(10, mark(700, 700, 0, 1))}, mark(100, 700, 0, 40), lastWrite{At: 100_000, Open: true}},
		{"a write of the fine series wins over the topic one", []partWrite{known(10, mark(0, 90, 60, 7))}, mark(0, 90, 30, 3), lastWrite{At: 60_000}},
	} {
		if got := resolveWrite(c.parts, c.topic); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// From the series the collector keeps, the list of the topics dates the last
// write of each: the latest reading for a topic that is busy, the last rise for
// one that stopped, at least since the start of the data for an idle one,
// never for an empty one; and nothing before two readings.
func TestTheTopicsListDatesTheLastWrite(t *testing.T) {
	r := newRig(t)
	for _, ts := range []sim.TopicSpec{
		{Name: "stops", Partitions: 2, RF: 3, RateMsgsPerSec: 20, Burst: &sim.Burst{Every: time.Hour, Lasts: time.Hour, StopAfter: 5 * time.Minute}},
		{Name: "empty", Partitions: 2, RF: 3},
	} {
		if err := r.sim.CreateTopic(ts); err != nil {
			t.Fatal(err)
		}
	}
	list := func(query string) map[string]topicOut {
		t.Helper()
		var page struct {
			Items []topicOut `json:"items"`
		}
		if status := r.get("/api/v1/clusters/demo/topics?internal=true"+query, &page); status != 200 {
			t.Fatalf("topics: %d", status)
		}
		out := map[string]topicOut{}
		for _, it := range page.Items {
			out[it.Name] = it
		}
		return out
	}

	r.run(1)
	for name, o := range list("") {
		if o.LastWrite != nil && name != "empty" {
			t.Errorf("%s after one reading: written at %d", name, *o.LastWrite)
		}
	}

	r.run(39) // ten minutes: readings at t0 + 0 ... 585 s
	last := t0.Add(39 * 15 * time.Second).UnixMilli()
	topics := list("")
	within := func(name string, want int64, slack time.Duration) {
		t.Helper()
		o := topics[name]
		if o.LastWrite == nil {
			t.Errorf("%s: no last write", name)
			return
		}
		if d := *o.LastWrite - want; d < -slack.Milliseconds() || d > slack.Milliseconds() {
			t.Errorf("%s: written at %d, want %d ± %v", name, *o.LastWrite, want, slack)
		}
	}
	within("clickstream", last, 0)
	if o := topics["clickstream"]; o.LastWriteOpen || o.NeverWritten {
		t.Errorf("clickstream: %+v", o)
	}
	// The log of "stops" grew until five minutes after its creation.
	within("stops", t0.Add(5*time.Minute).UnixMilli(), 15*time.Second)
	if o := topics["stops"]; o.LastWriteOpen {
		t.Errorf("stops: %+v", o)
	}
	// "orders" holds messages written before the data: open at the first point.
	within("orders", t0.UnixMilli(), 0)
	if o := topics["orders"]; !o.LastWriteOpen || o.NeverWritten {
		t.Errorf("orders: %+v", o)
	}
	if o := topics["empty"]; o.NeverWritten != true || o.LastWrite != nil {
		t.Errorf("empty: %+v", o)
	}

	// The marks follow the next readings without being read again from the start.
	r.run(8)
	if o := list("")["clickstream"]; o.LastWrite == nil || *o.LastWrite != t0.Add(47*15*time.Second).UnixMilli() {
		t.Errorf("clickstream after eight more readings: %+v", o.LastWrite)
	}

	// Most recent first: the sort key is the last write alone.
	var page struct {
		Items []topicOut `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/topics?internal=true&sort=last_write&desc=true", &page); status != 200 || len(page.Items) < 3 {
		t.Fatalf("sorted: %d", status)
	}
	if page.Items[0].Name != "clickstream" || page.Items[1].Name != "stops" {
		t.Errorf("most recent first: %s, %s", page.Items[0].Name, page.Items[1].Name)
	}
	// The mean size sorts since v30 (lot C2): it was refused before.
	if status := r.get("/api/v1/clusters/demo/topics?sort=mean_size", nil); status != 200 {
		t.Errorf("sort on the mean size: %d", status)
	}
}

// The partitions of a topic carry their own last write.
func TestAPartitionDatesItsLastWrite(t *testing.T) {
	r := newRig(t)
	r.run(8)
	var topic struct {
		Partitions []partitionOut `json:"partitions"`
	}
	if status := r.get("/api/v1/clusters/demo/topics/clickstream", &topic); status != 200 || len(topic.Partitions) != 12 {
		t.Fatalf("topic: %d, %d partitions", status, len(topic.Partitions))
	}
	want := t0.Add(7 * 15 * time.Second).UnixMilli()
	for _, p := range topic.Partitions {
		if p.LastWrite == nil || *p.LastWrite != want || p.LastWriteOpen {
			t.Errorf("clickstream/%d: %v open %v, want %d", p.ID, p.LastWrite, p.LastWriteOpen, want)
		}
	}
	if status := r.get("/api/v1/clusters/demo/topics/orders", &topic); status != 200 {
		t.Fatalf("orders: %d", status)
	}
	for _, p := range topic.Partitions {
		if p.LastWrite == nil || !p.LastWriteOpen || *p.LastWrite != t0.UnixMilli() {
			t.Errorf("orders/%d: %v open %v", p.ID, p.LastWrite, p.LastWriteOpen)
		}
	}
	// At a date the offsets are not read: no last write.
	var past struct {
		Partitions []partitionOut `json:"partitions"`
	}
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/orders?at=%d", t0.UnixMilli()), &past); status != 200 || len(past.Partitions) != 6 {
		t.Fatalf("orders at a date: %d", status)
	}
	for _, p := range past.Partitions {
		if p.LastWrite != nil {
			t.Errorf("orders/%d at a date: %d", p.ID, *p.LastWrite)
		}
	}
}

// What retention purges, from the series of the starts: the rate at which they
// rose, summed over the partitions; a start that goes back gives nothing.
func TestAPurgeRunSumsTheRises(t *testing.T) {
	var p purgeRun
	if _, ok := p.rate(); ok {
		t.Error("no point has a rate")
	}
	p.add(0, 100)
	if _, ok := p.rate(); ok {
		t.Error("one point has a rate")
	}
	for _, pt := range [][2]int64{{60, 160}, {60, 999}, {120, 220}, {180, 0}, {240, 60}} {
		p.add(pt[0], pt[1])
	}
	// 100 → 160 → 220, then a log that started over (0), then 0 → 60: 180 in 240 s.
	if got, ok := p.rate(); !ok || got != 180.0/240 {
		t.Errorf("rate %v %v", got, ok)
	}
}

// The mean size of a message is what a replica holds over the messages the log
// holds, the biggest replica of a partition standing for it; none for a
// compacted topic, an empty log, or a start that was not read.
func TestTheMeanSizeOfAMessage(t *testing.T) {
	topo := &source.Topology{
		Topics: []source.Topic{
			{Name: "orders", Partitions: []source.Partition{{ID: 0}, {ID: 1}, {ID: 2}}},
			{Name: "state", Config: map[string]string{"cleanup.policy": "delete,compact"}, Partitions: []source.Partition{{ID: 0}}},
			{Name: "empty", Partitions: []source.Partition{{ID: 0}}},
			{Name: "nostart", Partitions: []source.Partition{{ID: 0}}},
		},
		ReplicaSizes: []source.ReplicaSize{
			{Topic: "orders", Partition: 0, Broker: 1, Size: 5_000},
			{Topic: "orders", Partition: 0, Broker: 2, Size: 5_120_000}, // 10,000 messages of 512 bytes
			{Topic: "orders", Partition: 1, Broker: 1, Size: 1_024_000}, // 2,000 messages of 512 bytes
			{Topic: "orders", Partition: 2, Broker: 1, Size: 9},         // end unknown: not counted
			{Topic: "state", Partition: 0, Broker: 1, Size: 100_000},
			{Topic: "empty", Partition: 0, Broker: 1, Size: 1_000},
			{Topic: "nostart", Partition: 0, Broker: 1, Size: 100_000},
		},
	}
	off := &source.OffsetsSample{
		End:   map[string]map[int32]int64{"orders": {0: 11_000, 1: 5_000}, "state": {0: 3_000}, "empty": {0: 7}, "nostart": {0: 1_000}},
		Start: map[string]map[int32]int64{"orders": {0: 1_000, 1: 3_000}, "state": {0: 2_000}, "empty": {0: 7}},
	}
	got := meanSizes(topo, off)
	if len(got) != 1 || got["orders"] != 512 {
		t.Errorf("mean sizes %v, want orders at 512 only", got)
	}
}

// The mean size and the purge rate of the list, over a topic that retention
// purges at the rate it is produced; absent for a compacted topic, whose last
// write is dated all the same.
func TestTheTopicsListGivesTheMeanSizeAndThePurge(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "purged", Partitions: 2, RF: 3, RateMsgsPerSec: 10, MsgBytes: 500, Retention: time.Minute}); err != nil {
		t.Fatal(err)
	}
	r.run(80) // twenty minutes
	var page struct {
		Items []topicOut `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/topics?internal=true", &page); status != 200 {
		t.Fatalf("topics: %d", status)
	}
	byName := map[string]topicOut{}
	for _, it := range page.Items {
		byName[it.Name] = it
	}
	// The sizes are read with the topology, the offsets a few seconds apart: a log
	// that moves at 10 msg/s over a minute of retention gives a mean within a few per cent.
	p := byName["purged"]
	if p.MeanSize == nil || *p.MeanSize < 475 || *p.MeanSize > 525 {
		t.Errorf("purged: mean size %v", orZero(p.MeanSize))
	}
	if p.PurgeRate == nil || *p.PurgeRate < 9 || *p.PurgeRate > 11 {
		t.Errorf("purged: purge rate %v, want about 10", orZero(p.PurgeRate))
	}
	// Retention of a week: nothing purged yet, a rate of 0 and not an absent one.
	if o := byName["payments"]; o.PurgeRate == nil || *o.PurgeRate != 0 || o.MeanSize == nil || *o.MeanSize != 512 {
		t.Errorf("payments: %+v %+v", o.PurgeRate, o.MeanSize)
	}
	c := byName["audit-log"]
	if c.MeanSize != nil || c.PurgeRate != nil {
		t.Errorf("audit-log is compacted: mean size %v, purge rate %v", c.MeanSize, c.PurgeRate)
	}
	if c.LastWrite == nil {
		t.Error("audit-log: its last write is dated all the same")
	}
}

// The totals of the topics, one point in five minutes over fifteen days, date
// what the fine series no longer reach: "orders" stopped growing the day before
// the first reading, and its fine series show no write.
func TestTheTopicSeriesDatesAnOlderWrite(t *testing.T) {
	r := newRig(t)
	day := t0.Unix() - 86400
	day -= day % 86400
	vals := make([]int64, 288)
	for i := range vals {
		vals[i] = min(3000, int64(i)*100) // the 3,000 messages of orders in the sim
	}
	blocks := []store.SeriesBlock{{Key: "orders", Start: day, Step: collector.StepAgg, Data: series.Encode(day, collector.StepAgg, vals)}}
	if err := r.c.hist.PutSeries(r.ctx, collector.KindTopicEnd, blocks); err != nil {
		t.Fatal(err)
	}
	r.run(8)
	var page struct {
		Items []topicOut `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/topics", &page); status != 200 {
		t.Fatalf("topics: %d", status)
	}
	for _, it := range page.Items {
		if it.Name != "orders" {
			continue
		}
		if want := (day + 30*300) * 1000; it.LastWrite == nil || *it.LastWrite != want || it.LastWriteOpen {
			t.Errorf("orders: %v open %v, want %d", it.LastWrite, it.LastWriteOpen, want)
		}
		return
	}
	t.Error("orders is not listed")
}

// A call with a reading older than the one the marks stand at (a view built before it) is served
// with the marks held: they are not reset, nor read again from the start of the window.
func TestMarksServeAnOlderReadingWithoutReadingAgain(t *testing.T) {
	r := newRig(t)
	r.run(6)
	snap := r.c.coll.Latest()
	if _, err := r.c.topicWrites(r.ctx, snap.Topology, snap.Offsets); err != nil {
		t.Fatal(err)
	}
	r.c.writes.mu.Lock()
	var key string
	var held *writeMark
	for k, mk := range r.c.writes.parts {
		key, held = k, mk
		break
	}
	at := r.c.writes.at
	r.c.writes.mu.Unlock()
	if held == nil {
		t.Fatal("no mark held")
	}
	var got *writeMark
	if err := r.c.withMarks(r.ctx, at-30, func(parts, _ map[string]*writeMark) { got = parts[key] }); err != nil {
		t.Fatal(err)
	}
	if got != held {
		t.Errorf("an older reading reset the marks: %p, want %p", got, held)
	}
	r.c.writes.mu.Lock()
	defer r.c.writes.mu.Unlock()
	if r.c.writes.at != at {
		t.Errorf("the marks stand at %d, want %d", r.c.writes.at, at)
	}
}

// The purge rates too: an older reading is served with those held.
func TestPurgeRatesServeAnOlderReadingWithoutReadingAgain(t *testing.T) {
	r := newRig(t)
	r.run(6)
	to := r.c.coll.Latest().Offsets.At / 1000
	first, err := r.c.purgeRates(r.ctx, r.c.coll.Latest().Topology, to)
	if err != nil {
		t.Fatal(err)
	}
	again, err := r.c.purgeRates(r.ctx, r.c.coll.Latest().Topology, to-30)
	if err != nil {
		t.Fatal(err)
	}
	if reflect.ValueOf(first).Pointer() != reflect.ValueOf(again).Pointer() {
		t.Errorf("an older reading made the purge rates be read again")
	}
}

// The marks of the topics and partitions that are gone are dropped when the answers are made.
func TestMarksOfDeletedTopicsAreDropped(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "doomed", Partitions: 3, RF: 3, RateMsgsPerSec: 10}); err != nil {
		t.Fatal(err)
	}
	r.run(6)
	snap := r.c.coll.Latest()
	if _, err := r.c.topicWrites(r.ctx, snap.Topology, snap.Offsets); err != nil {
		t.Fatal(err)
	}
	count := func() (parts, topics int) {
		r.c.writes.mu.Lock()
		defer r.c.writes.mu.Unlock()
		for k := range r.c.writes.parts {
			if strings.HasPrefix(k, "doomed/") {
				parts++
			}
		}
		_, ok := r.c.writes.topics["doomed"]
		if ok {
			topics = 1
		}
		return
	}
	if p, tp := count(); p != 3 || tp != 1 {
		t.Fatalf("before the deletion: %d partitions, %d topic marks", p, tp)
	}
	if err := r.sim.DeleteTopic("doomed"); err != nil {
		t.Fatal(err)
	}
	r.run(4)
	snap = r.c.coll.Latest()
	if snap.Topology.Topic("doomed") != nil {
		t.Fatal("the topic is still in the topology")
	}
	if _, err := r.c.topicWrites(r.ctx, snap.Topology, snap.Offsets); err != nil {
		t.Fatal(err)
	}
	if p, tp := count(); p != 0 || tp != 0 {
		t.Errorf("after the deletion: %d partitions, %d topic marks kept", p, tp)
	}
}

// A calculation made before the series of the starts covered enough time (a store that was empty, a
// topic that is new) is not kept for the half hour: the next one, a minute later, gives the value.
func TestPurgeRatesLackingDataAreKeptOnlyAMinute(t *testing.T) {
	r := newRig(t)
	r.run(2) // 30 s: no topic has two points of its starts yet
	snap := r.c.coll.Latest()
	first, err := r.c.topicPurges(r.ctx, snap.Topology, snap.Offsets.At/1000)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := first["payments"]; ok {
		t.Fatalf("payments has a purge rate after 30 s: %v", first)
	}
	r.run(8) // two more minutes
	snap = r.c.coll.Latest()
	again, err := r.c.topicPurges(r.ctx, snap.Topology, snap.Offsets.At/1000)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := again["payments"]; !ok {
		t.Errorf("payments still has no purge rate 2 min later: %v", again)
	}
}

// A topic whose starts stay unreadable does not make the day of series be read every minute: the
// short wait doubles at each calculation in a row that leaves it without a rate, up to purgeKept.
func TestTheShortWaitOfThePurgeRatesDoubles(t *testing.T) {
	var m purgeMemo
	for i, want := range []int64{60, 120, 240, 480, 960, 1800, 1800} {
		if got := m.shortKeep(); got != want {
			t.Fatalf("calculation %d: wait %d s, want %d", i, got, want)
		}
		m.short = min(m.short+1, 8)
	}
}
