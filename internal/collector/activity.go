package collector

import (
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/offsetstream"
	"koncierge/internal/source"
)

// groupsActivity judges, once for every consumer of the cluster that has a position, what its commits say
// of it (diag.Judge): the groups that assign their partitions themselves (Kafka sees no member in them,
// so only their commits say whether they run) and the coordinated ones, whose members run while they do
// not move. The source is the stream of __consumer_offsets when it is live and holds the group, which
// gives every commit; the captures of the positions otherwise, which give one point every 15 s. With
// stalls, each judgement carries the partitions that the group reads and that do not move (see Stalled),
// and, for a group that lags, the partition that holds the most of its lag (diag.Hot).
// The caller holds bufMu, and gives the topology, the offsets and the stream, taken before it.
func (c *Cluster) groupsActivity(topo *source.Topology, off *source.OffsetsSample, s OffsetStream, stalls bool) map[string]diag.Activity {
	if topo == nil || len(c.lags) == 0 {
		return nil
	}
	byName := make(map[string]*source.Group, len(topo.Groups))
	for i := range topo.Groups {
		byName[topo.Groups[i].Name] = &topo.Groups[i]
	}
	lag := map[string]int64{}
	unknownEnds := map[string]bool{}
	seen := map[string]diag.Advances{}
	pairs := map[string][]pairTrack{} // the topics of each group, so that a group does not go through every pair
	for key, tr := range c.lags {
		group, topic := splitPair(key)
		// A share group has no commit to judge: its lag is told, what it does is not read from positions.
		if g := byName[group]; g != nil && g.Type != "share" {
			pairs[group] = append(pairs[group], pairTrack{topic, tr})
			lag[group] += tr.lag
			unknownEnds[group] = unknownEnds[group] || tr.endsUnknown
			seen[group] = seen[group].Merge(tr.adv)
		}
	}
	now := c.clk.Now().UnixMilli()
	live := false
	var st offsetstream.Status
	if s != nil {
		st = s.Status()
		live = st.State == offsetstream.Live && !st.Capped
	}
	out := make(map[string]diag.Activity, len(lag))
	for group, l := range lag {
		if l == 0 && unknownEnds[group] {
			l = diag.LagUnknown // a lag of zero that comes from ends not read is no activity
		}
		beyond := c.bey.count(group)
		var a diag.Activity
		if live {
			info, held := s.Group(group)
			// A group it does not hold, with room left, has not committed since it began. One it holds
			// with no offset stored, the stream being at its ceiling of partitions, has no advance to tell.
			storeless := held && info.Partitions == 0 && st.Dropped.Partitions > 0
			if (held && !info.CommitsUntracked && !storeless) || (!held && st.Dropped.Groups == 0) {
				a = diag.JudgeBeyond(diag.Advances{Last: msOf(info.LastAdvance), Prev: msOf(info.PrevAdvance), Third: msOf(info.ThirdAdvance)}, l, now, diag.SourceStream, beyond)
			}
		}
		if a.Source == "" {
			a = diag.JudgeBeyond(seen[group], l, now, diag.SourceCaptures, beyond)
		}
		a.ActiveAt = c.activeAt[group]
		if stalls {
			g := byName[group]
			a.Stalled, a.StalledTotal = c.stalled(group, a, c.laggingOf(g, off, a.Window), pairs[group])
			if l != 0 {
				a.Hot = hotOf(group, off) // where the lag is, for the verdict; nothing to find without lag
			}
		}
		out[group] = a
	}
	return out
}

// manualOf keeps the judgements of the groups that assign their partitions themselves; nil when there is none.
func manualOf(all map[string]diag.Activity, topo *source.Topology) map[string]diag.Activity {
	var out map[string]diag.Activity
	for name, a := range all {
		if g := topo.Group(name); g != nil && diag.CoordinationOf(*g) == diag.CoordManual {
			if out == nil {
				out = make(map[string]diag.Activity)
			}
			out[name] = a
		}
	}
	return out
}

// msOf is a date in ms, 0 for none.
func msOf(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

// ManualActivity gives the judgement of the groups that assign their partitions themselves, for a caller
// that has no Aggregates: live only, nil before the first reading. It carries no stalled partition.
func (c *Cluster) ManualActivity() map[string]diag.Activity {
	latest := c.Latest()
	if latest.Offsets == nil {
		return nil
	}
	if latest.Topology == nil {
		return nil
	}
	// The others are not judged: there are thousands of them for a few manual ones.
	topo := *latest.Topology
	topo.Groups = nil
	for i := range latest.Topology.Groups {
		if g := latest.Topology.Groups[i]; diag.CoordinationOf(g) == diag.CoordManual {
			topo.Groups = append(topo.Groups, g)
		}
	}
	if len(topo.Groups) == 0 {
		return nil
	}
	stream := c.OffsetStream()
	c.bufMu.RLock()
	defer c.bufMu.RUnlock()
	return manualOf(c.groupsActivity(&topo, latest.Offsets, stream, false), &topo)
}
