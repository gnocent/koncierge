package operations

import (
	"slices"
	"strings"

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
}

// Ready is the answer: the verdict, the reasons (codes, the screen words them) and the numbers.
type Ready struct {
	Verdict ReadyVerdict `json:"verdict"`
	Reasons []string     `json:"reasons"`
	// Quorum: "kept", "lost", or "not_applicable" (dedicated controllers, ZooKeeper: not the subject).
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

func rolesOf(b source.Broker) string { return b.Config["process.roles"] }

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
	out.Counts = CountReady(t, scope)
	if out.Counts.Unread > 0 {
		unknown = append(unknown, "topic_config_unread")
	}
	seen, controller := map[int32]bool{}, false
	for _, b := range t.Brokers {
		seen[b.ID] = true
		if strings.Contains(rolesOf(b), "controller") {
			controller = true
		}
		if scope[b.ID] && len(b.Config) == 0 {
			unknown = append(unknown, "broker_config_unread")
		}
	}
	for _, b := range in.Scope {
		if !seen[b] {
			unknown = append(unknown, "broker_config_unread")
		}
	}
	if t.Quorum == nil && controller {
		unknown = append(unknown, "quorum_unread")
	}
	if len(unknown) > 0 {
		out.Verdict, out.Reasons = ReadyUnknown, slices.Compact(unknown)
		return out
	}
	if q := t.Quorum; q != nil {
		out.Quorum = "kept"
		hit, alive := false, 0
		for _, v := range q.Voters {
			if scope[v] {
				hit = true
			} else if !slices.Contains(in.Stopped, v) {
				alive++
			}
		}
		if hit && alive < len(q.Voters)/2+1 {
			out.Quorum = "lost"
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
