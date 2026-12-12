package clusters

import (
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/source"
)

// keyedRecords are n small records of the partition 2 of orders, the key of each alternately even and odd.
func keyedRecords(n int) []source.Record {
	recs := bigRecords(n, 100)
	for i := range recs {
		recs[i].Key = []byte([]string{"even", "odd"}[i%2])
	}
	return recs
}

func offsetsOf(items []messageOut) []int64 {
	out := make([]int64, len(items))
	for i, m := range items {
		out[i] = m.Offset
	}
	return out
}

func aroundRig(t *testing.T, n int) *rig {
	t.Helper()
	r := newRig(t)
	r.run(2)
	r.c.src = &batchSource{Source: r.c.src, recs: keyedRecords(n), waitAt: -1}
	return r
}

// A reading around an offset gives the messages before it and after it, the offset itself in the
// middle, and ends on the bound: the offset of the last one is in the window.
func TestMessagesAroundAnOffset(t *testing.T) {
	r := aroundRig(t, 300)
	var p pageOut
	if status := r.get(ordersMessages+"&around=150&before=3&after=4", &p); status != 200 {
		t.Fatalf("%d", status)
	}
	if got := offsetsOf(p.Items); len(got) != 8 || got[0] != 147 || got[7] != 154 || p.From != 147 || p.Stopped != "until" || p.Next != 155 {
		t.Errorf("offsets %v, from %d, stopped %s, next %d: want 147 to 154, from 147, until, next 155", got, p.From, p.Stopped, p.Next)
	}
	// What the screen draws when it says nothing: 10 before, 40 after.
	var d pageOut
	r.get(ordersMessages+"&around=150", &d)
	if got := offsetsOf(d.Items); len(got) != 51 || got[0] != 140 || got[50] != 190 {
		t.Errorf("by default: %d messages, %v", len(got), got)
	}
}

// The start of the log bounds the first message, and its end the last.
func TestMessagesAroundAnOffsetNearTheBoundsOfTheLog(t *testing.T) {
	r := aroundRig(t, 200)
	var p pageOut
	r.get(ordersMessages+"&around=2&before=10&after=1", &p)
	if got := offsetsOf(p.Items); len(got) != 4 || got[0] != 0 || p.From != 0 || p.Stopped != "until" {
		t.Errorf("start: %v, from %d, %s", got, p.From, p.Stopped)
	}
	var e pageOut
	r.get(ordersMessages+"&around=198&before=1&after=40", &e)
	if got := offsetsOf(e.Items); len(got) != 3 || got[2] != 199 || e.Stopped != "end" || e.Next != 200 {
		t.Errorf("end: %v, %s, next %d", got, e.Stopped, e.Next)
	}
}

// The filters look at the offsets of the window only.
func TestMessagesAroundAnOffsetWithFilters(t *testing.T) {
	r := aroundRig(t, 300)
	var p pageOut
	r.get(ordersMessages+"&around=100&before=4&after=4&key=even", &p)
	if got := offsetsOf(p.Items); fmt.Sprint(got) != "[96 98 100 102 104]" || p.Stopped != "until" || p.Scanned != 9 {
		t.Errorf("%v, %s, scanned %d", got, p.Stopped, p.Scanned)
	}
}

// A window larger than the page is a page: it says it was the limit and goes on from next.
func TestMessagesAroundAnOffsetLargerThanThePage(t *testing.T) {
	r := aroundRig(t, 300)
	var p pageOut
	r.get(ordersMessages+"&around=100&before=50&after=50&limit=10", &p)
	if len(p.Items) != 10 || p.Stopped != "limit" || p.From != 50 || p.Next != 60 {
		t.Errorf("%d messages, %s, from %d, next %d", len(p.Items), p.Stopped, p.From, p.Next)
	}
}

// around is a start and an end of its own: it does not go with the others, and is a number.
func TestMessagesAroundAnOffsetAsksForNothingElse(t *testing.T) {
	r := aroundRig(t, 50)
	for _, q := range []string{"around=5&offset=1", "around=5&from=1000", "around=5&until=2000", "around=-1", "around=x", "around=5&before=-1", "around=5&after=x", "before=3"} {
		if status := r.get(ordersMessages+"&"+q, nil); status != 400 {
			t.Errorf("%s: %d, want 400", q, status)
		}
	}
}

// The export of a window takes the same window, and the audit trail keeps it.
func TestExportAroundAnOffset(t *testing.T) {
	r := aroundRig(t, 300)
	var p pageOut
	export := strings.Replace(ordersMessages, "/messages?", "/messages/export?", 1)
	if status := r.get(export+"&around=100&before=2&after=2", &p); status != 200 || fmt.Sprint(offsetsOf(p.Items)) != "[98 99 100 101 102]" || p.Stopped != "until" {
		t.Errorf("%d: %v, %s", status, offsetsOf(p.Items), p.Stopped)
	}
	d := fmt.Sprint(r.lastAudit().Details)
	if !strings.Contains(d, "around") || !strings.Contains(d, "100") {
		t.Errorf("audit: %s", d)
	}
}

// until_offset is an end in offsets, excluded, as until is in dates: it goes with an offset or a date
// as a start, says until and gives the offset as next; with no other end, and a number.
func TestMessagesUntilAnOffset(t *testing.T) {
	r := aroundRig(t, 300)
	var p pageOut
	if status := r.get(ordersMessages+"&offset=20&until_offset=25", &p); status != 200 || fmt.Sprint(offsetsOf(p.Items)) != "[20 21 22 23 24]" || p.Stopped != "until" || p.Next != 25 {
		t.Errorf("%d: %v, %s, next %d", status, offsetsOf(p.Items), p.Stopped, p.Next)
	}
	var past pageOut
	if status := r.get(ordersMessages+"&offset=30&until_offset=25", &past); status != 200 || len(past.Items) != 0 || past.Stopped != "until" {
		t.Errorf("a start past the end: %d, %d messages, %s", status, len(past.Items), past.Stopped)
	}
	var beyond pageOut
	if status := r.get(ordersMessages+"&offset=290&until_offset=5000", &beyond); status != 200 || len(beyond.Items) != 10 || beyond.Stopped != "end" {
		t.Errorf("an end past the log: %d, %d messages, %s", status, len(beyond.Items), beyond.Stopped)
	}
	for _, q := range []string{"until_offset=-1", "until_offset=x", "until_offset=5&until=2000", "until_offset=5&around=3"} {
		if status := r.get(ordersMessages+"&"+q, nil); status != 400 {
			t.Errorf("%s: %d, want 400", q, status)
		}
	}
	export := strings.Replace(ordersMessages, "/messages?", "/messages/export?", 1)
	var e pageOut
	if status := r.get(export+"&offset=7&until_offset=10", &e); status != 200 || fmt.Sprint(offsetsOf(e.Items)) != "[7 8 9]" || e.Stopped != "until" {
		t.Errorf("export: %d %v %s", status, offsetsOf(e.Items), e.Stopped)
	}
}
