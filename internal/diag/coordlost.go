package diag

import "koncierge/internal/source"

// Why a group that was read is no longer listed although nothing says it is gone: the partition of __consumer_offsets that
// holds it explains it.
const (
	// CoordNoLeader: the partition has no leader alive (leader below 0 or absent from the brokers of the reading). No
	// validation is accepted for the group.
	CoordNoLeader = "no_leader"
	// CoordAside: its leader is a broker that the collection has set aside; Koncierge does not reach it, the consumers
	// perhaps do.
	CoordAside = "aside"
)

// CoordLost is a group that was read and whose coordinator is not reached any more, for two readings in a row.
type CoordLost struct {
	Group string
	// Broker is the broker that coordinated it at the last reading where it was read, -1 when not known.
	Broker int32
	Cause  string
	// Since is the date (Unix ms) of the first reading that missed it.
	Since int64
}

// CoordLostCause tells what explains that the group is not listed: CoordNoLeader, CoordAside, or "" when the partition of
// __consumer_offsets has a leader the collection reaches, or when the reading does not hold the topic (nothing is guessed).
func CoordLostCause(t *source.Topology, group string) string {
	p, ok := t.OffsetsPartitionOf(group)
	switch {
	case !ok:
		return ""
	case !t.LeaderAlive(p):
		return CoordNoLeader
	}
	if _, aside := t.Stale[p.Leader]; aside {
		return CoordAside
	}
	return ""
}
