package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	"koncierge/internal/store"
)

// ledUntil says who led a partition up to a change (ms); -1 is none.
type ledUntil struct {
	until  int64
	leader int32
}

// ledPast is who led what before the leaders of a view, for every partition of the cluster that changed: one reading for
// all the brokers, machines and racks. known is false when there are more changes than are read: the leaders of the view
// then stand for the whole window.
type ledPast struct {
	known bool
	moved map[string][]ledUntil // by partition key, oldest first
}

var ledTypes = []string{store.EvLeaderChanged, store.EvPartitionOffline, store.EvPartitionOnline}

// ledOver reads the changes of leader from the window [from, to] (ms, cut into cols columns) up to the view. It is kept
// per reading of the topology and per window, whose start is taken back to a column so that a sliding window reads once.
func (c *Cluster) ledOver(ctx context.Context, v *view, from, to int64, cols int) (ledPast, error) {
	if width := (to - from) / int64(cols); width > 0 {
		from -= from % width
	}
	// A past date has its own answers: its topology is read again at each request.
	memo, topo, key := &c.ledOverMemo, v.Topology, strconv.FormatInt(from, 10)
	if !v.Live {
		memo, topo, key = &c.ledOverPastMemo, nil, key+"|"+strconv.FormatInt(v.At, 10)
	}
	if kept, ok := memo.get(key, topo, 0); ok {
		return kept.(ledPast), nil
	}
	events, err := c.eventsOf(ctx, from, v.At+1, store.EventFilter{Types: ledTypes})
	out := ledPast{known: err == nil, moved: map[string][]ledUntil{}}
	if err != nil && !errors.Is(err, errTooManyEvents) {
		return ledPast{}, err
	}
	for _, e := range slices.Backward(events) { // oldest first
		var d struct{ From *int32 }
		if json.Unmarshal(e.Details, &d) != nil {
			continue
		}
		before := int32(-1) // a partition that comes online had no leader
		if e.Type != store.EvPartitionOnline {
			if d.From == nil {
				continue
			}
			before = *d.From
		}
		out.moved[e.Subject] = append(out.moved[e.Subject], ledUntil{e.TsHi, before})
	}
	memo.put(key, topo, 0, out)
	return out, nil
}

// add puts in each column of [from, to] (ms) the weight of a partition times the part of the column during which a broker
// of in led it; now is its leader at the view.
func (p ledPast) add(out []float64, key string, now int32, weight float64, in map[int32]bool, from, to int64) {
	moved := p.moved[key]
	cols := int64(len(out))
	for i := range out {
		a, b := from+(to-from)*int64(i)/cols, from+(to-from)*int64(i+1)/cols
		if len(moved) == 0 || b <= a {
			if in[now] {
				out[i] += weight
			}
			continue
		}
		var held int64
		start := a
		for _, m := range moved {
			if m.until <= start {
				continue
			}
			end := min(m.until, b)
			if in[m.leader] {
				held += end - start
			}
			if start = end; start >= b {
				break
			}
		}
		if start < b && in[now] {
			held += b - start
		}
		out[i] += weight * float64(held) / float64(b-a)
	}
}
