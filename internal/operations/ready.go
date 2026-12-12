package operations

import "koncierge/internal/source"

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
	// Already are offline or under their minimum before any stop: never imputed to it.
	Already int `json:"already"`
	// OutOfISR have a replica of the scope that is not in sync; Reassigning are being reassigned onto the scope.
	OutOfISR    int `json:"out_of_isr"`
	Reassigning int `json:"reassigning"`
	// Unread are the topics whose configuration or minimum is not read.
	Unread int `json:"unread"`
	// Leaders of the scope, and those of the partitions of the coordinators of groups and of transactions: told, never blocking.
	Leaders           int `json:"leaders"`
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
// replicas out of it.
func CountReady(t *source.Topology, scope map[int32]bool) ReadyCounts {
	var c ReadyCounts
	for i := range t.Topics {
		tp := &t.Topics[i]
		min, refused, touched := int(tp.MinISR), false, false
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			if outside(p.Replicas, scope) == len(p.Replicas) {
				continue
			}
			touched = true
			c.Partitions++
			if scope[p.Leader] {
				c.Leaders++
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
