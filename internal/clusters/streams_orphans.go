package clusters

import (
	"context"
	"slices"
	"sort"

	"koncierge/internal/source"
	"koncierge/internal/store"
	"koncierge/internal/streams"
)

// streamsOrphansOut is what the pass says of what the applications left behind. Judged is false when the reading does
// not allow to say (the screens then say "not judged", never "none").
type streamsOrphansOut struct {
	Judged bool
	Items  []streams.Orphan
	// Reason says why nothing is judged (not Judged): orphanShortHistory, orphanPartial or orphanNoDescribe; empty when judged.
	Reason string
	// HistoryDays is how many whole days of history were read, for orphanShortHistory.
	HistoryDays int
	// Sizes gives, by topic, what the topology and the sizes already read say of it.
	Sizes map[string]orphanSize
}

// The reasons of a verdict that cannot be given.
const (
	orphanShortHistory = "short_history"
	orphanPartial      = "partial"
	orphanNoDescribe   = "no_describe"
)

// orphanSize is the partitions of a topic and its size on one copy (the leader of each partition). Bytes is nil when
// the size of one partition is not known.
type orphanSize struct {
	Partitions int
	Bytes      *int64
}

// orphanSizesOf reads the size of the topics from the topology, nothing is asked of Kafka. A topic that the topology
// does not hold has no entry.
func orphanSizesOf(topo *source.Topology, topics []string) map[string]orphanSize {
	out := map[string]orphanSize{}
	if topo == nil || len(topics) == 0 {
		return out
	}
	for t, sizes := range streamsFactsOf(topo, nil, topics, false).Sizes {
		var sum int64
		known := len(sizes) > 0
		for _, n := range sizes {
			if n < 0 {
				known = false
				break
			}
			sum += n
		}
		o := orphanSize{Partitions: len(sizes)}
		if known {
			o.Bytes = &sum
		}
		out[t] = o
	}
	return out
}

// orphanReasonOf says why a judge gives no verdict: the history comes first, then the rights, then the holes.
func orphanReasonOf(j streams.Judge) string {
	switch {
	case j.Judged():
		return ""
	case j.HistoryMs < streams.AbandonAfterMs:
		return orphanShortHistory
	case j.NoDescribe:
		return orphanNoDescribe
	}
	return orphanPartial
}

// streamsOrphansIn is what the judgement of the orphans reads. Nothing in it is asked of Kafka.
type streamsOrphansIn struct {
	// Loose are the internal topics whose application has no group now (streams.Unattached).
	Loose []streams.Loose
	// Lives are the topics of the present applications that were judged, the abandoned ones among them; Apps names
	// those applications, to tell the one a topic belongs to.
	Lives map[string]streamsLifeOut
	Apps  []string
	// Seen are the groups seen in 15 days: a topic is attached as the deduction does.
	Seen []string
	// Writes dates the last write of the topics; nil: not known.
	Writes map[string]lastWrite
	// Intervals counts, by application, the intervals of its group in the last 7 days of history.
	Intervals map[string]int
	Judge     streams.Judge
}

// streamsOrphansFrom lists the orphans: the topics judged abandoned among those of the present applications, and the
// loose ones with a generated name whose application has had no group for 7 days. A last write that is only known
// to be at least that old counts at that date, which is the safe side for "no write for 7 days".
func streamsOrphansFrom(in streamsOrphansIn) streamsOrphansOut {
	var items []streams.LooseLife
	appOf := streams.TopicAttacher(in.Apps, in.Seen)
	seen := map[string]bool{}
	for t, l := range in.Lives {
		if l.Status != streams.StatusAbandoned {
			continue
		}
		seen[t] = true
		items = append(items, streams.LooseLife{
			Loose:     streams.Loose{Topic: t, App: appOf(t), Repartition: l.Life.Repartition},
			LastWrite: l.Life.LastWrite, Abandoned: true,
		})
	}
	for _, lo := range in.Loose {
		if seen[lo.Topic] {
			continue
		}
		items = append(items, streams.LooseLife{Loose: lo, LastWrite: in.Writes[lo.Topic].At, GroupIntervals7d: in.Intervals[lo.App]})
	}
	got, judged := streams.Orphans(items, in.Judge)
	out := streamsOrphansOut{Judged: judged, Items: got, Reason: orphanReasonOf(in.Judge)}
	if out.Reason == orphanShortHistory {
		out.HistoryDays = int(max(in.Judge.HistoryMs, 0) / (24 * 3600_000))
	}
	return out
}

// streamsOrphansOf reads what the judgement needs of the history (the groups of the applications that are gone over 7
// days, the captures of the period) and judges. A reading that fails, is refused or is incomplete judges nothing.
func (c *Cluster) streamsOrphansOf(ctx context.Context, in streams.Input, lives map[string]streamsLifeOut, apps []string, writes map[string]lastWrite, f streamsFacts, now int64) streamsOrphansOut {
	j := streams.Judge{Now: now, Unread: len(f.Unread) > 0, NoDescribe: f.NoDescribe,
		Incomplete: f.Incomplete || len(f.Undescribed) > 0}
	if c.hist == nil {
		return streamsOrphansOut{Reason: orphanShortHistory}
	}
	first, err := c.hist.FirstCaptureRead(ctx)
	if err != nil || first == 0 {
		return streamsOrphansOut{Reason: orphanShortHistory}
	}
	j.HistoryMs = now - first
	from := now - streams.AbandonAfterMs
	caps, err := c.hist.Captures(ctx, from, now, 0)
	gaps, gapsOK := c.streamsCollectionGaps(ctx, from, now)
	if err != nil || streamsOrphanReadingIncomplete(caps, gaps, gapsOK, from, now) {
		j.Incomplete = true
	}
	loose := streams.Unattached(in)
	intervals := map[string]int{}
	for _, lo := range loose {
		if _, done := intervals[lo.App]; done || !lo.Generated {
			continue
		}
		spans, truncated, err := c.hist.GroupMembersOver(ctx, lo.App, from, now)
		intervals[lo.App] = len(spans)
		if truncated {
			intervals[lo.App] = store.MaxGroupSpans
		}
		if err != nil || slices.ContainsFunc(spans, func(s store.GroupSpan) bool { return s.ProtocolType == "" }) {
			j.Incomplete = true
		}
	}
	out := streamsOrphansFrom(streamsOrphansIn{Loose: loose, Lives: lives, Apps: apps, Seen: in.SeenGroups, Writes: writes, Intervals: intervals, Judge: j})
	sort.Slice(out.Items, func(a, b int) bool { return out.Items[a].Topic < out.Items[b].Topic })
	if len(out.Items) > 0 && c.coll != nil {
		topics := make([]string, len(out.Items))
		for i, o := range out.Items {
			topics[i] = o.Topic
		}
		out.Sizes = orphanSizesOf(c.coll.Latest().Topology, topics)
	}
	return out
}

// streamsStopMs is the length from which a stretch without capture is a stop of the collection and not the interval
// between two captures.
const streamsStopMs = int64(3600_000)

// streamsOrphanReadingIncomplete says whether the 7 days were not read whole: a stop of the collection touches them
// (their absences prove nothing), or a capture read the cluster in part. A failed capture read nothing and closed
// nothing: the groups it did not see keep their open intervals, so it does not make the reading incomplete. The base
// does not say which part a partial capture missed, so any partial one counts.
func streamsOrphanReadingIncomplete(caps []store.Capture, gaps [][2]int64, gapsOK bool, from, now int64) bool {
	return !gapsOK || slices.ContainsFunc(gaps, func(g [2]int64) bool { return g[1]-g[0] >= streamsStopMs }) || slices.ContainsFunc(caps, func(k store.Capture) bool { return k.Status == store.CapturePartial }) || streamsReadingHoles(caps, from, now) >= streamsStopMs
}

// streamsReadingHoles adds up, from the start of the window to its end and between the captures that read something (a
// failed one is skipped: it does not close the hole it falls in), what goes beyond the expected step: repeated short
// stops, each too short to be told, count together. The stretch before the first capture and the one after the last
// are holes like the others.
func streamsReadingHoles(caps []store.Capture, from, now int64) int64 {
	sum, last := int64(0), from
	for _, k := range caps {
		if k.Status == store.CaptureFailed {
			continue
		}
		if k.TS-last > streamsHoleMs {
			sum += k.TS - last - streamsHoleMs
		}
		last = k.TS
	}
	if now-last > streamsHoleMs {
		sum += now - last - streamsHoleMs
	}
	return sum
}
