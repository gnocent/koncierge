package clusters

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"koncierge/internal/connect"
	connectfake "koncierge/internal/connect/fake"
	"koncierge/internal/source"
)

func TestConnectRiskFactsOfTheTopology(t *testing.T) {
	if f := riskFactsOf(nil, nil); f.TopologyRead || len(f.Topics) != 0 {
		t.Errorf("topology not read: %+v", f)
	}
	topo := &source.Topology{Brokers: make([]source.Broker, 4), Topics: []source.Topic{
		{Name: "orders", Partitions: []source.Partition{{Replicas: []int32{1, 2, 3}}, {Replicas: []int32{1, 2}}, {Replicas: []int32{1, 2, 3}}}, RetentionMs: 1000, RetentionRead: true},
		{Name: "dlq", Partitions: make([]source.Partition, 1), RetentionMs: 1000, RetentionRead: true, ConfigUnread: true},
	}}
	f := riskFactsOf(topo, func(t string) string {
		if t == "orders" {
			return "AVRO"
		}
		return ""
	})
	if !f.TopologyRead || f.Topics["orders"].Partitions != 3 || f.Topics["orders"].SubjectType != "AVRO" || !f.Topics["orders"].RetentionRead {
		t.Errorf("orders: %+v", f.Topics["orders"])
	}
	if f.Brokers != 4 || f.Topics["orders"].Replication != 2 || f.Topics["dlq"].Replication != 0 {
		t.Errorf("brokers and fewest replicas: %+v", f)
	}
	if f.Topics["dlq"].RetentionRead {
		t.Errorf("a configuration not read is not a retention read: %+v", f.Topics["dlq"])
	}
}

func TestConnectRiskSubjectTypeOnlyFromADetailRead(t *testing.T) {
	c := &Cluster{}
	c.schemaSt.subject = map[string]*subjectState{
		"a-value": {ReadMs: 1, Detail: schemaDetail{Type: "AVRO", Versions: []int{1}}},
		"b-value": {Detail: schemaDetail{Type: "AVRO", Versions: []int{1}}},
		"c-value": {ReadMs: 1, Detail: schemaDetail{Type: "AVRO"}},
	}
	if c.subjectTypeOf("a") != "AVRO" || c.subjectTypeOf("b") != "" || c.subjectTypeOf("c") != "" || c.subjectTypeOf("d") != "" {
		t.Error("a type is known only from a detail read of a live subject")
	}
}

// 500 connectors: a few tens of milliseconds at most, and no request (the function is pure).
func TestConnectRiskFiveHundredConnectorsAreFast(t *testing.T) {
	topo := &source.Topology{}
	var entries []connect.Entry
	for i := 0; i < 500; i++ {
		topic := fmt.Sprintf("t%d", i)
		topo.Topics = append(topo.Topics, source.Topic{Name: topic, Partitions: make([]source.Partition, 2)})
		entries = append(entries, connect.Entry{Connect: "main", Connector: connect.Connector{
			Name: fmt.Sprintf("c%d", i), Type: connect.Sink, Config: map[string]string{"topics": topic, "tasks.max": "4", "errors.tolerance": "all"},
		}})
	}
	start := time.Now()
	risks := connect.Risks(entries, riskFactsOf(topo, nil))
	if d := time.Since(start); d > 50*time.Millisecond {
		t.Errorf("%v for 500 connectors", d)
	}
	if len(risks) != 1000 {
		t.Errorf("%d risks", len(risks))
	}
}

// The route carries the risks of the last readings and asks Connect for nothing more.
func TestConnectRiskRoute(t *testing.T) {
	f := connectfake.Demo()
	h := newPathCounter(f)
	r := connectOn(t, h)
	r.c.ReadConnectNow(r.ctx)
	before := h.count("/connectors")
	var out connectHealthOut
	if st := r.get("/api/v1/clusters/demo/connect-health", &out); st != 200 {
		t.Fatalf("status %d", st)
	}
	if n := h.count("/connectors"); n != before {
		t.Errorf("the route asked Connect %d times", n-before)
	}
	if out.Risks == nil {
		t.Fatal("risks must be an array")
	}
	for _, k := range out.Risks {
		if !slices.Contains([]string{connect.RiskSilentLoss, connect.RiskTasksOverPartitions, connect.RiskDLQAbsent, connect.RiskDLQShort, connect.RiskSharedGroup, connect.RiskConverterMismatch}, k.Code) || k.Connect != "main" {
			t.Errorf("risk: %+v", k)
		}
	}
}
