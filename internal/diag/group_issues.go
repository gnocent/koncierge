package diag

import (
	"math"
	"slices"
)

// KindGroupCoordinatorLost is the problem of the groups that were read and whose coordinator the collection does not reach any
// more: the partition of __consumer_offsets that holds them has no leader alive (severe) or a leader that the collection set
// aside (warning). One per cluster, the objects are the groups (coordlost.go: two readings in a row, group by group).
const KindGroupCoordinatorLost = "group_coordinator_lost"

// KindMembersUnbalanced is the problem of the groups whose load has been unevenly shared between their members (state
// unbalanced or idle of MemberBalance) for the delay of clusters/group_issues.go, without a break. Info, one per cluster.
const KindMembersUnbalanced = "members_unbalanced"

// KindEagerRebalances is the problem of the groups whose assignor stops every member at each rebalance and that rebalanced often in
// the last 24 hours (the judgement of assignor.go). Info, one per cluster, the objects are the groups.
const KindEagerRebalances = "eager_rebalances"

// coordinatorLostIssue is group_coordinator_lost, from Input.CoordLost (live only). Its focus is the brokers that coordinated the
// groups; Since is the first reading that missed one of them.
func coordinatorLostIssue(in Input) (Issue, bool) {
	if len(in.CoordLost) == 0 {
		return Issue{}, false
	}
	items := make([]Item, 0, len(in.CoordLost))
	var brokers []int32
	severity := Warn
	var since int64
	var levels []ObjLevel // a group without a leader is bad on its own, the others warn
	brokerState := map[int32]string{}
	for _, l := range in.CoordLost {
		it := Item{Name: l.Group, Cause: l.Cause, Since: l.Since}
		state := LevelWarn
		if l.Cause == CoordNoLeader {
			severity, state = Severe, LevelBad
		}
		levels = append(levels, ObjLevel{ObjGroup, l.Group, state})
		if l.Broker >= 0 {
			b := l.Broker
			it.Broker = &b
			if !slices.Contains(brokers, b) {
				brokers = append(brokers, b)
			}
			if brokerState[b] != LevelBad {
				brokerState[b] = state
			}
		}
		if since == 0 || l.Since < since {
			since = l.Since
		}
		items = append(items, it)
	}
	slices.Sort(brokers)
	for _, b := range brokers {
		levels = append(levels, ObjLevel{ObjBroker, strconvID(b), brokerState[b]})
	}
	teams := in.ownersOf(KindGroupCoordinatorLost, nameSeq(items))
	objects := in.objectsOf(items)
	items, n := sortItems(items)
	return Issue{ID: KindGroupCoordinatorLost, Kind: KindGroupCoordinatorLost, Severity: severity, Levels: levels, Focus: Focus{Brokers: brokers, Groups: names(items)},
		Items: items, Total: n, Since: since, Teams: teams, Objects: objects}, true
}

// UnbalancedGroup is a group held unbalanced (or with idle members) for long enough to be told.
type UnbalancedGroup struct {
	Name string
	// X is the busiest member's rate over the fair share, nil when the rates did not say.
	X     *float64
	Cause string
	Since int64
}

// UnbalancedIssue is members_unbalanced, from the groups held for long enough; the busiest first.
func UnbalancedIssue(in Input, groups []UnbalancedGroup) (Issue, bool) {
	if len(groups) == 0 {
		return Issue{}, false
	}
	items := make([]Item, 0, len(groups))
	var since int64
	for _, g := range groups {
		it := Item{Name: g.Name, Cause: g.Cause, Since: g.Since}
		if g.X != nil {
			it.Reading, it.Value = g.X, int64(math.Round(*g.X*100))
		}
		if since == 0 || g.Since < since {
			since = g.Since
		}
		items = append(items, it)
	}
	teams := in.ownersOf(KindMembersUnbalanced, nameSeq(items))
	items, n := sortItems(items)
	return Issue{ID: KindMembersUnbalanced, Kind: KindMembersUnbalanced, Severity: Info, Focus: Focus{Groups: names(items)}, Items: items, Total: n,
		Since: since, Teams: teams}, true
}

// EagerGroup is a group that the assignor stops entirely at each rebalance and that rebalanced often: Count is its rebalances of
// the last 24 hours.
type EagerGroup struct {
	Name  string
	Count int
}

// EagerIssue is eager_rebalances, from the groups judged by EagerNote (the caller applies it, once); the most rebalanced first.
// Info, one per cluster; Item.Value is the count of rebalances of the last 24 hours. No Since: a count over a window has no start.
func EagerIssue(in Input, groups []EagerGroup) (Issue, bool) {
	if len(groups) == 0 {
		return Issue{}, false
	}
	items := make([]Item, 0, len(groups))
	for _, g := range groups {
		items = append(items, Item{Name: g.Name, Value: int64(g.Count)})
	}
	teams := in.ownersOf(KindEagerRebalances, nameSeq(items))
	items, n := sortItems(items)
	return Issue{ID: KindEagerRebalances, Kind: KindEagerRebalances, Severity: Info, Focus: Focus{Groups: names(items)}, Items: items, Total: n, Teams: teams}, true
}
