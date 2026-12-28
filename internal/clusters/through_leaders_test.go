package clusters

import (
	"math"
	"testing"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

func TestThroughLeaders(t *testing.T) {
	r := newRig(t)
	r.run(2)
	from := r.clk.Now().UnixMilli()
	topic := r.liveView().Topology.Topics[0]
	p, q := topic.Partitions[0], topic.Partitions[1]
	key, stopped := source.PartitionKey(topic.Name, p.ID), source.PartitionKey(topic.Name, q.ID)
	other := p.Leader%3 + 1
	change := func(typ, subject string, details map[string]any) {
		r.run(40)
		r.journal(store.NewEvent{Type: typ, Severity: "info", Subject: subject, Details: details})
	}
	change(store.EvLeaderChanged, key, map[string]any{"from": p.Leader, "to": other})
	change(store.EvLeaderChanged, key, map[string]any{"from": other, "to": p.Leader})
	change(store.EvPartitionOffline, stopped, map[string]any{"from": q.Leader})
	change(store.EvPartitionOnline, stopped, map[string]any{"to": q.Leader})
	r.run(40)

	v := r.liveView()
	past, err := r.c.ledOver(r.ctx, v, from, v.At, 8)
	if err != nil || !past.known {
		t.Fatal(past.known, err)
	}
	// held is the time (ms) during which a broker of the scope led the partition, over the window.
	held := func(past ledPast, key string, now int32, ids ...int32) (ms int64) {
		in := map[int32]bool{}
		for _, id := range ids {
			in[id] = true
		}
		out := make([]float64, 8)
		past.add(out, key, now, 1, in, from, v.At)
		sum := 0.0
		for i, x := range out {
			if x < 0 || x > 1.000001 {
				t.Errorf("column %d: %v", i, x)
			}
			sum += x
		}
		return int64(math.Round(sum * float64(v.At-from) / 8))
	}
	near := func(got, want int64) bool { return got > want-100 && got < want+100 }
	// Gone 10 minutes, then back: one scope per broker, and one of both.
	away, window := held(past, key, p.Leader, other), v.At-from
	if !near(away, 600_000) || !near(held(past, key, p.Leader, p.Leader), window-away) || !near(held(past, key, p.Leader, p.Leader, other), window) {
		t.Errorf("away %d, home %d of %d", away, held(past, key, p.Leader, p.Leader), window)
	}
	// Offline: nobody leads for 10 minutes.
	var all []int32
	for _, b := range v.Topology.Brokers {
		all = append(all, b.ID)
	}
	if got := held(past, stopped, q.Leader, all...); !near(got, window-600_000) {
		t.Errorf("offline: led %d of %d", got, window)
	}

	// One reading per topology and window, whatever the scope asked.
	r.journal(store.NewEvent{Type: store.EvLeaderChanged, Severity: "info", Subject: key, Details: map[string]any{"from": p.Leader, "to": other}})
	if again, err := r.c.ledOver(r.ctx, v, from+1, v.At+1, 8); err != nil || len(again.moved[key]) != 2 {
		t.Errorf("read again: %v %v", again.moved[key], err)
	}

	// More changes than are read: the leaders of the view stand for the whole window.
	defer func(n int) { eventsPage = n }(eventsPage)
	eventsPage = 1
	for range 25 {
		r.journal(store.NewEvent{Type: store.EvLeaderChanged, Severity: "info", Subject: key, Details: map[string]any{"from": other, "to": p.Leader}})
	}
	r.run(2)
	v = r.liveView()
	past, err = r.c.ledOver(r.ctx, v, from, v.At, 8)
	if err != nil || past.known || len(past.moved) != 0 {
		t.Fatalf("too many: known %v, %d moved, %v", past.known, len(past.moved), err)
	}
	if got := held(past, key, p.Leader, p.Leader); !near(got, v.At-from) {
		t.Errorf("leaders of the view: %d of %d", got, v.At-from)
	}
}
