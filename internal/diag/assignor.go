package diag

// Assignor names for the classic protocol of consumers and of Connect workers.
const (
	assignorRange      = "range"
	assignorRoundRobin = "roundrobin"
	assignorSticky     = "sticky"
	assignorDefault    = "default"
)

// Thresholds of the note on the assignor: this many rebalances in 24 hours, in a group of this many members.
const (
	EagerMinRebalances = 5
	EagerMinMembers    = 2
)

// StopsEveryone says whether the assignor of a group, in the classic protocol, takes every partition from every member at
// each rebalance (eager): range, roundrobin and sticky for a consumer, default for the workers of Connect.
// cooperative-sticky, stream, compatible, sessioned and any name not known are silent: the group is not said to stop.
func StopsEveryone(groupType, protocolType, assignor string) bool {
	if groupType != "" && groupType != "classic" {
		return false
	}
	switch protocolType {
	case "consumer":
		return assignor == assignorRange || assignor == assignorRoundRobin || assignor == assignorSticky
	case "connect":
		return assignor == assignorDefault
	}
	return false
}

// EagerNote judges the note of the tab of the rebalances: the assignor stops everyone, the group has at least
// EagerMinMembers members and rebalanced at least EagerMinRebalances times in 24 hours.
func EagerNote(stops bool, members, rebalances int) bool {
	return stops && members >= EagerMinMembers && rebalances >= EagerMinRebalances
}
