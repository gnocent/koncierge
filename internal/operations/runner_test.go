package operations

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/diag"
	"koncierge/internal/store"
)

type rig struct {
	t   *testing.T
	f   *fake
	clk *clock.Manual
	st  *store.Store
	r   *Runner
	ok  bool // a capture is available
	id  int64
}

func newRig(t *testing.T) *rig {
	t.Helper()
	g := &rig{t: t, f: newFake(1), clk: clock.NewManual(time.UnixMilli(1000)), ok: true}
	st, err := store.Open(context.Background(), t.TempDir(), g.clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	g.st = st
	g.f.cfgAt = 500
	g.r = g.newRunner()
	return g
}

func (g *rig) newRunner() *Runner {
	return New(Deps{Cluster: "c", Store: g.st, Clock: g.clk, EveryMs: 30_000,
		Input: func(context.Context) (diag.Input, bool) { return g.f.input(), g.ok }})
}

func (g *rig) declare(start, end int64, unit string) {
	scope, _ := json.Marshal(Scope{Brokers: []int32{1, 2, 3, 4, 5, 6, 7, 8}})
	defs := Units(g.f.input(), unit, []int32{1, 2, 3, 4, 5, 6, 7, 8})
	var ids []string
	for _, d := range defs {
		ids = append(ids, d.ID)
	}
	id, err := g.st.AddOperation(context.Background(), store.Operation{Cluster: "c", Kind: store.OperationRollingRestart, Scope: scope, Unit: unit, Parallel: 1, Start: start, End: end, Author: "a"}, ids)
	if err != nil {
		g.t.Fatal(err)
	}
	g.id = id
}

func (g *rig) step() {
	g.t.Helper()
	if err := g.r.Step(context.Background()); err != nil {
		g.t.Fatal(err)
	}
}

func (g *rig) op() store.Operation {
	o, err := g.st.Operation(context.Background(), "c", g.id)
	if err != nil {
		g.t.Fatal(err)
	}
	return o
}

func (g *rig) units() []store.OperationUnit {
	us, _ := g.st.OperationUnits(context.Background(), g.id)
	return us
}

// Programmed, then active at its time, with no capture at all; and its deadline ends it though the cluster is out of reach.
func TestRunnerStartsAndEndsByTheClockWithoutCapture(t *testing.T) {
	g := newRig(t)
	g.ok = false
	g.declare(5000, 9000, "machine")
	g.step()
	must(t, g.op().Programmed(), "%+v", g.op())
	g.clk.Set(time.UnixMilli(5000))
	g.step()
	must(t, g.op().Active() && g.op().Started == 5000 && len(g.op().Before) == 0, "%+v", g.op())
	if _, ok := g.r.Current(); !ok {
		t.Fatal("no current operation")
	}
	g.clk.Set(time.UnixMilli(9000))
	g.step()
	o := g.op()
	must(t, !o.Active() && o.Ended == 9000 && o.EndedBy == store.OperationEndedByDeadline, "%+v", o)
	if _, ok := g.r.Current(); ok {
		t.Fatal("still current")
	}
	if _, over, _ := g.st.OverlappingOperation(context.Background(), "c", 9000, 20000); over {
		t.Fatal("the next declaration is still refused")
	}
}

// A programmed operation whose window went by without a step ends at once, and never started.
func TestRunnerEndsAWindowThatWentBy(t *testing.T) {
	g := newRig(t)
	g.declare(2000, 3000, "machine")
	g.clk.Set(time.UnixMilli(8000))
	g.step()
	o := g.op()
	must(t, o.Started == 0 && o.EndedBy == store.OperationEndedByDeadline, "%+v", o)
}

// Units move with a new capture only; the check is written once; a restart of Koncierge resumes without a duplicate.
func TestRunnerFollowsUnitsAndResumes(t *testing.T) {
	g := newRig(t)
	g.f.spread()
	g.declare(1000, 100_000, "machine")
	g.step() // starts, with the capture before
	must(t, g.op().Active() && len(g.op().Before) > 0, "%+v", g.op())
	g.f.at = 2000
	g.step() // first capture taken in: nothing moves
	g.f.at = 3000
	g.f.stop(1, 2)
	g.clk.Set(time.UnixMilli(3000))
	g.step()
	us := g.units()
	must(t, us[0].Unit == "h1" && us[0].State == store.UnitDown, "%+v", us)
	// The same capture again: nothing moves, nothing is rewritten.
	g.f.start(false, 1, 2)
	g.step()
	must(t, g.units()[0].State == store.UnitDown, "no new capture, no transition: %+v", g.units())
	st, _ := g.r.Current()
	must(t, st.Advice.Kind == AdviceWaitISR, "%+v", st.Advice)
	// Koncierge restarts: the runner is new, the units come from the base.
	g.r = g.newRunner()
	g.f.at = 4000
	g.f.start(false, 1, 2)
	g.step()
	must(t, g.units()[0].State == store.UnitCatchingUp && g.units()[0].Restarts == 1, "%+v", g.units())
	g.f.at = 5000
	g.f.cfgAt = 4500
	g.f.start(true, 1, 2)
	g.f.elect()
	g.step()
	u := g.units()[0]
	must(t, u.State == store.UnitChecked && u.Restarts == 1 && len(u.Checks) > 0, "%+v", u)
	checks := string(u.Checks)
	g.f.at = 6000
	g.step()
	must(t, string(g.units()[0].Checks) == checks && g.units()[0].State == store.UnitChecked, "%+v", g.units()[0])
	st, _ = g.r.Current()
	must(t, st.Advice.Kind == AdviceGo, "%+v", st.Advice)
}

// A cluster with no operation: the step does nothing.
func TestRunnerWithoutOperationDoesNothing(t *testing.T) {
	g := newRig(t)
	g.step()
	if _, ok := g.r.Current(); ok {
		t.Fatal("a current operation from nothing")
	}
}

// An operation that started without a capture takes the first one as its state before.
func TestRunnerFirstCaptureStandsForBefore(t *testing.T) {
	g := newRig(t)
	g.ok = false
	g.declare(1000, 100_000, "machine")
	g.step()
	must(t, len(g.op().Before) == 0, "%+v", g.op())
	g.ok = true
	g.f.at = 2000
	g.step()
	must(t, len(g.op().Before) > 0, "%+v", g.op())
}

// With no new capture for more than three intervals, the advice says it is old.
func TestRunnerAdviceGoesStaleWithoutNewCapture(t *testing.T) {
	g := newRig(t)
	g.declare(1000, 1_000_000, "machine")
	g.step()
	g.f.at = 2000
	g.step()
	st, _ := g.r.Current()
	must(t, st.Advice.Kind != AdviceStale, "%+v", st.Advice)
	g.clk.Set(time.UnixMilli(2000 + 3*30_000))
	g.step()
	st, _ = g.r.Current()
	must(t, st.Advice.Kind != AdviceStale, "not yet over three intervals: %+v", st.Advice)
	g.clk.Set(time.UnixMilli(2000 + 3*30_000 + 1))
	g.step()
	st, _ = g.r.Current()
	must(t, st.Advice.Kind == AdviceStale, "%+v", st.Advice)
}

// Mark writes into the units of the runner while Current copies them: no shared array (run under -race).
func TestRunnerCurrentSharesNothingWithMark(t *testing.T) {
	g := newRig(t)
	g.declare(1000, 100_000, "machine")
	g.step()
	g.f.at = 2000
	g.step()
	st, ok := g.r.Current()
	must(t, ok && len(st.Units) > 0, "%+v", st)
	unit := st.Units[0].Unit
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 50 {
			if _, ok := g.r.Current(); !ok {
				return
			}
		}
	}()
	if err := g.r.Mark(context.Background(), g.id, unit, "u"); err != nil {
		t.Fatal(err)
	}
	<-done
	must(t, st.Units[0].State != store.UnitMarked, "the copy taken before moved: %+v", st.Units[0])
	now, _ := g.r.Current()
	must(t, now.Units[0].State == store.UnitMarked, "%+v", now.Units[0])
}

// A person ends the operation between the read of the step and its lock: the step does not bring it back.
func TestRunnerStepSeesAnEndBetweenReadAndLock(t *testing.T) {
	g := newRig(t)
	g.declare(1000, 100_000, "machine")
	g.step()
	g.f.at = 2000
	g.r.afterRead = func() {
		g.r.afterRead = nil
		if ended, err := g.r.End(context.Background(), g.id, "p"); err != nil || !ended {
			t.Errorf("End: %v %v", ended, err)
		}
	}
	g.step()
	must(t, !g.op().Active() && g.op().EndedBy == store.OperationEndedByPerson, "%+v", g.op())
	if _, ok := g.r.Current(); ok {
		t.Fatal("the ended operation is current again")
	}
}

// An operation declared between the read of the step and its lock has no input read for it: it is not started at that step
// (Before would stay empty), it is at the next one.
func TestRunnerStartsAnOperationDeclaredBetweenReadAndLockAtTheNextStep(t *testing.T) {
	g := newRig(t)
	g.r.afterRead = func() {
		g.r.afterRead = nil
		g.declare(500, 100_000, "machine")
	}
	g.step()
	must(t, g.op().Programmed(), "started at the step that did not read the input: %+v", g.op())
	g.step()
	must(t, g.op().Active() && len(g.op().Before) > 0, "%+v", g.op())
}

// A collection that slowed down is judged by its own rhythm, not by the configured one.
func TestRunnerAdviceFollowsThePaceInForce(t *testing.T) {
	g := newRig(t)
	g.r = New(Deps{Cluster: "c", Store: g.st, Clock: g.clk, EveryMs: 30_000, Interval: func() int64 { return 120_000 },
		Input: func(context.Context) (diag.Input, bool) { return g.f.input(), g.ok }})
	g.declare(1000, 1_000_000, "machine")
	g.f.at = 2000
	g.clk.Set(time.UnixMilli(2000 + 100_000))
	g.step()
	st, _ := g.r.Current()
	must(t, st.Advice.Kind != AdviceStale, "%+v", st.Advice)
}
