package clusters

import (
	"strings"
	"testing"
)

// The fields of the demotion are refused where they would be read as absent and act on more than was asked.
func TestDemoteFieldsAreRefusedExceptWhereTheyBelong(t *testing.T) {
	cases := []struct {
		name string
		body actionBody
		want string
	}{
		{"away on a move", actionBody{Kind: actMove, Away: []int32{1}}, "away applies to a placement.leaders"},
		{"away empty", actionBody{Kind: actLeaders, Away: []int32{}}, "away is empty"},
		{"away with a topic", actionBody{Kind: actLeaders, Away: []int32{1}, Topic: "t"}, "refused with topic"},
		{"away with topics", actionBody{Kind: actLeaders, Away: []int32{1}, Topics: []string{"t"}}, "refused with topic"},
		{"away with a balance", actionBody{Kind: actLeaders, Away: []int32{1}, Balance: true}, "refused with topic"},
		{"away with parts", actionBody{Kind: actLeaders, Away: []int32{1}, Parts: []topicParts{{Topic: "t", Partitions: []int32{0}}}}, "parts applies"},
		{"away with only", actionBody{Kind: actLeaders, Away: []int32{1}, Only: []int32{0}}, "refused with topic"},
		{"away twice the same broker", actionBody{Kind: actLeaders, Away: []int32{1, 1}}, "named once"},
		{"ready_only on a leaders", actionBody{Kind: actLeaders, ReadyOnly: true}, "ready_only applies to a placement.undo"},
	}
	for _, c := range cases {
		err := checkFields(c.body)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
	if err := checkFields(actionBody{Kind: actLeaders, Away: []int32{1}}); err != nil {
		t.Errorf("a demotion is served by a plan now: %v", err)
	}
	// Changed with step 22 (the plan of an undo reads ready_only): an undo with ready_only passes the fields, and the plan
	// refuses it for a job that is not a demotion (TestDemoteBack...).
	if err := checkFields(actionBody{Kind: actUndo, ReadyOnly: true}); err != nil {
		t.Errorf("ready_only on an undo is served now: %v", err)
	}
	if err := checkFields(actionBody{Kind: actLeaders}); err != nil {
		t.Errorf("a leaders without away: %v", err)
	}
}
