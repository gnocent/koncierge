package diag

import "koncierge/internal/source"

// BrokerLed is what the partitions that a broker leads carry: the lag of the groups on them and the messages that retention removed
// from them between two readings of the offsets.
type BrokerLed struct {
	// Lag is the sum of the lags of the groups on the partitions led by the broker; LagKnown is false when one is unknown.
	Lag      int64 `json:"lag"`
	LagKnown bool  `json:"lag_known"`
	// DeletedRate is the messages removed per second from the start of the partitions led (retention, deletion of records); nil
	// without two readings of the starts. A start that goes back is ignored.
	DeletedRate *float64 `json:"deleted_rate,omitempty"`
}

// LedLag sums the lags of BrokerGroups for one broker.
func LedLag(groups []BrokerGroup) (lag int64, known bool) {
	known = true
	for _, g := range groups {
		lag += g.Lag
		known = known && g.LagKnown
	}
	return lag, known
}

// DeletedRate gives the messages per second that left the start of the partitions that broker leads between two readings of the
// offsets (nil when either is missing, when they are not apart, or when no partition is led with a start in both).
func DeletedRate(t *source.Topology, broker int32, prev, cur *source.OffsetsSample) *float64 {
	if prev == nil || cur == nil || cur.At <= prev.At {
		return nil
	}
	var sum int64
	seen := false
	for i := range t.Topics {
		tp := &t.Topics[i]
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			if p.Leader != broker {
				continue
			}
			a, okA := prev.Start[tp.Name][p.ID]
			b, okB := cur.Start[tp.Name][p.ID]
			if !okA || !okB {
				continue
			}
			seen = true
			if b > a {
				sum += b - a
			}
		}
	}
	if !seen {
		return nil
	}
	r := float64(sum) / (float64(cur.At-prev.At) / 1000)
	return &r
}
