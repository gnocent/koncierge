package clusters

import (
	"context"

	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/source"
	"koncierge/internal/streams"
)

// streamsFrozenMs is how long the position of a group on a repartition must stay still to be called frozen.
const streamsFrozenMs = int64(24 * 3600_000)

// streamsLifeOut is what the pass holds of one internal topic of an application: what is known of its life, and
// the verdict. OpenSince is when its last write is at least as old as (0 when the date is exact or unknown): it
// serves the orphans, never the abandonment, which needs the exact date.
type streamsLifeOut struct {
	Life      streams.Life
	Status    streams.Status
	OpenSince int64
}

// streamsLivesIn is what the judgement of the internal topics reads. Nothing in it is asked of Kafka.
type streamsLivesIn struct {
	Apps  []streams.Application
	Facts streamsFacts
	Hist  streamsHistory
	// Writes dates the last write of each topic; nil: not known (no history of the ends).
	Writes map[string]lastWrite
	// Frozen says, for a repartition, that the group did not move on it for a day; absent is not frozen.
	Frozen map[string]bool
	Now    int64
}

// streamsLivesFrom judges every internal topic of the applications, by topic. A history that was not read gives
// no change, so nothing is ever said abandoned; a group not whole (unread, refused, not Stable) is not judged on
// its repartitions.
func streamsLivesFrom(in streamsLivesIn) map[string]streamsLifeOut {
	out := map[string]streamsLifeOut{}
	for i := range in.Apps {
		app := &in.Apps[i]
		var changes []int64
		if in.Hist.Read {
			for _, ch := range streams.ChangesOf(append([]streams.TopicEvent(nil), in.Hist.Events[app.Name]...)) {
				changes = append(changes, ch.At)
			}
		}
		members, known := in.Facts.Members[app.Name]
		judgable := known && app.State == "Stable" && !in.Facts.Unread[app.Name] && !in.Facts.Undescribed[app.Name]
		judge := func(topic string, repartition bool) {
			l := streams.Life{Topic: topic, Repartition: repartition, Appeared: in.Hist.Appeared[topic], BeforeHistory: in.Hist.Before[topic]}
			var open int64
			if w, ok := in.Writes[topic]; ok {
				if w.Open {
					open = w.At
				} else {
					l.LastWrite = w.At
				}
			}
			if repartition {
				for _, m := range members {
					l.Assigned += len(m.Assigned[topic])
				}
				l.GroupJudgable = judgable
				l.Frozen = in.Frozen[topic]
			}
			out[topic] = streamsLifeOut{Life: l, Status: streams.StatusOf(l, changes, in.Now), OpenSince: open}
		}
		for _, r := range app.Repartitions {
			judge(r.Topic, true)
		}
		for _, s := range app.Stores {
			judge(s.Changelog, false)
		}
	}
	return out
}

// streamsAbandonedOf names the topics judged abandoned.
func streamsAbandonedOf(lives map[string]streamsLifeOut) map[string]bool {
	var out map[string]bool
	for t, l := range lives {
		if l.Status == streams.StatusAbandoned {
			if out == nil {
				out = map[string]bool{}
			}
			out[t] = true
		}
	}
	return out
}

// streamsFrozenOf reads the position of each group on its repartitions over the last day (the series of the sums of
// the commits, 5 minutes): frozen when two points at least show no rise. Nothing read: not frozen, which only keeps
// a repartition from being judged abandoned.
func (c *Cluster) streamsFrozenOf(ctx context.Context, apps []streams.Application, now int64) map[string]bool {
	if c.coll == nil {
		return nil
	}
	want := map[string]string{} // group|topic -> topic
	for i := range apps {
		for _, r := range apps[i].Repartitions {
			want[apps[i].Name+"|"+r.Topic] = r.Topic
		}
	}
	marks := map[string]*writeMark{}
	to := now / 1000
	_ = c.coll.EachBlock(ctx, collector.KindGroupCommit, collector.StepAgg, to-streamsFrozenMs/1000, to, func(key string, b series.Block) {
		if _, ok := want[key]; !ok {
			return
		}
		m := marks[key]
		if m == nil {
			m = &writeMark{}
			marks[key] = m
		}
		markFrom(m, b, to-streamsFrozenMs/1000)
	})
	streamsDropUncovered(marks, to-streamsFrozenMs/1000, to)
	return streamsFrozenFrom(want, marks)
}

// streamsDropUncovered leaves out the marks whose points do not reach within an hour of both ends of the day [from, to]
// (s): two points near each other do not show a position that stood still for a day.
func streamsDropUncovered(marks map[string]*writeMark, from, to int64) {
	for k, m := range marks {
		if m.first > from+3600 || m.last < to-3600 {
			delete(marks, k)
		}
	}
}

// markFrom feeds a mark with the points of a block that are at or after from (seconds): EachBlock gives a whole
// stored block, which reaches back before the window, and a rise of an earlier day is not one of the last day.
func markFrom(m *writeMark, b series.Block, from int64) {
	eachPointFrom(b, from, m.add)
}

// eachPointFrom calls f with the points of a block that are at or after from (seconds), the missing ones left out.
func eachPointFrom(b series.Block, from int64, f func(t, v int64)) {
	for i, v := range b.Vals {
		if t := b.Start + int64(i)*int64(b.Step); v != series.Missing && t >= from {
			f(t, v)
		}
	}
}

// streamsFrozenFrom keeps the topics whose position shows two points at least and no rise: a key without points, or
// with one, says nothing.
func streamsFrozenFrom(want map[string]string, marks map[string]*writeMark) map[string]bool {
	out := map[string]bool{}
	for key, m := range marks {
		if t, ok := want[key]; ok && m.covered() && m.change == 0 {
			out[t] = true
		}
	}
	return out
}

// streamsWritesOf dates the last write of the topics of a reading; nil when it cannot be told.
func (c *Cluster) streamsWritesOf(ctx context.Context, topo *source.Topology, off *source.OffsetsSample) map[string]lastWrite {
	if off == nil || c.coll == nil {
		return nil
	}
	w, err := c.topicWrites(ctx, topo, off)
	if err != nil {
		return nil
	}
	return w
}
