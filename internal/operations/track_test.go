package operations

import (
	"slices"
	"testing"

	"koncierge/internal/store"
)

func pending(defs []UnitDef) []store.OperationUnit {
	var out []store.OperationUnit
	for _, d := range defs {
		out = append(out, store.OperationUnit{Unit: d.ID, State: store.UnitPending})
	}
	return out
}

func unit(us []store.OperationUnit, id string) store.OperationUnit {
	for _, u := range us {
		if u.Unit == id {
			return u
		}
	}
	return store.OperationUnit{}
}

func TestUnitsOfAScope(t *testing.T) {
	f := newFake(2)
	all := []int32{1, 2, 3, 4, 5, 6, 7, 8}
	d := Units(f.input(), "machine", all)
	must(t, len(d) == 4 && d[0].ID == "h1" && slices.Equal(d[0].Brokers, []int32{1, 2}) && d[0].Rack == "a" && d[2].Rack == "b", "%+v", d)
	d = Units(f.input(), "broker", []int32{3, 1})
	must(t, len(d) == 2 && d[0].ID == "1" && d[1].ID == "3", "%+v", d)
	d = Units(f.input(), "rack", all)
	must(t, len(d) == 2 && d[0].ID == "a" && len(d[0].Brokers) == 4, "%+v", d)
}

// A machine goes down, comes back, its replicas rejoin: down, catching up, checked.
func TestTrackMachineStoppedThenUpToDate(t *testing.T) {
	f := newFake(2)
	f.cfgAt = 500
	defs := Units(f.input(), "machine", []int32{1, 2, 3, 4, 5, 6, 7, 8})
	before := f.snap(nil)
	us := pending(defs)
	prev := before
	step := func(waiting bool) {
		cur := f.snap(nil)
		us = Track(f.input(), defs, us, before, prev, cur, 1, waiting)
		prev = cur
	}
	f.at = 2000
	f.stop(1, 2)
	step(false)
	must(t, unit(us, "h1").State == store.UnitDown && unit(us, "h1").Down == 2000 && unit(us, "h1").Restarts == 1 && unit(us, "h2").State == store.UnitPending, "%+v", us)
	f.at = 3000
	f.start(false, 1, 2)
	step(false)
	must(t, unit(us, "h1").State == store.UnitCatchingUp && unit(us, "h1").Back == 3000, "%+v", us)
	f.at = 4000
	f.cfgAt = 3500
	f.start(true, 1, 2)
	f.elect()
	step(false)
	u := unit(us, "h1")
	must(t, u.State == store.UnitChecked && u.Synced == 4000 && len(u.Checks) > 0 && !u.Deduced && !u.Overlap, "%+v", u)
}

// A restart shorter than a capture is deduced from the leaders and the ISR.
func TestTrackRestartBetweenTwoCapturesIsDeduced(t *testing.T) {
	f := newFake(2)
	f.cfgAt = 500
	defs := Units(f.input(), "machine", []int32{1, 2, 3, 4, 5, 6, 7, 8})
	before := f.snap(nil)
	us := pending(defs)
	// The machine went down and came back between two captures: leaders gone, replicas out of the ISR, brokers listed.
	f.stop(1, 2)
	f.start(false, 1, 2)
	f.at = 2000
	us = Track(f.input(), defs, us, before, before, f.snap(nil), 1, false)
	u := unit(us, "h1")
	must(t, u.State == store.UnitCatchingUp && u.Deduced && u.Restarts == 1, "%+v", u)
	must(t, unit(us, "h2").State == store.UnitPending, "%+v", us)
	// Without a previous capture, nothing is deduced.
	us = Track(f.input(), defs, pending(defs), before, Snapshot{}, f.snap(nil), 1, false)
	must(t, unit(us, "h1").State == store.UnitPending, "%+v", us)
}

// Two machines in the same capture, parallelism 1: the first by id is within, the second is beyond, for good.
func TestTrackTwoMachinesInOneCapture(t *testing.T) {
	f := newFake(2)
	defs := Units(f.input(), "machine", []int32{1, 2, 3, 4, 5, 6, 7, 8})
	before := f.snap(nil)
	f.at = 2000
	f.stop(5, 6, 1, 2)
	us := Track(f.input(), defs, pending(defs), before, before, f.snap(nil), 1, true)
	within, beyond := Running(us, defs, 1)
	must(t, slices.Equal(within, []string{"h1"}) && slices.Equal(beyond, []string{"h3"}), "%v %v", within, beyond)
	must(t, !unit(us, "h1").Overlap && unit(us, "h3").Overlap && unit(us, "h3").Early, "%+v", us)
	// Two in the same rack with parallelism 2 are within; a third in another rack is beyond.
	f.stop(3, 4)
	us = Track(f.input(), defs, pending(defs), before, before, f.snap(nil), 2, false)
	within, beyond = Running(us, defs, 2)
	must(t, slices.Equal(within, []string{"h1", "h2"}) && slices.Equal(beyond, []string{"h3"}), "%v %v", within, beyond)
}

// A broker outside the scope is ignored, even down.
func TestTrackIgnoresBrokersOutOfScope(t *testing.T) {
	f := newFake(2)
	defs := Units(f.input(), "broker", []int32{1, 2})
	before := f.snap(nil)
	f.at = 2000
	f.stop(7)
	us := Track(f.input(), defs, pending(defs), before, before, f.snap(nil), 1, false)
	must(t, unit(us, "1").State == store.UnitPending && unit(us, "2").State == store.UnitPending && len(us) == 2, "%+v", us)
}

// A unit restarted twice counts both.
func TestTrackSeveralRestarts(t *testing.T) {
	f := newFake(2)
	f.cfgAt = 500
	defs := Units(f.input(), "broker", []int32{1})
	before := f.snap(nil)
	us := pending(defs)
	prev := before
	step := func() {
		cur := f.snap(nil)
		us = Track(f.input(), defs, us, before, prev, cur, 1, false)
		prev = cur
	}
	for round := range 2 {
		f.at += 1000
		f.stop(1)
		step()
		f.at += 1000
		f.start(true, 1)
		f.elect()
		f.cfgAt = f.at
		step()
		step()
		must(t, unit(us, "1").State == store.UnitChecked && unit(us, "1").Restarts == round+1, "round %d: %+v", round, us)
	}
}

// A unit that a person marked done stays so: a later stop of its brokers does not make it a restart again.
func TestTrackLeavesAMarkedUnitAlone(t *testing.T) {
	f := newFake(2)
	defs := Units(f.input(), "machine", []int32{1, 2, 3, 4, 5, 6, 7, 8})
	before := f.snap(nil)
	us := pending(defs)
	us[0].State, us[0].MarkedBy = store.UnitMarked, "me"
	f.at = 2000
	f.stop(1, 2)
	us = Track(f.input(), defs, us, before, before, f.snap(nil), 1, false)
	u := unit(us, "h1")
	must(t, u.State == store.UnitMarked && u.Restarts == 0 && u.Down == 0, "%+v", u)
}
