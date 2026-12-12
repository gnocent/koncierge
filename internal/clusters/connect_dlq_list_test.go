package clusters

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"koncierge/internal/connect"
)

// A queue without a series, with a series that stopped, and with a fresh one: only the last says that its counts were read.
func TestConnectDLQStaleSeries(t *testing.T) {
	r := connectSimRig(t)
	now := r.clk.Now().Truncate(5 * time.Minute).Add(2 * time.Minute)
	from := now.Add(-3 * time.Hour).Truncate(5 * time.Minute)
	flat := func(n int) []int64 {
		s := make([]int64, n)
		for i := range s {
			s[i] = 7
		}
		return s
	}
	n := int(now.Sub(from)/(5*time.Minute)) + 1
	dlqSeed(r, "dlq.fresh", from, flat(n))
	dlqSeed(r, "dlq.old", from, flat(n-12)) // stops one hour before now
	got, err := r.c.dlqCounts(r.ctx, []string{"dlq.none", "dlq.old", "dlq.fresh"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if s := got["dlq.none"]; !s.Stale || s.LastPoint != 0 {
		t.Errorf("no series: %+v", s)
	}
	if s := got["dlq.old"]; !s.Stale || s.LastPoint == 0 || s.LastPoint >= now.Add(-45*time.Minute).UnixMilli() {
		t.Errorf("a series that stopped: %+v", s)
	}
	if s := got["dlq.fresh"]; s.Stale || s.LastPoint == 0 || s.LastPoint > now.UnixMilli() {
		t.Errorf("a fresh series: %+v", s)
	}
}

// The shares of a queue are computed once for the list, and the item of a sink with a queue carries it; a source and a sink without one carry none.
func TestConnectDLQSharesOnce(t *testing.T) {
	r := connectSimRig(t)
	cc := r.c.connects[0]
	cfg := map[string]string{dlqTopicKey: "dlq.shop"}
	cc.mu.Lock()
	cc.last.list = []connect.Connector{
		{Name: "a", Type: connect.Sink, Config: cfg},
		{Name: "b", Type: connect.Sink, Config: cfg},
		{Name: "src", Type: connect.Source, Config: cfg},
	}
	cc.last.dlq = map[string]dlqStat{"dlq.shop": {Exists: true, In24h: 9, Hourly: make([]int64, 24), LastPoint: 1000, Stale: true}}
	cc.mu.Unlock()
	shares := r.c.dlqShares()
	if !slices.Equal(shares["dlq.shop"], []string{"main/a", "main/b"}) || len(shares) != 1 {
		t.Fatalf("shares: %v", shares)
	}
	a := r.c.dlqOutFrom(shares, "main", cc.snapshot().list[0])
	if a == nil || !a.Stale || a.LastPoint != 1000 || !slices.Equal(a.SharedWith, []string{"main/b"}) {
		t.Errorf("item: %+v", a)
	}
	if s := r.c.dlqOutFrom(shares, "main", cc.snapshot().list[2]); s != nil {
		t.Errorf("a source: %+v", s)
	}
}

// The list says what the background reading counted and reads no series itself: the series of the queue is changed after that
// reading, and the list still gives the counts of the reading.
func TestConnectListReadsNoSeries(t *testing.T) {
	r := connectSimRig(t)
	cc := r.c.connects[0]
	cc.mu.Lock()
	cc.last.list = []connect.Connector{{Name: "a", Type: connect.Sink, State: "RUNNING", Config: map[string]string{dlqTopicKey: "dlq.shop"}}}
	cc.last.dlq = map[string]dlqStat{"dlq.shop": {Exists: true, In24h: 9, Hourly: make([]int64, 24), LastPoint: 1000}}
	cc.mu.Unlock()
	now := r.clk.Now().Truncate(5 * time.Minute)
	from := now.Add(-3 * time.Hour)
	slots := make([]int64, int(now.Sub(from)/(5*time.Minute))+1)
	for i := range slots {
		slots[i] = int64(100 * i) // a rise the reading did not count
	}
	dlqSeed(r, "dlq.shop", from, slots)
	for _, it := range r.connectList("").Items {
		if it.Name == "a" {
			if it.DLQ == nil || it.DLQ.In24h != 9 {
				t.Fatalf("the list counted again: %+v", it.DLQ)
			}
			return
		}
	}
	t.Fatal("no item a")
}

// 1 000 sinks name the same queue: the list gives each connector of its page the 20 first names that share it and their total, the
// detail of a connector keeps them all.
func TestConnectListBoundsTheSinksThatShareAQueue(t *testing.T) {
	r := connectSimRig(t)
	cc := r.c.connects[0]
	cfg := map[string]string{dlqTopicKey: "dlq.shop"}
	var list []connect.Connector
	for i := range 1000 {
		list = append(list, connect.Connector{Name: fmt.Sprintf("s%04d", i), Type: connect.Sink, Config: cfg})
	}
	cc.mu.Lock()
	cc.last.list = list
	cc.mu.Unlock()
	out := r.connectList("?limit=3")
	if len(out.Items) != 3 {
		t.Fatalf("%d items", len(out.Items))
	}
	for _, it := range out.Items {
		if it.DLQ == nil || len(it.DLQ.SharedWith) != 20 || it.DLQ.SharedTotal != 999 {
			t.Errorf("%s: %+v", it.Name, it.DLQ)
		}
	}
	if full := r.c.dlqOutOf("main", list[0]); len(full.SharedWith) != 999 || full.SharedTotal != 999 {
		t.Errorf("detail: %d names, total %d", len(full.SharedWith), full.SharedTotal)
	}
}
