package operations

import (
	"slices"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

func linkedOf(kind, root string, all bool) *diag.Issue {
	i := iss(kind)
	i.Severity = diag.Warn
	i.Link = &diag.LinkTo{Root: root}
	i.Link.Of, i.Link.Complete, i.Link.Touch = 2, true, 2
	if !all {
		i.Link.Touch = 1
	}
	return i
}

// The three kinds that a stop causes and that lose nothing are expected under an expected root; the others ring.
func TestExpectsLinkedTheThreeKinds(t *testing.T) {
	st := stateOf(t)
	root := iss(diag.KindMachineLost, 1, 2)
	root.Severity = diag.Severe
	for _, k := range linkedKinds {
		u, ok := ExpectsLinked(st, root, linkedOf(k, root.ID, true))
		must(t, ok && slices.Equal(u, []string{"h1"}), "%s %v %v", k, u, ok)
	}
	for _, k := range []string{diag.KindGrowingLag, diag.KindGroupStuck, diag.KindStoppedWithLag, diag.KindGroupEmptied, diag.KindGroupNoPosition,
		diag.KindProducerSilent, diag.KindConnectorFailed, diag.KindRuleCrossed, diag.KindRetentionRisk, diag.KindGroupCoordinatorLost} {
		_, ok := ExpectsLinked(st, root, linkedOf(k, root.ID, true))
		must(t, !ok, "%s was expected", k)
	}
}

// A root that is not expected, an object that does not touch it, a worse problem, a loss: none is expected.
func TestExpectsLinkedWhatTheRootDoesNotCover(t *testing.T) {
	st := stateOf(t)
	root := iss(diag.KindMachineLost, 1, 2)
	root.Severity = diag.Severe
	_, ok := ExpectsLinked(st, root, linkedOf(diag.KindAgentSilent, "other", true))
	must(t, !ok, "another root")
	_, ok = ExpectsLinked(st, root, linkedOf(diag.KindAgentSilent, root.ID, false))
	must(t, !ok, "an object that does not touch the root")
	i := linkedOf(diag.KindAgentSilent, root.ID, true)
	i.Severity = diag.Severe
	root.Severity = diag.Warn
	_, ok = ExpectsLinked(st, root, i)
	must(t, !ok, "worse than the root")
	root.Severity = diag.Severe
	i.Counts.UnderMinISR = 1
	_, ok = ExpectsLinked(st, root, i)
	must(t, !ok, "under the minimum")
	i.Counts.UnderMinISR = 0
	_, ok = ExpectsLinked(st, iss(diag.KindMachineLost, 7, 8), i)
	must(t, !ok, "a root out of the units in progress")
	_, ok = ExpectsLinked(State{}, root, i)
	must(t, !ok, "no operation")
}

// The report lists a linked alert held back, apart from those expected, silenced and sent.
func TestReportListsTheLinkedAlertsHeldBack(t *testing.T) {
	st := stateOf(t)
	eps := []store.Episode{
		{ID: 1, Alert: "growing_lag:g", Kind: "growing_lag", Opened: 200, Closed: 300, Root: 9, RootTouch: 1, RootOf: 1},
		{ID: 2, Alert: "agent_silent:b1", Kind: "agent_silent", Opened: 200},
	}
	rp := BuildReport(ReportInput{Op: st.Op, End: 1000, State: st, Expected: []ExpectedAlert{{ID: "agent_silent:b1", Root: "machine_lost:h1"}}, Episodes: eps})
	must(t, len(rp.Linked) == 1 && rp.Linked[0].ID == 1 && len(rp.Expected) == 1 && rp.Expected[0].ID == 2 && len(rp.Sent) == 0, "%+v", rp)
}
