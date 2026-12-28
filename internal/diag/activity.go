package diag

import (
	"slices"

	"koncierge/internal/source"
)

// Coordination of a group: who assigns the partitions.
const (
	// CoordManual: a classic group with no protocol type and no member, which is what a consumer
	// that assigns its partitions itself (assign(), Flink, Spark) leaves in Kafka: it only
	// commits. Nothing in Kafka says whether it still runs, so it is judged by its commits.
	CoordManual = "manual"
	// CoordCoordinated: every other group; its members tell whether it runs.
	CoordCoordinated = "coordinated"
)

// What the commits of a manual group say of it.
const (
	ActivityActive   = "active"
	ActivityInactive = "inactive"
	// ActivityUnknown: fewer than two advances of the position were seen, which tells neither.
	ActivityUnknown = "unknown"
)

// Where the advances of the position were read.
const (
	SourceStream   = "stream"   // __consumer_offsets, every commit as written
	SourceCaptures = "captures" // the positions asked every 15 s: coarser
)

const (
	// activeFloor is the least time a group is still active after its last advance, in ms.
	activeFloor = 5 * 60 * 1000
	// sameInstant: advances closer than this are one instant (the partitions of one request).
	sameInstant = 1000
)

// CoordinationOf says how a group is coordinated. Only a classic group, described, with an empty
// protocol type and no member, is manual (a group whose description failed has none to show): a coordinated group whose members left keeps its protocol type
// and stays coordinated, with the judgement it has always had.
func CoordinationOf(g source.Group) string {
	if !g.Undescribed && (g.Type == "" || g.Type == "classic") && g.ProtocolType == "" && len(g.Members) == 0 {
		return CoordManual
	}
	return CoordCoordinated
}

// Advances holds the last three instants, in ms, at which the position of a group moved forward;
// 0 for one not seen. A reset is one instant, and a commit that repeats an offset is none. The
// third is there to tell the usual interval of the consumer from the one that a single odd
// advance (a reset made outside Koncierge, which looks like a commit) leaves.
type Advances struct {
	Last, Prev, Third int64
}

// Add notes an advance at an instant, which comes after the ones noted (an older one is ignored).
func (a *Advances) Add(at int64) {
	switch {
	case at < a.Last+sameInstant:
		a.Last = max(a.Last, at)
	default:
		a.Third, a.Prev, a.Last = a.Prev, a.Last, at
	}
}

// Merge gives the last three instants of two series.
func (a Advances) Merge(b Advances) Advances {
	ts := []int64{a.Last, a.Prev, a.Third, b.Last, b.Prev, b.Third}
	slices.Sort(ts)
	var out Advances
	for _, t := range ts {
		if t > 0 {
			out.Add(t)
		}
	}
	return out
}

// interval is the time between advances that the window is measured in: the last one, or the smaller
// of the last two when three are known.
func (a Advances) interval() int64 {
	if a.Third > 0 {
		return min(a.Last-a.Prev, a.Prev-a.Third)
	}
	return a.Last - a.Prev
}

// Window is how long after its last advance a group is still active: max(5 minutes, twice the
// interval), the same time that a partition or a topic that lags must have not moved to be said
// stalled while the group runs.
func (a Advances) Window() int64 {
	if a.Prev == 0 {
		return activeFloor
	}
	return max(activeFloor, 2*a.interval())
}

// Stall is a partition (Partition set: the stream gives the date of every advance) or a topic (the
// captures give the position of a topic only) that the group reads, that lags and does not move,
// whether the group goes on reading others or not.
type Stall struct {
	Topic     string `json:"topic"`
	Partition *int32 `json:"partition,omitempty"`
	// Since is the last advance known, Unix ms, or, when none was seen (NoCommit: no commit that
	// moved the position, which a commit of the same offset is not), the instant from which
	// Koncierge watches: the start of the stream, the last write of Koncierge, or the start of the
	// captures of the topic.
	Since    int64 `json:"since"`
	NoCommit bool  `json:"no_commit,omitempty"`
}

// Activity is what the commits of a manual group say of it.
type Activity struct {
	// State is ActivityActive, ActivityInactive or ActivityUnknown.
	State string `json:"active"`
	// Source is where the advances were read (SourceStream, SourceCaptures).
	Source string `json:"active_source"`
	// LastAdvance is the last instant the position moved forward, Unix ms; 0 when none was seen.
	LastAdvance int64 `json:"last_advance,omitempty"`
	// Window is the Window of its advances, ms (not in the API).
	Window int64 `json:"-"`
	// ActiveAt is the later of the first sight of the group by Koncierge and its last advance, Unix ms, kept
	// across restarts; 0 when unknown (not in the API). A group is abandoned when it is read by nobody and
	// this date is older than alerts.abandoned_days.
	ActiveAt int64 `json:"-"`
	// Stalled are the partitions (or, from the captures, the topics) that the group reads, that lag
	// and did not advance for longer than Window, the oldest first, up to a limit; StalledTotal counts
	// them all. Left to the collector, and live: empty when the group is unknown (fewer than two
	// advances seen) or has none (not in the API, the page of a group carries them).
	Stalled      []Stall `json:"-"`
	StalledTotal int     `json:"-"`
	// BeyondEnd is the number of partitions of the group whose committed offset is confirmed past the
	// end of the log (not in the API).
	BeyondEnd int `json:"-"`
	// Hot is where the lag of the group is, partition by partition: the partition that holds the most
	// of it (not in the API, the verdict reads it). Live only, with the stalls.
	Hot Hot `json:"-"`
}

// Hot is the partition of a group that holds the most of its lag, and what the share is taken of.
type Hot struct {
	Topic     string
	Partition int32
	// Lag is that of this partition, Total that of every partition whose lag is known, and Counted
	// how many those are (a partition up to date counts).
	Lag, Total int64
	Counted    int
}

// hotMinPartitions is the fewest partitions a group must have for one to be called hot: with two, one
// of them always holds half.
const hotMinPartitions = 3

// HotMinLag is the least lag of the hottest partition for a group to be said hot: a few dozen
// messages of a group in good order make no hot partition (seen at the bench, A7). It is also the
// least total lag for a few partitions to be named as holding it (the verdict of a crossing).
const HotMinLag = 1000

// Applies says whether one partition holds more than half of the lag of a group of at least three
// partitions: the rule of the diagnosis of the assistant, which had it before the verdict.
func (h Hot) Applies() bool {
	return h.Counted >= hotMinPartitions && h.Lag >= HotMinLag && 2*h.Lag > h.Total
}

// LagUnknown is the lag of a group when the end of some of its partitions is not known: a lag of
// zero then says nothing, since a partition whose end is not read counts for none.
const LagUnknown int64 = -1

// Judge says whether a manual group runs, at a date now (ms), given the advances of its position and
// its lag (LagUnknown when it cannot be told). It is active when the lag is nil, or when its position moved forward at two distinct
// instants and the last one is more recent than max(5 minutes, twice the interval between the two
// last): a consumer that commits every 10 minutes is active between two commits. With three advances
// known the interval is the smaller of the last two, the habit of the consumer: a reset made outside
// Koncierge (which looks like a commit) leaves a group that stopped an hour ago active for 5 minutes
// at most, not for two hours. It is unknown until two advances were seen, and inactive after.
func Judge(a Advances, lag, now int64, source string) Activity {
	return JudgeBeyond(a, lag, now, source, 0)
}

// JudgeBeyond is Judge for a group of which beyondEnd partitions have a commit confirmed past the end of
// the log (collector.BeyondEnd). Its lag is zero because the commit is above the end, which says nothing
// of the group reading: a lag of zero is no activity then, and it is judged on its advances like a group
// with a lag. A group that lags elsewhere is judged as always.
func JudgeBeyond(a Advances, lag, now int64, source string, beyondEnd int) Activity {
	out := Activity{Source: source, LastAdvance: a.Last, Window: a.Window(), BeyondEnd: beyondEnd}
	switch {
	case lag == 0 && beyondEnd == 0:
		out.State = ActivityActive
	case a.Prev == 0:
		out.State = ActivityUnknown
	case now-a.Last < a.Window():
		out.State = ActivityActive
	default:
		out.State = ActivityInactive
	}
	return out
}

// GroupReads says whether a group has someone reading: members, or, for a manual group, commits
// that move (manual maps the groups to what their commits say; nil judges none). Everything that
// tells a group running from a group stopped asks here.
func GroupReads(g *source.Group, manual map[string]Activity) bool {
	return g != nil && (len(g.Members) > 0 || ManualReads(g, manual))
}

// ManualReads says that a group assigns its partitions itself and that its commits say it runs.
func ManualReads(g *source.Group, manual map[string]Activity) bool {
	if g == nil {
		return false
	}
	a, ok := manual[g.Name]
	return ok && a.State == ActivityActive && CoordinationOf(*g) == CoordManual
}

func (in Input) reads(group string) bool { return GroupReads(in.Topology.Group(group), in.Manual) }

// Judgement is what the API says of the coordination of a group, all left out for a coordinated
// group (absent means coordinated) so that nothing changes for it.
type Judgement struct {
	// Coordination is "manual" for a group that assigns its partitions itself.
	Coordination string `json:"coordination,omitempty"`
	// Active is "active", "inactive" or "unknown" for a manual group, judged live only: absent in
	// a view at a date. A manual group with no position at all is "unknown".
	Active string `json:"active,omitempty"`
	// ActiveSource is where the advances of its position were read: "stream" or "captures" (the
	// positions asked every 15 s, coarser); empty when there is nothing to read.
	ActiveSource string `json:"active_source,omitempty"`
	// LastAdvance is when its position last moved forward, Unix ms.
	LastAdvance int64 `json:"last_advance,omitempty"`
	// Indiscernible: not active, and judged on the captures alone, which cannot tell a consumer
	// that stopped from one that is stuck or commits rarely.
	Indiscernible bool `json:"indiscernible,omitempty"`
}

// JudgementOf says how a group is coordinated, and whether it runs when it is manual.
func (in Input) JudgementOf(g *source.Group) Judgement {
	if g == nil {
		return Judgement{}
	}
	if CoordinationOf(*g) != CoordManual {
		// A coordinated group is judged by its members; only the date of its last advance is said.
		return Judgement{LastAdvance: in.Activity[g.Name].LastAdvance}
	}
	j := Judgement{Coordination: CoordManual}
	if in.Manual == nil {
		return j
	}
	a, ok := in.Manual[g.Name]
	if !ok {
		j.Active = ActivityUnknown
		return j
	}
	j.Active, j.ActiveSource, j.LastAdvance = a.State, a.Source, a.LastAdvance
	j.Indiscernible = a.State != ActivityActive && a.Source == SourceCaptures
	return j
}
