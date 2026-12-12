package clusters

import "koncierge/internal/collector"

// GroupActivity is what a group has been seen to do since Koncierge watched the cluster, kept without a limit
// (collector.LastActivity): the dates are those it observed, never deduced from before.
type GroupActivity struct {
	// LastCommit is the last commit seen (ms): from the stream of __consumer_offsets when it is read, else the last
	// reading in which a position of the group changed. Absent when none was seen since ObservedSince.
	LastCommit *int64 `json:"last_commit,omitempty"`
	// LastMember is the last reading of the topology in which the group had a member (ms); absent when it had none
	// since ObservedSince.
	LastMember *int64 `json:"last_member,omitempty"`
	// ObservedSince is when Koncierge began to watch the cluster (ms): a group with no date for a signal has none
	// since then, not necessarily never.
	ObservedSince int64 `json:"observed_since,omitempty"`
}

// groupActivity is the object of a group.
func (c *Cluster) groupActivity(name string) *GroupActivity {
	out := &GroupActivity{ObservedSince: c.coll.ObservedSince()}
	if at, ok := c.coll.LastActivity(collector.ActivityGroup, name, collector.ActivityCommit); ok {
		out.LastCommit = &at
	}
	if at, ok := c.coll.LastActivity(collector.ActivityGroup, name, collector.ActivityMember); ok {
		out.LastMember = &at
	}
	return out
}
