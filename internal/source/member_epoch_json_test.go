package source

import (
	"encoding/json"
	"testing"
)

// The epoch of a member and its target are written for a group of the consumer protocol, the
// target as {} when the member must give everything up, and not at all for a classic group.
func TestMemberEpochAndTargetInJSON(t *testing.T) {
	epoch := int32(7)
	target := map[string][]int32{"a": {0, 1}}
	empty := map[string][]int32{}
	for _, c := range []struct {
		name string
		m    Member
		want string
	}{
		{"target", Member{ID: "m", MemberEpoch: &epoch, Target: &target}, `{"id":"m","client_id":"","client_host":"","member_epoch":7,"target":{"a":[0,1]}}`},
		{"empty target", Member{ID: "m", MemberEpoch: &epoch, Target: &empty}, `{"id":"m","client_id":"","client_host":"","member_epoch":7,"target":{}}`},
		{"classic", Member{ID: "m"}, `{"id":"m","client_id":"","client_host":""}`},
	} {
		b, err := json.Marshal(c.m)
		if err != nil || string(b) != c.want {
			t.Errorf("%s: %s (%v), want %s", c.name, b, err, c.want)
		}
	}
	b, _ := json.Marshal(Group{Name: "g", Epoch: 3})
	if want := `{"name":"g","state":"","coordinator":0,"epoch":3}`; string(b) != want {
		t.Errorf("group: %s, want %s", b, want)
	}
	b, _ = json.Marshal(Group{Name: "g"})
	if want := `{"name":"g","state":"","coordinator":0}`; string(b) != want {
		t.Errorf("classic group: %s, want %s", b, want)
	}
}
