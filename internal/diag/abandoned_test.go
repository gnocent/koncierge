package diag

import (
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/model"
)

// A group stopped for longer than alerts.abandoned_days leaves the color of its family (and of the topics,
// the flow and the list of the groups): it is no longer judged, neither red nor green. It stays listed.
func TestAnAbandonedGroupLeavesTheColorOfItsFamily(t *testing.T) {
	families := model.NewFamilies(config.Families{})
	stateOf := func(in Input, name string) string {
		for _, f := range BuildFamilies(in, families) {
			if f.Name == name {
				return f.State
			}
		}
		t.Fatalf("no family %s", name)
		return ""
	}
	in := flowInput()
	if got := stateOf(in, "orders.eu"); got != StateWarn {
		t.Fatalf("a group stopped with lag: %q", got)
	}
	in.Lags[1].Abandoned = true // analytics
	if got := stateOf(in, "orders.eu"); got != StateOK {
		t.Errorf("analytics abandoned, billing up to date: %q", got)
	}
	if _, st := judge(in.Lags[1], false); st != "" {
		t.Errorf("an abandoned pair is not judged: %q", st)
	}
	if got := GroupStates(in)["analytics"]; got != "" {
		t.Errorf("the list gives it no color: %q", got)
	}
	// It stays listed, with no health.
	for _, r := range TopicReaders(in, "orders.eu.events") {
		if r.Group == "analytics" && (r.Health != "" || r.Lag == nil || *r.Lag != 1998) {
			t.Errorf("analytics among the readers: %+v", r)
		}
	}
	// Alone, a family has no color; one group stopped and recent among abandoned ones still colors it (to watch).
	in.Lags[2].Abandoned, in.Lags[3].Abandoned = true, true
	if got := stateOf(in, "orders.eu"); got != "" {
		t.Errorf("every pair abandoned: %q", got)
	}
	in.Lags = append(in.Lags, GroupLag{Group: "analytics", Topic: "orders.eu.refunds", Lag: 40}, GroupLag{Group: "analytics", Topic: "orders.eu.events", Lag: 7},
		GroupLag{Group: "analytics", Topic: "orders.eu.events", Lag: 8}, GroupLag{Group: "analytics", Topic: "orders.eu.events", Lag: 9})
	for i := 4; i < 7; i++ {
		in.Lags[i].Abandoned = true
	}
	if got := stateOf(in, "orders.eu"); got != StateWarn {
		t.Errorf("the others abandoned and one pair stopped recently: %q", got)
	}
}
