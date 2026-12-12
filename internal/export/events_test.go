package export

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// feed is a source of events and the store of the places of the targets, in
// memory. Each stream is a list whose ids go up by one; the ids below first are
// gone, as if its retention had taken them.
type feed struct {
	mu      sync.Mutex
	order   []string
	streams map[string]*stream
	places  map[string]Cursor
	saves   int
	// failSave makes the store refuse the places; readErr and readPanic make a
	// stream fail to be read.
	failSave  bool
	readErr   map[string]error
	readPanic map[string]bool
	// stuck makes a stream give its events again without moving on.
	stuck map[string]bool
}

type stream struct {
	first int64
	rows  []Event
}

func newFeed(names ...string) *feed {
	f := &feed{order: names, streams: map[string]*stream{}, places: map[string]Cursor{}, readErr: map[string]error{}, readPanic: map[string]bool{}, stuck: map[string]bool{}}
	for _, n := range names {
		f.streams[n] = &stream{first: 1}
	}
	return f
}

func (f *feed) add(name string, n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.streams[name]
	for range n {
		id := s.first + int64(len(s.rows))
		s.rows = append(s.rows, Event{ID: fmt.Sprintf("%s:%d", name, id), Source: name, Type: "t"})
	}
}

// prune drops the events below the id from.
func (f *feed) prune(name string, from int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.streams[name]
	if drop := int(from - s.first); drop > 0 {
		s.rows = s.rows[min(drop, len(s.rows)):]
		s.first = from
	}
}

func (f *feed) Streams() []string { return f.order }

func (f *feed) Start(_ context.Context, name string, back time.Duration) (Cursor, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.streams[name]
	return Cursor{ID: s.first + int64(len(s.rows)) - 1}, nil // the last id
}

func (f *feed) Read(_ context.Context, name string, after Cursor, limit int) (Page, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.readPanic[name] {
		panic("boom")
	}
	if err := f.readErr[name]; err != nil {
		return Page{}, err
	}
	s := f.streams[name]
	page := Page{Next: after}
	for i, e := range s.rows {
		id := s.first + int64(i)
		if id <= after.ID {
			continue
		}
		if len(page.Events) == 0 {
			page.Skipped = int(max(id-after.ID-1, 0))
		}
		page.Events = append(page.Events, e)
		page.Next = Cursor{ID: id}
		if len(page.Events) == limit {
			break
		}
	}
	if f.stuck[name] {
		page.Next = after
	}
	return page, nil
}

func (f *feed) LoadCursor(_ context.Context, target, name string) (Cursor, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.places[target+"|"+name]
	return c, ok, nil
}

func (f *feed) SaveCursor(_ context.Context, target, name string, c Cursor) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failSave {
		return errors.New("the store is full")
	}
	f.saves++
	f.places[target+"|"+name] = c
	return nil
}

func (f *feed) saved() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.saves
}

func (f *feed) place(target, name string) Cursor {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.places[target+"|"+name]
}

// evSink keeps the IDs of the events it is given.
type evSink struct {
	name string

	mu    sync.Mutex
	ids   []string
	calls int
	// fail is returned by the sends when set; failFrom makes the sends fail from
	// that call on; block holds a send until it is closed.
	fail     error
	failFrom int
	block    chan struct{}
	// after is called once the events are taken.
	after func()
}

func (s *evSink) Name() string                               { return s.name }
func (s *evSink) SendMetrics(context.Context, []Frame) error { return nil }
func (s *evSink) Check(context.Context) error                { return nil }
func (s *evSink) SendEvents(_ context.Context, ev []Event) error {
	s.mu.Lock()
	s.calls++
	fail, block := s.fail, s.block
	if s.failFrom > 0 && s.calls >= s.failFrom {
		fail = errors.New("down")
	}
	s.mu.Unlock()
	if block != nil {
		<-block
	}
	if fail != nil {
		return fail
	}
	s.mu.Lock()
	for _, e := range ev {
		s.ids = append(s.ids, e.ID)
	}
	after := s.after
	s.mu.Unlock()
	if after != nil {
		after()
	}
	return nil
}

func (s *evSink) got() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.ids)
}

func (s *evSink) set(f func(*evSink)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(s)
}

func ids(name string, from, to int) []string {
	var out []string
	for i := from; i <= to; i++ {
		out = append(out, fmt.Sprintf("%s:%d", name, i))
	}
	return out
}

func runnerOf(f *feed, log *slog.Logger, sinks ...Sink) *Runner {
	r := NewRunner(testConfig(), &fakeSource{frames: oneFrame}, clock.NewManual(at0), log, sinks...)
	r.SetEvents(f, f)
	return r
}

// A target begins at the end of what exists, and what comes after reaches each
// target once, in order, in pages.
func TestEventsReachEachTargetOnce(t *testing.T) {
	f := newFeed("history/prod", "audit")
	f.add("history/prod", 40) // before the targets: not sent
	a, b := &evSink{name: "a"}, &evSink{name: "b"}
	r := runnerOf(f, quiet(), a, b)
	ctx := context.Background()
	pump := func() {
		for _, tg := range r.sinks {
			r.pump(ctx, tg)
		}
	}
	pump()
	if len(a.got())+len(b.got()) != 0 {
		t.Fatalf("a new target is given the past: %v %v", a.got(), b.got())
	}
	// The start is kept at once: a restart does not begin again from a later now.
	if f.place("a", "history/prod") != (Cursor{ID: 40}) || f.place("b", "audit") != (Cursor{}) || f.saves != 4 {
		t.Errorf("places: %+v, %d saves", f.places, f.saves)
	}

	f.add("history/prod", 2500)
	f.add("audit", 10)
	pump()
	pump()
	want := append(ids("history/prod", 41, 2540), ids("audit", 1, 10)...)
	for _, s := range []*evSink{a, b} {
		if !slices.Equal(s.got(), want) {
			t.Errorf("%s got %d events, want %d in order", s.name, len(s.got()), len(want))
		}
		if s.calls != 4 { // 1000, 1000, 500, then the audit
			t.Errorf("%s: %d sends", s.name, s.calls)
		}
		st := statsOf(r, s.name)
		if st.EventsSent != 2510 || st.EventsSkipped != 0 || st.EventErrors != 0 {
			t.Errorf("%s: %+v", s.name, st)
		}
	}
	if f.place("a", "history/prod") != (Cursor{ID: 2540}) {
		t.Errorf("place: %+v", f.place("a", "history/prod"))
	}
}

// A target that is down keeps its place, says so once, and gets everything once
// it is back, with the others served all the while.
func TestAFailingTargetGetsEverythingOnceWhenBack(t *testing.T) {
	var logs bytes.Buffer
	f := newFeed("history/prod", "audit")
	healthy, down := &evSink{name: "healthy"}, &evSink{name: "down", fail: &Error{Kind: "http_503", Detail: "the target is overloaded"}}
	r := runnerOf(f, slog.New(slog.NewTextHandler(&logs, nil)), healthy, down)
	ctx := context.Background()
	pump := func() {
		for _, tg := range r.sinks {
			r.pump(ctx, tg)
		}
	}
	pump()
	f.add("history/prod", 1200)
	f.add("audit", 5)
	for range 4 {
		pump()
	}
	if st := statsOf(r, "down"); st.EventsSent != 0 || st.EventErrors != 4 {
		t.Errorf("down: %+v", st)
	}
	if got := f.place("down", "history/prod"); got != (Cursor{}) {
		t.Errorf("a place moved without the events being taken: %+v", got)
	}
	if n := strings.Count(logs.String(), "events not sent"); n != 1 || !strings.Contains(logs.String(), "http_503") {
		t.Errorf("%d lines for a target that stays down:\n%s", n, logs.String())
	}
	if len(healthy.got()) != 1205 {
		t.Errorf("a target down held the other: %d events", len(healthy.got()))
	}

	down.set(func(s *evSink) { s.fail = nil })
	f.add("audit", 3)
	pump()
	pump()
	want := append(append(ids("history/prod", 1, 1200), ids("audit", 1, 5)...), ids("audit", 6, 8)...)
	if !slices.Equal(down.got(), want) {
		t.Errorf("the target got %d events, want %d once each, in order", len(down.got()), len(want))
	}
	if st := statsOf(r, "down"); st.EventsSent != 1208 || st.EventErrors != 4 {
		t.Errorf("down: %+v", st)
	}
	if !strings.Contains(logs.String(), "events back") {
		t.Errorf("the end of the failure is not told:\n%s", logs.String())
	}
}

// A restart resumes from the place kept: nothing is lost, and a target that was
// healthy gets nothing twice. A page cut by a failure is sent again from the
// place it started, never skipped.
func TestARestartResumes(t *testing.T) {
	f := newFeed("history/prod")
	ctx := context.Background()
	first := &evSink{name: "otlp"}
	r := runnerOf(f, quiet(), first)
	r.pump(ctx, r.sinks[0])
	f.add("history/prod", 2500)
	r.pump(ctx, r.sinks[0])
	// Events come while Koncierge is stopped, then it runs again.
	f.add("history/prod", 300)
	second := &evSink{name: "otlp"}
	r = runnerOf(f, quiet(), second)
	r.pump(ctx, r.sinks[0])
	if !slices.Equal(first.got(), ids("history/prod", 1, 2500)) || !slices.Equal(second.got(), ids("history/prod", 2501, 2800)) {
		t.Errorf("first %d events, second %d (%v...)", len(first.got()), len(second.got()), second.got()[:min(3, len(second.got()))])
	}

	// The target takes the first page and then goes down: the second page is not lost.
	f.add("history/prod", 1500)
	third := &evSink{name: "otlp", failFrom: 2}
	r = runnerOf(f, quiet(), third)
	r.pump(ctx, r.sinks[0])
	if !slices.Equal(third.got(), ids("history/prod", 2801, 3800)) {
		t.Fatalf("the first page: %d events", len(third.got()))
	}
	fourth := &evSink{name: "otlp"}
	r = runnerOf(f, quiet(), fourth)
	r.pump(ctx, r.sinks[0])
	if !slices.Equal(fourth.got(), ids("history/prod", 3801, 4300)) {
		t.Errorf("after the failure: %d events", len(fourth.got()))
	}
}

// What a target refuses for good does not hold it at the same place for ever: the
// place moves past it, the events are counted as rejected, the log tells it once
// an hour with the kind and nothing of the answer, and what follows goes through.
func TestEventsRefusedForGoodAreGivenUp(t *testing.T) {
	var logs bytes.Buffer
	clk := clock.NewManual(at0)
	f := newFeed("audit")
	refusal := &Error{Kind: KindRejected, Detail: "mapper_parsing_exception: the body of the document", Permanent: true}
	sink := &evSink{name: "elastic", fail: refusal}
	r := NewRunner(testConfig(), &fakeSource{frames: oneFrame}, clk, slog.New(slog.NewTextHandler(&logs, nil)), sink)
	r.SetEvents(f, f)
	ctx := context.Background()
	pump := func(add int) {
		f.add("audit", add)
		r.pump(ctx, r.sinks[0])
	}
	told := func() int { return strings.Count(logs.String(), "refused by the target") }

	r.pump(ctx, r.sinks[0])
	pump(3)
	if place := f.place("elastic", "audit"); place != (Cursor{ID: 3}) {
		t.Fatalf("the place did not move past the events that are refused: %+v", place)
	}
	if st := statsOf(r, "elastic"); st.EventsRejected != 3 || st.EventsSent != 0 || st.EventErrors != 0 {
		t.Errorf("%+v", st)
	}
	pump(2)
	pump(1)
	if st := statsOf(r, "elastic"); st.EventsRejected != 6 || sink.calls != 3 {
		t.Errorf("%+v after %d sends", st, sink.calls)
	}
	if told() != 1 || !strings.Contains(logs.String(), "kind=rejected") || !strings.Contains(logs.String(), "target=elastic") {
		t.Errorf("told %d times in an hour:\n%s", told(), logs.String())
	}
	if strings.Contains(logs.String(), "mapper_parsing_exception") || strings.Contains(logs.String(), "the body") {
		t.Errorf("the log tells what the target answered:\n%s", logs.String())
	}
	clk.Advance(time.Hour)
	pump(1)
	if told() != 2 {
		t.Errorf("not told again after an hour:\n%s", logs.String())
	}

	// The target takes the events again: the ones that follow reach it, once each.
	sink.set(func(s *evSink) { s.fail = nil })
	pump(2)
	if !slices.Equal(sink.got(), ids("audit", 8, 9)) {
		t.Errorf("got %v", sink.got())
	}
	if st := statsOf(r, "elastic"); st.EventsRejected != 7 || st.EventsSent != 2 {
		t.Errorf("%+v", st)
	}
}

// A sink that says how many events it refused has the others counted as sent.
func TestEventsRefusedForGoodAreCountedAsTheSinkSays(t *testing.T) {
	f := newFeed("audit")
	sink := &evSink{name: "elastic", fail: &Error{Kind: KindRejected, Permanent: true, Refused: 2}}
	r := runnerOf(f, quiet(), sink)
	ctx := context.Background()
	r.pump(ctx, r.sinks[0])
	f.add("audit", 5)
	r.pump(ctx, r.sinks[0])
	if st := statsOf(r, "elastic"); st.EventsRejected != 2 || st.EventsSent != 3 {
		t.Errorf("%+v", st)
	}
	if place := f.place("elastic", "audit"); place != (Cursor{ID: 5}) {
		t.Errorf("place %+v", place)
	}
}

// A failure that a fix or a wait cures never moves the place, whatever the kind:
// the credentials in particular, which the person mends, with nothing lost.
func TestEventsAreKeptWhileTheFailureCanBeMended(t *testing.T) {
	for name, err := range map[string]error{
		"credentials": &Error{Kind: KindUnauthorized, Detail: "logs: status 401"},
		"unavailable": &Error{Kind: KindUnavailable},
		"network":     &net.OpError{Op: "dial", Err: errors.New("refused")},
		"wrapped":     fmt.Errorf("sending: %w", &Error{Kind: KindUnauthorized}),
	} {
		t.Run(name, func(t *testing.T) {
			f := newFeed("audit")
			sink := &evSink{name: "otlp", fail: err}
			r := runnerOf(f, quiet(), sink)
			ctx := context.Background()
			r.pump(ctx, r.sinks[0])
			f.add("audit", 4)
			r.pump(ctx, r.sinks[0])
			if st := statsOf(r, "otlp"); st.EventsRejected != 0 || st.EventErrors != 1 || f.place("otlp", "audit") != (Cursor{}) {
				t.Errorf("%+v, place %+v", st, f.place("otlp", "audit"))
			}
		})
	}
}

func TestPermanent(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want bool
	}{
		"nil":       {nil, false},
		"plain":     {errors.New("x"), false},
		"temporary": {&Error{Kind: KindUnavailable}, false},
		"permanent": {&Error{Kind: KindRejected, Permanent: true}, true},
		"wrapped":   {fmt.Errorf("x: %w", &Error{Kind: KindRejected, Permanent: true}), true},
	} {
		if got := Permanent(tc.err); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// Events that the source dropped while a target was away are skipped, counted
// and told once.
func TestEventsLostToRetentionAreCountedOnce(t *testing.T) {
	var logs bytes.Buffer
	f := newFeed("audit")
	sink := &evSink{name: "elastic", fail: errors.New("down")}
	r := runnerOf(f, slog.New(slog.NewTextHandler(&logs, nil)), sink)
	ctx := context.Background()
	r.pump(ctx, r.sinks[0])
	f.add("audit", 10)
	r.pump(ctx, r.sinks[0])
	f.prune("audit", 7) // 1 to 6 are gone
	sink.set(func(s *evSink) { s.fail = nil })
	r.pump(ctx, r.sinks[0])
	r.pump(ctx, r.sinks[0])
	f.add("audit", 2)
	r.pump(ctx, r.sinks[0])
	if !slices.Equal(sink.got(), ids("audit", 7, 12)) {
		t.Errorf("got %v", sink.got())
	}
	if st := statsOf(r, "elastic"); st.EventsSkipped != 6 || st.EventsSent != 6 {
		t.Errorf("%+v", st)
	}
	if n := strings.Count(logs.String(), "lost to retention"); n != 1 || !strings.Contains(logs.String(), "skipped=6") {
		t.Errorf("told %d times:\n%s", n, logs.String())
	}
}

// A stream that cannot be read, or that does not move, is counted and told, and
// does not stop the others.
func TestAStreamThatFailsDoesNotStopTheOthers(t *testing.T) {
	var logs bytes.Buffer
	f := newFeed("history/a", "history/b", "history/c", "audit")
	sink := &evSink{name: "otlp"}
	r := runnerOf(f, slog.New(slog.NewTextHandler(&logs, nil)), sink)
	ctx := context.Background()
	r.pump(ctx, r.sinks[0])
	for _, n := range f.order {
		f.add(n, 2)
	}
	f.readErr["history/a"] = errors.New("disk I/O error")
	f.readPanic["history/b"] = true
	f.stuck["history/c"] = true
	for range 3 {
		r.pump(ctx, r.sinks[0])
	}
	if !slices.Equal(sink.got(), ids("audit", 1, 2)) {
		t.Errorf("got %v", sink.got())
	}
	if st := statsOf(r, "otlp"); st.EventErrors != 9 {
		t.Errorf("%+v", st)
	}
	text := logs.String()
	if n := strings.Count(text, "events not sent"); n != 3 || !strings.Contains(text, "disk I/O error") || !strings.Contains(text, "did not move on") {
		t.Errorf("%d lines:\n%s", n, text)
	}
	// Mended, they are read from their place.
	delete(f.readErr, "history/a")
	f.readPanic["history/b"] = false
	delete(f.stuck, "history/c")
	r.pump(ctx, r.sinks[0])
	if !slices.Equal(sink.got(), slices.Concat(ids("audit", 1, 2), ids("history/a", 1, 2), ids("history/b", 1, 2), ids("history/c", 1, 2))) {
		t.Errorf("got %v", sink.got())
	}
}

// A stop that comes while a send ends well does not make the target take the
// events again at the next start.
func TestAStopDuringASendKeepsThePlaceOfWhatWasTaken(t *testing.T) {
	f := newFeed("audit")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sink := &evSink{name: "otlp"}
	r := runnerOf(f, quiet(), sink)
	r.pump(ctx, r.sinks[0])
	f.add("audit", 3)
	sink.set(func(s *evSink) { s.after = cancel })
	r.pump(ctx, r.sinks[0])
	if place := f.place("otlp", "audit"); place != (Cursor{ID: 3}) {
		t.Errorf("place %+v", place)
	}
	if st := statsOf(r, "otlp"); st.EventsSent != 3 || st.EventErrors != 0 {
		t.Errorf("%+v", st)
	}
}

// A place that cannot be kept does not stop the events: a restart would send the
// last page again, which an event that is sent at least once allows.
func TestAPlaceThatCannotBeKeptDoesNotStopTheEvents(t *testing.T) {
	f := newFeed("audit")
	sink := &evSink{name: "otlp"}
	r := runnerOf(f, quiet(), sink)
	ctx := context.Background()
	r.pump(ctx, r.sinks[0])
	f.failSave = true
	f.add("audit", 3)
	r.pump(ctx, r.sinks[0])
	f.add("audit", 2)
	r.pump(ctx, r.sinks[0])
	if !slices.Equal(sink.got(), ids("audit", 1, 5)) {
		t.Errorf("got %v", sink.got())
	}
	if st := statsOf(r, "otlp"); st.EventErrors != 2 || st.EventsSent != 5 {
		t.Errorf("%+v", st)
	}
	if f.place("otlp", "audit") != (Cursor{}) {
		t.Errorf("a place that was refused is kept: %+v", f.place("otlp", "audit"))
	}
}

// Run sends the events at once, then every ten seconds, next to the figures; a
// target that is stuck holds nothing back for the others, and a stop does not
// wait for it for ever.
func TestRunSendsEventsAtOnceThenEveryTenSeconds(t *testing.T) {
	defer func(g time.Duration) { stopGrace = g }(stopGrace)
	stopGrace = 50 * time.Millisecond
	f := newFeed("audit")
	healthy := &evSink{name: "healthy"}
	stuck := &evSink{name: "stuck", block: make(chan struct{})}
	defer close(stuck.block)
	clk := clock.NewManual(at0)
	r := NewRunner(testConfig(), &fakeSource{frames: oneFrame}, clk, quiet(), healthy, stuck)
	r.SetEvents(f, f)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()

	eventually(t, "both targets began", func() bool { return f.saved() == 2 })
	f.add("audit", 3)
	clk.BlockUntil(3) // the figures, and the events of the target that is not stuck, and the next of the other
	clk.Advance(eventEvery)
	eventually(t, "first events", func() bool { return len(healthy.got()) == 3 })
	eventually(t, "the stuck target is in its send", func() bool { stuck.mu.Lock(); defer stuck.mu.Unlock(); return stuck.calls == 1 })
	for i := 1; i <= 3; i++ {
		f.add("audit", 1)
		clk.BlockUntil(2)
		clk.Advance(eventEvery)
		eventually(t, "events of the next round", func() bool { return len(healthy.got()) == 3+i })
	}
	if want := ids("audit", 1, 6); !slices.Equal(healthy.got(), want) {
		t.Errorf("got %v", healthy.got())
	}
	if st := statsOf(r, "stuck"); st.EventsSent != 0 || st.EventErrors != 0 {
		t.Errorf("stuck: %+v", st)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run does not end while a target is stuck in its events")
	}
}

// The places are set before the first round: an entry written after PlaceEvents is
// sent, and a first stream that fails does not leave the next ones without a place.
func TestPlaceEventsSetsThePlacesBeforeTheFirstRound(t *testing.T) {
	f := newFeed("audit", "history/a")
	sink := &evSink{name: "otlp"}
	r := runnerOf(f, quiet(), sink)
	ctx := context.Background()
	f.add("audit", 5) // before: not sent
	r.PlaceEvents(ctx)
	if f.saved() != 2 {
		t.Fatalf("%d places kept, want 2", f.saved())
	}
	f.add("audit", 1)
	f.add("history/a", 1)
	f.readErr["audit"] = errors.New("disk I/O error")
	r.pump(ctx, r.sinks[0]) // the first stream fails: the next one has its place and is sent
	delete(f.readErr, "audit")
	f.add("history/a", 1)
	r.pump(ctx, r.sinks[0])
	if want := slices.Concat(ids("history/a", 1, 1), ids("audit", 6, 6), ids("history/a", 2, 2)); !slices.Equal(sink.got(), want) {
		t.Errorf("got %v, want %v", sink.got(), want)
	}
}

// Without a source of events only the figures are sent.
func TestNoSourceNoEvents(t *testing.T) {
	sink := &evSink{name: "otlp"}
	clk := clock.NewManual(at0)
	r := NewRunner(testConfig(), &fakeSource{frames: oneFrame}, clk, quiet(), sink)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	clk.BlockUntil(1)
	clk.Advance(time.Minute)
	eventually(t, "a period went by", func() bool { return statsOf(r, "otlp").PeriodsSent == 1 })
	clk.Advance(time.Minute)
	cancel()
	<-done
	if sink.calls != 0 {
		t.Errorf("%d sends of events without a source", sink.calls)
	}
}

func TestFlatten(t *testing.T) {
	long := strings.Repeat("é", 300)
	raw, _ := json.Marshal(map[string]any{
		"from":    1,
		"to":      2.5,
		"error":   "boom",
		"added":   []any{1, 2, "x"},
		"changes": []any{map[string]any{"key": "retention.ms", "from": "1", "to": "2"}},
		"nested":  map[string]any{"a": map[string]any{"b": true, "c": map[string]any{"d": map[string]any{"e": 1}}}},
		"none":    nil,
		"key":     "secret",
		"long":    long,
		"big":     int64(1) << 60,
	})
	got := Flatten(raw, "key")
	want := map[string]string{
		"from":       "1",
		"to":         "2.5",
		"error":      "boom",
		"added":      "1,2,x",
		"changes":    `[{"from":"1","key":"retention.ms","to":"2"}]`,
		"nested.a.b": "true",
		"nested.a.c": `{"d":{"e":1}}`,
		"big":        "1152921504606846976",
		"long":       got["long"],
	}
	if len(got["long"]) > maxFieldBytes || !strings.HasSuffix(got["long"], "…") || !strings.HasPrefix(got["long"], "éé") {
		t.Errorf("a long value is cut to %d bytes: %q", len(got["long"]), got["long"])
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
	if Flatten(nil) != nil || Flatten(json.RawMessage(`[1]`)) != nil || Flatten(json.RawMessage(`{}`)) != nil || Flatten(json.RawMessage(`nope`)) != nil {
		t.Error("details that are no object give fields")
	}
	// Bounded, and the same each time.
	many := map[string]any{}
	for i := range 100 {
		many[fmt.Sprintf("k%03d", i)] = i
	}
	raw, _ = json.Marshal(many)
	a, b := Flatten(raw), Flatten(raw)
	if len(a) != maxFields || fmt.Sprint(a) != fmt.Sprint(b) || a["k000"] != "0" || a["k031"] != "31" || a["k032"] != "" {
		t.Errorf("%d fields: %v", len(a), a)
	}
}
