package diag

import (
	"testing"
	"time"
)

// The summary says how many times the member that moves the most came or went, and nothing when it
// names none.
func TestSummaryCountsTheMovesOfTheTopMember(t *testing.T) {
	ev := []RebalanceEvent{
		{At: ago(40 * time.Minute), Left: []string{"c"}},
		{At: ago(30 * time.Minute), Joined: []string{"c"}},
		{At: ago(20 * time.Minute), Left: []string{"c"}, Joined: []string{"a"}},
	}
	s, _ := rebInput(GroupRebalancing{Source: RebalanceStream, State: "Stable", Events: ev}).RebalancesOf("app")
	if s.TopMember != "c" || s.TopMemberMoves != 3 {
		t.Errorf("top member %q moved %d times, want c, 3", s.TopMember, s.TopMemberMoves)
	}
	s, _ = rebInput(GroupRebalancing{Source: RebalanceStream, State: "Stable", Events: ev[2:]}).RebalancesOf("app")
	if s.TopMember != "" || s.TopMemberMoves != 0 {
		t.Errorf("two members that moved once: %q, %d", s.TopMember, s.TopMemberMoves)
	}
}
