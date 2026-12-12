package diag

import (
	"cmp"
	"slices"

	"koncierge/internal/source"
)

// BrokerGroup is a consumer group seen from a broker: what it reads of the partitions that the broker leads, and whether the broker
// coordinates it.
type BrokerGroup struct {
	Group      string `json:"group"`
	Partitions int    `json:"partitions"` // partitions led by this broker where the group has a position
	// Leaders counts, among them, the ones that the topology still gives this broker as an online leader (the readings of the offsets
	// and of the topology may differ by a step).
	Leaders     int   `json:"leaders"`
	Lag         int64 `json:"lag"`         // sum of the lags on these partitions
	LagKnown    bool  `json:"lag_known"`   // false as soon as one of these partitions has no known lag
	Coordinator bool  `json:"coordinator"` // this broker coordinates the group
}

// BrokerGroups says, for every broker in one pass, the groups that touch it: those that read a partition it leads, and those it
// coordinates. lag is the lag of a group on a partition as the home gives it (the same figures everywhere); a negative lag counts as 0.
// Sorted by lag, descending, then the coordinated ones, then by name. Without a reading of the offsets (a past date) the partitions are the ones assigned to the
// members, with an unknown lag.
func BrokerGroups(t *source.Topology, o *source.OffsetsSample, lag func(group, topic string, p int32) (int64, bool)) map[int32][]BrokerGroup {
	type pair struct {
		broker int32
		group  string
	}
	acc := map[pair]*BrokerGroup{}
	at := func(b int32, g string) *BrokerGroup {
		k := pair{b, g}
		if acc[k] == nil {
			acc[k] = &BrokerGroup{Group: g, LagKnown: o != nil}
		}
		return acc[k]
	}
	if t == nil {
		return nil
	}
	for i := range t.Groups {
		if g := &t.Groups[i]; g.Coordinator >= 0 && t.Broker(g.Coordinator) != nil {
			at(g.Coordinator, g.Name).Coordinator = true
		}
	}
	// The partitions of the topics, indexed once.
	type led struct{ leader, offline int32 }
	topics := map[string]map[int32]led{}
	if o != nil || len(t.Groups) > 0 {
		for i := range t.Topics {
			tp := &t.Topics[i]
			m := make(map[int32]led, len(tp.Partitions))
			for j := range tp.Partitions {
				p := &tp.Partitions[j]
				l := led{leader: p.Leader, offline: -1}
				if slices.Contains(p.Offline, p.Leader) {
					l.offline = p.Leader
				}
				m[p.ID] = l
			}
			topics[tp.Name] = m
		}
	}
	if o == nil {
		// A past date has no positions: the partitions of a group are the ones assigned to its members (the lag stays unknown).
		for i := range t.Groups {
			g := &t.Groups[i]
			for _, m := range g.Members {
				for topic, parts := range m.Assigned {
					for _, p := range parts {
						l, ok := topics[topic][p]
						if !ok || l.leader < 0 {
							continue
						}
						e := at(l.leader, g.Name)
						e.Partitions++
						if l.offline != l.leader {
							e.Leaders++
						}
					}
				}
			}
		}
	} else {
		for group, byTopic := range o.Commits {
			for topic, parts := range byTopic {
				for p := range parts {
					l, ok := topics[topic][p]
					if !ok || l.leader < 0 {
						continue
					}
					e := at(l.leader, group)
					e.Partitions++
					if l.offline != l.leader {
						e.Leaders++
					}
					v, known := lag(group, topic, p)
					if !known {
						e.LagKnown = false
						continue
					}
					e.Lag += max(v, 0)
				}
			}
		}
	}
	out := map[int32][]BrokerGroup{}
	for k, e := range acc {
		out[k.broker] = append(out[k.broker], *e)
	}
	for _, gs := range out {
		slices.SortFunc(gs, func(a, b BrokerGroup) int {
			c := cmp.Compare(b.Lag, a.Lag)
			if c == 0 && a.Coordinator != b.Coordinator {
				if a.Coordinator {
					return -1
				}
				return 1
			}
			return cmp.Or(c, cmp.Compare(a.Group, b.Group))
		})
	}
	return out
}
