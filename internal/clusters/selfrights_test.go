package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/config"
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

// The account of the rights is the principal of the configuration; without one it is not known, and nothing is said of super.users.
func TestTheRightsTargetNamesTheAccount(t *testing.T) {
	if got := (&Cluster{Cfg: config.Cluster{Principal: "CN=kc"}}).rightsTarget().Account; got != "User:CN=kc" {
		t.Errorf("%q", got)
	}
	if tg := (&Cluster{}).rightsTarget(); tg.Account != "" || tg.SuperUser != nil {
		t.Errorf("%+v", tg)
	}
}

func TestTheRightsSuperUserIsNeverGuessed(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{Config: map[string]string{"super.users": "User:kc;User:admin"}}}}
	if v := superUserOf(topo, "User:kc"); v == nil || !*v {
		t.Errorf("in the list: %v", v)
	}
	if v := superUserOf(topo, "User:other"); v == nil || *v {
		t.Errorf("not in the list: %v", v)
	}
	if v := superUserOf(topo, ""); v != nil {
		t.Errorf("no account: %v", *v)
	}
	if v := superUserOf(&source.Topology{}, "User:kc"); v != nil {
		t.Errorf("the brokers do not say: %v", *v)
	}
}
