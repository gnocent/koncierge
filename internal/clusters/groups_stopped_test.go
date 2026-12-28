package clusters

import (
	"testing"

	"koncierge/internal/source"
)

// The map and the summary count the stopped consumer groups by the rule of the board of the groups: a group with a
// member is read, a group that could not be described is not known to be stopped.
func TestStoppedGroupsCountsByTheRuleOfTheBoard(t *testing.T) {
	groups := []source.Group{
		{Name: "read", ProtocolType: "consumer", Members: []source.Member{{ID: "m"}}},
		{Name: "idle", ProtocolType: "consumer"},
		{Name: "unknown", ProtocolType: "consumer", Undescribed: true},
	}
	if got := countStopped(groups, nil, false); got != 1 {
		t.Fatalf("countStopped = %d, want 1 (only the group without member)", got)
	}
}
