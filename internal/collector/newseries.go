package collector

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// The series of the v28 (lot 6), kept like the other aggregates over retention.aggregates. A per-partition series
// costs a key a partition: 75,000 partitions written every 5 min cost half of the series at full retention (the
// measure of 23/11), so the two of the partitions are lighter than the others.
const (
	KindPartBytes   = "part_bytes"   // per partition ("topic/p"), bytes of its replicas, a point an hour (StepHour)
	KindPartReaders = "part_readers" // per partition ("topic/p"), groups that read it, 5 min, written when it changes
	KindGroupParts  = "group_parts"  // per group, partitions where it has a position, 5 min
	// KindBrokerEst is a counter per "broker|name": what the brokers take in and give out, estimated from the ends of
	// the partitions they lead and from the positions of the groups, since the start of this run, 5 min. The names are
	// those of the metrics of the agents: bytes_in, bytes_out, messages_in, messages_out; and bytes_replicated, messages_replicated,
	// what a broker takes in as a follower (the same rise, counted at each broker that copies the partition); and bytes_served, what
	// it sends to the followers of the partitions it leads (the rise, once a follower). The bytes count only the messages of
	// a known mean size: unsized_in, unsized_out, unsized_replicated and unsized_served count the messages that the bytes of the
	// same name leave out (UnsizedKey). Data written before them has no such series, and its bytes are read as whole.
	KindBrokerEst = "broker_est"
	// KindTopicEst is a counter per topic (key: its name): the bytes produced into it, as estimated for the brokers that
	// lead it (the bytes_in of broker_est, summed by topic), since the start of this run, 5 min. Not taken up at a restart:
	// the counter starts again from zero, so the first slot of a run underestimates the rate and never inflates it.
	KindTopicEst = "topic_est"
)

// route is what the last capture of the topology says of the partitions of a topic, to attribute what a reading finds
// to the broker that leads them.
type route struct {
	leader []int32 // by partition, -1 for none
	// followers is, by partition, the brokers that copy it: its replicas but the leader, those that are not offline. As in
	// diag.ReplicaLinks, one outside the ISR or being added counts as well (it fetches), and a broker that is down none.
	followers [][]int32
	perMsg    []float64 // estimated bytes of a message, 0 when unknown or for a compacted topic (its offsets count what it removed)
	sized     float64   // bytes of the biggest replicas of the partitions that have a perMsg, and the messages they hold: the mean of the topic
	sizedHeld float64
}

// The counters of a broker, in the order of their keys.
const (
	estBytesIn = iota
	estBytesOut
	estMsgsIn
	estMsgsOut
	estBytesRepl // taken in as a follower, from the leaders of the partitions it copies
	estMsgsRepl
	estBytesServed // sent to the followers of the partitions it leads
	estUnsizedIn   // messages that the bytes above leave out, their size being unknown
	estUnsizedOut
	estUnsizedRepl
	estUnsizedServed
	estCounters
)

var estNames = [estCounters]string{"bytes_in", "bytes_out", "messages_in", "messages_out", "bytes_replicated", "messages_replicated", "bytes_served",
	"unsized_in", "unsized_out", "unsized_replicated", "unsized_served"}

// UnsizedKey is the key of broker_est that counts the messages which the bytes of key leave out, "" for a key that
// counts no bytes. Where it rose and the bytes did not, the bytes are not measured; where both rose, they are partial.
func UnsizedKey(key string) string {
	id, name, _ := strings.Cut(key, "|")
	if of, ok := strings.CutPrefix(name, "bytes_"); ok {
		return id + "|unsized_" + of
	}
	return ""
}

// brokerEst holds the counters of one broker.
type brokerEst struct {
	// known says that the configuration of the broker was read once, and aware (its replica.selector.class) what it said then:
	// the consumers of such a broker read the copy of their rack, not the leader, so nothing is said of what it gives out. A
	// configuration that is not there (not read yet, not in this capture) leaves what was known; while none ever was, nothing is
	// said of what is given out either.
	known, aware bool
	n            [estCounters]float64
	keys         [estCounters]string
}

func newBrokerEst(id int32) *brokerEst {
	k := strconv.Itoa(int(id)) + "|"
	b := &brokerEst{}
	for i, name := range estNames {
		b.keys[i] = k + name
	}
	return b
}

// told says that what the consumers read from the broker is told: its configuration says they read its leaders.
func (b *brokerEst) told() bool { return b.known && !b.aware }

// estimate adds n messages of the partition p, taken in (read false) or read by a group, to the counters of its leader.
// It returns the bytes it counted as taken in for the topic (0 for a read, for a leader that has no counters, for a compacted
// topic): a partition with no size of its own counts at the mean of the others, while the counters of the brokers, which
// say "at least", do not.
// The caller holds bufMu.
func (c *Cluster) estimate(r *route, p int32, n int64, read bool) float64 {
	if p < 0 || int(p) >= len(r.leader) {
		return 0
	}
	b := c.est[r.leader[p]]
	if b == nil {
		return 0
	}
	bytes := float64(n) * r.perMsg[p]
	var unsized float64
	if r.perMsg[p] == 0 {
		unsized = float64(n)
	}
	if read {
		if b.told() {
			b.n[estMsgsOut] += float64(n)
			b.n[estBytesOut] += bytes
			b.n[estUnsizedOut] += unsized
		}
		return 0
	}
	b.n[estMsgsIn] += float64(n)
	b.n[estBytesIn] += bytes
	b.n[estUnsizedIn] += unsized
	b.n[estUnsizedServed] += unsized * float64(len(r.followers[p]))
	b.n[estBytesServed] += bytes * float64(len(r.followers[p]))
	for _, f := range r.followers[p] {
		if fb := c.est[f]; fb != nil {
			fb.n[estMsgsRepl] += float64(n)
			fb.n[estBytesRepl] += bytes
			fb.n[estUnsizedRepl] += unsized
		}
	}
	if r.perMsg[p] == 0 && r.sizedHeld > 0 {
		return float64(n) * r.sized / r.sizedHeld
	}
	return bytes
}

// writeEstimates adds the counters of the brokers to their series, at t (seconds). Of a broker in mute the ends of the
// partitions it leads were not read: its counters that rest on them are not written, a flat one would read as no
// traffic. What it copies is counted from the ends of the other leaders. The caller holds bufMu.
func (c *Cluster) writeEstimates(t int64, mute []int32) {
	// One point a topic of the last topology: a topic that is gone leaves the table and is not written any more.
	for topic := range c.routes {
		c.aggTopicEst.Add(topic, t, int64(c.topicEst[topic]))
	}
	for topic := range c.topicEst {
		if _, ok := c.routes[topic]; !ok {
			delete(c.topicEst, topic)
		}
	}
	for id, b := range c.est {
		silent := slices.Contains(mute, id)
		for i, key := range b.keys {
			if silent && i != estBytesRepl && i != estMsgsRepl && i != estUnsizedRepl {
				continue
			}
			if (i == estBytesOut || i == estMsgsOut || i == estUnsizedOut) && !b.told() {
				continue
			}
			c.aggBrokerEst.Add(key, t, int64(b.n[i]))
		}
	}
}

// restoreEstimates takes the counters up where the last run left them, when it wrote them less than an hour ago: they
// count since the start of a run, and a run that lasted less than a slice of 5 min would leave a value that the next
// one passes within its first slice, a speed that is not true. Taken up, the counters only rise, and the stop is no
// more than a time without increase. Before the first reading, so that nothing is written yet.
func (c *Cluster) restoreEstimates(ctx context.Context) {
	now := c.clk.Now().Unix()
	keys, err := c.hist.SeriesKeys(ctx, KindBrokerEst, now-spanHour, now, StepAgg)
	if err != nil || len(keys) == 0 {
		return
	}
	last, err := c.LastValues(ctx, KindBrokerEst, keys, StepAgg, now-spanHour, now)
	if err != nil {
		c.log.Warn("estimates not taken up", "err", err)
		return
	}
	c.bufMu.Lock()
	defer c.bufMu.Unlock()
	for key, v := range last {
		idStr, name, ok := strings.Cut(key, "|")
		id, err := strconv.Atoi(idStr)
		i := slices.Index(estNames[:], name)
		if !ok || err != nil || i < 0 {
			continue
		}
		b := c.est[int32(id)]
		if b == nil {
			b = newBrokerEst(int32(id))
			c.est[int32(id)] = b
		}
		b.n[i] = float64(v)
	}
}

// readerRecall is how many slices of 5 min a count of readers may stand unwritten: the point of recall that it gets
// after an hour keeps a curve from being empty where nothing changed.
const readerRecall = int32(spanHour / int64(StepAgg))

// readersUnknown is what part_readers keeps where it cannot tell (the list of the groups is partial, a group that was
// not described may read the topic): not a count, so that the measure before it is no longer held over the gap.
const readersUnknown = -1

// readerMemo follows the count of readers of a partition: the last one written and its slice of 5 min (0 for none), and
// the lowest count seen since the slice began, which is what a slice keeps (a rebalance of a minute leaves its trough).
type readerMemo struct {
	written, writtenSlice int32
	low, lowSlice         int32
}

// spanOf is the span of a block of a series of step seconds: a day for the aggregates and the hour, an hour for the others.
func spanOf(step int32) int64 {
	if step >= StepAgg {
		return spanDay
	}
	return spanHour
}

// partCell is what one capture of the topology says of one partition.
type partCell struct {
	bytes   int64 // the sum of its replicas, -1 while none has told its size
	readers int32 // the groups with a member assigned to it
	last    int32 // the group counted last (its index + 1), so that a group counts once
	biggest int64 // its biggest replica, which a message of it is estimated from
}

// commitRef names the position of a group on a partition.
type commitRef struct {
	group, topic string
	partition    int32
}

// noteAdvance remembers that the position of a manual group moved forward on a partition during the slice of 5
// minutes of t (seconds): such a group has no member, its reading is told by its commits. The slice before is kept
// too: at the start of a slice the group has not committed yet, and it is no less a reader for that. The caller holds bufMu.
func (c *Cluster) noteAdvance(ref commitRef, t int64) {
	switch slot := t / int64(StepAgg); {
	case slot == c.advancedSlot:
	case slot == c.advancedSlot+1:
		c.advancedPrev, c.advanced = c.advanced, c.advancedPrev
		clear(c.advanced)
		c.advancedSlot = slot
	default:
		clear(c.advancedPrev)
		clear(c.advanced)
		c.advancedSlot = slot
	}
	if c.advanced == nil {
		c.advanced = map[commitRef]struct{}{}
	}
	c.advanced[ref] = struct{}{}
}

// readsOf calls f for every position of a manual group that moved forward in the slice of at (seconds) or in the one
// before it, once. The caller holds bufMu.
func (c *Cluster) readsOf(at int64, f func(commitRef)) {
	slot := at / int64(StepAgg)
	switch {
	case slot == c.advancedSlot:
		for ref := range c.advancedPrev {
			f(ref)
		}
		for ref := range c.advanced {
			if _, again := c.advancedPrev[ref]; !again {
				f(ref)
			}
		}
	case slot == c.advancedSlot+1:
		for ref := range c.advanced {
			f(ref)
		}
	}
}

// partPlan is what a capture of the topology says of its partitions, made before the lock that guards the buffers.
type partPlan struct {
	cells    map[string][]partCell
	routes   map[string]*route
	unknown  bool            // the readers are not known for any topic
	blind    map[string]bool // the topics whose readers are not known
	brokers  []partBroker
	complete bool
}

// partBroker is what a capture says of the configuration of a broker.
type partBroker struct {
	id           int32
	known, aware bool
}

// planPartitions reads a capture: the size of each partition (only when every log dir answered, as for topic_bytes: a
// size short of a broker would read as messages gone), the groups that have it assigned, and the table that attributes
// what the offsets say to the leader of each partition (route). A group that was not described may read any topic it has
// positions on, and when the list of the groups is partial any topic: their readers are not known. o is the last offsets
// reading, nil before the first.
func planPartitions(t *source.Topology, complete bool, o *source.OffsetsSample) *partPlan {
	var commits map[string]map[string]map[int32]int64
	if o != nil {
		commits = o.Commits
	}
	p := &partPlan{cells: make(map[string][]partCell, len(t.Topics)), routes: make(map[string]*route, len(t.Topics)), complete: complete,
		unknown: t.GroupsIncomplete, blind: map[string]bool{}}
	for i := range t.Topics {
		cs := make([]partCell, len(t.Topics[i].Partitions))
		for j := range cs {
			cs[j].bytes = -1
		}
		p.cells[t.Topics[i].Name] = cs
	}
	for i := range t.ReplicaSizes {
		rs := &t.ReplicaSizes[i]
		if cs := p.cells[rs.Topic]; rs.Partition >= 0 && int(rs.Partition) < len(cs) {
			cell := &cs[rs.Partition]
			cell.bytes = max(cell.bytes, 0) + rs.Size
			cell.biggest = max(cell.biggest, rs.Size)
		}
	}
	for gi := range t.Groups {
		g := &t.Groups[gi]
		if g.Undescribed {
			if commits == nil {
				p.unknown = true
			}
			for topic := range commits[g.Name] {
				p.blind[topic] = true
			}
			continue
		}
		for m := range g.Members {
			for topic, parts := range g.Members[m].Assigned {
				cs := p.cells[topic]
				for _, id := range parts {
					if id >= 0 && int(id) < len(cs) && cs[id].last != int32(gi)+1 {
						cs[id].readers++
						cs[id].last = int32(gi) + 1
					}
				}
			}
		}
	}
	for i := range t.Topics {
		tp := &t.Topics[i]
		cs := p.cells[tp.Name]
		r := &route{leader: make([]int32, len(cs)), followers: make([][]int32, len(cs)), perMsg: make([]float64, len(cs))}
		for j := range r.leader {
			r.leader[j] = -1
		}
		compacted := strings.Contains(tp.Config["cleanup.policy"], "compact") || tp.RemoteStorage // tiered storage: its offsets count what the remote tier holds, its sizes do not
		// One slice for the followers of all the partitions of the topic, cut by partition: at 100 000 partitions an append by
		// partition is as many small allocations at every capture.
		replicas := 0
		for j := range tp.Partitions {
			replicas += len(tp.Partitions[j].Replicas)
		}
		back := make([]int32, 0, replicas)
		for j := range tp.Partitions {
			part := &tp.Partitions[j]
			if part.ID < 0 || int(part.ID) >= len(cs) {
				continue
			}
			r.leader[part.ID] = part.Leader
			if part.Leader >= 0 {
				from := len(back)
				for _, f := range part.Replicas {
					if f != part.Leader && !slices.Contains(part.Offline, f) {
						back = append(back, f)
					}
				}
				r.followers[part.ID] = back[from:len(back):len(back)]
			}
			if o == nil || compacted {
				continue
			}
			if start, ok := o.Start[tp.Name][part.ID]; ok {
				if held := o.End[tp.Name][part.ID] - start; held > 0 && cs[part.ID].biggest > 0 {
					r.perMsg[part.ID] = float64(cs[part.ID].biggest) / float64(held)
					r.sized += float64(cs[part.ID].biggest)
					r.sizedHeld += float64(held)
				}
			}
		}
		p.routes[tp.Name] = r
	}
	for i := range t.Brokers {
		b := &t.Brokers[i]
		p.brokers = append(p.brokers, partBroker{id: b.ID, known: len(b.Config) > 0, aware: strings.TrimSpace(b.Config["replica.selector.class"]) == source.RackAwareSelector})
	}
	return p
}

// feedPartitions writes what a plan says, at the instant at (seconds) of the capture: the size of the partitions at the
// first capture of each hour, and their readers when the lowest count of the slice changes. The caller holds bufMu.
func (c *Cluster) feedPartitions(t *source.Topology, p *partPlan, at int64) {
	c.routes = p.routes
	if c.est == nil {
		c.est = map[int32]*brokerEst{}
	}
	for _, b := range p.brokers {
		e := c.est[b.id]
		if e == nil {
			e = newBrokerEst(b.id)
			c.est[b.id] = e
		}
		if b.known {
			e.known, e.aware = true, b.aware
		}
	}
	// A group counts where a member has the partition assigned, or, for a manual group, where its position moved forward.
	c.readsOf(at, func(ref commitRef) {
		if cs := p.cells[ref.topic]; ref.partition >= 0 && int(ref.partition) < len(cs) {
			cs[ref.partition].readers++
		}
	})
	hour, slice := at/int64(StepHour), int32(at/int64(StepAgg))
	sized, wrote := p.complete && hour != c.partBytesHour, false
	memos := make(map[string][]readerMemo, len(t.Topics))
	for i := range t.Topics {
		topic := t.Topics[i].Name
		memo := c.readerMemo[topic]
		if len(memo) != len(p.cells[topic]) {
			memo = make([]readerMemo, len(p.cells[topic]))
		}
		memos[topic] = memo
		known := !p.unknown && !p.blind[topic]
		for j, cell := range p.cells[topic] {
			key := source.PartitionKey(topic, int32(j))
			if sized && cell.bytes >= 0 {
				c.aggPartBytes.Add(key, at, cell.bytes)
				wrote = true
			}
			cur := cell.readers
			if !known {
				cur = readersUnknown
			}
			m := &memo[j]
			if m.lowSlice != slice {
				m.low, m.lowSlice = cur, slice
			} else {
				m.low = min(m.low, cur)
			}
			if m.writtenSlice == 0 || (m.writtenSlice == slice && m.low < m.written) || (m.writtenSlice != slice && m.low != m.written) || slice-m.writtenSlice >= readerRecall {
				c.aggPartReaders.Add(key, at, int64(m.low))
				m.written, m.writtenSlice = m.low, slice
			}
		}
	}
	c.readerMemo = memos
	if wrote {
		c.partBytesHour = hour
	}
}

// manualGroups lists the groups that assign their partitions themselves: only their commits tell that they read.
func manualGroups(t *source.Topology) map[string]bool {
	var out map[string]bool
	for i := range t.Groups {
		if diag.CoordinationOf(t.Groups[i]) == diag.CoordManual {
			if out == nil {
				out = map[string]bool{}
			}
			out[t.Groups[i].Name] = true
		}
	}
	return out
}

// PerMsg is the mean size of a message of a topic, in bytes, as the last capture of the partitions estimated it: what the
// biggest replicas hold over the messages their logs hold, added up over the partitions that gave one, so a partition of
// 100 messages weighs what its 100 messages weigh. It is the number of the list of topics, rounded the same way. False for a
// topic with none (compacted, tiered, empty, not read yet). The caller says "about".
func (c *Cluster) PerMsg(topic string) (float64, bool) {
	c.bufMu.RLock()
	defer c.bufMu.RUnlock()
	rt := c.routes[topic]
	if rt == nil || rt.sizedHeld <= 0 {
		return 0, false
	}
	return math.Round(rt.sized / rt.sizedHeld), true
}
