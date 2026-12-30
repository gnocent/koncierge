package operations

import (
	"maps"
	"slices"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// ReadyVerdict answers "can I restart this?": yes, yes but, wait, no, unknown (ready_state.go gives the verdict).
type ReadyVerdict string

const (
	ReadyYes     ReadyVerdict = "yes"
	ReadyYesBut  ReadyVerdict = "yes_but"
	ReadyWait    ReadyVerdict = "wait"
	ReadyNo      ReadyVerdict = "no"
	ReadyUnknown ReadyVerdict = "unknown"
)

// ReadyCounts is what the stop of a scope (brokers) does to the partitions that have a replica in it, partition by partition, with
// no ceiling on the topics: a partition of a topic that comes late in the list counts as the first does.
type ReadyCounts struct {
	// Partitions have a replica in the scope. Only they are judged.
	Partitions int `json:"partitions"`
	// Hopeless would have no replica left, or fewer than their minimum even with every replica back (the minimum being under the
	// factor): waiting does not help.
	Hopeless int `json:"hopeless"`
	// Offline would have no replica in sync left (back to work when a replica of the scope returns).
	Offline int `json:"offline"`
	// UnderMin would go under their minimum with a replica to come back, the minimum being under the factor.
	UnderMin int `json:"under_min"`
	// AcksAllRefused would refuse the writes acks=all: their minimum equals their factor; AcksAllTopics are their topics.
	AcksAllRefused int `json:"acks_all_refused"`
	AcksAllTopics  int `json:"acks_all_topics"`
	// AtMercy have, or would be left with, a single replica in sync, their factor being above one.
	AtMercy int `json:"at_mercy"`
	// Already are offline or under their minimum before any stop: never imputed to it.
	Already int `json:"already"`
	// OutOfISR have a replica of the scope that is not in sync; Reassigning are being reassigned onto the scope.
	OutOfISR    int `json:"out_of_isr"`
	Reassigning int `json:"reassigning"`
	// Unread are the topics whose configuration or minimum is not read.
	Unread int `json:"unread"`
	// Leaders of the scope, and those of the partitions of the coordinators of groups and of transactions: told, never blocking.
	Leaders int `json:"leaders"`
	// LeadersStuck are those of Leaders that nobody can take over once the scope is stopped.
	LeadersStuck      int `json:"leaders_stuck"`
	GroupCoordinators int `json:"group_coordinators"`
	TxnCoordinators   int `json:"txn_coordinators"`
}

func has(l []int32, id int32) bool {
	for _, x := range l {
		if x == id {
			return true
		}
	}
	return false
}

func outside(l []int32, scope map[int32]bool) (n int) {
	for _, x := range l {
		if !scope[x] {
			n++
		}
	}
	return n
}

// CountReady judges every partition that has a replica in the scope; reste is its replicas in sync out of the scope, possible all its
// replicas out of it. stopped are the brokers already down, which take no leadership over: LeadersStuck leaves them out as the
// table of the topics does, the other counts do not change.
func CountReady(t *source.Topology, scope map[int32]bool, stopped ...int32) ReadyCounts {
	var c ReadyCounts
	lost := maps.Clone(scope)
	if lost == nil {
		lost = map[int32]bool{}
	}
	for _, b := range stopped {
		lost[b] = true
	}
	bounded := t.MinBounded()
	for i := range t.Topics {
		tp := &t.Topics[i]
		refused, touched := false, false
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			if outside(p.Replicas, scope) == len(p.Replicas) {
				continue
			}
			touched = true
			c.Partitions++
			if scope[p.Leader] {
				c.Leaders++
				if _, ok := diag.NextLeader(p, lost); !ok {
					c.LeadersStuck++
				}
				switch tp.Name {
				case "__consumer_offsets":
					c.GroupCoordinators++
				case "__transaction_state":
					c.TxnCoordinators++
				}
			}
			for _, r := range p.Replicas {
				if scope[r] && !has(p.ISR, r) {
					c.OutOfISR++
					break
				}
			}
			for _, r := range append(append([]int32{}, p.Adding...), p.Removing...) {
				if scope[r] {
					c.Reassigning++
					break
				}
			}
			min := 0 // a minimum not read is not judged
			if tp.MinISR > 0 {
				min = int(p.Need(tp.MinISR, bounded))
			}
			factor, reste, possible := len(p.Replicas), outside(p.ISR, scope), outside(p.Replicas, scope)
			switch {
			case len(p.ISR) == 0 || p.Leader < 0 || (min > 0 && len(p.ISR) < min):
				c.Already++
			case possible == 0 || (min > 0 && possible < min && min < factor):
				c.Hopeless++
			case reste == 0:
				c.Offline++
			case min > 0 && reste < min && min < factor:
				c.UnderMin++
			case min > 0 && reste < min:
				c.AcksAllRefused++
				refused = true
			}
		}
		if touched && (tp.ConfigUnread || tp.MinISR <= 0) {
			c.Unread++
		}
		if refused {
			c.AcksAllTopics++
		}
	}
	return c
}

// atMercy counts, of the partitions with a replica in the scope and a factor above one, those that have, or would be left
// with, a single replica in sync; unread are those with a leader and no ISR told. Judge and candidate both read it.
func atMercy(t *source.Topology, scope map[int32]bool) (mercy, unread int) {
	for i := range t.Topics {
		for _, p := range t.Topics[i].Partitions {
			if outside(p.Replicas, scope) == len(p.Replicas) {
				continue
			}
			if p.Leader >= 0 && len(p.ISR) == 0 {
				unread++
			}
			if len(p.Replicas) > 1 && (len(p.ISR) == 1 || outside(p.ISR, scope) == 1) {
				mercy++
			}
		}
	}
	return mercy, unread
}

// ReadyOther is a broker outside the unit that holds copies of partitions the unit holds too.
type ReadyOther struct {
	Broker int32 `json:"broker"`
	Copies int   `json:"copies"`
	// Late are the copies, of those, that are not in the ISR.
	Late int `json:"late"`
	// Takes are the leaderships of the unit this broker takes over once the unit is stopped.
	Takes int `json:"takes"`
}

// Others are the brokers that share partitions with the unit, by id. stopped are the brokers already down outside the unit:
// they take nothing over.
func Others(t *source.Topology, unit, stopped []int32) []ReadyOther {
	lost := map[int32]bool{}
	for _, b := range slices.Concat(unit, stopped) {
		lost[b] = true
	}
	by := map[int32]*ReadyOther{}
	for i := range t.Topics {
		for _, p := range t.Topics[i].Partitions {
			if !slices.ContainsFunc(p.Replicas, func(b int32) bool { return slices.Contains(unit, b) }) {
				continue
			}
			for _, b := range p.Replicas {
				if slices.Contains(unit, b) {
					continue
				}
				o := by[b]
				if o == nil {
					o = &ReadyOther{Broker: b}
					by[b] = o
				}
				o.Copies++
				// a copy that a reassignment brings is not late
				if !slices.Contains(p.ISR, b) && !slices.Contains(p.Adding, b) {
					o.Late++
				}
			}
			// only a leader that the stop removes is taken over
			if slices.Contains(unit, p.Leader) {
				if next, ok := diag.NextLeader(&p, lost); ok && by[next] != nil {
					by[next].Takes++
				}
			}
		}
	}
	out := []ReadyOther{}
	for _, b := range slices.Sorted(maps.Keys(by)) {
		out = append(out, *by[b])
	}
	return out
}
