package clusters

import (
	"context"
	"slices"
	"sort"

	"koncierge/internal/store"
	"koncierge/internal/streams"
)

const (
	streamsHistoryMs = int64(15 * 24 * 3600_000)
	// streamsHoleMs is the hole between two intervals of a group above which something is said of it.
	streamsHoleMs = int64(10 * 60_000)
)

// streamsMembersOut is what the pass says of the instances of an application.
type streamsMembersOut struct {
	// Known: the members were read now (a group that is refused or unread has none to show: unknown, never 0).
	Known     bool
	Instances []streams.Instance
	Before    streams.Before
	// Departure is what the assignment of before the drop says; nil where the history does not give it.
	Departure *streams.Departure
	// Why says why the members are unknown (a Why code), empty when Known.
	Why string
}

// streamsOkCaptures lists the dates (ms, sorted) of the captures of the period that read the cluster whole: only
// such a capture proves that a group was absent. A failed or partial one proves nothing.
func (c *Cluster) streamsOkCaptures(ctx context.Context, from, to int64) []int64 {
	if c.hist == nil {
		return nil
	}
	caps, err := c.hist.Captures(ctx, from, to, 0)
	if err != nil {
		return nil
	}
	var out []int64
	for _, k := range caps {
		if k.Status == "ok" {
			out = append(out, k.TS)
		}
	}
	return out
}

// streamsIntervals turns the intervals of a group over [from, now] into counts of instances. An interval with no
// protocol type was not described: unknown. A hole between two intervals, or after the last, is "no group" when a
// capture that read everything lies in it (the group was seen gone), and unknown when none does (the collection was
// down or failed): a missing reading is neither a habit nor an absence.
func streamsIntervals(spans []store.GroupSpan, okAt []int64, now int64) []streams.Interval {
	var out []streams.Interval
	hole := func(a, b int64) {
		if b-a <= streamsHoleMs {
			return
		}
		i := sort.Search(len(okAt), func(i int) bool { return okAt[i] >= a })
		out = append(out, streams.Interval{From: a, To: b, Unknown: i >= len(okAt) || okAt[i] >= b})
	}
	// seam closes the interval at a boundary b where the next one starts (or now): the history closes an interval
	// at the date of the next reading that changed, so a stop of Koncierge leaves no hole in it. The interval then
	// ends at the last capture that read everything before b, and what lies after is unknown when it is long.
	seam := func(s store.GroupSpan, b int64) {
		if len(okAt) == 0 || b-s.To > streamsHoleMs {
			hole(s.To, b)
			return
		}
		e := s.From
		if i := sort.Search(len(okAt), func(i int) bool { return okAt[i] >= b }); i > 0 && okAt[i-1] > e {
			e = okAt[i-1]
		}
		if b-e <= streamsHoleMs {
			return
		}
		out[len(out)-1].To = min(e, s.To)
		out = append(out, streams.Interval{From: e, To: b, Unknown: true})
	}
	for i, s := range spans {
		out = append(out, streams.Interval{From: s.From, To: s.To, Count: len(streams.Instances(streamsMembersOf(s.Members))), Unknown: s.ProtocolType == ""})
		if i+1 < len(spans) {
			seam(s, spans[i+1].From)
		}
	}
	// the last interval is read live now: its end is not a change, a stop before it changes no count
	if n := len(spans); n > 0 {
		hole(spans[n-1].To, now)
	}
	return out
}

// streamsCollectionGaps lists the stretches [last capture before, first capture after] where Koncierge read nothing
// (the events collection_gap of the period); ok false when they could not be read.
func (c *Cluster) streamsCollectionGaps(ctx context.Context, from, to int64) (gaps [][2]int64, ok bool) {
	var cur *store.EventCursor
	for {
		page, next, err := c.hist.Events(ctx, from, to, []string{store.EvCollectionGap}, 1000, cur)
		if err != nil {
			return nil, false
		}
		for _, ev := range page {
			gaps = append(gaps, [2]int64{ev.TsLo, ev.TsHi})
		}
		if next == nil || len(page) == 0 {
			return gaps, true
		}
		cur = next
	}
}

// streamsCutGaps makes unknown what the stretches of stopped collection cover: a count held through a stop of
// Koncierge is not seen held, and a drop inside it has no date.
func streamsCutGaps(iv []streams.Interval, gaps [][2]int64) []streams.Interval {
	for _, g := range gaps {
		var out []streams.Interval
		for _, x := range iv {
			if x.Unknown || x.To <= g[0] || x.From >= g[1] {
				out = append(out, x)
				continue
			}
			if x.From < g[0] {
				out = append(out, streams.Interval{From: x.From, To: g[0], Count: x.Count})
			}
			out = append(out, streams.Interval{From: max(x.From, g[0]), To: min(x.To, g[1]), Unknown: true})
			if x.To > g[1] {
				out = append(out, streams.Interval{From: g[1], To: x.To, Count: x.Count})
			}
		}
		iv = out
	}
	return iv
}

// streamsMembersFrom says the instances of an application now and the count of before, from the intervals read
// in the history. unread: the group is refused or unread now, so the last reading is unknown.
func streamsMembersFrom(spans []store.GroupSpan, truncated bool, okAt []int64, members []streams.Member, known bool, now int64) streamsMembersOut {
	return streamsMembersWithGaps(spans, truncated, okAt, nil, members, known, now)
}

// streamsMembersWithGaps is streamsMembersFrom with the stretches where the collection was stopped.
func streamsMembersWithGaps(spans []store.GroupSpan, truncated bool, okAt []int64, gaps [][2]int64, members []streams.Member, known bool, now int64) streamsMembersOut {
	out := streamsMembersOut{Known: known}
	if known {
		out.Instances = streams.Instances(members)
	}
	if truncated {
		out.Before = streams.Before{State: streams.PresenceUnknown, Why: streams.WhyTooMany}
		return out
	}
	iv := streamsCutGaps(streamsIntervals(spans, okAt, now), gaps)
	if !known {
		last := now
		if n := len(iv); n > 0 {
			last = iv[n-1].To
		}
		iv = append(iv, streams.Interval{From: last, To: now, Unknown: true})
	}
	out.Before = streams.BeforeOf(iv, now)
	if known && out.Before.State == streams.PresenceDropped && out.Before.DropFrom > 0 {
		for i := len(spans) - 1; i >= 0; i-- {
			s := spans[i]
			if s.ProtocolType == "" || s.To > out.Before.DropTo {
				continue
			}
			if before := streams.Instances(streamsMembersOf(s.Members)); len(before) == out.Before.Count {
				if after, ok := streamsInstancesAfter(spans, out.Before.DropTo); ok {
					// those gone are told against the drop, not against now: a later restart may have changed every identifier
					d := streams.DepartureOf(before, out.Instances)
					d.Carried = streams.DepartureOf(before, after).Carried
					out.Departure = &d
				}
				break
			}
		}
	}
	return out
}

// streamsInstancesAfter gives the instances of the first described interval that goes on after a drop.
func streamsInstancesAfter(spans []store.GroupSpan, drop int64) ([]streams.Instance, bool) {
	for _, s := range spans {
		if s.ProtocolType != "" && s.To > drop {
			return streams.Instances(streamsMembersOf(s.Members)), true
		}
	}
	return nil, false
}

// streamsMembers reads the history of the group of an application and says its instances. A history that cannot
// be read leaves the count of before unknown.
func (c *Cluster) streamsMembers(ctx context.Context, app string, now int64, okAt []int64, f streamsFacts) streamsMembersOut {
	return c.streamsMembersWith(ctx, app, now, okAt, f, func() ([][2]int64, bool) {
		return c.streamsCollectionGaps(ctx, now-streamsHistoryMs, now)
	})
}

// streamsGapsOnce reads the stops of the collection at the first call and gives the same answer to the others: a pass
// asks them for every application, they are the same for all.
func streamsGapsOnce(read func() ([][2]int64, bool)) func() ([][2]int64, bool) {
	var gaps [][2]int64
	var ok, done bool
	return func() ([][2]int64, bool) {
		if !done {
			gaps, ok, done = nil, false, true
			gaps, ok = read()
		}
		return gaps, ok
	}
}

// streamsMembersWith is streamsMembers with the reading of the stops of the collection given.
func (c *Cluster) streamsMembersWith(ctx context.Context, app string, now int64, okAt []int64, f streamsFacts, gapsOf func() ([][2]int64, bool)) streamsMembersOut {
	members, known := f.Members[app]
	var out streamsMembersOut
	if c.hist == nil {
		out = streamsMembersFrom(nil, true, nil, members, known, now)
	} else {
		spans, truncated, err := c.hist.GroupMembersOver(ctx, app, now-streamsHistoryMs, now)
		gaps, read := gapsOf()
		// no capture that read everything (or none readable) proves nothing: unknown, not dated
		if err != nil || !read || len(okAt) == 0 {
			truncated = true
		}
		out = streamsMembersWithGaps(slices.Clone(spans), truncated, okAt, gaps, members, known, now)
	}
	if !known {
		if out.Why = f.MembersWhy[app]; out.Why == "" {
			out.Why = WhyUnknown
		}
	}
	return out
}
