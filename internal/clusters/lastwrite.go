package clusters

import (
	"context"
	"sync"

	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/source"
)

// The last write into a topic or a partition: the last instant its end offset
// rose, no clock of a producer being held anywhere (essay E5). It is read in the
// series of the ends, at the date of the first point that shows the rise:
//
//   - the series at 15 s of the partitions, over 3 hours: to the quarter of a minute;
//   - the totals of the topics, one point in five minutes over 15 days: to five
//     minutes, for a topic that wrote nothing for more than the fine series keep;
//   - when neither shows a rise, the write is older than the data: the date given is
//     the start of the data, and it is said open (at least that old).
//
// Unknown when an end is missing from the last reading, or the data hold less than
// one reading (a single point shows no rise). Never, when every end is 0. A fall
// (a log that started over) is not a write; a topic deleted and created again keeps
// the date of the old one until it is written to, a limit said in the notes.
//
// A write older than the data of the topics is dated, for a topic whose writes Koncierge has seen, from what the
// collector kept (lastwrite_kept.go): exact and no longer open.

// writeMark follows the series of one key: its first and last point, how many it
// had, and the last rise.
type writeMark struct {
	first, last, prev, change int64
	n                         int
}

// add takes the next point; one no later than the last is one seen already (a
// block in memory repeating what a flush stored).
func (m *writeMark) add(t, v int64) {
	if m.n > 0 && t <= m.last {
		return
	}
	if m.n == 0 {
		m.first = t
	} else if v > m.prev {
		m.change = t
	}
	m.last, m.prev = t, v
	m.n++
}

// covered is whether the data show a rise, if there was one: two points at least.
func (m *writeMark) covered() bool { return m != nil && m.n >= 2 }

// lastWrite is the answer for one topic or partition, At in ms. The zero value
// is unknown.
type lastWrite struct {
	At    int64
	Open  bool
	Never bool
}

// partWrite is what is known of one partition: its end in the last reading and
// its series.
type partWrite struct {
	end   int64
	known bool
	mark  *writeMark
}

// resolveWrite dates the last write of the partitions given, from their marks and
// the one of the total of their topic (nil for a single partition).
func resolveWrite(parts []partWrite, topic *writeMark) lastWrite {
	if len(parts) == 0 {
		return lastWrite{}
	}
	never, covered := true, true
	var change, start int64
	for _, p := range parts {
		if !p.known {
			return lastWrite{}
		}
		never = never && p.end == 0
		covered = covered && p.mark.covered()
		if p.mark != nil {
			change = max(change, p.mark.change)
			start = max(start, p.mark.first)
		}
	}
	switch {
	case never:
		return lastWrite{Never: true}
	case change > 0:
		return lastWrite{At: change * 1000}
	case topic != nil && topic.change > 0:
		return lastWrite{At: topic.change * 1000}
	}
	// No write in the data: older than the longest series that covers all.
	open, ok := start, covered
	if topic.covered() && (!ok || topic.first < open) {
		open, ok = topic.first, true
	}
	if !ok {
		return lastWrite{}
	}
	return lastWrite{At: open * 1000, Open: true}
}

// writeKept is how long the marks may go without reading: past it, a gap of the
// collection, they are read again from the start of the window.
const writeKept = 3600 // seconds

// writeMemo holds the marks of the partitions, and of the totals of the topics,
// read up to at. They are extended from what the readings added since, not read
// again: the fine series of 100,000 partitions are 72 million points.
type writeMemo struct {
	mu     sync.Mutex
	at     int64
	parts  map[string]*writeMark
	topics map[string]*writeMark
}

// withMarks brings the marks up to to (seconds, the last reading of the offsets)
// and calls f with them, under the lock: they are not to be kept.
func (c *Cluster) withMarks(ctx context.Context, to int64, f func(parts, topics map[string]*writeMark)) error {
	m := &c.writes
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.parts != nil && to <= m.at {
		// Nothing newer to read: the marks stand at that reading already (reading the store
		// for no point costs about a second at 100,000 partitions); a call with an older reading
		// than the one handled (a view built before it) is served with what is held, not made to
		// read the 15 days again.
		f(m.parts, m.topics)
		return nil
	}
	fine, agg := to-int64(c.Cfg.Retention.Fine.Seconds()), to-int64(c.Cfg.Retention.Aggregates.Seconds())
	if m.parts == nil || to-m.at > writeKept {
		m.parts, m.topics = map[string]*writeMark{}, map[string]*writeMark{}
	} else {
		fine, agg = m.at, m.at-int64(collector.StepAgg)
	}
	scan := func(kind string, step int32, from int64, into map[string]*writeMark) error {
		var cur *writeMark
		var last string
		return c.coll.EachBlock(ctx, kind, step, from, to, func(key string, b series.Block) {
			if cur == nil || key != last {
				if cur = into[key]; cur == nil {
					cur = &writeMark{}
					into[key] = cur
				}
				last = key
			}
			for i, v := range b.Vals {
				if t := b.Start + int64(i)*int64(b.Step); v != series.Missing && t >= from && t <= to {
					cur.add(t, v)
				}
			}
		})
	}
	// The two series are read together: they fill two maps and share nothing.
	var errAgg error
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		errAgg = scan(collector.KindTopicEnd, collector.StepAgg, agg, m.topics)
	}()
	err := scan(collector.KindEnd, collector.StepFine, fine, m.parts)
	wg.Wait()
	if err == nil {
		err = errAgg
	}
	if err != nil {
		m.parts, m.topics = nil, nil
		return err
	}
	m.at = to
	f(m.parts, m.topics)
	return nil
}

// partWrites is what is known of the partitions of a topic, in the order of the topology.
func partWrites(tp *source.Topic, off *source.OffsetsSample, marks map[string]*writeMark) []partWrite {
	out := make([]partWrite, len(tp.Partitions))
	for i, p := range tp.Partitions {
		end, known := off.End[tp.Name][p.ID]
		out[i] = partWrite{end: end, known: known, mark: marks[source.PartitionKey(tp.Name, p.ID)]}
	}
	return out
}

// topicWrites dates the last write of every topic of a topology, by name. The answer is made
// once for a reading and shared (read only): the list of the topics, the problem producer_silent
// and the other callers of the same reading do not each build the 25,000 answers again.
func (c *Cluster) topicWrites(ctx context.Context, topo *source.Topology, off *source.OffsetsSample) (map[string]lastWrite, error) {
	m := &c.cols
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.writes != nil && m.writesTopo == topo && m.writesOff == off {
		return m.writes, nil
	}
	out, err := c.buildTopicWrites(ctx, topo, off)
	if err != nil {
		return nil, err
	}
	m.writes, m.writesTopo, m.writesOff = out, topo, off
	return out, nil
}

func (c *Cluster) buildTopicWrites(ctx context.Context, topo *source.Topology, off *source.OffsetsSample) (map[string]lastWrite, error) {
	out := make(map[string]lastWrite, len(topo.Topics))
	err := c.withMarks(ctx, off.At/1000, func(parts, topics map[string]*writeMark) {
		// The marks of the topics and partitions that are gone are dropped: the gap that resets
		// them all never comes while the readings follow each other.
		livePart := make(map[string]struct{}, len(parts))
		for i := range topo.Topics {
			tp := &topo.Topics[i]
			out[tp.Name] = c.keptWrite(tp.Name, resolveWrite(partWrites(tp, off, parts), topics[tp.Name]))
			for _, p := range tp.Partitions {
				livePart[source.PartitionKey(tp.Name, p.ID)] = struct{}{}
			}
		}
		for k := range parts {
			if _, ok := livePart[k]; !ok {
				delete(parts, k)
			}
		}
		for k := range topics {
			if _, ok := out[k]; !ok {
				delete(topics, k)
			}
		}
	})
	return out, err
}

// partitionWrites dates the last write of each partition of a topic, by number: its
// own series alone, the totals of the topic say nothing of one partition.
func (c *Cluster) partitionWrites(ctx context.Context, tp *source.Topic, off *source.OffsetsSample) (map[int32]lastWrite, error) {
	out := make(map[int32]lastWrite, len(tp.Partitions))
	err := c.withMarks(ctx, off.At/1000, func(parts, _ map[string]*writeMark) {
		for i, pw := range partWrites(tp, off, parts) {
			out[tp.Partitions[i].ID] = resolveWrite([]partWrite{pw}, nil)
		}
	})
	return out, err
}
