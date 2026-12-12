package sim

import (
	"slices"
	"strings"
	"time"

	"koncierge/internal/offsetstream"
	"koncierge/internal/source"
)

// The coordinator and the leader of a simulated group, as Kafka has them. The coordinator of a group is the broker that
// leads the partition of __consumer_offsets that the name of the group designates (abs(hashCode(name)) modulo the number of
// partitions), and follows it when it moves; a cluster that has no such topic keeps the broker drawn at its creation.
// The leader is a member of the group (classic protocol), the one that computes the assignment, and the stream of
// __consumer_offsets tells it with the time it took and the delays the members declared.

const (
	offsetsTopic = "__consumer_offsets"
	// defaultAssign is how long the leader takes to compute an assignment unless the group says otherwise.
	defaultAssign = 300 * time.Millisecond
	// The delays that the clients of Java declare by default (session.timeout.ms 45 s since KIP-735, max.poll.interval.ms 5 min).
	defaultSessionTimeout   = 45 * time.Second
	defaultRebalanceTimeout = 5 * time.Minute
)

// javaAbsHash is the hash of Kafka for the partition of a group (internal/source holds it).
func javaAbsHash(s string) int32 { return source.JavaAbsHash(s) }

// offsetsPartitionOf is the partition of __consumer_offsets that a group name designates, -1 without that topic (mu held, or
// during the build).
func (c *Cluster) offsetsPartitionOf(name string) int32 {
	tp := c.byName[offsetsTopic]
	if tp == nil {
		return -1
	}
	return source.OffsetsPartition(name, len(tp.parts))
}

// OffsetsPartitionOf is that partition for the tests and the presets that want to place a group on a broker.
func (c *Cluster) OffsetsPartitionOf(name string) int32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.offsetsPartitionOf(name)
}

// followOffsetsLeader puts the coordinator of g on the leader of its partition of __consumer_offsets, when that partition
// has one (mu held). A partition without leader leaves the coordinator where it was, and so does a coordinator that is
// down: the reading that finds it so misses the group, and moveCoordinator then gives it to the new leader.
func (c *Cluster) followOffsetsLeader(g *group) {
	if g.offPart < 0 || !c.brokers[g.coord].up {
		return
	}
	tp := c.byName[offsetsTopic]
	if tp == nil || int(g.offPart) >= len(tp.parts) {
		return
	}
	lead := tp.parts[g.offPart].leader
	if lead < 0 {
		return
	}
	if i := slices.IndexFunc(c.brokers, func(b *broker) bool { return b.id == lead }); i >= 0 {
		g.coord = i
	}
}

// leaderRank is the rank of the leader among the members the group has now.
func (g *group) leaderRank(n int) int {
	if n <= 0 {
		return 0
	}
	return g.rebal.leader % n
}

// streamMember is a member as the metadata of the group in the stream shows it.
func (c *Cluster) streamMember(g *group, id string) offsetstream.Member {
	m := offsetstream.Member{ID: id, SessionTimeoutMs: int32(g.rebal.sessionTimeout().Milliseconds()), RebalanceTimeoutMs: int32(g.rebal.rebalanceTimeout().Milliseconds())}
	rank := slices.Index(g.memberIDs, id)
	if rank < 0 { // a member that left: the stream still names it, but nothing says where it ran
		return m
	}
	m.ClientID, m.ClientHost = g.clientIDOf(rank, c.now()), strings.TrimPrefix(g.hostOf(g.machineOf(rank)), "/")
	if rank < len(g.instances) {
		m.InstanceID = g.instances[rank]
	}
	return m
}

func (r *rebalanceState) assignTime() time.Duration {
	if r.assign > 0 {
		return r.assign
	}
	return defaultAssign
}

func (r *rebalanceState) sessionTimeout() time.Duration {
	if r.sessionTO > 0 {
		return r.sessionTO
	}
	return defaultSessionTimeout
}

func (r *rebalanceState) rebalanceTimeout() time.Duration {
	if r.rebalanceTO > 0 {
		return r.rebalanceTO
	}
	return defaultRebalanceTimeout
}

// telling says whether the stream tells the metadata of g (a classic group of consumers: not the consumer protocol, not
// a share or a streams group).
func (g *group) telling() bool { return !g.rebal.consumer && g.typ == "" }

// leaderOfOffsets is the index of the broker that leads the partition of g in __consumer_offsets, -1 when it has none up.
func (c *Cluster) leaderOfOffsets(g *group) int {
	tp := c.byName[offsetsTopic]
	if g.offPart < 0 || tp == nil || int(g.offPart) >= len(tp.parts) {
		return -1
	}
	i := slices.IndexFunc(c.brokers, func(b *broker) bool { return b.id == tp.parts[g.offPart].leader })
	if i < 0 || !c.brokers[i].up {
		return -1
	}
	return i
}

// offsetsLeaderLost says that g designates a partition of __consumer_offsets that has no leader alive: no broker of the metadata
// coordinates the group, which a reading does not list and does not miss (mu held).
func (c *Cluster) offsetsLeaderLost(g *group) bool {
	tp := c.byName[offsetsTopic]
	return g.offPart >= 0 && tp != nil && int(g.offPart) < len(tp.parts) && c.leaderOfOffsets(g) < 0
}
