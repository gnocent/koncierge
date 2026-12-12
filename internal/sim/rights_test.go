package sim

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"testing"
)

// The preset refuse is read by an account that may not describe the groups: the reading says it in the line the source writes for such a
// refusal (the health of Koncierge reads it there), and the cluster itself is the small one, untouched.
func TestThePresetRefuseSaysThatTheGroupsAreRefused(t *testing.T) {
	c, _ := preset(t, "small")
	r := NewRestricted(c)
	topo, err := r.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`^members: (\d+) refused: GROUP_AUTHORIZATION_FAILED: .+`)
	var found bool
	for _, l := range topo.Errors {
		if re.MatchString(l) {
			found = true
		}
	}
	if !found || len(topo.Groups) == 0 {
		t.Errorf("errors %v, %d groups", topo.Errors, len(topo.Groups))
	}
	plain, err := c.Topology(context.Background())
	if err != nil || len(plain.Errors) != 0 {
		t.Errorf("the simulator itself is touched: %v %v", plain.Errors, err)
	}
}

// The brokers of the preset refuse say what the account may do: describe and read the cluster and its topics, no gesture, and nothing about
// the groups (the account may not describe them); the sample of groups is bounded at 200 and said.
func TestThePresetRefuseSaysWhatTheAccountMayDo(t *testing.T) {
	c, _ := preset(t, "small")
	r := NewRestricted(c)
	groups := make([]string, 0, 300)
	for i := 0; i < 300; i++ {
		groups = append(groups, fmt.Sprintf("g%03d", i))
	}
	ops, err := r.AuthorizedOperations(context.Background(), groups)
	if err != nil {
		t.Fatal(err)
	}
	if !ops.ClusterKnown || !slices.Contains(ops.Cluster, "Describe") || slices.Contains(ops.Cluster, "Alter") {
		t.Errorf("cluster %v", ops.Cluster)
	}
	if !ops.TopicsKnown || len(ops.Topics) == 0 {
		t.Fatalf("topics %v", ops.Topics)
	}
	for name, o := range ops.Topics {
		if !slices.Contains(o, "Read") || slices.Contains(o, "Write") {
			t.Errorf("%s: %v", name, o)
		}
	}
	if ops.GroupsKnown || ops.GroupsTotal != 300 || ops.GroupsAsked != 200 {
		t.Errorf("groups: known %v, %d of %d", ops.GroupsKnown, ops.GroupsAsked, ops.GroupsTotal)
	}
}
