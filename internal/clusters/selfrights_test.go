package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/source"
)

// The sample of groups is drawn among the groups that the collection describes: one whose description failed or was refused is left out, and
// with no topology there is no group to ask about.
func TestTheGroupsToAskAboutAreTheDescribedOnes(t *testing.T) {
	topo := &source.Topology{Groups: []source.Group{{Name: "a"}, {Name: "b", Undescribed: true}, {Name: "c"}}}
	if got := describedGroups(topo); !slices.Equal(got, []string{"a", "c"}) {
		t.Errorf("%v", got)
	}
	if got := describedGroups(&source.Topology{Groups: []source.Group{{Name: "x", Undescribed: true}}}); len(got) != 0 {
		t.Errorf("no group is describable: %v", got)
	}
	if got := describedGroups(nil); got != nil {
		t.Errorf("%v", got)
	}
}
