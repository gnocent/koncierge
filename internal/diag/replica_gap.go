package diag

import (
	"cmp"
	"slices"
	"strconv"

	"koncierge/internal/source"
)

// States of the catching up of a replica that is out of the ISR.
const (
	GapMeasuring = "measuring" // no earlier reading of the sizes to compare with yet
	GapCatching  = "catching"  // the gap closes: a return is estimated
	GapStalled   = "stalled"   // the gap does not close
	GapUnknown   = "unknown"   // a size of the replica or of its leader is not read
)

// ReplicaGap is a replica of a broker that is out of the ISR: how far behind its leader it is, in bytes, and whether it gains on it.
// The gap is the difference of the sizes of the two replicas, an estimate: Kafka deletes segments at times of its own on each of them.
type ReplicaGap struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	Leader    int32  `json:"leader"`
	State     string `json:"state"`
	// Gap is the bytes that the replica lacks (0 when it holds as much or more); GapBefore at the earlier reading, nil when unknown.
	Gap       int64  `json:"gap,omitempty"`
	GapBefore *int64 `json:"gap_before,omitempty"`
	// Rate is the bytes per second by which the gap closes (positive), and ETASeconds the time to close it at that pace, both only
	// while catching.
	Rate       float64 `json:"rate,omitempty"`
	ETASeconds *int64  `json:"eta_seconds,omitempty"`
}

// ReplicaGaps lists the replicas of a broker that are out of the ISR (not those on their way in a reassignment, see BrokerMoves) with
// their gap to the leader's. sizes are the sizes read at nowAt (ms), before those read at beforeAt (nil or 0: none). Sorted by
// the greatest gap first.
func ReplicaGaps(t *source.Topology, sizes, before []source.ReplicaSize, nowAt, beforeAt int64, id int32) []ReplicaGap {
	size := func(list []source.ReplicaSize) map[string]int64 {
		m := make(map[string]int64, len(list))
		for _, s := range list {
			m[source.PartitionKey(s.Topic, s.Partition)+"@"+itoa(s.Broker)] = s.Size
		}
		return m
	}
	now, prev := size(sizes), size(before)
	at := func(m map[string]int64, topic string, p, b int32) (int64, bool) {
		v, ok := m[source.PartitionKey(topic, p)+"@"+itoa(b)]
		return v, ok
	}
	var out []ReplicaGap
	for i := range t.Topics {
		tp := &t.Topics[i]
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			if roleOn(p, id) != RoleOutOfISR || p.Leader < 0 {
				continue
			}
			g := ReplicaGap{Topic: tp.Name, Partition: p.ID, Leader: p.Leader, State: GapUnknown}
			lead, okL := at(now, tp.Name, p.ID, p.Leader)
			mine, okM := at(now, tp.Name, p.ID, id)
			if okL && okM {
				g.Gap = max(lead-mine, 0)
				g.State = GapMeasuring
				leadB, okLB := at(prev, tp.Name, p.ID, p.Leader)
				mineB, okMB := at(prev, tp.Name, p.ID, id)
				if okLB && okMB && beforeAt > 0 && nowAt > beforeAt {
					gb := max(leadB-mineB, 0)
					g.GapBefore = &gb
					secs := float64(nowAt-beforeAt) / 1000
					if rate := float64(gb-g.Gap) / secs; rate > 0 && g.Gap > 0 {
						eta := int64(float64(g.Gap) / rate)
						g.State, g.Rate, g.ETASeconds = GapCatching, rate, &eta
					} else if g.Gap == 0 {
						g.State = GapCatching // nothing left to copy (the gap closed, or never was): it catches up, it does not stand still
					} else {
						g.State = GapStalled
					}
				}
			}
			out = append(out, g)
		}
	}
	slices.SortFunc(out, func(a, b ReplicaGap) int {
		return cmp.Or(cmp.Compare(b.Gap, a.Gap), cmp.Compare(a.Topic, b.Topic), cmp.Compare(a.Partition, b.Partition))
	})
	return out
}

func itoa(n int32) string { return strconv.Itoa(int(n)) }

// DirsChange is what the return of a broker with other log directories than before costs while replicas are still to be copied
// (K-26): the change itself (counts, from the history: the directories are not told apart one by one) and, live, what the replicas
// out of the ISR of the broker still lack. It is an estimate and never says which replica came from which directory.
type DirsChange struct {
	// At is when the broker came back (ms).
	At int64 `json:"at"`
	// Before and Now are the numbers of directories of the two incarnations; Added and Removed those that are not in both.
	Before  int `json:"before"`
	Now     int `json:"now"`
	Added   int `json:"added"`
	Removed int `json:"removed"`
	// Offline: the broker reports a directory failed now (the problem log_dir_offline). The log of the metadata cannot tell a directory
	// that was taken out of the configuration from one that cannot be read: "unreadable" is only said with this.
	Offline bool `json:"offline,omitempty"`
	// Replicas is the number of replicas of the broker still out of the ISR; Gap what they lack in bytes, over those whose size is
	// read; Unknown how many are not (rights, no reading): none of them is 0.
	Replicas int   `json:"replicas"`
	Gap      int64 `json:"gap,omitempty"`
	Unknown  int   `json:"unknown,omitempty"`
	// ETASeconds is the time to copy what is left at the pace of the last two readings, only when every replica that lacks bytes
	// gains on its leader.
	ETASeconds *int64 `json:"eta_seconds,omitempty"`
}

// DirsChangeOf builds the cost of a change of directories from the replicas out of the ISR of the broker. nil when none is left: the
// announcement then disappears, whatever the date of the change.
func DirsChangeOf(c DirsChange, gaps []ReplicaGap) *DirsChange {
	if len(gaps) == 0 {
		return nil
	}
	c.Replicas = len(gaps)
	var rate float64
	catching := true
	for _, g := range gaps {
		if g.State == GapUnknown {
			c.Unknown++
			continue
		}
		c.Gap += g.Gap
		if g.Gap > 0 {
			if g.State != GapCatching {
				catching = false
			}
			rate += g.Rate
		}
	}
	if catching && c.Gap > 0 && rate > 0 && c.Unknown == 0 {
		eta := int64(float64(c.Gap) / rate)
		c.ETASeconds = &eta
	}
	return &c
}
