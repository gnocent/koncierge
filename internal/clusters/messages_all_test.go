package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/source"
)

// allPageOut is the answer of a reading of every partition, as the test reads it.
type allPageOut struct {
	Items            []messageOut       `json:"items"`
	Scanned          int                `json:"scanned"`
	Stopped          string             `json:"stopped"`
	PartitionsRead   int                `json:"partitions_read"`
	PartitionsFailed []partitionFailure `json:"partitions_failed"`
	Cursor           string             `json:"cursor"`
	RawMasked        bool               `json:"raw_masked"`
}

const hotAll = "/api/v1/clusters/demo/topics/hot-events/messages?from=0"

func (r *rig) allPage(query string) allPageOut {
	r.t.Helper()
	var p allPageOut
	if status := r.get(hotAll+query, &p); status != 200 {
		r.t.Fatalf("GET %s: %d", hotAll+query, status)
	}
	return p
}

// logSize is the messages that the partitions of a topic hold.
func (r *rig) logSize(topic string) (total int, partitions int) {
	r.t.Helper()
	snap := r.c.coll.Latest().Offsets
	for p, end := range snap.End[topic] {
		total += int(end - snap.Start[topic][p])
		partitions++
	}
	return total, partitions
}

// failScan fails the reading of some partitions, as a partition with no leader does.
type failScan struct {
	source.Source
	bad map[int32]error
}

func (s failScan) Scan(ctx context.Context, topic string, partition int32, from int64, fn func(source.Record) bool) error {
	if err := s.bad[partition]; err != nil {
		return err
	}
	return s.Source.Scan(ctx, topic, partition, from, fn)
}

// Every partition is read and the messages come merged by date, then partition, then offset, each one
// with its partition.
func TestReadAllPartitionsMerged(t *testing.T) {
	r := newRig(t)
	r.run(2)
	total, parts := r.logSize("hot-events")
	if parts != 3 || total == 0 {
		t.Fatalf("the topic: %d messages on %d partitions", total, parts)
	}
	p := r.allPage("&limit=1000")
	if len(p.Items) != total || p.Stopped != "end" || p.PartitionsRead != 3 || len(p.PartitionsFailed) != 0 || p.Cursor != "" {
		t.Fatalf("page: %d of %d messages, stopped %q, read %d, failed %v, cursor %q", len(p.Items), total, p.Stopped, p.PartitionsRead, p.PartitionsFailed, p.Cursor)
	}
	seen := map[int32]int{}
	for i, m := range p.Items {
		seen[m.Partition]++
		if i > 0 && !earlier(p.Items[i-1], m) {
			t.Fatalf("%d: (%d, %d, %d) is not after (%d, %d, %d)", i, m.Timestamp, m.Partition, m.Offset,
				p.Items[i-1].Timestamp, p.Items[i-1].Partition, p.Items[i-1].Offset)
		}
	}
	if len(seen) != 3 {
		t.Errorf("partitions seen: %v", seen)
	}
	// What each partition gives is what a reading of that partition alone gives.
	for part := int32(0); part < 3; part++ {
		one := r.page("hot-events", part, "from=0&limit=1000")
		var got []int64
		for _, m := range p.Items {
			if m.Partition == part {
				got = append(got, m.Offset)
			}
		}
		if len(one.Items) != len(got) {
			t.Errorf("partition %d: %d alone, %d merged", part, len(one.Items), len(got))
		}
	}
}

// A page that stops at its limit gives a cursor, and the pages that follow from the cursors have every
// message once, in the order of a single reading.
func TestReadAllPartitionsByCursor(t *testing.T) {
	r := newRig(t)
	r.run(2)
	whole := r.allPage("&limit=1000")
	type key struct {
		part int32
		off  int64
	}
	var got []key
	query := "&limit=25"
	pages := 0
	for {
		p := r.allPage(query)
		pages++
		if len(p.Items) > 25 {
			t.Fatalf("page %d: %d messages", pages, len(p.Items))
		}
		for _, m := range p.Items {
			got = append(got, key{m.Partition, m.Offset})
		}
		if p.Cursor == "" {
			if p.Stopped != "end" {
				t.Fatalf("last page: stopped %q", p.Stopped)
			}
			break
		}
		if p.Stopped != "limit" {
			t.Fatalf("page %d: stopped %q with a cursor", pages, p.Stopped)
		}
		query = "&limit=25&cursor=" + p.Cursor
		if pages > 100 {
			t.Fatal("the cursor does not advance")
		}
	}
	if pages < 3 || len(got) != len(whole.Items) {
		t.Fatalf("%d pages, %d messages, want %d", pages, len(got), len(whole.Items))
	}
	for i, m := range whole.Items {
		if got[i] != (key{m.Partition, m.Offset}) {
			t.Fatalf("message %d: %v, want %v", i, got[i], key{m.Partition, m.Offset})
		}
	}
	// The cursor is the start: a reading from it does not need the date.
	first := r.allPage("&limit=5")
	var again allPageOut
	if status := r.get("/api/v1/clusters/demo/topics/hot-events/messages?limit=5&cursor="+first.Cursor, &again); status != 200 || len(again.Items) != 5 || (again.Items[0].Partition == first.Items[4].Partition && again.Items[0].Offset == first.Items[4].Offset) {
		t.Errorf("by cursor alone: %d %d messages", status, len(again.Items))
	}
	if status := r.get("/api/v1/clusters/demo/topics/hot-events/messages?cursor=not-a-cursor", nil); status != 400 {
		t.Errorf("a cursor of nobody: %d", status)
	}
}

// The until date bounds the window of every partition.
func TestReadAllPartitionsUntil(t *testing.T) {
	r := newRig(t)
	r.run(2)
	whole := r.allPage("&limit=1000")
	mid := whole.Items[len(whole.Items)/2].Timestamp
	p := r.allPage(fmt.Sprintf("&limit=1000&until=%d", mid))
	if p.Stopped != "until" || len(p.Items) == 0 || len(p.Items) >= len(whole.Items) {
		t.Fatalf("until: %d of %d, stopped %q", len(p.Items), len(whole.Items), p.Stopped)
	}
	for _, m := range p.Items {
		if m.Timestamp >= mid {
			t.Errorf("message at %d, past the bound %d", m.Timestamp, mid)
		}
	}
	if status := r.get(fmt.Sprintf("%s&until=0", hotAll), nil); status != 400 {
		t.Errorf("until at from: %d", status)
	}
}

// A partition that cannot be read is told, with its error, and the others are read: it does not fail
// the reading, unless no partition can be read.
func TestReadAllPartitionsOneFails(t *testing.T) {
	r := newRig(t)
	r.run(2)
	real := r.c.src
	r.c.src = failScan{real, map[int32]error{1: errors.New("no leader for hot-events/1")}}
	p := r.allPage("&limit=1000")
	if p.PartitionsRead != 2 || len(p.PartitionsFailed) != 1 || p.PartitionsFailed[0].Partition != 1 ||
		!strings.Contains(p.PartitionsFailed[0].Error, "no leader") || p.Stopped != "end" || len(p.Items) == 0 {
		t.Fatalf("page: read %d, failed %v, stopped %q, %d messages", p.PartitionsRead, p.PartitionsFailed, p.Stopped, len(p.Items))
	}
	for _, m := range p.Items {
		if m.Partition == 1 {
			t.Fatalf("a message of the partition that failed: %+v", m)
		}
	}
	// It can be tried again from the cursor, once the partition is back.
	if p.Cursor == "" {
		t.Fatal("no cursor to try the partition again")
	}
	r.c.src = real
	back := r.allPage("&limit=1000&cursor=" + p.Cursor)
	if len(back.PartitionsFailed) != 0 || len(back.Items) == 0 {
		t.Fatalf("after: %+v", back.PartitionsFailed)
	}
	for _, m := range back.Items {
		if m.Partition != 1 {
			t.Fatalf("a message again of the partition %d", m.Partition)
		}
	}
	// None can be read: the cluster is unreachable, as for one partition.
	r.c.src = failScan{real, map[int32]error{0: errors.New("down"), 1: errors.New("down"), 2: errors.New("down")}}
	if status, body := r.rawGet(hotAll); status != 502 || !strings.Contains(string(body), "cluster_unreachable") {
		t.Errorf("none readable: %d %s", status, body)
	}
}

// Without a partition a reading is a window of dates: an offset means a message on one partition only.
func TestReadAllPartitionsNeedsDates(t *testing.T) {
	r := newRig(t)
	r.run(2)
	const base = "/api/v1/clusters/demo/topics/hot-events/messages"
	for path, want := range map[string]int{
		base:                                                400, // from is required
		base + "?limit=10":                                  400,
		base + "?offset=10&from=0":                          400,
		base + "?until_offset=10&from=0":                    400,
		base + "?around=10":                                 400,
		base + "?around=10&from=0":                          400,
		base + "?before=3&from=0":                           400,
		base + "?from=0&partition=1&cursor=x":               400,
		base + "?from=x":                                    400,
		base + "?from=0":                                    200,
		base + "?from=0&partition=1":                        200,
		"/api/v1/clusters/demo/topics/nope/messages?from=0": 404,
	} {
		if status := r.get(path, nil); status != want {
			t.Errorf("%s: %d, want %d", path, status, want)
		}
	}
}

// The masking is that of the reading of one partition, on every message that the merge gives and in
// the RAW view: who is not exempted never reads the field, who is reads it.
func TestReadAllPartitionsAreMasked(t *testing.T) {
	m := newMaskRig(t)
	for part := int32(0); part < 3; part++ {
		if _, _, err := m.sim.Produce(context.Background(), "audit-log", source.Record{Partition: part, Key: []byte("kmask"), Value: []byte(customerJSON)}); err != nil {
			t.Fatal(err)
		}
	}
	const path = "/api/v1/clusters/demo/topics/audit-log/messages?from=0&key=kmask&limit=100"
	read := func(p *person) (allPageOut, string) {
		status, out := p.do("GET", path, nil)
		if status != 200 {
			t.Fatalf("%s: %d %s", path, status, out)
		}
		var page allPageOut
		if err := json.Unmarshal([]byte(out), &page); err != nil {
			t.Fatal(err)
		}
		return page, out
	}
	page, body := read(m.alice)
	var parts []int32
	for _, it := range page.Items {
		parts = append(parts, it.Partition)
		if it.Raw != nil || len(it.Masked) == 0 || !strings.Contains(it.Value.Text, `"email": "z•••@example.com"`) {
			t.Errorf("masked message: %+v", it)
		}
	}
	slices.Sort(parts)
	if !slices.Equal(parts, []int32{0, 1, 2}) || !page.RawMasked || strings.Contains(body, "zorglub") || strings.Contains(body, `"base64"`) {
		t.Errorf("alice: partitions %v, raw_masked %v: %.300s", parts, page.RawMasked, body)
	}
	page, body = read(m.carol)
	if len(page.Items) != 3 || page.RawMasked || !strings.Contains(body, "zorglub") {
		t.Errorf("carol: %d messages, raw_masked %v", len(page.Items), page.RawMasked)
	}
	for _, it := range page.Items {
		if it.Raw == nil || len(it.Masked) != 0 {
			t.Errorf("exempted message: %+v", it)
		}
	}
	// The filters judge the masked text, as for one partition.
	if status, out := m.alice.do("GET", path+"&value=zorglub", nil); status != 200 || strings.Contains(out, "kmask") {
		t.Errorf("a filter on the clear text: %d %.200s", status, out)
	}
	// One entry in the audit trail for the reading.
	entries, err := m.server.Store().Audits(context.Background(), 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range entries {
		found = found || (e.Action == "messages.read" && e.Target == "demo/audit-log/all")
	}
	if !found {
		t.Errorf("audit: %+v", entries)
	}
	if status, _ := m.rita.do("GET", path, nil); status != 403 {
		t.Errorf("a reader of the cluster: %d", status)
	}
}

// The merge stops before the message of a partition that ran out of budget, since that one may hold an
// earlier message, and the positions it gives lose and repeat nothing.
func TestMergeStopsBeforeAPartitionThatRanOut(t *testing.T) {
	at := func(part int32, off, ts int64) messageOut {
		return messageOut{Partition: part, Offset: off, Timestamp: ts, read: 10}
	}
	reads := []partRead{
		{id: 0, items: []messageOut{at(0, 5, 100), at(0, 6, 300), at(0, 7, 500)}, next: 8, stopped: "limit"},
		{id: 1, items: []messageOut{at(1, 2, 200), at(1, 3, 250)}, next: 4, stopped: "scan"},
		{id: 2, items: []messageOut{at(2, 9, 100)}, next: 10, stopped: "end"},
	}
	items, stopped, pos := mergeReads(reads, 100, 1000)
	var got []string
	for _, m := range items {
		got = append(got, fmt.Sprintf("%d/%d", m.Partition, m.Offset))
	}
	// (100, 0), (100, 2), (200, 1), (250, 1), then the partition 1 has run out: its next message may be
	// dated before the 300 of the partition 0.
	if want := []string{"0/5", "2/9", "1/2", "1/3"}; !slices.Equal(got, want) || stopped != "scan" {
		t.Fatalf("merged %v, stopped %q", got, stopped)
	}
	if want := map[int32]int64{0: 6, 1: 4, 2: 10}; fmt.Sprint(pos) != fmt.Sprint(want) {
		t.Errorf("positions %v, want %v", pos, want)
	}
	// The limit comes before a budget that would end the reading anyway, and the 8 MiB too.
	if items, stopped, pos := mergeReads(reads, 2, 1000); len(items) != 2 || stopped != "limit" || pos[0] != 6 || pos[2] != 10 {
		t.Errorf("limit: %d, %q, %v", len(items), stopped, pos)
	}
	if items, stopped, _ := mergeReads(reads, 100, 25); len(items) != 2 || stopped != "bytes" {
		t.Errorf("bytes: %d, %q", len(items), stopped)
	}
}
