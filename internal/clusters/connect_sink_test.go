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

// The delay of a sink is the age of the oldest message one of its partitions has not read, and is not said when it cannot be.
func TestSinkSaysItsAge(t *testing.T) {
	snap := &collector.Snapshot{
		Topology: &source.Topology{At: 1000, Groups: []source.Group{{Name: "connect-orders-es-sink", Members: []source.Member{{ClientID: "a"}, {ClientID: "b"}}}}},
		Offsets: &source.OffsetsSample{At: 100_000,
			End:     map[string]map[int32]int64{"orders.v2": {0: 100, 1: 100}},
			Commits: map[string]map[string]map[int32]int64{"connect-orders-es-sink": {"orders.v2": {0: 90, 1: 100}}},
		},
	}
	dates := map[int32]collector.Bracket{0: {At: 40_000}}
	c := &Cluster{commitDates: func(string, string) map[int32]collector.Bracket { return dates }}
	age := func() *int64 { return sinkBehind("connect-orders-es-sink", snap, c.behindOf(&view{Snapshot: *snap})) }
	if got := age(); got == nil || *got != 60_000 {
		t.Errorf("age: %v", got)
	}
	dates = nil
	if got := age(); got != nil {
		t.Errorf("not dated: %d", *got)
	}
	snap.Offsets.Commits["connect-orders-es-sink"]["orders.v2"][0] = 100
	if got := age(); got == nil || *got != 0 {
		t.Errorf("nothing waits: %v", got)
	}
	snap.Offsets.Commits["connect-orders-es-sink"]["orders.v2"] = map[int32]int64{0: 90, 1: 90}
	dates = map[int32]collector.Bracket{0: {At: 40_000}}
	if got := age(); got != nil {
		t.Errorf("one late partition is not dated: %d", *got)
	}
	cn := connect.Connector{Name: "orders-es-sink", Type: connect.Sink}
	if out := c.sinkOf(cn, snap); out.Members == nil || *out.Members != 2 {
		t.Errorf("members: %v", out.Members)
	}
	snap.Topology.Groups[0].Members = nil
	if out := c.sinkOf(cn, snap); out.Members == nil || *out.Members != 0 {
		t.Errorf("an empty group: %v", out.Members)
	}
	snap.Topology.Groups[0].Undescribed = true
	if out := c.sinkOf(cn, snap); out.Members != nil {
		t.Errorf("not described: %d", *out.Members)
	}
	if out := c.sinkOf(cn, &collector.Snapshot{}); out.Members != nil {
		t.Errorf("not read: %d", *out.Members)
	}
}

// A lag that leaves partitions out is not served: no commit at all, or a partition with messages and no commit.
func TestAPartialLagOfASinkIsNotServed(t *testing.T) {
	cn := connect.Connector{Name: "es-sink", Type: connect.Sink, Config: map[string]string{"topics": "orders,bills"}}
	of := func(commits map[string]map[int32]int64) *connectSinkOut {
		snap := &collector.Snapshot{
			Topology: &source.Topology{At: 1000, Topics: []source.Topic{{Name: "bills"}, {Name: "orders"}}, Groups: []source.Group{{Name: "connect-es-sink"}}},
			Offsets: &source.OffsetsSample{
				End:     map[string]map[int32]int64{"orders": {0: 10, 1: 10}},
				Commits: map[string]map[string]map[int32]int64{"connect-es-sink": commits},
			},
		}
		out := &connectorOut{Sink: (&Cluster{}).sinkOf(cn, snap), AllTopics: []string{"orders", "bills"}}
		if len(commits["orders"]) < 2 && out.Sink.Lag != nil {
			t.Errorf("%v: the group serves %d", commits, *out.Sink.Lag)
		}
		out.withoutPartialLag(cn, snap)
		return out.Sink
	}
	for _, commits := range []map[string]map[int32]int64{nil, {"orders": {0: 5}}, {"orders": {0: 5, 1: 5}}} {
		if got := of(commits).Lag; got != nil {
			t.Errorf("%v: %d", commits, *got)
		}
	}
}

// The list says « up to date » no more than the detail does when a partition with messages has no commit.
func TestTheListDoesNotSayASinkWithAnUnreadPartitionIsUpToDate(t *testing.T) {
	snap := &collector.Snapshot{
		Topology: &source.Topology{Topics: []source.Topic{{Name: "orders"}}},
		Offsets: &source.OffsetsSample{
			End:     map[string]map[int32]int64{"orders": {0: 10, 1: 10}},
			Commits: map[string]map[string]map[int32]int64{"g": {"orders": {0: 10}}},
		},
	}
	age := int64(0)
	behind := func(string, string, int32) (int64, bool) { return age, true }
	if got := wholeBehind("g", []string{"orders"}, snap, behind); got != nil {
		t.Errorf("unread partition: %d", *got)
	}
	// A late partition that is read is still late, whatever the others are.
	age = 5
	if got := wholeBehind("g", []string{"orders"}, snap, behind); got == nil || *got != 5 {
		t.Errorf("late: %v", got)
	}
}

func TestARunningConnectorWithoutTaskIsNotCountedRunning(t *testing.T) {
	if got := healthOf(connect.Connector{State: connect.Running}); got != healthOther {
		t.Errorf("health: %s", got)
	}
}
