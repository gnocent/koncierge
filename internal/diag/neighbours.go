package diag

import "slices"

// NeighbourBroker is a broker and one measure in time, a value a column, nil where it was not measured. Counted says it
// weighs on the medians: present, read now, one replica at least.
type NeighbourBroker struct {
	ID        int32
	Rack      string
	Counted   bool
	Estimated bool
	Values    []*float64
	// Away says in which columns the broker was out of the cluster: no value is expected of it there.
	Away []bool
}

// NeighbourBand is where the brokers of the scope stand in a column: the ends are those of the other brokers, or a broker that stands
// out would push the end of the band it is read against; the median is that of the lot, the broker included.
type NeighbourBand struct {
	Min    float64 `json:"min"`
	Median float64 `json:"median"`
	Max    float64 `json:"max"`
}

// NeighbourColumn is one moment; nil is not measured, or not enough neighbours to compare (LotMin).
type NeighbourColumn struct {
	Own           *float64       `json:"own"`
	Rack          *NeighbourBand `json:"rack"`
	ClusterMedian *float64       `json:"cluster_median"`
	// ClusterSum is that of every broker measured, counted or not.
	ClusterSum *float64 `json:"cluster_sum"`
	// ClusterMissing counts the brokers that were there and have no value: the sum is then not that of the cluster.
	ClusterMissing int `json:"cluster_missing,omitempty"`
}

// Neighbours is a broker against the others, column by column.
type Neighbours struct {
	Columns []NeighbourColumn `json:"columns"`
	// Scope is what Rack of the columns holds: the rack of the broker, or the cluster when the rack has not LotMin
	// brokers that count.
	Scope     string `json:"scope"`
	Estimated bool   `json:"estimated"`
	// UnevenSince is the date (ms) from which the broker stands out of the cluster up to the last column, 0 when it does
	// not; UnevenBefore that it did at the first column compared. Columns that cannot be compared are passed over.
	UnevenSince  int64 `json:"uneven_since,omitempty"`
	UnevenBefore bool  `json:"uneven_before,omitempty"`
}

// NeighboursOf sets the broker id against the others at each of the times (ms), by the rule of the lot.
func NeighboursOf(id int32, brokers []NeighbourBroker, times []int64, floor float64) Neighbours {
	var own NeighbourBroker
	for _, b := range brokers {
		if b.ID == id {
			own = b
		}
	}
	inRack := 0
	for _, b := range brokers {
		if b.Counted && b.Rack == own.Rack && own.Rack != "" {
			inRack++
		}
	}
	res := Neighbours{Scope: ScopeCluster, Columns: make([]NeighbourColumn, len(times))}
	if inRack >= LotMin {
		res.Scope = ScopeRack
	}
	since, first := -1, -1
	for i := range times {
		c := &res.Columns[i]
		var scope, others, all []float64
		var sum float64
		measured, missing := false, 0
		for _, b := range brokers {
			if i >= len(b.Values) || b.Values[i] == nil {
				if i >= len(b.Away) || !b.Away[i] {
					missing++
				}
				continue
			}
			v := *b.Values[i]
			sum, measured = sum+v, true
			res.Estimated = res.Estimated || b.Estimated
			if b.ID == id {
				c.Own = &v
			}
			if !b.Counted {
				continue
			}
			all = append(all, v)
			if res.Scope == ScopeCluster || b.Rack == own.Rack {
				scope = append(scope, v)
				if b.ID != id {
					others = append(others, v)
				}
			}
		}
		if measured {
			c.ClusterSum, c.ClusterMissing = &sum, missing
		}
		if len(scope) >= LotMin {
			c.Rack = &NeighbourBand{Min: slices.Min(others), Median: Median(scope), Max: slices.Max(others)}
		}
		if len(all) >= LotMin {
			m := Median(all)
			c.ClusterMedian = &m
		}
		// A column that cannot be compared says nothing: it neither starts nor ends the gap.
		if !own.Counted || c.Own == nil || c.ClusterMedian == nil {
			continue
		}
		if first < 0 {
			first = i
		}
		switch {
		case !Uneven(*c.Own, *c.ClusterMedian, floor):
			since = -1
		case since < 0:
			since = i
		}
	}
	if since >= 0 {
		res.UnevenSince, res.UnevenBefore = times[since], since == first
	}
	return res
}
