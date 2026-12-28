package diag

import (
	"time"

	"koncierge/internal/offsetstream"
	"koncierge/internal/store"
)

// RebalanceWindow is the span over which rebalances are judged, and so kept: an hour.
const RebalanceWindow = time.Hour

// Where what is known of the rebalances of a group comes from.
const (
	// RebalanceStream: the stream of __consumer_offsets, which gives each rebalance of a classic
	// group at its date, with who came and who went.
	RebalanceStream = "stream"
	// RebalanceCaptures: the passages of the group in PreparingRebalance that the captures saw
	// (a classic group without a stream that holds it); some are missed between two captures.
	RebalanceCaptures = "captures"
	// RebalanceEpoch: the epoch of a group of the consumer protocol (KIP-848), which the stream does
	// not tell; Events is then empty.
	RebalanceEpoch = "epoch"
	// RebalanceJournal: the rebalances that the journal of the cluster counts, for a date in the past (nothing is held in
	// memory for it); the stream or the captures wrote them.
	RebalanceJournal = "journal"
)

// RebalanceEvent is one rebalance of a group.
type RebalanceEvent struct {
	// At is when it happened, Unix ms: the record of the stream, or the first capture that saw the
	// group in PreparingRebalance.
	At int64
	// DurationMs is how long it lasted, a lower bound; 0 when unknown.
	DurationMs int64
	// Baseline: the stream had no view of the group before, so Joined is all its members.
	Baseline bool
	// FromEmpty and ToEmpty: the group had no member before it, or has none after it. The problem
	// never counts the second (the way back carries the restart), and the first only when the group
	// stayed empty for less than emptyStayMax.
	FromEmpty, ToEmpty bool
	// EmptyMs is how long the group had been empty before a rebalance FromEmpty, a lower bound; 0
	// when nothing dates it (the rebalance then does not count).
	EmptyMs int64
	// Joined and Left name the members that came and went (the stream only): the instance id of a
	// static member, the member id otherwise.
	Joined, Left []string
}

// EpochSample is the epoch of a group of the consumer protocol the first time a capture saw it so.
// Only changes are kept: an epoch holds until the next sample. It can fall (the group was removed
// and made again).
type EpochSample struct {
	At    int64
	Epoch int32
	// Empty: the group had no member at that sample. A rise of the epoch to such a sample never
	// counts, and one from it only after a stay empty shorter than emptyStayMax (counted from the
	// first sample of the run of empty samples).
	Empty bool
}

// GroupRebalancing is what is known of how a group rebalances, over the last RebalanceWindow, for
// the problem of the rebalances to judge. It holds facts, no verdict.
type GroupRebalancing struct {
	Source string
	// Events are the rebalances of the window, the oldest first (stream and captures).
	Events []RebalanceEvent
	// State is the state of the group at the last capture, and StateSince the first capture that
	// saw it in this state without a break, Unix ms: a lower bound of how long it has lasted.
	State      string
	StateSince int64
	// Epochs are the epochs of the window, the oldest first, with the last one before it (epoch
	// source only).
	Epochs []EpochSample
	// Lagging gives, for a group of the consumer protocol, each member that is behind the epoch of the target of the group or holds what
	// is no longer in its target, with the date (Unix ms) of the first capture that saw it so without a break. Nil when no
	// member is.
	Lagging map[string]int64
	// Described says that the last capture described the group: only then are its Lagging dates judged, as a group
	// the capture did not describe (or did not list) keeps its dates but says nothing new of its members.
	Described bool
	// CoveredFrom is the date (Unix ms) from which Events are whole: before it the stream was not read, or lost its data, or
	// Koncierge was not running. 0 when nothing is missing. Events before it are not counted: the journal tells them (Journal).
	CoveredFrom int64
	// Journal are the dates (Unix ms, oldest first) that the journal counts as rebalances in the part of the window that
	// CoveredFrom leaves out, or in the whole window for the journal source. JournalRead says that the journal was read whole
	// over that span (not cut, and kept that far back); without it a span that is missing says the count is a minimum.
	Journal     []int64
	JournalRead bool
}

// KindRebalancing: groups that rebalance too often or too long.
const KindRebalancing = "group_rebalancing"

// Thresholds of the problem of the rebalances.
const (
	// rebalancesMany: this many restarts in the window make a loop of restarts, in both protocols. A restart is a member
	// that leaves and comes back: two rebalances of a classic group, two rises of the epoch of a group of the consumer protocol.
	rebalancesMany = 5
	// rebalanceLong: a rebalance, or a stay in PreparingRebalance, that lasts longer than this is a
	// group that cannot settle.
	rebalanceLong = 5 * time.Minute
	// memberLaggingAfter: a member that stays behind the epoch of its group for this long is a member that does not
	// converge (group_member_lagging).
	memberLaggingAfter = 60 * time.Second
)

// RebalancesMany is rebalancesMany, for who says the threshold.
const RebalancesMany = rebalancesMany

// MemberLaggingAfter is memberLaggingAfter, for who says the threshold.
const MemberLaggingAfter = memberLaggingAfter

// emptyStayMax is how long a group may stay without member before its way back stops being a restart to count.
const emptyStayMax = store.EmptyStayMax

// countsAsRebalance says that a rebalance is one to count: the rule of store.CountsAsRebalance, the same for every number of
// rebalances the product shows.
func (e RebalanceEvent) countsAsRebalance() bool {
	return store.CountsAsRebalance(e.Baseline, e.FromEmpty, e.ToEmpty, e.EmptyMs)
}

// statePreparing is the state of a classic group that waits for its members to join.
const statePreparing = "PreparingRebalance"

// stateAssigning and stateReconciling are the states of a group of the consumer protocol (KIP-848)
// that moves its partitions: the coordinator computes the assignment, then the members apply it.
const (
	stateAssigning   = "Assigning"
	stateReconciling = "Reconciling"
)

// RebalanceSummary is what the page of a group says of its rebalances over the last RebalanceWindow.
type RebalanceSummary struct {
	// Count is the number of rebalances of the window. For the epoch source it is the gap of the
	// group epoch, a number of changes of assignment: one restart makes two of them.
	Count int `json:"count"`
	// Restarts is how many restarts the window holds, the number the threshold is read on: the members that left, a
	// start from empty counting one, when the stream names them; else half of Count, rounded down (a restart is
	// two rebalances, or two rises of the epoch).
	Restarts int `json:"restarts"`
	// AtLeast says that Count is a minimum: the list the stream keeps was cut at its ceiling within the hour, or part of the
	// hour was not seen and the journal does not say it (a restart of Koncierge, a loss of the stream, a date in the past), or
	// the source is the captures, which miss the rebalances between two of them.
	AtLeast bool `json:"at_least,omitempty"`
	// LongestMs is the longest of them, a lower bound, counting the stay in PreparingRebalance that
	// goes on; 0 when none was seen lasting. For the epoch source it is the stay in progress in
	// Assigning or Reconciling.
	LongestMs int64 `json:"longest_ms"`
	// Last is the date of the latest, Unix ms (for the epoch source, the capture that saw the epoch
	// rise last); left out when there is none.
	Last int64 `json:"last,omitempty"`
	// TopMember is the member that came or went the most often (the instance id of a static member,
	// the member id otherwise: a dynamic member that restarts changes it, nothing groups them by
	// client). The stream only; left out when it told no member.
	TopMember string `json:"top_member,omitempty"`
	// TopMemberMoves is how many times it came or went in the window (at least 2); left out with TopMember.
	TopMemberMoves int `json:"top_member_moves,omitempty"`
	// Threshold is the number of Restarts in the window from which the group is in the problem (RebalancesMany, whatever
	// the protocol): the screens draw it, they do not write it again.
	Threshold int `json:"threshold,omitempty"`
	// Over says that the group is in the problem group_rebalancing (the page draws its banner from it).
	Over bool `json:"over,omitempty"`
	// Source is where it was read: RebalanceStream, RebalanceCaptures or RebalanceEpoch.
	Source string `json:"source"`
}

// RebalancesOf sums up the rebalances of a group, as of the date of the reading (Topology.At).
// False when they are not known (a date in the past, a group the collection does not follow).
func (in Input) RebalancesOf(group string) (RebalanceSummary, bool) {
	s, ok := in.summaryOf(group)
	if ok {
		s.Threshold = rebalancesMany
		s.Over = s.Restarts >= rebalancesMany || s.LongestMs > rebalanceLong.Milliseconds()
	}
	return s, ok
}

// protocolConsumer is the protocol type of the groups of consumers; the groups of Kafka Connect
// (connect) and the others rebalance for reasons of their own (a connector added), not by a fault.
const protocolConsumer = "consumer"

// judgesRebalances says that the rebalances of a group are judged: a group of the consumer protocol
// (KIP-848) or a classic one whose protocol type is consumer. A group that the topology does not
// know, or does not describe, is judged on what it told.
func (in Input) judgesRebalances(group string) bool {
	g := in.Topology.Group(group)
	return g == nil || g.Type == protocolConsumer || g.ProtocolType == "" || g.ProtocolType == protocolConsumer
}

func (in Input) summaryOf(group string) (RebalanceSummary, bool) {
	r, ok := in.Rebalancing[group]
	if !ok || in.Topology == nil || !in.judgesRebalances(group) {
		return RebalanceSummary{}, false
	}
	switch r.Source {
	case RebalanceEpoch:
		es := epochSummary(r, in.Topology.At)
		// The rises of the epoch before the first sample were not seen, and the journal does not count them.
		es.AtLeast = r.CoveredFrom > 0 && r.CoveredFrom > in.Topology.At-RebalanceWindow.Milliseconds()
		es.Restarts = es.Count / 2
		return es, true
	case RebalanceStream, RebalanceCaptures, RebalanceJournal:
	default:
		return RebalanceSummary{}, false
	}
	now := in.Topology.At
	cut := now - RebalanceWindow.Milliseconds()
	s := RebalanceSummary{Source: r.Source}
	// The events of the stream are those of its list that are within the hour: as many as the list holds at most
	// say that it was cut, and that its oldest one is within the hour.
	s.AtLeast = r.Source == RebalanceStream && len(r.Events) >= offsetstream.MaxRebalances && now-r.Events[0].At < RebalanceWindow.Milliseconds()
	s.AtLeast = s.AtLeast || r.Source == RebalanceCaptures
	// What was not seen: before CoveredFrom for a live source, the whole window for the journal. The journal gives its dates.
	unseen := r.Source == RebalanceJournal || (r.CoveredFrom > 0 && r.CoveredFrom > cut)
	if unseen && !r.JournalRead {
		s.AtLeast = true
	}
	// The journal and the captures name nobody: a restart is half of their rebalances.
	var unnamed int
	for _, at := range r.Journal {
		if at >= cut && (now <= 0 || at <= now) && (r.CoveredFrom == 0 || at < r.CoveredFrom) {
			s.Count++
			unnamed++
			s.Last = max(s.Last, at)
		}
	}
	moves := map[string]int{}
	var left, joined, fromEmpty int
	for _, e := range r.Events {
		if (now > 0 && e.At < cut) || e.At < r.CoveredFrom || !e.countsAsRebalance() {
			continue
		}
		s.Count++
		s.Last = max(s.Last, e.At)
		s.LongestMs = max(s.LongestMs, e.DurationMs)
		if r.Source != RebalanceStream {
			unnamed++
			continue
		}
		// A restart is a member that leaves and comes back: a leaver that never returns (a group scaled down) is none, so the
		// restarts are the lesser of the leavers and the arrivals. The one that was alone leaves an empty group, and its way
		// back carries it.
		switch {
		case len(e.Left) > 0:
			left += len(e.Left)
		case e.FromEmpty:
			fromEmpty++
		}
		if !e.FromEmpty && !e.Baseline {
			joined += len(e.Joined)
		}
		// On a baseline every member is said to have joined, some were there already.
		if !e.Baseline {
			for _, m := range e.Joined {
				moves[m]++
			}
		}
		for _, m := range e.Left {
			moves[m]++
		}
	}
	s.Restarts += min(left, joined) + fromEmpty + unnamed/2
	if r.State == statePreparing && r.StateSince > 0 && now > r.StateSince {
		s.LongestMs = max(s.LongestMs, now-r.StateSince)
	}
	best := 0
	for m, n := range moves {
		if n > best || (n == best && m < s.TopMember) {
			s.TopMember, best = m, n
		}
	}
	if best < 2 {
		s.TopMember = "" // one coming or going names no culprit
	} else {
		s.TopMemberMoves = best
	}
	return s, true
}

// epochSummary sums up a group of the consumer protocol from its epochs. The epoch rises at each
// change of the assignment (2 for a member that restarts), so the gap over the window, the sum of
// the rises from one sample to the next, tells how much the group moved. The first sample ever
// known and a fall of the epoch (the group was removed and made again) count 0: nothing says how far
// the epoch went before, or how it got back to where it is. A rise to a sample without member counts
// 0, and one from it only when the group stayed empty for less than emptyStayMax: a consumer that
// restarts is a loop, a job run by cron is not. The sample before the window is
// the base of the first change inside it.
func epochSummary(r GroupRebalancing, now int64) RebalanceSummary {
	cut := now - RebalanceWindow.Milliseconds()
	s := RebalanceSummary{Source: RebalanceEpoch}
	var run int64 // the first sample of the run of empty samples that ends at prev
	if len(r.Epochs) > 0 && r.Epochs[0].Empty {
		run = r.Epochs[0].At
	}
	for i := 1; i < len(r.Epochs); i++ {
		prev, cur := r.Epochs[i-1], r.Epochs[i]
		counts := !cur.Empty && (!prev.Empty || cur.At-run < emptyStayMax.Milliseconds())
		if cur.Epoch > prev.Epoch && counts && (now <= 0 || cur.At >= cut) {
			s.Count += int(cur.Epoch - prev.Epoch)
			s.Last = max(s.Last, cur.At)
		}
		if cur.Empty && !prev.Empty {
			run = cur.At
		}
	}
	if (r.State == stateAssigning || r.State == stateReconciling) && r.StateSince > 0 && now > r.StateSince {
		s.LongestMs = now - r.StateSince
	}
	return s
}

// rebalanceIssue lists the groups that rebalance too often or too long. A classic group: at least
// rebalancesMany restarts in the window, or one, or a stay in PreparingRebalance, longer than
// rebalanceLong. A group of the consumer protocol: as many restarts (two rises of the epoch each) in
// the window, or a stay in Assigning or Reconciling longer than rebalanceLong. It holds while one
// of them does, and is gone when none does: nothing is kept. The value of an item is its number of restarts.
func rebalanceIssue(in Input) (Issue, bool) {
	var items []Item
	for name := range in.Rebalancing {
		if s, ok := in.RebalancesOf(name); ok && s.Over {
			items = append(items, Item{Name: name, Value: int64(s.Restarts), LongestMs: s.LongestMs})
		}
	}
	if len(items) == 0 {
		return Issue{}, false
	}
	teams := in.ownersOf(KindRebalancing, nameSeq(items))
	objects := in.objectsOf(items)
	all := names(items)
	items, total := sortItems(items)
	return Issue{ID: KindRebalancing, Kind: KindRebalancing, Severity: Warn, Levels: ObjLevels(ObjGroup, LevelWarn, all), Focus: Focus{Groups: names(items)}, Items: items, Total: total, Teams: teams, Objects: objects}, true
}

// KindMemberLagging: groups of the consumer protocol with a member that stays behind the epoch of the group, or holds
// what is no longer in its target, for memberLaggingAfter or more.
const KindMemberLagging = "group_member_lagging"

// memberLaggingIssue lists the groups with a member behind for memberLaggingAfter or more, as of the date of the reading
// (Topology.At). A group that is in the problem group_rebalancing is left to it: the long rebalance wins. The value of an
// item is how many of its members are so, Since the date of the first of them, and Lagging each with its date.
func memberLaggingIssue(in Input) (Issue, bool) {
	if in.Topology == nil || in.Topology.At <= 0 {
		return Issue{}, false
	}
	now, after := in.Topology.At, memberLaggingAfter.Milliseconds()
	var items []Item
	for name, r := range in.Rebalancing {
		if len(r.Lagging) == 0 || !r.Described {
			continue
		}
		if s, ok := in.RebalancesOf(name); ok && s.Over {
			continue
		}
		var held map[string]int64
		var first int64
		for id, since := range r.Lagging {
			if now-since < after {
				continue
			}
			if held == nil {
				held = map[string]int64{}
			}
			held[id] = since
			if first == 0 || since < first {
				first = since
			}
		}
		if held != nil {
			items = append(items, Item{Name: name, Value: int64(len(held)), Since: first, Lagging: &held})
		}
	}
	if len(items) == 0 {
		return Issue{}, false
	}
	teams := in.ownersOf(KindMemberLagging, nameSeq(items))
	objects := in.objectsOf(items)
	all := names(items)
	items, total := sortItems(items)
	return Issue{ID: KindMemberLagging, Kind: KindMemberLagging, Severity: Warn, Levels: ObjLevels(ObjGroup, LevelWarn, all), Focus: Focus{Groups: names(items)}, Items: items, Total: total, Teams: teams, Objects: objects}, true
}
