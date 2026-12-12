package collector

import (
	"slices"
	"strings"
	"time"

	"koncierge/internal/offsetstream"
)

// Why the window of reprocessing of a group is not known (Reprocess): the stream is not read, it holds no offsets (capped),
// it left the group out (untracked), or it has not seen two validations that moved forward (unseen).
const (
	ReprocessStreamOff = "stream_off"
	ReprocessCapped    = "capped"
	ReprocessUntracked = "untracked"
	ReprocessUnseen    = "unseen"
	// ReprocessIdle: the group has no member, or its last validation is older than several cadences: it reads nothing, no window to say.
	ReprocessIdle = "idle"
	// reprocessStaleEvery is how many cadences without a validation make the window stale.
	reprocessStaleEvery = 3
)

// Reprocess is what a group would read again after a hard stop: the offsets it jumps between two validations, summed over
// its partitions (about messages: a compacted topic or transactions make them differ), the mean time between two
// validations, and the date of its last one (ms).
type Reprocess struct {
	Messages int64 `json:"messages"`
	EveryMs  int64 `json:"every_ms"`
	At       int64 `json:"at"`
}

// reprocessSource is a stream that tells the jumps of the validations. A simulated one may not.
type reprocessSource interface {
	Reprocess(group string) (jumps uint64, everyMs int64, ok bool)
}

// ReprocessReader gives, for the groups of a cluster, their window of reprocessing from the stream, read once: nil and the
// reason (Reprocess* constants) when it is not known. A cluster that reads no stream has no reason either (the screens
// that do not read the stream stay as they were). The status of the stream is taken a single time.
func (c *Cluster) ReprocessReader() func(name string) (*Reprocess, string) {
	s := c.OffsetStream()
	rs, _ := s.(reprocessSource)
	if s == nil {
		return func(string) (*Reprocess, string) { return nil, "" }
	}
	if rs == nil {
		return func(string) (*Reprocess, string) { return nil, ReprocessStreamOff }
	}
	st := s.Status()
	if st.State != offsetstream.Live {
		return func(string) (*Reprocess, string) { return nil, ReprocessStreamOff }
	}
	if st.Capped {
		return func(string) (*Reprocess, string) { return nil, ReprocessCapped }
	}
	return func(name string) (*Reprocess, string) {
		gi, held := s.Group(name)
		if held && gi.CommitsUntracked {
			return nil, ReprocessUntracked
		}
		if !held {
			if st.Dropped.Groups > 0 {
				return nil, ReprocessUntracked
			}
			return nil, ReprocessUnseen
		}
		jumps, every, ok := rs.Reprocess(name)
		if !ok {
			return nil, ReprocessUntracked
		}
		if every <= 0 {
			return nil, ReprocessUnseen
		}
		if age := c.clk.Now().Sub(gi.LastCommit); age > reprocessStaleEvery*time.Duration(every)*time.Millisecond {
			return nil, ReprocessIdle
		}
		return &Reprocess{Messages: int64(jumps), EveryMs: every, At: gi.LastCommit.UnixMilli()}, ""
	}
}

// StreamHealth is the state of the stream of __consumer_offsets, as the state of the collection
// tells it: what the reading can be trusted for, and what it holds. Left out where the cluster
// reads none.
type StreamHealth struct {
	// State is starting, live, denied (Read on the topic is missing: the captures are used),
	// failing or closed.
	State string `json:"state"`
	// Error is the last error of the reading, ErrorAt its date (ms).
	Error   string `json:"error,omitempty"`
	ErrorAt int64  `json:"error_at,omitempty"`
	// StartedAt is when the stream began: what was written before is not in it.
	StartedAt    int64 `json:"started_at"`
	LastRecordAt int64 `json:"last_record_at,omitempty"`
	// Lag is the number of records written and not read yet.
	Lag     int64  `json:"lag"`
	Records uint64 `json:"records"`
	Commits uint64 `json:"commits"`
	// Capped: the commits read over the last minute went above the ceiling of the stream (20 000 a
	// second), so it holds no offsets any more and counts the commits only: the commits of the groups
	// are those of the captures. CappedAt is when it began (ms). Both end when the rate falls back.
	Capped   bool  `json:"capped,omitempty"`
	CappedAt int64 `json:"capped_at,omitempty"`
	// Groups and Partitions are what is held, against the limits that count in Dropped*.
	Groups            int    `json:"groups"`
	Partitions        int    `json:"partitions"`
	DroppedGroups     uint64 `json:"dropped_groups,omitempty"`
	DroppedPartitions uint64 `json:"dropped_partitions,omitempty"`
	DroppedRebalances uint64 `json:"dropped_rebalances,omitempty"`
	// The records of a version the reading does not know, by version: a format that Kafka
	// changed. The groups they belong to are read from the captures.
	UnknownKeys         map[int16]uint64 `json:"unknown_keys,omitempty"`
	UnknownCommitValues map[int16]uint64 `json:"unknown_commit_values,omitempty"`
	UnknownGroupValues  map[int16]uint64 `json:"unknown_group_values,omitempty"`
}

// streamHealth words the status of a stream.
func streamHealth(s offsetstream.Status) *StreamHealth {
	h := &StreamHealth{State: s.State.String(), Error: s.Error, StartedAt: s.StartedAt.UnixMilli(), Lag: s.Lag,
		Records: s.Records, Commits: s.Commits, Groups: s.Groups, Partitions: s.Partitions,
		DroppedGroups: s.Dropped.Groups, DroppedPartitions: s.Dropped.Partitions, DroppedRebalances: s.Dropped.Rebalances}
	if !s.ErrorAt.IsZero() {
		h.ErrorAt = s.ErrorAt.UnixMilli()
	}
	if s.Capped {
		h.Capped, h.CappedAt = true, s.CappedAt.UnixMilli()
	}
	if !s.LastRecordAt.IsZero() {
		h.LastRecordAt = s.LastRecordAt.UnixMilli()
	}
	for _, m := range []struct {
		from map[int16]uint64
		to   *map[int16]uint64
	}{{s.UnknownKeys, &h.UnknownKeys}, {s.UnknownCommitValues, &h.UnknownCommitValues}, {s.UnknownGroupValues, &h.UnknownGroupValues}} {
		if len(m.from) > 0 {
			*m.to = m.from
		}
	}
	return h
}

// Where the commits of a group come from.
const (
	CommitsFromStream   = "stream"   // read in __consumer_offsets, as they were written
	CommitsFromCaptures = "captures" // deduced from the offsets of the captures
)

// CommitOut is the last commit of a group on one partition.
type CommitOut struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	Offset    int64  `json:"offset"`
	// At is when the commit was written (ms).
	At int64 `json:"at"`
}

// GroupCommits is what is known of the commits of a group, and from where. From the stream the
// time of the last commit of each partition and the number of commits by minute are exact; from
// the captures they are not known, and Stream says why the stream does not tell them.
type GroupCommits struct {
	Source string `json:"source"`
	// Stream is the state of the reading of __consumer_offsets: off (not read), starting, live,
	// denied, failing or closed.
	Stream string `json:"stream"`
	// Error is why the reading is denied or failing.
	Error string `json:"error,omitempty"`
	// Untracked: the group has a commit of a version the reading does not know.
	Untracked bool `json:"untracked,omitempty"`
	// Dropped: the stream has no room for more groups and does not hold this one.
	Dropped bool `json:"dropped,omitempty"`
	// Capped: the commits go above the ceiling of the stream, which holds no offsets then.
	Capped bool `json:"capped,omitempty"`
	// Since is when the stream began (ms): a group that committed nothing since has no commit
	// in it, whatever it did before.
	Since int64 `json:"since,omitempty"`
	// LastCommit is the last commit seen (ms): the stream's when it holds one, else the date kept without a limit
	// (lastactivity.go), which survives a restart and, without the stream, is that of the last reading in which a
	// position of the group changed (Source says which: captures, not exact).
	LastCommit   int64  `json:"last_commit,omitempty"`
	CommitsTotal uint64 `json:"commits_total"`
	// PerMinute counts the commits by minute over WindowMinutes, the oldest first, the last
	// being the minute under way. Rate is their mean per minute over the whole minutes since
	// the stream began, left out while there is none.
	WindowMinutes int      `json:"window_minutes,omitempty"`
	PerMinute     []uint32 `json:"per_minute,omitempty"`
	Rate          *float64 `json:"rate,omitempty"`
	// Partitions are the last commits held, the oldest first, up to the limit asked;
	// PartitionsTotal counts all of them.
	PartitionsTotal int         `json:"partitions_total"`
	Partitions      []CommitOut `json:"partitions,omitempty"`
}

// StreamHealth is the state of the stream of __consumer_offsets, nil when the cluster reads none.
func (c *Cluster) StreamHealth() *StreamHealth {
	s := c.OffsetStream()
	if s == nil {
		return nil
	}
	return streamHealth(s.Status())
}

// GroupCommits gives the commits of a group from the stream when it is live and holds them, and
// says what stands in the way otherwise. limit bounds the partitions listed.
func (c *Cluster) GroupCommits(name string, limit int) GroupCommits {
	out := c.groupCommits(name, limit)
	if out.Source == CommitsFromStream && out.LastCommit != 0 {
		return out // the stream's date is exact; the captures' dates come up to an interval later
	}
	if at, ok := c.LastActivity(ActivityGroup, name, ActivityCommit); ok && at > out.LastCommit {
		out.LastCommit = at
	}
	return out
}

func (c *Cluster) groupCommits(name string, limit int) GroupCommits {
	s := c.OffsetStream()
	if s == nil {
		return GroupCommits{Source: CommitsFromCaptures, Stream: StreamOff}
	}
	st := s.Status()
	out := GroupCommits{Source: CommitsFromCaptures, Stream: st.State.String(), Error: st.Error}
	if st.State != offsetstream.Live {
		return out
	}
	out.Error = ""
	if st.Capped {
		out.Capped = true // the offsets are given up, the captures have them
		return out
	}
	gi, held := s.Group(name)
	if held && gi.CommitsUntracked {
		out.Untracked = true
		return out
	}
	if !held && st.Dropped.Groups > 0 {
		// It has no room for every group: this one may be among those it left, and it says nothing.
		out.Dropped = true
		return out
	}
	// The partitions are those committed since the stream began, or since its last cap ended: a
	// partition that committed only while capped is not held.
	since := st.StartedAt
	if st.UncappedAt.After(since) {
		since = st.UncappedAt
	}
	out.Source, out.Since = CommitsFromStream, since.UnixMilli()
	if !held {
		// Nothing since the stream began: the minutes of its window are empty, for want of a
		// commit and not for want of a reading.
		out.WindowMinutes = int(offsetstream.Window / time.Minute)
		out.PerMinute = make([]uint32, out.WindowMinutes)
		out.Rate = rateOf(out.PerMinute, c.clk.Now(), st.StartedAt)
		return out
	}
	out.CommitsTotal = gi.CommitsTotal
	if !gi.LastCommit.IsZero() {
		out.LastCommit = gi.LastCommit.UnixMilli()
	}
	out.WindowMinutes, out.PerMinute = len(gi.PerMinute), gi.PerMinute
	out.Rate = rateOf(gi.PerMinute, c.clk.Now(), st.StartedAt)
	commits, ok := s.Commits(name)
	if !ok {
		return out
	}
	out.PartitionsTotal = len(commits)
	slices.SortStableFunc(commits, func(a, b offsetstream.PartitionCommit) int {
		if d := a.At.Compare(b.At); d != 0 {
			return d
		}
		if d := strings.Compare(a.Topic, b.Topic); d != 0 {
			return d
		}
		return int(a.Partition) - int(b.Partition)
	})
	for _, pc := range commits[:min(len(commits), max(limit, 0))] {
		out.Partitions = append(out.Partitions, CommitOut{Topic: pc.Topic, Partition: pc.Partition, Offset: pc.Offset, At: pc.At.UnixMilli()})
	}
	return out
}

// rateOf is the mean of the minutes of a window that the stream saw whole: not the one under
// way, and none that began before the stream did. Nil when no minute is.
func rateOf(perMinute []uint32, now, startedAt time.Time) *float64 {
	n := len(perMinute)
	if n < 2 {
		return nil
	}
	nowMin := now.UnixMilli() / 60_000
	var sum, minutes float64
	for i := 0; i < n-1; i++ {
		if (nowMin-int64(n-1)+int64(i))*60_000 < startedAt.UnixMilli() {
			continue
		}
		sum += float64(perMinute[i])
		minutes++
	}
	if minutes == 0 {
		return nil
	}
	r := sum / minutes
	return &r
}

// SessionTimeouts gives, by member id, the session timeout (in milliseconds) that each member of a classic
// group declared when it joined, as the stream of __consumer_offsets read it in the metadata of the group. Nil
// when the stream is not live, does not hold the membership of the group from its own records (a seed from
// another source carries none), or the group declares none. It is the delay and not the time left: the last
// heartbeat of a member is not published.
func (c *Cluster) SessionTimeouts(name string) map[string]int32 {
	s := c.OffsetStream()
	if s == nil || s.Status().State != offsetstream.Live {
		return nil
	}
	gi, held := s.Group(name)
	if !held || !gi.FromStream {
		return nil
	}
	var out map[string]int32
	for _, m := range gi.Members {
		if m.SessionTimeoutMs > 0 {
			if out == nil {
				out = map[string]int32{}
			}
			out[m.ID] = m.SessionTimeoutMs
		}
	}
	return out
}

// Why the leader of a group is not known: the reasons of Cluster.Leader.
const (
	LeaderNoStream = "no_stream" // the stream of __consumer_offsets is not read, or not live
	LeaderNotHeld  = "not_held"  // the stream does not hold the metadata of this group (not seen since it began, or dropped)
	LeaderNoMember = "no_member" // the group is held but names no leader: no member, or a protocol without a leader
)

// LeaderInfo is the member that computes the assignment of a classic group, as the metadata of the group names it.
type LeaderInfo struct {
	Member, ClientID, Host string
	// AssignMs is the time the leader took to compute the assignment of the current generation, when the stream dated it.
	AssignMs    int64
	AssignKnown bool
	// At is when the coordinator stored the generation (ms), 0 when not known.
	At int64
}

// Leader gives the leader of a classic group from the stream of __consumer_offsets. When it cannot, the reason says why
// (the Leader* constants): the leader is never guessed.
func (c *Cluster) Leader(name string) (LeaderInfo, string) {
	return c.LeaderReader()(name)
}

// LeaderReader is Leader for many groups of one reading: the state of the stream is asked once, not at each group.
func (c *Cluster) LeaderReader() func(name string) (LeaderInfo, string) {
	s := c.OffsetStream()
	if s == nil || s.Status().State != offsetstream.Live {
		return func(string) (LeaderInfo, string) { return LeaderInfo{}, LeaderNoStream }
	}
	return func(name string) (LeaderInfo, string) { return leaderOfStream(s, name) }
}

func leaderOfStream(s OffsetStream, name string) (LeaderInfo, string) {
	gi, held := s.Group(name)
	if !held || !gi.FromStream || gi.MembersUntracked {
		return LeaderInfo{}, LeaderNotHeld
	}
	if gi.Leader == "" {
		return LeaderInfo{}, LeaderNoMember
	}
	out := LeaderInfo{Member: gi.Leader, AssignMs: gi.AssignMs, AssignKnown: gi.AssignKnown}
	for _, m := range gi.Members {
		if m.ID == gi.Leader {
			out.ClientID, out.Host = m.ClientID, m.ClientHost
		}
	}
	// the record of the generation dated the assignment; a later record of the same generation does not
	for i := len(gi.Rebalances) - 1; i >= 0; i-- {
		if r := gi.Rebalances[i]; r.Generation == gi.Generation {
			out.AssignMs, out.AssignKnown, out.At = r.AssignMs, r.AssignKnown, r.At.UnixMilli()
			break
		}
	}
	return out, ""
}

// MemberTimeouts are the delays a member declared when it joined, in milliseconds (0 when not known).
type MemberTimeouts struct {
	Session, Rebalance int32
}

// Timeouts gives, by member id, the delays that each member of a classic group declared (SessionTimeouts keeps its form
// and gives the session delay alone). Nil when the stream does not hold the membership of the group from its own records.
func (c *Cluster) Timeouts(name string) map[string]MemberTimeouts {
	s := c.OffsetStream()
	if s == nil || s.Status().State != offsetstream.Live {
		return nil
	}
	gi, held := s.Group(name)
	if !held || !gi.FromStream {
		return nil
	}
	var out map[string]MemberTimeouts
	for _, m := range gi.Members {
		if m.SessionTimeoutMs > 0 || m.RebalanceTimeoutMs > 0 {
			if out == nil {
				out = map[string]MemberTimeouts{}
			}
			out[m.ID] = MemberTimeouts{Session: m.SessionTimeoutMs, Rebalance: m.RebalanceTimeoutMs}
		}
	}
	return out
}

// CommitRates gives, by group, the commits read per second over the whole minutes of the window (a record of validation
// is one per partition validated), when the stream is live; nil otherwise. A group with no commit in the window is
// absent.
func (c *Cluster) CommitRates() map[string]float64 {
	s := c.OffsetStream()
	if s == nil {
		return nil
	}
	st := s.Status()
	if st.State != offsetstream.Live {
		return nil
	}
	out := map[string]float64{}
	now := c.clk.Now()
	for g, per := range s.PerMinuteAll() {
		if r := rateOf(per, now, st.StartedAt); r != nil && *r > 0 {
			out[g] = *r / 60
		}
	}
	return out
}
