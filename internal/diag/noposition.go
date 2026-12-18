package diag

import (
	"slices"

	"koncierge/internal/source"
)

// NoPosition is a pair group-topic that the collection has followed for longer than its grace (the
// collector keeps the clock): members of the group are assigned the topic, the group has committed
// nothing on it, and the log of the topic has risen since the pair is followed. The collector does the
// waiting; here the pair is judged against what the reading says of the group.
type NoPosition struct {
	Group, Topic string
	// Since is the first reading that saw the pair, Unix ms.
	Since int64
	// Written says that the end of the log of the topic rose since: a topic that nobody writes to
	// leaves a consumer with nothing to commit.
	Written bool
}

// canHaveNoPosition says that a group may be told to have no position: it is described, has members, and is of the
// classic protocol or the consumer one (a share group has no position).
func canHaveNoPosition(g *source.Group) bool {
	return g != nil && !g.Undescribed && len(g.Members) > 0 && (g.Type == "consumer" || g.Type == "classic" || g.Type == "")
}

// flaggedNoPosition says that the problem group_no_position is raised for the group: a pair of it was followed past
// its grace on a topic that is written to, and rows (its positions) hold none on that topic.
func (in Input) flaggedNoPosition(g *source.Group, rows []GroupLag) bool {
	return canHaveNoPosition(g) && slices.ContainsFunc(in.NoPosition, func(np NoPosition) bool {
		return np.Group == g.Name && np.Written && !slices.ContainsFunc(rows, func(r GroupLag) bool { return r.Topic == np.Topic })
	})
}

// noPositionIssue lists the groups that read a topic that is written to, on which they have no
// position: typically a consumer that stays on a topic that was deleted and made again, whose commits
// the broker refuses (UNKNOWN_TOPIC_ID). A group counts when it is described, has members, is of the
// classic protocol or the consumer one (a share group has no position), and no position of it is read
// on the topic. Each item names the topics, and since when.
func noPositionIssue(in Input) (Issue, bool) {
	if len(in.NoPosition) == 0 {
		return Issue{}, false
	}
	positions := make(map[[2]string]bool, len(in.Lags))
	for _, l := range in.Lags {
		positions[[2]string{l.Group, l.Topic}] = true
	}
	topics := map[string][]string{}
	found := map[string]*Item{}
	for _, np := range in.NoPosition {
		if !np.Written || positions[[2]string{np.Group, np.Topic}] {
			continue
		}
		if !canHaveNoPosition(in.Topology.Group(np.Group)) {
			continue
		}
		it := found[np.Group]
		if it == nil {
			it = &Item{Name: np.Group, Since: np.Since}
			found[np.Group] = it
		}
		topics[np.Group] = append(topics[np.Group], np.Topic)
		it.Since = min(it.Since, np.Since)
	}
	if len(found) == 0 {
		return Issue{}, false
	}
	items := make([]Item, 0, len(found))
	var since int64
	for name, it := range found {
		list := topics[name]
		slices.Sort(list)
		it.Topics, it.Value = &list, int64(len(list))
		items = append(items, *it)
		if since == 0 || it.Since < since {
			since = it.Since
		}
	}
	teams := in.ownersOf(KindGroupNoPosition, nameSeq(items))
	objects := in.objectsOf(items)
	all := names(items)
	items, n := sortItems(items)
	return Issue{ID: KindGroupNoPosition, Kind: KindGroupNoPosition, Severity: Warn, Levels: ObjLevels(ObjGroup, LevelWarn, all), Focus: Focus{Groups: names(items)}, Items: items, Total: n, Since: since, Teams: teams, Objects: objects}, true
}
