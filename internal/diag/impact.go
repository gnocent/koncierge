package diag

import (
	"cmp"
	"slices"

	"koncierge/internal/source"
)

// The two ways to read what depends on a broker.
const (
	ImpactPotential = "potential" // what its loss would do now
	ImpactReal      = "real"      // what its absence did, from the cluster as it was before it left
)

// maxImpactTopics bounds the topics named by an impact.
const maxImpactTopics = 10

// CoordinatedGroup is a group that a broker coordinated, and who coordinates it.
type CoordinatedGroup struct {
	Group string `json:"group"`
	// Now is the coordinator now, -1 when the group is no longer known; Moved says it is no longer the broker (real mode), or would
	// not be (potential mode, where Now stays the broker itself).
	Now   int32 `json:"now"`
	Moved bool  `json:"moved"`
}

// Returned is what is left of a broker that came back after a departure.
type Returned struct {
	LeftAt   int64 `json:"left_at"`
	JoinedAt int64 `json:"joined_at"`
	// OutOfISR counts its replicas that are not back in the ISR; LeadersLost the partitions it led before and does not lead now (their
	// leader is another, the preferred one being it for Preferred of them: the election of the preferred leaders gives them back).
	OutOfISR    int `json:"out_of_isr"`
	LeadersLost int `json:"leaders_lost"`
	Preferred   int `json:"preferred"`
}

// Impact is what depends on a broker: the partitions it holds that are, or would be, without leader or under their minimum, the leaders
// that were, or would be, elected again, the groups it coordinated or reads through it.
type Impact struct {
	Mode string `json:"mode"`
	// BeforeMissing says that the cluster as it was before the departure is not kept: only the present state is told.
	BeforeMissing   bool           `json:"before_missing,omitempty"`
	Offline         int            `json:"offline"`
	UnderMinISR     int            `json:"under_min_isr"`
	UnderReplicated int            `json:"under_replicated"`
	LeadersMoved    int            `json:"leaders_moved"`
	Topics          []ExposedTopic `json:"topics,omitempty"`
	TopicsTotal     int            `json:"topics_total"`
	// MinUnknown are the topics of the broker whose minimum is not read: UnderMinISR is then only a floor.
	MinUnknown int `json:"min_unknown,omitempty"`
	// Groups are the groups that read partitions the broker leads (potential, live only); Coordinated the groups it coordinates.
	Groups      []BrokerGroup      `json:"groups,omitempty"`
	Coordinated []CoordinatedGroup `json:"coordinated,omitempty"`
	Returned    *Returned          `json:"returned,omitempty"`
}

// PotentialImpact is the loss of the broker now (Expose) with the groups that depend on it.
func PotentialImpact(in Input, id int32, groups []BrokerGroup) (Impact, bool) {
	e, topics, ok := expose(in, "broker", itoa(id))
	if !ok {
		return Impact{}, false
	}
	// The whole counts what is closed anywhere in the cluster: here only the topics of the broker are summed.
	out := Impact{Mode: ImpactPotential, UnderReplicated: e.UnderReplicated, LeadersMoved: e.LeadersMoved, MinUnknown: e.MinUnknown,
		Topics: topics[:min(len(topics), maxImpactTopics)], TopicsTotal: e.TopicsHit}
	for _, t := range topics {
		out.Offline += t.Offline
		out.UnderMinISR += t.UnderMinISR
	}
	for _, g := range groups {
		if g.Coordinator {
			out.Coordinated = append(out.Coordinated, CoordinatedGroup{Group: g.Group, Now: id})
		}
		if g.Partitions > 0 {
			out.Groups = append(out.Groups, g)
		}
	}
	return out, true
}

// RealImpact is what the absence of the broker did: the cluster now against the cluster before (nil: not kept).
func RealImpact(now, before *source.Topology, id int32) Impact {
	out := Impact{Mode: ImpactReal, BeforeMissing: before == nil}
	if before == nil {
		before = now // only the present state: the partitions that hold the broker, as they are
	}
	nowOf := map[string]*source.Partition{}
	bounded := now.MinBounded()
	for i := range now.Topics {
		tp := &now.Topics[i]
		for j := range tp.Partitions {
			nowOf[source.PartitionKey(tp.Name, tp.Partitions[j].ID)] = &tp.Partitions[j]
		}
	}
	var topics []ExposedTopic
	for i := range before.Topics {
		tp := &before.Topics[i]
		et := ExposedTopic{Name: tp.Name}
		if cur := now.Topic(tp.Name); cur != nil && minUnread(cur) && slices.ContainsFunc(tp.Partitions, func(q source.Partition) bool { return slices.Contains(q.Replicas, id) }) {
			out.MinUnknown++
		}
		for j := range tp.Partitions {
			b := &tp.Partitions[j]
			if !slices.Contains(b.Replicas, id) {
				continue
			}
			p := nowOf[source.PartitionKey(tp.Name, b.ID)]
			if p == nil {
				continue // the partition is gone
			}
			et.Partitions++
			h := p.Health(tp.MinISR, bounded)
			switch {
			case h.Offline:
				et.Offline++
			case h.UnderMin:
				et.UnderMinISR++
			}
			if h.UnderReplicated {
				et.UnderReplicated++
			}
			if b.Leader == id && p.Leader >= 0 && p.Leader != id && before != now {
				out.LeadersMoved++
			}
		}
		out.Offline += et.Offline
		out.UnderMinISR += et.UnderMinISR
		out.UnderReplicated += et.UnderReplicated
		if et.Offline+et.UnderMinISR+et.UnderReplicated > 0 {
			topics = append(topics, et)
		}
	}
	slices.SortFunc(topics, func(a, b ExposedTopic) int {
		return cmp.Or(cmp.Compare(b.Offline, a.Offline), cmp.Compare(b.UnderMinISR, a.UnderMinISR),
			cmp.Compare(b.UnderReplicated, a.UnderReplicated), cmp.Compare(a.Name, b.Name))
	})
	out.TopicsTotal = len(topics)
	out.Topics = topics[:min(len(topics), maxImpactTopics)]
	if !out.BeforeMissing {
		nowCoord := map[string]int32{}
		for _, g := range now.Groups {
			nowCoord[g.Name] = g.Coordinator
		}
		for _, g := range before.Groups {
			if g.Coordinator != id {
				continue
			}
			c, known := nowCoord[g.Name]
			if !known {
				c = -1
			}
			out.Coordinated = append(out.Coordinated, CoordinatedGroup{Group: g.Name, Now: c, Moved: known && c != id})
		}
		slices.SortFunc(out.Coordinated, func(a, b CoordinatedGroup) int { return cmp.Compare(a.Group, b.Group) })
	}
	return out
}

// ReturnedBroker says what is left of a broker that came back: its replicas outside the ISR, and the partitions it led before it left
// that another leads now. before is the cluster before the departure (nil: not kept, nothing about the leaders is said).
func ReturnedBroker(now, before *source.Topology, id int32, leftAt, joinedAt int64) *Returned {
	r := &Returned{LeftAt: leftAt, JoinedAt: joinedAt}
	for i := range now.Topics {
		for j := range now.Topics[i].Partitions {
			if roleOn(&now.Topics[i].Partitions[j], id) == RoleOutOfISR {
				r.OutOfISR++
			}
		}
	}
	if before == nil {
		return r
	}
	nowOf := map[string]*source.Partition{}
	for i := range now.Topics {
		for j := range now.Topics[i].Partitions {
			nowOf[source.PartitionKey(now.Topics[i].Name, now.Topics[i].Partitions[j].ID)] = &now.Topics[i].Partitions[j]
		}
	}
	for i := range before.Topics {
		for j := range before.Topics[i].Partitions {
			b := &before.Topics[i].Partitions[j]
			p := nowOf[source.PartitionKey(before.Topics[i].Name, b.ID)]
			if b.Leader == id && p != nil && p.Leader != id && slices.Contains(p.Replicas, id) {
				r.LeadersLost++
				if len(p.Replicas) > 0 && p.Replicas[0] == id {
					r.Preferred++
				}
			}
		}
	}
	return r
}
