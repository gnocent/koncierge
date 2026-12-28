package clusters

import (
	"cmp"
	"net/http"
	"slices"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// A share group has no commit: the broker holds where it stands, and counts the messages not
// acknowledged, which is its lag. The list and the page of a group read it from the last sample of
// the offsets (source.OffsetsSample.Share); a view at a date has the lag by topic only.

// addShare sets the lag of a row of the list from the reading of a share group, and adds the topics
// it has a state on. A lag that was not read, wholly or on one partition, is no lag: the row has
// none, and says why.
func (o *groupOut) addShare(sl source.ShareLag, topics map[string]bool) {
	if sl.Unreadable != "" {
		o.LagUnreadable = sl.Unreadable
		return
	}
	var lag, lagMax int64
	cause := ""
	for topic, parts := range sl.Topics {
		topics[topic] = true
		for _, p := range parts {
			if p.Unreadable != "" {
				if cause == "" || p.Unreadable < cause {
					cause = p.Unreadable
				}
				continue
			}
			lag += p.Lag
			lagMax = max(lagMax, p.Lag)
		}
	}
	if cause != "" {
		o.LagUnreadable = cause
		return
	}
	o.Lag, o.LagMax = &lag, &lagMax
}

// sharePositions are the partitions a share group has a state on, live: where the broker holds its
// start (approximate: it stays behind the acknowledgements), the end of the log, the lag it counts,
// and how many members hold the partition (several may share one). Nothing at a date.
func sharePositions(v *view, g *source.Group, only string) []positionOut {
	if !v.Live || v.Snapshot.Offsets == nil {
		return nil
	}
	o := v.Snapshot.Offsets
	var out []positionOut
	for topic, parts := range o.Share[g.Name].Topics {
		if only != "" && topic != only {
			continue
		}
		for p, sp := range parts {
			po := positionOut{Topic: topic, Partition: p}
			n := membersOn(g, topic, p)
			po.Members = &n
			if sp.Start >= 0 {
				start := sp.Start
				po.StartOffset = &start
			}
			if e, ok := o.End[topic][p]; ok {
				po.End = &e
			}
			if sp.Unreadable == "" {
				lag := sp.Lag
				po.Lag = &lag
			} else {
				po.lagUnreadable = true
			}
			out = append(out, po)
		}
	}
	return out
}

// membersOn counts the members of a group that hold a partition.
func membersOn(g *source.Group, topic string, partition int32) int {
	n := 0
	for _, m := range g.Members {
		if slices.Contains(m.Assigned[topic], partition) {
			n++
		}
	}
	return n
}

// shareReading is what the last sample of the offsets says of a share group, when it says anything.
func shareReading(g *source.Group, snap *collector.Snapshot) (source.ShareLag, bool) {
	if g.Type != "share" || snap == nil || snap.Offsets == nil {
		return source.ShareLag{}, false
	}
	sl, ok := snap.Offsets.Share[g.Name]
	return sl, ok
}

// refuseShareGroups says why an action on offsets does not apply when one of the groups it names is a
// share group, by the type of the topology it was computed on (409, share_group); nil when none is.
// A name that is not a group of the topology (the target of a transfer may be a new group) is none.
func refuseShareGroups(topo *source.Topology, names ...string) error {
	for _, name := range names {
		if g := topo.Group(name); name != "" && g != nil && g.Type == "share" {
			return api.Error(http.StatusConflict, "share_group", "the positions of a share group are held by the broker: Koncierge does not change them")
		}
	}
	return nil
}

// refuseStreamsGroups is the same for a group of the streams type (KIP-1071): the broker assigns its
// work by tasks and holds its positions, so the gestures of the group page (jump, relative reset, a
// reset by partitions or by positions) do not apply to it. The reset of a whole group to a bound or to
// a date, which existed before them, is not refused here (409, streams_group).
func refuseStreamsGroups(topo *source.Topology, names ...string) error {
	for _, name := range names {
		if g := topo.Group(name); name != "" && g != nil && g.Type == "streams" {
			return api.Error(http.StatusConflict, "streams_group", "a group of the streams type is driven by its tasks: Koncierge does not change its positions from here")
		}
	}
	return nil
}

// shareNotRead lists the share groups of a view of which no lag is known: none in the last sample
// (live: the group appeared in the topology after it) and no row in the series of the date. Not a group
// that was read and has no topic, nor one whose reading failed: those say so themselves.
func shareNotRead(v *view, lags []diag.GroupLag) map[string]bool {
	var out map[string]bool
	var rows map[string]bool
	for i := range v.Topology.Groups {
		g := &v.Topology.Groups[i]
		if g.Type != "share" {
			continue
		}
		if rows == nil {
			rows = make(map[string]bool, len(lags))
			for _, l := range lags {
				rows[l.Group] = true
			}
		}
		if rows[g.Name] {
			continue
		}
		if v.Live && v.Snapshot.Offsets != nil {
			if _, read := v.Snapshot.Offsets.Share[g.Name]; read {
				continue
			}
		}
		if out == nil {
			out = map[string]bool{}
		}
		out[g.Name] = true
	}
	return out
}

// addSeries gives a share group in a view with no reading of it (at a date, or live for a group that the
// last sample does not hold) the lag that the series keep: the lag of each topic, which a date keeps, and
// their sum, with the age of the oldest message of each and of the group. Neither the lag by partition nor
// the start offset are kept. A lag that no row holds stays unknown, not 0. It returns the lag of each
// topic, one line per topic.
func (o *groupOut) addSeries(group string, lags []diag.GroupLag) []topicPositions {
	var by []topicPositions
	var rows []diag.GroupLag
	var total int64
	cause := ""
	for _, l := range lags {
		if l.Group != group {
			continue
		}
		o.Topics = uniq(append(o.Topics, l.Topic))
		rows = append(rows, l)
		if l.Unreadable != "" {
			if cause == "" || l.Unreadable < cause {
				cause = l.Unreadable
			}
			by = append(by, topicPositions{Topic: l.Topic, LagUnreadable: true})
			continue
		}
		total += l.Lag
		tp := topicPositions{Topic: l.Topic, Lag: l.Lag}
		if l.Behind != nil {
			age := l.Behind.Age()
			tp.Behind = &age
		}
		by = append(by, tp)
	}
	o.Behind = worstBehindOf(rows)
	switch {
	case cause != "":
		o.LagUnreadable = cause
	case len(by) > 0:
		o.Lag = &total
	}
	slices.SortFunc(by, func(a, b topicPositions) int { return cmp.Compare(a.Topic, b.Topic) })
	return by
}
