package clusters

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/rules"
	"koncierge/internal/series"
	"koncierge/internal/store"
)

// "This rule would have sounded N times over the last 15 days": each rule of a cluster is replayed
// over what the cluster kept, so that an operator knows whether it is too sensitive before it wakes
// anyone. A threshold is played on the series of 5 minutes (internal/rules.Replay), through the same
// correspondence of metrics and series as the relative rules (rules_relative.go), an absolute rule
// too: the live value is a sample of a few seconds, the series a mean of 5 minutes. A rule on events
// is not played on a tracker: it counts the batches it would have notified in the journal.
//
// The replay costs a read of the series of every object of the rule, so it is never made in the
// request: the first request says "pending" and starts it, one at a time for a cluster, and its result
// is kept for replayKeep; a request after that serves the old one and asks for a new one.

const (
	replayKeep       = 30 * time.Minute // how long a replay is kept
	replayMaxObjects = 500              // the objects of a rule that are replayed, the closest to the threshold
	replayMaxItems   = 50               // the episodes an answer lists, the latest
	replayBatch      = 100              // the series read in one call
)

// replayTimeout is what a computation may take, 10 minutes; the tests shorten it.
var replayTimeout atomic.Int64

func replayLimit() time.Duration {
	if d := time.Duration(replayTimeout.Load()); d > 0 {
		return d
	}
	return 10 * time.Minute
}

// The states of a replay.
const (
	replayOK           = "ok"
	replayPending      = "pending"
	replayUnreplayable = "unreplayable"
	// replayFailed is a computation that ended in an error or ran out of time: it is kept as a result, with
	// its cause, for replayKeep like the others, so that the screens that ask every few seconds do not start
	// it again each time.
	replayFailed = "failed"
)

// episodeOut is a stretch during which a rule had an object in its problem; for a rule on events it
// is a batch, the events that one notification would have told, from the first to the last.
type episodeOut struct {
	Start      int64  `json:"start"`         // ms
	End        *int64 `json:"end,omitempty"` // absent while it is not over
	DurationMs int64  `json:"duration_ms"`
	Objects    int    `json:"objects"`
	Top        string `json:"top"`
	// Worst is how far Top went beyond the threshold at its furthest: its variation in % for a relative rule, else its
	// value in the unit of the metric. Absent for a rule on events.
	Worst  *float64 `json:"worst,omitempty"`
	Events int      `json:"events,omitempty"` // a rule on events: how many events the batch holds
}

// replayOut is what a rule would have done over the history, as the route of the rules says it.
type replayOut struct {
	State string `json:"state"`
	// Reason says why a rule cannot be replayed.
	Reason string `json:"reason,omitempty"`
	// Metric names the added condition that has no series, when that is what blocks the replay.
	Metric string `json:"metric,omitempty"`
	// Episodes are the latest ones, the most recent first, at most replayMaxItems; Count is how many
	// there were in all.
	Episodes []episodeOut `json:"episodes"`
	Count    int          `json:"count"`
	TotalMs  int64        `json:"total_ms"`
	// From and To are the window the replay read: the first and the last slice that had a measure, or
	// the span of the journal for a rule on events (ms).
	From int64 `json:"from"`
	To   int64 `json:"to"`
	// Coarse: the rule asks for less than the 5 minutes of a slice, and was played at 5 (before FineFrom, when there is one).
	Coarse bool `json:"coarse"`
	// FineFrom is the date (ms) from which the rule was played by the minute, for a rule on a measure of the agents (the
	// series of a minute are kept 72 hours); before it, at 5 minutes. Absent when the whole replay is at 5 minutes.
	FineFrom int64 `json:"fine_from,omitempty"`
	// Capped: the rule is about more than replayMaxObjects objects, only the closest to its threshold
	// at the last slice were replayed.
	Capped bool `json:"capped"`
	// Alone is what the rule would have done without its added conditions, only for a rule that has some.
	Alone *aloneOut `json:"alone,omitempty"`
	// Top is the series of the object that was in the problem the most (a threshold that crossed at least once).
	Top *topOut `json:"top,omitempty"`
}

// aloneOut is the replay of the main condition of a rule alone, to compare with: how many episodes, for how long.
type aloneOut struct {
	Count   int   `json:"count"`
	TotalMs int64 `json:"total_ms"`
}

// withAlone replays the main condition of a rule that has added ones on the same points, and keeps the count: "1 time
// instead of 9". A rule without added conditions has none.
func withAlone(out replayOut, r *rules.Rule, points map[string][]rules.Point, pace time.Duration) replayOut {
	if len(r.And) == 0 {
		return out
	}
	alone := *r
	alone.And = nil
	rep := rules.ReplayAt(&alone, points, pace)
	out.Alone = &aloneOut{Count: rep.Count, TotalMs: rep.Total}
	return out
}

// topOut is the curve of the most affected object of a replay: what it measured at each slice of 5 minutes, in the unit of
// the rule (the variation in % for a relative rule), and when it was in the problem. At most 4,320 points over 15 days, or 7,800 with
// a point a minute over the last 72 hours for a rule on a measure of the agents.
type topOut struct {
	Object string `json:"object"`
	Unit   string `json:"unit"`
	// Points are [date in ms, value]; Episodes the stretches during which the object was in the problem.
	Points   [][2]float64 `json:"points"`
	Episodes []topSpanOut `json:"episodes"`
}

type topSpanOut struct {
	Start int64 `json:"start"`
	End   int64 `json:"end"`
	Open  bool  `json:"open,omitempty"`
}

// MarshalJSON gives a replay that is not made only its state.
func (r replayOut) MarshalJSON() ([]byte, error) {
	if r.State != replayOK {
		return json.Marshal(struct {
			State  string `json:"state"`
			Reason string `json:"reason,omitempty"`
			Metric string `json:"metric,omitempty"`
		}{r.State, r.Reason, r.Metric})
	}
	if r.Episodes == nil {
		r.Episodes = []episodeOut{}
	}
	type plain replayOut // without the method
	return json.Marshal(plain(r))
}

// replayJob is a rule to replay: a threshold or a rule on events. Its result is kept under key, which
// is what the rule does and not its name: a threshold whose limit changed is a new computation, two
// rules that cross at the same moments are one (see Rule.Key); a rule on events is what it watches (eventJob).
type replayJob struct {
	name string
	key  string
	// draft says that the job is of a rule that is being written, not yet saved (rules_draft.go).
	draft bool
	rule  *rules.Rule
	event *config.EventRule
}

// thresholdJob and eventJob make the job of a rule.
func thresholdJob(r *rules.Rule) replayJob {
	return replayJob{name: r.Name, key: "t|" + r.Key(), rule: r}
}

// A rule on events is replayed by what it watches: its types, its match and its except. Its name, its severity, its
// clusters and its environments change nothing to the batches it would have told, so two rules that watch the same make one
// computation, and a rule that is renamed does not start again.
func eventJob(e *config.EventRule) replayJob {
	types := slices.Clone(e.Types)
	slices.Sort(types)
	return replayJob{name: e.Name, key: "e|" + strings.Join(types, ",") + "|" + e.Match + "|" + e.Except, event: e}
}

type replayDone struct {
	at  time.Time
	out replayOut
	// draft: the result is of a draft, kept for replayKeep and no longer, whatever the rules in force are.
	draft bool
}

// replayMemo keeps the replays of the rules of a cluster and what waits to be made.
type replayMemo struct {
	mu      sync.Mutex
	done    map[string]replayDone
	queue   []replayJob
	queued  map[string]bool
	running bool
	// drafts is, for each author, the key of the draft of theirs that was last asked: the next one replaces it in the queue.
	drafts map[string]string
	// runs counts the computations, to prove that a second request makes none.
	runs atomic.Int64
}

// forget drops the results of the rules that are not in the set any more: what a rule that was
// taken out, or whose limit changed, had said is not kept for nothing.
func (m *replayMemo) forget(keep func(key string) bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, d := range m.done {
		if !d.draft && !keep(k) {
			delete(m.done, k)
		}
	}
}

// replaySpec says where the series of a rule are: the same correspondence as the relative rules.
// unreplayableReason says why a rule has no replay: what is counted in the log has no series (journal), the other metrics that keep none say so.
func unreplayableReason(r *rules.Rule) string {
	if why := rules.NoSeriesReason(r.Def.Name); why != "" {
		return why
	}
	return "no_series"
}

// replayBlocked says whether a rule cannot be replayed, and why: its metric, or the metric of one of its added
// conditions, has no series.
func replayBlocked(r *rules.Rule) (replayOut, bool) {
	if _, ok := replaySpec(r); !ok {
		return replayOut{State: replayUnreplayable, Reason: unreplayableReason(r)}, true
	}
	for _, x := range andRules(r) {
		if _, ok := replaySpec(x); !ok {
			return replayOut{State: replayUnreplayable, Reason: unreplayableReason(x), Metric: x.Def.Name}, true
		}
	}
	return replayOut{}, false
}

func replaySpec(r *rules.Rule) (relSeries, bool) {
	if rules.NoSeriesReason(r.Def.Name) != "" {
		return relSeries{}, false
	}
	if r.Def.Scope == rules.ScopeBroker {
		return relBroker, true
	}
	s, ok := relMetrics[r.Def.Name]
	return s, ok
}

// ruleReplays gives the replay of each rule asked for, by name: the one that is kept, the old one while a
// new one is made, "pending" when there is none. What is missing or older than replayKeep is
// queued, and the cluster makes them one at a time in the background.
func (c *Cluster) ruleReplays(thresholds []*rules.Rule, events []config.EventRule) map[string]replayOut {
	m := &c.replay
	now := c.clk.Now()
	out := make(map[string]replayOut, len(thresholds)+len(events))
	m.mu.Lock()
	defer m.mu.Unlock()
	ready := c.replayReady()
	ask := func(j replayJob) {
		d, have := m.done[j.key]
		if have {
			out[j.name] = d.out
		} else {
			out[j.name] = replayOut{State: replayPending}
		}
		if (have && now.Sub(d.at) < replayKeep && !now.Before(d.at)) || m.queued[j.key] || !ready {
			return
		}
		if m.queued == nil {
			m.queued = map[string]bool{}
		}
		m.queued[j.key] = true
		m.queue = append(m.queue, j)
	}
	for _, r := range thresholds {
		if blocked, ok := replayBlocked(r); ok {
			out[r.Name] = blocked
			continue
		}
		ask(thresholdJob(r))
	}
	for i := range events {
		ask(eventJob(&events[i]))
	}
	if ready && !m.running && len(m.queue) > 0 {
		// Refused while the cluster closes: nothing is started, and the next request after it is open asks again.
		m.running = c.background(c.replayWorker)
	}
	return out
}

// replayReady says that the replays can be made now: the cluster is open, and a simulated one that still plays its
// past holds only part of its series, so its replays wait for the end.
func (c *Cluster) replayReady() bool {
	return c.coll != nil && c.hist != nil && c.bgCtx != nil && c.bgCtx.Err() == nil && !c.replaying()
}

// replaying says that the cluster is a simulated one that has not caught up with the clock yet (sim_replay).
func (c *Cluster) replaying() bool {
	s, ok := c.clk.(*clock.Scaled)
	return ok && !s.CaughtUp()
}

// replayWorker makes the queued replays, one computation at a time, until nothing is left. The rules
// on events are made together: one read of the journal serves them all.
func (c *Cluster) replayWorker() {
	m := &c.replay
	for {
		m.mu.Lock()
		if len(m.queue) == 0 || c.bgCtx.Err() != nil {
			m.queue, m.queued, m.running = nil, nil, false
			m.mu.Unlock()
			return
		}
		jobs := []replayJob{m.queue[0]}
		m.queue = m.queue[1:]
		if jobs[0].event != nil {
			rest := m.queue[:0:0]
			for _, j := range m.queue {
				if j.event != nil {
					jobs = append(jobs, j)
				} else {
					rest = append(rest, j)
				}
			}
			m.queue = rest
		}
		m.mu.Unlock()

		ctx, cancel := context.WithTimeout(c.bgCtx, replayLimit())
		now := c.clk.Now()
		m.runs.Add(1)
		var got map[string]replayOut
		var err error
		if jobs[0].event != nil {
			got, err = c.replayEvents(ctx, jobs, now)
		} else {
			var out replayOut
			var ok bool
			if out, ok, err = c.replayThreshold(ctx, jobs[0].rule, now); ok {
				got = map[string]replayOut{jobs[0].key: out}
			}
		}
		cancel()
		failed := err != nil && c.bgCtx.Err() == nil // a stop of the cluster is not a failure to keep
		if failed {
			c.log.Warn("rules: a rule could not be replayed", "cluster", c.Cfg.ID, "rule", jobs[0].name, "err", err)
		}

		m.mu.Lock()
		for _, j := range jobs {
			delete(m.queued, j.key)
			out, ok := got[j.key]
			if failed {
				out, ok = replayOut{State: replayFailed, Reason: replayCause(err)}, true
			} else if err != nil {
				ok = false
			}
			if ok {
				if m.done == nil {
					m.done = map[string]replayDone{}
				}
				m.done[j.key] = replayDone{now, out, j.draft}
			}
		}
		m.mu.Unlock()
	}
}

// replaySpan is how far back a replay goes: the retention of the aggregates, 15 days by default.
func (c *Cluster) replaySpan() time.Duration {
	if span := c.Cfg.Retention.Aggregates; span > 0 {
		return span
	}
	return 15 * 24 * time.Hour
}

// replayCause is what the answer says of a computation that failed: "timeout" for one that ran out of
// time, the error otherwise, cut short.
func replayCause(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	msg := err.Error()
	if len(msg) > 200 {
		msg = msg[:200]
	}
	return msg
}

// replayRank is an object of a rule with how far it is from crossing at the last slice.
type replayRank struct {
	obj    relObject
	margin float64
	has    bool
}

// replayThreshold plays a threshold on the series of the slices of 5 minutes kept (retention.aggregates).
// It says false, and no replay, when there is no reading yet to know the objects of the rule.
func (c *Cluster) replayThreshold(ctx context.Context, r *rules.Rule, now time.Time) (replayOut, bool, error) {
	spec, ok := replaySpec(r)
	if !ok {
		return replayOut{State: replayUnreplayable, Reason: unreplayableReason(r)}, true, nil
	}
	snap := c.coll.Latest()
	if snap.Topology == nil {
		return replayOut{}, false, nil
	}
	src := &ruleSources{c: c, v: &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap}, now: now.UnixMilli()}
	if r.Def.Scope == rules.ScopeGroup {
		src.in = diag.Input{Lags: c.coll.Live().Lags}
	}
	if blocked, ok := replayBlocked(r); ok {
		return blocked, true, nil
	}
	if r.Vs == rules.VsPeers {
		return c.replayPeers(ctx, r, spec, src, now)
	}
	objects := src.relObjects(r)

	step := int64(collector.StepAgg)
	last := (now.Unix()/step)*step - step // the last slice that is over, as the live rules read it
	first := last - int64(c.replaySpan().Seconds())/step*step
	back := int64(3600)
	if r.Vs == "1d" {
		back = 86400
	}
	backSlots := int(back / step)

	out := replayOut{State: replayOK, Coarse: r.For < rules.ReplayStep}
	fine := replaysByTheMinute(r, spec)
	// Past 500 objects, the ones that are closest to crossing at the last slice.
	if len(objects) > replayMaxObjects {
		kept, err := c.replayClosest(ctx, r, spec, objects, last, step, back)
		if err != nil {
			return out, false, err
		}
		objects, out.Capped = kept, true
	}
	// The measures of the agents are a minute apart over the last 72 hours: the minutes are played, as the live rule
	// reads them, and the 5 minutes before are what is left to the older ones.
	var fineFirst int64
	if fine {
		fineFirst = max((now.Unix()-int64(c.coarseSpan().Seconds()))/step*step, first)
		last = min(last, fineFirst-step)
	}

	// What is read: from the oldest reference to the last slice, with the slice before the first for a rate.
	extra := 0
	if r.Relative() {
		extra = backSlots
	}
	if spec.rate {
		extra++
	}
	readFirst := first - int64(extra)*step
	slots := make([]int64, 0, int((last-readFirst)/step)+1)
	for t := readFirst; t <= last; t += step {
		slots = append(slots, t)
	}
	var times *relTimes
	if spec.rate {
		var err error
		if times, err = c.readTimes(ctx, slots); err != nil {
			return out, false, err
		}
	}
	points := make(map[string][]rules.Point, len(objects))
	for lo := 0; lo < len(objects); lo += replayBatch {
		chunk := objects[lo:min(lo+replayBatch, len(objects))]
		keys := make([]string, len(chunk))
		for i, o := range chunk {
			keys[i] = o.key
		}
		rows, err := c.coll.SlotValues(ctx, spec.kind, keys, slots)
		if err != nil {
			return out, false, err
		}
		for _, o := range chunk {
			if row := rows[o.key]; row != nil {
				points[o.object] = replayPoints(r, spec, row, times, extra, backSlots, readFirst, step)
			}
		}
	}
	if err := c.joinReplayAdded(ctx, r, src, points, readFirst, last, step); err != nil {
		return out, false, err
	}
	if fine {
		if err := c.addMinutes(ctx, r, spec, src, objects, points, fineFirst, now.Unix()/fineStep*fineStep-fineStep); err != nil {
			return out, false, err
		}
		out.FineFrom = fineFirst * 1000
		pace := time.Duration(fineStep) * time.Second
		return replayResult(withAlone(out, r, points, pace), rules.ReplayAt(r, points, pace), r), true, nil
	}
	return replayResult(withAlone(out, r, points, rules.ReplayStep), rules.Replay(r, points), r), true, nil
}

// fineStep is the step of the series of the agents kept for retention.coarse, in seconds.
const fineStep = int64(collector.StepCoarse)

// replaysByTheMinute says that a rule is played at a minute: it reads a measure of an agent, as itself and with no
// reference and no rate, and so for each of its added conditions (the other series are kept at 5 minutes).
func replaysByTheMinute(r *rules.Rule, spec relSeries) bool {
	if !(spec.kind == collector.KindBrokerMetric || spec.kind == collector.KindHostMetric) || spec.rate || r.Relative() {
		return false
	}
	for _, cr := range andRules(r) {
		cs, ok := replaySpec(cr)
		if !ok || !(cs.kind == collector.KindBrokerMetric || cs.kind == collector.KindHostMetric) || cs.rate || cr.Relative() {
			return false
		}
	}
	return true
}

// coarseSpan is how long the series of a minute are kept.
func (c *Cluster) coarseSpan() time.Duration {
	if span := c.Cfg.Retention.Coarse; span > 0 {
		return span
	}
	return 72 * time.Hour
}

// addMinutes adds to the points of a replay the minutes from fineFirst to last, read in the series of a minute (and
// those of the added conditions); the points of the slices of 5 minutes already read each stand for their five minutes,
// held, the way the replay at 5 minutes holds them.
func (c *Cluster) addMinutes(ctx context.Context, r *rules.Rule, spec relSeries, src *ruleSources, objects []relObject, points map[string][]rules.Point, fineFirst, last int64) error {
	var slots []int64
	for t := fineFirst; t <= last; t += fineStep {
		slots = append(slots, t)
	}
	minutes := make(map[string][]rules.Point, len(objects))
	for lo := 0; lo < len(objects); lo += replayBatch {
		chunk := objects[lo:min(lo+replayBatch, len(objects))]
		keys := make([]string, len(chunk))
		for i, o := range chunk {
			keys[i] = o.key
		}
		rows, err := c.coll.SlotValuesAt(ctx, spec.kind, keys, collector.StepCoarse, slots)
		if err != nil {
			return err
		}
		for _, o := range chunk {
			if row := rows[o.key]; row != nil {
				minutes[o.object] = replayPoints(r, spec, row, nil, 0, 0, fineFirst, fineStep)
			}
		}
	}
	if err := c.joinReplayAdded(ctx, r, src, minutes, fineFirst, last, fineStep); err != nil {
		return err
	}
	for _, pts := range points {
		for i := range pts {
			// To the first minute read, never over it: a minute with no measure stays without one.
			pts[i].Hold = min(rules.ReplayStep.Milliseconds(), max(fineFirst*1000-pts[i].At, 0)) / (fineStep * 1000)
		}
	}
	for name, pts := range minutes {
		points[name] = append(points[name], pts...)
	}
	return nil
}

// replayPoints turns the measures of a series (a slice each, from readFirst) into the points of the
// slices from `extra` on, the slices before them being what the reference and the rate look back to;
// times says when each slice was last sampled (nil for a series that is not a rate).
func replayPoints(r *rules.Rule, spec relSeries, row []int64, times *relTimes, extra, backSlots int, readFirst, step int64) []rules.Point {
	var pts []rules.Point
	var tmp, tmpAt [4]int64
	for i := extra; i < len(row); i++ {
		idx := [4]int{i, -1, -1, -1}
		switch {
		case spec.rate:
			idx[1] = i - 1
			if r.Relative() {
				idx[2], idx[3] = i-backSlots, i-backSlots-1
			}
		case r.Relative():
			idx[1] = i - backSlots
		}
		n := 2
		if spec.rate {
			n = 4
		}
		for k, j := range idx {
			tmp[k], tmpAt[k] = series.Missing, series.Missing
			if j >= 0 {
				tmp[k] = row[j]
				if times != nil {
					tmpAt[k] = times.at[j]
				}
			}
		}
		var tt *relTimes
		if times != nil {
			tt = &relTimes{at: tmpAt[:n]}
		}
		p := pairOf(spec, tmp[:n], tt)
		if !p.hasValue {
			continue
		}
		// The date is that of the end of the slice: the earliest at which the live rule reads it.
		pt := rules.Point{At: (readFirst + int64(i)*step + step) * 1000, Value: p.value}
		if r.Relative() && p.hasRef {
			pt.Ref, pt.HasRef = p.ref, true
		}
		pts = append(pts, pt)
	}
	return pts
}

// replayClosest keeps the replayMaxObjects objects of a rule that are the closest to crossing, or
// already over, at the last slice; those with no measure there come last.
func (c *Cluster) replayClosest(ctx context.Context, r *rules.Rule, spec relSeries, objects []relObject, last, step, back int64) ([]relObject, error) {
	slots := []int64{last, last - back}
	if spec.rate {
		slots = []int64{last, last - step, last - back, last - back - step}
	}
	var times *relTimes
	if spec.rate {
		var err error
		if times, err = c.readTimes(ctx, slots); err != nil {
			return nil, err
		}
	}
	ranks := make([]replayRank, 0, len(objects))
	for lo := 0; lo < len(objects); lo += replayBatch {
		chunk := objects[lo:min(lo+replayBatch, len(objects))]
		keys := make([]string, len(chunk))
		for i, o := range chunk {
			keys[i] = o.key
		}
		rows, err := c.coll.SlotValues(ctx, spec.kind, keys, slots)
		if err != nil {
			return nil, err
		}
		for _, o := range chunk {
			rk := replayRank{obj: o}
			if p := pairOf(spec, rows[o.key], times); p.hasValue {
				x, ok := p.value, true
				if r.Relative() {
					var ref *float64
					if p.hasRef {
						ref = &p.ref
					}
					x, ok = r.Change(p.value, ref)
				}
				if ok {
					rk.has = true
					rk.margin = x - r.Value // watching for a fall: the nearer to the threshold, the smaller
					if r.Op == ">" || r.Op == ">=" {
						rk.margin = r.Value - x
					}
				}
			}
			ranks = append(ranks, rk)
		}
	}
	slices.SortFunc(ranks, func(a, b replayRank) int {
		if a.has != b.has {
			if a.has {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(a.margin, b.margin), cmp.Compare(a.obj.object, b.obj.object))
	})
	kept := make([]relObject, 0, replayMaxObjects)
	for _, rk := range ranks[:replayMaxObjects] {
		kept = append(kept, rk.obj)
	}
	return kept, nil
}

// replayResult turns the episodes of a replay into the answer: the latest replayMaxItems, newest first.
func replayResult(out replayOut, rep rules.Replayed, r *rules.Rule) replayOut {
	out.Count, out.TotalMs, out.From, out.To = rep.Count, rep.Total, rep.From, rep.To
	if t := rep.Top; t != nil && r != nil {
		top := &topOut{Object: t.Object, Unit: r.Def.Unit, Points: make([][2]float64, len(t.Points)), Episodes: make([]topSpanOut, len(t.Spans))}
		if t.Relative {
			top.Unit = "%"
		}
		for i, p := range t.Points {
			top.Points[i] = [2]float64{float64(p.At), p.Value}
		}
		for i, sp := range t.Spans {
			top.Episodes[i] = topSpanOut{Start: sp.Start, End: sp.End, Open: sp.Open}
		}
		out.Top = top
	}
	for i := len(rep.Episodes) - 1; i >= 0 && len(out.Episodes) < replayMaxItems; i-- {
		e := rep.Episodes[i]
		worst := e.Worst
		ep := episodeOut{Start: e.Start, DurationMs: e.Duration, Objects: e.Objects, Top: e.Top, Worst: &worst}
		if !e.Open {
			end := e.End
			ep.End = &end
		}
		out.Episodes = append(out.Episodes, ep)
	}
	return out
}

// replayBatchOf is the events of a rule on events that one notification would have told.
type replayBatchOf struct {
	start, last int64
	n           int
	subjects    map[string]int
}

// replayEvents counts, for each rule on events, the notifications it would have sent over the journal
// that is kept: the events it watches grouped as the follower of the journal groups them, a window
// of eventWindow opened by the first of them. It reads the journal, not what was notified: a rule
// added yesterday has notified nothing before.
func (c *Cluster) replayEvents(ctx context.Context, jobs []replayJob, now time.Time) (map[string]replayOut, error) {
	// The window is the one the thresholds are replayed over (the retention of the aggregates, 15 days by
	// default), which is what the screens show: the journal kept can be much longer, and is not read whole
	// every half hour.
	from := max(c.hist.JournalStart(), now.Add(-c.replaySpan()).UnixMilli())
	type tally struct {
		cur   *replayBatchOf
		done  []replayBatchOf
		total int64
	}
	tallies := make([]tally, len(jobs))
	window := eventWindow.Milliseconds()
	cur := store.EventCursor{TS: from - 1}
	for {
		fw, err := c.hist.EventsAfter(ctx, cur, eventPage)
		if err != nil {
			return nil, err
		}
		for _, ev := range fw.Events {
			cur = store.EventCursor{TS: ev.TsHi, ID: ev.ID}
			for i, j := range jobs {
				if !j.event.Matches(c.Cfg.ID, ev.Type, ev.Subject) {
					continue
				}
				t := &tallies[i]
				if t.cur != nil && ev.TsHi >= t.cur.start+window {
					t.done = append(t.done, *t.cur)
					t.cur = nil
				}
				if t.cur == nil {
					t.cur = &replayBatchOf{start: ev.TsHi, subjects: map[string]int{}}
				}
				t.cur.last = ev.TsHi
				t.cur.n++
				t.cur.subjects[ev.Subject]++
			}
		}
		if len(fw.Events) < eventPage {
			break
		}
	}
	res := make(map[string]replayOut, len(jobs))
	for i, j := range jobs {
		t := tallies[i]
		if t.cur != nil {
			t.done = append(t.done, *t.cur)
		}
		out := replayOut{State: replayOK, From: from, To: now.UnixMilli(), Count: len(t.done)}
		for k := len(t.done) - 1; k >= 0; k-- {
			b := t.done[k]
			out.TotalMs += b.last - b.start
			if len(out.Episodes) < replayMaxItems {
				end := b.last
				out.Episodes = append(out.Episodes, episodeOut{Start: b.start, End: &end, DurationMs: b.last - b.start, Objects: len(b.subjects), Top: topSubject(b.subjects), Events: b.n})
			}
		}
		res[j.key] = out
	}
	return res, nil
}

// topSubject is the subject that came the most, the first by name on a tie.
func topSubject(subjects map[string]int) string {
	best, n := "", 0
	for s, k := range subjects {
		if k > n || k == n && s < best {
			best, n = s, k
		}
	}
	return best
}
