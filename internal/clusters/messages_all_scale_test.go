package clusters

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/source"
)

// wide is a cluster on a fake broker with topics of many partitions: w (60 partitions, two messages on
// each), n (4 partitions, two messages on each), s (60 partitions, messages on three of them), b (40
// partitions, 6,000 messages on the first one only).
type wide struct {
	*rig
	fc *kfake.Cluster
	// lists counts the ListOffsets requests that the broker received.
	lists atomic.Int64
}

func newWide(t *testing.T) *wide {
	t.Helper()
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(60, "w", "s"), kfake.SeedTopics(4, "n"), kfake.SeedTopics(40, "b"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	w := &wide{fc: fc}
	fc.Control(func(req kmsg.Request) (kmsg.Response, error, bool) {
		if _, ok := req.(*kmsg.ListOffsetsRequest); ok {
			w.lists.Add(1)
		}
		return nil, nil, false
	})
	fill(t, fc, "w", 60, 2)
	fill(t, fc, "n", 4, 2)
	prod, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		t.Fatal(err)
	}
	defer prod.Close()
	var recs []*kgo.Record
	for _, p := range []int32{3, 17, 40} {
		recs = append(recs, &kgo.Record{Topic: "s", Partition: p, Value: []byte("s")}, &kgo.Record{Topic: "s", Partition: p, Value: []byte("s")})
	}
	for i := range 6000 {
		recs = append(recs, &kgo.Record{Topic: "b", Partition: 0, Value: fmt.Appendf(nil, "message %d", i)})
	}
	if err := prod.ProduceSync(context.Background(), recs...).FirstErr(); err != nil {
		t.Fatal(err)
	}
	w.rig = rigWith(t, fmt.Sprintf("clusters:\n  - id: demo\n    name: Demo\n    bootstrap: [%s]\n", fc.ListenAddrs()[0]))
	w.run(2)
	return w
}

func (w *wide) read(topic, query string) (allPageOut, int64) {
	w.t.Helper()
	before := w.lists.Load()
	var p allPageOut
	path := "/api/v1/clusters/demo/topics/" + topic + "/messages?from=0" + query
	if status := w.get(path, &p); status != 200 {
		w.t.Fatalf("GET %s: %d", path, status)
	}
	return p, w.lists.Load() - before
}

// readCounts is a source that tells how many Readers a reading opens and how many partitions they read.
type readCounts struct {
	source.Source
	inner  bulkSource
	opened atomic.Int64
	scans  atomic.Int64
}

func (c *readCounts) OffsetsAfter(ctx context.Context, topics []string, ms int64) (map[string]map[int32]int64, error) {
	return c.inner.OffsetsAfter(ctx, topics, ms)
}

func (c *readCounts) EndOffsets(ctx context.Context, topic string) (map[int32]int64, error) {
	return c.inner.EndOffsets(ctx, topic)
}

func (c *readCounts) OpenReader() source.Reader {
	c.opened.Add(1)
	return countedReader{c.inner.OpenReader(), &c.scans}
}

type countedReader struct {
	source.Reader
	scans *atomic.Int64
}

func (r countedReader) ScanTo(ctx context.Context, topic string, partition int32, from, end int64, fn func(source.Record) bool) error {
	r.scans.Add(1)
	return r.Reader.ScanTo(ctx, topic, partition, from, end, fn)
}

// The offsets that the window needs are listed once for the whole topic: the requests of ListOffsets
// that a reading sends do not grow with its partitions. The partitions are read on at most 8 connections,
// and a partition with nothing in the window is not opened.
func TestReadAllListsOffsetsOnceForAllThePartitions(t *testing.T) {
	w := newWide(t)
	small, smallLists := w.read("n", "&limit=1000")
	big, bigLists := w.read("w", "&limit=1000")
	if len(small.Items) != 8 || len(big.Items) != 120 || big.Stopped != "end" || big.PartitionsRead != 60 {
		t.Fatalf("4 partitions: %d messages; 60: %d, stopped %q, read %d", len(small.Items), len(big.Items), big.Stopped, big.PartitionsRead)
	}
	if bigLists != smallLists || bigLists == 0 || bigLists > 4 {
		t.Errorf("ListOffsets: %d for 4 partitions, %d for 60", smallLists, bigLists)
	}
	// With an end date: one listing more, not one for each partition.
	_, untilLists := w.read("w", fmt.Sprintf("&limit=1000&until=%d", time.Now().Add(time.Hour).UnixMilli()))
	if untilLists > bigLists+2 {
		t.Errorf("with until: %d requests, %d without", untilLists, bigLists)
	}

	src := &readCounts{Source: w.c.src, inner: w.c.src.(bulkSource)}
	w.c.src = src
	p, _ := w.read("w", "&limit=1000")
	if len(p.Items) != 120 || src.opened.Load() > maxParallelPartitions || src.opened.Load() == 0 || src.scans.Load() != 60 {
		t.Errorf("60 partitions: %d messages, %d readers opened, %d partitions scanned", len(p.Items), src.opened.Load(), src.scans.Load())
	}
	// Three partitions out of 60 hold messages: the others are not opened.
	src.scans.Store(0)
	sparse, _ := w.read("s", "&limit=1000")
	if len(sparse.Items) != 6 || sparse.Stopped != "end" || sparse.PartitionsRead != 60 || src.scans.Load() != 3 {
		t.Errorf("sparse: %d messages, stopped %q, read %d, %d partitions scanned", len(sparse.Items), sparse.Stopped, sparse.PartitionsRead, src.scans.Load())
	}
	// A window that begins after the end of every log opens none.
	src.scans.Store(0)
	var none allPageOut
	if status := w.get(fmt.Sprintf("/api/v1/clusters/demo/topics/s/messages?from=%d", time.Now().Add(time.Hour).UnixMilli()), &none); status != 200 || len(none.Items) != 0 || none.Stopped != "end" || src.scans.Load() != 0 {
		t.Errorf("after the end: %d, %d messages, stopped %q, %d scanned", status, len(none.Items), none.Stopped, src.scans.Load())
	}
}

// The budget of messages judged is that of the whole reading: a topic of 40 partitions of which one is
// active reads that one to its end, not 200,000/40 = 5,000 messages of it.
func TestReadAllTheBudgetOfTheScanIsShared(t *testing.T) {
	w := newWide(t)
	p, _ := w.read("b", "&limit=1000&value=no-message-has-this")
	if p.Stopped != "end" || p.Scanned != 6000 || len(p.Items) != 0 || p.Cursor != "" {
		t.Fatalf("scanned %d, stopped %q, %d messages, cursor %q: a share of the budget stopped the active partition", p.Scanned, p.Stopped, len(p.Items), p.Cursor)
	}
	// Kept, they are read as pages of the limit, from the one partition.
	q, _ := w.read("b", "&limit=100")
	if len(q.Items) != 100 || q.Stopped != "limit" || q.PartitionsRead != 40 {
		t.Fatalf("limit: %d messages, stopped %q", len(q.Items), q.Stopped)
	}
	for i, m := range q.Items {
		if m.Partition != 0 || m.Offset != int64(i) {
			t.Fatalf("message %d: %+v", i, m)
		}
	}
}

// The audit trail keeps where the reading was: first and last offset of each partition read, 50 partitions
// at most and the count of them.
func TestReadAllAuditsTheOffsetsRead(t *testing.T) {
	w := newWide(t)
	w.read("w", "&limit=1000")
	w.read("n", "&limit=1000")
	entries, err := w.server.Store().Audits(w.ctx, 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	type details struct {
		Offsets           []readRange `json:"offsets"`
		OffsetsPartitions int         `json:"offsets_partitions"`
	}
	seen := map[string]details{}
	for _, e := range entries {
		if e.Action != "messages.read" {
			continue
		}
		var d details
		if err := json.Unmarshal(e.Details, &d); err != nil {
			t.Fatal(err)
		}
		seen[e.Target] = d
	}
	if d := seen["demo/w/all"]; len(d.Offsets) != maxAuditedRanges || d.OffsetsPartitions != 60 || d.Offsets[0] != (readRange{0, 0, 1}) || d.Offsets[49] != (readRange{49, 0, 1}) {
		t.Errorf("60 partitions: %d ranges, %d partitions, %+v", len(d.Offsets), d.OffsetsPartitions, d.Offsets[:min(2, len(d.Offsets))])
	}
	if d := seen["demo/n/all"]; len(d.Offsets) != 4 || d.OffsetsPartitions != 4 || d.Offsets[3] != (readRange{3, 0, 1}) {
		t.Errorf("4 partitions: %+v", d)
	}
}

// signed makes a cursor as this server does, with a key of one's own.
func signed(key []byte, payload string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// A cursor is the one that this server gave for this topic and this window: a forged one, one of
// another topic, of another window or of before a restart is a 400 cursor_invalid, and the audit trail,
// which writes the from of the cursor, cannot be made to say another.
func TestReadAllCursorIsBoundAndSigned(t *testing.T) {
	r := newRig(t)
	r.run(2)
	first := r.allPage("&limit=5")
	if first.Cursor == "" {
		t.Fatal("no cursor")
	}
	const hot = "/api/v1/clusters/demo/topics/hot-events/messages"
	forged := []struct{ name, query string }{
		{"unsigned, in the form of before", "cursor=" + base64.RawURLEncoding.EncodeToString([]byte(`{"from":0,"next":{"0":0}}`))},
		{"unsigned, in the form of the signed", "cursor=" + base64.RawURLEncoding.EncodeToString([]byte(`{"c":"demo","t":"hot-events","f":0}`)) + ".AAAA"},
		{"another key", "cursor=" + signed([]byte("not the key of this process"), `{"c":"demo","t":"hot-events","f":0}`)},
		{"another cluster", "cursor=" + allCursor{Cluster: "other", Topic: "hot-events"}.encode()},
		{"another topic", "cursor=" + allCursor{Cluster: "demo", Topic: "orders"}.encode()},
		{"signature changed", "cursor=" + first.Cursor[:len(first.Cursor)-2] + "AA"},
		{"payload changed", "cursor=" + base64.RawURLEncoding.EncodeToString([]byte(`{"c":"demo","t":"hot-events","f":0}`)) + first.Cursor[strings.Index(first.Cursor, "."):]},
		{"another from", "from=5&cursor=" + first.Cursor},
		{"an end the first page had not", fmt.Sprintf("until=%d&cursor=%s", time.Now().UnixMilli(), first.Cursor)},
	}
	for _, f := range forged {
		status, body := r.rawGet(hot + "?limit=5&" + f.query)
		if status != 400 || !strings.Contains(string(body), "cursor_invalid") {
			t.Errorf("%s: %d %s", f.name, status, body)
		}
	}
	// The topic of the cursor is the one it was given for.
	if status, body := r.rawGet("/api/v1/clusters/demo/topics/orders/messages?limit=5&cursor=" + first.Cursor); status != 400 || !strings.Contains(string(body), "cursor_invalid") {
		t.Errorf("a cursor of hot-events on orders: %d %s", status, body)
	}
	// And the cursor that it gave, with the window it was for, is read.
	for _, q := range []string{"cursor=" + first.Cursor, "from=0&cursor=" + first.Cursor} {
		var p allPageOut
		if status := r.get(hot+"?limit=5&"+q, &p); status != 200 || len(p.Items) != 5 {
			t.Errorf("%s: %d, %d messages", q, status, len(p.Items))
		}
	}
	// The window of a cursor with an end is the window with that end.
	whole := r.allPage("&limit=1000")
	until := whole.Items[len(whole.Items)/2].Timestamp
	bound := r.allPage(fmt.Sprintf("&limit=5&until=%d", until))
	if bound.Cursor == "" {
		t.Fatal("no cursor with until")
	}
	if status := r.get(fmt.Sprintf("%s?limit=5&until=%d&cursor=%s", hot, until, bound.Cursor), nil); status != 200 {
		t.Errorf("cursor with its end: %d", status)
	}
	if status := r.get(fmt.Sprintf("%s?limit=5&cursor=%s", hot, bound.Cursor), nil); status != 400 {
		t.Errorf("cursor with an end, read without it: %d", status)
	}
}

// slowOnce is a source whose partition runs out of its budget once: it gives n messages, then the
// deadline that a budget that falls is, and reads as the others afterwards.
type slowOnce struct {
	source.Source
	partition int32
	n         int
	spent     atomic.Bool
}

func (s *slowOnce) Scan(ctx context.Context, topic string, partition int32, from int64, fn func(source.Record) bool) error {
	if partition != s.partition || s.spent.Load() {
		return s.Source.Scan(ctx, topic, partition, from, fn)
	}
	s.spent.Store(true)
	given := 0
	if s.n > 0 {
		cont := true
		err := s.Source.Scan(ctx, topic, partition, from, func(r source.Record) bool {
			given++
			cont = fn(r) && given < s.n
			return cont
		})
		if err != nil || !cont && given < s.n {
			return err
		}
	}
	return context.DeadlineExceeded
}

type pos struct {
	part int32
	off  int64
}

// A partition that runs out of time says what it reached: the page gives what is sure, the messages
// dated before that, none after, never an empty page for a partition that gave something, and the
// pages that follow from the cursors have every message once, where the partition is back.
func TestReadAllASlowPartitionLosesAndRepeatsNothing(t *testing.T) {
	for _, n := range []int{7, 0} {
		t.Run(fmt.Sprintf("after %d messages", n), func(t *testing.T) {
			r := newRig(t)
			r.run(2)
			whole := r.allPage("&limit=1000")
			var last messageOut // the last message that partition 1 gave before it ran out
			if n > 0 {
				var seen int
				for _, m := range whole.Items {
					if m.Partition == 1 {
						if seen++; seen == n {
							last = m
						}
					}
				}
			}
			real := r.c.src
			r.c.src = &slowOnce{Source: real, partition: 1, n: n}
			page := r.allPage("&limit=1000")
			if page.Stopped != "time" || page.Cursor == "" || len(page.PartitionsFailed) != 0 {
				t.Fatalf("page: %d messages, stopped %q, cursor %q, failed %v", len(page.Items), page.Stopped, page.Cursor, page.PartitionsFailed)
			}
			if n > 0 && len(page.Items) == 0 {
				t.Fatal("an empty page, though the partitions read gave messages dated before what the slow one reached")
			}
			for _, m := range page.Items {
				// What is sure is what comes before the last message of the slow partition in the order of the merge.
				if n == 0 || (m.Partition != 1 && !earlier(m, last)) {
					t.Fatalf("message (%d, %d, %d) is not before (%d, %d, %d), the last that partition 1 gave", m.Timestamp, m.Partition, m.Offset, last.Timestamp, last.Partition, last.Offset)
				}
			}
			var got []pos
			for _, m := range page.Items {
				got = append(got, pos{m.Partition, m.Offset})
			}
			cursor := page.Cursor
			for pages := 0; cursor != ""; pages++ {
				if pages > 50 {
					t.Fatal("the cursor does not advance")
				}
				p := r.allPage("&limit=30&cursor=" + cursor)
				for _, m := range p.Items {
					got = append(got, pos{m.Partition, m.Offset})
				}
				cursor = p.Cursor
			}
			if len(got) != len(whole.Items) {
				t.Fatalf("%d messages by the cursors, %d at once", len(got), len(whole.Items))
			}
			for i, m := range whole.Items {
				if got[i] != (pos{m.Partition, m.Offset}) {
					t.Fatalf("message %d: %v, want %v: a gap or a repeat at the resume", i, got[i], pos{m.Partition, m.Offset})
				}
			}
		})
	}
}

// What a reading of every partition holds does not grow with the partitions: 1,000 messages of a topic
// of 6 partitions of 3,000 are read by rounds, 5*limit messages and one by partition at most (see readAll),
// not 1,000 of each.
func TestReadAllHoldsAFewMessagesNotTheLimitOfEachPartition(t *testing.T) {
	r := newRig(t)
	r.run(2)
	var p allPageOut
	if status := r.get("/api/v1/clusters/demo/topics/orders/messages?from=0&limit=1000", &p); status != 200 {
		t.Fatal(status)
	}
	if len(p.Items) != 1000 || p.Stopped != "limit" || p.PartitionsRead != 6 {
		t.Fatalf("%d messages, stopped %q, read %d", len(p.Items), p.Stopped, p.PartitionsRead)
	}
	if bound := 5*1000 + 6; p.Scanned > bound {
		t.Errorf("%d messages judged, and kept, for 1,000 given: the bound is %d", p.Scanned, bound)
	}
	for i := 1; i < len(p.Items); i++ {
		if !earlier(p.Items[i-1], p.Items[i]) {
			t.Fatalf("message %d is not after the one before", i)
		}
	}
}
