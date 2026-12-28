package diag

import (
	"cmp"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"koncierge/internal/model"
	"koncierge/internal/source"
)

// States of a flow, what its color says.
const (
	StateOK   = "ok"
	StateWarn = "warn"
	StateBad  = "bad"
)

// Thresholds of the delay, the age of the oldest unread message, in seconds.
const (
	DelayWarn = 60
	DelayBad  = 300
)

// Shares of a node in trouble that set its color. A family of 600 groups with
// one stopped is not a family in trouble: its color tells the share, and
// Trouble keeps the one that matters from going unseen.
const (
	shareBad  = 0.25 // of the pairs in the bad state
	shareWarn = 0.05 // of the pairs in the bad or warn state
)

// tally counts the group and topic pairs by state.
type tally struct {
	ok, warn, bad int
	age           *float64   // the oldest delay of the pairs counted, nil while none is known
	undated       bool       // a pair counted is late and its delay is not known
	cu            catchTally // the catch-ups of the same pairs (catchup.go)
}

func (t *tally) add(state string) {
	switch state {
	case StateBad:
		t.bad++
	case StateWarn:
		t.warn++
	case "":
		// an unreadable delay counts neither red nor green
	default:
		t.ok++
	}
}

// addPair counts the state of a pair, unless the group is abandoned: it counts neither red nor green.
func (t *tally) addPair(g GroupLag, delay *float64, state string) {
	if g.Abandoned {
		return
	}
	t.add(state)
	t.keepAge(delay)
	t.undated = t.undated || delay == nil && state != "" && g.Lag > 0
}

func (t *tally) keepAge(age *float64) {
	if age != nil && (t.age == nil || *age > *t.age) {
		t.age = age
	}
}

func (t *tally) merge(o tally) {
	t.ok, t.warn, t.bad = t.ok+o.ok, t.warn+o.warn, t.bad+o.bad
	t.cu.merge(o.cu)
	t.keepAge(o.age)
	t.undated = t.undated || o.undated
}

func (t tally) pairs() int   { return t.ok + t.warn + t.bad }
func (t tally) trouble() int { return t.warn + t.bad }

// delay is the worst delay of the pairs counted. Where none that is dated is late while a late one is not dated, it is
// not known: not 0.
func (t tally) delay() *float64 {
	if t.age == nil || t.undated && *t.age == 0 {
		return nil
	}
	d := *t.age
	return &d
}

// state is the color of what the tally counts, the exact state of one pair.
func (t tally) state() string {
	n := float64(t.pairs())
	switch {
	case n == 0:
		return ""
	case float64(t.bad) >= shareBad*n:
		return StateBad
	case float64(t.trouble()) >= shareWarn*n:
		return StateWarn
	}
	return StateOK
}

// Sizes of a flow: beyond, the smallest nodes fold into "others". A node in
// trouble is never folded while room is left: a small topic behind schedule
// matters more than a big healthy one.
const (
	maxFamilies = 12
	maxNodes    = 30
)

// Kinds of node.
const (
	NodeFamily      = "family"
	NodeTopic       = "topic"
	NodeGroupFamily = "group_family"
	NodeGroup       = "group"
	NodeOthers      = "others"
	NodeProducers   = "producers"
	NodeRack        = "rack"
	NodeBroker      = "broker"
	NodeMember      = "member"
	NodePartition   = "partition"
)

// Levels of a flow. The cluster is seen by families, or by topics and groups.
const (
	LevelFamilies    = "families"
	LevelTopics      = "topics"
	LevelFamily      = "family"
	LevelTopic       = "topic"
	LevelGroup       = "group"
	LevelGroupFamily = "group_family"
	// LevelAuto is asked for, never answered: the topics when the scope has autoTopics of them at most, else the families.
	LevelAuto = "auto"
)

// autoTopics is how many topics a scope of the level auto may have to be shown by topic.
const autoTopics = 14

// Views of a flow: what its middle stage is. The logical view has none above the topic, where it has its partitions;
// the physical one has the brokers (the racks, for the cluster). The members of the groups are apart: Members of FlowQuery.
const (
	ViewLogical  = "logical"
	ViewPhysical = "physical"
)

// Kinds of link, by the stage they cross.
const (
	LinkProduced  = "produced"  // from the producers of a topic node, or of the family zoomed, to it
	LinkContains  = "contains"  // from the family zoomed to its topics
	LinkPartition = "partition" // from the topic zoomed to its partitions, the middle stage of the logical view
	LinkLeader    = "leader"    // from a topic node to the brokers leading its partitions
	LinkRead      = "read"      // from the middle stage (brokers, or the topic when none) to the members or the groups reading from it
	LinkMember    = "member"    // from a member to its group
	LinkReplica   = "replica"   // from the broker (or rack) leading partitions to the one copying them, deduced (flow_replica.go)
)

// Copies deduced for the read of a partition.
const (
	CopyLeader  = "leader"   // the leader
	CopyRack    = "rack"     // the only copy of the reader's rack, a follower
	CopyRackAny = "rack_any" // the most caught-up of several followers of the reader's rack
)

// judge turns a position into a delay and a state. The delay is the age of the oldest unread message, in seconds: 0
// without lag, nil when it is not known. The state rests on it, or on the lag over the speed of consumption where it is
// not known, a figure that is never shown. A consumer
// that falls behind is in trouble whatever its delay today; one that stopped or is blocked with a lag is judged on its delay alone; one
// not measured yet is given the benefit of the doubt: right after a start
// nothing is measured, and the whole flow would turn red.
func judge(g GroupLag, active bool) (*float64, string) {
	if g.Abandoned {
		return nil, "" // nobody reads it and it has not moved for days: not judged, see GroupLag.Abandoned
	}
	if g.Unreadable != "" {
		return nil, "" // a lag that was not read is not judged: it is not a lag of 0
	}
	lag, rate, growing := g.Lag, g.Rate, g.Growing
	var delay *float64
	if g.Behind != nil {
		d := float64(g.Behind.Age()) / 1000
		delay = &d
	}
	if lag <= 0 {
		zero := 0.0
		return &zero, StateOK
	}
	if !active {
		return delay, stoppedState(g)
	}
	if g.RateUnknown {
		// Without a speed, the age of the oldest unread message judges alone: to watch from DelayWarn, to treat from
		// DelayBad. A lag that grows is to watch whatever its age (the problem growing_lag is raised for it); otherwise
		// not measured yet is given the benefit of the doubt. A share group has no speed, ever (no commit).
		switch {
		case delay != nil && *delay >= DelayBad:
			return delay, StateBad
		case growing || delay != nil && *delay >= DelayWarn:
			return delay, StateWarn
		}
		return delay, StateOK
	}
	if rate <= 0 {
		// On a sparse topic a message lands between two commits: a group that
		// read nothing over the window is not stopped when the message it waits
		// for is known to be younger than DelayWarn.
		if b := g.Behind; b != nil && !b.Open && b.Age() < DelayWarn*1000 {
			return delay, StateOK
		}
		return delay, stoppedState(g)
	}
	var d float64
	if delay != nil {
		d = *delay
	} else {
		d = float64(lag) / rate
	}
	// The age alone makes it one to treat. A lag that grows is to watch whatever its age, as the problem growing_lag says.
	switch {
	case d >= DelayBad:
		return delay, StateBad
	case growing || d >= DelayWarn:
		return delay, StateWarn
	}
	return delay, StateOK
}

// stoppedState is the state of a group with a lag that reads nothing (stopped, or blocked): as for one that reads slowly, to treat once
// its oldest message not read has waited DelayBad, to watch before. Also to treat when the retention is about to catch it (the problem
// retention_risk), whatever that age.
func stoppedState(g GroupLag) string {
	if b := g.Behind; AtRisk(g) || b != nil && float64(b.Age()) >= DelayBad*1000 {
		return StateBad
	}
	return StateWarn
}

// GroupStates gives each group the worst state of its positions.
func GroupStates(in Input) map[string]string {
	out := map[string]string{}
	for _, l := range in.Lags {
		if l.Unreadable != "" {
			continue
		}
		_, st := judge(l, in.reads(l.Group))
		switch {
		case st == StateBad || out[l.Group] == "":
			out[l.Group] = st
		case st == StateWarn && out[l.Group] == StateOK:
			out[l.Group] = st
		}
	}
	return out
}

// GroupStatesByAge is GroupStates at a past date: it judges the pairs whose age is known then, and only for a group that had
// members (nothing says whether one that assigns its partitions itself ran). The others are absent.
func GroupStatesByAge(in Input) map[string]string {
	in.Lags = slices.DeleteFunc(slices.Clone(in.Lags), func(l GroupLag) bool {
		g := in.Topology.Group(l.Group)
		return l.Behind == nil || g == nil || len(g.Members) == 0
	})
	return GroupStates(in)
}

// TopicReader is one group that reads a topic: what it reads of it and where it
// stands, judged like a pair of the flow.
type TopicReader struct {
	Group string `json:"group"`
	// State is the state of the group in Kafka, Health what it means for this
	// topic (ok, warn, bad), empty while it has no position on it.
	State   string `json:"state"`
	Health  string `json:"health,omitempty"`
	Members int    `json:"members"`
	// Judgement says how it is coordinated, and whether it runs when it assigns its partitions itself.
	Judgement
	// Rate is what it reads of the topic, in msg/s; RateUnknown says that it is 0 for want of a measure.
	Rate        float64 `json:"rate"`
	RateUnknown bool    `json:"rate_unknown,omitempty"`
	Lag         *int64  `json:"lag,omitempty"`
	// Delay is the age of the oldest unread message in seconds, absent when not known; Behind
	// bounds it.
	Delay *float64 `json:"delay,omitempty"`
	// CatchUp is when the group catches up on the topic (see CatchUp).
	CatchUp *CatchUp `json:"catchup,omitempty"`
	Behind  *Behind  `json:"behind,omitempty"`
	Growing bool     `json:"growing,omitempty"`
	Lost    bool     `json:"lost,omitempty"`
	// AtRisk says that the retention caught it or is about to (AtRisk).
	AtRisk bool `json:"retention_risk,omitempty"`
	// Unreadable is why the lag of a share group was not read ("" when it was): Lag is then absent.
	Unreadable string `json:"lag_unreadable,omitempty"`
}

// TopicReaders lists the groups that read a topic, what is wrong first: the bad
// pairs, then those to watch, each the most behind first, then the others by
// name. A group whose members hold partitions of the topic without a position
// on it yet comes last.
func TopicReaders(in Input, topic string) []TopicReader {
	return TopicReadersOf(in, []string{topic})[topic]
}

// TopicReadersOf is TopicReaders for many topics, going through the positions and the members once.
func TopicReadersOf(in Input, topics []string) map[string][]TopicReader {
	out := make(map[string][]TopicReader, len(topics))
	seen := make(map[string]map[string]bool, len(topics))
	for _, t := range topics {
		out[t], seen[t] = []TopicReader{}, map[string]bool{}
	}
	for _, l := range in.Lags {
		if _, ok := out[l.Topic]; !ok {
			continue
		}
		g := in.Topology.Group(l.Group)
		delay, st := judge(l, in.reads(l.Group))
		lag := l.Lag
		r := TopicReader{Group: l.Group, Health: st, Rate: l.Rate, RateUnknown: l.RateUnknown, Lag: &lag, Delay: delay, CatchUp: in.pairCatchUp(l, g), Behind: l.Behind, Growing: l.Growing, Lost: l.Lost, AtRisk: AtRisk(l)}
		if l.Unreadable != "" {
			r.Lag, r.Unreadable = nil, l.Unreadable
		}
		if g != nil {
			r.State, r.Members, r.Judgement = g.State, len(g.Members), in.JudgementOf(g)
		}
		out[l.Topic] = append(out[l.Topic], r)
		seen[l.Topic][l.Group] = true
	}
	for i := range in.Topology.Groups {
		g := &in.Topology.Groups[i]
		for _, m := range g.Members {
			for topic := range m.Assigned {
				if s, ok := seen[topic]; ok && !s[g.Name] {
					out[topic], s[g.Name] = append(out[topic], TopicReader{Group: g.Name, State: g.State, Members: len(g.Members), RateUnknown: true}), true
				}
			}
		}
	}
	lag := func(r TopicReader) int64 {
		if r.Lag == nil {
			return 0
		}
		return *r.Lag
	}
	for _, readers := range out {
		slices.SortFunc(readers, func(a, b TopicReader) int {
			return cmp.Or(cmp.Compare(healthRank(a.Health), healthRank(b.Health)), cmp.Compare(lag(b), lag(a)), cmp.Compare(a.Group, b.Group))
		})
	}
	return out
}

// LateReaders names the groups that the delay of a partition of a topic may be charged to: those to watch or to treat
// on it, share groups left out, and a stopped one only when nobody reads the topic (the rule of TopicStateOf).
func LateReaders(in Input, topic string) []string {
	readers := TopicReaders(in, topic)
	living := slices.ContainsFunc(readers, func(r TopicReader) bool { return in.reads(r.Group) })
	var out []string
	for _, r := range readers {
		g := in.Topology.Group(r.Group)
		if (r.Health == StateWarn || r.Health == StateBad) && (g == nil || g.Type != "share") && (!living || in.reads(r.Group)) {
			out = append(out, r.Group)
		}
	}
	return out
}

// healthRank orders the states, what is wrong first, what is not judged last.
func healthRank(h string) int {
	switch h {
	case StateBad:
		return 0
	case StateWarn:
		return 1
	case StateOK:
		return 2
	}
	return 3
}

// GroupTopic is one topic that a group reads, and where it stands, judged like
// a pair of the flow.
type GroupTopic struct {
	Topic  string `json:"topic"`
	Health string `json:"health,omitempty"`
	// Rate is what the group reads of the topic, in msg/s.
	Rate float64 `json:"rate"`
	Lag  int64   `json:"lag"`
	// Delay is the age of the oldest unread message in seconds, absent when not known; Behind
	// bounds it on its worst partition.
	Delay *float64 `json:"delay,omitempty"`
	// CatchUp is when the group catches up on the topic (see CatchUp).
	CatchUp *CatchUp `json:"catchup,omitempty"`
	Behind  *Behind  `json:"behind,omitempty"`
	Growing bool     `json:"growing,omitempty"`
	Lost    bool     `json:"lost,omitempty"`
	// AtRisk says that the retention caught it or is about to (AtRisk).
	AtRisk bool `json:"retention_risk,omitempty"`
	// Unreadable is why the lag of a share group on the topic was not read ("" when it was): Lag
	// is then 0 for want of a reading, and Health empty.
	Unreadable string `json:"lag_unreadable,omitempty"`
}

// GroupTopics lists the topics a group has positions on, what is wrong first:
// the bad pairs, then those to watch, each the most behind first, then the
// others by name.
func GroupTopics(in Input, group string) []GroupTopic {
	active := in.reads(group)
	grp := in.Topology.Group(group)
	out := []GroupTopic{}
	for _, l := range in.Lags {
		if l.Group != group {
			continue
		}
		delay, st := judge(l, active)
		out = append(out, GroupTopic{Topic: l.Topic, Health: st, Rate: l.Rate, Lag: l.Lag, Delay: delay, CatchUp: in.pairCatchUp(l, grp), Behind: l.Behind, Growing: l.Growing, Lost: l.Lost, AtRisk: AtRisk(l), Unreadable: l.Unreadable})
	}
	slices.SortFunc(out, func(a, b GroupTopic) int {
		return cmp.Or(cmp.Compare(healthRank(a.Health), healthRank(b.Health)), cmp.Compare(b.Lag, a.Lag), cmp.Compare(a.Topic, b.Topic))
	})
	return out
}

// bytesSum adds up the bytes per second of messages produced or read at a rate: the rate of each topic times its
// mean size. A topic with a rate and no mean size is not counted, and the sum is then a floor (partial).
type bytesSum struct {
	sum         float64
	seen, sized bool
	partial     bool
}

// add counts rate msg/s of the topic; nothing when the input has no mean sizes at all.
func (b *bytesSum) add(in *Input, topic string, rate float64) {
	m, ok := in.Means[topic]
	b.addSized(in.Means != nil, float64(m), ok, rate)
}

// addSized is add once the mean size is looked up: known, the input has mean sizes; sized, this topic has one.
func (b *bytesSum) addSized(known bool, mean float64, sized bool, rate float64) {
	if !known {
		return
	}
	b.seen = true
	if sized {
		b.sum += rate * mean
		b.sized = true
	} else if rate > 0 {
		b.partial = true
	}
}

// addMeasured is add for a rate that may not have been measured: such a topic is not counted, and the sum is a floor.
func (b *bytesSum) addMeasured(in *Input, topic string, rate float64, measured bool) {
	if measured {
		b.add(in, topic, rate)
		return
	}
	if in.Means != nil {
		b.seen, b.partial = true, true
	}
}

func (b *bytesSum) merge(o bytesSum) {
	b.sum += o.sum
	b.seen, b.sized, b.partial = b.seen || o.seen, b.sized || o.sized, b.partial || o.partial
}

// value is the sum, none when it is not known: no mean size read, or a rate and no topic with a size.
func (b bytesSum) value() (*float64, bool) {
	if !b.seen || (b.partial && !b.sized) {
		return nil, false
	}
	return &b.sum, b.partial
}

// maxPeople is how many members a group node names (FlowNode.People).
const maxPeople = 200

// FlowPerson is one member of a group node: the partitions are those it holds of the topics of the flow.
type FlowPerson struct {
	Name       string `json:"name"`
	Host       string `json:"host,omitempty"`
	Rack       string `json:"rack,omitempty"`
	Partitions int    `json:"partitions"`
}

// FlowWriter is a source connector: the name of its Connect cluster and its own.
type FlowWriter struct {
	Connect string `json:"connect"`
	Name    string `json:"name"`
}

// FlowWriters are the source connectors that write into the topics of a producers node: the first maxWriters by name, and
// how many there are in all.
type FlowWriters struct {
	Count int          `json:"count"`
	Items []FlowWriter `json:"items"`
}

// maxWriters is how many connectors a producers node names.
const maxWriters = 5

// FlowNode is one node of the flow: the producers of a topic node, topics,
// brokers, members, and groups.
type FlowNode struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Nature is that of a group node: "connect" or "streams"; absent for an application and for the other nodes.
	Nature string `json:"nature,omitempty"`
	// Family is, with FlowQuery.Paths, the family of a topic node or of a group node of one consumer group.
	Family string `json:"family,omitempty"`
	// Count is the number of topics, brokers or groups behind the node, the
	// producers counted for a producers node; a member is 1, and 0 stands for what no member of a group holds.
	// Partitions are those of the topics, those a broker leads, or those a member reads (those that no member holds,
	// for the node of Count 0).
	Count      int `json:"count"`
	Partitions int `json:"partitions,omitempty"`
	Members    int `json:"members,omitempty"`
	// People names the members of a group node, when FlowQuery.People asks; Members counts them all.
	People []FlowPerson `json:"people,omitempty"`
	// MembersUnknown says that a group node was not described: Members of 0 and no People are not "no member".
	MembersUnknown bool `json:"members_unknown,omitempty"`
	// Rate is what is produced into the topics, or into the partitions a
	// broker leads, or what the groups or members read, in msg/s; a node of
	// several groups adds up what each reads.
	Rate float64 `json:"rate"`
	// BytesRate is Rate in bytes/s, an estimate (the rate of each topic times its mean size); absent when no
	// mean size is known, BytesPartial saying that a topic that has a rate and no mean size is not counted. Left
	// to the topic, family and group nodes.
	BytesRate    *float64 `json:"bytes_rate,omitempty"`
	BytesPartial bool     `json:"bytes_partial,omitempty"`
	// Read is what is read from a broker node, Replication what it copies as
	// a follower from the leaders of its partitions, both in msg/s.
	Read        float64 `json:"read,omitempty"`
	Replication float64 `json:"replication,omitempty"`
	Lag         int64   `json:"lag,omitempty"`
	// Even says, on a member or a partition, that the lag and the reading of a pair were shared evenly between its
	// partitions: they are not measured partition by partition (a date in the past, a value missing, a share group). On
	// a broker (a rack), it says that of a rate it carries, written, read or copied.
	Even bool `json:"even,omitempty"`
	// Delay is the age in seconds of the oldest unread message of its worst pair (of its own partitions on a member);
	// absent when not known, on a member shared evenly, and on a broker or a partition.
	Delay *float64 `json:"delay,omitempty"`
	// CatchUp is when what the node gathers catches up: the longest of its pairs (see CatchUp); absent when none counts.
	CatchUp *CatchUp `json:"catchup,omitempty"`
	// State is the color: the share of the pairs in trouble, see tally.
	State string `json:"state,omitempty"`
	// Pairs counts the group and topic pairs, Trouble those in trouble, Bad those of them to treat.
	Pairs   int `json:"pairs"`
	Trouble int `json:"trouble"`
	Bad     int `json:"bad,omitempty"`
	// Stopped says, on a group node, that messages are left and that nobody reads them; absent too when that is not known.
	Stopped bool `json:"stopped,omitempty"`
	// Readers is the number of groups reading a topic node; 0 shows it alone.
	Readers int `json:"readers"`
	// NoReader counts the topics of the node that hold data and that no group reads (FlowQuery.NoReader); absent when
	// there is none, and when that is not known.
	NoReader int `json:"no_reader,omitempty"`
	// NoReaderRate is what is produced into those topics, in msg/s.
	NoReaderRate float64 `json:"no_reader_rate,omitempty"`
	// RatePartial says that a rate that the node adds up is not measured (of a topic on a topic, family or producers
	// node, of a reading on a consumer group node or a family of them): Rate and NoReaderRate are then floors.
	RatePartial bool `json:"rate_partial,omitempty"`
	// RateUnknown says, on a consumer group node, that no pair it gathers has a measured rate (a share group has no
	// commit to measure): `rate` is then 0 for want of a measure, not a measured 0.
	RateUnknown bool `json:"rate_unknown,omitempty"`
	// Uncounted says that the producers of the node were not counted: a date
	// in the past, a node too large to ask its leaders, or an answer missing.
	Uncounted bool `json:"uncounted,omitempty"`
	// Coordinates is, on a broker node (or a rack node), how many of the groups of the flow its brokers coordinate; Coordinator
	// marks, on the flow of one group, the broker that coordinates it. Leader marks the member that computed the assignment of its
	// group (classic protocol, v31 lot B3).
	Coordinates int  `json:"coordinates,omitempty"`
	Coordinator bool `json:"coordinator,omitempty"`
	Leader      bool `json:"leader,omitempty"`
	// Group and Rack are those of a member; Assigned lists the first
	// partitions it reads, as topic/partition.
	Group    string   `json:"group,omitempty"`
	Rack     string   `json:"rack,omitempty"`
	Assigned []string `json:"assigned,omitempty"`
	// Host is the machine of a member (its ClientHost, cleaned), when it is known.
	Host string `json:"host,omitempty"`
	// Writers names, on a producers node, the source connectors that write into its topics (FlowWriters); absent when
	// none is known to, which is also what a Connect that was never read gives.
	Writers *FlowWriters `json:"writers,omitempty"`
	// Copies counts the partitions a group or member reads by copy.
	Copies *Copies `json:"copies,omitempty"`
	// LagBytes is Lag in bytes, an estimate (the lag of each pair times the mean size of its topic), and Behind how
	// old the oldest message not read can be, the worst of the pairs; both of a group node only.
	// LagBytes is absent when no mean size is known, LagBytesPartial saying that a pair that has a lag and no mean
	// size is not counted; Behind is absent where no pair says it (a date in the past).
	LagBytes        *float64 `json:"lag_bytes,omitempty"`
	LagBytesPartial bool     `json:"lag_bytes_partial,omitempty"`
	Behind          *Behind  `json:"behind,omitempty"`
	// LagUnknown says that no pair of a group node had its lag read (a share group): its Lag of 0 is not a lag.
	LagUnknown bool `json:"lag_unknown,omitempty"`
	// Share says that a group node is a share group: its members read the same partitions, each of them a share of
	// what the partition carries.
	Share bool `json:"share,omitempty"`
	// WorstTopic is, on a group node, the topic it reads that is in the worst state: bad, then warn, then the
	// longest delay (a delay that is not known is the longest), then the largest lag.
	WorstTopic string `json:"worst_topic,omitempty"`
	// GroupState is, on a group node (not a family of groups), the state of the group in Kafka as it was read, in its own word:
	// Stable, Reconciling, or a name that Koncierge does not list (the screen says it unknown and keeps the raw name in its bubble).
	GroupState string `json:"group_state,omitempty"`
	// LastWrite, LastWriteOpen, NeverWritten and MeanSize are, on a topic node and live only, what the list of the topics
	// says of the topic (the route fills them in): the date of its last write (at least since, when LastWriteOpen: the data
	// start after it), that nothing was ever written, and the mean size of a message in bytes.
	LastWrite     *int64 `json:"last_write,omitempty"`
	LastWriteOpen bool   `json:"last_write_open,omitempty"`
	NeverWritten  bool   `json:"never_written,omitempty"`
	MeanSize      *int64 `json:"mean_size,omitempty"`

	worst    *worstPair
	tally    tally
	bytes    bytesSum
	lagBytes bytesSum
	topicsOf []string // the topics whose lag a group node adds up
	// What the curves of the node are made of, when the flow was asked for them: the series (a topic, a partition, a pair of group and
	// topic) and the weight of each in the figure of the node (a share of the topic a broker leads, of a partition a member reads).
	prod, read map[string]float64
	// intake is the pairs whose topics' production a group node sets against what it reads (NodeSeries.Intake).
	intake                 map[string]float64
	held                   []HeldSeries // the partitions a member holds, for its curves
	unread                 int          // the pairs of a group node whose lag was not read
	ratePairs, rateUnknown int          // the pairs of a group node, and those whose rate was not measured
	consumed               float64      // what the groups read of a topic node, in msg/s
	lag                    float64      // the shares of lag of a member, of its partitions
	pair                   int          // the last pair counted in the tally, plus one
}

// Copies counts reads of partitions by the copy deduced for each (ReadCopy):
// the leader, the only copy of the reader's rack, or one of several there.
// CrossRack counts the reads of a reader of known rack from another rack.
// Deduced, never observed: the Admin API does not tell the copy read.
type Copies struct {
	Leader    int `json:"leader"`
	Rack      int `json:"rack"`
	RackAny   int `json:"rack_any"`
	CrossRack int `json:"cross_rack"`
	// UnknownRack counts the reads of a reader whose rack is not known: CrossRack then says nothing of them.
	UnknownRack int `json:"unknown_rack,omitempty"`
}

func (c *Copies) add(kind string, cross bool) {
	switch kind {
	case CopyRack:
		c.Rack++
	case CopyRackAny:
		c.RackAny++
	default:
		c.Leader++
	}
	if cross {
		c.CrossRack++
	}
}

func (c *Copies) merge(o *Copies) {
	if o != nil {
		c.Leader, c.Rack, c.RackAny, c.CrossRack = c.Leader+o.Leader, c.Rack+o.Rack, c.RackAny+o.RackAny, c.CrossRack+o.CrossRack
		c.UnknownRack += o.UnknownRack
	}
}

// FlowLink joins two nodes of neighbouring stages, its Kind says which. Its
// Rate is what is produced, or read, through it, added up, in msg/s.
type FlowLink struct {
	Source string  `json:"source"`
	Target string  `json:"target"`
	Kind   string  `json:"kind"`
	Rate   float64 `json:"rate"`
	// BytesRate is Rate in bytes/s, an estimate (the rate of each topic times its mean size), on a leader or a read link; absent when no
	// mean size is known. BytesPartial: a topic with a rate and no mean size is not counted.
	BytesRate    *float64 `json:"bytes_rate,omitempty"`
	BytesPartial bool     `json:"bytes_partial,omitempty"`
	// Approx says that Rate is an estimate: a share group has no commit, so what it reads is taken as what its
	// partitions produce.
	Approx bool     `json:"approx,omitempty"`
	Lag    int64    `json:"lag"`
	Delay  *float64 `json:"delay,omitempty"`
	// CatchUp is when what the link carries catches up, a read link only (see CatchUp).
	CatchUp *CatchUp `json:"catchup,omitempty"`
	State   string   `json:"state"`
	// Pairs counts the group and topic pairs, Trouble those in trouble, Bad those of them to treat.
	Pairs   int `json:"pairs"`
	Trouble int `json:"trouble"`
	Bad     int `json:"bad,omitempty"`
	// Even says, on a link of the physical view that leaves or reaches a broker, that Rate was shared evenly between the
	// partitions of a topic, which are not measured one by one (a date in the past, a value missing).
	Even bool `json:"even,omitempty"`
	// Topics names the topic nodes whose reads a read link carries, Copies
	// the partitions it may serve, by copy.
	Topics []string `json:"topics,omitempty"`
	Copies *Copies  `json:"copies,omitempty"`
	// Replica is what a replica link counts: its rate is deduced from the placement, never measured.
	Replica *ReplicaInfo `json:"replica,omitempty"`
	// Partitions numbers, on a leader link of the flow with paths, the partitions of the topic that the broker leads (see FlowPath).
	Partitions []int32 `json:"partitions,omitempty"`

	even   bool // shared evenly between partitions: no delay
	tally  tally
	bytes  bytesSum
	lag    float64
	pair   int
	topics map[string]bool
	// What a pair of the flow with paths says besides the read link it is (FlowPair).
	ratePartial, stopped bool
	behind               *Behind
}

// settle gives a read or member link its state, its delay and its catch-up from the pairs it has counted: the one reading of
// a pair that a link of the logical view and a pair of the flow with paths (FlowPair) both are.
func (l *FlowLink) settle() {
	l.Lag = int64(math.Round(l.lag))
	l.BytesRate, l.BytesPartial = l.bytes.value()
	if l.Kind == LinkRead || l.Kind == LinkMember {
		l.State, l.Pairs, l.Trouble, l.Bad = l.tally.state(), l.tally.pairs(), l.tally.trouble(), l.tally.bad
		// The link of a member, a broker or a partition whose pairs are shared evenly says no delay: it would
		// take the whole of them.
		if !l.even {
			l.Delay = l.tally.delay()
		}
		l.CatchUp = l.tally.cu.value(false)
	}
	if l.Kind == LinkRead {
		l.Topics = slices.Sorted(maps.Keys(l.topics))
	}
}

// FlowPair is, with paths, what a topic node is read by a consumer group node, as the read link of the logical view says it:
// one entry per pair of topic node and group node, whatever the middle stage. Topic and Group are node ids, folded as the
// nodes are.
type FlowPair struct {
	Topic string `json:"topic"`
	Group string `json:"group"`
	// Rate is what the group reads of the topic, in msg/s; RatePartial says that some pair has no measured rate (a floor);
	// Approx that it is what the partitions produce (a share group has no commit).
	Rate        float64 `json:"rate"`
	RatePartial bool    `json:"rate_partial,omitempty"`
	Approx      bool    `json:"approx,omitempty"`
	// Lag is what the pair has late, in messages; Delay the age in seconds of its oldest unread message, Behind the same with
	// its bounds (ms); both absent when not known.
	Lag    int64    `json:"lag"`
	Delay  *float64 `json:"delay,omitempty"`
	Behind *Behind  `json:"behind,omitempty"`
	// State is the color of the pair, as on the links; Stopped says that messages are left and that nobody reads them.
	State   string `json:"state,omitempty"`
	Stopped bool   `json:"stopped,omitempty"`
}

// FlowPath is one chain of the physical view, from a topic node through the middle stage to a consumer and its consumer
// group: what that chain carries of the readings. The paths that go through one read link add up to its rate and lag, the
// ones that end in one member to the link of that member: they are counted with the links, not again.
type FlowPath struct {
	// Topic, Place, Member and Group are node ids; Place is a rack or a broker, as the middle stage is. Member is absent when no
	// member holds the partitions, and when the members are not given (they are not, past maxPathMembers).
	Topic  string `json:"topic"`
	Place  string `json:"place"`
	Member string `json:"member,omitempty"`
	Group  string `json:"group"`
	// Rate is what the chain reads, in msg/s; Lag what it has late, in messages (a share of the lag of each pair, rounded).
	Rate float64 `json:"rate"`
	Lag  int64   `json:"lag"`
	// BytesRate and BytesPartial are those of a link.
	BytesRate    *float64 `json:"bytes_rate,omitempty"`
	BytesPartial bool     `json:"bytes_partial,omitempty"`
	// Approx and Even say the same as on the links: Rate is that of what the partitions produce (a share group), or was shared
	// evenly between partitions that are not all measured.
	Approx bool `json:"approx,omitempty"`
	Even   bool `json:"even,omitempty"`
	// Partitions numbers the partitions of the topic that the chain reads, the smallest first: of a topic alone, and only while the
	// flow holds few enough of them (maxPathPartitions); past it no chain and no link gives them.
	Partitions []int32 `json:"partitions,omitempty"`
}

// maxPathPartitions is how many partitions a flow with paths numbers: past it, none.
const maxPathPartitions = 240

// maxPathMembers is how many members a flow with paths gives: past it, none, and the paths end at the consumer group.
const maxPathMembers = 60

type pathKey struct{ topic, place, member, group string }

// pathAcc is what a chain adds up before it is rounded.
type pathAcc struct {
	rate, lag    float64
	approx, even bool
	parts        []int32
	bytes        bytesSum
}

func (a *pathAcc) add(rate, lag float64, approx, even bool) {
	a.rate += rate
	a.lag += lag
	a.approx = a.approx || approx
	a.even = a.even || even
}

// merge is add for what another chain has added up, its bytes included.
func (a *pathAcc) merge(o *pathAcc) {
	a.add(o.rate, o.lag, o.approx, o.even)
	a.bytes.merge(o.bytes)
}

// PathMembers says whether the members of the groups of the flow asked are few enough (maxPathMembers) to be given with its
// paths. It counts the members that the flow keeps once reduced by the names, the text and the members asked, and leaves out
// only the other filters (the brokers, the trouble), so it may say no for a flow that they would have brought under the limit,
// never yes for one above. Q.Writers must be given before, as the text may name a connector.
func PathMembers(in Input, f *model.Families, q FlowQuery) bool {
	only := map[string]bool{}
	for _, name := range q.Topics {
		only[name] = true
	}
	var words []string
	var kept memberFilter
	if strings.TrimSpace(q.Search) != "" {
		s := ReadSearch(in, f, q.Writers, q.Search)
		if s.emptyFlow {
			return true
		}
		words = s.words
		if s.memberSet != nil {
			kept = memberFilter(s.memberSet)
		}
		if s.topicSet != nil {
			if len(only) > 0 {
				maps.DeleteFunc(only, func(k string, _ bool) bool { return !s.topicSet[k] })
				if len(only) == 0 {
					return true
				}
			} else {
				only = s.topicSet
			}
		}
	}
	kept = kept.asked(q.Member)
	seen := map[string]bool{}
	total := 0
	for _, g := range in.Lags {
		switch {
		case seen[g.Group],
			q.Family != "" && f.Topic(g.Topic) != q.Family,
			q.Topic != "" && g.Topic != q.Topic,
			q.Group != "" && g.Group != q.Group,
			q.GroupFamily != "" && f.Group(g.Group) != q.GroupFamily,
			len(only) > 0 && !only[g.Topic],
			!answersWords(words, g.Topic, f.Topic(g.Topic), g.Group, f.Group(g.Group)):
			continue
		}
		seen[g.Group] = true
		if state := in.Topology.Group(g.Group); state != nil {
			if total += kept.count(state); total > maxPathMembers {
				return false
			}
		}
	}
	return true
}

// answersWords says whether every word is in one of the texts, whatever the case.
func answersWords(words []string, texts ...string) bool {
	for _, w := range words {
		if !slices.ContainsFunc(texts, func(t string) bool { return strings.Contains(strings.ToLower(t), w) }) {
			return false
		}
	}
	return true
}

// FlowReads counts the readings judged, one per group and topic: all of them, those late, those of them to treat.
type FlowReads struct {
	Total int `json:"total"`
	Late  int `json:"late"`
	Bad   int `json:"bad"`
	// Unjudged counts the readings that are not judged and are not those of a group known to be stopped.
	Unjudged int `json:"unjudged,omitempty"`
}

// FlowWhole counts the whole cluster, whatever the zoom and the filters: families and topics without the internal ones
// and those whose name starts with "_",
// brokers with the lost ones.
type FlowWhole struct {
	Families int `json:"families"`
	Topics   int `json:"topics"`
	// Technical counts, among Topics, those of Kafka Streams, Connect and the like (Technical): the drawing keeps them, the
	// figures say them apart.
	Technical int `json:"technical"`
	Brokers   int `json:"brokers"`
}

// Flow is the view from the producers to the groups at one level of zoom.
type Flow struct {
	Level string `json:"level"`
	Name  string `json:"name,omitempty"`
	View  string `json:"view"`
	// Producers holds one node per topic node, the same order; a single one, to Scope, when a family is zoomed.
	Producers []FlowNode `json:"producers"`
	// ProducersTotal counts the distinct producers of the nodes counted: one that writes to several of them counts once, so it is
	// at most the sum of their counts, and a minimum as soon as a node is Uncounted.
	ProducersTotal int `json:"producers_total"`
	// Scope is the family zoomed, alone, between the producers and its topics; empty at the other levels.
	Scope  []FlowNode `json:"scope"`
	Topics []FlowNode `json:"topics"`
	// Brokers are the middle stage: in the physical view racks at the level of the cluster and brokers below, in the
	// logical view the partitions of the topic zoomed (the 30 busiest, the others folded), and none elsewhere.
	Brokers []FlowNode `json:"brokers"`
	// Members are the members of the groups, when Members of FlowQuery asks; a node of Count 0 stands for what no
	// member of a group holds.
	Members []FlowNode `json:"members"`
	// Groups are the groups, or their families at the level of the cluster.
	Groups []FlowNode `json:"groups"`
	Links  []FlowLink `json:"links"`
	// Paths is, with FlowQuery.Paths in the physical view, the chains of the readings (FlowPath), in the order of their ids.
	Paths []FlowPath `json:"paths,omitempty"`
	// Pairs is, with FlowQuery.Paths, what each topic node is read by each consumer group node (FlowPair), in the order of their ids.
	Pairs []FlowPair `json:"pairs,omitempty"`
	// Search is how the text of the filter was understood, with Paths (FlowSearch); absent without text.
	Search *FlowSearch `json:"search,omitempty"`
	// The totals count the whole scope, folded nodes included; the consumers
	// are the members counted, a stopped group having none. The topics are
	// counted without the technical ones (a leading "_") that the physical view draws.
	TopicsTotal    int `json:"topics_total"`
	BrokersTotal   int `json:"brokers_total"`
	GroupsTotal    int `json:"groups_total"`
	ConsumersTotal int `json:"consumers_total,omitempty"`
	// StoppedGroups counts the groups of the scope that are stopped (FlowNode.Stopped), folded ones included.
	StoppedGroups int       `json:"stopped_groups,omitempty"`
	Whole         FlowWhole `json:"whole"`
	// NoReaderUnknown says that the topics nobody reads are not known (FlowQuery.NoReader nil): their counts and rates
	// are then absent, which is not 0.
	NoReaderUnknown bool `json:"no_reader_unknown,omitempty"`
	// GroupsBy is how the groups are gathered, when the flow was asked to choose.
	GroupsBy string `json:"groups_by,omitempty"`
	// BrokerLoad and BrokerMedian are, in the physical view, what each broker carries and the median they are set against.
	BrokerLoad   []BrokerLoad `json:"broker_load,omitempty"`
	BrokerMedian *float64     `json:"broker_median,omitempty"`
	// Reads is counted before any folding.
	Reads FlowReads `json:"reads"`
	// Replication is what the followers copy from the leaders of the scope; reduced to brokers, what those brokers copy.
	Replication float64 `json:"replication"`
	// AskedRack and AskedHost are the rack and the machine whose brokers are exactly the several asked (FlowQuery.Broker); "" otherwise.
	AskedRack string `json:"asked_rack,omitempty"`
	AskedHost string `json:"asked_host,omitempty"`
	// Unreduced is, for a flow reduced to brokers, the same flow without that reduction: the head of the screen speaks of it.
	// Its brokers and members are left out.
	Unreduced *Flow `json:"unreduced,omitempty"`
	// RackAware says that a broker lets a consumer read a copy of its rack.
	RackAware bool `json:"rack_aware"`
	// Copies counts the reads of the scope by deduced copy.
	Copies Copies `json:"copies"`

	behind map[string][]string // the topics behind each topic node shown
	parts  map[string]int      // and their partitions
	// activity is the rate of each series that the curves of the nodes are made of, to keep the busiest of a node that has too many.
	activity map[string]float64
	// folded are the ids of the nodes that went into "others", and pairs what each group node reads of each topic node, in msg/s,
	// whatever the view: what CompareFlows sets against the same of another flow.
	folded map[string]bool
	pairs  map[flowLinkKey]float64
}

// MaxGroupsOneByOne is up to how many consumer groups a flow that chooses (GroupsBy) draws them one by one.
const MaxGroupsOneByOne = 60

// maxPathGroups is the same for a flow with paths: the drawing from end to end has one column for them, that must hold in the screen.
const maxPathGroups = 14

// How the groups of a flow are gathered (FlowQuery.GroupsBy), and what stands in its middle (FlowQuery.Middle).
const (
	GroupsByGroup  = "group"
	GroupsByFamily = "family"
	MiddleRacks    = "racks" // the racks, under a zoom too
	MiddleNone     = "none"  // no partitions of the topic zoomed
)

// GroupsBy chooses how a flow gathers its groups: one by one under a zoom or up to MaxGroupsOneByOne of them, else by
// family. It counts the groups of in before any filter: decided once, so that two flows compared have the same nodes.
func GroupsBy(in Input, q FlowQuery) string {
	if q.Family != "" || q.Topic != "" || q.Group != "" || q.GroupFamily != "" {
		return GroupsByGroup
	}
	groups := map[string]bool{}
	for _, g := range in.Lags {
		groups[g.Group] = true
	}
	most := MaxGroupsOneByOne
	if q.Paths {
		most = maxPathGroups
	}
	if len(groups) > most {
		return GroupsByFamily
	}
	return GroupsByGroup
}

// FlowQuery picks the level: nothing for the cluster, by families unless Level
// says topics, or one name; the view; the members of the groups, shown or not;
// and a text that narrows what is shown.
type FlowQuery struct {
	// Topic with Group is the reading of the topic by that group alone: its partitions, and the members of the group that hold them.
	Family, Topic, Group, GroupFamily string
	Level, View, Search               string
	// GroupsBy gathers the groups whatever the level (GroupsByGroup or GroupsByFamily, see GroupsBy); empty, they are by
	// family at the level of the cluster by families only.
	GroupsBy string
	Middle   string // MiddleRacks, MiddleNone or empty
	People   bool   // the members named on the group nodes
	// Keep is the ids of nodes that are never folded.
	Keep []string
	// Topics limits the flow to these topics and their readers; a non-empty list forces the level of the topics. Unknown names are ignored.
	Topics  []string
	Members bool
	// Paths adds Flow.Paths to a flow of the physical view: how much each chain of topic, rack or broker, member and
	// consumer group carries, counted where the read links are.
	Paths bool
	// crossed and unbrokered are for the flow that BuildFlow builds again without the brokers asked (Unreduced): every name given
	// still narrows it as with Paths, and the places of the text are not applied.
	crossed, unbrokered bool
	// Member reduces the physical flow to what these members of consumer groups hold ("consumer group/member id"): only the
	// partitions they hold, and the reads of those; the rates of the topics, brokers and producers are those of these partitions.
	Member []string
	// Writers are the source connectors that write into each topic (FlowWriter), by topic: what a word of Search that names a
	// connector keeps.
	Writers map[string][]FlowWriter
	// AskNoReader says that the flow is one that tells of the topics nobody reads: only then is it said unknown.
	AskNoReader bool
	// NoReader is the topics holding data that no group reads (NoReaderTopics), counted on the nodes; nil when that is
	// not known.
	NoReader map[string]bool
	// Unread keeps only the topics of NoReader, with their producers and the brokers that lead them: nobody reads them, so no
	// consumer nor consumer group is left. Not known, nothing is left.
	Unread bool
	// Replication adds the links of replication (LinkReplica) to the physical view: by rack at the level of the cluster, else by
	// broker.
	// Broker (an id, or several separated by commas), in the physical view, keeps what those brokers have to do with: the topics it leads or serves a read of, the
	// groups and members that read from it, its links, and the brokers at the other end of a link of replication. Its figures are
	// those of the whole flow; those of the other brokers count the topics it holds only.
	Replication bool
	Broker      string
	// BrokerTopics are drawn with Broker as its own, with all their readers, whatever it does with them here: a comparison gives
	// both sides the topics that the broker leads at either date.
	BrokerTopics map[string]bool
	// Trouble keeps the pairs that are judged warn or bad (an abandoned group is not judged, so it stays out), with
	// their topics and producers: the topics nobody reads in trouble are not drawn. The totals count what is kept.
	Trouble bool
	// Series asks the flow to note what the curves of its nodes are made of (Flow.Series).
	Series bool
	// PartRate gives the rate measured of a partition, in msg/s, when it is known (live, or from its series): the
	// partitions of the topic zoomed, and in the physical view the leaders of each topic, share its rate in these
	// proportions, evenly when any is missing (FlowNode.Even, FlowLink.Even).
	PartRate func(topic string, partition int32) (float64, bool)
	// LagOf and ReadOf give what a group has late on a partition, in messages, and reads of it, in msg/s (live only):
	// the members and the partitions drawn take the lag and the reading of their pair in these proportions, evenly
	// when any is missing (see FlowNode.Even). ReadOf then wins over PartRate for what is read, in the physical view
	// with or without LagOf.
	LagOf  func(group, topic string, partition int32) (int64, bool)
	ReadOf func(group, topic string, partition int32) (float64, bool)
	// BehindOf gives the estimated age, in ms, of the oldest message a group has not read on a partition, 0 when
	// nothing waits and not ok when it is not dated: with LagOf and ReadOf, a member and its links are judged on the
	// oldest of their partitions.
	BehindOf func(group, topic string, partition int32) (int64, bool)
	// Leader gives the member id of the leader of a group (classic protocol), "" when it is not known: the member nodes mark it.
	Leader func(group string) string

	countTopics bool // only the number of topics of the flow is wanted (Flow.TopicsTotal), for the level auto
}

// flowBuilds counts the flows built to the end, for the tests: the level auto must cost no more than the level it picks.
var flowBuilds atomic.Int64

// ReplicaInfo counts what a replica link carries: the copies, those out of the ISR, those whose topic has no known rate.
type ReplicaInfo struct {
	Partitions int `json:"partitions"`
	OutOfSync  int `json:"out_of_sync,omitempty"`
	Unmeasured int `json:"unmeasured,omitempty"`
}

type flowLinkKey struct{ source, target string }

// ReadCopy deduces the copies a reader of rack may read a partition from, and
// which copy that is, as RackAwareReplicaSelector.select of Kafka 3.9 chooses:
// without the selector on the leader, without a rack, or without a copy in
// that rack, the leader; the leader when it is in that rack; otherwise the copy
// of the rack, or the most caught-up of several, which Koncierge cannot tell.
// Kafka keeps the copies that hold the offset fetched; the ISR, without the
// offline copies, stands for them here. Deduced, never observed: only the
// consumer is told, in its answers to Fetch.
func ReadCopy(p *source.Partition, rack string, aware bool, rackOf map[int32]string) ([]int32, string) {
	leader := []int32{p.Leader}
	if !aware || rack == "" || rackOf[p.Leader] == rack {
		return leader, CopyLeader
	}
	var near []int32
	for _, r := range p.ISR {
		if r != p.Leader && rackOf[r] == rack && !slices.Contains(p.Offline, r) {
			near = append(near, r)
		}
	}
	switch len(near) {
	case 0:
		return leader, CopyLeader
	case 1:
		return near, CopyRack
	}
	return near, CopyRackAny
}

// brokerIndex is the rack of each broker and whether it lets consumers read a
// copy of their rack.
type brokerIndex struct {
	rack  map[int32]string
	aware map[int32]bool
}

func newBrokerIndex(in Input) brokerIndex {
	ix := brokerIndex{rack: map[int32]string{}, aware: map[int32]bool{}}
	for id, b := range in.Known {
		ix.rack[id] = b.Rack
	}
	for _, b := range in.Topology.Brokers {
		ix.rack[b.ID] = b.Rack
		if strings.TrimSpace(b.Config["replica.selector.class"]) == source.RackAwareSelector {
			ix.aware[b.ID] = true
		}
	}
	return ix
}

// owners maps the partitions of topic to the members of g that hold them: one for a group that assigns its
// partitions, several for a share group, whose members read the same partition.
func owners(g *source.Group, topic string) map[int32][]int {
	if g == nil {
		return nil
	}
	var out map[int32][]int
	for i := range g.Members {
		for _, p := range g.Members[i].Assigned[topic] {
			if out == nil {
				out = map[int32][]int{}
			}
			out[p] = append(out[p], i)
		}
	}
	return out
}

// online counts the partitions of a topic that have a leader.
func online(tp *source.Topic) int {
	n := 0
	for i := range tp.Partitions {
		if tp.Partitions[i].Leader >= 0 {
			n++
		}
	}
	return n
}

// maxAssigned bounds the partitions a member node lists.
const maxAssigned = 12

// BuildFlow gathers a level of zoom of the flow, from the producers to the
// groups. What is produced into a topic goes to the leaders of its
// partitions; what a group reads of it comes from the copy deduced for each
// partition (ReadCopy); both are shared evenly between the partitions that
// have a leader, the rates being known by topic. The columns are the producers,
// the family zoomed (Scope), the topics, the middle stage (the brokers of the
// physical view), the members (when q.Members asks) and the groups; the stage
// that a view or a level does not draw is empty, and the links join the
// neighbouring stages that are drawn. A search keeps the pairs whose topic or
// group answers it, by name or by family, and the topics that answer it. The
// internal topics are left out: nobody reads a flow to see the broker's own
// bookkeeping.
func BuildFlow(in Input, f *model.Families, q FlowQuery) Flow {
	if q.Level == LevelAuto {
		// The topics of the scope are counted, not drawn: nothing past the filters is built to know which level fits.
		probe := q
		probe.Level, probe.Series, probe.Members, probe.countTopics = LevelTopics, false, false, true
		q.Level = LevelFamilies
		if BuildFlow(in, f, probe).TopicsTotal <= autoTopics {
			q.Level = LevelTopics
		}
	}
	out := Flow{Level: LevelFamilies, View: ViewLogical, Scope: []FlowNode{}, Brokers: []FlowNode{}, Members: []FlowNode{}, behind: map[string][]string{}, parts: map[string]int{}, activity: map[string]float64{}, pairs: map[flowLinkKey]float64{}}
	physical := q.View == ViewPhysical
	if physical {
		out.View = ViewPhysical
	}
	// The words of the text that name a topic or a consumer group. With paths the others are a place, a consumer or a
	// connector (ReadSearch), which reduce the flow to brokers, to members and to topics.
	words := strings.Fields(strings.ToLower(q.Search))
	cross := q.Paths || q.crossed
	none := false // a text that leaves nothing
	var onlyMembers memberFilter
	var connected map[string]bool
	if physical && cross && strings.TrimSpace(q.Search) != "" {
		s := ReadSearch(in, f, q.Writers, q.Search)
		out.Search, words, none, connected = &s, s.words, s.emptyFlow, s.topicSet
		if s.brokerSet != nil && !q.unbrokered {
			ids := s.brokerSet
			if q.Broker != "" {
				ids = map[int32]bool{}
				for id := range brokerIDs(q.Broker) {
					ids[id] = s.brokerSet[id]
				}
				maps.DeleteFunc(ids, func(_ int32, ok bool) bool { return !ok })
			}
			list := []string{}
			for _, id := range slices.Sorted(maps.Keys(ids)) {
				list = append(list, strconv.Itoa(int(id)))
			}
			none = none || len(list) == 0
			q.Broker = strings.Join(list, ",")
		}
		if s.memberSet != nil {
			onlyMembers = memberFilter(s.memberSet)
		}
	}
	if physical {
		onlyMembers = onlyMembers.asked(q.Member)
	}
	memberOnly := onlyMembers != nil
	limit := maxFamilies
	// With paths every name given narrows the flow, and the level is that of the most precise: a topic before its family, a
	// consumer group before its family.
	switch {
	case q.Family != "" && !cross:
		out.Level, out.Name, limit = LevelFamily, q.Family, maxNodes
	case q.Topic != "":
		out.Level, out.Name, limit = LevelTopic, q.Topic, maxNodes
	case q.Group != "":
		out.Level, out.Name, limit = LevelGroup, q.Group, maxNodes
	case q.Family != "":
		out.Level, out.Name, limit = LevelFamily, q.Family, maxNodes
	case q.GroupFamily != "":
		out.Level, out.Name, limit = LevelGroupFamily, q.GroupFamily, maxNodes
	case q.Level == LevelTopics || len(q.Topics) > 0:
		out.Level, limit = LevelTopics, maxNodes
	}
	out.GroupsBy = q.GroupsBy
	only := map[string]bool{}
	for _, name := range q.Topics {
		only[name] = true
	}
	if connected != nil {
		if len(only) > 0 {
			maps.DeleteFunc(only, func(k string, _ bool) bool { return !connected[k] })
			none = none || len(only) == 0
		} else {
			only = connected
		}
	}
	// The partitions that the members kept hold, by topic: what the topics, the brokers and the reads count.
	reduced := map[string]map[int32]bool{}
	if memberOnly {
		for i := range in.Topology.Groups {
			g := &in.Topology.Groups[i]
			for j := range g.Members {
				if !onlyMembers[g.Name+"/"+g.Members[j].ID] {
					continue
				}
				for topic, ps := range g.Members[j].Assigned {
					if reduced[topic] == nil {
						reduced[topic] = map[int32]bool{}
					}
					for _, p := range ps {
						reduced[topic][p] = true
					}
				}
			}
		}
	}
	// The cluster shows its brokers by rack, and its groups by family unless it is seen by topics.
	families := out.Level == LevelFamilies
	// In the physical view, asking for some brokers puts the middle stage at the level of the brokers (the fiche of a broker, S-3).
	byBroker := physical && q.Broker != ""
	cluster := (families || out.Level == LevelTopics || q.Middle == MiddleRacks) && !byBroker
	asked := brokerIDs(q.Broker)
	isAsked := func(id int32) bool { return asked[id] }
	selves := map[string]bool{} // the keys of the nodes of the brokers asked
	for id := range asked {
		selves["b:"+strconv.Itoa(int(id))] = true
	}
	shown := map[string]bool{} // with byBroker, the topics that they lead or serve a read of
	groupFamilies, groupLimit := families, limit
	switch q.GroupsBy {
	case GroupsByGroup:
		groupFamilies, groupLimit = false, maxNodes
	case GroupsByFamily:
		groupFamilies, groupLimit = true, maxFamilies
	}
	topicKey := func(name string) (string, string, string) {
		if families {
			fam := f.Topic(name)
			return "f:" + fam, NodeFamily, fam
		}
		return "t:" + name, NodeTopic, name
	}
	groupKey := func(name string) (string, string, string) {
		if groupFamilies {
			fam := f.Group(name)
			return "gf:" + fam, NodeGroupFamily, fam
		}
		return "g:" + name, NodeGroup, name
	}
	ix := newBrokerIndex(in)
	out.RackAware = len(ix.aware) > 0
	brokerKey := func(id int32) (string, string, string) {
		if cluster {
			return "r:" + ix.rack[id], NodeRack, ix.rack[id]
		}
		name := strconv.Itoa(int(id))
		return "b:" + name, NodeBroker, name
	}
	// Every word of the text is in one of the names and families given: a pair of topic and consumer group answers when its
	// four say all the words together.
	answers := func(texts ...string) bool { return answersWords(words, texts...) }

	out.NoReaderUnknown = q.AskNoReader && q.NoReader == nil
	wholeFamilies := map[string]bool{}
	// A topic with a leading "_" is in the physical view for what it weighs on the brokers: it is neither one of the topics
	// counted, as on the other axes, nor one that nobody reads, unless its name was asked for.
	apart := func(name string) bool {
		return strings.HasPrefix(name, "_") && q.Search == "" && q.Topic != name && q.Family != f.Topic(name)
	}
	// The topics of the zoom, and its pairs that the search keeps.
	scope := map[string]*source.Topic{}
	hit := map[string]bool{}
	for i := range in.Topology.Topics {
		tp := &in.Topology.Topics[i]
		if tp.Internal {
			continue
		}
		// A leading "_" is a technical topic: no part of the logical flow, nor of the chains from end to end, unless it is the one zoomed.
		technical := strings.HasPrefix(tp.Name, "_")
		if !technical {
			out.Whole.Topics++
			wholeFamilies[f.Topic(tp.Name)] = true
			if Technical(tp, in.Declared) {
				out.Whole.Technical++
			}
		} else if (q.View != ViewPhysical || cross) && !(out.Level == LevelTopic && tp.Name == q.Topic) {
			continue
		}
		switch out.Level {
		case LevelFamily:
			if f.Topic(tp.Name) != q.Family {
				continue
			}
		case LevelTopic:
			if tp.Name != q.Topic {
				continue
			}
		}
		if cross && (q.Family != "" && f.Topic(tp.Name) != q.Family || q.Topic != "" && tp.Name != q.Topic) {
			continue
		}
		if len(only) > 0 && !only[tp.Name] || q.Unread && (!q.NoReader[tp.Name] || apart(tp.Name)) {
			continue
		}
		if byBroker {
			holds := q.BrokerTopics[tp.Name]
			if holds {
				shown[tp.Name] = true
			}
			for j := range tp.Partitions {
				holds = holds || slices.ContainsFunc(tp.Partitions[j].Replicas, isAsked)
				if isAsked(tp.Partitions[j].Leader) {
					holds, shown[tp.Name] = true, true
				}
			}
			if !holds {
				continue
			}
		}
		if none || memberOnly && reduced[tp.Name] == nil {
			continue
		}
		scope[tp.Name] = tp
		hit[tp.Name] = answers(tp.Name, f.Topic(tp.Name))
	}
	out.Whole.Families = len(wholeFamilies)
	var pairs []GroupLag
	var fromHere []bool // by pair: it reads from the broker asked, always without one
	read := map[string]bool{}
	for _, g := range in.Lags {
		// A topic zoomed with a group named is the reading of the topic by that group alone (the crossing of the two).
		if scope[g.Topic] == nil || ((out.Level == LevelGroup || out.Level == LevelTopic || cross) && q.Group != "" && g.Group != q.Group) ||
			((out.Level == LevelGroupFamily || cross && q.GroupFamily != "") && f.Group(g.Group) != q.GroupFamily) ||
			!answers(g.Topic, f.Topic(g.Topic), g.Group, f.Group(g.Group)) {
			continue
		}
		if memberOnly && onlyMembers.held(in.Topology.Group(g.Group), g.Topic) == nil {
			continue
		}
		if q.Trouble {
			if _, st := judge(g, in.reads(g.Group)); st != StateWarn && st != StateBad {
				continue
			}
		}
		here := !byBroker || q.BrokerTopics[g.Topic] || readsFrom(scope[g.Topic], in.Topology.Group(g.Group), asked, ix)
		if byBroker && here {
			shown[g.Topic] = true
		}
		pairs, fromHere = append(pairs, g), append(fromHere, here)
		read[g.Topic] = true
	}
	if q.Trouble {
		// A topic that answers the search is drawn for its readers in trouble only.
		clear(hit)
	}
	// Zoomed on groups, the topics they read; otherwise those that answer the
	// search, and those that the groups which answer it read.
	byGroups := out.Level == LevelGroup || out.Level == LevelGroupFamily
	if q.countTopics {
		n := 0
		for i := range in.Topology.Topics {
			name := in.Topology.Topics[i].Name
			if scope[name] != nil && !apart(name) && (byGroups && read[name] || !byGroups && (hit[name] || read[name])) && (!byBroker || shown[name]) {
				n++
			}
		}
		return Flow{TopicsTotal: n}
	}
	flowBuilds.Add(1)
	// The partitions are the middle stage of the logical view zoomed on a topic. They share what the topic
	// produces and what its groups read by their measured rates (q.PartRate), evenly without them; so do the leaders
	// of the physical view.
	partitions := !physical && out.Level == LevelTopic && q.Middle != MiddleNone
	fractions := map[string]topicShares{}
	fractionsOf := func(tp *source.Topic) topicShares {
		s, ok := fractions[tp.Name]
		if !ok {
			s = sharesOf(tp, in.Rates[tp.Name], q.PartRate)
			fractions[tp.Name] = s
		}
		return s
	}

	topics, brokers, groups, members, parts := map[string]*FlowNode{}, map[string]*FlowNode{}, map[string]*FlowNode{}, map[string]*FlowNode{}, map[string]*FlowNode{}
	// A family zoomed is a node of its own before its topics, which the producers write to.
	var family *FlowNode
	if out.Level == LevelFamily {
		family = &FlowNode{ID: "f:" + q.Family, Kind: NodeFamily, Name: q.Family}
	}
	replication, evenCopies := map[string]float64{}, map[string]bool{}
	links := map[flowLinkKey]*FlowLink{}
	link := func(source, target, kind string) *FlowLink {
		l := links[flowLinkKey{source, target}]
		if l == nil {
			l = &FlowLink{Source: source, Target: target, Kind: kind}
			links[flowLinkKey{source, target}] = l
		}
		return l
	}
	// The brokers are always counted, for the totals, the replication and the copies read; they are drawn in the
	// physical view only.
	broker := func(id int32) (string, *FlowNode) {
		key, kind, name := brokerKey(id)
		n := brokers[key]
		if n == nil {
			n = &FlowNode{ID: key, Kind: kind, Name: name}
			brokers[key] = n
		}
		return key, n
	}
	var loads brokerLoads // the physical view only says them
	if physical {
		loads = newBrokerLoads(in)
		out.Whole.Brokers = len(loads)
	} else {
		out.Whole.Brokers = countBrokers(in)
	}
	counted := map[int32]bool{}
	technicals := 0                // drawn without being one of the topics counted
	var replicated []*source.Topic // the topics of the flow, for the links of replication
	for i := range in.Topology.Topics {
		tp := &in.Topology.Topics[i]
		if scope[tp.Name] == nil || (byGroups && !read[tp.Name]) || (!byGroups && !hit[tp.Name] && !read[tp.Name]) {
			continue
		}
		replicated = append(replicated, tp)
		key, kind, name := topicKey(tp.Name)
		// A topic that the brokers asked only copy counts in what it replicates, not on the drawing.
		drawn := !byBroker || shown[tp.Name]
		n := topics[key]
		if n == nil && drawn {
			n = &FlowNode{ID: key, Kind: kind, Name: name}
			if q.Paths && kind == NodeTopic {
				n.Family = f.Topic(tp.Name)
			}
			topics[key] = n
		}
		technical := apart(tp.Name)
		if technical && drawn {
			technicals++
		}
		rate, measured := in.topicRate(tp.Name)
		// Reduced to members, the topic is what the partitions they hold carry; the brokers share the whole rate as before.
		full, keep, nparts := rate, reduced[tp.Name], len(tp.Partitions)
		if memberOnly {
			shares := fractionsOf(tp)
			rate, nparts = 0, len(keep)
			for j := range tp.Partitions {
				if p := &tp.Partitions[j]; keep[p.ID] && p.Leader >= 0 {
					rate += full * shares.frac[j]
				}
			}
		}
		for _, a := range []*FlowNode{n, family} {
			if a != nil && drawn {
				a.Count++
				a.Partitions += nparts
				if q.NoReader[tp.Name] && !technical {
					a.NoReader++
					a.NoReaderRate += rate
				}
				a.Rate += rate
				a.RatePartial = a.RatePartial || !measured
				a.bytes.addMeasured(&in, tp.Name, rate, measured)
				if q.Series {
					a.addProd(tp.Name, 1)
				}
			}
		}
		if q.Series {
			out.activity[tp.Name] = rate
		}
		// The producers of a family zoomed are asked for the family, not for each of its topics.
		behind := key
		if family != nil {
			behind = family.ID
		}
		if drawn {
			if family != nil {
				link(family.ID, key, LinkContains).Rate += rate
			}
			out.behind[behind] = append(out.behind[behind], tp.Name)
			out.parts[behind] += nparts
		}
		rate = full
		live := online(tp)
		if live == 0 {
			continue
		}
		even := topicShares{}
		if partitions || physical {
			even = fractionsOf(tp)
		}
		frac := even.frac
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			if p.Leader < 0 || memberOnly && !keep[p.ID] {
				continue
			}
			if partitions {
				pk := partitionKey(tp.Name, p.ID)
				parts[pk] = &FlowNode{ID: pk, Kind: NodePartition, Name: strconv.Itoa(int(p.ID)), Count: 1, Partitions: 1, Rate: rate * frac[j]}
				if q.Series {
					parts[pk].addProd(source.PartitionKey(tp.Name, p.ID), 1)
				}
				link(key, pk, LinkPartition).Rate += rate * frac[j]
			}
			share, part := rate/float64(live), 1/float64(live)
			if physical && !even.even {
				share, part = rate*frac[j], frac[j]
			}
			bk, b := broker(p.Leader)
			b.Rate += share
			b.Even = b.Even || physical && even.even
			b.Partitions++
			if physical {
				loads.at(p.Leader).Rate += share
				loads.at(p.Leader).bytes.addMeasured(&in, tp.Name, share, measured)
				loads.at(p.Leader).Partitions++
				loads.at(p.Leader).lacks(!measured)
			}
			if !counted[p.Leader] {
				counted[p.Leader] = true
				b.Count++
			}
			if physical {
				l := link(key, bk, LinkLeader)
				l.Rate += share
				l.bytes.addMeasured(&in, tp.Name, share, measured)
				if q.Paths {
					l.Partitions = append(l.Partitions, p.ID)
				}
				l.Even = l.Even || even.even
				if q.Series {
					b.addProd(tp.Name, part) // the share of the topic that it leads
				}
			}
			for _, r := range p.Replicas {
				if r != p.Leader && !slices.Contains(p.Offline, r) {
					fk, _, _ := brokerKey(r)
					replication[fk] += share
					if physical {
						if even.even {
							evenCopies[fk] = true
						}
						loads.at(r).Replication += share
						loads.at(r).copyBytes.addMeasured(&in, tp.Name, share, measured)
						loads.at(r).lacks(!measured)
					}
					out.Replication += share
				}
			}
		}
	}

	groupSeen := map[string]map[string]bool{}
	readers := map[string]map[string]bool{}
	seenGroups := map[string]bool{}
	left := map[string]bool{}         // the groups that have messages left on a pair of the flow
	var lags, reads, mreads []float64 // what each partition of a pair has late and reads, reused from pair to pair
	var ages []int64                  // and the age of its oldest unread message, ms, 0 when nothing waits or it is not dated
	var pre partMeasure               // the same, measured for a reduction to consumers before the pair is shared
	// What a member or a link takes of a pair measured partition by partition, judged after its last partition.
	type portion struct {
		lag, rate float64
		age       int64
	}
	taken := map[*tally]*portion{}
	// The leader is asked once per group: a source may rebuild the whole membership to answer.
	leaderOf := map[string]string{}
	leads := func(group, member string) bool {
		if q.Leader == nil {
			return false
		}
		id, asked := leaderOf[group]
		if !asked {
			id = q.Leader(group)
			leaderOf[group] = id
		}
		return id == member
	}
	// Only a flow that draws members or partitions shares a pair between nodes.
	split := physical || partitions || q.Members
	var judged tally
	unjudged := 0
	// The chains: those of the pair in hand by its read link, added to the chains of the flow when the pair is done.
	paths := physical && q.Paths
	pairPaths, pathSums := map[flowLinkKey]*pathAcc{}, map[pathKey]*pathAcc{}
	pairLinks := map[flowLinkKey]*FlowLink{} // the read links of the logical view, of each pair of nodes, not drawn
	for i, g := range pairs {
		// Reduced to brokers, a topic that they only copy gives nothing, to the node of its family either.
		if byBroker && !shown[g.Topic] {
			continue
		}
		tp := scope[g.Topic]
		state := in.Topology.Group(g.Group)
		// Reduced to members, the pair is what the partitions they hold carry of it; full keeps the whole for the sharing
		// between its partitions.
		full := g
		var kept map[int32]bool
		premeasured := false
		if memberOnly {
			kept = onlyMembers.held(state, g.Topic)
			held, live := 0, online(tp)
			for _, p := range tp.Partitions {
				if p.Leader >= 0 && kept[p.ID] {
					held++
				}
			}
			if live > 0 {
				// What the partitions kept have late and read is what they have in the whole flow, when each is measured;
				// else the pair is shared evenly between them.
				if m := &pre; q.measureOf(g.Group, tp, state, m) && (m.readSum > 0 || g.Rate == 0) {
					premeasured = true
					var rate, lag float64
					var age int64
					for j := range tp.Partitions {
						if p := &tp.Partitions[j]; p.Leader >= 0 && kept[p.ID] {
							rate, lag, age = rate+portionOf(g.Rate, m.reads[j], m.readSum), lag+portionOf(float64(g.Lag), m.lags[j], m.lagSum), max(age, m.ages[j])
						}
					}
					g.Rate, g.Lag, g.Behind = rate, int64(math.Round(lag)), nil
					// The age of the oldest of the partitions kept, not that of the whole group.
					if age > 0 {
						g.Behind = &Behind{Lo: age, Hi: age, Est: age}
					}
				} else {
					// Shared evenly, the partitions kept have no age of their own: the age of the group is not theirs.
					g.Rate, g.Lag, g.Behind = g.Rate*float64(held)/float64(live), int64(math.Round(float64(g.Lag)*float64(held)/float64(live))), nil
				}
			}
		}
		delay, st := judge(g, in.reads(g.Group))
		pc, pcOK := in.catchOf(g, state)
		count := func(t *tally) {
			t.addPair(g, delay, st)
			if pcOK {
				t.cu.add(pc)
			}
		}
		countPair := count // count is hidden further down by the number of readers
		tk, _, _ := topicKey(g.Topic)
		for _, t := range []*FlowNode{topics[tk], family} {
			if t == nil {
				continue
			}
			t.Lag += g.Lag
			t.consumed += g.Rate
			count(&t.tally)
			if readers[t.ID] == nil {
				readers[t.ID] = map[string]bool{}
			}
			if !readers[t.ID][g.Group] {
				readers[t.ID][g.Group] = true
				t.Readers++
			}
		}
		// A group that reads the topic from another broker counts on the topic, and goes no further.
		if !fromHere[i] {
			continue
		}
		judged.addPair(g, delay, st)
		if (g.Abandoned || st == "") && !in.knownStopped(g.Group) {
			unjudged++
		}
		seenGroups[g.Group] = true
		if g.Lag > 0 {
			left[g.Group] = true
		}
		gk, gkind, gname := groupKey(g.Group)
		out.pairs[flowLinkKey{tk, gk}] += g.Rate
		gn := groups[gk]
		if gn == nil {
			gn = &FlowNode{ID: gk, Kind: gkind, Name: gname, Copies: &Copies{}}
			if q.Paths && gkind == NodeGroup {
				gn.Family = f.Group(g.Group)
			}
			groups[gk] = gn
		}
		if groupSeen[gk] == nil {
			groupSeen[gk] = map[string]bool{}
		}
		if !groupSeen[gk][g.Group] {
			groupSeen[gk][g.Group] = true
			gn.Count++
			if state != nil {
				gn.Members += onlyMembers.count(state)
			}
		}
		gn.Rate += g.Rate
		gn.RatePartial = gn.RatePartial || g.RateUnknown
		gn.ratePairs++
		if g.RateUnknown {
			gn.rateUnknown++
		}
		gn.bytes.addMeasured(&in, g.Topic, g.Rate, !g.RateUnknown)
		gn.Lag += g.Lag
		count(&gn.tally)
		pairKey := g.Group + "|" + g.Topic
		if q.Series {
			gn.addRead(pairKey, 1)
			gn.addIntake(pairKey, 1)
			out.activity[pairKey] = g.Rate
		}
		gn.noteWorst(g, in.reads(g.Group))
		if gkind == NodeGroup {
			gn.Share = state != nil && state.Type == "share"
			gn.MembersUnknown = state == nil || state.Undescribed
			if state != nil {
				gn.GroupState = state.State
			}
			gn.lagBytes.add(&in, g.Topic, float64(g.Lag))
			gn.topicsOf = append(gn.topicsOf, g.Topic)
			if g.Unreadable != "" {
				gn.unread++
			}
			if b := g.Behind; b != nil && (gn.Behind == nil || b.Age() > gn.Behind.Age()) {
				gn.Behind = b
			}
		}
		var pairLn *FlowLink
		if paths {
			if pairLn = pairLinks[flowLinkKey{tk, gk}]; pairLn == nil {
				pairLn = &FlowLink{Source: tk, Target: gk, Kind: LinkRead, stopped: true}
				pairLinks[flowLinkKey{tk, gk}] = pairLn
			}
			pairLn.ratePartial = pairLn.ratePartial || g.RateUnknown
			// Stopped only when every consumer group that the node gathers is.
			pairLn.stopped = pairLn.stopped && g.Lag > 0 && in.knownStopped(g.Group)
			if b := g.Behind; b != nil && (pairLn.behind == nil || b.Age() > pairLn.behind.Age()) {
				pairLn.behind = b
			}
		}
		live := online(tp)
		if live == 0 {
			if pairLn != nil {
				count(&pairLn.tally)
			}
			continue
		}
		own := owners(state, g.Topic)
		share := state != nil && state.Type == "share"
		produced := topicShares{}
		if partitions || physical {
			produced = fractionsOf(tp)
		}
		frac := produced.frac
		// In the physical view a leader serves what the group reads of its partitions, when every one is measured.
		measuredReads, readTotal := false, 0.0
		if physical && !share && q.ReadOf != nil {
			measuredReads, mreads = true, mreads[:0]
			for j := range tp.Partitions {
				p := &tp.Partitions[j]
				var r float64
				if p.Leader >= 0 {
					var ok bool
					if r, ok = q.ReadOf(g.Group, g.Topic, p.ID); !ok {
						measuredReads = false
						break
					}
				}
				mreads = append(mreads, r)
				readTotal += r
			}
			measuredReads = measuredReads && readTotal > 0
		}
		lag := float64(full.Lag) / float64(live)
		// Each partition takes its own share of the lag and of the reading of the pair. When one of them is missing, and
		// for a share group, the pair is shared evenly.
		exact := !share && (q.Members || partitions) && q.LagOf != nil && q.ReadOf != nil
		var lagSum, readSum float64
		if exact {
			m := &pre
			if !premeasured {
				exact = q.measureOf(g.Group, tp, state, m)
			}
			lags, reads, ages, lagSum, readSum = m.lags, m.reads, m.ages, m.lagSum, m.readSum
		}
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			if p.Leader < 0 || memberOnly && !kept[p.ID] {
				continue
			}
			part := 1 / float64(live)
			if partitions || physical && !produced.even {
				part = frac[j]
			}
			rate := full.Rate / float64(live) // not full.Rate * part: the same figures, to the last digit, as before
			evenRead := false                 // the rate of a broker is an equal share
			switch {
			case !physical:
			case measuredReads:
				rate = portionOf(full.Rate, mreads[j], readTotal)
			case !produced.even:
				rate = full.Rate * part
			default:
				evenRead = true
			}
			// What is produced says how a partition is read only where nothing measures the reading itself.
			if partitions && (q.ReadOf == nil || share) {
				rate = full.Rate * part
			}
			lag := lag
			var age int64
			noShare := exact && readSum <= 0 && full.Rate > 0
			if exact {
				rate, lag, age, evenRead = portionOf(full.Rate, reads[j], readSum), portionOf(float64(full.Lag), lags[j], lagSum), ages[j], false
			}
			if noShare {
				// No partition has a measured part (the groups reads are not in the same window as its total): the total
				// is shared evenly, and said to be.
				rate, evenRead = full.Rate/float64(live), true
			}
			// take puts the partition in the tally of a member or of a link: shared evenly, the pair counts in it
			// with its own state; measured, what the tally takes of the pair is gathered.
			take := func(t *tally, pair *int, rate, lag float64) {
				if !exact {
					if *pair != i+1 {
						*pair = i + 1
						count(t)
					}
					return
				}
				s := taken[t]
				if s == nil {
					s = &portion{}
					taken[t] = s
				}
				s.lag, s.rate, s.age = s.lag+lag, s.rate+rate, max(s.age, age)
			}
			uneven := split && !exact
			// read adds the partition to a link that carries reads.
			read := func(l *FlowLink, topic string, rate, lag float64, approx bool) {
				readLink(l, topic, rate, lag, approx)
				l.bytes.addMeasured(&in, g.Topic, rate, approx || !full.RateUnknown)
				l.even = l.even || uneven
				l.Even = l.Even || evenRead
				take(&l.tally, &l.pair, rate, lag)
			}
			// A share group has no commit, so no rate read: its ribbons carry what its partition produces, an
			// estimate that the link says (Approx). The nodes keep the rate measured.
			ribbon, approx := rate, share && full.Rate == 0
			if approx {
				ribbon = in.Rates[g.Topic] * part
			}
			pk := partitionKey(g.Topic, p.ID)
			if pn := parts[pk]; pn != nil {
				pn.Read += rate
				pn.lag += lag
				pn.Even = pn.Even || !exact || noShare
			}
			// A partition is read by the member that holds it, by several members of a share group, each a share
			// of it; by the group alone when no member holds it.
			held := own[p.ID]
			readers := max(1, len(held))
			count := readers
			if memberOnly {
				held = slices.DeleteFunc(slices.Clone(held), func(i int) bool { return !onlyMembers[g.Group+"/"+state.Members[i].ID] })
				count = len(held)
			}
			for h := 0; h < count; h++ {
				var mb *source.Member
				if h < len(held) {
					mb = &state.Members[held[h]]
				}
				// A share group reads from the leaders: the copy of a rack is a consumer's of the classic protocol.
				rack := ""
				if mb != nil && !share {
					rack = mb.Rack
				}
				pr, pl, lr := rate/float64(readers), lag/float64(readers), ribbon/float64(readers)
				target := gk
				var mn *FlowNode
				if q.Members {
					name, id := g.Group, ""
					if mb != nil {
						name, id = cmp.Or(mb.ClientID, mb.ID), mb.ID
					}
					target = "m:" + g.Group + "/" + id
					mn = members[target]
					if mn == nil {
						mn = &FlowNode{ID: target, Kind: NodeMember, Name: name, Group: g.Group, Copies: &Copies{}}
						members[target] = mn
					}
					if mb != nil {
						mn.Rack, mn.Count, mn.Host = mb.Rack, 1, CleanHost(mb.ClientHost)
						mn.Leader = leads(g.Group, mb.ID)
					}
					mn.Rate += pr
					if q.Series {
						// A share group has no commit, so no curve for its members.
						if !share {
							mn.held = append(mn.held, HeldSeries{End: source.PartitionKey(g.Topic, p.ID), Commit: source.CommitKey(g.Group, g.Topic, p.ID)})
						}
					}
					mn.bytes.addMeasured(&in, g.Topic, pr, !full.RateUnknown)
					mn.lag += pl
					mn.Even = mn.Even || !exact || noShare
					mn.Partitions++
					take(&mn.tally, &mn.pair, pr, pl)
					if mb != nil && len(mn.Assigned) < maxAssigned {
						mn.Assigned = append(mn.Assigned, source.PartitionKey(g.Topic, p.ID))
					}
					read(link(target, gk, LinkMember), "", lr, pl, approx)
				}
				copies, kind := ReadCopy(p, rack, ix.aware[p.Leader], ix.rack)
				w := 1 / float64(len(copies))
				for k, id := range copies {
					bk, b := broker(id)
					if !counted[id] {
						counted[id] = true
						b.Count++
					}
					b.Read += pr * w
					if physical {
						loads.at(id).Read += pr * w
						loads.at(id).readBytes.addMeasured(&in, g.Topic, pr*w, !full.RateUnknown)
						loads.at(id).lacks(full.RateUnknown)
					}
					b.Even = b.Even || evenRead
					if q.Series && physical {
						b.addRead(pairKey, part*w/float64(readers)) // what leaves it: the partitions read from this copy
					}
					cross := rack != "" && ix.rack[id] != rack
					if physical {
						l := link(bk, target, LinkRead)
						read(l, tk, lr*w, pl*w, approx)
						if paths {
							a := pairPaths[flowLinkKey{bk, target}]
							if a == nil {
								a = &pathAcc{}
								pairPaths[flowLinkKey{bk, target}] = a
							}
							a.add(lr*w, pl*w, approx, evenRead)
							a.bytes.addMeasured(&in, g.Topic, lr*w, approx || !full.RateUnknown)
							a.parts = append(a.parts, p.ID)
						}
						// Each copy that may serve the partition says so; the reader and the flow count the partition once.
						l.Copies.add(kind, cross)
					}
					if k == 0 && h == 0 {
						if mn != nil {
							mn.Copies.add(kind, cross)
						}
						gn.Copies.add(kind, cross)
						out.Copies.add(kind, cross)
						if rack == "" {
							gn.Copies.UnknownRack++
							out.Copies.UnknownRack++
							if mn != nil {
								mn.Copies.UnknownRack++
							}
						}
					} else if k == 0 && mn != nil {
						mn.Copies.add(kind, cross)
					}
				}
				if pairLn != nil {
					// Counted as the link of the logical view counts it: the pair as a whole, its partitions taking what they hold.
					readLink(pairLn, tk, lr, pl, approx)
					// Judged as the read link of the logical view judges the pair: as a whole, never from its partitions.
					if pairLn.pair != i+1 {
						pairLn.pair = i + 1
						countPair(&pairLn.tally)
					}
				}
				switch {
				case partitions:
					read(link(pk, target, LinkRead), tk, lr, pl, approx)
				case !physical:
					read(link(tk, target, LinkRead), tk, lr, pl, approx)
				}
			}
		}
		for k, a := range pairPaths {
			// A member node with no id stands for what no member holds: no member on the path.
			member := ""
			if mid := strings.TrimSuffix(k.target, "/"); k.target != gk && mid == k.target {
				member = k.target
			}
			pk := pathKey{tk, k.source, member, gk}
			if pathSums[pk] == nil {
				pathSums[pk] = &pathAcc{}
			}
			pathSums[pk].merge(a)
			pathSums[pk].parts = append(pathSums[pk].parts, a.parts...)
		}
		clear(pairPaths)
		for t, s := range taken {
			// The state of the pair as the node or the link holds it: its lag, its reading and the oldest of its
			// partitions. That the lag of the pair grows says nothing of who holds it.
			part := g
			part.Lag, part.Rate, part.Growing, part.Behind = int64(math.Round(s.lag)), s.rate, false, nil
			if s.age > 0 {
				part.Behind = &Behind{Lo: s.age, Hi: s.age, Est: s.age}
			}
			d, state := judge(part, in.reads(g.Group))
			t.addPair(part, d, state)
			if pcOK {
				// A share without lag is up to date: the catch-up of the pair is that of whoever holds its late partitions.
				own := pc
				if part.Lag == 0 {
					own.state, own.lag, own.eta = CatchUpToDate, 0, 0
				}
				t.cu.add(own)
			}
		}
		clear(taken)
	}

	for _, n := range topics {
		out.TopicsTotal += n.Count
		n.settle()
	}
	out.TopicsTotal -= technicals
	if family != nil && family.Count > 0 {
		family.settle()
		out.Scope = append(out.Scope, *family)
	}
	var copies []FlowLink // the links of replication
	if physical && q.Replication {
		copies = replicaLinks(replicated, in.topicRate, ix.rack, fractionsOf).flowLinks(cluster, q.Broker)
	}
	if byBroker {
		kept := maps.Clone(selves)
		for k, l := range links {
			switch {
			case l.Kind == LinkLeader && !selves[k.target], l.Kind == LinkRead && !selves[k.source]:
				delete(links, k)
			case l.Kind == LinkRead:
				kept[k.target] = true
			}
		}
		for k, l := range links {
			if l.Kind == LinkMember && !kept[k.source] {
				delete(links, k)
			}
		}
		maps.DeleteFunc(pathSums, func(k pathKey, _ *pathAcc) bool { return !selves[k.place] })
		maps.DeleteFunc(members, func(id string, _ *FlowNode) bool { return !kept[id] })
		for _, l := range copies {
			for _, end := range []string{l.Source, l.Target} {
				kept[end] = true
				// A follower of its partitions may lead none of these topics.
				if id, err := strconv.ParseInt(strings.TrimPrefix(end, "b:"), 10, 32); err == nil {
					if _, b := broker(int32(id)); !counted[int32(id)] {
						counted[int32(id)] = true
						b.Count++
					}
				}
			}
		}
		maps.DeleteFunc(brokers, func(id string, _ *FlowNode) bool { return !kept[id] })
		// A broker of the cluster that leads and serves nothing is there all the same, at zero.
		for id := range asked {
			if loads[id] == nil {
				continue
			}
			if _, b := broker(id); !counted[id] {
				counted[id] = true
				b.Count++
			}
		}
	}
	for key, n := range brokers {
		out.BrokersTotal += n.Count
		n.Replication = replication[key]
		n.Even = n.Even || evenCopies[key]
	}
	out.GroupsTotal = len(seenGroups)
	out.Reads = FlowReads{Total: judged.pairs(), Late: judged.trouble(), Bad: judged.bad, Unjudged: unjudged}
	// The coordinators of the groups of the flow: each broker node (a rack node, at the level of the cluster) counts the groups its
	// brokers coordinate; on the flow of one group the broker that coordinates it is marked.
	for name := range seenGroups {
		g := in.Topology.Group(name)
		if g == nil {
			continue
		}
		if physical {
			loads.at(g.Coordinator).Coordinates++
		}
		key, _, _ := brokerKey(g.Coordinator)
		if n := brokers[key]; n != nil {
			n.Coordinates++
			n.Coordinator = n.Coordinator || (out.Level == LevelGroup && name == out.Name)
		}
	}
	for name := range left {
		if in.knownStopped(name) {
			out.StoppedGroups++
		}
	}
	if physical {
		// Under a zoom or a filter the roles of a few partitions are all there is: a normal placement would stand out.
		whole := (out.Level == LevelFamilies || out.Level == LevelTopics) && strings.TrimSpace(q.Search) == "" && !memberOnly && !q.Trouble && len(only) == 0
		out.BrokerLoad, out.BrokerMedian = loads.list(replicated, whole)
		if byBroker {
			// A broker copies and coordinates more than what is drawn: its load is the one it has in the same flow without the
			// filter. The brokers asked are alone in the answer, as in the drawing: no median to set beside them.
			all := q
			all.Broker, all.BrokerTopics, all.Members, all.Series, all.Leader, all.Paths = "", nil, false, false, nil, false
			all.crossed, all.unbrokered = cross, true
			whole := BuildFlow(in, f, all)
			out.BrokerLoad, out.BrokerMedian = whole.BrokerLoad, nil
			whole.Brokers, whole.Members, whole.BrokerLoad, whole.BrokerMedian = nil, nil, nil, nil
			out.Unreduced = &whole
			out.AskedRack = placeOfAll(out.BrokerLoad, asked, func(b BrokerLoad) string { return b.Rack })
			machines := machinesOf(in)
			out.AskedHost = placeOfAll(out.BrokerLoad, asked, func(b BrokerLoad) string { return machines[b.ID] })
			out.BrokerLoad = slices.DeleteFunc(out.BrokerLoad, func(b BrokerLoad) bool { return !asked[b.ID] })
			out.Replication = 0
			for _, l := range out.BrokerLoad {
				out.Replication += l.Replication
				if n := brokers["b:"+strconv.Itoa(int(l.ID))]; n != nil {
					n.Replication, n.Coordinates = l.Replication, l.Coordinates
				}
			}
		}
	}
	for _, n := range groups {
		n.Stopped = n.Kind == NodeGroup && left[n.Name] && in.knownStopped(n.Name)
		if paths && n.Kind == NodeGroupFamily {
			// A family is stopped when every consumer group it gathers is.
			n.Stopped = len(groupSeen[n.ID]) > 0
			for name := range groupSeen[n.ID] {
				n.Stopped = n.Stopped && left[name] && in.knownStopped(name)
			}
		}
		n.settle()
	}
	for _, n := range members {
		n.Lag += int64(math.Round(n.lag))
		if n.Even {
			n.tally.age = nil // no delay: its pairs are not measured partition by partition
		}
		n.settle()
		if n.Count > 0 {
			out.ConsumersTotal++
		}
	}
	for _, n := range parts {
		n.Lag += int64(math.Round(n.lag))
	}
	var topicFold, brokerFold, memberFold, groupFold map[string]string
	out.Topics, topicFold = fold(topics, limit, q.Keep, "others:topics")
	switch {
	case physical:
		// A broker asked for is never folded: the screen would write the whole figures for its part.
		// With paths, none is folded: what they write adds up to the rate of the topic.
		brokerLimit := maxNodes
		if paths {
			brokerLimit = max(maxNodes, len(brokers))
		}
		out.Brokers, brokerFold = fold(brokers, brokerLimit, append(slices.Collect(maps.Keys(selves)), q.Keep...), "others:brokers")
	case partitions:
		out.Brokers, brokerFold = fold(parts, maxNodes, q.Keep, "others:partitions")
	}
	// With paths, the members are given up to maxPathMembers, and none is folded.
	memberLimit := maxNodes
	if paths {
		memberLimit = max(maxNodes, len(members))
	}
	out.Members, memberFold = fold(members, memberLimit, q.Keep, "others:members")
	// Drawn by family, a group asked for keeps its family.
	keep := q.Keep
	for _, id := range q.Keep {
		if name, ok := strings.CutPrefix(id, "g:"); ok && groupFamilies {
			keep = append(slices.Clip(keep), "gf:"+f.Group(name))
		}
	}
	out.Groups, groupFold = fold(groups, groupLimit, keep, "others:groups")
	if paths && len(groupFold) > 0 {
		// What is gathered is stopped when each node it gathers is.
		all := true
		for id := range groupFold {
			all = all && groups[id].Stopped
		}
		if i := slices.IndexFunc(out.Groups, func(n FlowNode) bool { return n.ID == "others:groups" }); i >= 0 {
			out.Groups[i].Stopped = all
		}
	}
	if q.People {
		kept := make(map[string]*source.Topic, len(replicated))
		for _, tp := range replicated {
			kept[tp.Name] = tp
		}
		for i := range out.Groups {
			if n := &out.Groups[i]; n.Kind == NodeGroup {
				n.People = people(in.Topology.Group(n.Name), kept)
			}
		}
	}
	out.folded = map[string]bool{}
	for _, m := range []map[string]string{topicFold, groupFold} {
		for id := range m {
			out.folded[id] = true
		}
	}
	for key := range out.behind {
		if _, folded := topicFold[key]; folded {
			delete(out.behind, key)
		}
	}
	// Each folded node has an id of its own, whatever its stage: one map says where it went.
	moved := map[string]string{}
	for _, m := range []map[string]string{topicFold, brokerFold, memberFold, groupFold} {
		maps.Copy(moved, m)
	}
	move := func(key string) string {
		if to, ok := moved[key]; ok {
			return to
		}
		return key
	}
	// The partitions are numbered for a topic alone, and none is when the flow holds too many of them: a drawing names all of them or none.
	held := 0
	for k, l := range links {
		if l.Kind == LinkLeader && move(k.source) == k.source {
			held += len(l.Partitions)
		}
	}
	numbered := func(topic string, parts []int32) []int32 {
		if held > maxPathPartitions || !strings.HasPrefix(topic, "t:") || len(parts) == 0 {
			return nil
		}
		slices.Sort(parts)
		return slices.Compact(parts)
	}
	var chainSums map[flowLinkKey]*pathAcc // what the chains of each pair carry, as Paths says it
	if paths {
		folded := map[pathKey]*pathAcc{}
		chainSums = map[flowLinkKey]*pathAcc{}
		for k, a := range pathSums {
			k = pathKey{move(k.topic), move(k.place), move(k.member), move(k.group)}
			if folded[k] == nil {
				folded[k] = &pathAcc{}
			}
			folded[k].merge(a)
			folded[k].parts = append(folded[k].parts, a.parts...)
			pk := flowLinkKey{k.topic, k.group}
			if chainSums[pk] == nil {
				chainSums[pk] = &pathAcc{}
			}
			chainSums[pk].add(a.rate, a.lag, a.approx, a.even)
		}
		out.Paths = make([]FlowPath, 0, len(folded))
		for k, a := range folded {
			said, partial := a.bytes.value()
			out.Paths = append(out.Paths, FlowPath{Topic: k.topic, Place: k.place, Member: k.member, Group: k.group, Rate: a.rate, BytesRate: said, BytesPartial: partial, Lag: int64(math.Round(a.lag)), Approx: a.approx, Even: a.even, Partitions: numbered(k.topic, a.parts)})
		}
		slices.SortFunc(out.Paths, func(a, b FlowPath) int {
			return cmp.Or(cmp.Compare(a.Topic, b.Topic), cmp.Compare(a.Place, b.Place), cmp.Compare(a.Member, b.Member), cmp.Compare(a.Group, b.Group))
		})
	}
	merged := map[flowLinkKey]*FlowLink{}
	for k, l := range links {
		source, target := move(k.source), move(k.target)
		m := merged[flowLinkKey{source, target}]
		if m == nil {
			m = &FlowLink{Source: source, Target: target, Kind: l.Kind}
			merged[flowLinkKey{source, target}] = m
		}
		m.Rate += l.Rate
		m.bytes.merge(l.bytes)
		m.lag += l.lag
		m.tally.merge(l.tally)
		m.Approx = m.Approx || l.Approx
		m.even = m.even || l.even
		m.Even = m.Even || l.Even
		m.Partitions = append(m.Partitions, l.Partitions...)
		if l.Kind == LinkRead {
			if m.topics == nil {
				m.topics, m.Copies = map[string]bool{}, &Copies{}
			}
			for t := range l.topics {
				m.topics[move(t)] = true
			}
			m.Copies.merge(l.Copies)
		}
	}
	// The producers write to the family zoomed, or else to each topic node.
	written := out.Topics
	if len(out.Scope) > 0 {
		written = out.Scope
	}
	out.Producers = make([]FlowNode, 0, len(written))
	out.Links = make([]FlowLink, 0, len(merged)+len(written))
	for _, n := range written {
		p := FlowNode{ID: "p:" + n.ID, Kind: NodeProducers, Name: n.Name, Rate: n.Rate, BytesRate: n.BytesRate, BytesPartial: n.BytesPartial, RatePartial: n.RatePartial, Uncounted: true}
		out.Producers = append(out.Producers, p)
		out.Links = append(out.Links, FlowLink{Source: p.ID, Target: n.ID, Kind: LinkProduced, Rate: n.Rate})
	}
	for _, l := range merged {
		l.Partitions = numbered(l.Source, l.Partitions)
		l.settle()
		out.Links = append(out.Links, *l)
	}
	if paths {
		byPair := map[flowLinkKey]*FlowLink{}
		for k, l := range pairLinks {
			k = flowLinkKey{move(k.source), move(k.target)}
			m := byPair[k]
			if m == nil {
				m = &FlowLink{Source: k.source, Target: k.target, Kind: LinkRead, stopped: true}
				byPair[k] = m
			}
			m.Rate += l.Rate
			m.lag += l.lag
			m.tally.merge(l.tally)
			m.Approx = m.Approx || l.Approx
			m.ratePartial, m.stopped = m.ratePartial || l.ratePartial, m.stopped && l.stopped
			if l.behind != nil && (m.behind == nil || l.behind.Age() > m.behind.Age()) {
				m.behind = l.behind
			}
		}
		out.Pairs = make([]FlowPair, 0, len(byPair))
		for _, l := range byPair {
			l.settle()
			pair := FlowPair{Topic: l.Source, Group: l.Target, Rate: l.Rate, RatePartial: l.ratePartial, Approx: l.Approx, Lag: l.Lag, Delay: l.Delay, Behind: l.behind, State: l.State, Stopped: l.stopped}
			if byBroker {
				// Only the chains through the brokers asked are drawn: the rate and the lag are theirs, the age and the state
				// those of the pair, which no broker changes.
				pair.Rate, pair.Lag = 0, 0
				if a := chainSums[flowLinkKey{l.Source, l.Target}]; a != nil {
					pair.Rate, pair.Lag = a.rate, int64(math.Round(a.lag))
				}
			}
			out.Pairs = append(out.Pairs, pair)
		}
		slices.SortFunc(out.Pairs, func(a, b FlowPair) int { return cmp.Or(cmp.Compare(a.Topic, b.Topic), cmp.Compare(a.Group, b.Group)) })
	}
	out.Links = append(out.Links, copies...)
	slices.SortFunc(out.Links, func(a, b FlowLink) int {
		return cmp.Or(cmp.Compare(a.Source, b.Source), cmp.Compare(a.Target, b.Target))
	})
	return out
}

// brokerIDs reads FlowQuery.Broker, the ids of one or several brokers separated by commas; what is not an id is left out, so
// that no id at all keeps nothing (not even the -1 of a partition without leader).
func brokerIDs(s string) map[int32]bool {
	out := map[int32]bool{}
	for part := range strings.SplitSeq(s, ",") {
		if n, err := strconv.ParseInt(part, 10, 32); err == nil && n >= 0 {
			out[int32(n)] = true
		}
	}
	return out
}

// placeOfAll is the place (a rack, a machine) whose brokers are exactly those asked, when several are asked; "" otherwise.
func placeOfAll(all []BrokerLoad, asked map[int32]bool, of func(BrokerLoad) string) string {
	i := slices.IndexFunc(all, func(b BrokerLoad) bool { return asked[b.ID] })
	if i < 0 || len(asked) < 2 {
		return ""
	}
	place, found := of(all[i]), 0
	for _, b := range all {
		if asked[b.ID] != (of(b) == place) {
			return ""
		}
		if asked[b.ID] {
			found++
		}
	}
	if found != len(asked) {
		return ""
	}
	return place
}

// machinesOf gives the machine of each broker of the listing.
func machinesOf(in Input) map[int32]string {
	var pattern *regexp.Regexp
	if in.Hosts.Pattern != "" {
		pattern, _ = regexp.Compile(in.Hosts.Pattern)
	}
	out := make(map[int32]string, len(in.Topology.Brokers))
	for _, b := range in.Topology.Brokers {
		out[b.ID] = model.MachineOf(model.Broker{ID: b.ID, Host: b.Host, Port: b.Port, Rack: b.Rack}, in.Hosts, pattern)
	}
	return out
}

// LedBy gives the topics that the brokers, by their ids as FlowQuery.Broker, lead a partition of in one of the topologies.
func LedBy(broker string, topologies ...*source.Topology) map[string]bool {
	out, asked := map[string]bool{}, brokerIDs(broker)
	for _, t := range topologies {
		for i := range t.Topics {
			if slices.ContainsFunc(t.Topics[i].Partitions, func(p source.Partition) bool { return asked[p.Leader] }) {
				out[t.Topics[i].Name] = true
			}
		}
	}
	return out
}

// readsFrom says whether the group reads a partition of the topic from one of the brokers: the copy of the rack of the member that
// holds it, else the leader (ReadCopy).
func readsFrom(tp *source.Topic, g *source.Group, brokers map[int32]bool, ix brokerIndex) bool {
	own := owners(g, tp.Name)
	share := g != nil && g.Type == "share"
	for j := range tp.Partitions {
		p := &tp.Partitions[j]
		if p.Leader < 0 {
			continue
		}
		held := own[p.ID]
		for h := range max(1, len(held)) {
			rack := ""
			if h < len(held) && !share {
				rack = g.Members[held[h]].Rack
			}
			if copies, _ := ReadCopy(p, rack, ix.aware[p.Leader], ix.rack); slices.ContainsFunc(copies, func(id int32) bool { return brokers[id] }) {
				return true
			}
		}
	}
	return false
}

// people names the members of g, maxPeople at most, from its membership alone.
func people(g *source.Group, scope map[string]*source.Topic) []FlowPerson {
	if g == nil {
		return nil
	}
	var out []FlowPerson
	for _, m := range g.Members[:min(len(g.Members), maxPeople)] {
		p := FlowPerson{Name: cmp.Or(m.ClientID, m.ID), Host: CleanHost(m.ClientHost), Rack: m.Rack}
		for topic, parts := range m.Assigned {
			if scope[topic] != nil {
				p.Partitions += len(parts)
			}
		}
		out = append(out, p)
	}
	return out
}

// topicRate is what is produced into a topic, and whether that is measured: an absent rate is not a 0.
func (in Input) topicRate(topic string) (float64, bool) {
	r, ok := in.Rates[topic]
	return r, ok && !in.RateUnknown[topic]
}

// knownStopped says that nobody reads a group, when that can be told: a group that could not be described, or one that
// assigns its partitions itself and whose commits were not judged inactive, is not known to be stopped. Nor is, at a
// date, one without member nor protocol type: the history does not tell it from one that could not be described.
func (in Input) knownStopped(group string) bool {
	return KnownStopped(in.Topology.Group(group), in.Manual, in.Past)
}

// KnownStopped is the one rule of a group that nobody reads, for the board, the flow and the teams. A group that could not
// be described is not known to be stopped, nor is a manual one whose commits were not judged inactive.
func KnownStopped(g *source.Group, manual map[string]Activity, past bool) bool {
	if g == nil || g.Undescribed || GroupReads(g, manual) || past && len(g.Members) == 0 && g.ProtocolType == "" {
		return false
	}
	return CoordinationOf(*g) != CoordManual || manual[g.Name].State == ActivityInactive
}

// topicShares is how the rate of a topic is split between its partitions, by index: 0 without a leader. even says that
// they are not all measured, and share equally.
type topicShares struct {
	frac []float64
	even bool
}

// sharesOf splits the rate of tp as of measures its partitions, equally when one is missing, or when they measure
// nothing of a topic that has a rate. A single partition takes it all, measured or not.
func sharesOf(tp *source.Topic, rate float64, of func(string, int32) (float64, bool)) topicShares {
	s := topicShares{frac: make([]float64, len(tp.Partitions))}
	live, measured, sum := 0, of != nil, 0.0
	for j := range tp.Partitions {
		if p := &tp.Partitions[j]; p.Leader >= 0 {
			live++
			if measured {
				s.frac[j], measured = of(tp.Name, p.ID)
				sum += s.frac[j]
			}
		}
	}
	for j := range tp.Partitions {
		if tp.Partitions[j].Leader >= 0 {
			if measured && sum > 0 {
				s.frac[j] /= sum
			} else {
				s.frac[j] = 1 / float64(live)
			}
		}
	}
	s.even = live > 1 && !(measured && (sum > 0 || rate == 0))
	return s
}

// partMeasure is what each partition of a pair has late (messages) and reads (msg/s), by index of the partition in the
// topic, and the age of its oldest unread message (ms, 0 when none waits or it is not dated); 0 without a leader.
type partMeasure struct {
	lags, reads     []float64
	ages            []int64
	lagSum, readSum float64
}

// measureOf gives what each partition of the pair of the group has late and reads, when every partition with a leader is
// measured and the group is not a share group (it has no commit): not ok otherwise. Both the whole flow and its
// reduction to a consumer take their parts from it, so that a consumer has the same figures in both.
func (q *FlowQuery) measureOf(group string, tp *source.Topic, state *source.Group, m *partMeasure) bool {
	if q.LagOf == nil || q.ReadOf == nil || state != nil && state.Type == "share" {
		return false
	}
	m.lags, m.reads, m.ages, m.lagSum, m.readSum = m.lags[:0], m.reads[:0], m.ages[:0], 0, 0
	for j := range tp.Partitions {
		p := &tp.Partitions[j]
		var l int64
		var r float64
		var age int64
		if p.Leader >= 0 {
			var lagOK, readOK bool
			l, lagOK = q.LagOf(group, tp.Name, p.ID)
			r, readOK = q.ReadOf(group, tp.Name, p.ID)
			if !lagOK || !readOK {
				return false
			}
			if q.BehindOf != nil {
				if a, ok := q.BehindOf(group, tp.Name, p.ID); ok {
					age = a
				}
			}
		}
		m.lags, m.reads, m.ages = append(m.lags, float64(l)), append(m.reads, r), append(m.ages, age)
		m.lagSum, m.readSum = m.lagSum+float64(l), m.readSum+r
	}
	return true
}

// portionOf is the share v of sum takes of total, nothing when the sum is.
func portionOf(total, v, sum float64) float64 {
	if sum <= 0 {
		return 0
	}
	return total * v / sum
}

// partitionKey is the id of the node of a partition.
func partitionKey(topic string, partition int32) string {
	return "pa:" + topic + "/" + strconv.Itoa(int(partition))
}

// readLink adds what a partition of a pair carries to a link; a read link
// also keeps the topic node it carries the reads of, and its copies.
func readLink(l *FlowLink, topic string, rate, lag float64, approx bool) {
	l.Rate += rate
	l.Approx = l.Approx || approx
	l.lag += lag
	if l.Kind == LinkRead {
		if l.topics == nil {
			l.topics, l.Copies = map[string]bool{}, &Copies{}
		}
		l.topics[topic] = true
	}
}

// ProducerTopics lists the topics whose producers this flow can count, node
// after node in the order shown, as long as their partitions stay within max:
// counting asks the leader of each partition. What is folded is never asked.
func (f *Flow) ProducerTopics(max int) []string {
	var out []string
	total := 0
	nodes := f.Topics
	if len(f.Scope) > 0 {
		nodes = f.Scope // a family zoomed is asked for as a whole
	}
	for _, n := range nodes {
		names := f.behind[n.ID]
		if len(names) == 0 || total+f.parts[n.ID] > max {
			continue
		}
		total += f.parts[n.ID]
		out = append(out, names...)
	}
	return out
}

// SeriesPart is one series that a curve of a node adds up, and the weight it has in it.
type SeriesPart struct {
	Key    string
	Weight float64
	// Activity is the rate of the series, which orders the parts: the busiest first.
	Activity float64
}

// NodeSeries tells what the curves of a node are made of. Produced adds up the series topic_end of topics (a family adds up its
// topics, a broker the share of each topic that it leads), or the series end of the partition when Partition; Read the series
// group_commit of group and topic pairs, a broker the share read from it; the lag, for the nodes that tell one (Lag), adds up the
// series group_lag of the same pairs, with the same weights. The parts are the busiest first. A member has no Read: its curves add
// up those of the partitions it holds (Held).
type NodeSeries struct {
	Produced []SeriesPart
	Read     []SeriesPart
	// Intake is what the topics of the pairs of a group, or a family of groups, produce, to set against what is read: the
	// same pairs as Read, the key of each being the pair, "group|topic" (a topic name has no "|"); a topic read by several
	// of the pairs counts once for each, as the lag of the node adds up the lag of each pair. A member has none.
	Intake    []SeriesPart
	Held      []HeldSeries
	Lag       bool
	Partition bool
	// Behind names the group of a group node, whose series of age (group_behind) draws how far behind it was.
	// BehindTopic is the topic zoomed, when one is: the series is then that of the pair (group_pair_behind).
	Behind, BehindTopic string
}

// HeldSeries names the series of a partition that a member holds: the end of its log and the position of the group.
type HeldSeries struct{ End, Commit string }

// Series gives what the curves of each node shown are made of, by node id, when the flow was asked for them (FlowQuery.Series).
// A folded node has none: it gathers too much to draw a curve of. The producers draw the curve of the node they write to.
func (f *Flow) Series() map[string]NodeSeries {
	out := map[string]NodeSeries{}
	parts := func(m map[string]float64) []SeriesPart {
		list := make([]SeriesPart, 0, len(m))
		for k, w := range m {
			list = append(list, SeriesPart{k, w, f.activity[k]})
		}
		slices.SortFunc(list, func(a, b SeriesPart) int {
			return cmp.Or(cmp.Compare(b.Activity, a.Activity), cmp.Compare(a.Key, b.Key))
		})
		return list
	}
	for _, list := range [][]FlowNode{f.Scope, f.Topics, f.Brokers, f.Members, f.Groups} {
		for _, n := range list {
			if n.Kind == NodeOthers || (len(n.prod) == 0 && len(n.read) == 0 && len(n.held) == 0) {
				continue
			}
			behind, topic := "", ""
			if n.Kind == NodeGroup {
				behind = n.Name
				if f.Level == LevelTopic {
					topic = f.Name
				}
			}
			out[n.ID] = NodeSeries{
				Behind: behind, BehindTopic: topic,
				Produced:  parts(n.prod),
				Read:      parts(n.read),
				Intake:    parts(n.intake),
				Held:      n.held,
				Lag:       n.Kind == NodeGroup || n.Kind == NodeGroupFamily || n.Kind == NodeMember,
				Partition: n.Kind == NodePartition,
			}
		}
	}
	return out
}

// CountProducers counts the producers of each node whose topics all have an
// answer in ids: the distinct IDs seen on them, a producer writing to several
// topics of a family counting once, and once too in the total of the flow.
func (f *Flow) CountProducers(ids map[string][]int64) {
	everyone := map[int64]bool{}
	for i := range f.Producers {
		n := &f.Producers[i]
		names := f.behind[strings.TrimPrefix(n.ID, "p:")]
		if len(names) == 0 {
			continue
		}
		seen := map[int64]bool{}
		all := true
		for _, name := range names {
			got, ok := ids[name]
			if !ok {
				all = false
				break
			}
			for _, id := range got {
				seen[id] = true
			}
		}
		if all {
			n.Count, n.Uncounted = len(seen), false
			maps.Copy(everyone, seen)
		}
	}
	f.ProducersTotal = len(everyone)
}

// NameWriters names, on each producers node, the connectors of byTopic (by topic) that write into the topics behind it.
func (f *Flow) NameWriters(byTopic map[string][]FlowWriter) {
	for i := range f.Producers {
		n := &f.Producers[i]
		seen := map[FlowWriter]bool{}
		for _, name := range f.behind[strings.TrimPrefix(n.ID, "p:")] {
			for _, w := range byTopic[name] {
				seen[w] = true
			}
		}
		if len(seen) == 0 {
			continue
		}
		all := slices.SortedFunc(maps.Keys(seen), func(a, b FlowWriter) int {
			return cmp.Or(cmp.Compare(a.Connect, b.Connect), cmp.Compare(a.Name, b.Name))
		})
		n.Writers = &FlowWriters{Count: len(all), Items: all[:min(len(all), maxWriters)]}
	}
}

// addProd and addRead note a series that the produced and the read curves of a node add up, with its weight.
func (n *FlowNode) addProd(key string, w float64) {
	if n.prod == nil {
		n.prod = map[string]float64{}
	}
	n.prod[key] += w
}

func (n *FlowNode) addIntake(key string, w float64) {
	if n.intake == nil {
		n.intake = map[string]float64{}
	}
	n.intake[key] += w
}

// worstPair is the pair of a group node that WorstTopic names, and what ranks it.
type worstPair struct {
	topic string
	rank  int
	delay float64 // +Inf when it cannot be told
	lag   int64
}

// noteWorst keeps the pair of a group node that is in the worst state (see FlowNode.WorstTopic). A pair that is not judged
// (abandoned, lag not read) comes after those that are.
func (n *FlowNode) noteWorst(g GroupLag, active bool) {
	if n.Kind != NodeGroup {
		return
	}
	delay, st := judge(g, active)
	w := worstPair{topic: g.Topic, lag: g.Lag, delay: math.Inf(1)}
	switch st {
	case StateBad:
		w.rank = 2
	case StateWarn:
		w.rank = 1
	case StateOK:
		w.rank = 0
	default:
		w.rank = -1
	}
	switch {
	case delay != nil:
		w.delay = *delay
	case active && !g.RateUnknown && g.Rate > 0:
		w.delay = float64(g.Lag) / g.Rate // not dated: ranked like its state, on the lag over the speed
	}
	if o := n.worst; o != nil {
		if c := cmp.Or(cmp.Compare(w.rank, o.rank), cmp.Compare(w.delay, o.delay), cmp.Compare(w.lag, o.lag), cmp.Compare(o.topic, w.topic)); c <= 0 {
			return
		}
	}
	n.worst = &w
}

func (n *FlowNode) addRead(key string, w float64) {
	if n.read == nil {
		n.read = map[string]float64{}
	}
	n.read[key] += w
}

// settle turns what was added up into what the node shows.
func (n *FlowNode) settle() {
	n.State, n.Pairs, n.Trouble, n.Bad = n.tally.state(), n.tally.pairs(), n.tally.trouble(), n.tally.bad
	if n.worst != nil {
		n.WorstTopic = n.worst.topic
	}
	n.BytesRate, n.BytesPartial = n.bytes.value()
	n.LagBytes, n.LagBytesPartial = n.lagBytes.value()
	n.LagUnknown = n.unread > 0 && n.unread == len(n.topicsOf)
	n.RateUnknown = n.ratePairs > 0 && n.ratePairs == n.rateUnknown
	if n.Pairs > 0 {
		n.Delay = n.tally.delay()
		n.CatchUp = n.tally.cu.value(n.Kind == NodeGroup || n.Kind == NodeMember || n.Kind == NodeTopic)
	}
}

// fold keeps the limit first nodes, those in trouble first, then the stopped
// ones, then the busiest, and gathers the rest in one node. A node of keep is
// never folded. The map says where each folded node went.
func fold(nodes map[string]*FlowNode, limit int, keep []string, others string) ([]FlowNode, map[string]string) {
	list := make([]FlowNode, 0, len(nodes))
	for _, n := range nodes {
		list = append(list, *n)
	}
	rank := func(n FlowNode) int {
		switch n.State {
		case StateBad:
			return 0
		case StateWarn:
			return 1
		}
		if n.Stopped {
			return 2
		}
		return 3
	}
	slices.SortFunc(list, func(a, b FlowNode) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(b.Rate+b.Read, a.Rate+a.Read), cmp.Compare(b.Partitions, a.Partitions), cmp.Compare(a.Name, b.Name))
	})
	if len(list) <= limit {
		return list, nil
	}
	free := limit // what the nodes asked for leave of the limit
	for _, n := range list {
		if slices.Contains(keep, n.ID) {
			free--
		}
	}
	var shown, folded []FlowNode
	for _, n := range list {
		switch {
		case slices.Contains(keep, n.ID):
			shown = append(shown, n)
		case free > 0:
			shown, free = append(shown, n), free-1
		default:
			folded = append(folded, n)
		}
	}
	if len(folded) == 0 {
		return shown, nil
	}
	rest := FlowNode{ID: others, Kind: NodeOthers, Name: others}
	moved := make(map[string]string, len(folded))
	for i, n := range folded {
		// What is gathered is of one family when each of its nodes is.
		if i == 0 {
			rest.Family = n.Family
		} else if rest.Family != n.Family {
			rest.Family = ""
		}
		moved[n.ID] = others
		rest.Count += n.Count
		rest.Partitions += n.Partitions
		rest.Members += n.Members
		rest.Readers += n.Readers
		rest.NoReader += n.NoReader
		rest.NoReaderRate += n.NoReaderRate
		rest.Rate += n.Rate
		rest.RatePartial = rest.RatePartial || n.RatePartial
		rest.Read += n.Read
		rest.Replication += n.Replication
		rest.consumed += n.consumed
		rest.bytes.merge(n.bytes)
		rest.Lag += n.Lag
		rest.Even = rest.Even || n.Even
		rest.tally.merge(n.tally)
		if n.Copies != nil {
			if rest.Copies == nil {
				rest.Copies = &Copies{}
			}
			rest.Copies.merge(n.Copies)
		}
	}
	if rest.Even {
		rest.tally.age = nil
	}
	rest.settle()
	return append(shown, rest), moved
}

// Folded says whether the node of this id went into the "others" of its column.
func (f Flow) Folded(id string) bool { return f.folded[id] }

// FamilyView is one family of topics in the logical organization.
type FamilyView struct {
	Name   string `json:"name"`
	Topics int    `json:"topics"`
	// Technical counts, among Topics, those of Kafka Streams, Connect and the like (Technical).
	Technical  int   `json:"technical"`
	Partitions int   `json:"partitions"`
	Replicas   int   `json:"replicas"`
	Bytes      int64 `json:"bytes"`
	// Rate is what is produced into its topics, Read what its Groups read
	// of them, added up, both in msg/s: a topic read by two groups is read
	// twice as fast as it is produced.
	Rate float64 `json:"rate"`
	// BytesRate is Rate in bytes/s, an estimate (the rate of each topic times its mean size); absent when no
	// topic has a mean size, BytesPartial saying that a topic that has a rate and no mean size is not counted.
	BytesRate    *float64 `json:"bytes_rate,omitempty"`
	BytesPartial bool     `json:"bytes_partial,omitempty"`
	Read         float64  `json:"read"`
	// ReadBytesRate is Read in bytes/s, an estimate (what each group reads of a topic times its mean size), as BytesRate: absent
	// when no mean size is known, ReadBytesPartial saying that a pair that is not measured, or of a topic with no mean size, is not counted.
	ReadBytesRate    *float64 `json:"read_bytes_rate,omitempty"`
	ReadBytesPartial bool     `json:"read_bytes_partial,omitempty"`
	Groups           int      `json:"groups"`
	Lag              int64    `json:"lag"`
	Delay            *float64 `json:"delay,omitempty"`
	CatchUp          *CatchUp `json:"catchup,omitempty"`
	State            string   `json:"state,omitempty"`
	Pairs            int      `json:"pairs"`
	Trouble          int      `json:"trouble"`
	UnderReplicated  int      `json:"under_replicated"`
	Offline          int      `json:"offline"`

	tally     tally
	bytes     bytesSum
	readBytes bytesSum
}

// BuildFamilies lists the families of topics, the busiest first. The internal
// topics are left out.
func BuildFamilies(in Input, f *model.Families) []FamilyView {
	byName := map[string]*FamilyView{}
	of := map[string]string{}
	for i := range in.Topology.Topics {
		tp := &in.Topology.Topics[i]
		if tp.Internal {
			continue
		}
		name := f.Topic(tp.Name)
		of[tp.Name] = name
		v := byName[name]
		if v == nil {
			v = &FamilyView{Name: name}
			byName[name] = v
		}
		v.Topics++
		if Technical(tp, in.Declared) {
			v.Technical++
		}
		v.Partitions += len(tp.Partitions)
		v.Rate += in.Rates[tp.Name]
		v.bytes.addMeasured(&in, tp.Name, in.Rates[tp.Name], !in.RateUnknown[tp.Name])
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			v.Replicas += len(p.Replicas)
			switch {
			case p.Leader < 0:
				v.Offline++
			case p.UnderReplicated():
				v.UnderReplicated++
			}
		}
	}
	for _, s := range in.Topology.ReplicaSizes {
		if v := byName[of[s.Topic]]; v != nil {
			v.Bytes += s.Size
		}
	}
	readers := map[string]map[string]bool{}
	for _, g := range in.Lags {
		v := byName[of[g.Topic]]
		if v == nil {
			continue
		}
		if readers[v.Name] == nil {
			readers[v.Name] = map[string]bool{}
		}
		if !readers[v.Name][g.Group] {
			readers[v.Name][g.Group] = true
			v.Groups++
		}
		delay, st := judge(g, in.reads(g.Group))
		v.Lag += g.Lag
		v.Read += g.Rate
		v.readBytes.addMeasured(&in, g.Topic, g.Rate, !g.RateUnknown)
		v.tally.addPair(g, delay, st)
		if pc, ok := in.catchOf(g, in.Topology.Group(g.Group)); ok {
			v.tally.cu.add(pc)
		}
	}
	out := make([]FamilyView, 0, len(byName))
	for _, v := range byName {
		v.State, v.Pairs, v.Trouble = v.tally.state(), v.tally.pairs(), v.tally.trouble()
		v.BytesRate, v.BytesPartial = v.bytes.value()
		v.ReadBytesRate, v.ReadBytesPartial = v.readBytes.value()
		if v.Pairs > 0 {
			v.Delay = v.tally.delay()
			v.CatchUp = v.tally.cu.value(false)
		}
		out = append(out, *v)
	}
	slices.SortFunc(out, func(a, b FamilyView) int {
		return cmp.Or(cmp.Compare(b.Rate, a.Rate), cmp.Compare(b.Partitions, a.Partitions), cmp.Compare(a.Name, b.Name))
	})
	return out
}
