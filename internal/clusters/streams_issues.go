package clusters

import (
	"context"
	"math"
	"slices"
	"strings"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/series"
	"koncierge/internal/source"
	"koncierge/internal/store"
	"koncierge/internal/streams"
)

// streamsCheckKinds gives the problem of each check of the internal topics, in the order the issues come.
var streamsCheckKinds = []struct{ check, kind string }{
	{streams.CheckOneCopy, diag.KindStreamsSingleCopy},
	{streams.CheckNotCompacted, diag.KindStreamsNotCompacted},
	{streams.CheckRepartStuck, diag.KindStreamsNotPurged},
}

// streamsChecksOf runs the checks on the internal topics of the applications that are certain, abandoned ones
// already out of apps, and gives the topics by problem. The start and the end of a repartition are read from the
// series kept (no request to the cluster); nothing read says nothing.
func (c *Cluster) streamsChecksOf(ctx context.Context, apps []streams.Application, facts streamsFacts, at int64) map[string][]diag.StreamsTopic {
	out := map[string][]diag.StreamsTopic{}
	var reps []string
	for i := range apps {
		for _, r := range apps[i].Repartitions {
			reps = append(reps, r.Topic)
		}
	}
	// the sizes of all the repartitions in one reading, not one reading of every topic for each
	sizes := c.streamsSizesOf(ctx, reps, at/1000-streams.StuckAfterMs/1000, at/1000)
	changed, journalRead := c.streamsReplicasChanged(ctx, at-streams.StuckAfterMs, at)
	for i := range apps {
		app := &apps[i]
		var tf []streams.TopicFacts
		for _, r := range app.Repartitions {
			f := facts.Topics[r.Topic]
			f.Topic, f.Repartition = r.Topic, true
			f.StartStillMs, f.GrowthBytes = c.streamsStillOf(ctx, r.Topic, f.Replicas, at, sizes[r.Topic], len(facts.Sizes[r.Topic]), streamsRegrown(changed, journalRead, r.Topic))
			tf = append(tf, f)
		}
		for _, s := range app.Stores {
			if f, ok := facts.Topics[s.Changelog]; ok {
				f.Topic = s.Changelog
				tf = append(tf, f)
			}
		}
		for _, f := range streams.ChecksOf(app.Confidence == streams.Certain, tf) {
			for _, k := range streamsCheckKinds {
				if k.check != f.Check {
					continue
				}
				t := diag.StreamsTopic{Name: f.Topic}
				if f.Check == streams.CheckOneCopy {
					for _, x := range tf {
						if x.Topic == f.Topic {
							t.Brokers = x.Brokers
						}
					}
				}
				if f.Check == streams.CheckRepartStuck {
					t.Since = at - streams.StuckAfterMs
					for _, x := range tf {
						if x.Topic == f.Topic {
							t.Value = x.GrowthBytes
						}
					}
				}
				if !slices.ContainsFunc(out[k.kind], func(o diag.StreamsTopic) bool { return o.Name == t.Name }) {
					out[k.kind] = append(out[k.kind], t)
				}
			}
		}
	}
	return out
}

// streamsKeepSince keeps the date a problem was first told: a topic named by the last pass for the same problem keeps its
// Since, so the date does not slide with every pass (a problem seen for 3 days is not "since 24 hours").
func streamsKeepSince(cur, prev map[string][]diag.StreamsTopic) {
	for kind, topics := range cur {
		for i := range topics {
			for _, p := range prev[kind] {
				if p.Name == topics[i].Name && p.Since != 0 && p.Since < topics[i].Since {
					topics[i].Since = p.Since
				}
			}
		}
	}
}

// streamsEpisodeDates gives, by problem, the topics of the open episodes of the cluster with the date each opened: what the
// base remembers of the problems already told. Empty without a base or when it cannot be read.
func (c *Cluster) streamsEpisodeDates(ctx context.Context) map[string][]diag.StreamsTopic {
	if c.streamsStore == nil {
		return nil
	}
	open, err := c.streamsStore.OpenEpisodes(ctx, []string{c.Cfg.ID})
	if err != nil {
		return nil
	}
	return streamsEpisodeDatesOf(open)
}

// An episode that names several topics opened with the first of them: its date is no topic's own, and gives none.
func streamsEpisodeDatesOf(open []store.Episode) map[string][]diag.StreamsTopic {
	out := map[string][]diag.StreamsTopic{}
	for _, e := range open {
		if len(e.Items) != 1 || !slices.ContainsFunc(streamsCheckKinds, func(k struct{ check, kind string }) bool { return k.kind == e.Kind }) {
			continue
		}
		for _, it := range e.Items {
			out[e.Kind] = append(out[e.Kind], diag.StreamsTopic{Name: it, Since: e.Opened})
		}
	}
	return out
}

// startSpan is what the points of the start of one partition show over the day: first and last point, lowest and highest value.
type startSpan struct {
	first, last int64
	lo, hi      float64
}

// streamsSizesOf reads once the sizes of the topics (all the copies) over [from, to] (s), oldest first, by topic.
func (c *Cluster) streamsSizesOf(ctx context.Context, topics []string, from, to int64) map[string][]float64 {
	out := map[string][]float64{}
	if c.coll == nil || len(topics) == 0 {
		return out
	}
	want := map[string]bool{}
	for _, t := range topics {
		want[t] = true
	}
	_ = c.coll.EachBlock(ctx, collector.KindTopicBytes, collector.StepAgg, from, to, func(key string, b series.Block) {
		if want[key] {
			eachPointFrom(b, from, func(_, v int64) { out[key] = append(out[key], float64(v)) })
		}
	})
	return out
}

// streamsStillOf says how long the start of a repartition has stood still (the whole day, or 0 when it moved or
// the day is not covered by the points) and, then, how much the topic grew in that day, in bytes of one copy.
//
// Nothing is said when the replicas of a partition changed in the day (the sizes count the copies, the factor now is not
// the one they were counted with), or when a partition of the topic has no start series (the day is not covered for it).
func (c *Cluster) streamsStillOf(ctx context.Context, topic string, replicas int, at int64, sizes []float64, partitions int, regrown bool) (still, growth int64) {
	if regrown {
		return 0, 0
	}
	if c.coll == nil {
		return 0, 0
	}
	to := at / 1000
	from := to - streams.StuckAfterMs/1000
	spans := map[string]*startSpan{}
	keys := make([]string, 0, partitions)
	for p := 0; p < partitions; p++ {
		keys = append(keys, source.PartitionKey(topic, int32(p)))
	}
	blocks, err := c.coll.SeriesOf(ctx, collector.KindStart, keys, collector.StepCoarse, from, to)
	if err != nil {
		return 0, 0
	}
	for key, b := range blocks {
		s := spans[key]
		if s == nil {
			s = &startSpan{lo: math.Inf(1), hi: math.Inf(-1)}
			spans[key] = s
		}
		eachPointFrom(b, from, func(t, v int64) {
			x := float64(v)
			if s.first == 0 || t < s.first {
				s.first = t
			}
			s.last = max(s.last, t)
			s.lo, s.hi = min(s.lo, x), max(s.hi, x)
		})
	}
	return streamsStillWhole(spans, partitions, from, to, sizes, replicas)
}

// streamsStillWhole is streamsStillFrom for a topic of which every partition must show a start: one that shows none
// leaves the day unjudged (0, 0).
func streamsStillWhole(spans map[string]*startSpan, partitions int, from, to int64, sizes []float64, replicas int) (still, growth int64) {
	if partitions > 0 && len(spans) < partitions {
		return 0, 0
	}
	return streamsStillFrom(spans, from, to, sizes, replicas)
}

// streamsRegrown says that the growth of a topic cannot be held as a stall: its replicas changed in the day, or the journal
// that says it could not be read (no repartition is then judged, "not purged" is never told on what was not seen).
func streamsRegrown(changed map[string]bool, journalRead bool, topic string) bool {
	return !journalRead || changed[topic]
}

// streamsReplicasChanged gives the topics where the replicas of a partition changed in [from, to] (ms), from the journal,
// and false when the journal could not be read.
func (c *Cluster) streamsReplicasChanged(ctx context.Context, from, to int64) (map[string]bool, bool) {
	if c.hist == nil {
		return nil, true
	}
	var evs []store.Event
	var cur *store.EventCursor
	for {
		page, next, err := c.hist.Events(ctx, from, to, []string{store.EvReplicasChanged}, 1000, cur)
		if err != nil {
			return nil, false
		}
		evs = append(evs, page...)
		if next == nil || len(page) == 0 {
			break
		}
		cur = next
	}
	return streamsTopicsOfEvents(evs), true
}

// streamsTopicsOfEvents names the topics of the events on a partition ("topic/3").
func streamsTopicsOfEvents(evs []store.Event) map[string]bool {
	out := map[string]bool{}
	for _, e := range evs {
		if i := strings.LastIndex(e.Subject, "/"); i > 0 {
			out[e.Subject[:i]] = true
		}
	}
	return out
}

// streamsStillFrom is the judgment on what was read: the start has stood still when every partition shows one value
// and points within an hour of both ends of the day; the growth is the end of the topic over that day, in bytes of one
// copy. No series, a moving start, a day not covered or an unknown replication factor say nothing (0, 0).
func streamsStillFrom(spans map[string]*startSpan, from, to int64, sizes []float64, replicas int) (still, growth int64) {
	if len(spans) == 0 || replicas <= 0 {
		return 0, 0
	}
	for _, s := range spans {
		if s.hi != s.lo || s.first > from+3600 || s.last < to-3600 {
			return 0, 0
		}
	}
	if n := len(sizes); n > 0 && sizes[n-1] > sizes[0] {
		growth = int64((sizes[n-1] - sizes[0]) / float64(replicas))
	}
	return streams.StuckAfterMs, growth
}

// streamsIssues says the three problems of the internal topics from the last pass: none before the first pass is over.
// Live views only, like the problems of the groups.
func (c *Cluster) streamsIssues(in diag.Input) []diag.Issue {
	rep := c.streamsLast()
	if rep == nil {
		return nil
	}
	var out []diag.Issue
	for _, k := range streamsCheckKinds {
		if is, ok := diag.StreamsIssue(in, k.kind, rep.Checks[k.kind]); ok {
			out = append(out, is)
		}
	}
	return out
}
