package clusters

import (
	"testing"

	"koncierge/internal/collector"
	"koncierge/internal/connect"
	"koncierge/internal/source"
)

func TestTheGroupOfASinkGivesTheTaskThatHoldsEachPartition(t *testing.T) {
	cn := connect.Connector{Name: "orders-es-sink", Type: connect.Sink, Config: map[string]string{"topics": "orders.v2", "value.converter": "io.confluent.connect.avro.AvroConverter"}}
	snap := &collector.Snapshot{
		Topology: &source.Topology{At: 1000, Groups: []source.Group{{Name: "connect-orders-es-sink", Members: []source.Member{
			{ClientID: "connector-consumer-orders-es-sink-2", Assigned: map[string][]int32{"orders.v2": {4, 5}}},
			{ClientID: "connector-consumer-orders-es-sink-0", Assigned: map[string][]int32{"orders.v2": {0}}},
			{ClientID: "somebody-else", Assigned: map[string][]int32{"orders.v2": {1}}},
		}}}},
		Offsets: &source.OffsetsSample{
			End:     map[string]map[int32]int64{"orders.v2": {0: 100, 1: 100, 4: 30000, 5: 20000}},
			Commits: map[string]map[string]map[int32]int64{"connect-orders-es-sink": {"orders.v2": {0: 90, 1: 99, 4: 40, 5: 2710}}},
		},
	}
	c := &Cluster{}
	out := c.sinkOf(cn, snap)
	if out == nil || !out.Read || out.Group != "connect-orders-es-sink" || out.Lag == nil || *out.Lag != 10+1+29960+17290 || out.Converter == "" {
		t.Fatalf("%+v", out)
	}
	task := map[int32]*int{}
	for _, p := range out.Partitions {
		task[p.Partition] = p.Task
	}
	if task[4] == nil || *task[4] != 2 || task[5] == nil || *task[5] != 2 || task[0] == nil || *task[0] != 0 {
		t.Errorf("tasks: %+v", out.Partitions)
	}
	if task[1] != nil {
		t.Errorf("a member that does not follow the name leaves the task empty, never guessed: %d", *task[1])
	}
	if c.sinkOf(connect.Connector{Name: "src", Type: connect.Source}, snap) != nil {
		t.Error("a source has no group")
	}
	if got := c.sinkOf(cn, &collector.Snapshot{}); got == nil || got.Read || len(got.Partitions) != 0 {
		t.Errorf("a group that was not read: %+v", got)
	}
}

func TestTheCauseOfAFailureIsInTheDetailTheListAndTheProblem(t *testing.T) {
	r := connectSimRig(t)
	r.c.ReadConnectNow(r.ctx)
	var d connectorOut
	if r.get("/api/v1/clusters/demo/connect/main/audit-sink", &d) != 200 {
		t.Fatal("detail")
	}
	// The trace of the demonstration: a schema that the registry does not have, under a conversion error.
	if len(d.Causes) != 2 || d.Causes[0].Task != 1 || d.Causes[0].Code != "unreadable_message" || d.Causes[0].Rank != 1 || d.Causes[1].Code != "data_conversion" || d.Causes[0].Line == "" {
		t.Fatalf("causes: %+v", d.Causes)
	}
	if d.Cause != "unreadable_message" {
		t.Errorf("the cause of the item: %q", d.Cause)
	}
	for _, it := range r.connectList("").Items {
		if want := map[string]string{"audit-sink": "unreadable_message"}[it.Name]; it.Cause != want {
			t.Errorf("%s: cause %q", it.Name, it.Cause)
		}
	}
	var w connectorOut
	r.get("/api/v1/clusters/demo/connect/main/warehouse-sink", &w)
	if w.Causes == nil || len(w.Causes) != 0 {
		t.Errorf("a connector that runs has an empty list: %+v", w.Causes)
	}
	found := false
	for _, is := range r.c.connectIssues() {
		if is.Kind == "connector_failed" && is.Subject == "main/audit-sink" {
			found = is.Cause == "unreadable_message"
		}
	}
	if !found {
		t.Error("the problem does not carry the cause")
	}
}

// The subjects of a sink are those of the page of a schema: -key and -value of the topic, or a record name.
func TestTheSubjectsOfASinkFollowTheRuleOfTheSchemaPage(t *testing.T) {
	cn := connect.Connector{Name: "es-sink", Type: connect.Sink, Config: map[string]string{"topics": "orders"}}
	snap := &collector.Snapshot{
		Topology: &source.Topology{At: 1000, Topics: []source.Topic{{Name: "orders"}},
			Groups: []source.Group{{Name: "connect-es-sink"}}},
		Offsets: &source.OffsetsSample{
			End:     map[string]map[int32]int64{"orders": {0: 10}},
			Commits: map[string]map[string]map[int32]int64{"connect-es-sink": {"orders": {0: 5}}},
		},
	}
	c := &Cluster{}
	c.schemaSt.listed = []string{"orders-com.acme.Order", "orders-key", "orders-value", "other-value"} // sorted
	out := c.sinkOf(cn, snap)
	got := map[string]bool{}
	for _, s := range out.Subjects {
		got[s.Subject] = true
	}
	if len(out.Subjects) != 3 || !got["orders-key"] || !got["orders-value"] || !got["orders-com.acme.Order"] || got["other-value"] {
		t.Errorf("subjects: %+v", out.Subjects)
	}
	c.schemaSt.listed = []string{"orders-com.acme.Order", "other-value"}
	out = c.sinkOf(cn, snap)
	if len(out.Subjects) != 1 || out.Subjects[0].Subject != "orders-com.acme.Order" {
		t.Errorf("a record name: %+v", out.Subjects)
	}
}
