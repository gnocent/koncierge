package clusters

import "koncierge/internal/collector"

// TopicActivity is what the topic has been seen to do since Koncierge watched it, kept without a limit
// (collector.LastActivity), past what the series hold: the date of the last write beyond the 15 days of the data, or
// the date from which none was seen.
type TopicActivity struct {
	// LastWrite is when an end offset of the topic was last seen rising (ms); absent when none was seen since
	// ObservedSince, or when the last reading does not say.
	LastWrite *int64 `json:"last_write,omitempty"`
	// ObservedSince is when Koncierge began to watch the cluster (ms): the dates of the other signals are those it
	// observed, and a topic with no last write has none since then.
	ObservedSince int64 `json:"observed_since,omitempty"`
}

// keptWrite gives the write that the series date as open (older than their data) the date that was kept for it, when
// there is one: it is then exact, and no longer "at least that old".
func (c *Cluster) keptWrite(topic string, w lastWrite) lastWrite {
	if !w.Open {
		return w
	}
	if at, ok := c.coll.LastActivity(collector.ActivityTopic, topic, collector.ActivityWrite); ok {
		return lastWrite{At: at}
	}
	return w
}

// topicActivity is the object of a topic given its last write (as keptWrite resolved it).
func (c *Cluster) topicActivity(w lastWrite) *TopicActivity {
	out := &TopicActivity{ObservedSince: c.coll.ObservedSince()}
	if w.At != 0 && !w.Open {
		out.LastWrite = &w.At
	}
	return out
}
