package operations

import (
	"slices"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// A state with h1 (brokers 1, 2) stopped and h3 (5, 6) stopped too, parallelism 1: h1 is within, h3 beyond.
func stateOf(t *testing.T) State {
	t.Helper()
	f := newFake(2)
	defs := Units(f.input(), "machine", []int32{1, 2, 3, 4, 5, 6, 7, 8})
	us := pending(defs)
	us[0] = store.OperationUnit{Unit: "h1", State: store.UnitDown, Down: 100}
	us[2] = store.OperationUnit{Unit: "h3", State: store.UnitDown, Down: 200, Overlap: true}
	within, beyond := Running(us, defs, 1)
	return State{Op: store.Operation{ID: 7, Started: 50, Parallel: 1}, Defs: defs, Units: us, Within: within, Beyond: beyond, Cur: f.snap(nil)}
}

func iss(kind string, brokers ...int32) *diag.Issue {
	return &diag.Issue{ID: kind, Kind: kind, Focus: diag.Focus{Brokers: brokers}}
}

func TestExpectsTheLossOfTheUnitInProgress(t *testing.T) {
	st := stateOf(t)
	u, ok := Expects(st, iss(diag.KindMachineLost, 1, 2))
	must(t, ok && slices.Equal(u, []string{"h1"}), "%v %v", u, ok)
	for _, k := range []string{diag.KindBrokerLost, diag.KindBrokerFenced, diag.KindOutOfISR, diag.KindAgentSilent} {
		_, ok := Expects(st, iss(k, 1))
		must(t, ok, "%s", k)
	}
}

// A loss that puts partitions under their minimum is never expected: it goes out.
func TestAnIssueThatPutsPartitionsUnderTheMinimumIsNotExpected(t *testing.T) {
	st := stateOf(t)
	i := iss(diag.KindMachineLost, 1, 2)
	i.Counts.UnderMinISR = 8
	_, ok := Expects(st, i)
	must(t, !ok, "an under-minimum loss was expected")
	i.Counts.UnderMinISR, i.Counts.Offline = 0, 1
	_, ok = Expects(st, i)
	must(t, !ok, "an offline loss was expected")
}

// A rack lost with one broker out of the unit in progress goes out; so does the second machine of the same capture.
func TestOnlyWhatTheUnitsInProgressExplain(t *testing.T) {
	st := stateOf(t)
	_, ok := Expects(st, iss(diag.KindRackLost, 1, 2, 3, 4))
	must(t, !ok, "a rack with brokers out of the unit")
	_, ok = Expects(st, iss(diag.KindMachineLost, 5, 6))
	must(t, !ok, "the second machine, beyond the parallelism")
	_, ok = Expects(st, iss(diag.KindMachineLost, 1, 2, 5, 6))
	must(t, !ok, "two machines in one alert")
	_, ok = Expects(st, iss(diag.KindMachineLost, 7, 8))
	must(t, !ok, "a machine out of the units in progress")
}

func TestBrokerMuteOnlyForABrokerThatLeadsNothing(t *testing.T) {
	st := stateOf(t)
	_, ok := Expects(st, iss(diag.KindBrokerMute, 1))
	must(t, st.Cur.Leaders[1] > 0 && !ok, "a mute broker that still leads was expected")
	st.Cur.Leaders[1] = 0
	_, ok = Expects(st, iss(diag.KindBrokerMute, 1))
	must(t, ok, "a mute broker that leads nothing")
}

func TestNeverExpectedKinds(t *testing.T) {
	st := stateOf(t)
	for _, k := range []string{diag.KindOffline, diag.KindUnderMinISR, diag.KindCollectionFailed, "isr_shrunk", diag.KindDiskFull} {
		_, ok := Expects(st, iss(k, 1))
		must(t, !ok, "%s", k)
	}
	_, ok := Expects(st, iss(diag.KindLeadersNotPreferred))
	must(t, ok, "the leaders that are not the preferred ones are expected in the window")
	st.Op.Ended = 99
	_, ok = Expects(st, iss(diag.KindMachineLost, 1, 2))
	must(t, !ok, "an ended operation expects nothing")
}

func TestExpectedEvents(t *testing.T) {
	st := stateOf(t)
	ev := func(typ, subject string, at int64) store.Event {
		return store.Event{Type: typ, Subject: subject, TsHi: at}
	}
	must(t, ExpectsEvent(st, ev(store.EvBrokerLeft, "1", 100), 500), "broker_left of the unit")
	must(t, ExpectsEvent(st, ev(store.EvBrokerJoined, "2", 300), 500), "broker_joined of the unit")
	must(t, ExpectsEvent(st, ev(store.EvBrokerRestarted, "2", 300), 500), "the restart of a broker of the unit in maintenance")
	must(t, !ExpectsEvent(st, ev(store.EvBrokerRestarted, "3", 300), 500), "the restart of a broker of no unit down")
	must(t, !ExpectsEvent(st, ev(store.EvBrokerLogDirsChanged, "2", 300), 500), "a change of directories is never expected")
	must(t, !ExpectsEvent(st, ev(store.EvBrokerLeft, "3", 100), 500), "a broker of no unit down")
	must(t, !ExpectsEvent(st, ev(store.EvBrokerLeft, "5", 200), 500), "a unit beyond the parallelism")
	must(t, !ExpectsEvent(st, ev(store.EvBrokerLeft, "1", 100-eventSlack-1), 500), "before the unit went down")
	must(t, ExpectsEvent(st, ev(store.EvLeaderChanged, "t/0", 200), 500), "leader_changed in the window")
	must(t, !ExpectsEvent(st, ev(store.EvLeaderChanged, "t/0", st.Op.Started-eventSlack-1), 500), "leader_changed before the window")
	must(t, !ExpectsEvent(st, ev("isr_shrunk", "t/0", 200), 500), "isr events never")
}

// h1 is checked (no longer in progress), h3 still stopped: h3 went beyond the parallelism for good, nothing is expected of it.
func TestNothingIsExpectedBeyondTheParallelismEvenOnceAnotherUnitIsChecked(t *testing.T) {
	st := stateOf(t)
	st.Units[0].State = store.UnitChecked
	st.Within, st.Beyond = Running(st.Units, st.Defs, 1)
	must(t, slices.Equal(st.Within, []string{"h3"}), "h3 now the only one in progress: %v", st.Within)
	_, ok := Expects(st, iss(diag.KindMachineLost, 5, 6))
	must(t, !ok, "h3 is beyond the parallelism, it was expected")
}

// The mix of versions is expected during a version_upgrade only, and it rings again when the operation ends or is another kind.
func TestTheMixOfVersionsIsExpectedDuringAVersionUpgradeOnly(t *testing.T) {
	st := stateOf(t)
	mixed := &diag.Issue{ID: diag.KindBrokersVersionsMixed, Kind: diag.KindBrokersVersionsMixed}
	_, ok := Expects(st, mixed)
	must(t, !ok, "expected during %q", st.Op.Kind)
	st.Op.Kind = store.OperationVersionUpgrade
	u, ok := Expects(st, mixed)
	must(t, ok && len(u) == 0, "%v %v", u, ok)
	st.Op.Ended = 900
	_, ok = Expects(st, mixed)
	must(t, !ok, "expected after the end")
}

// The change of version of a broker is part of a version_upgrade from its start (with the slack), and of no other operation.
func TestTheChangeOfVersionIsExpectedDuringAVersionUpgradeOnly(t *testing.T) {
	st := stateOf(t)
	ev := store.Event{Type: store.EvBrokerReleaseChanged, Subject: "1", TsHi: 100}
	must(t, !ExpectsEvent(st, ev, 1000), "expected during %q", st.Op.Kind)
	st.Op.Kind = store.OperationVersionUpgrade
	must(t, ExpectsEvent(st, ev, 1000), "not expected in a version_upgrade")
	ev.TsHi = st.Op.Started - eventSlack - 1
	must(t, !ExpectsEvent(st, ev, 1000), "expected before the start")
}

// The leaders still held by a broker set aside are expected while a declared operation covers it, and only then.
func TestLeadershipAwayIsExpectedForTheBrokersTheOperationCovers(t *testing.T) {
	st := stateOf(t)
	u, ok := Expects(st, iss(diag.KindLeadershipAway, 1))
	must(t, ok && slices.Equal(u, []string{"h1"}), "%v %v", u, ok)
	u, ok = Expects(st, iss(diag.KindLeadershipAway, 3, 5)) // not down yet, or beyond: still covered
	must(t, ok && slices.Equal(u, []string{"h2", "h3"}), "%v %v", u, ok)
	_, ok = Expects(st, iss(diag.KindLeadershipAway, 1, 99)) // one broker is outside the operation
	must(t, !ok, "a broker outside the operation")
	_, ok = Expects(st, iss(diag.KindLeadershipAway))
	must(t, !ok, "no broker")
	st.Op.Ended = 900
	_, ok = Expects(st, iss(diag.KindLeadershipAway, 1))
	must(t, !ok, "after the end")
}
