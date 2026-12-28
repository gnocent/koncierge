package diag

import (
	"math"

	"koncierge/internal/source"
)

// MembersNeed gives how many members a group needs to read what is written, on top of 5 %: one more than it has at least,
// cap at most (what bounds the members that can work, MembersCap). capped says that cap is fewer than it takes. 0 when nothing is
// read or there is no member. The one calculation of the advice of the topic and of the page of the group, on the same cases
// (testdata/members_need.json).
func MembersNeed(written, read float64, members, cap int) (need int, capped bool) {
	if members <= 0 || read <= 0 || written <= 0 {
		return 0, false
	}
	need = max(members+1, int(math.Ceil((written*1.05)/(read/float64(members)))))
	if need > cap {
		return cap, true
	}
	return need, false
}

// What bounds the members that can work (MembersNeed.By).
const (
	// CapPartitions: every partition read goes to one member (roundrobin, sticky, cooperative-sticky, KIP-848).
	CapPartitions = "partitions"
	// CapWidest: `range` cuts each topic on its own from the first member, so no more members work than the partitions of
	// the widest topic.
	CapWidest = "widest_topic"
	// CapTasks: a Kafka Streams application gives one task to one member, whatever the partitions it reads.
	CapTasks = "tasks"
)

// MembersCap gives what bounds the members that can work and which rule it is: the tasks of a Streams application when known
// (tasks > 0), the partitions of the widest topic for `range`, the sum of the partitions of the topics read otherwise.
func MembersCap(assignor string, topics []int, tasks int) (int, string) {
	if tasks > 0 {
		return tasks, CapTasks
	}
	if assignor == assignorRange {
		widest := 0
		for _, n := range topics {
			widest = max(widest, n)
		}
		return widest, CapWidest
	}
	sum := 0
	for _, n := range topics {
		sum += n
	}
	return sum, CapPartitions
}

// GroupMembersNeed is what the page of a group says of the members it needs, and the advice of a topic with it: read and
// written on the same window (the pace of the collection, the 24 last readings), as the group keeps up.
type GroupMembersNeed struct {
	Members int `json:"members"`
	// Need is how many members read what is written on top of 5 %, bounded by Cap, the members that can work (By says why).
	Need   int    `json:"need"`
	Cap    int    `json:"cap"`
	By     string `json:"by"`
	Capped bool   `json:"capped,omitempty"`
	// Percent is what the group reads of what is written, in percent, on that window.
	Percent int `json:"percent"`
}

// groupPace sums what a group reads and what is written to the topics it reads, msg/s, on the window of the pace of the
// collection; known is false when a rate is missing or a position unreadable.
func groupPace(in Input, group string) (read, written float64, known bool, topics map[string]bool) {
	topics, known = map[string]bool{}, true
	for _, l := range in.Lags {
		if l.Group != group {
			continue
		}
		rate, ok := in.Rates[l.Topic]
		known = known && ok && !in.RateUnknown[l.Topic] && !l.RateUnknown && l.Unreadable == ""
		read, written = read+l.Rate, written+rate
		topics[l.Topic] = true
	}
	return read, written, known, topics
}

// MembersNeedOf gives the members a group needs, nil when it is not known (a rate is missing, nothing is read, no member).
// tasks is the number of tasks of a Streams application, 0 when the group is none or they are not known.
func (in Input) MembersNeedOf(g *source.Group, tasks int) *GroupMembersNeed {
	if g == nil || in.Topology == nil {
		return nil
	}
	read, written, known, names := groupPace(in, g.Name)
	if !known {
		return nil
	}
	var parts []int
	for _, t := range in.Topology.Topics {
		if names[t.Name] {
			parts = append(parts, len(t.Partitions))
		}
	}
	cap, by := MembersCap(g.Protocol, parts, tasks)
	need, capped := MembersNeed(written, read, len(g.Members), cap)
	if need == 0 {
		return nil
	}
	return &GroupMembersNeed{Members: len(g.Members), Need: need, Cap: cap, By: by, Capped: capped, Percent: int(math.Round(100 * read / written))}
}
