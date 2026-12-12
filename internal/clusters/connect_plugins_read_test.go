package clusters

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	connectfake "koncierge/internal/connect/fake"
)

// The plugins are read once an hour (a counter of the requests, a manual clock), kept with their date while Connect is mute, and read
// again when it answers.
func TestThePluginsAreReadOncePerHourAndKeptWhileMute(t *testing.T) {
	f := connectfake.Demo()
	var reads atomic.Int64
	var mute atomic.Bool
	r := connectActing(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if mute.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		if q.URL.Path == "/connector-plugins" {
			reads.Add(1)
		}
		f.ServeHTTP(w, q)
	}))
	cc := r.c.connectNamed("main")
	if reads.Load() != 1 || len(cc.snapshot().plugins) == 0 || cc.snapshot().pluginsAt == 0 {
		t.Fatalf("first reading: %d reads, %+v", reads.Load(), cc.snapshot().pluginsAt)
	}
	first := cc.snapshot()
	r.clk.Advance(30 * time.Minute)
	r.c.readConnects(r.ctx, true)
	if reads.Load() != 1 {
		t.Errorf("30 minutes later: %d reads", reads.Load())
	}
	r.clk.Advance(31 * time.Minute)
	r.c.readConnects(r.ctx, true)
	if reads.Load() != 2 || cc.snapshot().pluginsAt <= first.pluginsAt {
		t.Errorf("an hour later: %d reads, at %d after %d", reads.Load(), cc.snapshot().pluginsAt, first.pluginsAt)
	}
	kept := cc.snapshot()
	mute.Store(true)
	r.clk.Advance(2 * time.Hour)
	r.c.readConnects(r.ctx, true)
	if s := cc.snapshot(); s.err == nil || len(s.plugins) != len(kept.plugins) || s.pluginsAt != kept.pluginsAt {
		t.Errorf("mute: err=%v, %d plugins at %d (kept %d at %d)", s.err, len(s.plugins), s.pluginsAt, len(kept.plugins), kept.pluginsAt)
	}
	mute.Store(false)
	r.c.readConnects(r.ctx, true)
	if s := cc.snapshot(); reads.Load() != 3 || s.pluginsAt <= kept.pluginsAt {
		t.Errorf("back: %d reads, at %d after %d", reads.Load(), s.pluginsAt, kept.pluginsAt)
	}
}

// A reading of the plugins that fails is tried again after five minutes, not at each reading of 30 seconds (a counter of the
// requests, a manual clock); when Connect gives them, they are read again an hour later only.
func TestAFailedReadingOfThePluginsIsTriedEveryFiveMinutes(t *testing.T) {
	f := connectfake.Demo()
	var reads atomic.Int64
	var fail atomic.Bool
	fail.Store(true)
	r := connectActing(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path == "/connector-plugins" {
			reads.Add(1)
			if fail.Load() {
				http.Error(w, "busy", http.StatusInternalServerError)
				return
			}
		}
		f.ServeHTTP(w, q)
	}))
	cc := r.c.connectNamed("main")
	if reads.Load() != 1 || cc.snapshot().pluginsAt != 0 {
		t.Fatalf("first reading: %d reads, at %d", reads.Load(), cc.snapshot().pluginsAt)
	}
	for range 3 {
		r.clk.Advance(30 * time.Second)
		r.c.readConnects(r.ctx, true)
	}
	if reads.Load() != 1 {
		t.Errorf("90 seconds later: %d reads", reads.Load())
	}
	r.clk.Advance(5 * time.Minute)
	r.c.readConnects(r.ctx, true)
	if reads.Load() != 2 {
		t.Errorf("five minutes later: %d reads", reads.Load())
	}
	fail.Store(false)
	r.clk.Advance(5 * time.Minute)
	r.c.readConnects(r.ctx, true)
	if s := cc.snapshot(); reads.Load() != 3 || s.pluginsAt == 0 || len(s.plugins) == 0 {
		t.Errorf("back: %d reads, %d plugins at %d", reads.Load(), len(s.plugins), s.pluginsAt)
	}
}

// Connect answers its connectors but not its plugins, and the reading is cut while they are asked (the context of the test is
// cancelled by the request itself): Connect stays reachable, its topics are read, and the attempt is kept (tried again in five
// minutes, not at each reading).
func TestConnectThatDoesNotAnswerThePluginsIsStillReachable(t *testing.T) {
	f := connectfake.Demo()
	var cut atomic.Pointer[context.CancelFunc]
	r := connectActing(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path == "/connector-plugins" {
			if stop := cut.Load(); stop != nil {
				(*stop)()
				<-q.Context().Done()
				return
			}
		}
		f.ServeHTTP(w, q)
	}))
	cc := r.c.connectNamed("main")
	r.clk.Advance(2 * time.Hour)
	prev := cc.snapshot()
	base := prev
	base.at = r.clk.Now().UnixMilli()
	ctx, stop := context.WithCancel(r.ctx)
	defer stop()
	cut.Store(&stop)
	next, err := r.c.readConnect(ctx, cc, prev, base)
	if err != nil || !next.ok || len(next.topics) == 0 {
		t.Fatalf("reachable: err=%v ok=%v %d topics", err, next.ok, len(next.topics))
	}
	if next.pluginsTried != base.at || len(next.plugins) != len(prev.plugins) {
		t.Errorf("tried %d (reading at %d), %d plugins kept of %d", next.pluginsTried, base.at, len(next.plugins), len(prev.plugins))
	}
}
