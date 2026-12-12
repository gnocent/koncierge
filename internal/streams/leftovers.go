package streams

import "sort"

const (
	minuteMs = int64(60_000)
	// AbandonAfterMs: a changelog with nothing written for this long, whose last write was at a change of topology, is abandoned.
	AbandonAfterMs = 7 * 24 * hourMs
	// ChangeNearMs: how near to a change the last write of an abandoned changelog is.
	ChangeNearMs = 30 * minuteMs
	// SilentAfterMs: a topic without write for this long, that no change left, is said "sans écriture", counted.
	SilentAfterMs = 24 * hourMs
)

// Status says how alive an internal topic is.
type Status string

const (
	StatusLive      Status = "live"
	StatusUnknown   Status = "unknown"   // nothing known of the last write: never judged
	StatusSilent    Status = "silent"    // no write for a day or more, and no change of topology near its last write: counted, never said abandoned
	StatusIdle      Status = "idle"      // a change was seen after it appeared and it is quiet, not yet for 7 days: counted
	StatusAbandoned Status = "abandoned" // out of the state, the drawing, the checks and the lag
)

// Life is what is known of one internal topic of an application.
type Life struct {
	Topic       string
	Repartition bool
	// Appeared is when the topic was first seen (ms), 0 when unknown.
	Appeared int64
	// BeforeHistory: it was there at the first capture, so before any change seen later; its date is unknown (Appeared 0)
	// and it dates no change. Only the judgement of a leftover uses it.
	BeforeHistory bool
	// LastWrite is when its end last moved (ms), 0 when not known.
	LastWrite int64
	// Assigned is the number of its partitions assigned to a member of the group now; Frozen says that the position
	// of the group on it does not move; Stable says the group is Stable and all its members were read.
	Assigned      int
	Frozen        bool
	GroupJudgable bool
}

// StatusOf judges a topic at now, given the dates of the changes of topology of its application (ms, any order).
// Abandoned needs a change seen after the topic appeared and near its last write; without one nothing is ever said abandoned.
func StatusOf(l Life, changes []int64, now int64) Status {
	// the changes seen after the topic appeared: each may be the one that left it
	var after []int64
	for _, c := range changes {
		if c > 0 && (l.BeforeHistory || (l.Appeared > 0 && c > l.Appeared)) {
			after = append(after, c)
		}
	}
	if l.Repartition {
		if len(after) > 0 && l.GroupJudgable && l.Assigned == 0 && l.Frozen {
			return StatusAbandoned
		}
		if l.LastWrite > 0 && now-l.LastWrite >= SilentAfterMs {
			return StatusSilent
		}
		return StatusLive
	}
	if l.LastWrite == 0 {
		return StatusUnknown
	}
	quiet := now - l.LastWrite
	for _, c := range after {
		if d := l.LastWrite - c; d <= ChangeNearMs && d >= -ChangeNearMs {
			if quiet >= AbandonAfterMs {
				return StatusAbandoned
			}
			if quiet >= SilentAfterMs {
				return StatusIdle
			}
			return StatusLive
		}
	}
	if quiet >= SilentAfterMs {
		return StatusSilent
	}
	return StatusLive
}

// Orphan is what an application that is gone, or a topology that is gone, left behind.
type Orphan struct {
	Topic       string
	App         string
	Repartition bool
	LastWrite   int64
	// Abandoned: left by an old topology (else: a generated name whose application has no group for 7 days).
	Abandoned bool
}

// LooseLife is a Loose topic and what is known of it.
type LooseLife struct {
	Loose
	LastWrite int64
	// Abandoned: StatusOf said it.
	Abandoned bool
	// GroupIntervals7d counts the intervals of the group of its application in the last 7 full days of history.
	GroupIntervals7d int
}

// Judge is what makes a verdict possible. Nothing is judged when the reading of the groups may have holes.
type Judge struct {
	Now int64
	// HistoryMs is how far the history goes back: under 7 days there is no verdict.
	HistoryMs int64
	// Unread: the coordinator did not answer. Incomplete: a reading of the period is incomplete or refused.
	// NoDescribe: the account may not describe groups on the cluster, so groups can be hidden from it.
	Unread, Incomplete, NoDescribe bool
}

// Judged says whether orphans can be told at all.
func (j Judge) Judged() bool {
	return !j.Unread && !j.Incomplete && !j.NoDescribe && j.HistoryMs >= AbandonAfterMs
}

// Orphans lists the orphans, sorted by topic; judged is false (and the list empty) when the reading does not allow
// to say. A topic with a name that tells nothing never gets here (Unattached drops it). A topic whose last write is
// unknown is no orphan unless it is abandoned.
func Orphans(items []LooseLife, j Judge) (out []Orphan, judged bool) {
	if !j.Judged() {
		return nil, false
	}
	for _, it := range items {
		generated := it.Generated && it.GroupIntervals7d == 0 && it.LastWrite > 0 && j.Now-it.LastWrite >= AbandonAfterMs
		if !it.Abandoned && !generated {
			continue
		}
		out = append(out, Orphan{Topic: it.Topic, App: it.App, Repartition: it.Repartition, LastWrite: it.LastWrite, Abandoned: it.Abandoned})
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Topic < out[b].Topic })
	return out, true
}
