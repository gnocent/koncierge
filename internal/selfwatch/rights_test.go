package selfwatch

import (
	"strings"
	"testing"
)

func fn(t *testing.T, c ClusterRights, id string) FunctionRights {
	t.Helper()
	for _, f := range c.Functions {
		if f.ID == id {
			return f
		}
	}
	t.Fatalf("function %s not in the answer", id)
	return FunctionRights{}
}

// Without a reading nothing can be established: every function that asks an ACL is unknown, none is missing, and no line is offered to copy.
func TestRightsWithoutAReadingAreUnknownNeverMissing(t *testing.T) {
	c := ComputeRights(RightsInput{ID: "a", Name: "A", Sim: true, Started: true})
	if len(c.Missing) != 0 || len(c.Copy) != 0 || c.Counts.Closed != 0 || c.Counts.Degraded != 0 {
		t.Fatalf("a right that cannot be read is not missing: %+v", c.Counts)
	}
	if got := fn(t, c, "groups").State; got != FnUnknown {
		t.Errorf("groups = %s", got)
	}
	if got := fn(t, c, "connection").State; got != FnComplete {
		t.Errorf("the connection asks nothing: %s", got)
	}
	if len(c.Functions) != len(Functions) {
		t.Errorf("%d functions for %d in the table", len(c.Functions), len(Functions))
	}
}

// What the brokers authorize gives complete, degraded and closed; what they do not report stays unknown.
func TestRightsFromTheAuthorizedOperations(t *testing.T) {
	rd := &AuthorizedReading{At: 1, ClusterKnown: true, Cluster: []string{"Describe", "DescribeConfigs"},
		TopicsKnown: true, Topics: map[string][]string{"a": {"Describe", "DescribeConfigs", "Read"}, "b": {"Describe", "DescribeConfigs"}},
		GroupsKnown: true, Groups: map[string][]string{"g1": {"Describe", "Read"}, "g2": {"Describe"}}, GroupsAsked: 2, GroupsTotal: 500}
	c := ComputeRights(RightsInput{ID: "a", Started: true, Reading: rd})
	if got := fn(t, c, "log-dirs").State; got != FnComplete { // Describe on Cluster
		t.Errorf("log-dirs = %s", got)
	}
	if got := fn(t, c, "leaders").State; got != FnClosed { // Alter on Cluster
		t.Errorf("leaders = %s", got)
	}
	if got := fn(t, c, "placement").State; got != FnDegraded { // Describe held, Alter missing
		t.Errorf("placement = %s", got)
	}
	// Read on Topic is held by one topic of two: partial, with the count.
	f := fn(t, c, "messages-read")
	if f.State != FnDegraded || f.Needs[0].State != NeedPartial || f.Needs[0].Have != 1 || f.Needs[0].Of != 2 {
		t.Errorf("messages-read = %+v", f)
	}
	// Describe on Topic is held by every topic that is seen.
	if got := fn(t, c, "topic-configs").State; got != FnComplete {
		t.Errorf("topic-configs = %s (DescribeConfigs on both)", got)
	}
	// Read on Group: one group of two; a sample of 2 out of 500 is said.
	if f := fn(t, c, "offsets-write"); f.Needs[0].State != NeedPartial || f.Needs[0].Of != 2 {
		t.Errorf("offsets-write = %+v", f)
	}
	if c.GroupsAsked != 2 || c.GroupsTotal != 500 || c.Topics != 2 {
		t.Errorf("sample %d of %d, %d topics", c.GroupsAsked, c.GroupsTotal, c.Topics)
	}
}

// A part that the brokers did not report is unknown, whatever the rest says: a named topic that is not listed, an empty answer.
func TestAPartThatIsNotReportedIsUnknown(t *testing.T) {
	rd := &AuthorizedReading{At: 1, ClusterKnown: true, Cluster: []string{"Describe"}, TopicsKnown: true, Topics: map[string][]string{"a": {"Describe"}}}
	c := ComputeRights(RightsInput{ID: "a", Started: true, Reading: rd})
	if got := fn(t, c, "offsets-stream").Needs[0]; got.State != NeedUnknown { // __consumer_offsets is not listed
		t.Errorf("a topic that is not described is unknown: %+v", got)
	}
	if got := fn(t, c, "groups").State; got != FnUnknown {
		t.Errorf("groups = %s", got)
	}
}

// A refusal that the collection met proves a right missing, even where the brokers said nothing, and turns a granted one into a partial one.
func TestARefusalMetByTheCollectionIsAProof(t *testing.T) {
	rd := &AuthorizedReading{At: 1, ClusterKnown: true, Cluster: []string{"Describe"}, TopicsKnown: true, Topics: map[string][]string{"a": {"Describe"}}}
	c := ComputeRights(RightsInput{ID: "a", Started: true, Reading: rd, Refused: []Right{{Operation: "Describe", Resource: "Group"}, {Operation: "Describe", Resource: "Topic"}}})
	g := fn(t, c, "groups")
	if g.State != FnClosed || g.Needs[0].State != NeedMissing || g.Needs[0].Evidence != EvidenceRefused {
		t.Errorf("groups = %+v", g)
	}
	if go1 := fn(t, c, "group-offsets"); go1.State != FnDegraded {
		t.Errorf("group-offsets = %+v", go1) // Describe on Topic (partial) and Describe on Group (missing): not every right is missing
	}
	if m := fn(t, c, "metadata").Needs[0]; m.State != NeedPartial {
		t.Errorf("metadata = %+v", m)
	}
}

// The services that ask no ACL are judged by their source: refused is closed, not configured is off.
func TestTheServicesAreJudgedByTheirSource(t *testing.T) {
	c := ComputeRights(RightsInput{ID: "a", Started: true, Cells: []Cell{{Source: SrcConnect, State: StateDenied}, {Source: SrcRegistry, State: StateOff}}})
	if got := fn(t, c, "connect").State; got != FnClosed {
		t.Errorf("connect = %s", got)
	}
	if got := fn(t, c, "registry").State; got != FnOff {
		t.Errorf("registry = %s", got)
	}
}

// The lines to copy: one per resource, the operations together, a placeholder for the account, never a topic wildcard written as a name.
func TestTheLinesToCopy(t *testing.T) {
	lines := ACLLines([]Need{{"Describe", "Group", ""}, {"Read", "Group", ""}, {"Alter", "Cluster", ""}, {"Describe", "Cluster", ""}, {"Read", "Topic", "__consumer_offsets"}, {"Read", "Topic", "*"}})
	want := []string{
		"kafka-acls.sh --bootstrap-server <broker:port> --add --allow-principal User:<compte de Koncierge> --operation Alter --operation Describe --cluster",
		"kafka-acls.sh --bootstrap-server <broker:port> --add --allow-principal User:<compte de Koncierge> --operation Read --topic '*'",
		"kafka-acls.sh --bootstrap-server <broker:port> --add --allow-principal User:<compte de Koncierge> --operation Read --topic __consumer_offsets",
		"kafka-acls.sh --bootstrap-server <broker:port> --add --allow-principal User:<compte de Koncierge> --operation Describe --operation Read --group '*'",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}

// The function that reads the topic of the registry asks its rights on the topic that the cluster sets; a refusal proves both missing and
// gives the lines to copy; no topic set, the function is off and asks nothing.
func TestSchemaHistoryAsksItsRightsOnTheTopicOfTheCluster(t *testing.T) {
	c := ComputeRights(RightsInput{ID: "a", Started: true, SchemaTopic: "registry-store"})
	f := fn(t, c, "schema-history")
	if f.State != FnUnknown || len(f.Needs) != 2 || f.Needs[0].Name != "registry-store" || f.Needs[1].Name != "registry-store" {
		t.Fatalf("%+v", f)
	}
	c = ComputeRights(RightsInput{ID: "a", Started: true, SchemaTopic: "_schemas", SchemaDenied: true})
	f = fn(t, c, "schema-history")
	if f.State != FnClosed || f.Needs[0].State != NeedMissing || f.Needs[1].State != NeedMissing || f.Needs[0].Evidence != EvidenceRefused {
		t.Fatalf("denied: %+v", f)
	}
	if len(f.Copy) != 1 || !strings.Contains(f.Copy[0], "--topic _schemas") || !strings.Contains(f.Copy[0], "kafka-acls.sh") {
		t.Errorf("lines to copy: %v", f.Copy)
	}
	c = ComputeRights(RightsInput{ID: "a", Started: true})
	if f = fn(t, c, "schema-history"); f.State != FnOff || len(f.Needs) != 0 || len(f.Copy) != 0 {
		t.Errorf("off: %+v", f)
	}
}
