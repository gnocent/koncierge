package clusters

import (
	"context"
	"sort"

	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/streams"
)

const (
	// streamsLagWarn is the lag from which a lag that grows is said to rise.
	streamsLagWarn = int64(1000)
	// streamsLagStepMs is the step of the curve of a sub-topology: one point an hour over the 15 days.
	streamsLagStepMs = int64(3600_000)
)

// streamsLagPoint is the lag of a sub-topology at a date (ms).
type streamsLagPoint struct {
	At  int64 `json:"at"`
	Lag int64 `json:"lag"`
}

// streamsSubLag is the lag of one sub-topology in time. Rising says "le retard monte": at least streamsLagWarn and at
// least double the first value of the period; the screen writes both values, never a date. Known is false when a
// lag is missing on all the points (no curve, never 0).
type streamsSubLag struct {
	Index  int               `json:"index"`
	Known  bool              `json:"known"`
	Points []streamsLagPoint `json:"points"`
	First  int64             `json:"first"`
	Now    int64             `json:"now"`
	// NowKnown is false when the last point is older than two steps of the collection: the lag "now" is then not known
	// (Now is 0, Rising false); the curve stays.
	NowKnown bool `json:"now_known"`
	Rising   bool `json:"rising"`
}

// streamsLagStaleMs is the age of the last point beyond which the lag is no longer "now": two steps of the collection.
const streamsLagStaleMs = 2 * int64(collector.StepAgg) * 1000

// streamsLagsAged says nothing of the present for a curve whose last point is older than two steps at the date of the
// reading (ms): a lag that is not read any more is neither the lag now nor a lag that rises.
func streamsLagsAged(subs []streamsSubLag, now int64) {
	for i := range subs {
		s := &subs[i]
		n := len(s.Points)
		s.NowKnown = n > 0 && now-s.Points[n-1].At <= streamsLagStaleMs
		if !s.NowKnown {
			s.Now, s.Rising = 0, false
		}
	}
}

// streamsRising is the rule of the rising lag.
func streamsRising(first, now int64) bool { return now >= streamsLagWarn && now >= 2*first }

// streamsSubLagsFrom builds the curves of the sub-topologies of an application from the lags of the topics they read,
// by topic and date in seconds. A date where one of the topics read has no lag is left out (a sum with a hole is not
// the lag); the points keep the last value of each hour.
func streamsSubLagsFrom(app *streams.Application, lags map[string]map[int64]int64) []streamsSubLag {
	out := make([]streamsSubLag, len(app.Subtopologies))
	sums := streamsSubLagSums(app, lags)
	for i, sub := range app.Subtopologies {
		out[i].Index = sub.Index
		dates := make([]int64, 0, len(sums[i]))
		for t := range sums[i] {
			dates = append(dates, t)
		}
		sort.Slice(dates, func(a, b int) bool { return dates[a] < dates[b] })
		for _, t := range dates {
			p := streamsLagPoint{At: t * 1000, Lag: sums[i][t]}
			if n := len(out[i].Points); n > 0 && out[i].Points[n-1].At/streamsLagStepMs == p.At/streamsLagStepMs {
				out[i].Points[n-1] = p
				continue
			}
			out[i].Points = append(out[i].Points, p)
		}
		if n := len(out[i].Points); n > 0 {
			out[i].Known = true
			out[i].First, out[i].Now = out[i].Points[0].Lag, out[i].Points[n-1].Lag
			out[i].Rising = n >= 2 && streamsRising(out[i].First, out[i].Now)
		}
	}
	return out
}

// streamsSubLagSums is, for each sub-topology, the lag by date in seconds at the grain collected: the sum of the topics
// it reads, a date where one of them is missing left out.
func streamsSubLagSums(app *streams.Application, lags map[string]map[int64]int64) []map[int64]int64 {
	out := make([]map[int64]int64, len(app.Subtopologies))
	for i, sub := range app.Subtopologies {
		var topics []string
		if sub.Reads != "" {
			topics = []string{sub.Reads}
		} else if i == 0 {
			for _, s := range app.Sources {
				topics = append(topics, s.Topic)
			}
		}
		if len(topics) == 0 {
			continue
		}
		sums := map[int64]int64{}
		for t := range lags[topics[0]] {
			sum, whole := int64(0), true
			for _, tp := range topics {
				v, ok := lags[tp][t]
				if !ok {
					whole = false
					break
				}
				sum += v
			}
			if whole {
				sums[t] = sum
			}
		}
		out[i] = sums
	}
	return out
}

// streamsLagHourFrom is the lag of the application over the last hour (dates in ]nowSec-3600, nowSec]) at the grain
// collected, oldest first: the sum of its sub-topologies that have a lag, at the dates where all of them have one. Under
// two points it is nil (no curve, never zeros).
func streamsLagHourFrom(app *streams.Application, lags map[string]map[int64]int64, nowSec int64) []int64 {
	var known []map[int64]int64
	for _, m := range streamsSubLagSums(app, lags) {
		if len(m) > 0 {
			known = append(known, m)
		}
	}
	if len(known) == 0 {
		return nil
	}
	var dates []int64
	for t := range known[0] {
		if t > nowSec-3600 && t <= nowSec {
			dates = append(dates, t)
		}
	}
	sort.Slice(dates, func(a, b int) bool { return dates[a] < dates[b] })
	var out []int64
	for _, t := range dates {
		sum, whole := int64(0), true
		for _, m := range known {
			v, ok := m[t]
			if !ok {
				whole = false
				break
			}
			sum += v
		}
		if whole {
			out = append(out, sum)
		}
	}
	if len(out) < 2 {
		return nil
	}
	return out
}

// streamsLagsRead reads the lags of the groups of all the applications in one walk of the blocks: each block goes to
// the application whose name, followed by "|", opens its key (the longest one when two do). The result is by
// application, then topic, then date (s).
func streamsLagsRead(each func(f func(key string, b series.Block)), apps []streams.Application, from int64) map[string]map[string]map[int64]int64 {
	names := map[string]bool{}
	for i := range apps {
		names[apps[i].Name] = true
	}
	out := map[string]map[string]map[int64]int64{}
	each(func(k string, b series.Block) {
		app := ""
		for j := 0; j < len(k); j++ {
			if k[j] == '|' && names[k[:j]] {
				app = k[:j]
			}
		}
		if app == "" {
			return
		}
		t := k[len(app)+1:]
		if out[app] == nil {
			out[app] = map[string]map[int64]int64{}
		}
		if out[app][t] == nil {
			out[app][t] = map[int64]int64{}
		}
		eachPointFrom(b, from, func(at, v int64) { out[app][t][at] = v })
	})
	return out
}

// streamsLagsAll reads the lags of all the applications once for the pass. Nothing is asked of the cluster.
func (c *Cluster) streamsLagsAll(ctx context.Context, apps []streams.Application, now int64) map[string]map[string]map[int64]int64 {
	if c.coll == nil {
		return nil
	}
	keys := streamsLagKeys(apps)
	if len(keys) == 0 {
		return nil
	}
	to := now / 1000
	from := to - streamsHistoryMs/1000
	return streamsLagsRead(func(f func(string, series.Block)) {
		blocks, err := c.coll.SeriesOf(ctx, collector.KindGroupLag, keys, collector.StepAgg, from, to)
		if err != nil {
			return
		}
		for k, b := range blocks {
			f(k, b)
		}
	}, apps, from)
}

// streamsLagKeys are the keys "application|topic" of the lags the sub-topologies of the applications read: the series
// asked for, no more.
func streamsLagKeys(apps []streams.Application) []string {
	var keys []string
	seen := map[string]bool{}
	for i := range apps {
		app := &apps[i]
		for j, sub := range app.Subtopologies {
			var topics []string
			if sub.Reads != "" {
				topics = []string{sub.Reads}
			} else if j == 0 {
				for _, s := range app.Sources {
					topics = append(topics, s.Topic)
				}
			}
			for _, t := range topics {
				if k := app.Name + "|" + t; !seen[k] {
					seen[k] = true
					keys = append(keys, k)
				}
			}
		}
	}
	return keys
}

// streamsLagsOf says the lags of the group of an application over the 15 days, by topic, from what the pass read; what
// is not read leaves the curves unknown.
func (c *Cluster) streamsLagsOf(app *streams.Application, all map[string]map[string]map[int64]int64, now int64) ([]streamsSubLag, []int64) {
	lags := all[app.Name]
	if lags == nil {
		lags = map[string]map[int64]int64{}
	}
	subs := streamsSubLagsFrom(app, lags)
	streamsLagsAged(subs, now)
	return subs, streamsLagHourFrom(app, lags, now/1000)
}
