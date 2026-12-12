package clusters

import (
	"fmt"
	"sort"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// groupBroker is what a group asks of one broker: the partitions it reads that the broker leads, and their lag.
type groupBroker struct {
	ID         int32  `json:"id"`
	Rack       string `json:"rack,omitempty"`
	Partitions int    `json:"partitions"`
	Lag        *int64 `json:"lag,omitempty"`
}

// groupBrokersOf groups the positions of a group by the broker that leads their partition, most partitions first. The positions
// already carry their leader (withLeaders): they have the same age as the rest of the page. A partition with no leader
// online is left out.
func groupBrokersOf(t *source.Topology, positions []positionOut) []groupBroker {
	by := map[int32]*groupBroker{}
	for _, po := range positions {
		if po.Leader == nil {
			continue
		}
		b := by[*po.Leader]
		if b == nil {
			b = &groupBroker{ID: *po.Leader}
			for _, tb := range t.Brokers {
				if tb.ID == b.ID {
					b.Rack = tb.Rack
				}
			}
			by[b.ID] = b
		}
		b.Partitions++
		if po.Lag != nil {
			sum := *po.Lag
			if b.Lag != nil {
				sum += *b.Lag
			}
			b.Lag = &sum
		}
	}
	out := make([]groupBroker, 0, len(by))
	for _, b := range by {
		out = append(out, *b)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Partitions > out[j].Partitions || out[i].Partitions == out[j].Partitions && out[i].ID < out[j].ID
	})
	return out
}

// staticGoneOf finds the members with a static instance that are probably gone from a group (live, classic protocol, Stable).
// Without the stream, or without the cadence of the group, nothing is said; the second result is the reason a session delay
// that is not known leaves (diag.StaticSessionUnknown).
func (c *Cluster) staticGoneOf(g *source.Group, positions []positionOut, reprocess func() int64) ([]diag.StaticGone, string) {
	if g.State != "Stable" || (g.Type != "" && g.Type != "classic") {
		return nil, ""
	}
	static := false
	for _, m := range g.Members {
		static = static || m.InstanceID != ""
	}
	s := c.coll.OffsetStream()
	if !static || s == nil {
		return nil, ""
	}
	commits, ok := s.Commits(g.Name)
	if !ok {
		return nil, ""
	}
	at := map[string]int64{}
	for _, pc := range commits {
		at[fmt.Sprintf("%s/%d", pc.Topic, pc.Partition)] = pc.At.UnixMilli()
	}
	lagging := map[string]bool{}
	for _, po := range positions {
		if po.Lag != nil && *po.Lag > 0 {
			lagging[fmt.Sprintf("%s/%d", po.Topic, po.Partition)] = true
		}
	}
	timeouts := c.coll.Timeouts(g.Name)
	var members []diag.StaticMember
	for _, m := range g.Members {
		sm := diag.StaticMember{ID: m.ID, Instance: m.InstanceID, SessionMs: int64(timeouts[m.ID].Session), LastCommit: map[string]int64{}}
		for topic, ps := range m.Assigned {
			for _, p := range ps {
				k := fmt.Sprintf("%s/%d", topic, p)
				sm.Partitions = append(sm.Partitions, k)
				if lagging[k] {
					sm.Lagging++
				}
				if t, ok := at[k]; ok {
					sm.LastCommit[k] = t
				}
			}
		}
		sort.Strings(sm.Partitions)
		members = append(members, sm)
	}
	return diag.StaticGoneOf(members, reprocess(), c.clk.Now().UnixMilli())
}

// groupSuite is what the page of a group adds in the v32: the brokers it reads from, the static members probably gone and
// why none is judged, and the note on its assignor.
type groupSuite struct {
	Brokers      []groupBroker     `json:"brokers,omitempty"`
	StaticGone   []diag.StaticGone `json:"static_gone,omitempty"`
	StaticReason string            `json:"static_reason,omitempty"`
	Eager        *GroupEager       `json:"eager,omitempty"`
	Clients      *clientsOut       `json:"clients,omitempty"`
}

// clientsOut is what the follow of the client names says of a group: the names told new in the last 24 h and the names told gone
// (20 each at most, the totals whole), when it began to be followed, when it is ready to tell, when "gone" is told again after a
// start. A group not read at the last reading says only when it began to be followed.
type clientsOut struct {
	New        []string `json:"new,omitempty"`
	NewTotal   int      `json:"new_total,omitempty"`
	Gone       []string `json:"gone,omitempty"`
	GoneTotal  int      `json:"gone_total,omitempty"`
	Churning   bool     `json:"churning,omitempty"`
	Unread     bool     `json:"unread,omitempty"` // not read at the last reading: no new, no gone, which is not "nothing"
	SinceMs    int64    `json:"since_ms"`
	ReadyMs    int64    `json:"ready_ms,omitempty"`
	GoneFromMs int64    `json:"gone_from_ms,omitempty"`
	New24h     int      `json:"new_24h,omitempty"`     // the names first seen in 24 h, the count that says "changing"; only when churning
	ReadMs     int64    `json:"read_ms,omitempty"`     // the last reading of the group; only when unread
	StartedMs  int64    `json:"started_ms,omitempty"`  // the start of Koncierge; only while gone_from_ms is
	GoneMinMs  int64    `json:"gone_min_ms,omitempty"` // the shortest and the longest span between first and last sight of the names gone shown
	GoneMaxMs  int64    `json:"gone_max_ms,omitempty"`
}

// clientsOf is the follow of the clients of a group, nil when nothing follows it yet.
func (c *Cluster) clientsOf(group string) *clientsOut {
	v, ok := c.coll.ClientsOf(group)
	if !ok {
		return nil
	}
	return &clientsOut{New: v.New, NewTotal: v.NewTotal, Gone: v.Gone, GoneTotal: v.GoneTotal, Churning: v.Churning, Unread: !v.Read,
		SinceMs: v.SinceMs, ReadyMs: v.ReadyMs, GoneFromMs: v.GoneFromMs,
		New24h: v.New24h, ReadMs: v.ReadMs, StartedMs: v.StartedMs, GoneMinMs: v.GoneMinMs, GoneMaxMs: v.GoneMaxMs}
}
