package clusters

import (
	"fmt"
	"testing"
)

// The list gives each topic its last read from the series of the commits: a topic that a group moves on is dated,
// one whose position does not move is older than the data; the filter by idle time keeps the second, counts its
// blocks, the sort orders on the date, and the messages are counted live.
func TestTheTopicsListDatesTheLastRead(t *testing.T) {
	r := newRig(t)
	r.run(80) // twenty minutes: points of five minutes of group_commit
	type listed struct {
		Items     []topicOut     `json:"items"`
		ReadIdles map[string]int `json:"read_idles"`
	}
	list := func(query string) (l listed, status int) {
		status = r.get("/api/v1/clusters/demo/topics?internal=true"+query, &l)
		return l, status
	}
	l, status := list("")
	if status != 200 {
		t.Fatalf("topics: %d", status)
	}
	by := map[string]topicOut{}
	for _, o := range l.Items {
		by[o.Name] = o
	}
	if o := by["clickstream"]; o.LastRead == nil || o.LastReadOpen || o.LastReadGone || o.Readers == 0 {
		t.Errorf("clickstream: %+v", o)
	}
	if o := by["orders"]; !o.LastReadOpen || o.LastReadGone {
		t.Errorf("orders, read before the data: %+v", o)
	}
	if o := by["audit-log"]; o.LastRead != nil || o.LastReadOpen || o.Readers != 0 {
		t.Errorf("audit-log, read by no group: %+v", o)
	}
	for name, o := range by {
		if o.MessagesApprox == nil {
			t.Errorf("%s: no messages_approx", name)
		}
	}
	// Twenty minutes of data: a read older than the data is at least twenty minutes old, which is idle for none of the blocks
	// (it was counted for all of them before: « idle for 15 days » after twenty minutes).
	if o := by["orders"]; o.LastRead == nil {
		t.Errorf("orders, read before the data: no date, the start of the data is expected: %+v", o)
	}
	if l.ReadIdles["24h"] != 0 || l.ReadIdles["15d"] != 0 {
		t.Errorf("blocks: %v", l.ReadIdles)
	}

	l, status = list("&read_idle=24h")
	if status != 200 || len(l.Items) != 0 {
		t.Errorf("idle for 24 h after twenty minutes of data: %d, %d rows", status, len(l.Items))
	}
	if _, status = list("&read_idle=3d"); status != 400 {
		t.Errorf("a block that does not exist: %d", status)
	}
	l, _ = list("&sort=last_read&desc=true")
	if l.Items[0].Name != "clickstream" {
		t.Errorf("most recently read first: %s", l.Items[0].Name)
	}
	l, status = list("&sort=messages&desc=true")
	if status != 200 || orZero(l.Items[0].MessagesApprox) < orZero(l.Items[1].MessagesApprox) {
		t.Errorf("sort by messages: %d", status)
	}

	// At a date, the series up to it: the list answers and the filter counts from that date.
	var past listed
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/topics?internal=true&at=%d", t0.UnixMilli()), &past); status != 200 {
		t.Errorf("at a date: %d", status)
	}
	for _, o := range past.Items {
		if o.MessagesApprox != nil {
			t.Errorf("%s at a date: messages %d", o.Name, *o.MessagesApprox)
		}
	}
}

// The filter by idle time is judged on the date of the last read, an open one included (its date is the start of the data).
func TestReadIdleForJudgesTheDateOfTheRead(t *testing.T) {
	now := int64(100 * 86_400_000)
	at := func(ago int64) *int64 { v := now - ago; return &v }
	for _, c := range []struct {
		name string
		o    topicOut
		want [3]bool // 24h, 7d, 15d
	}{
		{"open, data of twenty minutes", topicOut{LastRead: at(20 * 60_000), LastReadOpen: true}, [3]bool{false, false, false}},
		{"open, data of ten days", topicOut{LastRead: at(10 * 86_400_000), LastReadOpen: true}, [3]bool{true, true, false}},
		{"open, no date", topicOut{LastReadOpen: true}, [3]bool{true, true, true}},
		{"read two days ago", topicOut{LastRead: at(2 * 86_400_000)}, [3]bool{true, false, false}},
		{"read by no group", topicOut{}, [3]bool{false, false, false}},
	} {
		for i, name := range readIdleNames {
			if got := c.o.readIdleFor(name, now); got != c.want[i] {
				t.Errorf("%s, %s: %v, want %v", c.name, name, got, c.want[i])
			}
		}
	}
}

// The detail of a topic gives its last read as the list does.
func TestTheTopicDetailDatesTheLastRead(t *testing.T) {
	r := newRig(t)
	r.run(80)
	get := func(name string) topicOut {
		var d struct {
			Summary topicOut `json:"summary"`
		}
		if status := r.get("/api/v1/clusters/demo/topics/"+name, &d); status != 200 {
			t.Fatalf("%s: %d", name, status)
		}
		return d.Summary
	}
	if o := get("clickstream"); o.LastRead == nil || o.LastReadOpen || o.LastReadGone {
		t.Errorf("clickstream: %+v", o)
	}
	if o := get("orders"); !o.LastReadOpen {
		t.Errorf("orders, read before the data: %+v", o)
	}
	if o := get("audit-log"); o.LastRead != nil || o.LastReadOpen {
		t.Errorf("audit-log, read by no group: %+v", o)
	}
}
