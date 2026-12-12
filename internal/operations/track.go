package operations

import (
	"encoding/json"
	"slices"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// deducedShare is the part of its leaders that a unit must have lost between two captures to be taken for restarted without
// having been seen down: a restart shorter than the interval of the captures.
const deducedShare = 0.9

// Track moves the units of an operation along one new capture. before is the state at the start of the operation, prev the
// one of the previous capture (At == 0: none), cur the one of this capture. parallel is the one declared; waiting says that the
// advice at the previous capture was to wait (a unit that goes down then is marked early). It gives the units as they now are,
// in the order they came; the caller writes those that changed. The units outside the scope are not in `units`: they are ignored.
func Track(in diag.Input, defs []UnitDef, units []store.OperationUnit, before, prev, cur Snapshot, parallel int, waiting bool) []store.OperationUnit {
	m := diag.BuildMap(in)
	lost := map[int32]bool{}
	for _, r := range m.Racks {
		for _, mc := range r.Machines {
			for _, b := range mc.Brokers {
				if b.Lost || b.Fenced || b.StaleSince > 0 {
					lost[b.ID] = true
				}
			}
		}
	}
	def := map[string]UnitDef{}
	for _, d := range defs {
		def[d.ID] = d
	}
	now := cur.At
	out := slices.Clone(units)
	for i := range out {
		u := &out[i]
		d, ok := def[u.Unit]
		if !ok || u.State == store.UnitMarked { // a unit a person judged done is not followed any more
			continue
		}
		down := slices.ContainsFunc(d.Brokers, func(b int32) bool { return lost[b] })
		switch {
		case down && u.State != store.UnitDown:
			u.State, u.Down, u.Back, u.Synced, u.Checks = store.UnitDown, now, 0, 0, nil
			u.Restarts++
			u.Early = u.Early || waiting
		case !down && u.State == store.UnitDown:
			u.State, u.Back = store.UnitCatchingUp, now
		case !down && prev.At > 0 && (u.State == store.UnitPending || u.State == store.UnitChecked || u.State == store.UnitWorse) && deduced(d, prev, cur):
			u.State, u.Down, u.Back, u.Synced, u.Checks = store.UnitCatchingUp, now, now, 0, nil
			u.Restarts++
			u.Deduced = true
		}
		if u.State == store.UnitCatchingUp && !down && sum(cur.OutOfISR, d.Brokers) == 0 {
			if u.Synced == 0 {
				u.Synced = now
			}
			c := Check(before, cur, d, u.Back, u.Synced)
			if c.Verdict != VerdictWait {
				u.State = store.UnitChecked
				if c.Verdict == VerdictWorse {
					u.State = store.UnitWorse
				}
			}
			u.Checks, _ = json.Marshal(c)
		}
	}
	// Beyond the parallelism: every unit in progress that the declaration does not cover is marked, for good.
	_, beyond := Running(out, defs, parallel)
	for i := range out {
		if slices.Contains(beyond, out[i].Unit) {
			out[i].Overlap = true
		}
	}
	return out
}

// deduced says that a unit, up in both captures, lost almost all its leaders between them while replicas left the ISR: it was
// restarted between two captures.
func deduced(d UnitDef, prev, cur Snapshot) bool {
	pl, cl := sum(prev.Leaders, d.Brokers), sum(cur.Leaders, d.Brokers)
	return pl > 0 && float64(cl) <= float64(pl)*(1-deducedShare) && sum(cur.OutOfISR, d.Brokers) > sum(prev.OutOfISR, d.Brokers)
}
