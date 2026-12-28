package diag

import (
	"slices"
	"strconv"
	"strings"
)

// Roots gives the root problems among the issues (a lost rack, machine or broker, a broker set aside), in their order.
// Their brokers are Focus.Brokers, filled by causes.
func Roots(issues []Issue) []Issue {
	var out []Issue
	for _, iss := range issues {
		if ClassOf(iss.Kind) == LinkRoot {
			out = append(out, iss)
		}
	}
	return out
}

// Touching says how many of the objects of a problem touch a root problem. Of is the number of objects of the problem;
// Complete says that all their names are known (Issue.Objects holds as many as Total): when it is not, Touch counts the names
// known, nothing proves that the others touch, and the alerts hold nothing back.
type Touching struct {
	Touch, Of int
	Complete  bool
}

// All says that the problem has all its objects known and that every one touches the root.
func (t Touching) All() bool { return t.Complete && t.Of > 0 && t.Touch == t.Of }

// TouchOf counts the objects of iss (those named) that touch the root: the brokers of the root meet the brokers of the object.
//   - a topic: its assigned copies (Partition.Replicas keeps a lost broker, unlike the ISR and the leader);
//   - a group: the copies of the topics it holds a position on (Input.Lags, Input.NoPosition) and those of its partition
//     of __consumer_offsets; that topic missing from the reading, that criterion is left out;
//   - an agent of a broker: its id; an agent of a machine: the brokers of the machine;
//   - a connector: the topics that connectors gives, nothing known meaning no link;
//   - group_coordinator_lost: the coordinator of each group (Input.CoordLost), unknown meaning none;
//   - a rule: by the scope of its metric (broker, host, group, topic).
//
// BrokerGroups is not used: it ranks the groups by current leader and coordinator, which have left the lost broker.
func (in Input) TouchOf(root Issue, iss Issue, connectors map[string][]string) Touching {
	return in.passIndex().forRoot(root).touch(iss, connectors)
}

// passIndex holds what a pass learns once of the reading, whatever the root: the topics of each group and the brokers of each
// machine. Both are built when first needed.
type passIndex struct {
	in       Input
	held     map[string][]string // group -> the topics it holds a position on
	machines map[string][]int32
	coord    map[string]int32 // group -> the broker that coordinated it, as CoordLost has it (the first line of the group)
}

func (in Input) passIndex() *passIndex { return &passIndex{in: in} }

func (px *passIndex) groupTopics(name string) []string {
	if px.held == nil {
		px.held = map[string][]string{}
		for _, g := range px.in.Lags {
			px.held[g.Group] = append(px.held[g.Group], g.Topic)
		}
		for _, g := range px.in.NoPosition {
			px.held[g.Group] = append(px.held[g.Group], g.Topic)
		}
	}
	return px.held[name]
}

func (px *passIndex) coordinator(group string) (int32, bool) {
	if px.coord == nil {
		px.coord = make(map[string]int32, len(px.in.CoordLost))
		for _, l := range px.in.CoordLost {
			if _, dup := px.coord[l.Group]; !dup {
				px.coord[l.Group] = l.Broker
			}
		}
	}
	b, ok := px.coord[group]
	return b, ok
}

func (px *passIndex) machineBrokers(name string) []int32 {
	if px.machines == nil {
		px.machines = map[string][]int32{}
		l := newLayout(px.in)
		for id, p := range l.brokers {
			px.machines[p.machine] = append(px.machines[p.machine], id)
		}
	}
	return px.machines[name]
}

// rootSet is a root against the reading: its brokers, and the topics already judged to meet them (a topic held by several
// groups is judged once).
type rootSet struct {
	px     *passIndex
	rb     map[int32]bool
	topics map[string]bool
}

func (px *passIndex) forRoot(root Issue) *rootSet {
	rb := make(map[int32]bool, len(root.Focus.Brokers))
	for _, b := range root.Focus.Brokers {
		rb[b] = true
	}
	return &rootSet{px: px, rb: rb, topics: map[string]bool{}}
}

func (rs *rootSet) meets(ids []int32) bool {
	for _, id := range ids {
		if rs.rb[id] {
			return true
		}
	}
	return false
}

func (rs *rootSet) topic(name string) bool {
	if v, ok := rs.topics[name]; ok {
		return v
	}
	v := false
	if tp := rs.px.in.Topology.Topic(name); tp != nil {
		for _, p := range tp.Partitions {
			if rs.meets(p.Replicas) {
				v = true
				break
			}
		}
	}
	rs.topics[name] = v
	return v
}

func (rs *rootSet) group(name string) bool {
	if p, ok := rs.px.in.Topology.OffsetsPartitionOf(name); ok && rs.meets(p.Replicas) {
		return true
	}
	return slices.ContainsFunc(rs.px.groupTopics(name), rs.topic)
}

func (rs *rootSet) touch(iss Issue, connectors map[string][]string) Touching {
	in := rs.px.in
	out := Touching{Of: iss.Total, Complete: iss.Total > 0 && len(iss.Objects) == iss.Total && in.Topology != nil}
	if in.Topology == nil { // nothing to meet the brokers against
		return out
	}
	// With names missing the link is still said, from the names known (Touch is then what is proven, at least); the alerts
	// hold nothing back, since All wants Complete.
	kind := iss.Kind
	if kind == KindRuleCrossed && iss.Rule != nil {
		kind, _, _ = strings.Cut(iss.Rule.Metric, ".")
	}
	for _, o := range iss.Objects {
		ok := false
		switch kind {
		case KindAgentSilent, "broker":
			id, err := strconv.Atoi(o)
			ok = err == nil && rs.rb[int32(id)]
		case KindHostAgentSilent, "host":
			name, _, _ := strings.Cut(o, ":")
			ok = rs.meets(rs.px.machineBrokers(name))
		case KindProducerSilent, "topic":
			ok = rs.topic(o)
		case KindGroupStuck, KindGrowingLag, KindGroupLate, KindStoppedWithLag, KindRebalancing, KindGroupEmptied, KindGroupNoPosition, KindRetentionRisk, "group":
			ok = rs.group(o)
		case KindConnectorFailed:
			ok = slices.ContainsFunc(connectors[o], rs.topic)
		case KindGroupCoordinatorLost:
			b, known := rs.px.coordinator(o)
			ok = known && b >= 0 && rs.rb[b]
		}
		if ok {
			out.Touch++
		}
	}
	return out
}

// LinkTo says which root a problem coincides with, and how many of its objects touch it.
type LinkTo struct {
	Root string // the ID of the root problem
	Touching
}

// LinkedIssue is a problem that coincides with a root problem: its id, the objects that touch the root and its objects.
type LinkedIssue struct {
	ID    string `json:"id"`
	Touch int    `json:"touch"`
	Of    int    `json:"of"`
}

// WithLinked gives the problems with, on each root, the problems linked to it. The list is copied only when there is a link.
func WithLinked(items []Issue) []Issue {
	var out []Issue
	for _, it := range items {
		if it.Link == nil {
			continue
		}
		if out == nil {
			out = slices.Clone(items)
		}
		for i := range out {
			if out[i].ID == it.Link.Root {
				out[i].Linked = append(slices.Clone(out[i].Linked), LinkedIssue{ID: it.ID, Touch: it.Link.Touch, Of: it.Link.Of})
			}
		}
	}
	if out == nil {
		return items
	}
	return out
}

// Correlate sets Issue.Link of every problem of a linked class (held or marked) that touches a root: the root that the most
// objects touch, the oldest on a tie. connectors gives the topics of a connector by the subject of its problem.
// It does nothing without a root.
func (in Input) Correlate(issues []Issue, connectors map[string][]string) {
	roots := Roots(issues)
	if len(roots) == 0 {
		return
	}
	px := in.passIndex()
	sets := make([]*rootSet, len(roots))
	for i, r := range roots {
		sets[i] = px.forRoot(r)
	}
	for i := range issues {
		iss := &issues[i]
		if c := ClassOf(iss.Kind); c != LinkHeld && c != LinkMarked {
			continue
		}
		var best *LinkTo
		var bestSince int64
		for j, r := range roots {
			t := sets[j].touch(*iss, connectors)
			if t.Touch == 0 {
				continue
			}
			since := r.Since
			if since == 0 {
				since = 1<<62 - 1
			}
			if best == nil || t.Touch > best.Touch || t.Touch == best.Touch && since < bestSince {
				best, bestSince = &LinkTo{Root: r.ID, Touching: t}, since
			}
		}
		iss.Link = best
	}
}
