package operations

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// load takes up an operation that is active: after a restart of Koncierge the units come back from the base, the state before
// with them; the previous capture is not known, so no restart is deduced from the first one.
func (r *Runner) load(ctx context.Context, op store.Operation) error {
	units, err := r.d.Store.OperationUnits(ctx, op.ID)
	if err != nil {
		return err
	}
	st := &State{Op: op, Units: units}
	if len(op.Before) > 0 {
		_ = json.Unmarshal(op.Before, &st.Before)
	}
	r.st = st
	r.expected, r.dirty = nil, false
	if len(op.Expected) > 0 {
		_ = json.Unmarshal(op.Expected, &r.expected)
	}
	return nil
}

// capture moves the units along the latest capture when it is newer than the last one taken in.
func (r *Runner) capture(ctx context.Context, now int64, in diag.Input, ok bool) error {
	st := r.st
	if !ok || in.Topology == nil || in.Topology.At <= st.At {
		// No new capture: after three intervals of silence the advice is the one of a while ago, and says so.
		if st.At > 0 && r.d.EveryMs > 0 && now-st.At > staleIntervals*r.d.EveryMs {
			st.Advice = Advice{Kind: AdviceStale}
		}
		return nil
	}
	var scope Scope
	_ = json.Unmarshal(st.Op.Scope, &scope)
	defs := Units(in, st.Op.Unit, scope.Brokers)
	cur := TakeSnapshot(in, r.agents())
	if st.Before.At == 0 { // it started without a capture: the first one stands for the state before
		st.Before = cur
		raw, _ := json.Marshal(cur)
		if err := r.d.Store.SetBefore(ctx, st.Op.ID, raw); err != nil {
			return err
		}
	}
	waiting := st.Advice.Kind == AdviceWaitISR || st.Advice.Kind == AdviceWaitLeaders
	next := Track(in, defs, st.Units, st.Before, st.Cur, cur, st.Op.Parallel, waiting)
	for i := range next {
		if changed(st.Units[i], next[i]) {
			if err := r.d.Store.SetUnit(ctx, next[i]); err != nil {
				return err
			}
		}
	}
	st.Defs, st.Units, st.Cur, st.At = defs, next, cur, in.Topology.At
	st.Within, st.Beyond = Running(next, defs, st.Op.Parallel)
	out := 0
	for _, id := range append(slices.Clone(st.Within), st.Beyond...) {
		for _, d := range defs {
			if d.ID == id {
				out += sum(cur.OutOfISR, d.Brokers)
			}
		}
	}
	st.Samples = append(st.Samples, Sample{At: in.Topology.At, OutOfISR: out})
	for len(st.Samples) > 0 && in.Topology.At-st.Samples[0].At > sampleWindow {
		st.Samples = st.Samples[1:]
	}
	every := r.d.EveryMs
	if r.d.Interval != nil {
		every = r.d.Interval()
	}
	st.Advice = Advise(AdviseInput{In: in, Defs: defs, Units: next, Parallel: st.Op.Parallel, Samples: st.Samples, Now: now, EveryMs: every})
	return nil
}

// changed says whether a unit is to be written again: its check is rewritten when its state changes, not at each capture while
// it waits.
func changed(a, b store.OperationUnit) bool {
	if a.State != b.State || a.Down != b.Down || a.Back != b.Back || a.Synced != b.Synced || a.Restarts != b.Restarts ||
		a.Deduced != b.Deduced || a.Overlap != b.Overlap || a.Early != b.Early || a.MarkedBy != b.MarkedBy {
		return true
	}
	return !bytes.Equal(a.Checks, b.Checks) && b.State != store.UnitCatchingUp
}
