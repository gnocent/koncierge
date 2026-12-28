package operations

import (
	"slices"

	"koncierge/internal/diag"
)

// Missing is the replicas of a unit still to catch up, out of the partitions that have one on it.
type Missing struct {
	Left int `json:"left"`
	Of   int `json:"of"`
}

// Impact is what the stop of a unit troubles.
type Impact struct {
	Missing Missing `json:"missing"`
	Leaders int     `json:"leaders"`
}

// ImpactOf gives the impact of each unit, by id (pure); nil with no capture. A partition counts once per unit, whatever the
// number of its replicas there. The leaders are those before the operation, today's for the units still to come.
func ImpactOf(in diag.Input, defs []UnitDef, before Snapshot, coming []string) map[string]Impact {
	if in.Topology == nil {
		return nil
	}
	cur := TakeSnapshot(in, nil)
	of := map[int32][]int{} // broker -> the indexes of its units
	out := map[string]Impact{}
	imp := make([]Impact, len(defs))
	for i, d := range defs {
		leaders := before.Leaders
		if leaders == nil || slices.Contains(coming, d.ID) {
			leaders = cur.Leaders
		}
		imp[i].Leaders = sum(leaders, d.Brokers)
		for _, b := range d.Brokers {
			of[b] = append(of[b], i)
		}
	}
	has, late := make([]int, len(defs)), make([]int, len(defs)) // the last partition counted, from 1
	n := 0
	for i := range in.Topology.Topics {
		for _, p := range in.Topology.Topics[i].Partitions {
			n++
			for _, r := range p.Replicas {
				missing := !slices.Contains(p.ISR, r) && !slices.Contains(p.Adding, r)
				for _, u := range of[r] {
					if has[u] != n {
						has[u] = n
						imp[u].Missing.Of++
					}
					if missing && late[u] != n {
						late[u] = n
						imp[u].Missing.Left++
					}
				}
			}
		}
	}
	for i, d := range defs {
		out[d.ID] = imp[i]
	}
	return out
}

// Ahead is the course to come of the partitions under replicated, as [at, partitions] (pure): each stop to come adds the
// partitions of its units to those from before the operation, from its going down to its coming back, then they come down
// until the replicas are in the ISR. A unit already stopped or catching up starts from what is measured now.
func Ahead(units []UnitForecast, impact map[string]Impact, before, measured int, now int64) [][2]int64 {
	if impact == nil {
		return nil
	}
	var out [][2]int64
	put := func(at int64, n int) {
		if p := [2]int64{at, int64(n)}; len(out) == 0 || out[len(out)-1] != p {
			out = append(out, p)
		}
	}
	var back, synced int64 // of the units in progress
	for _, u := range units {
		if u.Down == 0 && u.Synced > 0 {
			back, synced = max(back, u.Back), max(synced, u.Synced)
		}
	}
	if synced > 0 {
		put(now, measured)
		if back > 0 {
			put(back, measured)
		}
		put(synced, before)
	}
	for i := 0; i < len(units); {
		u, n := units[i], before
		if u.Down == 0 {
			i++
			continue
		}
		for ; i < len(units) && units[i].Down == u.Down; i++ { // the units of a batch stop together
			n += impact[units[i].Unit].Missing.Of
		}
		put(u.Down, before)
		put(u.Down, n)
		put(u.Back, n)
		put(u.Synced, before)
	}
	return out
}
