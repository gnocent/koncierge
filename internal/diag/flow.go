package diag

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/model"
	"koncierge/internal/source"
)

// States of a flow, what its color says.
const (
	StateOK   = "ok"
	StateWarn = "warn"
	StateBad  = "bad"
)

// Thresholds of the estimated delay, in seconds.
const (
	delayWarn = 60
	delayBad  = 300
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
func (t *tally) addPair(g GroupLag, state string) {
	if !g.Abandoned {
		t.add(state)
	}
}

func (t *tally) merge(o tally) {
	t.ok, t.warn, t.bad = t.ok+o.ok, t.warn+o.warn, t.bad+o.bad
	t.cu.merge(o.cu)
}

func (t tally) pairs() int   { return t.ok + t.warn + t.bad }
func (t tally) trouble() int { return t.warn + t.bad }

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

// estimate is the delay of a position: the lag over the speed, nil when
// nothing is consumed. Summed over a family, it weighs each group by its
// traffic, where the worst of them would say the same of every family.
func estimate(lag int64, rate float64) *float64 {
	var d float64
	switch {
	case lag <= 0:
	case rate > 0:
		d = float64(lag) / rate
	default:
		return nil
	}
	return &d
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
)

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

// judge turns a position into a state. The delay is the lag divided by the
// speed of consumption, an estimate: nil when it cannot be told. A consumer
// that falls behind is in trouble whatever its delay today; one that stopped or is blocked with a lag is to watch; one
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
	if lag <= 0 {
		zero := 0.0
		return &zero, StateOK
	}
	if !active {
		return nil, stoppedState(g)
	}
	if g.RateUnknown {
		// Not measured yet is given the benefit of the doubt, a lag that grows is not: the problem
		// growing_lag is raised for it. A share group has no speed, ever (no commit), so this is the only
		// way its health follows its lag.
		if growing {
			return nil, StateWarn
		}
		return nil, StateOK
	}
	if rate <= 0 {
		// On a sparse topic a message lands between two commits: a group that
		// read nothing over the window is not stopped when the message it waits
		// for is known to be younger than delayWarn.
		if b := g.Behind; b != nil && !b.Open && b.Age() < delayWarn*1000 {
			return nil, StateOK
		}
		// An active group that reads nothing is to treat once its known delay passes delayBad (choice A), as a group that
		// reads slowly does; before, to watch.
		if b := g.Behind; b != nil && float64(b.Age()) >= delayBad*1000 {
			return nil, StateBad
		}
		return nil, stoppedState(g)
	}
	d := float64(lag) / rate
	switch {
	case growing || d >= delayBad:
		return &d, StateBad
	case d >= delayWarn:
		return &d, StateWarn
	}
	return &d, StateOK
}

// stoppedState is the state of a group with a lag that reads nothing (stopped, or blocked): to watch, and to treat once the
// retention is about to catch it (the problem retention_risk). Its delay cannot be estimated.
func stoppedState(g GroupLag) string {
	if AtRisk(g) {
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
	// Rate is what it reads of the topic, in msg/s.
	Rate float64 `json:"rate"`
	Lag  *int64  `json:"lag,omitempty"`
	// Delay is the estimated delay in seconds, the lag over the rate; Behind
	// bounds the true one, live only.
	Delay *float64 `json:"delay,omitempty"`
	// CatchUp is when the group catches up on the topic (see CatchUp).
	CatchUp *CatchUp `json:"catchup,omitempty"`
	Behind  *Behind  `json:"behind,omitempty"`
	Growing bool     `json:"growing,omitempty"`
	Lost    bool     `json:"lost,omitempty"`
	// Unreadable is why the lag of a share group was not read ("" when it was): Lag is then absent.
	Unreadable string `json:"lag_unreadable,omitempty"`
}

// TopicReaders lists the groups that read a topic, what is wrong first: the bad
// pairs, then those to watch, each the most behind first, then the others by
// name. A group whose members hold partitions of the topic without a position
// on it yet comes last.
func TopicReaders(in Input, topic string) []TopicReader {
	out := []TopicReader{}
	seen := map[string]bool{}
	for _, l := range in.Lags {
		if l.Topic != topic {
			continue
		}
		g := in.Topology.Group(l.Group)
		delay, st := judge(l, in.reads(l.Group))
		lag := l.Lag
		r := TopicReader{Group: l.Group, Health: st, Rate: l.Rate, Lag: &lag, Delay: delay, CatchUp: in.pairCatchUp(l, g), Behind: l.Behind, Growing: l.Growing, Lost: l.Lost}
		if l.Unreadable != "" {
			r.Lag, r.Unreadable = nil, l.Unreadable
		}
		if g != nil {
			r.State, r.Members, r.Judgement = g.State, len(g.Members), in.JudgementOf(g)
		}
		out = append(out, r)
		seen[l.Group] = true
	}
	for i := range in.Topology.Groups {
		g := &in.Topology.Groups[i]
		if seen[g.Name] {
			continue
		}
		for _, m := range g.Members {
			if _, ok := m.Assigned[topic]; ok {
				out = append(out, TopicReader{Group: g.Name, State: g.State, Members: len(g.Members)})
				break
			}
		}
	}
	lag := func(r TopicReader) int64 {
		if r.Lag == nil {
			return 0
		}
		return *r.Lag
	}
	slices.SortFunc(out, func(a, b TopicReader) int {
		return cmp.Or(cmp.Compare(healthRank(a.Health), healthRank(b.Health)), cmp.Compare(lag(b), lag(a)), cmp.Compare(a.Group, b.Group))
	})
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
	// Delay is the estimated delay in seconds, the lag over the rate; Behind
	// bounds the true one on its worst partition, live only.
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
	if in.Means == nil {
		return
	}
	b.seen = true
	if m, ok := in.Means[topic]; ok {
		b.sum += rate * float64(m)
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

// FlowNode is one node of the flow: the producers of a topic node, topics,
// brokers, members, and groups.
type FlowNode struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Nature is that of a group node: "connect" or "streams"; absent for an application and for the other nodes.
	Nature string `json:"nature,omitempty"`
	// Count is the number of topics, brokers or groups behind the node, the
	// producers counted for a producers node; a member is 1, and 0 stands for what no member of a group holds.
	// Partitions are those of the topics, those a broker leads, or those a member reads (those that no member holds,
	// for the node of Count 0).
	Count      int `json:"count"`
	Partitions int `json:"partitions,omitempty"`
	Members    int `json:"members,omitempty"`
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
	// Delay is the estimated delay in seconds, the lag over the rate; absent
	// when nothing is consumed.
	Delay *float64 `json:"delay,omitempty"`
	// CatchUp is when what the node gathers catches up: the longest of its pairs (see CatchUp); absent when none counts.
	CatchUp *CatchUp `json:"catchup,omitempty"`
	// State is the color: the share of the pairs in trouble, see tally.
	State string `json:"state,omitempty"`
	// Pairs counts the group and topic pairs, Trouble those in trouble.
	Pairs   int `json:"pairs"`
	Trouble int `json:"trouble"`
	// Readers is the number of groups reading a topic node; 0 shows it alone.
	Readers int `json:"readers"`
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
	// longest delay (a delay that cannot be told, the group having read nothing, is the longest), then the largest lag.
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
	intake   map[string]float64
	unread   int     // the pairs of a group node whose lag was not read
	consumed float64 // what the groups read of a topic node, in msg/s
	lag      float64 // the shares of lag of a member, of its partitions
	pair     int     // the last pair counted in the tally, plus one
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
	}
}

// FlowLink joins two nodes of neighbouring stages, its Kind says which. Its
// Rate is what is produced, or read, through it, added up, in msg/s.
type FlowLink struct {
	Source string  `json:"source"`
	Target string  `json:"target"`
	Kind   string  `json:"kind"`
	Rate   float64 `json:"rate"`
	// Approx says that Rate is an estimate: a share group has no commit, so what it reads is taken as what its
	// partitions produce.
	Approx bool     `json:"approx,omitempty"`
	Lag    int64    `json:"lag"`
	Delay  *float64 `json:"delay,omitempty"`
	// CatchUp is when what the link carries catches up, a read link only (see CatchUp).
	CatchUp *CatchUp `json:"catchup,omitempty"`
	State   string   `json:"state"`
	// Pairs counts the group and topic pairs, Trouble those in trouble.
	Pairs   int `json:"pairs"`
	Trouble int `json:"trouble"`
	// Topics names the topic nodes whose reads a read link carries, Copies
	// the partitions it may serve, by copy.
	Topics []string `json:"topics,omitempty"`
	Copies *Copies  `json:"copies,omitempty"`
	// Replica is what a replica link counts: its rate is deduced from the placement, never measured.
	Replica *ReplicaInfo `json:"replica,omitempty"`

	tally  tally
	lag    float64
	pair   int
	topics map[string]bool
}

// Flow is the view from the producers to the groups at one level of zoom.
type Flow struct {
	Level string `json:"level"`
	Name  string `json:"name,omitempty"`
	View  string `json:"view"`
	// Producers holds one node per topic node, the same order; a single one, to Scope, when a family is zoomed.
	Producers []FlowNode `json:"producers"`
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
	// The totals count the whole scope, folded nodes included; the consumers
	// are the members counted, a stopped group having none.
	TopicsTotal    int `json:"topics_total"`
	BrokersTotal   int `json:"brokers_total"`
	GroupsTotal    int `json:"groups_total"`
	ConsumersTotal int `json:"consumers_total,omitempty"`
	// Replication is what the followers copy from the leaders of the scope.
	Replication float64 `json:"replication"`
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

// FlowQuery picks the level: nothing for the cluster, by families unless Level
// says topics, or one name; the view; the members of the groups, shown or not;
// and a text that narrows what is shown.
type FlowQuery struct {
	// Topic with Group is the reading of the topic by that group alone: its partitions, and the members of the group that hold them.
	Family, Topic, Group, GroupFamily string
	Level, View, Search               string
	// Topics limits the flow to these topics and their readers; a non-empty list forces the level of the topics. Unknown names are ignored.
	Topics  []string
	Members bool
	// Replication adds the links of replication (LinkReplica) to the physical view: by rack at the level of the cluster, else by
	// broker. Broker (an id) keeps those that touch that broker, by broker whatever the level.
	Replication bool
	Broker      string
	// Trouble keeps the pairs that are judged warn or bad (an abandoned group is not judged, so it stays out), with
	// their topics and producers: the topics nobody reads in trouble are not drawn. The totals count what is kept.
	Trouble bool
	// Series asks the flow to note what the curves of its nodes are made of (Flow.Series).
	Series bool
	// PartRate gives the rate measured of a partition, in msg/s, when it is known (live only): the partitions of
	// the topic zoomed share its rate in these proportions, evenly when any is missing.
	PartRate func(topic string, partition int32) (float64, bool)
	// Leader gives the member id of the leader of a group (classic protocol), "" when it is not known: the member nodes mark it.
	Leader func(group string) string
}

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
	out := Flow{Level: LevelFamilies, View: ViewLogical, Scope: []FlowNode{}, Brokers: []FlowNode{}, Members: []FlowNode{}, behind: map[string][]string{}, parts: map[string]int{}, activity: map[string]float64{}, pairs: map[flowLinkKey]float64{}}
	physical := q.View == ViewPhysical
	if physical {
		out.View = ViewPhysical
	}
	limit := maxFamilies
	switch {
	case q.Family != "":
		out.Level, out.Name, limit = LevelFamily, q.Family, maxNodes
	case q.Topic != "":
		out.Level, out.Name, limit = LevelTopic, q.Topic, maxNodes
	case q.Group != "":
		out.Level, out.Name, limit = LevelGroup, q.Group, maxNodes
	case q.GroupFamily != "":
		out.Level, out.Name, limit = LevelGroupFamily, q.GroupFamily, maxNodes
	case q.Level == LevelTopics || len(q.Topics) > 0:
		out.Level, limit = LevelTopics, maxNodes
	}
	only := map[string]bool{}
	for _, name := range q.Topics {
		only[name] = true
	}
	// The cluster shows its brokers by rack, and its groups by family unless it is seen by topics.
	families := out.Level == LevelFamilies
	// In the physical view, asking for one broker puts the middle stage at the level of the brokers (the fiche of a broker, S-3).
	cluster := (families || out.Level == LevelTopics) && !(physical && q.Broker != "")
	topicKey := func(name string) (string, string, string) {
		if families {
			fam := f.Topic(name)
			return "f:" + fam, NodeFamily, fam
		}
		return "t:" + name, NodeTopic, name
	}
	groupKey := func(name string) (string, string, string) {
		if families {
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
	needle := strings.ToLower(strings.TrimSpace(q.Search))
	answers := func(name, family string) bool {
		return needle == "" || strings.Contains(strings.ToLower(name), needle) || strings.Contains(strings.ToLower(family), needle)
	}

	// The topics of the zoom, and its pairs that the search keeps.
	scope := map[string]*source.Topic{}
	hit := map[string]bool{}
	for i := range in.Topology.Topics {
		tp := &in.Topology.Topics[i]
		if tp.Internal {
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
		if len(only) > 0 && !only[tp.Name] {
			continue
		}
		scope[tp.Name] = tp
		hit[tp.Name] = answers(tp.Name, f.Topic(tp.Name))
	}
	var pairs []GroupLag
	read := map[string]bool{}
	for _, g := range in.Lags {
		// A topic zoomed with a group named is the reading of the topic by that group alone (the crossing of the two).
		if scope[g.Topic] == nil || ((out.Level == LevelGroup || out.Level == LevelTopic) && q.Group != "" && g.Group != q.Group) ||
			(out.Level == LevelGroupFamily && f.Group(g.Group) != q.GroupFamily) ||
			!hit[g.Topic] && !answers(g.Group, f.Group(g.Group)) {
			continue
		}
		if q.Trouble {
			if _, st := judge(g, in.reads(g.Group)); st != StateWarn && st != StateBad {
				continue
			}
		}
		pairs = append(pairs, g)
		read[g.Topic] = true
	}
	if q.Trouble {
		// A topic that answers the search is drawn for its readers in trouble only.
		clear(hit)
	}
	// Zoomed on groups, the topics they read; otherwise those that answer the
	// search, and those that the groups which answer it read.
	byGroups := out.Level == LevelGroup || out.Level == LevelGroupFamily
	// The partitions are the middle stage of the logical view zoomed on a topic. They share what the topic
	// produces and what its groups read by their measured rates (q.PartRate), evenly without them.
	partitions := !physical && out.Level == LevelTopic
	fractions := map[string]map[int32]float64{}
	fractionsOf := func(tp *source.Topic) map[int32]float64 {
		if m := fractions[tp.Name]; m != nil {
			return m
		}
		m := map[int32]float64{}
		fractions[tp.Name] = m
		live := online(tp)
		measured, sum := q.PartRate != nil, 0.0
		for j := range tp.Partitions {
			if p := &tp.Partitions[j]; p.Leader >= 0 && measured {
				v, ok := q.PartRate(tp.Name, p.ID)
				measured, sum = ok, sum+v
				m[p.ID] = v
			}
		}
		for j := range tp.Partitions {
			if p := &tp.Partitions[j]; p.Leader >= 0 {
				if measured && sum > 0 {
					m[p.ID] /= sum
				} else {
					m[p.ID] = 1 / float64(live)
				}
			}
		}
		return m
	}

	topics, brokers, groups, members, parts := map[string]*FlowNode{}, map[string]*FlowNode{}, map[string]*FlowNode{}, map[string]*FlowNode{}, map[string]*FlowNode{}
	// A family zoomed is a node of its own before its topics, which the producers write to.
	var family *FlowNode
	if out.Level == LevelFamily {
		family = &FlowNode{ID: "f:" + q.Family, Kind: NodeFamily, Name: q.Family}
	}
	replication := map[string]float64{}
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
	counted := map[int32]bool{}
	var replicated []*source.Topic // the topics of the flow, for the links of replication
	for i := range in.Topology.Topics {
		tp := &in.Topology.Topics[i]
		if scope[tp.Name] == nil || (byGroups && !read[tp.Name]) || (!byGroups && !hit[tp.Name] && !read[tp.Name]) {
			continue
		}
		replicated = append(replicated, tp)
		key, kind, name := topicKey(tp.Name)
		n := topics[key]
		if n == nil {
			n = &FlowNode{ID: key, Kind: kind, Name: name}
			topics[key] = n
		}
		rate := in.Rates[tp.Name]
		for _, a := range []*FlowNode{n, family} {
			if a != nil {
				a.Count++
				a.Partitions += len(tp.Partitions)
				a.Rate += rate
				a.bytes.addMeasured(&in, tp.Name, rate, !in.RateUnknown[tp.Name])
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
			link(family.ID, key, LinkContains).Rate += rate
		}
		out.behind[behind] = append(out.behind[behind], tp.Name)
		out.parts[behind] += len(tp.Partitions)
		live := online(tp)
		if live == 0 {
			continue
		}
		share := rate / float64(live)
		var frac map[int32]float64
		if partitions {
			frac = fractionsOf(tp)
		}
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			if p.Leader < 0 {
				continue
			}
			if partitions {
				pk := partitionKey(tp.Name, p.ID)
				parts[pk] = &FlowNode{ID: pk, Kind: NodePartition, Name: strconv.Itoa(int(p.ID)), Count: 1, Partitions: 1, Rate: rate * frac[p.ID]}
				if q.Series {
					parts[pk].addProd(source.PartitionKey(tp.Name, p.ID), 1)
				}
				link(key, pk, LinkPartition).Rate += rate * frac[p.ID]
			}
			bk, b := broker(p.Leader)
			b.Rate += share
			b.Partitions++
			if !counted[p.Leader] {
				counted[p.Leader] = true
				b.Count++
			}
			if physical {
				link(key, bk, LinkLeader).Rate += share
				if q.Series {
					b.addProd(tp.Name, 1/float64(live)) // the share of the topic that it leads
				}
			}
			for _, r := range p.Replicas {
				if r != p.Leader && !slices.Contains(p.Offline, r) {
					fk, _, _ := brokerKey(r)
					replication[fk] += share
					out.Replication += share
				}
			}
		}
	}

	groupSeen := map[string]map[string]bool{}
	readers := map[string]map[string]bool{}
	seenGroups := map[string]bool{}
	for i, g := range pairs {
		tp := scope[g.Topic]
		state := in.Topology.Group(g.Group)
		_, st := judge(g, in.reads(g.Group))
		pc, pcOK := in.catchOf(g, state)
		count := func(t *tally) {
			t.addPair(g, st)
			if pcOK {
				t.cu.add(pc)
			}
		}
		seenGroups[g.Group] = true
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
		gk, gkind, gname := groupKey(g.Group)
		out.pairs[flowLinkKey{tk, gk}] += g.Rate
		gn := groups[gk]
		if gn == nil {
			gn = &FlowNode{ID: gk, Kind: gkind, Name: gname, Copies: &Copies{}}
			groups[gk] = gn
		}
		if groupSeen[gk] == nil {
			groupSeen[gk] = map[string]bool{}
		}
		if !groupSeen[gk][g.Group] {
			groupSeen[gk][g.Group] = true
			gn.Count++
			if state != nil {
				gn.Members += len(state.Members)
			}
		}
		gn.Rate += g.Rate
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
		live := online(tp)
		if live == 0 {
			continue
		}
		own := owners(state, g.Topic)
		share := state != nil && state.Type == "share"
		var frac map[int32]float64
		if partitions {
			frac = fractionsOf(tp)
		}
		lag := float64(g.Lag) / float64(live)
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			if p.Leader < 0 {
				continue
			}
			part := 1 / float64(live)
			if partitions {
				part = frac[p.ID]
			}
			rate := g.Rate / float64(live) // not g.Rate * part: the same figures, to the last digit, as before
			if partitions {
				rate = g.Rate * part
			}
			// A share group has no commit, so no rate read: its ribbons carry what its partition produces, an
			// estimate that the link says (Approx). The nodes keep the rate measured.
			ribbon, approx := rate, share && g.Rate == 0
			if approx {
				ribbon = in.Rates[g.Topic] * part
			}
			pk := partitionKey(g.Topic, p.ID)
			if pn := parts[pk]; pn != nil {
				pn.Read += rate
				pn.lag += lag
			}
			// A partition is read by the member that holds it, by several members of a share group, each a share
			// of it; by the group alone when no member holds it.
			held := own[p.ID]
			readers := max(1, len(held))
			for h := 0; h < readers; h++ {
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
						mn.Leader = q.Leader != nil && q.Leader(g.Group) == mb.ID
					}
					mn.Rate += pr
					if q.Series {
						mn.addRead(pairKey, part/float64(readers)) // its share of the partitions of the pair, the measured one as its figure
					}
					mn.bytes.addMeasured(&in, g.Topic, pr, !g.RateUnknown)
					mn.lag += pl
					mn.Partitions++
					if mn.pair != i+1 {
						mn.pair = i + 1
						count(&mn.tally)
					}
					if mb != nil && len(mn.Assigned) < maxAssigned {
						mn.Assigned = append(mn.Assigned, source.PartitionKey(g.Topic, p.ID))
					}
					readLink(link(target, gk, LinkMember), "", lr, pl, i, count, approx)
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
					if q.Series && physical {
						b.addRead(pairKey, part*w/float64(readers)) // what leaves it: the partitions read from this copy
					}
					cross := rack != "" && ix.rack[id] != rack
					if physical {
						l := link(bk, target, LinkRead)
						readLink(l, tk, lr*w, pl*w, i, count, approx)
						// Each copy that may serve the partition says so; the reader and the flow count the partition once.
						l.Copies.add(kind, cross)
					}
					if k == 0 && h == 0 {
						if mn != nil {
							mn.Copies.add(kind, cross)
						}
						gn.Copies.add(kind, cross)
						out.Copies.add(kind, cross)
					} else if k == 0 && mn != nil {
						mn.Copies.add(kind, cross)
					}
				}
				switch {
				case partitions:
					readLink(link(pk, target, LinkRead), tk, lr, pl, i, count, approx)
				case !physical:
					readLink(link(tk, target, LinkRead), tk, lr, pl, i, count, approx)
				}
			}
		}
	}

	for _, n := range topics {
		out.TopicsTotal += n.Count
		n.settle()
	}
	if family != nil && family.Count > 0 {
		family.settle()
		out.Scope = append(out.Scope, *family)
	}
	for key, n := range brokers {
		out.BrokersTotal += n.Count
		n.Replication = replication[key]
	}
	out.GroupsTotal = len(seenGroups)
	// The coordinators of the groups of the flow: each broker node (a rack node, at the level of the cluster) counts the groups its
	// brokers coordinate; on the flow of one group the broker that coordinates it is marked.
	for name := range seenGroups {
		g := in.Topology.Group(name)
		if g == nil {
			continue
		}
		key, _, _ := brokerKey(g.Coordinator)
		if n := brokers[key]; n != nil {
			n.Coordinates++
			n.Coordinator = n.Coordinator || (out.Level == LevelGroup && name == out.Name)
		}
	}
	for _, n := range groups {
		n.settle()
	}
	for _, n := range members {
		n.Lag += int64(math.Round(n.lag))
		n.settle()
		if n.Count > 0 {
			out.ConsumersTotal++
		}
	}
	for _, n := range parts {
		n.Lag += int64(math.Round(n.lag))
	}
	var topicFold, brokerFold, memberFold, groupFold map[string]string
	out.Topics, topicFold = fold(topics, limit, "others:topics")
	switch {
	case physical:
		out.Brokers, brokerFold = fold(brokers, maxNodes, "others:brokers")
	case partitions:
		out.Brokers, brokerFold = fold(parts, maxNodes, "others:partitions")
	}
	out.Members, memberFold = fold(members, maxNodes, "others:members")
	out.Groups, groupFold = fold(groups, limit, "others:groups")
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
	merged := map[flowLinkKey]*FlowLink{}
	for k, l := range links {
		source, target := move(k.source), move(k.target)
		m := merged[flowLinkKey{source, target}]
		if m == nil {
			m = &FlowLink{Source: source, Target: target, Kind: l.Kind}
			merged[flowLinkKey{source, target}] = m
		}
		m.Rate += l.Rate
		m.lag += l.lag
		m.tally.merge(l.tally)
		m.Approx = m.Approx || l.Approx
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
		p := FlowNode{ID: "p:" + n.ID, Kind: NodeProducers, Name: n.Name, Rate: n.Rate, BytesRate: n.BytesRate, BytesPartial: n.BytesPartial, Uncounted: true}
		out.Producers = append(out.Producers, p)
		out.Links = append(out.Links, FlowLink{Source: p.ID, Target: n.ID, Kind: LinkProduced, Rate: n.Rate})
	}
	for _, l := range merged {
		l.Lag = int64(math.Round(l.lag))
		if l.Kind == LinkRead || l.Kind == LinkMember {
			l.State, l.Pairs, l.Trouble, l.Delay = l.tally.state(), l.tally.pairs(), l.tally.trouble(), estimate(l.Lag, l.Rate)
			l.CatchUp = l.tally.cu.value(false)
		}
		if l.Kind == LinkRead {
			l.Topics = slices.Sorted(maps.Keys(l.topics))
		}
		out.Links = append(out.Links, *l)
	}
	if physical && q.Replication {
		rate := func(t string) (float64, bool) { r, ok := in.Rates[t]; return r, ok && !in.RateUnknown[t] }
		out.Links = append(out.Links, ReplicaLinks(replicated, rate, ix.rack).flowLinks(cluster, q.Broker)...)
	}
	slices.SortFunc(out.Links, func(a, b FlowLink) int {
		return cmp.Or(cmp.Compare(a.Source, b.Source), cmp.Compare(a.Target, b.Target))
	})
	return out
}

// partitionKey is the id of the node of a partition.
func partitionKey(topic string, partition int32) string {
	return "pa:" + topic + "/" + strconv.Itoa(int(partition))
}

// readLink adds what a partition of the pair i carries to a link, counting the pair once in its tally; a read link
// also keeps the topic node it carries the reads of, and its copies.
func readLink(l *FlowLink, topic string, rate, lag float64, i int, count func(*tally), approx bool) {
	l.Rate += rate
	l.Approx = l.Approx || approx
	l.lag += lag
	if l.pair != i+1 {
		l.pair = i + 1
		count(&l.tally)
	}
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
// group_commit of group and topic pairs, a member its share of each, a broker the share read from it; the lag, for the nodes that
// tell one (Lag), adds up the series group_lag of the same pairs, with the same weights. The parts are the busiest first.
type NodeSeries struct {
	Produced []SeriesPart
	Read     []SeriesPart
	// Intake is what the topics of the pairs of a group, or a family of groups, produce, to set against what is read: the
	// same pairs as Read, the key of each being the pair, "group|topic" (a topic name has no "|"); a topic read by several
	// of the pairs counts once for each, as the lag of the node adds up the lag of each pair. A member has none.
	Intake    []SeriesPart
	Lag       bool
	Partition bool
}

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
			if n.Kind == NodeOthers || (len(n.prod) == 0 && len(n.read) == 0) {
				continue
			}
			out[n.ID] = NodeSeries{
				Produced:  parts(n.prod),
				Read:      parts(n.read),
				Intake:    parts(n.intake),
				Lag:       n.Kind == NodeGroup || n.Kind == NodeGroupFamily || n.Kind == NodeMember,
				Partition: n.Kind == NodePartition,
			}
		}
	}
	return out
}

// CountProducers counts the producers of each node whose topics all have an
// answer in ids: the distinct IDs seen on them, a producer writing to several
// topics of a family counting once.
func (f *Flow) CountProducers(ids map[string][]int64) {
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
		}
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
	if delay != nil {
		w.delay = *delay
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
	rate := n.Rate
	if n.consumed > 0 || n.Kind == NodeFamily || n.Kind == NodeTopic {
		rate = n.consumed // a topic is late on what is consumed, not produced
	}
	n.State, n.Pairs, n.Trouble = n.tally.state(), n.tally.pairs(), n.tally.trouble()
	if n.worst != nil {
		n.WorstTopic = n.worst.topic
	}
	n.BytesRate, n.BytesPartial = n.bytes.value()
	n.LagBytes, n.LagBytesPartial = n.lagBytes.value()
	n.LagUnknown = n.unread > 0 && n.unread == len(n.topicsOf)
	if n.Pairs > 0 {
		n.Delay = estimate(n.Lag, rate)
		n.CatchUp = n.tally.cu.value(n.Kind == NodeGroup || n.Kind == NodeMember || n.Kind == NodeTopic)
	}
}

// fold keeps the limit first nodes, those in trouble first, then the busiest,
// and gathers the rest in one node. The map says where each folded node went.
func fold(nodes map[string]*FlowNode, limit int, others string) ([]FlowNode, map[string]string) {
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
		return 2
	}
	slices.SortFunc(list, func(a, b FlowNode) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(b.Rate+b.Read, a.Rate+a.Read), cmp.Compare(b.Partitions, a.Partitions), cmp.Compare(a.Name, b.Name))
	})
	if len(list) <= limit {
		return list, nil
	}
	rest := FlowNode{ID: others, Kind: NodeOthers, Name: others}
	moved := make(map[string]string, len(list)-limit)
	for _, n := range list[limit:] {
		moved[n.ID] = others
		rest.Count += n.Count
		rest.Partitions += n.Partitions
		rest.Members += n.Members
		rest.Readers += n.Readers
		rest.Rate += n.Rate
		rest.Read += n.Read
		rest.Replication += n.Replication
		rest.consumed += n.consumed
		rest.bytes.merge(n.bytes)
		rest.Lag += n.Lag
		rest.tally.merge(n.tally)
		if n.Copies != nil {
			if rest.Copies == nil {
				rest.Copies = &Copies{}
			}
			rest.Copies.merge(n.Copies)
		}
	}
	rest.settle()
	return append(list[:limit:limit], rest), moved
}

// Folded says whether the node of this id went into the "others" of its column.
func (f Flow) Folded(id string) bool { return f.folded[id] }

// FamilyView is one family of topics in the logical organization.
type FamilyView struct {
	Name       string `json:"name"`
	Topics     int    `json:"topics"`
	Partitions int    `json:"partitions"`
	Replicas   int    `json:"replicas"`
	Bytes      int64  `json:"bytes"`
	// Rate is what is produced into its topics, Read what its Groups read
	// of them, added up, both in msg/s: a topic read by two groups is read
	// twice as fast as it is produced.
	Rate float64 `json:"rate"`
	// BytesRate is Rate in bytes/s, an estimate (the rate of each topic times its mean size); absent when no
	// topic has a mean size, BytesPartial saying that a topic that has a rate and no mean size is not counted.
	BytesRate       *float64 `json:"bytes_rate,omitempty"`
	BytesPartial    bool     `json:"bytes_partial,omitempty"`
	Read            float64  `json:"read"`
	Groups          int      `json:"groups"`
	Lag             int64    `json:"lag"`
	Delay           *float64 `json:"delay,omitempty"`
	CatchUp         *CatchUp `json:"catchup,omitempty"`
	State           string   `json:"state,omitempty"`
	Pairs           int      `json:"pairs"`
	Trouble         int      `json:"trouble"`
	UnderReplicated int      `json:"under_replicated"`
	Offline         int      `json:"offline"`

	tally tally
	bytes bytesSum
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
		v.Partitions += len(tp.Partitions)
		v.Rate += in.Rates[tp.Name]
		v.bytes.addMeasured(&in, tp.Name, in.Rates[tp.Name], !in.RateUnknown[tp.Name])
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			v.Replicas += len(p.Replicas)
			switch {
			case p.Leader < 0:
				v.Offline++
			case len(p.ISR) < len(p.Replicas):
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
		_, st := judge(g, in.reads(g.Group))
		v.Lag += g.Lag
		v.Read += g.Rate
		v.tally.addPair(g, st)
		if pc, ok := in.catchOf(g, in.Topology.Group(g.Group)); ok {
			v.tally.cu.add(pc)
		}
	}
	out := make([]FamilyView, 0, len(byName))
	for _, v := range byName {
		v.State, v.Pairs, v.Trouble = v.tally.state(), v.tally.pairs(), v.tally.trouble()
		v.BytesRate, v.BytesPartial = v.bytes.value()
		if v.Pairs > 0 {
			v.Delay = estimate(v.Lag, v.Read)
			v.CatchUp = v.tally.cu.value(false)
		}
		out = append(out, *v)
	}
	slices.SortFunc(out, func(a, b FamilyView) int {
		return cmp.Or(cmp.Compare(b.Rate, a.Rate), cmp.Compare(b.Partitions, a.Partitions), cmp.Compare(a.Name, b.Name))
	})
	return out
}
