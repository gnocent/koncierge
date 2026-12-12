package export

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
)

// memSink keeps what it is given, in memory.
type memSink struct {
	name string

	mu     sync.Mutex
	frames [][]Frame
	// fail is returned by the sends when set.
	fail error
	// block holds a send until it is closed, whatever the context says.
	block chan struct{}
	// wait holds a send until the context ends, as a sink that is well behaved.
	wait bool
}

func (m *memSink) Name() string { return m.name }

func (m *memSink) SendMetrics(ctx context.Context, frames []Frame) error {
	m.mu.Lock()
	m.frames = append(m.frames, frames)
	fail, block, wait := m.fail, m.block, m.wait
	m.mu.Unlock()
	if block != nil {
		<-block
	}
	if wait {
		<-ctx.Done()
		return ctx.Err()
	}
	return fail
}

func (m *memSink) SendEvents(context.Context, []Event) error { return nil }
func (m *memSink) Check(context.Context) error               { return nil }

func (m *memSink) sent() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.frames)
}

func (m *memSink) set(f func(*memSink)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f(m)
}

// source gives the same frames each time, and counts the times it is asked.
type fakeSource struct {
	calls  atomic.Int64
	frames func() []Frame
}

func (s *fakeSource) ExportFrames(_ context.Context, maxSeries int) []Frame {
	s.calls.Add(1)
	return s.frames()
}

func oneFrame() []Frame {
	return []Frame{{Cluster: "prod", Series: 10, Dropped: 2}}
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func testConfig() config.Export {
	return config.Export{Interval: time.Minute, MaxSeries: 100}
}

// eventually waits for a condition that a worker of the runner brings about.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("still waiting: %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

func statsOf(r *Runner, name string) SinkStats {
	sinks, _ := r.Stats()
	for _, s := range sinks {
		if s.Name == name {
			return s
		}
	}
	return SinkStats{}
}

func idle(r *Runner) bool {
	for _, t := range r.sinks {
		if t.busy.Load() {
			return false
		}
	}
	return true
}

func TestEverySinkGetsThePeriod(t *testing.T) {
	a, b := &memSink{name: "a"}, &memSink{name: "b"}
	src := &fakeSource{frames: oneFrame}
	r := NewRunner(testConfig(), src, clock.NewManual(at0), quiet(), a, b)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, t := range r.sinks {
		go r.work(ctx, t)
	}
	r.tick(ctx)
	eventually(t, "both sent", func() bool { return a.sent() == 1 && b.sent() == 1 && idle(r) })
	if got := a.frames[0]; len(got) != 1 || got[0].Period != time.Minute {
		t.Errorf("frames: %+v", got)
	}
	for _, name := range []string{"a", "b"} {
		s := statsOf(r, name)
		if s.PeriodsSent != 1 || s.SeriesSent != 10 || s.SeriesDropped != 2 || s.PeriodsSkipped != 0 || s.Errors != 0 || s.LastSuccess.IsZero() {
			t.Errorf("%s: %+v", name, s)
		}
	}
	sinks, clusters := r.Stats()
	if len(sinks) != 2 || len(clusters) != 1 || clusters[0] != (ClusterStats{Cluster: "prod", Series: 10, Dropped: 2}) {
		t.Errorf("stats: %+v %+v", sinks, clusters)
	}
}

// A target that does not answer is skipped and counted, never queued: the
// frames are not even built for it, and the others go on.
func TestABlockedTargetIsSkippedAndTheOthersGoOn(t *testing.T) {
	stuck := &memSink{name: "stuck", block: make(chan struct{})}
	healthy := &memSink{name: "healthy"}
	src := &fakeSource{frames: oneFrame}
	r := NewRunner(testConfig(), src, clock.NewManual(at0), quiet(), stuck, healthy)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer close(stuck.block)
	for _, t := range r.sinks {
		go r.work(ctx, t)
	}
	const periods = 50
	for i := 1; i <= periods; i++ {
		r.tick(ctx)
		// The healthy sink is done with a period before the next one comes.
		eventually(t, "healthy sent", func() bool { return statsOf(r, "healthy").PeriodsSent == int64(i) && !r.sinks[1].busy.Load() })
	}
	if s := statsOf(r, "stuck"); s.PeriodsSkipped != periods-1 || s.PeriodsSent != 0 || s.Errors != 0 {
		t.Errorf("stuck: %+v", s)
	}
	if s := statsOf(r, "healthy"); s.PeriodsSkipped != 0 || s.PeriodsSent != periods {
		t.Errorf("healthy: %+v", s)
	}
	if stuck.sent() != 1 || len(r.sinks[0].slot) != 0 {
		t.Errorf("the stuck target was given %d periods and holds %d in its slot", stuck.sent(), len(r.sinks[0].slot))
	}

	// Nobody free: nothing is built.
	healthy2 := r.sinks[1]
	healthy2.busy.Store(true)
	before := src.calls.Load()
	r.tick(ctx)
	if src.calls.Load() != before {
		t.Error("the frames were built with no target free")
	}
	healthy2.busy.Store(false)
}

// The memory of a runner whose targets are slow or stuck is that of one period
// per target, not of the periods that went by.
func TestMemoryStaysBoundedWhenATargetIsStuck(t *testing.T) {
	big := func() []Frame { return []Frame{{Cluster: "prod", Positions: make([]Position, 100_000)}} }
	frameBytes := uint64(100_000 * 56)
	stuck := &memSink{name: "stuck", block: make(chan struct{})}
	healthy := &memSink{name: "healthy"}
	r := NewRunner(testConfig(), &fakeSource{frames: big}, clock.NewManual(at0), quiet(), stuck, healthy)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer close(stuck.block)
	for _, t := range r.sinks {
		go r.work(ctx, t)
	}
	heap := func() uint64 {
		runtime.GC()
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		return ms.HeapAlloc
	}
	r.tick(ctx)
	eventually(t, "first sent", func() bool { return statsOf(r, "healthy").PeriodsSent == 1 && !r.sinks[1].busy.Load() })
	base := heap()
	healthy.set(func(m *memSink) { m.frames = nil }) // the sink in memory keeps what it is given
	for i := 2; i <= 40; i++ {
		r.tick(ctx)
		eventually(t, "healthy sent", func() bool { return statsOf(r, "healthy").PeriodsSent == int64(i) && !r.sinks[1].busy.Load() })
		healthy.set(func(m *memSink) { m.frames = nil })
	}
	if grown := int64(heap()) - int64(base); grown > int64(3*frameBytes) {
		t.Errorf("the heap grew by %d bytes over 39 periods, a period weighs %d", grown, frameBytes)
	}
}

func TestErrorsAreCountedByKindAndNeverTellTheAddress(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	sink := &memSink{name: "otlp"}
	r := NewRunner(testConfig(), &fakeSource{frames: oneFrame}, clock.NewManual(at0), log, sink)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.work(ctx, r.sinks[0])
	round := func(err error) SinkStats {
		t.Helper()
		sink.set(func(m *memSink) { m.fail = err })
		n := statsOf(r, "otlp")
		r.tick(ctx)
		eventually(t, "sent", func() bool {
			s := statsOf(r, "otlp")
			return s.PeriodsSent+s.Errors == n.PeriodsSent+n.Errors+1 && idle(r)
		})
		return statsOf(r, "otlp")
	}

	secret := "https://user:hunter2@collector:4318/v1/metrics?token=hunter2"
	dial := &url.Error{Op: "Post", URL: secret, Err: &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}}
	s := round(dial)
	if s.Errors != 1 || s.ConsecutiveErrors != 1 || s.LastErrorKind != KindConnect || !s.LastSuccess.IsZero() {
		t.Errorf("a refused connection: %+v", s)
	}
	s = round(fmt.Errorf("again: %w", dial))
	if s.Errors != 2 || s.ConsecutiveErrors != 2 {
		t.Errorf("twice: %+v", s)
	}
	s = round(&Error{Kind: "http_429", Detail: "the target asks to slow down"})
	if s.ConsecutiveErrors != 3 || s.LastErrorKind != "http_429" {
		t.Errorf("a status: %+v", s)
	}
	s = round(nil)
	if s.ConsecutiveErrors != 0 || s.LastErrorKind != "" || s.Errors != 3 || s.PeriodsSent != 1 || s.LastSuccess.IsZero() {
		t.Errorf("back: %+v", s)
	}
	text := logs.String()
	if strings.Contains(text, "hunter2") || strings.Contains(text, "collector:4318") {
		t.Errorf("the log tells the address or a secret:\n%s", text)
	}
	// Told when it starts and when it changes, not at each period; and when it ends.
	if n := strings.Count(text, "send failed"); n != 2 {
		t.Errorf("%d lines for 3 failures of 2 kinds:\n%s", n, text)
	}
	if !strings.Contains(text, "target back") {
		t.Errorf("the end of the failures is not told:\n%s", text)
	}
}

func TestAFaultInASinkStaysThere(t *testing.T) {
	sink := &panicSink{memSink{name: "x"}}
	r := NewRunner(testConfig(), &fakeSource{frames: oneFrame}, clock.NewManual(at0), quiet(), sink)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.work(ctx, r.sinks[0])
	r.tick(ctx)
	eventually(t, "failed", func() bool { return statsOf(r, "x").Errors == 1 && idle(r) })
	if s := statsOf(r, "x"); s.LastErrorKind != KindPanic {
		t.Errorf("%+v", s)
	}
}

type panicSink struct{ memSink }

func (*panicSink) SendMetrics(context.Context, []Frame) error { panic("boom") }

// A send has one period: past it the context ends, and a sink that listens
// gives up and the target is free again.
func TestASendHasOnePeriod(t *testing.T) {
	sink := &memSink{name: "slow", wait: true}
	cfg := testConfig()
	cfg.Interval = 50 * time.Millisecond
	r := NewRunner(cfg, &fakeSource{frames: oneFrame}, clock.NewManual(at0), quiet(), sink)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.work(ctx, r.sinks[0])
	r.tick(ctx)
	eventually(t, "timed out", func() bool { return statsOf(r, "slow").Errors == 1 && idle(r) })
	if s := statsOf(r, "slow"); s.LastErrorKind != KindTimeout {
		t.Errorf("%+v", s)
	}
}

func TestRunTicksEveryPeriod(t *testing.T) {
	clk := clock.NewManual(at0)
	sink := &memSink{name: "mem"}
	r := NewRunner(testConfig(), &fakeSource{frames: oneFrame}, clk, quiet(), sink)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	for i := 1; i <= 3; i++ {
		clk.BlockUntil(1)
		clk.Advance(time.Minute)
		eventually(t, "sent", func() bool { return sink.sent() == i && idle(r) })
	}
	if s := statsOf(r, "mem"); s.PeriodsSent != 3 || !s.LastSuccess.Equal(at0.Add(3*time.Minute)) {
		t.Errorf("%+v", s)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run does not end with its context")
	}
}

// A stop does not wait for ever for a target that listens to nothing.
func TestRunEndsWhileATargetIsStuck(t *testing.T) {
	defer func(g time.Duration) { stopGrace = g }(stopGrace)
	stopGrace = 50 * time.Millisecond
	clk := clock.NewManual(at0)
	sink := &memSink{name: "stuck", block: make(chan struct{})}
	defer close(sink.block)
	r := NewRunner(testConfig(), &fakeSource{frames: oneFrame}, clk, quiet(), sink)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	clk.BlockUntil(1)
	clk.Advance(time.Minute)
	eventually(t, "sending", func() bool { return sink.sent() == 1 })
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run does not end")
	}
}

func TestNoSectionNoRunner(t *testing.T) {
	r, err := FromConfig(nil, &fakeSource{frames: oneFrame}, clock.NewManual(at0), quiet())
	if r != nil || err != nil {
		t.Fatalf("without the section: %v, %v", r, err)
	}
	cfg := testConfig()
	cfg.OTLP = &config.ExportOTLP{URL: "http://collector:4318"}
	if r, err = FromConfig(&cfg, &fakeSource{frames: oneFrame}, clock.NewManual(at0), quiet()); r == nil || err != nil {
		t.Fatalf("with the section: %v, %v", r, err)
	}
	// The section makes its sink and nothing more: it connects at the first period.
	if len(r.sinks) != 1 || r.sinks[0].sink.Name() != "otlp" {
		t.Errorf("sinks of an otlp section: %+v", r.sinks)
	}
	// A runner with no sink ends at once and calls nothing.
	src := &fakeSource{frames: oneFrame}
	r = NewRunner(testConfig(), src, clock.NewManual(at0), quiet())
	r.Run(context.Background())
	if src.calls.Load() != 0 {
		t.Error("a runner with no sink built frames")
	}
}

func TestTheCapIsToldOnceThenEveryHour(t *testing.T) {
	var logs bytes.Buffer
	clk := clock.NewManual(at0)
	cut := Level(LevelPartition)
	src := &fakeSource{frames: func() []Frame {
		return []Frame{{Cluster: "prod", Series: 90, Dropped: 10, Cut: cut}}
	}}
	sink := &memSink{name: "mem"}
	r := NewRunner(testConfig(), src, clk, slog.New(slog.NewTextHandler(&logs, nil)), sink)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.work(ctx, r.sinks[0])
	told := func() int { return strings.Count(logs.String(), "series cut by the cap") }
	tick := func() {
		n := sink.sent()
		r.tick(ctx)
		eventually(t, "sent", func() bool { return sink.sent() == n+1 && idle(r) })
	}
	for range 5 {
		tick()
		clk.Advance(time.Minute)
	}
	if told() != 1 {
		t.Errorf("told %d times in 5 periods:\n%s", told(), logs.String())
	}
	clk.Advance(time.Hour)
	tick()
	if told() != 2 {
		t.Errorf("not told again after an hour:\n%s", logs.String())
	}
	cut = LevelPosition // another level does not fit
	tick()
	if told() != 3 {
		t.Errorf("not told when the level changes:\n%s", logs.String())
	}
	cut = ""
	tick()
	cut = LevelPosition // back after a time with no cut
	tick()
	if told() != 4 {
		t.Errorf("not told when the cut comes back:\n%s", logs.String())
	}
	if !strings.Contains(logs.String(), "cluster=prod") || !strings.Contains(logs.String(), "dropped=10") {
		t.Errorf("the line does not say what was cut:\n%s", logs.String())
	}
}

// A collection that stalls repeats the date of its reading: the frame is not sent
// again to a target that already has it, and the other clusters go on. A send that
// failed does not count as sent, and a frame with no date is always sent.
func TestAFrameWhoseReadingHasNotMovedIsNotSentAgain(t *testing.T) {
	var mu sync.Mutex
	prod, test := at0, at0
	src := &fakeSource{frames: func() []Frame {
		mu.Lock()
		defer mu.Unlock()
		return []Frame{{Cluster: "prod", At: prod, Series: 10}, {Cluster: "test", At: test, Series: 5}}
	}}
	move := func(atProd, atTest time.Time) {
		mu.Lock()
		defer mu.Unlock()
		prod, test = atProd, atTest
	}
	sink := &memSink{name: "mem"}
	r := NewRunner(testConfig(), src, clock.NewManual(at0), quiet(), sink)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.work(ctx, r.sinks[0])
	round := func() {
		t.Helper()
		r.tick(ctx)
		eventually(t, "the period was handled", func() bool { return idle(r) })
	}
	lastClusters := func() []string {
		sink.mu.Lock()
		defer sink.mu.Unlock()
		var names []string
		for _, f := range sink.frames[len(sink.frames)-1] {
			names = append(names, f.Cluster)
		}
		return names
	}

	round()
	if sink.sent() != 1 || len(lastClusters()) != 2 {
		t.Fatalf("first period: %d sends of %v", sink.sent(), lastClusters())
	}
	round() // the collection stalled: the same dates
	if s := statsOf(r, "mem"); sink.sent() != 1 || s.FramesUnchanged != 2 || s.PeriodsSent != 1 || s.Errors != 0 {
		t.Errorf("stalled: %d sends, %+v", sink.sent(), s)
	}
	move(at0.Add(time.Minute), at0) // only prod moves
	round()
	if s := statsOf(r, "mem"); sink.sent() != 2 || !slices.Equal(lastClusters(), []string{"prod"}) || s.FramesUnchanged != 3 || s.SeriesSent != 25 {
		t.Errorf("prod moved: %d sends of %v, %+v", sink.sent(), lastClusters(), s)
	}

	// The target refuses the period: the date is not remembered, the same frame is
	// offered again.
	move(at0.Add(2*time.Minute), at0)
	sink.set(func(m *memSink) { m.fail = &Error{Kind: KindUnavailable} })
	round()
	sink.set(func(m *memSink) { m.fail = nil })
	round()
	if s := statsOf(r, "mem"); sink.sent() != 4 || !slices.Equal(lastClusters(), []string{"prod"}) || s.FramesUnchanged != 5 || s.Errors != 1 {
		t.Errorf("after a failure: %d sends of %v, %+v", sink.sent(), lastClusters(), s)
	}
	round()
	if sink.sent() != 4 {
		t.Errorf("sent again after it went through: %d sends", sink.sent())
	}

	// A frame with no date cannot be compared: it goes every time.
	undated := NewRunner(testConfig(), &fakeSource{frames: oneFrame}, clock.NewManual(at0), quiet(), &memSink{name: "undated"})
	go undated.work(ctx, undated.sinks[0])
	for range 3 {
		undated.tick(ctx)
		eventually(t, "the period was handled", func() bool { return idle(undated) })
	}
	if s := statsOf(undated, "undated"); s.PeriodsSent != 3 || s.FramesUnchanged != 0 {
		t.Errorf("undated: %+v", s)
	}
}

// A cluster that cannot be read keeps the date of its last reading, which a target
// already has: the figures of its objects are not sent again, but its problems
// still go, every period, stamped with the time of the period, so that a target
// sees the failure and knows nothing else is current. Problems that change while the
// reading stands still go once.
func TestAClusterThatCannotBeReadStillSendsItsProblems(t *testing.T) {
	var mu sync.Mutex
	healthy := Frame{Cluster: "prod", Name: "Production", At: at0, Series: 10, Period: time.Minute,
		Totals:  Totals{BrokersOnline: 3, Topics: 4, Partitions: 8, Groups: 2},
		Brokers: []Broker{{ID: 1, Online: true}}, Topics: []Topic{{Name: "t"}}}
	cur := healthy
	set := func(f Frame) {
		mu.Lock()
		defer mu.Unlock()
		cur = f
	}
	src := &fakeSource{frames: func() []Frame {
		mu.Lock()
		defer mu.Unlock()
		return []Frame{cur}
	}}
	sink := &memSink{name: "mem"}
	clk := clock.NewManual(at0)
	r := NewRunner(testConfig(), src, clk, quiet(), sink)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.work(ctx, r.sinks[0])
	round := func() Frame {
		t.Helper()
		before := sink.sent()
		r.tick(ctx)
		eventually(t, "the period was handled", func() bool { return idle(r) })
		sink.mu.Lock()
		defer sink.mu.Unlock()
		if len(sink.frames) == before {
			return Frame{}
		}
		return sink.frames[len(sink.frames)-1][0]
	}

	if f := round(); f.Light || len(f.Brokers) != 1 {
		t.Fatalf("the first period: %+v", f)
	}
	if f := round(); f.Cluster != "" {
		t.Fatalf("a reading that stands still, with nothing to say, was sent: %+v", f)
	}

	// The collection fails: the reading is the same, a problem says so.
	failing := healthy
	failing.Failing = true
	failing.Totals.Severe = 1
	failing.Problems = []Problem{{ID: "collection_failed", Kind: "collection_failed", Severity: "severe", Subject: "deadline", Since: at0}}
	set(failing)
	var stamps []time.Time
	for range 3 {
		clk.Advance(time.Minute)
		f := round()
		if !f.Light || !f.Failing || !f.At.Equal(clk.Now()) || f.Period != time.Minute || f.Series != 1 {
			t.Fatalf("the cluster level was not sent as such: %+v", f)
		}
		if len(f.Brokers) != 0 || len(f.Topics) != 0 || len(f.Groups) != 0 || len(f.Pairs) != 0 || len(f.Partitions) != 0 || len(f.Positions) != 0 {
			t.Errorf("figures of the objects, old ones, were sent again: %+v", f)
		}
		if len(f.Problems) != 1 || f.Totals.Severe != 1 {
			t.Errorf("the problem did not go: %+v", f)
		}
		tt := f.Totals
		if tt.BrokersOnline != Unknown || tt.BrokersLost != Unknown || tt.Topics != Unknown || tt.Partitions != Unknown || tt.Groups != Unknown {
			t.Errorf("counts of a reading that is old: %+v", tt)
		}
		stamps = append(stamps, f.At)
	}
	if !stamps[0].Before(stamps[1]) || !stamps[1].Before(stamps[2]) {
		t.Errorf("the stamps of the periods are not distinct: %v", stamps)
	}
	if s := statsOf(r, "mem"); s.FramesUnchanged != 1 || s.PeriodsSent != 4 || s.Errors != 0 || s.SeriesSent != 13 {
		t.Errorf("stats: %+v", s)
	}

	// The reading moves again: the whole frame goes, once.
	back := healthy
	back.At = at0.Add(10 * time.Minute)
	set(back)
	if f := round(); f.Light || len(f.Brokers) != 1 || f.Totals.BrokersOnline != 3 || len(f.Problems) != 0 {
		t.Errorf("after the recovery: %+v", f)
	}
	if f := round(); f.Cluster != "" {
		t.Errorf("sent again after the recovery: %+v", f)
	}

	// Problems that change while the reading stands still (here a move that waits)
	// go once, with the counts of the reading, which is not in doubt.
	paused := back
	paused.Totals.Warn = 1
	paused.Problems = []Problem{{ID: "move_paused", Kind: "move_paused", Severity: "warn", Total: 1}}
	set(paused)
	clk.Advance(time.Minute)
	f := round()
	if !f.Light || f.Failing || !f.At.Equal(clk.Now()) || len(f.Problems) != 1 || f.Totals.Warn != 1 || f.Totals.BrokersOnline != 3 || len(f.Brokers) != 0 {
		t.Errorf("a problem that opened: %+v", f)
	}
	if f := round(); f.Cluster != "" {
		t.Errorf("the same problems were sent twice: %+v", f)
	}
	set(back) // it closed
	if f := round(); !f.Light || len(f.Problems) != 0 {
		t.Errorf("a problem that closed: %+v", f)
	}
	if s := statsOf(r, "mem"); s.Errors != 0 {
		t.Errorf("stats: %+v", s)
	}
}

// A cluster level that fails to go does not count as sent: the problems that
// changed are offered again until a period takes them, and then no more.
func TestAClusterLevelThatFailedIsOfferedAgain(t *testing.T) {
	var mu sync.Mutex
	cur := Frame{Cluster: "prod", At: at0, Series: 10}
	src := &fakeSource{frames: func() []Frame {
		mu.Lock()
		defer mu.Unlock()
		return []Frame{cur}
	}}
	sink := &memSink{name: "mem"}
	r := NewRunner(testConfig(), src, clock.NewManual(at0), quiet(), sink)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.work(ctx, r.sinks[0])
	round := func() {
		t.Helper()
		r.tick(ctx)
		eventually(t, "the period was handled", func() bool { return idle(r) })
	}
	round()
	mu.Lock()
	cur.Totals.Warn = 1
	cur.Problems = []Problem{{ID: "move_paused", Kind: "move_paused", Severity: "warn", Total: 1}}
	mu.Unlock()
	sink.set(func(m *memSink) { m.fail = &Error{Kind: KindUnavailable} })
	round()
	sink.set(func(m *memSink) { m.fail = nil })
	round()
	round()
	if s := statsOf(r, "mem"); sink.sent() != 3 || s.Errors != 1 || s.PeriodsSent != 2 || s.FramesUnchanged != 1 {
		t.Errorf("%d sends, %+v", sink.sent(), s)
	}
}

func TestKindOf(t *testing.T) {
	refused := &url.Error{Op: "Post", URL: "https://u:p@h/", Err: &net.OpError{Op: "dial", Err: errors.New("connection refused")}}
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"the kind of the sink": {fmt.Errorf("x: %w", &Error{Kind: "http_503"}), "http_503"},
		"deadline":             {fmt.Errorf("x: %w", context.DeadlineExceeded), KindTimeout},
		"canceled":             {context.Canceled, KindCanceled},
		"refused":              {refused, KindConnect},
		"dns":                  {&net.DNSError{Name: "collector", Err: "no such host"}, KindDNS},
		"certificate":          {&url.Error{Op: "Post", URL: "https://h/", Err: x509.UnknownAuthorityError{}}, KindTLS},
		"anything else":        {errors.New("https://u:p@h/ went wrong"), KindOther},
	} {
		if got := KindOf(tc.err); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
