package clusters

import (
	"cmp"
	"slices"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// The verdict of the crossing of a group and a topic (v29, B2a): it designates the partition that the group does
// not move on, or says that there is none, and what it checked and set aside. It is read from what the collection
// already holds (the advances of the positions, the lag of each partition, the rebalances) and never from the
// cluster; it is judged live only. "Ruled out" says only what was checked: a hypothesis that could not be
// checked (an activity not known yet, a window not watched) is not in the list.

// Kinds of verdict.
const (
	verdictBlocked = "blocked" // a partition that lags and has not advanced for longer than the window
	verdictHot     = "hot"     // no partition stands still, one holds more than half of the lag
	verdictFew     = "few"     // no partition stands still or is hot, at most half of them hold 90 % of the lag
	verdictNone    = "none"
	// verdictUnknown is no verdict: the group does not read (nobody to judge a stall on), or its activity partition by partition is not
	// known yet. It never says "no partition in cause": it says why it cannot tell (Reason).
	verdictUnknown = "unknown"
)

// The partitions named by the verdict "few" are the fewest that hold this share of the lag.
const fewShare = 0.9

// Reasons of a verdict that cannot be given.
const (
	reasonStopped    = "stopped"     // the group has no member and no commit that moves: it stands still, every partition with it
	reasonNoActivity = "no_activity" // the advances of the positions are not known (fewer than two seen, or not watched)
)

// ruledOut is a hypothesis that was checked and does not hold.
type ruledOut struct {
	// Code is stalled (every partition advances), hot (the lag is even) or rebalance (none in the window).
	Code string `json:"code"`
	// Partitions is how many partitions were looked at (stalled, hot).
	Partitions int `json:"partitions,omitempty"`
	// Min and Max are the least and the most lag among them (hot), Ratio their ratio, left out when the least is 0.
	Min   *int64   `json:"min,omitempty"`
	Max   *int64   `json:"max,omitempty"`
	Ratio *float64 `json:"ratio,omitempty"`
	// WindowMs is the window of the rebalances that were counted (rebalance).
	WindowMs int64 `json:"window_ms,omitempty"`
}

// crossingVerdict is the verdict of a crossing.
type crossingVerdict struct {
	Kind string `json:"kind"`
	// Reason is why there is no verdict (unknown): stopped or no_activity.
	Reason string `json:"reason,omitempty"`
	// Partition is the one designated (blocked, hot), with its lag, and for a blocked one the date from which it has not
	// moved (Unix ms; NoCommit says that no advance was ever seen and that this is the date from which Koncierge watches).
	Partition *int32 `json:"partition,omitempty"`
	Lag       *int64 `json:"lag,omitempty"`
	Since     int64  `json:"since,omitempty"`
	NoCommit  bool   `json:"no_commit,omitempty"`
	// Others is the lag of the other partitions of the topic, when one is designated: their least, their most and their count.
	Others *spread `json:"others,omitempty"`
	// Partitions are those that hold the lag (few), by number, and Share the part of it they hold (0 to 1). Host and Member
	// are the address and the member that read them all; left out when they differ or one of them is held by nobody.
	Partitions []int32 `json:"partitions,omitempty"`
	Share      float64 `json:"share,omitempty"`
	Host       string  `json:"host,omitempty"`
	Member     string  `json:"member,omitempty"`
	// Blocked is how many partitions of the topic stand still.
	Blocked  int        `json:"blocked"`
	RuledOut []ruledOut `json:"ruled_out"`
}

// spread is the least and the most lag of a set of partitions.
type spread struct {
	Partitions int   `json:"partitions"`
	Min        int64 `json:"min"`
	Max        int64 `json:"max"`
}

// crossingVerdictOf judges the crossing of a topic from the positions of its partitions (with their lag), the activity
// of the group (what the stream says of its advances; known is false when it says nothing), whether the group reads (it has
// members, or its commits move) and its rebalances. It marks the positions that stand still with the date from which they do
// (StalledSince). A group that does not read has every partition standing still: that designates none, and the verdict says it
// cannot tell (unknown, stopped), keeping the oldest partition that lags and stands still for the jump to be offered on it.
// members, those of the group, say where the partitions named together are read from.
func crossingVerdictOf(topic string, positions []positionOut, act diag.Activity, known, reads bool, reb diag.RebalanceSummary, rebKnown bool, members ...source.Member) *crossingVerdict {
	out := &crossingVerdict{Kind: verdictNone, RuledOut: []ruledOut{}}
	byPart := make(map[int32]int, len(positions))
	for i := range positions {
		byPart[positions[i].Partition] = i
	}
	// The partitions that stand still on this topic, the oldest first (as the collector gives them).
	var stalls []diag.Stall
	for _, s := range act.Stalled {
		if s.Topic == topic && s.Partition != nil {
			if _, ok := byPart[*s.Partition]; ok {
				stalls = append(stalls, s)
			}
		}
	}
	slices.SortStableFunc(stalls, func(a, b diag.Stall) int { return cmp.Compare(a.Since, b.Since) })
	for _, s := range stalls {
		since := s.Since
		positions[byPart[*s.Partition]].StalledSince = &since
	}
	out.Blocked = len(stalls)
	// The lag of each partition that has one, to compare them.
	var lags []int64
	for _, p := range positions {
		if p.Lag != nil {
			lags = append(lags, *p.Lag)
		}
	}
	designate := func(part int32) {
		po := positions[byPart[part]]
		out.Partition, out.Lag = &part, po.Lag
		var rest []int64
		for _, p := range positions {
			if p.Partition != part && p.Lag != nil {
				rest = append(rest, *p.Lag)
			}
		}
		if len(rest) > 0 {
			out.Others = &spread{Partitions: len(rest), Min: slices.Min(rest), Max: slices.Max(rest)}
		}
	}
	hot := act.Hot.Topic == topic && act.Hot.Applies()
	switch {
	case !reads:
		// A group stopped judges nothing of the partitions: they all stand still. The oldest that lags is kept for the jump.
		out.Kind, out.Reason = verdictUnknown, reasonStopped
		if len(stalls) > 0 {
			out.Since, out.NoCommit = stalls[0].Since, stalls[0].NoCommit
			designate(*stalls[0].Partition)
		}
	case len(stalls) > 0:
		out.Kind, out.Since, out.NoCommit = verdictBlocked, stalls[0].Since, stalls[0].NoCommit
		designate(*stalls[0].Partition)
	case hot && known:
		if _, ok := byPart[act.Hot.Partition]; ok {
			out.Kind = verdictHot
			designate(act.Hot.Partition)
		}
	}
	if out.Kind == verdictNone && known {
		out.nameFew(positions, members)
	}
	// Nothing designated and nothing known of the advances: no verdict, not "no partition in cause".
	if out.Kind == verdictNone && (!known || act.State == diag.ActivityUnknown) {
		out.Kind, out.Reason = verdictUnknown, reasonNoActivity
	}
	// What was set aside. Standing still was checked when the activity of the group is known (it takes two advances).
	if out.Kind != verdictBlocked && out.Reason != reasonStopped && known && act.State != diag.ActivityUnknown && len(positions) > 0 {
		out.RuledOut = append(out.RuledOut, ruledOut{Code: "stalled", Partitions: len(positions)})
	}
	if out.Kind != verdictHot && out.Reason != reasonStopped && known && len(lags) >= 3 {
		r := ruledOut{Code: "hot", Partitions: len(lags), Min: pointTo(slices.Min(lags)), Max: pointTo(slices.Max(lags))}
		if *r.Min > 0 {
			ratio := float64(*r.Max) / float64(*r.Min)
			r.Ratio = &ratio
		}
		out.RuledOut = append(out.RuledOut, r)
	}
	if rebKnown && reb.Count == 0 && out.Reason != reasonStopped {
		out.RuledOut = append(out.RuledOut, ruledOut{Code: "rebalance", WindowMs: diag.RebalanceWindow.Milliseconds()})
	}
	return out
}

// nameFew makes the verdict "few" when the fewest partitions that hold fewShare of the lag are at most half of
// those whose lag is known, and the lag of them all reaches the least one that makes a partition hot.
func (out *crossingVerdict) nameFew(positions []positionOut, members []source.Member) {
	var lagging []positionOut
	var total int64
	for _, p := range positions {
		if p.Lag != nil {
			lagging = append(lagging, p)
			total += *p.Lag
		}
	}
	if total < diag.HotMinLag {
		return
	}
	slices.SortStableFunc(lagging, func(a, b positionOut) int { return cmp.Compare(*b.Lag, *a.Lag) })
	n, held := 0, int64(0)
	for float64(held) < fewShare*float64(total) {
		held += *lagging[n].Lag
		n++
	}
	if 2*n > len(lagging) {
		return
	}
	hosts := map[string]string{}
	for _, m := range members {
		hosts[m.ID] = diag.CleanHost(m.ClientHost)
	}
	out.Kind, out.Share = verdictFew, float64(held)/float64(total)
	out.Member, out.Host = lagging[0].Member, hosts[lagging[0].Member]
	for _, p := range lagging[:n] {
		out.Partitions = append(out.Partitions, p.Partition)
		if p.Member != out.Member {
			out.Member = ""
		}
		if hosts[p.Member] != out.Host {
			out.Host = ""
		}
	}
	slices.Sort(out.Partitions)
}

func pointTo[T any](v T) *T { return &v }

// blockedCrossing is a crossing of the group whose verdict is blocked: the page of the group says it at its top, with the way to the jump.
type blockedCrossing struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	Lag       *int64 `json:"lag,omitempty"`
	// Since is the date from which the partition has not moved (Unix ms); NoCommit says that it is the date from which Koncierge watches.
	Since    int64 `json:"since,omitempty"`
	NoCommit bool  `json:"no_commit,omitempty"`
	// Others are the other partitions of the topic that stand still too, in order (a limited list: the activity keeps the oldest
	// ones). The group page names them, and the jump of several partitions takes them all.
	Others []int32 `json:"others,omitempty"`
}

// blockedCrossings gives, for each topic of the group that has a partition standing still, the verdict of its crossing when it is blocked:
// the same judgement as the route of the crossing (crossingVerdictOf), on the positions already read for the page, so that the page asks
// nothing more. Only the topics of the partitions that the activity lists as standing still are judged (a limited list, the oldest first).
func blockedCrossings(g *source.Group, all []positionOut, in diag.Input) []blockedCrossing {
	act, known := in.Activity[g.Name]
	if !known || len(act.Stalled) == 0 {
		return nil
	}
	reb, rebKnown := in.RebalancesOf(g.Name)
	reads := diag.GroupReads(g, in.Manual)
	var out []blockedCrossing
	seen := map[string]bool{}
	for _, s := range act.Stalled {
		if s.Partition == nil || seen[s.Topic] {
			continue
		}
		seen[s.Topic] = true
		// A copy: the verdict marks the positions it judges.
		var positions []positionOut
		for _, po := range all {
			if po.Topic == s.Topic {
				positions = append(positions, po)
			}
		}
		v := crossingVerdictOf(s.Topic, positions, act, known, reads, reb, rebKnown)
		if v.Kind == verdictBlocked && v.Partition != nil {
			bc := blockedCrossing{Topic: s.Topic, Partition: *v.Partition, Lag: v.Lag, Since: v.Since, NoCommit: v.NoCommit}
			for _, o := range act.Stalled {
				if o.Partition != nil && o.Topic == s.Topic && *o.Partition != *v.Partition {
					bc.Others = append(bc.Others, *o.Partition)
				}
			}
			slices.Sort(bc.Others)
			bc.Others = slices.Compact(bc.Others)
			out = append(out, bc)
		}
	}
	return out
}
