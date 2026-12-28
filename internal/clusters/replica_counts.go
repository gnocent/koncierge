package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"koncierge/internal/series"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The series of the size of a partition adds up its replicas: the size of one of them is that total over the number there was when
// the point was taken, not over the number of today.

type countChange struct {
	at       int64 // ms
	from, to int
}

// replicaCounts gives the number of replicas of each partition of keys at the date of a point (Unix seconds), from the changes of
// its list written between from and now (ms). now and t are the date and the topology of the view. Not known for a partition that
// neither t nor a change tells of, nor for those of a group with more changes than are read.
func (c *Cluster) replicaCounts(ctx context.Context, t *source.Topology, keys []string, from, now int64) (func(key string, ts int64) (int, bool), error) {
	current := make(map[string]int, len(keys))
	for i := range t.Topics {
		tp := &t.Topics[i]
		for _, p := range tp.Partitions {
			current[source.PartitionKey(tp.Name, p.ID)] = len(p.Replicas)
		}
	}
	changes, unread := map[string][]countChange{}, map[string]bool{}
	if c.hist != nil {
		for chunk := range slices.Chunk(keys, 200) {
			events, err := c.eventsOf(ctx, from, now+1, store.EventFilter{Types: []string{store.EvReplicasChanged}, Subjects: chunk})
			if errors.Is(err, errTooManyEvents) {
				for _, k := range chunk {
					unread[k] = true
				}
				continue
			}
			if err != nil {
				return nil, err
			}
			for _, e := range events { // newest first
				var d struct{ From, To []int32 }
				if json.Unmarshal(e.Details, &d) == nil && len(d.From) > 0 {
					changes[e.Subject] = append(changes[e.Subject], countChange{e.TsHi, len(d.From), len(d.To)})
				}
			}
		}
	}
	return func(key string, ts int64) (int, bool) {
		if unread[key] {
			return 0, false
		}
		all := changes[key]
		// The first change after the point says how many there were before it.
		for i := len(all) - 1; i >= 0; i-- {
			if all[i].at > ts*1000 {
				return all[i].from, true
			}
		}
		n := current[key]
		if n == 0 && len(all) > 0 {
			n = all[0].to
		}
		return n, n > 0
	}, nil
}

// perReplica turns the points of the size of a partition into the size of one of its replicas; a point of an unknown count is left out.
func perReplica(pts []series.Point, key string, count func(string, int64) (int, bool)) []series.Point {
	out := pts[:0]
	for _, p := range pts {
		if n, ok := count(key, p.T); ok {
			out = append(out, series.Point{T: p.T, V: p.V / int64(n)})
		}
	}
	return out
}
