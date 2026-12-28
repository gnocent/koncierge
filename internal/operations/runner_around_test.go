package operations

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// endedOp gives an operation that started and ended (a report of nothing).
func (g *rig) endedOp(start, end int64) int64 {
	g.declare(start, end+1, "machine")
	ctx := context.Background()
	if _, err := g.st.StartOperation(ctx, g.id, start, nil); err != nil {
		g.t.Fatal(err)
	}
	if _, err := g.st.EndOperation(ctx, g.id, end, store.OperationEndedByPerson, "a", nil); err != nil {
		g.t.Fatal(err)
	}
	return g.id
}

func TestAroundOnceWaitsRetriesAndGivesUp(t *testing.T) {
	g := newRig(t)
	g.endedOp(100, 200)
	var calls int
	var ready bool
	var fail error
	g.r.d.Around = func(context.Context, store.Operation, int64) (Around, bool, error) {
		calls++
		return Around{Grouped: []Line{{Key: "restarted", Count: 1}}}, ready, fail
	}
	ctx := context.Background()
	has := func() bool { o := g.op(); return len(o.Around) > 0 }
	g.r.AroundOnce(ctx)
	must(t, calls == 1 && !has(), "not due: nothing written (%d)", calls)
	ready, fail = true, context.DeadlineExceeded
	g.r.AroundOnce(ctx)
	must(t, !has(), "deadline passed: nothing written")
	fail = nil
	g.r.AroundOnce(ctx)
	must(t, has(), "taken up: written")
	n := calls
	g.r.AroundOnce(ctx)
	must(t, calls == n, "worked out once only")
	// 24 hours after its end, a later operation is given up, never asked for
	g2 := newRig(t)
	g2.endedOp(100, 200)
	g2.r.d.Around = func(context.Context, store.Operation, int64) (Around, bool, error) {
		calls++
		return Around{}, true, nil
	}
	g2.clk.Set(time.UnixMilli(200 + AroundGiveUp.Milliseconds() + 1))
	n = calls
	g2.r.AroundOnce(ctx)
	must(t, calls == n, "given up")
}

// A calculation that does not come back holds back neither the steps nor the alerts: the lock of the runner is not taken.
func TestAroundBlockedDoesNotHoldTheRunner(t *testing.T) {
	g := newRig(t)
	g.endedOp(100, 200)
	release := make(chan struct{})
	started := make(chan struct{})
	g.r.d.Around = func(context.Context, store.Operation, int64) (Around, bool, error) {
		close(started)
		<-release
		return Around{}, true, nil
	}
	done := make(chan struct{})
	go func() { g.r.AroundOnce(context.Background()); close(done) }()
	<-started
	answered := make(chan struct{})
	go func() {
		g.r.Step(context.Background())
		g.r.Current()
		g.r.ExpectedNow()
		close(answered)
	}()
	select {
	case <-answered:
	case <-time.After(5 * time.Second):
		t.Fatal("Step, Current and ExpectedNow wait for the calculation")
	}
	close(release)
	<-done
}

// A calculation that panics does not keep the global lock of the calculations.
func TestAroundPanicReleasesTheLock(t *testing.T) {
	g := newRig(t)
	g.endedOp(100, 200)
	g.r.d.Around = func(context.Context, store.Operation, int64) (Around, bool, error) { panic("boom") }
	func() {
		defer func() { _ = recover() }()
		g.r.AroundOnce(context.Background())
	}()
	if !aroundMu.TryLock() {
		t.Fatal("aroundMu still held after a panic")
	}
	aroundMu.Unlock()
}

func TestExpectedNowCountsTheHeld(t *testing.T) {
	g := newRig(t)
	g.declare(1000, 100_000, "broker")
	g.step()
	g.f.at = 2000
	g.step()
	g.f.at = 3000
	g.f.stop(1)
	g.clk.Set(time.UnixMilli(3000))
	g.step()
	iss := &diag.Issue{ID: "broker_lost:1", Kind: diag.KindBrokerLost, Subject: "1", Focus: diag.Focus{Brokers: []int32{1}}}
	_, _, ok := g.r.Expects(iss)
	must(t, ok, "not expected")
	g.step()
	must(t, g.r.ExpectedNow() == 0, "a brief alert is counted: %d", g.r.ExpectedNow())
	_, err := g.st.EnsureEpisode(context.Background(), store.Alert{Cluster: "c", ID: iss.ID, Kind: iss.Kind, Subject: "1", Since: 3000})
	must(t, err == nil, "%v", err)
	g.step()
	st, _ := g.r.Current()
	must(t, g.r.ExpectedNow() == 1 && len(st.Held) == 1 && st.Held[0].ID == iss.ID && st.Held[0].Unit[0] == "1", "%d %+v", g.r.ExpectedNow(), st.Held)
}
