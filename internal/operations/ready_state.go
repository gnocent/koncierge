package operations

import (
	"maps"
	"slices"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// ReadyInput is what "ready to restart?" reads: the last capture, never the cluster.
type ReadyInput struct {
	Topology *source.Topology
	// Now and Rhythm (ms): a capture older than three rhythms says nothing. Rhythm 0: the age is not judged (a past date).
	Now, Rhythm int64
	// Unreachable: the cluster does not answer.
	Unreachable bool
	Scope       []int32
	// Stopped are the brokers down in other units.
	Stopped []int32
	// Kind is the unit judged (diag.Scope*), Known the brokers listed now or before: see Unplaced.
	Kind  string
	Known []int32
}

// Ready is the answer: the verdict, the reasons (codes, the screen words them) and the numbers.
type Ready struct {
	Verdict ReadyVerdict `json:"verdict"`
	Reasons []string     `json:"reasons"`
	// Quorum: "kept", "lost", "unknown" (voters of unknown place decide) or "not_applicable" (not read, ZooKeeper).
	Quorum string      `json:"quorum"`
	Counts ReadyCounts `json:"counts"`
}

// unexplained keeps the errors of the reading that a stopped broker does not explain: a broker that is down is not answering
// ("broker 2 (host:9093) is not available"), which is the stop itself, counted apart, not a reading that failed.
func unexplained(errs []string, stopped []int32) []string {
	var out []string
	for _, e := range errs {
		explained := false
		for _, b := range stopped {
			if source.IsBrokerDown(e, b) {
				explained = true
			}
		}
		if !explained {
			out = append(out, e)
		}
	}
	return out
}

// Unplaced says that a voter runs nobody knows where (a dedicated controller): a machine or a rack to stop may hold it.
func Unplaced(kind string, known []int32, voter int32) bool {
	return (kind == diag.ScopeMachine || kind == diag.ScopeRack) && !slices.Contains(known, voter)
}

// unreadBrokerConfig says whether the configuration of one of the brokers is not read, a broker that is not listed included.
func unreadBrokerConfig(t *source.Topology, ids []int32) bool {
	return slices.ContainsFunc(ids, func(id int32) bool {
		return !slices.ContainsFunc(t.Brokers, func(b source.Broker) bool { return b.ID == id && len(b.Config) > 0 })
	})
}

// Judge gives the verdict by priority: unknown, no, wait, yes but, yes.
func Judge(in ReadyInput) Ready {
	out := Ready{Reasons: []string{}, Quorum: "not_applicable"}
	t := in.Topology
	scope := map[int32]bool{}
	for _, b := range in.Scope {
		scope[b] = true
	}
	var unknown []string
	if t == nil {
		out.Verdict, out.Reasons = ReadyUnknown, []string{"no_capture"}
		return out
	}
	if in.Unreachable {
		unknown = append(unknown, "unreachable")
	}
	if in.Rhythm > 0 && in.Now-t.At > 3*in.Rhythm {
		unknown = append(unknown, "capture_old")
	}
	if len(unexplained(t.Errors, in.Stopped)) > 0 {
		unknown = append(unknown, "read_errors")
	}
	out.Counts = CountReady(t, scope, in.Stopped...)
	if out.Counts.Unread > 0 {
		unknown = append(unknown, "topic_config_unread")
	}
	if unreadBrokerConfig(t, in.Scope) {
		unknown = append(unknown, "broker_config_unread")
	}
	mercy, unreadISR := atMercy(t, scope)
	out.Counts.AtMercy = mercy
	if unreadISR > 0 {
		unknown = append(unknown, "isr_unread")
	}
	unread := diag.QuorumUnread(t)
	if unread {
		unknown = append(unknown, "quorum_unread")
	}
	if unread || diag.QuorumBlind(t, in.Kind, scope) {
		out.Quorum = "unknown"
	}
	if len(unknown) > 0 {
		out.Verdict, out.Reasons = ReadyUnknown, slices.Compact(unknown)
		return out
	}
	if q := t.Quorum; q != nil {
		out.Quorum = "kept"
		lost := maps.Clone(scope)
		for _, b := range in.Stopped {
			lost[b] = true
		}
		// The voters that are silent do not count, whether or not they were ever listed.
		hit := slices.ContainsFunc(q.Voters, func(v int32) bool { return scope[v] })
		if left := diag.QuorumAfter(t, lost); left != nil {
			blind := 0
			for _, v := range q.Voters {
				if !lost[v] && !q.Silent(v) && Unplaced(in.Kind, in.Known, v) {
					blind++
				}
			}
			switch {
			case hit && left.Kept < left.Need:
				out.Quorum = "lost"
			case left.Kept >= left.Need && left.Kept-blind < left.Need:
				out.Quorum = "unknown"
			}
		}
	}
	c := out.Counts
	other := 0
	for _, b := range in.Stopped {
		if !scope[b] {
			other++
		}
	}
	add := func(cond bool, code string, to *[]string) {
		if cond {
			*to = append(*to, code)
		}
	}
	var no, wait, but []string
	add(c.Hopeless > 0, "hopeless", &no)
	add(out.Quorum == "lost", "quorum_lost", &no)
	add(c.Offline > 0, "offline", &wait)
	add(c.UnderMin > 0, "under_min", &wait)
	add(c.OutOfISR > 0, "out_of_isr", &wait)
	add(other > 0, "other_unit_stopped", &wait)
	add(c.Reassigning > 0, "reassigning", &wait)
	add(c.Already > 0, "already", &wait)
	add(c.AcksAllRefused > 0, "acks_all_refused", &but)
	add(c.AtMercy > 0, "at_mercy", &but)
	// The partitions hold; dedicated controllers that run nobody knows where, or that a quorum not read may hide, are for the person to check. An answer "unknown" would be
	// the one of every machine of such a cluster.
	add(out.Quorum == "unknown", "quorum_unplaced", &but)
	switch {
	case len(no) > 0:
		out.Verdict, out.Reasons = ReadyNo, no
	case len(wait) > 0:
		out.Verdict, out.Reasons = ReadyWait, wait
	case len(but) > 0:
		out.Verdict, out.Reasons = ReadyYesBut, but
	default:
		out.Verdict = ReadyYes
	}
	return out
}
