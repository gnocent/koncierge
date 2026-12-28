package diag

import (
	"time"

	"koncierge/internal/source"
)

// GroupSeen is the last sign of activity that the collection saw of a group: its last member and its last
// commit (ms, 0 when none since it watches), never deduced from before it watched.
type GroupSeen struct {
	Member, Commit int64
}

const (
	// emptiedAfter is how long a group has had no member before it is told to be emptied.
	emptiedAfter = 15 * time.Minute
	// emptiedWindow is how far back the last member and the last commit must be: a group that read longer ago is
	// not one that was emptied, it is one that is not run (a batch every other day).
	emptiedWindow = 24 * time.Hour
)

// EmptiedAfter is emptiedAfter, for who says the threshold.
const EmptiedAfter = emptiedAfter

// canBeEmptied says that a group may be told to have been emptied: described, of the classic or the consumer
// protocol (a share group has no position and no steady members), with no member now and nothing that reads it
// otherwise (a group that assigns its partitions itself and whose commits move runs).
func (in Input) canBeEmptied(g *source.Group) bool {
	return g != nil && !g.Undescribed && len(g.Members) == 0 && (g.Type == "consumer" || g.Type == "classic" || g.Type == "") && !in.reads(g.Name)
}

// emptiedIssue is group_emptied: groups that read and committed within the last 24 hours, and have had no member
// for 15 minutes or more, with nothing left to read (a group that lags is stopped_with_lag, which says more).
// Live only: the dates are those of the collection. Its objects are the groups, each since its last member.
func emptiedIssue(in Input) (Issue, bool) {
	if len(in.Seen) == 0 || in.SeenAt == 0 {
		return Issue{}, false
	}
	lags := map[string]bool{}
	for _, l := range in.Lags {
		if l.Lag > 0 || l.Unreadable != "" {
			lags[l.Group] = true
		}
	}
	var items []Item
	for i := range in.Topology.Groups {
		g := &in.Topology.Groups[i]
		seen, ok := in.Seen[g.Name]
		if !ok || !in.canBeEmptied(g) || lags[g.Name] || seen.Member == 0 || seen.Commit == 0 {
			continue
		}
		gone := time.Duration(in.SeenAt-seen.Member) * time.Millisecond
		quiet := time.Duration(in.SeenAt-seen.Commit) * time.Millisecond
		if gone < emptiedAfter || gone > emptiedWindow || quiet > emptiedWindow {
			continue
		}
		items = append(items, Item{Name: g.Name, Since: seen.Member})
	}
	if len(items) == 0 {
		return Issue{}, false
	}
	teams := in.ownersOf(KindGroupEmptied, nameSeq(items))
	objects := in.objectsOf(items)
	all := names(items)
	items, n := sortItems(items)
	return Issue{ID: KindGroupEmptied, Kind: KindGroupEmptied, Severity: Warn, Levels: ObjLevels(ObjGroup, LevelWarn, all), Focus: Focus{Groups: names(items)}, Items: items, Total: n, Teams: teams, Objects: objects}, true
}
