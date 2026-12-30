package diag

import "slices"

// The reasons that a group has no time left to give.
const (
	RetentionCompacted   = "compacted"    // the topic is cleaned by compaction: nothing is deleted by age
	RetentionAgeUnknown  = "age_unknown"  // the age of the oldest message not read is not known yet
	RetentionNoRetention = "no_retention" // the topic keeps its messages for ever
)

// What decides the time left (RetentionLeftOut.Basis).
const (
	BasisTime = "time"
	BasisSize = "size"
)

// RetentionLeftOut is the time that the retention leaves a group before it deletes messages it has not read: the
// shortest over all the topics of the group, on their worst partition (retention less the age of the oldest message
// not read). It is a lower bound ("at the earliest in 3 h 40"): a group that reads grows older less fast than the
// clock. Ms is the time, Topic the topic it is of. Open says that the age is itself a lower bound (a partition whose
// delay has no known end), so that Ms is a most, not a least. Lost says that messages were already deleted, on Topic.
// Without a figure, Reason says why; a position whose age is not known yet gives no bound at all (age_unknown, Topic is its
// topic), however near the others are. BytesToo says that the topic also keeps a retention in bytes, which can delete
// before this one: the figure is by time alone (the effective retention is the lot C2's).
type RetentionLeftOut struct {
	Ms *int64 `json:"ms,omitempty"`
	// RetentionMs is the retention of Topic, to say beside the time left.
	RetentionMs int64  `json:"retention_ms,omitempty"`
	Topic       string `json:"topic,omitempty"`
	Open        bool   `json:"open,omitempty"`
	Lost        bool   `json:"lost,omitempty"`
	Reason      string `json:"reason,omitempty"`
	BytesToo    bool   `json:"bytes_too,omitempty"`
	// Basis says what decides Ms: time (the retention by time less the age, a lower bound) or size (the purge by
	// retention.bytes, projected from the last 24 h, nearer than the one by time). Absent without Ms.
	Basis string `json:"basis,omitempty"`
	// LostFrom is when the first message was deleted unread, Unix ms, at the earliest: reckoned from an age, not observed.
	// Only the screen of the readers of a topic fills it.
	LostFrom *int64 `json:"lost_from,omitempty"`
}

// nearestRetention is the position that has the least time left (retention less age) among those that have both a
// retention and an age, with its age; nil when none has. A tie goes to the topic first by name.
func nearestRetention(rows []GroupLag) (*GroupLag, int64) {
	var nearest *GroupLag
	var nearestAge int64
	for i := range rows {
		r := &rows[i]
		if r.Retention <= 0 || r.Behind == nil {
			continue
		}
		age := r.Behind.Age()
		if left := r.Retention - age; nearest == nil || left < nearest.Retention-nearestAge || (left == nearest.Retention-nearestAge && r.Topic < nearest.Topic) {
			nearest, nearestAge = r, age
		}
	}
	return nearest, nearestAge
}

// withDeadline is the one deadline of loss for a topic that also has a retention in bytes: the nearer of the time left by
// time and the projected purge by size (next, Unix ms, the nearest of the group), which then decides (Basis size). A
// topic that keeps its messages for ever (no_retention) is decided by the projection alone. now is the date of the reading.
func (o *RetentionLeftOut) withDeadline(next *Deadline, now int64) {
	if o == nil || next == nil || (o.Ms == nil && o.Reason != RetentionNoRetention) {
		return
	}
	left := max(next.At-now, 0)
	if o.Ms == nil || left < *o.Ms {
		*o = RetentionLeftOut{Ms: &left, Topic: next.Topic, BytesToo: true, Basis: BasisSize, LostFrom: o.LostFrom}
	}
}

// RetentionLeft is the time left before the retention reaches what a group has not read, over all its positions
// (see RetentionLeftOut); nil for a group with nothing waiting. The proof retention_close of its verdict is the
// same calculation restricted to the positions at risk (retentionProofs): they do not contradict, but the figure here
// can name a topic that the proof does not.
func RetentionLeft(rows []GroupLag) *RetentionLeftOut {
	out := retentionByTime(rows)
	if out == nil || out.Lost || out.Reason == RetentionAgeUnknown {
		return out
	}
	// A purge by size can come before the one by age: the nearest projected deadline by size of the positions that keep a
	// limit in bytes decides when it is nearer, or alone when the topic keeps its messages for ever by time.
	var next *Deadline
	var from, best int64
	for _, r := range rows {
		if r.Lag == 0 || r.Unreadable != "" || r.Abandoned || !r.BytesToo || r.Compacted || r.Next == nil || !r.Next.BySize {
			continue
		}
		if d := max(r.Next.At-r.NextFrom, 0); next == nil || d < best {
			next, from, best = r.Next, r.NextFrom, d
		}
	}
	out.withDeadline(next, from)
	return out
}

// retentionByTime is RetentionLeft by the age alone.
func retentionByTime(rows []GroupLag) *RetentionLeftOut {
	var live []GroupLag
	var lost []string
	for _, r := range rows {
		if r.Lag == 0 || r.Unreadable != "" || r.Abandoned {
			continue
		}
		live = append(live, r)
		if r.Lost {
			lost = append(lost, r.Topic)
		}
	}
	if len(live) == 0 {
		return nil
	}
	if len(lost) > 0 {
		return &RetentionLeftOut{Lost: true, Topic: slices.Min(lost)}
	}
	// A position with a retention whose age is not known yet is never left out: the shortest time left may be its own, so no
	// bound is given, and Topic names it (the first by name).
	var unknown []string
	for _, r := range live {
		if r.Retention > 0 && r.Behind == nil {
			unknown = append(unknown, r.Topic)
		}
	}
	if len(unknown) > 0 {
		return &RetentionLeftOut{Reason: RetentionAgeUnknown, Topic: slices.Min(unknown)}
	}
	if r, age := nearestRetention(live); r != nil {
		left := max(r.Retention-age, 0)
		return &RetentionLeftOut{Ms: &left, RetentionMs: r.Retention, Topic: r.Topic, Open: r.Behind.Open, BytesToo: r.BytesToo, Basis: BasisTime}
	}
	out := &RetentionLeftOut{Reason: RetentionNoRetention}
	compacted := true
	for _, r := range live {
		switch {
		case r.Retention > 0:
			out.Reason, compacted = RetentionAgeUnknown, false
		case !r.Compacted:
			compacted = false
		}
	}
	if compacted {
		out.Reason = RetentionCompacted
	}
	return out
}
