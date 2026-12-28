package offsetstream

import (
	"log/slog"
	"time"

	"koncierge/internal/clock"
)

// Topic is the internal topic of the commits and of the metadata of the groups.
const Topic = "__consumer_offsets"

// State is what the stream can be trusted for.
type State int

const (
	// Starting: not every broker that leads a partition of the topic has
	// answered a fetch yet, so the position is not taken everywhere.
	Starting State = iota
	// Live: fetches are answered and nothing is refused. Anything a group did
	// after the stream went live is, or is about to be, in the view.
	Live
	// Denied: Kafka refuses to let this account read the topic (Read on
	// __consumer_offsets is missing). The caller goes back to its other sources.
	Denied
	// Failing: another error stopped the reading, or no fetch has been answered
	// for a while.
	Failing
	// Closed: Close was called, or the context given to Start ended.
	Closed
)

func (s State) String() string {
	switch s {
	case Starting:
		return "starting"
	case Live:
		return "live"
	case Denied:
		return "denied"
	case Failing:
		return "failing"
	case Closed:
		return "closed"
	}
	return "unknown"
}

// Window is the span of the commit rate (GroupInfo.PerMinute), in whole minutes.
const Window = 15 * time.Minute

// A fetch not answered for this long, on a stream that did get answers, is a
// stream that fails.
const stallAfter = 30 * time.Second

// advanceSame: advances closer than this, in ms, are one instant.
const advanceSame = 1000

// writeGrace is how long after an offsets write by Koncierge the commits of its group are still
// no advance: the record of the write is dated by the broker, whose clock may differ a little.
const writeGrace = 10 * time.Second

// The list of the rebalances of a group holds those of its last rebalancesSpan, its last
// rebalancesAlways even when older, and MaxRebalances at most. A list of MaxRebalances whose oldest
// is within the hour has been cut: the hour saw at least that many.
const (
	MaxRebalances    = 200
	rebalancesSpan   = time.Hour
	rebalancesAlways = 20
)

// What bounds the memory of the stream. What goes over a limit is not followed and
// is counted in Status.Dropped. Variables, for the tests.
var (
	// maxGroups is the number of groups followed.
	maxGroups = 10_000
	// maxPartitions is the number of committed offsets kept, one per (group, topic,
	// partition), all groups together (47 MB measured). The commits themselves are
	// counted whatever this limit.
	maxPartitions = 1_000_000
	// maxRebalances is the ceiling of the list of the rebalances of a group, see KeptRebalances.
	maxRebalances = MaxRebalances
	// maxRewinds is the number of rewound partitions kept for the caller to take, all groups together:
	// the oldest go first. A reset of a hundred thousand partitions is taken whole only if the caller
	// comes back before the next.
	maxRewinds = 50_000
	// maxForgets is the number of aggregates of null values (one per group, topic and instant) kept for the
	// caller to take: the oldest go first, counted in ForgetsDropped. They are far fewer than the partitions.
	maxForgets = 50_000
	// forgetGap: the null values of one group and one topic that stand less than this apart are one aggregate.
	forgetGap = time.Second
	// rateWindow is the span of the commit rate, in whole minutes.
	rateWindow = Window
	// maxCommitsPerSecond is the ceiling of the stream: above this rate of commits over the last
	// minute (every group together), the stream gives up the offsets and only counts the commits, see
	// Status.Capped. It is a ceiling of CPU, not of memory: the stream costs about 25 µs a commit, so
	// 20 000 a second take half a core. The README advises collect.consumer_offsets: false above 40 000.
	// The rate is the one the commits were written at (the date of their records), not the one they are read at:
	// a stream that catches up after an outage reads a backlog at once, and that is no burst of commits.
	maxCommitsPerSecond = 20_000
)

// capSeconds is the span over which the rate of the commits is judged, in seconds.
const capSeconds = 60

// Options of a stream. The zero value is usable.
type Options struct {
	// Clock is the time of the stream; the real one by default. It dates the
	// rate window, the status and the states seen by ObserveState.
	Clock clock.Clock
	// Logger receives the rare events (the first record of each unknown version);
	// nothing is logged when it is nil.
	Logger *slog.Logger
}

// Dropped counts what went over a limit.
type Dropped struct {
	// Groups: records of groups that were not followed for want of room.
	Groups uint64
	// Partitions: offsets that were not kept for want of room.
	Partitions uint64
	// Rebalances: rebalances that left the list of their group to make room.
	Rebalances uint64
}

// Status is the state and the diagnosis of the stream. It does not depend on
// the number of groups.
type Status struct {
	State State
	// Error is the last error of the reading, ErrorAt its time; they are kept
	// once the state is Live again.
	Error   string
	ErrorAt time.Time
	// Errors counts the polls that came back with an error since the start.
	Errors uint64
	// Gaps counts the losses of data that the client reported (a log that went back): what was
	// written in between is not in the stream, and the memberships it held are no longer the
	// reference.
	Gaps uint64

	StartedAt time.Time
	// LastRecordAt is the time of the last record read (the clock of the
	// broker), zero before any record.
	LastRecordAt time.Time
	// Lag is the number of records written to the topic and not read yet, all
	// its partitions together, as of the last fetch that returned records
	// (against the last stable offset: a transaction still open holds records
	// back).
	Lag int64

	// Records is every record read. Among them: Commits (offsets committed).
	Records uint64
	Commits uint64
	// UnknownKeys counts by key version (types of a newer Kafka: those of Kafka 4.4.0 are ignored, see ignoredKey);
	// UnknownCommitValues and UnknownGroupValues by value version. A group with
	// an unknown value version is Untracked, see GroupInfo.
	UnknownKeys         map[int16]uint64
	UnknownCommitValues map[int16]uint64
	UnknownGroupValues  map[int16]uint64

	// Groups and Partitions are what is held now, against the limits.
	Groups     int
	Partitions int
	Dropped    Dropped

	// Capped: the commits read over the last minute went above the ceiling (maxCommitsPerSecond), so
	// the offsets are no longer held (Partitions is 0, Commits says nothing of them) and the caller reads
	// them from its other sources. What is still read and is right: Commits and the count of the commits
	// of each group (CommitsTotal, PerMinute, LastCommit), the metadata and the rebalances of the groups.
	// CappedAt is when the cap began. The cap ends when the last minute is at or under the ceiling
	// again: the offsets are then followed as at the start of the stream, that is, a partition is held
	// once a commit of it is read.
	Capped   bool
	CappedAt time.Time
	// UncappedAt is when the last cap ended, zero if none did. The offsets held are those committed
	// since: before it, a partition that committed only while capped is not held, so the list of the
	// partitions of a group is complete from this date, not from StartedAt.
	UncappedAt time.Time
}

// Member is a member of a classic group, as the coordinator wrote it.
type Member struct {
	ID         string
	InstanceID string // static membership, empty otherwise
	// SessionTimeoutMs is the session timeout that the member declared when it joined, as the metadata of the
	// group holds it (0 when it is not known: a seed from DescribeGroups does not carry it). It is the delay,
	// not the time left: the last heartbeat is not published.
	SessionTimeoutMs int32
	// RebalanceTimeoutMs is the rebalance timeout that the member declared (0 when not known).
	RebalanceTimeoutMs int32
	// ClientID and ClientHost are what the member declared and what the coordinator saw: the host is the address of the
	// client without the leading "/" that Kafka writes (InetAddress.toString); both are empty when not known (a seed).
	ClientID   string
	ClientHost string
}

// identity is what a member is across generations: the instance id of a static
// member (its member id changes at each restart), the member id otherwise.
func (m Member) identity() string {
	if m.InstanceID != "" {
		return "i:" + m.InstanceID
	}
	return "m:" + m.ID
}

// Membership is what the group looks like at a generation.
type Membership struct {
	// Generation is -1 when not known (a seed does not have it).
	Generation   int32
	ProtocolType string
	Protocol     string
	Members      []Member
	// Leader is the member id of the leader of the group (classic protocol: the member that computed the assignment), empty
	// when the record does not name one or the group was not read from the stream.
	Leader string
	// AssignMs is the time the leader took to compute the assignment, as the record of the generation dates it (its time
	// minus the CurrentStateTimestamp of the group), when AssignKnown: kept between 0 and one hour, else absent.
	AssignMs    int64
	AssignKnown bool
}

// Rebalance is a new generation of a group, read from its metadata.
type Rebalance struct {
	// Seq is the order of the rebalances of the stream, from 1: the caller
	// keeps the last one it took and asks for the following.
	Seq   uint64
	Group string
	// At is the time of the record that carries the new generation, that is,
	// when the coordinator stored it.
	At time.Time

	Generation int32
	// PreviousGeneration is -1 when the stream had not read the group before
	// (a seed does not carry it). When it is greater than Generation, the group
	// was removed and made again. The group made empty at the generation 0, as
	// Kafka 4 writes it, is no rebalance.
	PreviousGeneration int32
	// Baseline: there was no view of the group before, so Joined is every member
	// of the new generation, some of which may have been there already.
	Baseline bool
	// Joined and Left are the members that came and went, by identity (the
	// instance id of a static member, the member id otherwise).
	Joined []Member
	Left   []Member
	// Members is the number of members of the new generation.
	Members  int
	Protocol string
	// Leader is the member id of the leader of the new generation, LeaderClientID and LeaderHost what it declared;
	// AssignMs is the time it took to compute the assignment (see Membership), when AssignKnown.
	Leader         string
	LeaderClientID string
	LeaderHost     string
	AssignMs       int64
	AssignKnown    bool
	// Duration is the time the group was seen rebalancing before this record
	// (from the first ObserveState that saw it so), a lower bound: the
	// rebalance began before that. Zero when no state was seen.
	Duration time.Duration
}

// GroupInfo is what the stream knows of a group.
type GroupInfo struct {
	Name string
	Membership
	// FromStream: the membership comes from the metadata read in the stream;
	// Seeded: it was given by Seed and no record has replaced it yet. Neither:
	// the membership is not known.
	FromStream bool
	Seeded     bool
	// Rebalances are the last ones, the oldest first.
	Rebalances []Rebalance

	// CommitsTotal is every commit read for the group; LastCommit the time of
	// the last (zero before any). PerMinute counts the commits by minute over
	// the window, the oldest first, the last being the minute under way
	// (partial); it ends on the minute of the clock of the stream.
	CommitsTotal uint64
	LastCommit   time.Time
	// LastAdvance, PrevAdvance and ThirdAdvance are the last three instants at which a commit moved forward an
	// offset the stream held (a first commit of a partition is no advance: nothing to compare
	// with); zero when not seen. A commit that repeats an offset, or goes back, is none, and
	// commits less than a second apart are one instant.
	LastAdvance, PrevAdvance, ThirdAdvance time.Time
	// AdvancesSince is the last time the advances were forgotten (the positions were written by
	// Koncierge, the group was deleted): they are watched from then, which is later than the
	// start of the stream. Zero when they never were.
	AdvancesSince time.Time
	PerMinute     []uint32
	// Partitions is the number of committed offsets kept for the group.
	Partitions int

	// CommitsUntracked: a commit of the group has a value version unknown to the
	// package, so its offsets are not held (the count and the time of its
	// commits are still right). MembersUntracked: the same for its metadata, so
	// no membership is held. The caller reads these with the other sources.
	// Both end with the removal of the group.
	CommitsUntracked bool
	MembersUntracked bool
}

// PartitionCommit is the last offset committed by a group for a partition.
type PartitionCommit struct {
	Topic     string
	Partition int32
	Offset    int64
	// At is the time of the commit: the one the coordinator wrote in it, the
	// time of the record otherwise.
	At time.Time
}

// PartitionAdvance is when a commit last moved forward the offset of a group on a partition. It is
// not the time of the last commit (PartitionCommit.At): a consumer that stalled and commits the
// same offset again has a fresh commit and no advance.
type PartitionAdvance struct {
	Topic     string
	Partition int32
	At        time.Time
}

// Rewind is a commit that put the position of a group on a partition below the one the stream held
// for it. A reset is a commit like any other: nothing in the record says who wrote it.
type Rewind struct {
	// Seq is the order of the rewinds of the stream, from 1: the caller keeps the last one it took
	// and asks for the following.
	Seq       uint64
	Group     string
	Topic     string
	Partition int32
	// Old is the offset held, New the one committed (New < Old).
	Old, New int64
	// At is the time of the commit: the one the coordinator wrote in it, the time of the record otherwise.
	At time.Time
}

// Forgotten is what the null values of a group on a topic took away at one instant (OffsetDelete, a deleted
// topic, an expiry, DeleteGroups: Kafka writes the same null value for each): the positions, not one entry
// by partition. The cause is not in the record, the caller deduces it.
type Forgotten struct {
	// Seq is the order of the aggregates of the stream, from 1.
	Seq uint64
	// Group and Topic: Topic is empty for the null value of a group that held no offset aggregate.
	Group, Topic string
	// From and To are the first and the last null value of the instant.
	From, To time.Time
	// Partitions is the number of null values, Held the number of them the stream held a position for.
	Partitions, Held int
	// LastCommit is the most recent date of the commits of the positions held, zero when none was held:
	// it is the proof of an expiry, read before the position is forgotten.
	LastCommit time.Time
	// Whole: the null value of the group itself came with them (DeleteGroups).
	Whole bool
}
