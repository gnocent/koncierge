package collector

import (
	"maps"
	"slices"

	"koncierge/internal/source"
)

// muteTrack follows, from one cycle to the next, the brokers that the cycles set aside. A broker is
// stale while the last topology cycle or the last offsets cycle counts it; it is fresh again at the
// first cycle after which neither does. Kept in memory: after a restart a silent broker is stale
// from the first cycle that finds it so. Guarded by Cluster.mu.
type muteTrack struct {
	stale map[int32]source.Stale
	// topologyAt is the date of the last topology cycle that ended before the one being noted:
	// what is shown of a broker (replicas, leaders, configurations, disks) comes from the
	// topology, so that is the age of its values, not that of an offsets cycle.
	topologyAt int64
}

// note takes a cycle that ended at the date at (a topology cycle when topology is true, an
// offsets cycle otherwise), the brokers now counted by the two latest cycles (topology and
// offsets), and gives the stale brokers with their dates, nil when there is none.
// The map it gives is never written again: readers may keep it.
func (m *muteTrack) note(at int64, topology bool, silent []int32) map[int32]source.Stale {
	next := make(map[int32]source.Stale, len(silent))
	for _, id := range silent {
		if s, ok := m.stale[id]; ok {
			next[id] = s
		} else {
			// Its series begins here: the values it shows are those of the last topology cycle
			// before, which had not set it aside (else its series would have begun then).
			next[id] = source.Stale{Since: at, ValuesAt: min(m.topologyAt, at)}
		}
	}
	if topology {
		m.topologyAt = max(m.topologyAt, at)
	}
	if maps.Equal(next, m.stale) {
		return m.stale
	}
	if len(next) == 0 {
		next = nil
	}
	m.stale = next
	return next
}

// noteMute follows the brokers set aside after a cycle that ended at the date at, a topology
// cycle when topology is true; c.mu is held.
func (c *Cluster) noteMute(at int64, topology bool) {
	c.latest.Stale = c.mute.note(at, topology, c.silent(c.latest.Topology))
}

// silent gives, sorted, the brokers counted by the topology cycle topo and by the latest offsets
// cycle; c.mu is held.
func (c *Cluster) silent(topo *source.Topology) []int32 {
	var silent []int32
	if topo != nil {
		silent = append(silent, topo.Mute...)
	}
	if c.latest.Offsets != nil {
		silent = append(silent, c.latest.Offsets.Mute...)
	}
	slices.Sort(silent)
	return slices.Compact(silent)
}

// staleWith gives the stale brokers that noteMute will find once the topology cycle topo has
// ended at topo.At, without noting anything: the history takes them with the capture, which is
// ingested before the cycle is noted.
func (c *Cluster) staleWith(topo *source.Topology) map[int32]source.Stale {
	c.mu.RLock()
	defer c.mu.RUnlock()
	m := c.mute // a copy: note writes in it only
	return m.note(topo.At, true, c.silent(topo))
}
