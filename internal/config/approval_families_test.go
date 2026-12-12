package config

import (
	"reflect"
	"testing"
)

// The families that make an action wait are those of the list that apply, in its order; an action that none
// matches gives none, and NeedsApproval says the same thing.
func TestApprovalFamiliesOf(t *testing.T) {
	a := Actions{Approval: []string{"destructive", "messages", "topics", "security"}}
	for _, tc := range []struct {
		kind        string
		destructive bool
		want        []string
	}{
		{"topic.replay", true, []string{"destructive", "messages"}},
		{"topic.replay", false, []string{"messages"}},
		{"topic.delete", true, []string{"destructive", "topics"}},
		{"acl.create", false, []string{"security"}},
		{"offsets.reset", false, nil},
	} {
		got := a.ApprovalFamiliesOf(tc.kind, tc.destructive)
		if !reflect.DeepEqual(got, tc.want) || a.NeedsApproval(tc.kind, tc.destructive) != (len(tc.want) > 0) {
			t.Errorf("%s (destructive %v): %v", tc.kind, tc.destructive, got)
		}
	}
	if got := (Actions{Approval: []string{"all"}}).ApprovalFamiliesOf("schema.register", false); !reflect.DeepEqual(got, []string{"all"}) {
		t.Errorf("all: %v", got)
	}
}
