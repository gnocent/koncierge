package diag

import "sort"

// The reasons a member with a static instance is not judged (StaticGoneReason).
const StaticSessionUnknown = "session_unknown"

// staticMinSession is the shortest session delay for which a static member that went is worth a sentence: with a shorter
// one the group recovers before anyone reads it.
const staticMinSession = 60_000

// StaticMember is a member with a static instance (KIP-345) of a classic group in the Stable state.
type StaticMember struct {
	ID, Instance string
	// SessionMs is the session delay it declared, 0 when the stream did not tell it.
	SessionMs int64
	// Partitions are those assigned to it, as "topic/partition"; Lagging says which of them have a lag.
	Partitions []string
	Lagging    int
	// LastCommit is, by partition, the time of its last validation (ms); a partition absent has none read.
	LastCommit map[string]int64
}

// StaticGone is a static member that is probably gone: its partitions wait for the delay of its session before the group
// gives them to another. NotBefore is the earliest the coordinator can expire it (last validation + session), NotAfter the
// latest it can be (the validation that did not come + the session): past it the member is still beating, so it is there.
type StaticGone struct {
	Member     string   `json:"member"`
	Instance   string   `json:"instance"`
	Partitions []string `json:"partitions"`
	LastCommit int64    `json:"last_commit"`
	SessionMs  int64    `json:"session_ms"`
	NotBefore  int64    `json:"not_before"`
	NotAfter   int64    `json:"not_after"`
}

// StaticGoneOf finds the static members that are probably gone from a group of the classic protocol in the Stable state: a
// session of 60 seconds or more, a partition in lag, no validation on any of its partitions for longer than the greater of
// 60 seconds and three times the cadence of the group, and another member that validated since (else the whole group has
// stopped). everyMs is the mean time between two validations of a partition, 0 when it is not known: nothing is said then.
// The reason is not empty when a member would have been judged but for a session delay that is not known (the stream did
// not see the group join since Koncierge started).
func StaticGoneOf(members []StaticMember, everyMs, now int64) (out []StaticGone, reason string) {
	if everyMs <= 0 {
		return nil, ""
	}
	quiet := max(60_000, 3*everyMs)
	last := func(m StaticMember) (int64, bool) {
		var at int64
		for _, p := range m.Partitions {
			t, ok := m.LastCommit[p]
			if !ok {
				return 0, false
			}
			at = max(at, t)
		}
		return at, len(m.Partitions) > 0
	}
	for _, m := range members {
		at, ok := last(m)
		if m.Instance == "" || m.Lagging == 0 || !ok || now-at <= quiet {
			continue
		}
		if m.SessionMs <= 0 {
			reason = StaticSessionUnknown
			continue
		}
		if m.SessionMs < staticMinSession {
			continue
		}
		other := false
		for _, o := range members {
			if o.ID == m.ID {
				continue
			}
			for _, t := range o.LastCommit {
				other = other || t > at
			}
		}
		g := StaticGone{Member: m.ID, Instance: m.Instance, Partitions: m.Partitions, LastCommit: at, SessionMs: m.SessionMs,
			NotBefore: at + m.SessionMs, NotAfter: at + everyMs + m.SessionMs}
		if other && now <= g.NotAfter {
			out = append(out, g)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Member < out[j].Member })
	if len(out) > 0 {
		reason = ""
	}
	return out, reason
}
