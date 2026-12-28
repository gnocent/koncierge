package sim

import (
	"fmt"
	"slices"
	"time"

	"koncierge/internal/offsetstream"
)

// The pieces of the preset suite (lot B3b of v32), the sim a: groups that lose their coordinator because the partition of
// __consumer_offsets they designate has a single copy and its broker falls, and a static member that left a group whose session
// has not ended.
const (
	// SuiteLostPartition is the partition of __consumer_offsets that has one copy, on SuiteLostBroker; SuiteLostGroups groups
	// designate it.
	SuiteLostPartition = int32(17)
	SuiteLostBroker    = int32(3)
	SuiteLostGroups    = 9
	// SuiteStatic is the group whose static member (rank SuiteStaticGone) is gone, with a session of 30 minutes.
	SuiteStatic     = "stock-reconciler"
	SuiteStaticGone = 2
	suiteSession    = 30 * time.Minute
)

// SuiteLostNames are the names of the groups whose coordinator is lost with SuiteLostBroker: each hashes to SuiteLostPartition.
func SuiteLostNames() []string {
	out := make([]string, 0, SuiteLostGroups)
	for k := 0; len(out) < SuiteLostGroups; k++ {
		if name := fmt.Sprintf("fulfilment-worker-%d", k); suiteHashes(name) == SuiteLostPartition {
			out = append(out, name)
		}
	}
	return out
}

func suiteHashes(name string) int32 { return javaAbsHash(name) % 50 }

// suiteOffsetsAssignment is the 50 partitions of __consumer_offsets over 12 brokers, three copies each, except
// SuiteLostPartition, which has one on SuiteLostBroker.
func suiteOffsetsAssignment() [][]int32 {
	const n, brokers = 50, 12
	out := make([][]int32, n)
	for p := range out {
		l := int32(1 + p%brokers)
		out[p] = []int32{l, 1 + l%brokers, 1 + (l+1)%brokers}
	}
	out[SuiteLostPartition] = []int32{SuiteLostBroker}
	return out
}

// suiteCoordinators puts the single-copy partition in the spec and the nine groups that designate it, each on the topic.
func suiteCoordinators(s *Spec, topic string) {
	for i := range s.Topics {
		if s.Topics[i].Name == offsetsTopic {
			s.Topics[i] = TopicSpec{Name: offsetsTopic, Assignment: suiteOffsetsAssignment(), MinISR: 1, Compact: true, Internal: true}
		}
	}
	for _, name := range SuiteLostNames() {
		s.Groups = append(s.Groups, GroupSpec{Name: name, Topics: []string{topic}, Members: 2})
	}
}

// suiteStatic is a group of three static members on the topic whose session is of 30 minutes; LoseMember takes the last away.
func suiteStatic(topic string) GroupSpec {
	return GroupSpec{Name: SuiteStatic, Topics: []string{topic}, Members: 3, Instances: []string{"pod-0", "pod-1", "pod-2"},
		CommitEvery: suiteCommitEvery, SessionTimeout: suiteSession}
}

// rankOf is the rank of the member that partition i of a topic of n partitions is dealt to, k being its place among all the partitions
// of the group: in turn, or ranged, as the range assignor of Kafka does (each topic is cut into runs of partitions from the first member).
func rankOf(ranged bool, k, i, n, members int) int {
	if !ranged {
		return k % members
	}
	per, more := n/members, n%members // the first more members hold one more
	if i < more*(per+1) {
		return i / (per + 1)
	}
	return more + (i-more*(per+1))/per
}

// partitionsOfRanks are the partitions that the members of the given ranks are dealt, as members does.
func (c *Cluster) partitionsOfRanks(ranks []int, members int, ranged bool, topics []string, idle map[string]bool) []tpart {
	var out []tpart
	k := 0
	for _, name := range topics {
		if idle[name] {
			continue
		}
		parts := c.byName[name].parts
		for i, p := range parts {
			for _, r := range ranks {
				if rankOf(ranged, k, i, len(parts), members) == r {
					out = append(out, tpart{name, p.id})
				}
			}
			k++
		}
	}
	return out
}

// keptForgets bounds the aggregates of erased positions the stream of the simulator keeps.
const keptForgets = 10_000

// forgot notes in the stream the null values that erase partitions positions of g on a topic (mu held), as the real stream
// aggregates them: it held a position for them when the group committed since it began, and tells when it last did.
func (c *Cluster) forgot(g *group, topic string, partitions int, at time.Time) {
	if c.offsets == nil || partitions <= 0 {
		return
	}
	o := c.offsets
	o.forgetSeq++
	f := offsetstream.Forgotten{Seq: o.forgetSeq, Group: g.name, Topic: topic, From: at, To: at, Partitions: partitions}
	if last := c.lastRound(g, at); !last.IsZero() {
		f.Held, f.LastCommit = partitions, last
	}
	o.forgets = append(o.forgets, f)
	if len(o.forgets) > keptForgets {
		o.forgets = o.forgets[len(o.forgets)-keptForgets:]
	}
}

// ForgetsSince gives the aggregates of erased positions with a Seq above seq, and how many were dropped (none here).
func (s *OffsetStream) ForgetsSince(seq uint64) ([]offsetstream.Forgotten, uint64) {
	s.c.sync()
	s.c.mu.Lock()
	defer s.c.mu.Unlock()
	var out []offsetstream.Forgotten
	if s.c.offsets != nil {
		for _, f := range s.c.offsets.forgets {
			if f.Seq > seq {
				out = append(out, f)
			}
		}
	}
	return out, 0
}

// Reprocess gives what a group would read again after a hard stop: the messages that its topics take in one period of
// validation, and that period (a group that is stopped, or has no round yet, has none).
func (s *OffsetStream) Reprocess(name string) (uint64, int64, bool) {
	s.c.sync()
	s.c.mu.Lock()
	defer s.c.mu.Unlock()
	g := s.c.byGroup[name]
	if g == nil || s.c.lastRound(g, s.c.now()).IsZero() {
		return 0, 0, false
	}
	p := g.period()
	return uint64(s.c.groupRate(g) * p.Seconds()), p.Milliseconds(), true
}

// EraseOffsets erases the positions of a group on a topic without Koncierge, as an expiry or an administration tool does: Kafka
// writes the null values, the group no longer reads the topic. It has no member when the cause is an expiry.
func (c *Cluster) EraseOffsets(name, topic string) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	g := c.byGroup[name]
	if g == nil || !slices.Contains(g.topics, topic) {
		return fmt.Errorf("sim: group %q does not read %q", name, topic)
	}
	c.forgot(g, topic, len(c.byName[topic].parts), c.now())
	g.topics = slices.DeleteFunc(g.topics, func(s string) bool { return s == topic })
	delete(g.anchors, topic)
	return nil
}

// ExpireGroup erases every position of a group that has no member and Kafka forgets it, as it does an empty group whose
// positions have all expired: the null values come with the group's own (Whole) and the next list no longer has it.
func (c *Cluster) ExpireGroup(name string) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	g := c.byGroup[name]
	if g == nil || g.behaviour != Stopped {
		return fmt.Errorf("sim: group %q is not an empty group", name)
	}
	now := c.now()
	for _, topic := range g.topics {
		c.forgot(g, topic, len(c.byName[topic].parts), now)
		if o := c.offsets; o != nil && len(o.forgets) > 0 {
			o.forgets[len(o.forgets)-1].Whole = true
		}
	}
	c.groups = slices.DeleteFunc(c.groups, func(x *group) bool { return x == g })
	delete(c.byGroup, name)
	return nil
}

// LoseMember stops the member of that rank: its partitions are no longer committed from the last round, while Kafka still
// lists it (its session has not ended) and the others go on.
func (c *Cluster) LoseMember(name string, rank int) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	g := c.byGroup[name]
	if g == nil || rank < 0 || rank >= g.members {
		return fmt.Errorf("sim: group %q has no member %d", name, rank)
	}
	now := c.now()
	c.reanchor(g, now)
	if g.frozenAt.IsZero() {
		g.frozenAt = now.Truncate(g.period())
	}
	if g.frozen == nil {
		g.frozen = map[tpart]bool{}
	}
	for _, id := range c.partitionsOfRanks([]int{rank}, g.members, g.ranged, g.topics, g.idle) {
		g.frozen[id] = true
	}
	return nil
}

// The names of the groups of the stream of the preset suite: SuiteExpired has no member and no position held (its positions
// expire), SuiteDeleted committed until a few hours before its positions were erased, SuiteReprocess commits every four minutes,
// SuiteRange has the assignor that stops everyone and loses a member and gets it back (two rebalances) every 6 h 51, seven in a day.
const (
	SuiteExpired   = "billing-archive"
	SuiteDeleted   = "ledger-replayer"
	SuiteReprocess = "invoice-batcher"
	// SuiteVanished is empty like SuiteExpired, and Kafka forgets the group itself with its positions: it leaves the list.
	SuiteVanished = "nightly-export"
	SuiteRange    = "carrier-sync"
	// suiteCommitEvery is the time between two validations of the groups that commit slowly.
	suiteCommitEvery = 4 * time.Minute
)

// suiteStream adds the groups of the stream (positions erased, validation every four minutes, assignor range) over the topics
// and their steps, played as the clock of the cluster passes them (a replay of 24 hours).
func suiteStream(s *Spec, expired, live, rate string) {
	s.Groups = append(s.Groups,
		GroupSpec{Name: SuiteExpired, Topics: []string{expired}, Behaviour: Stopped, Lag: 400},
		GroupSpec{Name: SuiteVanished, Topics: []string{expired}, Behaviour: Stopped, Lag: 400},
		GroupSpec{Name: SuiteDeleted, Topics: []string{live}, Members: 2},
		GroupSpec{Name: SuiteReprocess, Topics: []string{rate}, Members: 2, CommitEvery: suiteCommitEvery},
		GroupSpec{Name: SuiteRange, Topics: []string{rate}, Members: 3, Protocol: "range", RebalanceEvery: 48 * time.Hour / 7})
	s.Script = append(s.Script,
		Step{18 * time.Hour, func(c *Cluster) { _ = c.EraseOffsets(SuiteExpired, expired) }},
		Step{19 * time.Hour, func(c *Cluster) { _ = c.ExpireGroup(SuiteVanished) }},
		Step{19*time.Hour + 30*time.Minute, func(c *Cluster) { _ = c.SetGroupBehaviour(SuiteDeleted, Stopped) }},
		Step{20 * time.Hour, func(c *Cluster) { _ = c.EraseOffsets(SuiteDeleted, live) }},
		Step{23*time.Hour + 45*time.Minute, func(c *Cluster) { _ = c.LoseMember(SuiteStatic, SuiteStaticGone) }})
}

// suiteOffsetsRetention is offsets.retention.minutes of the brokers of the preset suite: twelve hours.
const suiteOffsetsRetention = "720"

// SuiteBrokerDownAt is the time, in the replay of the preset suite, at which SuiteLostBroker falls (ten minutes before its end).
const SuiteBrokerDownAt = 23*time.Hour + 50*time.Minute

// suiteSpec is the preset suite (lot B3b of v32): small with its twelve brokers, the nine groups that lose their coordinator
// with broker 3, the static member gone, and the groups of the stream (positions erased, validation every four minutes, assignor
// range). It is replayed over 24 hours.
func suiteSpec() Spec {
	s := smallSpec()
	// The brokers say the retention of the offsets (twelve hours, shorter than the 18 hours of silence of SuiteExpired and longer
	// than the half hour of SuiteDeleted): the cause of an erasure can be proved, expired for the first, not for the second.
	s.BrokerConfig = map[string]string{"offsets.retention.minutes": suiteOffsetsRetention}
	suiteCoordinators(&s, "orders")
	s.Groups = append(s.Groups, suiteStatic("clickstream"))
	suiteStream(&s, "audit-log", "payments", "orders")
	s.Script = append(s.Script, Step{SuiteBrokerDownAt, func(c *Cluster) { _ = c.BrokerDown(SuiteLostBroker) }})
	return s
}
