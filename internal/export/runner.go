package export

import (
	"context"
	"log/slog"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
)

// FrameSource builds the frames of the clusters.
type FrameSource interface {
	// ExportFrames gives the frame of each cluster that has a reading, with at
	// most maxSeries series. It reads what the collection already holds. A cluster
	// that was never read gives the frame of its problems (see Unread) when the
	// collection failed, and is left out before it first tried.
	ExportFrames(ctx context.Context, maxSeries int) []Frame
}

// SinkStats is the state of one target.
type SinkStats struct {
	Name string
	// LastSuccess is when the last period went through, zero before.
	LastSuccess time.Time
	// Errors counts the periods that failed, ConsecutiveErrors those since the
	// last success. LastErrorKind says what failed, in a word that holds no
	// secret and no URL.
	Errors            int64
	ConsecutiveErrors int64
	LastErrorKind     string
	// PeriodsSent counts the periods that went through, PeriodsSkipped those
	// that were not offered because the target was still busy with the last.
	PeriodsSent    int64
	PeriodsSkipped int64
	// Busy says that a period is held for the target, in its slot or on the
	// wire: the next one is skipped until it ends.
	Busy bool
	// SeriesSent counts the series of the periods that went through,
	// SeriesDropped those that the cap cut from the periods offered.
	SeriesSent    int64
	SeriesDropped int64
	// FramesUnchanged counts the frames not sent because their date is that of
	// the last frame of the cluster that went through to the target: the
	// collection has not moved, and the same point again is refused by some
	// targets.
	FramesUnchanged int64
	// EventsSent counts the events that went through to the target. EventsSkipped
	// counts those that retention removed before they could be sent, a gap of
	// unknown size for one. EventsRejected counts those that the target refused
	// for good and that were given up, so that they do not hold back the ones
	// that follow. EventErrors counts the sends of events that failed and the
	// reads of the sources that failed on the way.
	EventsSent     int64
	EventsSkipped  int64
	EventsRejected int64
	EventErrors    int64
	// Counters are the figures of the sink itself, when it counts them (Counter),
	// nil otherwise.
	Counters map[string]int64
}

// ClusterStats is what the last period held of a cluster.
type ClusterStats struct {
	Cluster string
	Series  int
	Dropped int
	Cut     Level
}

// capWarnEvery bounds how often a cluster whose series are cut is told in the log.
const capWarnEvery = time.Hour

// stopGrace is how long a stop waits for the sends in progress, which end with
// the context.
var stopGrace = 5 * time.Second

// Runner sends the frames of the clusters to the targets, once per period. It
// never holds back the collection or the screens: a target gets a period only
// when it is done with the last one, a period it cannot take is skipped and
// counted, and nothing queues behind a slow target. Frames are not even built
// when every target is busy.
type Runner struct {
	cfg   config.Export
	src   FrameSource
	clk   clock.Clock
	log   *slog.Logger
	sinks []*target

	// events and cursors send the events as well, when set.
	events  EventSource
	cursors CursorStore

	mu       sync.Mutex
	clusters []ClusterStats
	capped   map[string]capNote
}

// capNote remembers what the log said of a cluster whose series are cut.
type capNote struct {
	cut Level
	at  time.Time
}

// target is a sink with its slot of one period and its state. busy is set from
// the moment a period is offered until its send ends, so that at most one period
// is held for a target, in the slot or on the wire.
type target struct {
	sink Sink
	slot chan []Frame
	busy atomic.Bool

	// cursors are the places of the target in the streams of events, kept in
	// memory once read: only the goroutine of its events touches them.
	cursors map[string]Cursor
	// sentAt is the date of the last frame of each cluster that went through to
	// the target, and sentProblems the problems it carried (see problemKey): only
	// the goroutine of its periods touches them.
	sentAt       map[string]time.Time
	sentProblems map[string]string

	mu      sync.Mutex
	stats   SinkStats
	failing string // the kind of the failure the log last told, empty when it went through
	// eventFailing is the same for the events, by stream.
	eventFailing map[string]string
	// rejectTold is when the log last told of events that the target refused.
	rejectTold time.Time
}

// NewRunner sends to the sinks every cfg.Interval.
func NewRunner(cfg config.Export, src FrameSource, clk clock.Clock, log *slog.Logger, sinks ...Sink) *Runner {
	r := &Runner{cfg: cfg, src: src, clk: clk, log: log.With("component", "export"), capped: map[string]capNote{}}
	for _, s := range sinks {
		r.sinks = append(r.sinks, &target{sink: s, slot: make(chan []Frame, 1), stats: SinkStats{Name: s.Name()},
			cursors: map[string]Cursor{}, sentAt: map[string]time.Time{}, sentProblems: map[string]string{}, eventFailing: map[string]string{}})
	}
	return r
}

// FromConfig makes the runner of the export section, nil without one: nothing
// is built, started or connected.
func FromConfig(cfg *config.Export, src FrameSource, clk clock.Clock, log *slog.Logger) (*Runner, error) {
	if cfg == nil {
		return nil, nil
	}
	sinks, err := Sinks(cfg, log)
	if err != nil {
		return nil, err
	}
	return NewRunner(*cfg, src, clk, log, sinks...), nil
}

// Run sends until ctx ends.
func (r *Runner) Run(ctx context.Context) {
	if len(r.sinks) == 0 {
		r.log.Info("no target to send to")
		return
	}
	r.log.Info("sending", "interval", r.cfg.Interval, "max_series", r.cfg.MaxSeries, "targets", len(r.sinks), "events", r.events != nil)
	var wg sync.WaitGroup
	for _, t := range r.sinks {
		wg.Go(func() { r.work(ctx, t) })
		if r.events != nil {
			wg.Go(func() { r.sendEvents(ctx, t) })
		}
	}
	defer func() {
		done := make(chan struct{})
		go func() { wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(stopGrace):
			r.log.Warn("a target is still sending: left behind", "grace", stopGrace)
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.clk.After(r.cfg.Interval):
			r.tick(ctx)
		}
	}
}

// tick offers a period to every target that is free, and counts the skipped for
// the others.
func (r *Runner) tick(ctx context.Context) {
	var free []*target
	for _, t := range r.sinks {
		if t.busy.CompareAndSwap(false, true) {
			free = append(free, t)
			continue
		}
		t.mu.Lock()
		t.stats.PeriodsSkipped++
		t.mu.Unlock()
	}
	if len(free) == 0 {
		return
	}
	frames := r.frames(ctx)
	if len(frames) == 0 {
		for _, t := range free {
			t.busy.Store(false)
		}
		return
	}
	dropped := 0
	for _, f := range frames {
		dropped += f.Dropped
	}
	for _, t := range free {
		t.mu.Lock()
		t.stats.SeriesDropped += int64(dropped)
		t.mu.Unlock()
		t.slot <- frames // the slot is empty: busy was false
	}
}

// frames builds the frames of the period; a fault in the building stays here.
func (r *Runner) frames(ctx context.Context) (frames []Frame) {
	defer func() {
		if p := recover(); p != nil {
			r.log.Error("the frames could not be built", "panic", p)
			frames = nil
		}
	}()
	frames = r.src.ExportFrames(ctx, r.cfg.MaxSeries)
	stats := make([]ClusterStats, 0, len(frames))
	for i := range frames {
		f := &frames[i]
		f.Period = r.cfg.Interval
		stats = append(stats, ClusterStats{Cluster: f.Cluster, Series: f.Series, Dropped: f.Dropped, Cut: f.Cut})
		r.warnCut(f)
	}
	r.mu.Lock()
	r.clusters = stats
	r.mu.Unlock()
	return frames
}

// warnCut tells the log that the cap cut the series of a cluster: once when it
// starts or when the level that does not fit changes, then at most every hour.
func (r *Runner) warnCut(f *Frame) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if f.Cut == "" {
		delete(r.capped, f.Cluster)
		return
	}
	now := r.clk.Now()
	if n, told := r.capped[f.Cluster]; told && n.cut == f.Cut && now.Sub(n.at) < capWarnEvery {
		return
	}
	r.capped[f.Cluster] = capNote{cut: f.Cut, at: now}
	r.log.Warn("series cut by the cap", "cluster", f.Cluster, "max_series", r.cfg.MaxSeries, "kept", f.Series, "dropped", f.Dropped, "cut_level", string(f.Cut))
}

// work sends the periods of one target, one at a time.
func (r *Runner) work(ctx context.Context, t *target) {
	for {
		select {
		case <-ctx.Done():
			return
		case frames := <-t.slot:
			r.send(ctx, t, frames)
			t.busy.Store(false)
		}
	}
}

// moved leaves out the frames of the clusters whose reading has not moved since
// the last frame that went through to the target, and counts them. A collection
// that stalls repeats its date, and a target that keeps one point per series and
// timestamp (a time series data stream) answers 409 to the same point, then, past
// its window, 400. A frame with no date is always kept.
//
// What is old is not repeated, but what is current still leaves: when the
// collection fails, or the problems open are not those last sent, the frame is
// replaced by its cluster level stamped now, which no earlier point shares. It is
// how a cluster that cannot be read says so for as long as it lasts.
func (t *target) moved(frames []Frame, now time.Time) []Frame {
	kept := make([]Frame, 0, len(frames))
	skipped := 0
	for i := range frames {
		f := &frames[i]
		last, sent := t.sentAt[f.Cluster]
		switch {
		case !sent || f.Light || f.At.IsZero() || !f.At.Equal(last):
			kept = append(kept, *f)
		case f.Failing || problemKey(f) != t.sentProblems[f.Cluster]:
			kept = append(kept, f.clusterLevel(now))
		default:
			skipped++
		}
	}
	if skipped > 0 {
		t.mu.Lock()
		t.stats.FramesUnchanged += int64(skipped)
		t.mu.Unlock()
	}
	return kept
}

// problemKey is what tells that the problems open are not the ones last sent: the
// identity, the severity and the size of each.
func problemKey(f *Frame) string {
	keys := make([]string, len(f.Problems))
	for i := range f.Problems {
		p := &f.Problems[i]
		keys[i] = p.ID + "|" + p.Severity + "|" + strconv.Itoa(p.Total)
	}
	slices.Sort(keys)
	return strings.Join(keys, "\n")
}

// send gives a period to its sink, which has one period to take it.
func (r *Runner) send(ctx context.Context, t *target, frames []Frame) {
	if frames = t.moved(frames, r.clk.Now()); len(frames) == 0 {
		return
	}
	sctx, cancel := context.WithTimeout(ctx, r.cfg.Interval)
	defer cancel()
	err := r.guarded(t, func() error { return t.sink.SendMetrics(sctx, frames) })
	if ctx.Err() != nil { // a stop, not a failure of the target
		return
	}
	series := 0
	for _, f := range frames {
		series += f.Series
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if err == nil {
		for i := range frames {
			f := &frames[i]
			if !f.Light { // the date of a reading, not the stamp of a cluster level
				t.sentAt[f.Cluster] = f.At
			}
			t.sentProblems[f.Cluster] = problemKey(f)
		}
		recovered := t.stats.ConsecutiveErrors
		t.stats.LastSuccess = r.clk.Now()
		t.stats.PeriodsSent++
		t.stats.SeriesSent += int64(series)
		t.stats.ConsecutiveErrors, t.stats.LastErrorKind, t.failing = 0, "", ""
		if recovered > 0 {
			r.log.Info("target back", "target", t.stats.Name, "failed_periods", recovered)
		}
		return
	}
	kind := KindOf(err)
	t.stats.Errors++
	t.stats.ConsecutiveErrors++
	t.stats.LastErrorKind = kind
	// Told when it starts and when it changes: a target down is not a line a minute.
	if t.failing != kind {
		t.failing = kind
		r.log.Warn("send failed", "target", t.stats.Name, "kind", kind, "detail", detailOf(err))
	}
}

// guarded runs a send and turns a fault of the sink into an error.
func (r *Runner) guarded(t *target, send func() error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			r.log.Error("target broke", "target", t.stats.Name, "panic", p, "stack", string(debug.Stack()))
			err = &Error{Kind: KindPanic}
		}
	}()
	return send()
}

// Stats gives the state of each target and what the last period held of each
// cluster.
func (r *Runner) Stats() ([]SinkStats, []ClusterStats) {
	sinks := make([]SinkStats, 0, len(r.sinks))
	for _, t := range r.sinks {
		t.mu.Lock()
		s := t.stats
		t.mu.Unlock()
		s.Busy = t.busy.Load()
		if c, ok := t.sink.(Counter); ok {
			s.Counters = c.Counters()
		}
		sinks = append(sinks, s)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return sinks, append([]ClusterStats(nil), r.clusters...)
}
