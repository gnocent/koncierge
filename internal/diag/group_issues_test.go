package diag

import (
	"fmt"
	"testing"

	"koncierge/internal/source"
)

// The groups that lost their coordinator make one problem: severe when a partition has no leader, a warning when the broker is
// set aside; its focus names the brokers that coordinated them.
func TestCoordinatorLostIsOneProblemWithTheBrokersThatCoordinated(t *testing.T) {
	in := Input{Topology: &source.Topology{}, CoordLost: []CoordLost{
		{Group: "b", Broker: 3, Cause: CoordAside, Since: 50}, {Group: "a", Broker: 3, Cause: CoordAside, Since: 40}, {Group: "c", Broker: -1, Cause: CoordAside, Since: 60}}}
	is, ok := coordinatorLostIssue(in)
	if !ok || is.Kind != KindGroupCoordinatorLost || is.Severity != Warn || is.Since != 40 || is.Total != 3 || len(is.Focus.Brokers) != 1 || is.Focus.Brokers[0] != 3 {
		t.Fatalf("%+v", is)
	}
	if is.Items[0].Name != "a" || is.Items[0].Broker == nil || is.Items[2].Broker != nil || is.Items[0].Cause != CoordAside {
		t.Errorf("%+v", is.Items)
	}
	in.CoordLost = append(in.CoordLost, CoordLost{Group: "d", Broker: 4, Cause: CoordNoLeader, Since: 70})
	if is, _ := coordinatorLostIssue(in); is.Severity != Severe || len(is.Focus.Brokers) != 2 {
		t.Errorf("a partition without leader: %+v", is)
	}
	if _, ok := coordinatorLostIssue(Input{Topology: &source.Topology{}}); ok {
		t.Error("nothing lost")
	}
	if got := ItemsOf(KindGroupCoordinatorLost); got != ItemsGroups {
		t.Errorf("items %q", got)
	}
}

func TestUnbalancedIsInfoWithTheBusiestFirst(t *testing.T) {
	x1, x2 := 2.5, 1.6
	is, ok := UnbalancedIssue(Input{Topology: &source.Topology{}}, []UnbalancedGroup{{Name: "a", X: &x2, Cause: CauseAssignment, Since: 9}, {Name: "b", X: &x1, Cause: CausePartitions, Since: 5}, {Name: "i", Cause: "idle", Since: 7}})
	if !ok || is.Severity != Info || is.Since != 5 || is.Items[0].Name != "b" || is.Items[0].Value != 250 || is.Items[2].Name != "i" || is.Items[2].Cause != "idle" {
		t.Fatalf("%+v", is)
	}
	if _, ok := UnbalancedIssue(Input{}, nil); ok {
		t.Error("none")
	}
}

func TestEagerRebalancesIsInfoWithTheMostRebalancedFirst(t *testing.T) {
	is, ok := EagerIssue(Input{Topology: &source.Topology{}}, []EagerGroup{{Name: "a", Count: 7}, {Name: "b", Count: 31}, {Name: "c", Count: 12}})
	if !ok || is.Kind != KindEagerRebalances || is.ID != KindEagerRebalances || is.Severity != Info || is.Total != 3 || is.Items[0].Name != "b" || is.Items[0].Value != 31 || is.Items[2].Name != "a" {
		t.Fatalf("%+v", is)
	}
	if len(is.Focus.Groups) != 3 || is.Focus.Groups[0] != "b" {
		t.Errorf("focus %+v", is.Focus)
	}
	if _, ok := EagerIssue(Input{}, nil); ok {
		t.Error("none")
	}
	if got := ItemsOf(KindEagerRebalances); got != ItemsGroups {
		t.Errorf("items %q", got)
	}
	if got := ClassOf(KindEagerRebalances); got != LinkNever || !HasLinkClass(KindEagerRebalances) {
		t.Errorf("class %v", got)
	}
}

// A pass with a root keeps the names of all the groups that lost their coordinator: without them the problem is never judged
// as linked (D3, D5) and never marked.
func TestCoordinatorLostKeepsAllItsGroupsWhenThePassHasARoot(t *testing.T) {
	var lost []CoordLost
	for i := 0; i < maxItems+5; i++ {
		lost = append(lost, CoordLost{Group: fmt.Sprintf("g%03d", i), Broker: 3, Cause: CoordAside, Since: 10})
	}
	in, root, _ := corrInput(t, true)
	in.CoordLost = lost
	in.KeepObjects = true
	is, ok := coordinatorLostIssue(in)
	if !ok || len(is.Objects) != maxItems+5 || len(is.Items) != maxItems {
		t.Fatalf("objects %d items %d", len(is.Objects), len(is.Items))
	}
	if got := in.TouchOf(root, is, nil); !got.All() {
		t.Errorf("%+v", got)
	}
	in.KeepObjects = false
	if is, _ := coordinatorLostIssue(in); is.Objects != nil {
		t.Error("names kept without a root")
	}
}
