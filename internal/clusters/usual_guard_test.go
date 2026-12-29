package clusters

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// The two guards of the pass of the usual values: a reference that is too old is not served, and a pass that
// costs too much leaves the lists without it.

// logBuffer collects what a cluster logs, for the tests that count a warning.
type logBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuffer) count(s string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Count(l.b.String(), s)
}

func TestUsualPassOlderThanTwoHoursIsNoLongerServed(t *testing.T) {
	r := usualRig(t)
	c := r.c
	var logs logBuffer
	c.log = slog.New(slog.NewTextHandler(&logs, nil))
	var failing atomic.Bool
	c.usual.read = func(ctx context.Context, at time.Time) (*usualPass, error) {
		if failing.Load() {
			return nil, errors.New("the store does not answer")
		}
		return c.readUsual(ctx, at)
	}
	c.usualPassNow()
	c.bgWG.Wait()
	first := c.usualPassNow()
	if first == nil {
		t.Fatal("the first pass is there")
	}
	// The readings fail: the old pass is served for two hours, a little late each time.
	failing.Store(true)
	for _, min := range []int{31, 62, 93, 119} {
		r.clk.Advance(time.Duration(min)*time.Minute - r.clk.Now().Sub(t0))
		if got := c.usualPassNow(); got != first {
			t.Fatalf("%d minutes: the old pass is still served, got %v", min, got)
		}
		c.bgWG.Wait()
	}
	if n := logs.count("too old"); n != 0 {
		t.Fatalf("%d warnings before the two hours, want none", n)
	}
	// Past two hours it is not served, and the journal says it once.
	for _, min := range []int{121, 125, 140} {
		r.clk.Advance(time.Duration(min)*time.Minute - r.clk.Now().Sub(t0))
		if got := c.usualPassNow(); got != nil {
			t.Fatalf("%d minutes: a pass of more than 2 hours is served: %v", min, got)
		}
		c.bgWG.Wait()
	}
	if n := logs.count("too old"); n != 1 {
		t.Fatalf("%d warnings of the reference too old, want 1", n)
	}
	// A reading that works again gives its place back.
	failing.Store(false)
	r.clk.Advance(2 * time.Minute)
	c.usualPassNow()
	c.bgWG.Wait()
	if got := c.usualPassNow(); got == nil || got == first {
		t.Fatalf("the new pass is served, got %v", got)
	}
}

func TestUsualPassThatTakesTooLongLeavesTheListsWithoutUsual(t *testing.T) {
	r := usualRig(t)
	c := r.c
	r.run(9)
	var logs logBuffer
	c.log = slog.New(slog.NewTextHandler(&logs, nil))
	var took atomic.Int64 // seconds of the clock of the cluster that the next pass takes
	c.usual.read = func(ctx context.Context, at time.Time) (*usualPass, error) {
		r.clk.Advance(time.Duration(took.Load()) * time.Second)
		return c.readUsual(ctx, at)
	}
	took.Store(11)
	usualOf := func(path string) bool {
		code, body := r.rawGet(path)
		if code != 200 {
			t.Fatalf("%s: %d %s", path, code, body)
		}
		return strings.Contains(string(body), `"usual"`)
	}
	usualOf("/api/v1/clusters/demo/topics?q=orders") // starts the pass
	c.bgWG.Wait()
	// The pass took 11 s, over the 10: the lists leave `usual` out; the headers and the flow keep it.
	if usualOf("/api/v1/clusters/demo/topics?q=orders") || usualOf("/api/v1/clusters/demo/groups?q=billing") {
		t.Error("a list serves the usual of a pass that took more than 10 s")
	}
	if !usualOf("/api/v1/clusters/demo/topics/orders") || !usualOf("/api/v1/clusters/demo/groups/billing") || !usualOf("/api/v1/clusters/demo/flow?topic=orders") {
		t.Error("a header or the flow lost the usual of a slow pass")
	}
	// The journal says it once, however many passes are slow.
	r.clk.Advance(31 * time.Minute)
	usualOf("/api/v1/clusters/demo/topics?q=orders")
	c.bgWG.Wait()
	if n := logs.count("too long"); n != 1 {
		t.Errorf("%d warnings of a slow pass over 2 passes, want 1", n)
	}
	// A pass that is quick gives the lists their usual back.
	took.Store(2)
	r.clk.Advance(31 * time.Minute)
	usualOf("/api/v1/clusters/demo/topics?q=orders")
	c.bgWG.Wait()
	if !usualOf("/api/v1/clusters/demo/topics?q=orders") {
		t.Error("the lists do not serve the usual again after a quick pass")
	}
}

func TestUsualPassOfAReplayIsNotSaidTooLong(t *testing.T) {
	r := usualRig(t)
	c := r.c
	r.run(9)
	c.usual.read = func(ctx context.Context, at time.Time) (*usualPass, error) {
		r.clk.Advance(2 * time.Minute) // what the clock of a replay counts for a reading of a few ms
		return c.readUsual(ctx, at)
	}
	c.clk = clock.NewScaled(r.clk, time.Hour, 4) // still catching up with the present
	c.usualPassNow()
	c.bgWG.Wait()
	if p := c.usualPassNow(); p == nil || p.slow {
		t.Fatalf("the pass of a replay is said too long, or is missing: %v", p)
	}
}
