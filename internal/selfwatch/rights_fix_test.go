package selfwatch

import (
	"slices"
	"strings"
	"testing"
)

// A gesture that the configuration closed is shut on purpose: counted apart, its rights shown for information, never missing nor to copy.
func TestAGestureClosedByTheConfigurationIsNotADegradation(t *testing.T) {
	rd := &AuthorizedReading{At: 1, ClusterKnown: true, Cluster: []string{"Describe"}, TopicsKnown: true, Topics: map[string][]string{"a": {"Describe", "Read"}}}
	open := ComputeRights(RightsInput{ID: "a", Started: true, Actions: true, Reading: rd})
	shut := ComputeRights(RightsInput{ID: "a", Started: true, Reading: rd, GesturesShut: true})
	if open.Counts.Shut != 0 || fn(t, open, "leaders").State != FnClosed {
		t.Fatalf("open gestures lacking Alter are closed: %+v", open.Counts)
	}
	writes := 0
	for _, f := range Functions {
		if f.Group == "write" {
			writes++
		}
	}
	if shut.Counts.Shut != writes {
		t.Errorf("%d shut, %d gestures", shut.Counts.Shut, writes)
	}
	for _, id := range []string{"leaders", "placement", "messages-produce"} {
		f := fn(t, shut, id)
		if f.State != FnShut || len(f.Copy) != 0 {
			t.Errorf("%s = %s, copy %v", id, f.State, f.Copy)
		}
	}
	// The rights stay shown for information: what the brokers say is still said.
	if got := fn(t, shut, "leaders").Needs[0].State; got != NeedMissing {
		t.Errorf("the right of a shut gesture stays what it is: %s", got)
	}
	// Alter on the cluster is asked by gestures only: it is neither listed as missing nor offered to copy while they are shut (it is when open).
	for _, m := range shut.Missing {
		if m.Operation == "Alter" {
			t.Errorf("%v is lacking for a shut gesture only: it must not be listed", m)
		}
	}
	for _, line := range shut.Copy {
		if strings.Contains(line, "--cluster") && strings.Contains(line, "Alter") {
			t.Errorf("a line to copy for a shut gesture: %s", line)
		}
	}
	if !slices.Contains(open.Missing, need("Alter", "Cluster")) {
		t.Errorf("opened, the same right is missing: %v", open.Missing)
	}
}

// An account that may not Describe the cluster is answered an empty list: what the list does not hold is then unknown, not missing. Describe
// is missing; an account that holds DescribeConfigs and nothing else must not read as one that may do nothing.
func TestAnAccountWithoutDescribeOnTheClusterHasItsOtherOperationsUnknown(t *testing.T) {
	rd := &AuthorizedReading{At: 1, ClusterKnown: true, Cluster: []string{"DescribeConfigs"}}
	c := ComputeRights(RightsInput{ID: "a", Started: true, Actions: true, Reading: rd})
	if got := fn(t, c, "log-dirs").Needs[0]; got.State != NeedMissing {
		t.Errorf("Describe on the cluster is missing: %+v", got)
	}
	if got := fn(t, c, "broker-configs").Needs[0]; got.State != NeedGranted {
		t.Errorf("DescribeConfigs is listed: %+v", got)
	}
	for _, id := range []string{"leaders", "scram-write", "acl-write", "quotas-write"} {
		f := fn(t, c, id)
		if f.State != FnUnknown || f.Needs[0].State != NeedUnknown || f.Needs[0].Evidence != "" {
			t.Errorf("%s asks a right that the list cannot say: %+v", id, f)
		}
	}
	// The empty list itself: Describe is missing, the rest unknown, and nothing else is proved missing.
	empty := ComputeRights(RightsInput{ID: "a", Started: true, Actions: true, Reading: &AuthorizedReading{At: 1, ClusterKnown: true}})
	for _, m := range empty.Missing {
		if m.Resource == "Cluster" && m.Operation != "Describe" {
			t.Errorf("%v is not proved missing by an empty list", m)
		}
	}
	// With Describe in the list, an absent operation is missing as ever.
	full := ComputeRights(RightsInput{ID: "a", Started: true, Actions: true, Reading: &AuthorizedReading{At: 1, ClusterKnown: true, Cluster: []string{"Describe"}}})
	if got := fn(t, full, "leaders").State; got != FnClosed {
		t.Errorf("Alter is missing when Describe is listed: %s", got)
	}
}

// Create on the cluster is enough to create a topic: Kafka asks it first. Lacking it on the topics is no proof while the cluster is unknown.
func TestCreatingATopicIsPermittedByCreateOnTheCluster(t *testing.T) {
	topics := map[string][]string{"a": {"Describe", "Read"}}
	byCluster := ComputeRights(RightsInput{ID: "a", Started: true, Actions: true, Reading: &AuthorizedReading{At: 1, ClusterKnown: true, Cluster: []string{"Create", "Describe"}, TopicsKnown: true, Topics: topics}})
	if f := fn(t, byCluster, "topic-create"); f.State != FnComplete || len(f.Copy) != 0 {
		t.Errorf("Create on the cluster: %+v", f)
	}
	byTopic := ComputeRights(RightsInput{ID: "a", Started: true, Actions: true, Reading: &AuthorizedReading{At: 1, ClusterKnown: true, Cluster: []string{"Describe"}, TopicsKnown: true, Topics: map[string][]string{"a": {"Create", "Describe"}}}})
	if got := fn(t, byTopic, "topic-create").State; got != FnComplete {
		t.Errorf("Create on the topics: %s", got)
	}
	neither := ComputeRights(RightsInput{ID: "a", Started: true, Actions: true, Reading: &AuthorizedReading{At: 1, ClusterKnown: true, Cluster: []string{"Describe"}, TopicsKnown: true, Topics: topics}})
	if f := fn(t, neither, "topic-create"); f.State != FnClosed || len(f.Copy) != 1 {
		t.Errorf("neither: %+v", f)
	}
	// The cluster is not known (no Describe on it): a topic list without Create proves nothing.
	unknown := ComputeRights(RightsInput{ID: "a", Started: true, Actions: true, Reading: &AuthorizedReading{At: 1, ClusterKnown: true, TopicsKnown: true, Topics: topics}})
	if f := fn(t, unknown, "topic-create"); f.State != FnUnknown || f.Needs[0].State != NeedUnknown {
		t.Errorf("the cluster is out of sight: %+v", f)
	}
}

// A cluster never joined, and the Connect and the registry of a simulated one, are never complete: nothing proves it.
func TestNothingIsCompleteThatNothingProves(t *testing.T) {
	never := ComputeRights(RightsInput{ID: "a", Started: false, Cells: []Cell{{Source: SrcConnect, State: StateOK}, {Source: SrcRegistry, State: StateOK}}})
	for _, id := range []string{"connection", "connect", "registry"} {
		if got := fn(t, never, id).State; got != FnUnknown {
			t.Errorf("never joined: %s = %s", id, got)
		}
	}
	sim := ComputeRights(RightsInput{ID: "a", Sim: true, Started: true, Cells: []Cell{{Source: SrcConnect, State: StateSim}, {Source: SrcRegistry, State: StateSim}}})
	for _, id := range []string{"connect", "registry"} {
		if got := fn(t, sim, id).State; got != FnUnknown {
			t.Errorf("simulated: %s = %s", id, got)
		}
	}
	// A cluster that answers keeps them complete, and a service not configured stays "not used" or "closed" when refused.
	real := ComputeRights(RightsInput{ID: "a", Started: true, Cells: []Cell{{Source: SrcConnect, State: StateOK}, {Source: SrcRegistry, State: StateDenied}}})
	if fn(t, real, "connect").State != FnComplete || fn(t, real, "registry").State != FnClosed || fn(t, real, "connection").State != FnComplete {
		t.Errorf("a real cluster: %+v", real.Counts)
	}
}

// A refusal met on the groups makes Describe partial, never "198 of 198": the groups that answered all hold it, and the count says nothing more.
func TestDescribeOnTheGroupsIsNotACountOfItselfWhenGroupsWereRefused(t *testing.T) {
	groups := map[string][]string{}
	for _, g := range []string{"g1", "g2", "g3"} {
		groups[g] = []string{"Describe", "Read"}
	}
	rd := &AuthorizedReading{At: 1, ClusterKnown: true, Cluster: []string{"Describe"}, GroupsKnown: true, Groups: groups, GroupsAsked: 3, GroupsTotal: 3}
	c := ComputeRights(RightsInput{ID: "a", Started: true, Actions: true, Reading: rd, Refused: []Right{{Operation: "Describe", Resource: "Group"}}})
	n := fn(t, c, "groups").Needs[0]
	if n.State != NeedPartial || n.Evidence != EvidenceRefused || n.Have != 0 || n.Of != 0 {
		t.Errorf("partial without a count: %+v", n)
	}
	// Without refusal it is held by the sample.
	ok := ComputeRights(RightsInput{ID: "a", Started: true, Actions: true, Reading: rd})
	if n := fn(t, ok, "groups").Needs[0]; n.State != NeedGranted {
		t.Errorf("held: %+v", n)
	}
}

// No group to ask about: the rights on the groups stay unknown, whatever the rest says.
func TestNoGroupToAskAboutLeavesTheGroupRightsUnknown(t *testing.T) {
	rd := &AuthorizedReading{At: 1, ClusterKnown: true, Cluster: []string{"Describe"}, TopicsKnown: true, Topics: map[string][]string{"a": {"Describe"}}}
	c := ComputeRights(RightsInput{ID: "a", Started: true, Actions: true, Reading: rd})
	if f := fn(t, c, "groups"); f.State != FnUnknown || f.Needs[0].State != NeedUnknown {
		t.Errorf("groups = %+v", f)
	}
}
