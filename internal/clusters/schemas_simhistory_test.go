package clusters

import (
	"context"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/registry/fake"
	"koncierge/internal/schemalog"
	"koncierge/internal/sim"
	"koncierge/internal/source"
)

func scanHistory(t *testing.T, s *sim.Cluster) []schemalog.Change {
	t.Helper()
	var out []schemalog.Change
	err := s.Scan(context.Background(), fake.TopicName, 0, 0, func(r source.Record) bool {
		c, skip := schemalog.Decode(schemalog.Record{Offset: r.Offset, TimeMs: r.Timestamp, Key: r.Key, Value: r.Value})
		if skip != "" {
			t.Errorf("record %d counted and left: %s", r.Offset, skip)
		}
		out = append(out, c)
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// The topic of a simulated registry that keeps its history holds every version, dated over twenty months, in the
// order of the dates, and decodes with the decoder made for the real ones; a gesture after is a record of today.
func TestSimulatedRegistryHistoryIsATopicThatDecodes(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	clk := clock.NewManual(now)
	s, err := sim.New("small", clk)
	if err != nil {
		t.Fatal(err)
	}
	topicsBefore := 0
	if topo, err := s.Topology(context.Background()); err == nil {
		topicsBefore = len(topo.Topics)
	}
	reg := simRegistryHistory(s, clk)
	changes := scanHistory(t, s)
	var versions, soft, levels, modes int
	var last int64
	for _, c := range changes {
		if c.TimeMs < last {
			t.Errorf("records out of the order of their dates at %d", c.Offset)
		}
		last = c.TimeMs
		switch {
		case c.Type == schemalog.TypeSchema && c.Deleted:
			soft++
		case c.Type == schemalog.TypeSchema:
			versions++
		case c.Type == schemalog.TypeLevel:
			levels++
		case c.Type == schemalog.TypeMode:
			modes++
		}
	}
	if versions != 11 || soft != 1 || levels != 1 || modes != 1 {
		t.Errorf("%d versions, %d deleted, %d levels, %d modes", versions, soft, levels, modes)
	}
	first := time.UnixMilli(changes[0].TimeMs)
	if months := now.Sub(first).Hours() / 24 / 30; months < 19 || months > 21 {
		t.Errorf("the history begins %.1f months ago", months)
	}
	if topo, _ := s.Topology(context.Background()); len(topo.Topics) != topicsBefore+1 {
		t.Errorf("topics: %d -> %d", topicsBefore, len(topo.Topics))
	}
	// a gesture is written as it is made, with today's date
	clk.Advance(time.Minute)
	reg.Add("orders-value", fake.Avro, strings.Replace(`{"type":"record","name":"Order","namespace":"shop","fields":[{"name":"id","type":"string"}]}`, "Order", "Order2", 1))
	reg.SetLevel("orders-value", "FULL")
	after := scanHistory(t, s)
	if len(after) != len(changes)+2 || after[len(after)-2].Type != schemalog.TypeSchema || after[len(after)-1].Value != "FULL" || after[len(after)-1].TimeMs != clk.Now().UnixMilli() {
		t.Errorf("%+v", after[len(changes):])
	}
}

// Without sim_history nothing is written and no topic is made: the clusters that were there keep their topics.
func TestSimulatedRegistryWithoutHistoryAddsNothing(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC))
	s, _ := sim.New("small", clk)
	topo, _ := s.Topology(context.Background())
	if topo.Topic(fake.TopicName) != nil {
		t.Fatal("the preset has a _schemas")
	}
}

// sim_subjects gives the simulated registry that many subjects, named after the topics of its cluster.
func TestSimulatedRegistryHoldsTheSubjectsAsked(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: video-prod-par1\n    schema_registry: {sim: true, sim_history: true, sim_subjects: 20}\n")
	r.run(2)
	var list schemasOut
	if status := r.get("/api/v1/clusters/demo/schemas", &list); status != 200 || list.Total != 20 {
		t.Fatalf("schemas: %d, %d subjects %v", status, list.Total, subjectNames(list.Items))
	}
}
