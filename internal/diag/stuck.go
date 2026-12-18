package diag

import "koncierge/internal/source"

// stuck is what group_stuck says of one group.
type stuck struct {
	// stalled and of: the partitions of the group that do not move, over the partitions that its
	// members hold (the topics, from the captures, whose unit is the topic).
	stalled, of int
	// since is the oldest instant from which one of them does not move, Unix ms; 0 when unknown.
	since  int64
	topics bool // stalled and of count topics (captures), not partitions
}

// stuckGroups finds the groups that have members and at least one assigned partition that lags and
// does not move (Activity.Stalled): they run, and read nothing of that partition. It does not wait for
// a lag that grows, nor for the production: a lag that stays the same is stuck too. Only a judgement
// that is known says it (Activity.Stalled is empty while the group is unknown), a group without
// member is stopped (stopped_with_lag), and a group whose description failed is not judged.
//
// From the captures alone the unit is the pair group-topic: a partition frozen in a topic whose other
// partitions advance is not seen there (the position of the topic advances).
func stuckGroups(in Input) map[string]stuck {
	var out map[string]stuck
	for name, a := range in.Activity {
		if a.State == ActivityUnknown || a.StalledTotal == 0 {
			continue
		}
		g := in.Topology.Group(name)
		if g == nil || g.Undescribed || len(g.Members) == 0 {
			continue
		}
		s := stuck{stalled: a.StalledTotal, of: reading(g, a.Source), topics: a.Source == SourceCaptures}
		if len(a.Stalled) > 0 {
			s.since = a.Stalled[0].Since // the oldest first
		}
		if out == nil {
			out = map[string]stuck{}
		}
		out[name] = s
	}
	return out
}

// reading counts what the members of a group hold, in the unit of the judgement: the partitions
// (stream), the topics (captures).
func reading(g *source.Group, from string) int {
	n := 0
	topics := map[string]bool{}
	for _, m := range g.Members {
		for topic, parts := range m.Assigned {
			if len(parts) > 0 {
				topics[topic] = true
			}
			n += len(parts)
		}
	}
	if from == SourceCaptures {
		return len(topics)
	}
	return n
}

// stuckIssue lists the stuck groups: the lag of each, how many of its partitions are frozen out of
// those it holds, and since when.
func stuckIssue(in Input, found map[string]stuck) (Issue, bool) {
	if len(found) == 0 {
		return Issue{}, false
	}
	lag := map[string]int64{}
	for _, g := range in.Lags {
		if _, ok := found[g.Group]; ok {
			lag[g.Group] += g.Lag
		}
	}
	items := make([]Item, 0, len(found))
	var total int64
	var frozen int
	var since int64
	for name, s := range found {
		items = append(items, Item{Name: name, Value: lag[name], Stalled: s.stalled, Of: s.of, Since: s.since, StalledTopics: s.topics})
		total += lag[name]
		frozen += s.stalled
		if s.since > 0 && (since == 0 || s.since < since) {
			since = s.since
		}
	}
	teams := in.ownersOf(KindGroupStuck, nameSeq(items))
	objects := in.objectsOf(items)
	all := names(items)
	items, n := sortItems(items)
	return Issue{ID: KindGroupStuck, Kind: KindGroupStuck, Severity: Warn, Levels: ObjLevels(ObjGroup, LevelWarn, all), Focus: Focus{Groups: names(items)}, Counts: Counts{Partitions: frozen, Lag: total}, Items: items, Total: n, Since: since, Teams: teams, Objects: objects}, true
}
