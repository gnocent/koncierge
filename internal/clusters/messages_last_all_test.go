package clusters

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"koncierge/internal/source"
)

type lastAll struct {
	Items            []messageOut       `json:"items"`
	Scanned          int                `json:"scanned"`
	Stopped          string             `json:"stopped"`
	Last             *lastInfo          `json:"last"`
	PartitionsRead   int                `json:"partitions_read"`
	PartitionsFailed []partitionFailure `json:"partitions_failed"`
	Cursor           string             `json:"cursor"`
}

const hotAllRoute = "/api/v1/clusters/demo/topics/hot-events/messages?x=1"

func TestLastShares(t *testing.T) {
	ids := []int32{0, 1, 2, 3}
	for _, tc := range []struct {
		name   string
		n      int
		sizes  map[int32]int64
		want   map[int32]int64
		onePer bool
	}{
		{"all of it when it holds N or less", 100, map[int32]int64{0: 10, 1: 20, 2: 30, 3: 40}, map[int32]int64{0: 10, 1: 20, 2: 30, 3: 40}, false},
		{"in proportion", 100, map[int32]int64{0: 100, 1: 100, 2: 200, 3: 0}, map[int32]int64{0: 25, 1: 25, 2: 50}, false},
		{"no more than a partition holds", 10, map[int32]int64{0: 1, 1: 1, 2: 1000, 3: 1000}, map[int32]int64{0: 1, 1: 1, 2: 4, 3: 4}, false},
		{"one each, whatever the sizes, when they are more than N", 2, map[int32]int64{0: 5, 1: 50, 2: 500, 3: 0}, map[int32]int64{0: 1, 1: 1, 2: 1}, true},
		{"as many as N", 3, map[int32]int64{0: 5, 1: 50, 2: 500, 3: 0}, map[int32]int64{0: 1, 1: 1, 2: 1}, false},
		{"nothing", 5, map[int32]int64{}, map[int32]int64{}, false},
	} {
		got, onePer := lastShares(tc.n, ids, tc.sizes)
		var sum int64
		for id, n := range got {
			if n > tc.sizes[id] {
				t.Errorf("%s: partition %d gets %d of %d", tc.name, id, n, tc.sizes[id])
			}
			sum += n
		}
		if onePer != tc.onePer || fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("%s: %v (one per partition %v), want %v (%v)", tc.name, got, onePer, tc.want, tc.onePer)
		}
		if !tc.onePer && sum > int64(tc.n) {
			t.Errorf("%s: %d offsets for %d", tc.name, sum, tc.n)
		}
	}
}

func TestLastAll(t *testing.T) {
	r := newRig(t)
	r.run(2)
	total, parts := r.logSize("hot-events")
	if parts < 3 || total < 100 {
		t.Fatalf("hot-events holds %d offsets on %d partitions", total, parts)
	}
	var p lastAll
	if status := r.get(hotAllRoute+"&last=60", &p); status != 200 {
		t.Fatalf("last: %d", status)
	}
	if len(p.Items) != 60 || p.Last == nil || p.Last.Asked != 60 || p.Last.Offsets != 60 || p.Last.Partitions != parts || p.Last.OnePerPartition || p.Last.Unread != 0 {
		t.Fatalf("last 60: %d messages, %+v", len(p.Items), p.Last)
	}
	if p.Cursor != "" || (p.Stopped != "end" && p.Stopped != "until") || p.PartitionsRead != parts {
		t.Errorf("stop: %q %q, %d partitions", p.Stopped, p.Cursor, p.PartitionsRead)
	}
	if !slices.IsSortedFunc(p.Items, func(a, b messageOut) int {
		switch {
		case earlier(a, b):
			return -1
		case earlier(b, a):
			return 1
		}
		return 0
	}) {
		t.Error("merged by date, partition and offset")
	}
	// Each partition gives about its share, and the tail of its log.
	snap := r.c.coll.Latest().Offsets
	byPart := map[int32][]int64{}
	for _, m := range p.Items {
		byPart[m.Partition] = append(byPart[m.Partition], m.Offset)
	}
	for id, offs := range byPart {
		end := snap.End["hot-events"][id]
		if offs[len(offs)-1] != end-1 || offs[len(offs)-1]-offs[0] != int64(len(offs)-1) {
			t.Errorf("partition %d: %v, the log ends at %d", id, offs, end)
		}
	}
	// A filter applies on the N offsets.
	var f lastAll
	r.get(hotAllRoute+"&last=60&key=zzz", &f)
	if len(f.Items) != 0 || f.Scanned != 60 {
		t.Errorf("filter: %d messages of %d", len(f.Items), f.Scanned)
	}
	// More than the logs hold: all of them.
	var all lastAll
	r.get(hotAllRoute+"&last=1000", &all)
	if len(all.Items) != total || all.Last.Offsets != int64(total) {
		t.Errorf("last 1000: %d messages, %+v", len(all.Items), all.Last)
	}
	// Fewer than the partitions: the last offset of each, and the N most recent kept.
	var few lastAll
	r.get(hotAllRoute+"&last=2", &few)
	if len(few.Items) != 2 || few.Last == nil || !few.Last.OnePerPartition || few.Last.Offsets != int64(parts) || few.Last.Asked != 2 {
		t.Errorf("last 2: %d messages, %+v", len(few.Items), few.Last)
	}
	// They are the newest of the ends.
	var newest []int64
	for id, end := range snap.End["hot-events"] {
		var one pageOut
		r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/hot-events/messages?partition=%d&offset=%d", id, end-1), &one)
		newest = append(newest, one.Items[0].Timestamp)
	}
	slices.Sort(newest)
	if got := few.Items[0].Timestamp; got != newest[len(newest)-2] {
		t.Errorf("the 2 most recent of the ends: first at %d, want %d (%v)", got, newest[len(newest)-2], newest)
	}

	for _, q := range []string{"&last=0", "&last=1001", "&last=10&from=0", "&last=10&until=5", "&last=10&cursor=x", "&last=10&around=3", "&last=10&offset=3"} {
		if status := r.get(hotAllRoute+q, nil); status != 400 {
			t.Errorf("%s: %d, want 400", q, status)
		}
	}
}

// More than 1,000 partitions: the mode is refused for "all", with its reason.
func TestLastAllRefusesTooManyPartitions(t *testing.T) {
	r := newRig(t)
	r.run(2)
	if err := r.sim.TopicCreate(context.Background(), "wide", 1001, 1, nil); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	status, body := r.rawGet("/api/v1/clusters/demo/topics/wide/messages?last=50")
	if status != 400 || !containsText(string(body), "too_many_partitions") {
		t.Errorf("wide: %d %s", status, body)
	}
	// A subset too large says how many were asked, not how many the topic has.
	if err := r.sim.TopicCreate(context.Background(), "wider", 1100, 1, nil); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	status, body = r.rawGet("/api/v1/clusters/demo/topics/wider/messages?last=50&partition=0-1000")
	if status != 400 || !containsText(string(body), "1001 were asked") {
		t.Errorf("subset of wider: %d %s", status, body)
	}
	// Up to the bound it reads.
	if err := r.sim.TopicCreate(context.Background(), "narrow", 1000, 1, nil); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	if status, body := r.rawGet("/api/v1/clusters/demo/topics/narrow/messages?last=50"); status != 200 {
		t.Errorf("narrow: %d %s", status, body)
	}
}

func containsText(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// holey is a topic of compacted partitions: every fourth offset holds no message.
type holey struct {
	source.Source
	parts int32
	size  int64
}

func (s holey) Offsets(_ context.Context, topics, _ []string) (*source.OffsetsSample, error) {
	out := &source.OffsetsSample{End: map[string]map[int32]int64{}, Start: map[string]map[int32]int64{}}
	for _, t := range topics {
		out.End[t], out.Start[t] = map[int32]int64{}, map[int32]int64{}
		for p := int32(0); p < s.parts; p++ {
			out.End[t][p], out.Start[t][p] = s.size, 0
		}
	}
	return out, nil
}

func (s holey) Scan(_ context.Context, _ string, p int32, from int64, fn func(source.Record) bool) error {
	for off := from; off < s.size; off++ {
		if off%4 == 0 {
			continue
		}
		rec := source.Record{Partition: p, Offset: off, Timestamp: 1000 + off*10 + int64(p), Key: []byte("k"), Value: []byte(`{"a":1}`)}
		if !fn(rec) {
			return nil
		}
	}
	return nil
}

// A compacted or transactional topic leaves offsets that are no message: N offsets are read, fewer messages
// are given, and the page says both.
func TestLastAllOnACompactedTopic(t *testing.T) {
	r := newRig(t)
	r.run(2)
	tp := r.c.coll.Latest().Topology.Topic("orders")
	r.c.src = holey{Source: r.c.src, parts: int32(len(tp.Partitions)), size: 100}
	var p lastAll
	if status := r.get("/api/v1/clusters/demo/topics/orders/messages?last=120", &p); status != 200 {
		t.Fatalf("%d", status)
	}
	// 6 partitions of 20 offsets each, 80 to 99: 75 of 100 offsets are messages.
	if p.Last == nil || p.Last.Offsets != 120 || len(p.Items) != 90 {
		t.Errorf("%d messages, %+v: want 120 offsets read and 90 messages", len(p.Items), p.Last)
	}
	for _, m := range p.Items {
		if m.Offset < 80 || m.Offset%4 == 0 {
			t.Errorf("offset %d", m.Offset)
		}
	}
}

// bigHoley is a topic of partitions whose messages weigh 1 MiB each, dated by offset then partition.
type bigHoley struct {
	source.Source
	parts int32
	size  int64
	recs  []source.Record // built once: the pad of 30 MiB is not built again by each scan of each round
}

func (s bigHoley) Offsets(ctx context.Context, topics, g []string) (*source.OffsetsSample, error) {
	return holey{parts: s.parts, size: s.size}.Offsets(ctx, topics, g)
}

func (s bigHoley) Scan(_ context.Context, _ string, p int32, from int64, fn func(source.Record) bool) error {
	for _, rec := range s.recs {
		if rec.Offset < from {
			continue
		}
		rec.Partition, rec.Timestamp = p, 1000+rec.Offset*10+int64(p)
		if !fn(rec) {
			return nil
		}
	}
	return nil
}

// Over the 8 MiB ceiling, "the last N" of every partition keeps the newest messages of all the partitions, by date.
func TestLastAllKeepsTheNewestUnderTheCeiling(t *testing.T) {
	// 30 s: the reading of 60 offsets of 1 MiB under -race on a loaded machine can pass the 5 s of the page; set before the rig serves.
	was := scanBudget
	scanBudget = 30 * time.Second
	t.Cleanup(func() { scanBudget = was })
	r := newRig(t)
	r.run(2)
	tp := r.c.coll.Latest().Topology.Topic("orders")
	parts := int32(len(tp.Partitions))
	r.c.src = bigHoley{Source: r.c.src, parts: parts, size: 30, recs: bigRecords(30, 1<<20)}
	var p lastAll
	if status := r.get("/api/v1/clusters/demo/topics/orders/messages?last=60", &p); status != 200 {
		t.Fatalf("%d", status)
	}
	// 60 offsets of 1 MiB: seven fit under 8 MiB, the seven newest by date (offset 29 of each partition, then the last of offset 28).
	if len(p.Items) != 7 || p.Stopped != "bytes" || p.Last == nil || p.Last.Offsets != 60 {
		t.Fatalf("%d messages, %s, %+v: want 7 and bytes", len(p.Items), p.Stopped, p.Last)
	}
	for i, m := range p.Items {
		if m.Timestamp < 1000+28*10+5 { // offset 29 of the six partitions, and offset 28 of the last one
			t.Errorf("message %d is at %d: not among the newest", i, m.Timestamp)
		}
		if i > 0 && !earlier(p.Items[i-1], m) {
			t.Errorf("message %d is not after the one before", i)
		}
	}
	// What fits is whole.
	var small lastAll
	r.get("/api/v1/clusters/demo/topics/orders/messages?last=6", &small)
	if len(small.Items) != 6 || small.Stopped != "end" {
		t.Errorf("last 6: %d messages, %s", len(small.Items), small.Stopped)
	}
}
