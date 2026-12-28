package diag

import (
	"slices"
	"strings"

	"koncierge/internal/source"
)

func rolesOf(b source.Broker) string { return b.Config["process.roles"] }

// QuorumUnread says that brokers are controllers too and the quorum they vote in is not read.
func QuorumUnread(t *source.Topology) bool {
	return t.Quorum == nil && slices.ContainsFunc(t.Brokers, func(b source.Broker) bool { return strings.Contains(rolesOf(b), "controller") })
}

// QuorumBlind says that the quorum of a KRaft cluster is not read and that the unit may hold controllers of it: a machine or a rack
// always may (dedicated controllers), a broker only when its own roles are not read.
func QuorumBlind(t *source.Topology, kind string, scope map[int32]bool) bool {
	kraft := t.QuorumUnreadable != nil || t.QuorumLost != nil || t.QuorumHeld != nil ||
		slices.ContainsFunc(t.Brokers, func(b source.Broker) bool { return rolesOf(b) != "" })
	if t.Quorum != nil || !kraft {
		return false
	}
	return kind == ScopeMachine || kind == ScopeRack ||
		slices.ContainsFunc(t.Brokers, func(b source.Broker) bool { return scope[b.ID] && rolesOf(b) == "" })
}

// unreadTopic says that the partitions of the topic were not read: nothing is known of what a stop costs it.
func unreadTopic(t *source.Topic) bool { return t.Err != "" && len(t.Partitions) == 0 }
