package source

// The coordinator of a group, as Kafka has it: the broker that leads the partition of __consumer_offsets that the name of the
// group designates (abs(hashCode(name)) modulo the number of partitions). A reading lists the groups through the brokers of the
// metadata only, so a group whose partition has no leader alive is not listed, and nothing says that it is missing.

import "slices"

// OffsetsTopic is the topic whose partitions the groups write to.
const OffsetsTopic = "__consumer_offsets"

// JavaAbsHash is abs(hashCode(s)) of Java for a string of UTF-16 units, as Kafka picks the partition of __consumer_offsets
// that a group writes to (Utils.abs: the minimum value gives 0).
func JavaAbsHash(s string) int32 {
	var h int32
	for _, u := range utf16Units(s) {
		h = 31*h + int32(u)
	}
	switch {
	case h == -1<<31:
		return 0
	case h < 0:
		return -h
	}
	return h
}

func utf16Units(s string) []uint16 {
	out := make([]uint16, 0, len(s))
	for _, r := range s {
		switch {
		case r >= 0x10000:
			r -= 0x10000
			out = append(out, uint16(0xD800+(r>>10)), uint16(0xDC00+(r&0x3FF)))
		default:
			out = append(out, uint16(r))
		}
	}
	return out
}

// OffsetsPartition is the partition of __consumer_offsets that group designates when the topic has n partitions, -1 when n is
// not positive.
func OffsetsPartition(group string, n int) int32 {
	if n <= 0 {
		return -1
	}
	return JavaAbsHash(group) % int32(n)
}

// LeaderAlive says whether the leader of p is a broker of the reading: a leader below 0 or absent from the brokers is not.
func (t *Topology) LeaderAlive(p Partition) bool {
	return p.Leader >= 0 && t.Broker(p.Leader) != nil
}

// OffsetsPartitionOf is the partition of __consumer_offsets that the group designates, as the reading holds it; false when the
// reading does not hold the topic or the partition: nothing is guessed.
func (t *Topology) OffsetsPartitionOf(group string) (Partition, bool) {
	tp := t.Topic(OffsetsTopic)
	if tp == nil || len(tp.Partitions) == 0 {
		return Partition{}, false
	}
	n := len(tp.Partitions)
	i := int(OffsetsPartition(group, n))
	if i < 0 || i >= n {
		return Partition{}, false
	}
	if tp.Partitions[i].ID == int32(i) {
		return tp.Partitions[i], true
	}
	for _, q := range tp.Partitions { // partitions are in order of id; look for it when they are not
		if q.ID == int32(i) {
			return q, true
		}
	}
	return Partition{}, false
}

// OffsetsLeaderLost says that the partition of __consumer_offsets that the group designates has no leader alive. False
// when the reading does not hold the topic: nothing is guessed.
func (t *Topology) OffsetsLeaderLost(group string) bool {
	p, ok := t.OffsetsPartitionOf(group)
	return ok && !t.LeaderAlive(p)
}

// GroupsHidden says that a partition of __consumer_offsets has no leader alive: the groups it holds are not listed, and
// nothing else says that they are missing.
func (t *Topology) GroupsHidden() bool {
	tp := t.Topic(OffsetsTopic)
	return tp != nil && slices.ContainsFunc(tp.Partitions, func(p Partition) bool { return !t.LeaderAlive(p) })
}

// GroupUnread says that the reading cannot tell whether the group exists or what it holds: a coordinator did not answer
// (GroupsIncomplete), or the partition of __consumer_offsets of the group has no leader alive. Unlike GroupsIncomplete it
// concerns one group, so the others are still judged.
func (t *Topology) GroupUnread(name string) bool {
	return t.GroupsIncomplete || t.OffsetsLeaderLost(name)
}
