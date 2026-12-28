package clusters

import (
	"context"
	"strconv"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// setLedBefore says, for each lost broker of the map, the partitions it led at the last reading where it was there:
// that of just before its latest departure.
func (c *Cluster) setLedBefore(ctx context.Context, v *view, m *diag.Map) error {
	var lost []*diag.MapBroker
	for i := range m.Racks {
		for j := range m.Racks[i].Machines {
			bs := m.Racks[i].Machines[j].Brokers
			for k := range bs {
				if bs[k].Lost {
					lost = append(lost, &bs[k])
				}
			}
		}
	}
	if len(lost) == 0 {
		return nil
	}
	events, _, err := c.hist.Events(ctx, v.At-lostWindow, v.At, []string{store.EvBrokerLeft}, 5000, nil)
	if err != nil {
		return err
	}
	left := map[string]int64{}
	for _, e := range events {
		if _, seen := left[e.Subject]; !seen && e.TsHi <= v.At { // newest first
			left[e.Subject] = e.TsHi
		}
	}
	for _, b := range lost {
		at := left[strconv.Itoa(int(b.ID))]
		if at == 0 {
			continue
		}
		led, err := c.ledAt(ctx, v, at-1)
		if err != nil {
			return err
		}
		if n, ok := led[b.ID]; ok {
			b.LedBefore = &n
		}
	}
	return nil
}

// ledAt counts the partitions that each broker listed at the date led; nil without a reading. Brokers that left
// together share one reading.
func (c *Cluster) ledAt(ctx context.Context, v *view, at int64) (map[int32]int, error) {
	key := strconv.FormatInt(at, 10)
	if v.Live {
		if got, ok := c.ledMemo.get(key, v.Topology, 0); ok {
			return got.(map[int32]int), nil
		}
	}
	topo, _, err := c.hist.StateAt(ctx, at)
	if err != nil || topo == nil {
		return nil, err
	}
	led := map[int32]int{}
	for _, b := range topo.Brokers {
		led[b.ID] = 0
	}
	for _, t := range topo.Topics {
		for _, p := range t.Partitions {
			if _, ok := led[p.Leader]; ok {
				led[p.Leader]++
			}
		}
	}
	if v.Live {
		c.ledMemo.put(key, v.Topology, 0, led)
	}
	return led, nil
}
