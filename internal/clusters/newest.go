package clusters

import (
	"time"

	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// partNewest is the largest timestamp of a partition as the collector last read it (ms; Offset is the position of that
// message). Future says it is dated beyond the threshold from the reading. A partition with no message, or not read, has none.
type partNewest struct {
	At     int64 `json:"at"`
	Offset int64 `json:"offset"`
	ReadAt int64 `json:"read_at"`
	Future bool  `json:"future,omitempty"`
	// Denied says the broker refused the reading (TOPIC_AUTHORIZATION_FAILED); At and Offset are then -1.
	Denied bool `json:"denied,omitempty"`
}

// topicNewest is the latest date of the messages of a topic, past ones only: At is absent when none is known (Pending says
// that partitions were not read yet). Clock is message.timestamp.type, the clock the date comes from, absent when not read.
// It is a date of messages, never a write date: it shows only where the last write is open or unknown.
type topicNewest struct {
	At      *int64 `json:"at,omitempty"`
	Clock   string `json:"clock,omitempty"`
	ReadAt  int64  `json:"read_at,omitempty"`
	Pending bool   `json:"pending,omitempty"`
}

// topicFuture names the partitions that hold a message dated in the future. Until is when the oldest of them stops holding
// back the purge of its segment and the next ones (the latest date plus retention.ms), only when the topic deletes by age,
// has a limit that was read and keeps its data in the brokers' logs.
type topicFuture struct {
	Partitions []int32 `json:"partitions"`
	Until      *int64  `json:"until,omitempty"`
	// The limits in force (the broker's included), absent when not read: the advance admitted (math.MaxInt64: none), retention.ms and
	// retention.bytes (-1: none).
	LimitMs        *int64 `json:"limit_ms,omitempty"`
	RetentionMs    *int64 `json:"retention_ms,omitempty"`
	RetentionBytes *int64 `json:"retention_bytes,omitempty"`
	// Clock is message.timestamp.type in force (CreateTime or LogAppendTime), empty when not read.
	Clock string `json:"clock,omitempty"`
}

// tourOut says how far the first reading of the largest timestamps goes.
type tourOut struct {
	Read  int   `json:"read"`
	Total int   `json:"total"`
	ETA   int64 `json:"eta"`
}

// futureAhead is the threshold of a message in the future: alerts.future_timestamp.ahead.
// Without a setting posed (SetFutureAhead), the default holds.
func (c *Cluster) futureAhead() time.Duration {
	if a := c.futureCfg.Load(); a != nil {
		return time.Duration(*a)
	}
	return config.DefaultFutureAhead
}

// SetFutureAhead gives every cluster alerts.future_timestamp.ahead, posed at the start and at each change of the settings.
func (r *Registry) SetFutureAhead(a time.Duration) {
	for _, c := range r.list {
		c.futureCfg.Store(&a)
		c.coll.SetFutureAhead(a)
	}
}

func (c *Cluster) tourOut() *tourOut {
	if !c.coll.NewestReadable() {
		return nil
	}
	read, total, eta := c.coll.NewestTour()
	if total == 0 || read == total {
		return nil
	}
	return &tourOut{Read: read, Total: total, ETA: eta}
}

// partNewestOf gives the stamp of a partition, nil when none was read or the partition has no message.
func (c *Cluster) partNewestOf(topic string, p int32, ahead time.Duration) *partNewest {
	if c.coll.NewestDenied(topic, p) {
		return &partNewest{At: -1, Offset: -1, Denied: true}
	}
	s, ok := c.coll.NewestStamp(topic, p)
	if !ok || s.At < 0 {
		return nil
	}
	return &partNewest{At: s.At, Offset: s.Offset, ReadAt: s.ReadAt, Future: s.At > s.ReadAt+ahead.Milliseconds()}
}

// newestOf sums up the stamps of a topic: its latest past date, the partitions dated in the future, and how many were not read.
// The partitions given are those of the topic.
func (c *Cluster) newestOf(tp *source.Topic) (*topicNewest, *topicFuture) {
	ahead := c.futureAhead()
	n := &topicNewest{Clock: tp.TimestampType}
	var fut *topicFuture
	var latestFuture int64
	readable := c.coll.NewestReadable()
	for _, p := range tp.Partitions {
		s, ok := c.coll.NewestStamp(tp.Name, p.ID)
		if !ok {
			// Not waited for when nothing will read it: a cluster that cannot, a partition the broker refuses.
			n.Pending = n.Pending || (readable && !c.coll.NewestDenied(tp.Name, p.ID))
			continue
		}
		if s.At < 0 {
			continue
		}
		if s.At > s.ReadAt+ahead.Milliseconds() {
			if fut == nil {
				fut = &topicFuture{}
			}
			fut.Partitions = append(fut.Partitions, p.ID)
			latestFuture = max(latestFuture, s.At)
			continue
		}
		if n.At == nil || s.At > *n.At {
			at := s.At
			n.At = &at
		}
		n.ReadAt = max(n.ReadAt, s.ReadAt)
	}
	if fut != nil {
		fut.LimitMs, fut.Clock = tp.TimestampAfterMaxMs, tp.TimestampType
		if tp.RetentionRead {
			fut.RetentionMs = &tp.RetentionMs
		}
		if tp.RetentionBytes != 0 {
			fut.RetentionBytes = &tp.RetentionBytes
		}
		if keeps, limit := retainsByAge(tp); keeps {
			until := latestFuture + limit
			fut.Until = &until
		}
	}
	if n.At == nil && !n.Pending {
		n = nil
	}
	return n, fut
}

// retainsByAge: see diag.RetainsByAge.
func retainsByAge(tp *source.Topic) (bool, int64) { return diag.RetainsByAge(tp) }

// newestSortKey is the date a list sorts on in last_write: the last write, and where it is open the older of it and the latest
// date of the messages; when there is no last write, that date.
func newestSortKey(o *topicOut) int64 {
	switch {
	case o.LastWrite == nil && o.Newest != nil && o.Newest.At != nil:
		return *o.Newest.At
	case o.LastWrite == nil:
		return 0
	case o.LastWriteOpen && o.Newest != nil && o.Newest.At != nil:
		return min(*o.LastWrite, *o.Newest.At)
	}
	return *o.LastWrite
}

// setNewest gives the topic what the largest timestamps say: Future whenever a partition holds a message in the future, Newest
// only where the last write is open or unknown and the topic was written at all.
func (o *topicOut) setNewest(c *Cluster, tp *source.Topic) {
	n, fut := c.newestOf(tp)
	o.Future = fut
	if !o.NeverWritten && (o.LastWrite == nil || o.LastWriteOpen) {
		o.Newest = n
	}
}

// futureStamps gives the largest timestamps read that may be in the future, for the diagnosis (K-2). Nothing without a collector.
func (c *Cluster) futureStamps(t *source.Topology) []diag.FutureStamp {
	if c.coll == nil || t == nil {
		return nil
	}
	// Only the stamps dated after their reading can be in the future: the collector keeps them apart, the diagnosis does the rest.
	ahead := c.coll.NewestAhead()
	out := make([]diag.FutureStamp, 0, len(ahead))
	for _, s := range ahead {
		out = append(out, diag.FutureStamp{Topic: s.Topic, Partition: s.Partition, At: s.At, ReadAt: s.ReadAt})
	}
	return out
}
