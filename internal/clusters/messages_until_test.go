package clusters

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"

	"koncierge/internal/source"
)

// lateArrivals is a source whose partition receives messages after the bound was
// resolved: Scan gives them after the log it holds, at the offsets that follow its end.
type lateArrivals struct {
	source.Source
	late []source.Record
}

func (s lateArrivals) Scan(ctx context.Context, topic string, partition int32, from int64, fn func(source.Record) bool) error {
	cont := true
	if err := s.Source.Scan(ctx, topic, partition, from, func(r source.Record) bool {
		cont = fn(r)
		return cont
	}); err != nil || !cont {
		return err
	}
	for _, r := range s.late {
		if r.Offset >= from && !fn(r) {
			return nil
		}
	}
	return nil
}

const orders2 = "/api/v1/clusters/demo/topics/orders/messages?partition=2&limit=200"

// firstAt gives the first offset of a page whose message is dated at or after ms.
func firstAt(items []messageOut, ms int64) int64 {
	for _, m := range items {
		if m.Timestamp >= ms {
			return m.Offset
		}
	}
	return -1
}

// The window [from, until): the bound is excluded, a window that holds nothing, a bound
// before the log or past its end, and the dates that are not in order (simulator).
func TestMessagesUntilOnTheSimulator(t *testing.T) {
	r := newRig(t)
	r.run(2)
	var all pageOut
	if status := r.get(orders2+"&offset=100", &all); status != 200 || len(all.Items) < 100 {
		t.Fatalf("whole: %d %d", status, len(all.Items))
	}
	// A bound on a date that some message carries, and not the first of the page.
	bound := all.Items[len(all.Items)/2].Timestamp
	u := firstAt(all.Items, bound)
	if u <= 100 {
		t.Fatalf("test data: the bound resolves to %d", u)
	}

	var p pageOut
	if status := r.get(fmt.Sprintf("%s&offset=100&until=%d", orders2, bound), &p); status != 200 {
		t.Fatalf("until: %d", status)
	}
	if p.Stopped != "until" || p.Next != u || int64(len(p.Items)) != u-100 || p.Items[len(p.Items)-1].Offset != u-1 {
		t.Errorf("until the bound: stopped %q next %d (want %d), %d items", p.Stopped, p.Next, u, len(p.Items))
	}
	for _, m := range p.Items {
		if m.Timestamp >= bound {
			t.Errorf("offset %d dated %d is not before the bound %d", m.Offset, m.Timestamp, bound)
		}
	}

	// RFC 3339 reads as a date in milliseconds.
	var rfc pageOut
	at := time.UnixMilli(bound).UTC().Format(time.RFC3339)
	r.get(fmt.Sprintf("%s&offset=100&until=%s", orders2, at), &rfc)
	if want := firstAt(all.Items, time.UnixMilli(bound).Truncate(time.Second).UnixMilli()); rfc.Stopped != "until" || rfc.Next != want {
		t.Errorf("rfc 3339: %q %d, want until %d", rfc.Stopped, rfc.Next, want)
	}

	// The bound counts before the page is full: the page is whole.
	var full pageOut
	n := int(u - 100)
	r.get(fmt.Sprintf("%s&offset=100&until=%d", strings.Replace(orders2, "limit=200", fmt.Sprintf("limit=%d", n), 1), bound), &full)
	if full.Stopped != "until" || len(full.Items) != n {
		t.Errorf("page full at the bound: %q %d items", full.Stopped, len(full.Items))
	}

	// A start already at the bound, or after it: an empty page.
	for _, start := range []int64{u, u + 5} {
		var empty pageOut
		r.get(fmt.Sprintf("%s&offset=%d&until=%d", orders2, start, bound), &empty)
		if len(empty.Items) != 0 || empty.Stopped != "until" || empty.Next < u || empty.Next != start {
			t.Errorf("start %d: %d items, %q, next %d", start, len(empty.Items), empty.Stopped, empty.Next)
		}
	}

	// A window of two dates.
	lo := all.Items[10].Timestamp
	var win pageOut
	r.get(fmt.Sprintf("%s&from=%d&until=%d", orders2, lo, bound), &win)
	if len(win.Items) == 0 || win.Items[0].Offset != firstAt(all.Items, lo) || win.Stopped != "until" || win.Next != u {
		t.Errorf("window: %d items from %d, %q, next %d (want %d)", len(win.Items), win.From, win.Stopped, win.Next, u)
	}

	// A bound before the whole log: nothing is read, and it says why.
	var before pageOut
	r.get(orders2+"&until=1", &before)
	if len(before.Items) != 0 || before.Stopped != "until" {
		t.Errorf("before the log: %d items, %q", len(before.Items), before.Stopped)
	}

	// A bound past the end of the log changes nothing.
	tail := int64(100)
	for {
		var more pageOut
		r.get(fmt.Sprintf("%s&offset=%d", orders2, tail), &more)
		if more.Stopped == "end" {
			break
		}
		tail = more.Next
	}
	var beyond, plain pageOut
	r.get(fmt.Sprintf("%s&offset=%d&until=%d", orders2, tail, r.clk.Now().Add(time.Hour).UnixMilli()), &beyond)
	r.get(fmt.Sprintf("%s&offset=%d", orders2, tail), &plain)
	if beyond.Stopped != "end" || beyond.Next != plain.Next || len(beyond.Items) != len(plain.Items) {
		t.Errorf("past the end: %q next %d, %d items; without the bound %q next %d, %d items",
			beyond.Stopped, beyond.Next, len(beyond.Items), plain.Stopped, plain.Next, len(plain.Items))
	}

	// Two dates in the wrong order are a 400, and so is a date that is not one.
	for query, want := range map[string]int{
		fmt.Sprintf("from=%d&until=%d", bound, bound):   400,
		fmt.Sprintf("from=%d&until=%d", bound, bound-1): 400,
		fmt.Sprintf("from=%d&until=%d", bound, bound+1): 200,
		"until=yesterday": 400,
		fmt.Sprintf("offset=%d&until=%d", u+3, bound-100): 200, // an offset has no date to compare
	} {
		if status := r.get(orders2+"&"+query, nil); status != want {
			t.Errorf("%s: %d, want %d", query, status, want)
		}
	}

	// The bound goes to the audit trail with the offset it resolved to.
	entries, err := r.server.Store().Audits(r.ctx, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range entries {
		found = found || (e.Action == "messages.read" && strings.Contains(fmt.Sprint(e.Details), fmt.Sprintf("until_offset\":%d", u)))
	}
	if !found {
		t.Errorf("audit: %+v", entries[:min(3, len(entries))])
	}
}

// The same on a fake broker: dates are the broker's, offsets resolved by the real client.
func TestMessagesUntilOnAFakeBroker(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "t"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	r := rigWith(t, fmt.Sprintf("clusters:\n  - id: demo\n    name: Demo\n    bootstrap: [%s]\n", fc.ListenAddrs()[0]))
	cl, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	// Ten messages, a second apart, two of them (offsets 4 and 5) on the same instant.
	base := time.Now().Add(-time.Hour).Truncate(time.Second)
	ts := []int{0, 1, 2, 3, 4, 4, 6, 7, 8, 9}
	for i, s := range ts {
		rec := &kgo.Record{Topic: "t", Partition: 0, Value: fmt.Appendf(nil, "m%d", i), Timestamp: base.Add(time.Duration(s) * time.Second)}
		if err := cl.ProduceSync(context.Background(), rec).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}
	page := func(query string) pageOut {
		t.Helper()
		var p pageOut
		if status := r.get("/api/v1/clusters/demo/topics/t/messages?partition=0&"+query, &p); status != 200 {
			t.Fatalf("%s: %d", query, status)
		}
		return p
	}
	ms := func(s int) int64 { return base.Add(time.Duration(s) * time.Second).UnixMilli() }

	// The bound is excluded and resolves to the first message dated at it: both messages of
	// the second 4 are out of the window, not just the first.
	if p := page(fmt.Sprintf("until=%d", ms(4))); len(p.Items) != 4 || p.Stopped != "until" || p.Next != 4 {
		t.Errorf("until 4: %d items, %q, next %d", len(p.Items), p.Stopped, p.Next)
	}
	// A bound on a date no message has takes the next message's offset.
	if p := page(fmt.Sprintf("until=%d", ms(5))); len(p.Items) != 6 || p.Stopped != "until" || p.Next != 6 {
		t.Errorf("until 5: %d items, %q, next %d", len(p.Items), p.Stopped, p.Next)
	}
	if p := page(fmt.Sprintf("from=%d&until=%d", ms(2), ms(7))); len(p.Items) != 5 || p.Items[0].Offset != 2 || p.Stopped != "until" || p.Next != 7 {
		t.Errorf("window 2..7: %+v", p)
	}
	// A window with nothing in it, before the log, past its end.
	if p := page(fmt.Sprintf("offset=6&until=%d", ms(5))); len(p.Items) != 0 || p.Stopped != "until" {
		t.Errorf("start after the bound: %d items, %q", len(p.Items), p.Stopped)
	}
	if p := page("until=1"); len(p.Items) != 0 || p.Stopped != "until" {
		t.Errorf("before the log: %d items, %q", len(p.Items), p.Stopped)
	}
	if p := page(fmt.Sprintf("until=%d", ms(100))); len(p.Items) != 10 || p.Stopped != "end" || p.Next != 10 {
		t.Errorf("past the end: %d items, %q, next %d", len(p.Items), p.Stopped, p.Next)
	}
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/t/messages?partition=0&from=%d&until=%d", ms(5), ms(2)), nil); status != 400 {
		t.Errorf("dates in the wrong order: %d", status)
	}
}

// A bound past the end of the log resolves to the end offset E. A message that arrives at E
// during the reading is dated before the bound ("today": the bound is tomorrow): it is in the
// window and the reading goes on; the first one dated at the bound or after ends it.
func TestMessagesUntilPastTheEndWhileMessagesArrive(t *testing.T) {
	r := newRig(t)
	r.run(2)
	bound := r.clk.Now().Add(time.Hour).UnixMilli()
	end, err := r.c.src.OffsetAfter(r.ctx, "orders", 2, bound)
	if err != nil {
		t.Fatal(err)
	}
	rec := func(offset, ms int64) source.Record {
		return source.Record{Partition: 2, Offset: offset, Timestamp: ms, Value: []byte("late")}
	}
	r.c.src = lateArrivals{r.c.src, []source.Record{
		rec(end, bound-60_000), rec(end+1, bound-1), rec(end+2, bound), rec(end+3, bound+1000),
	}}
	var p pageOut
	if status := r.get(fmt.Sprintf("%s&offset=%d&until=%d", orders2, end-2, bound), &p); status != 200 {
		t.Fatalf("status %d", status)
	}
	if len(p.Items) != 4 || p.Items[3].Offset != end+1 || p.Stopped != "until" || p.Next != end+2 {
		t.Errorf("%d items, stopped %q, next %d; want 4 items to offset %d, until, next %d", len(p.Items), p.Stopped, p.Next, end+1, end+2)
	}

	// Without a message dated at the bound, the log ends: the end, not the bound.
	r.c.src = lateArrivals{r.c.src.(lateArrivals).Source, []source.Record{rec(end, bound-60_000)}}
	var q pageOut
	r.get(fmt.Sprintf("%s&offset=%d&until=%d", orders2, end-2, bound), &q)
	if len(q.Items) != 3 || q.Stopped != "end" || q.Next != end+1 {
		t.Errorf("no message at the bound: %d items, %q, next %d", len(q.Items), q.Stopped, q.Next)
	}
}
