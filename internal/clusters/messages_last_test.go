package clusters

import (
	"context"
	"strings"
	"testing"

	"koncierge/internal/source"
)

// lastPage is a page with what a reading of last tells.
type lastPage struct {
	Items   []messageOut `json:"items"`
	From    int64        `json:"from"`
	Next    int64        `json:"next"`
	Scanned int          `json:"scanned"`
	Stopped string       `json:"stopped"`
	Last    *lastInfo    `json:"last"`
}

// gapSource is a log with holes, as a compacted topic or a transactional one has: the records it holds, the
// offsets listed as a log that ends after the last of them.
type gapSource struct {
	source.Source
	recs  []source.Record
	start int64
	end   int64
}

func (s gapSource) Offsets(_ context.Context, topics, _ []string) (*source.OffsetsSample, error) {
	out := &source.OffsetsSample{End: map[string]map[int32]int64{}, Start: map[string]map[int32]int64{}}
	for _, t := range topics {
		out.End[t], out.Start[t] = map[int32]int64{2: s.end}, map[int32]int64{2: s.start}
	}
	return out, nil
}

func (s gapSource) Scan(_ context.Context, _ string, _ int32, from int64, fn func(source.Record) bool) error {
	for _, rec := range s.recs {
		if rec.Offset >= from && !fn(rec) {
			return nil
		}
	}
	return nil
}

func TestLastOnePartition(t *testing.T) {
	r := newRig(t)
	r.run(2)
	end := r.c.coll.Latest().Offsets.End["orders"][2]
	start := r.c.coll.Latest().Offsets.Start["orders"][2]
	if end-start < 200 {
		t.Fatalf("the partition holds %d offsets", end-start)
	}

	var p lastPage
	if status := r.get(ordersMessages+"&last=50", &p); status != 200 {
		t.Fatalf("last: %d", status)
	}
	if len(p.Items) != 50 || p.From != end-50 || p.Items[0].Offset != end-50 || p.Items[49].Offset != end-1 || p.Stopped != "end" || p.Next != end {
		t.Fatalf("last 50: %d messages, from %d (end %d), %s, next %d", len(p.Items), p.From, end, p.Stopped, p.Next)
	}
	if p.Last == nil || p.Last.Asked != 50 || p.Last.Offsets != 50 || p.Last.Partitions != 1 {
		t.Errorf("what it says: %+v", p.Last)
	}

	// A page of N, whatever limit says: the window is read whole; a filter applies on the N offsets.
	var f lastPage
	r.get(ordersMessages+"&last=100&limit=5&value=PAID", &f)
	if f.Last == nil || f.Last.Offsets != 100 || f.Scanned != 100 || len(f.Items) == 0 || len(f.Items) >= 100 || f.Stopped != "end" {
		t.Errorf("filtered: %d messages of %d judged, %+v, %s", len(f.Items), f.Scanned, f.Last, f.Stopped)
	}

	// More than the log holds: from its start.
	var big lastPage
	r.get(ordersMessages+"&last=1000", &big)
	if big.From != start || big.Last.Offsets != end-start || len(big.Items) != int(min(end-start, 1000)) {
		t.Errorf("last 1000: from %d (start %d), %+v, %d messages", big.From, start, big.Last, len(big.Items))
	}

	// What goes with no other start or end, and what is out of bounds.
	for _, q := range []string{"&last=0", "&last=1001", "&last=x", "&last=10&offset=5", "&last=10&from=5", "&last=10&until=5",
		"&last=10&until_offset=5", "&last=10&around=5", "&last=10&before=1", "&last=10&after=1"} {
		if status := r.get(ordersMessages+q, nil); status != 400 {
			t.Errorf("%s: %d, want 400", q, status)
		}
	}
	// An empty offset is none.
	if status := r.get(ordersMessages+"&last=10&offset=", nil); status != 200 {
		t.Errorf("empty offset: %d", status)
	}

	// The export takes it too.
	var ex lastPage
	if status := r.get("/api/v1/clusters/demo/topics/orders/messages/export?partition=2&last=30", &ex); status != 200 || len(ex.Items) != 30 || ex.Stopped != "end" || ex.From != end-30 {
		t.Errorf("export: %d, %d messages, %s, from %d", status, len(ex.Items), ex.Stopped, ex.From)
	}

	// The audit trail keeps N and where it ended.
	entries, _ := r.server.Store().AuditsOf(r.ctx, "demo/orders/2", 20, 0)
	found := false
	for _, e := range entries {
		found = found || (e.Action == "messages.read" && strings.Contains(string(e.Details), `"last":"50"`) && strings.Contains(string(e.Details), `"until_offset"`))
	}
	if !found {
		t.Errorf("audit: %+v", entries)
	}
}

// A compacted or transactional partition has holes: N offsets are read and fewer messages are given, and the
// page says both.
func TestLastOnePartitionWithHoles(t *testing.T) {
	r := newRig(t)
	r.run(2)
	var recs []source.Record
	for _, rec := range bigRecords(300, 100) {
		if rec.Offset%5 != 0 { // every fifth offset is a gap
			recs = append(recs, rec)
		}
	}
	r.c.src = gapSource{Source: r.c.src, recs: recs, start: 0, end: 300}
	var p lastPage
	if status := r.get(ordersMessages+"&last=100", &p); status != 200 {
		t.Fatalf("%d", status)
	}
	if len(p.Items) != 80 || p.Last == nil || p.Last.Offsets != 100 || p.Last.Asked != 100 || p.From != 200 || p.Stopped != "end" {
		t.Errorf("%d messages, %+v, from %d, %s: want 100 offsets read and 80 messages", len(p.Items), p.Last, p.From, p.Stopped)
	}
	// A log that begins late (retention): the window begins there.
	r.c.src = gapSource{Source: r.c.src.(gapSource).Source, recs: recs[len(recs)-10:], start: 290, end: 300}
	var q lastPage
	r.get(ordersMessages+"&last=100", &q)
	if q.From != 290 || q.Last.Offsets != 10 || q.Last.Asked != 100 {
		t.Errorf("late start: from %d, %+v", q.From, q.Last)
	}
}

// Over the 8 MiB ceiling, "the last N" keeps the NEWEST messages of its window (that is what "last" promises),
// not the oldest, and the page says it was cut on its bytes.
func TestLastOnePartitionKeepsTheNewestUnderTheCeiling(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.c.src = gapSource{Source: r.c.src, recs: bigRecords(20, 1<<20), start: 0, end: 20}
	var p lastPage
	if status := r.get(ordersMessages+"&last=20", &p); status != 200 {
		t.Fatalf("%d", status)
	}
	// 20 messages of 1 MiB (a little over: the key): seven fit under 8 MiB, the last seven.
	if len(p.Items) != 7 || p.Items[0].Offset != 13 || p.Items[6].Offset != 19 || p.Stopped != "bytes" || p.Next != 20 {
		t.Fatalf("%d messages, first %d, stopped %s, next %d: want the 7 newest (13 to 19), bytes, 20", len(p.Items), p.Items[0].Offset, p.Stopped, p.Next)
	}
	if p.Last == nil || p.Last.Offsets != 20 || p.Last.Asked != 20 {
		t.Errorf("what it says: %+v", p.Last)
	}
	// A window that fits is whole and ends as before.
	var small lastPage
	r.get(ordersMessages+"&last=5", &small)
	if len(small.Items) != 5 || small.Items[0].Offset != 15 || small.Stopped != "end" {
		t.Errorf("last 5: %d messages from %d, %s", len(small.Items), small.Items[0].Offset, small.Stopped)
	}
	// A message above the ceiling is given alone: the newest.
	r.c.src = gapSource{Source: r.c.src.(gapSource).Source, recs: bigRecords(3, 9<<20), start: 0, end: 3}
	var big lastPage
	r.get(ordersMessages+"&last=3", &big)
	if len(big.Items) != 1 || big.Items[0].Offset != 2 || big.Stopped != "bytes" {
		t.Errorf("above the ceiling: %d messages, %s", len(big.Items), big.Stopped)
	}
}
