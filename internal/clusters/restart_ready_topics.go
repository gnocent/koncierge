package clusters

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// The topics of a stop, for its table: the ones that have the most to elect first, then the most partitions in the unit.
const (
	readyTopicsMax = 50
	readyGroupsMax = 20
	offsetsTopic   = "__consumer_offsets"
)

// ReadyTopic is what stopping the unit does to one topic it holds.
type ReadyTopic struct {
	Topic string `json:"topic"`
	// Here are its partitions with a replica on the unit, Leaders those the unit leads, Takers who leads them next.
	Here    int `json:"here"`
	Leaders int `json:"leaders"`
	// LeadersStuck are those of Leaders that nobody can take over.
	LeadersStuck int     `json:"leaders_stuck,omitempty"`
	Takers       []int32 `json:"takers"`
	// UnderMin are those of Here that refuse writes once the unit is stopped; absent when min.insync.replicas is not read.
	UnderMin *int `json:"under_min,omitempty"`
	// Groups are absent without offsets.
	Groups     []ReadyTopicGroup `json:"groups,omitzero"`
	GroupsMore int               `json:"groups_more,omitempty"`
}

// ReadyTopicGroup is a consumer group that reads a partition of the topic led by the unit, or that the unit coordinates.
type ReadyTopicGroup struct {
	ID string `json:"id"`
	// Unread is what it has not read on those partitions, absent when a lag is not known or when it is only coordinated.
	Unread      *int64 `json:"unread,omitempty"`
	Coordinated bool   `json:"coordinated,omitempty"`
}

// readyTopics lists the topics the unit holds, bounded; the second result counts those left out.
func readyTopics(t *source.Topology, o *source.OffsetsSample, lag func(group, topic string, p int32) (int64, bool), unit, stopped []int32) ([]ReadyTopic, int) {
	lost := map[int32]bool{}
	for _, b := range slices.Concat(unit, stopped) {
		lost[b] = true
	}
	out := []ReadyTopic{}
	led := map[string]map[int32]bool{}
	for i := range t.Topics {
		tp := &t.Topics[i]
		r := ReadyTopic{Topic: tp.Name, Takers: []int32{}}
		takers := map[int32]bool{}
		under := 0
		mine := map[int32]bool{}
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			if !slices.ContainsFunc(p.Replicas, func(b int32) bool { return slices.Contains(unit, b) && !slices.Contains(p.Adding, b) }) {
				continue
			}
			r.Here++
			if _, after := diag.StopEffect(p, p.Need(tp.MinISR, t.MinBounded()), lost); after.Closed || after.Offline {
				under++
			}
			if slices.Contains(unit, p.Leader) {
				r.Leaders++
				mine[p.ID] = true
				if next, ok := diag.NextLeader(p, lost); ok {
					takers[next] = true
				} else {
					r.LeadersStuck++
				}
			}
		}
		if r.Here == 0 {
			continue
		}
		r.Takers = append(r.Takers, slices.Sorted(maps.Keys(takers))...)
		if !tp.ConfigUnread && tp.MinISR > 0 {
			r.UnderMin = &under
		}
		led[tp.Name] = mine
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b ReadyTopic) int {
		return cmp.Or(cmp.Compare(b.Leaders, a.Leaders), cmp.Compare(b.Here, a.Here), strings.Compare(a.Topic, b.Topic))
	})
	more := max(len(out)-readyTopicsMax, 0)
	out = out[:len(out)-more]
	if o != nil {
		readyTopicGroups(t, o, lag, unit, led, out)
	}
	return out, more
}

// readyTopicGroups fills the groups of the topics listed, reading the commits once. led are the partitions of each topic that
// the unit leads.
func readyTopicGroups(t *source.Topology, o *source.OffsetsSample, lag func(group, topic string, p int32) (int64, bool), unit []int32,
	led map[string]map[int32]bool, out []ReadyTopic) {
	listed := map[string]map[string]*ReadyTopicGroup{}
	for _, r := range out {
		listed[r.Topic] = map[string]*ReadyTopicGroup{}
	}
	coordinated := map[string]bool{}
	for i := range t.Groups {
		if g := &t.Groups[i]; slices.Contains(unit, g.Coordinator) {
			coordinated[g.Name] = true
		}
	}
	unknown := map[*ReadyTopicGroup]bool{}
	for group, byTopic := range o.Commits {
		for topic, parts := range byTopic {
			by := listed[topic]
			if by == nil {
				continue
			}
			for p := range parts {
				if !led[topic][p] {
					continue
				}
				g := by[group]
				if g == nil {
					g = &ReadyTopicGroup{ID: group, Unread: new(int64), Coordinated: coordinated[group]}
					by[group] = g
				}
				if v, ok := lag(group, topic, p); ok {
					*g.Unread += max(v, 0)
				} else {
					unknown[g] = true
				}
			}
		}
	}
	// What is coordinated here is told on the topic of the offsets.
	if by := listed[offsetsTopic]; by != nil {
		for name := range coordinated {
			if by[name] == nil {
				by[name] = &ReadyTopicGroup{ID: name, Coordinated: true}
			}
		}
	}
	for i := range out {
		groups := []ReadyTopicGroup{}
		for _, g := range listed[out[i].Topic] {
			if unknown[g] {
				g.Unread = nil
			}
			groups = append(groups, *g)
		}
		n := func(g ReadyTopicGroup) int64 {
			if g.Unread == nil {
				return -1
			}
			return *g.Unread
		}
		slices.SortFunc(groups, func(a, b ReadyTopicGroup) int { return cmp.Or(cmp.Compare(n(b), n(a)), strings.Compare(a.ID, b.ID)) })
		out[i].GroupsMore = max(len(groups)-readyGroupsMax, 0)
		out[i].Groups = groups[:len(groups)-out[i].GroupsMore]
	}
}
