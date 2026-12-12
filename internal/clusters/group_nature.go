package clusters

import (
	"strings"

	"koncierge/internal/connect"
	"koncierge/internal/source"
)

// The natures of a group: an application (the default), a sink of Connect or the workers of one, a Kafka Streams
// application. The parameter `nature` of the list of groups takes these three; the list of topics has one of the same
// name with values of its own.
const (
	natureApp     = "app"
	natureConnect = "connect"
	natureStreams = "streams"
)

var groupNatures = []string{natureApp, natureConnect, natureStreams}

// protocolTypeConnect is the protocol type of the group of the workers of a Connect cluster.
const protocolTypeConnect = "connect"

// The assignor of the classic protocol that Kafka Streams declares, and the type of its groups under KIP-1071.
const (
	streamsAssignor  = "stream"
	streamsGroupType = "streams"
)

// connectSinkGroups gives the consumer groups of the sinks that the last reading of each Connect cluster knew, kept
// when a cluster no longer answers; nil when there is none. Nothing is asked of Connect: it is the reading in memory.
func (c *Cluster) connectSinkGroups() map[string]bool {
	var out map[string]bool
	for _, cc := range c.connects {
		for _, cn := range cc.snapshot().list {
			if cn.Type != connect.Sink {
				continue
			}
			if out == nil {
				out = map[string]bool{}
			}
			out[groupOf(cn)] = true
		}
	}
	return out
}

// natureOf is the nature of a group: "connect" for the group of a sink that Connect knows (its name is that
// connect-<name> or the one its settings give) and for the group of the workers; "streams" for a group of the streams
// type or declaring the assignor stream; empty for an application.
func natureOf(g *source.Group, sinks map[string]bool) string {
	switch {
	case sinks[g.Name] || g.ProtocolType == protocolTypeConnect:
		return natureConnect
	case g.Type == streamsGroupType || g.Protocol == streamsAssignor:
		return natureStreams
	}
	return ""
}

// rowNature is the nature as the filter and the counts name it: the application is "app".
func rowNature(o *groupOut) string {
	if o.Nature == "" {
		return natureApp
	}
	return o.Nature
}

// The states of a group that Koncierge knows: the five of the classic protocol, Assigning and Reconciling (the consumer
// protocol of Kafka 4, KIP-848), NotReady (the groups of Kafka Streams, KIP-1071) and Unknown, which is Kafka's own word
// for a state it cannot name (the enum GroupState of kafka-clients 4.4.0). Any other name that a source gives is counted
// and filtered as Unknown; the row keeps the raw name.
const stateUnknown = "Unknown"

var classicStates = []string{"Stable", "PreparingRebalance", "CompletingRebalance", "Empty", "Dead"}

// normState is the state of a row for the filter and the counts: the known names as they are, the others Unknown.
func normState(state string) string {
	for _, s := range groupStates {
		if strings.EqualFold(s, state) {
			return s
		}
	}
	return stateUnknown
}

func newStateCounts() map[string]int {
	m := make(map[string]int, len(classicStates))
	for _, s := range classicStates {
		m[s] = 0
	}
	return m
}
