package sim

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"

	"koncierge/internal/clock"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

func validCluster() *Cluster {
	clk := clock.NewManual(time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC))
	return NewSpec(Spec{Racks: []string{"a", "b", "c"}, MachinesPerRack: 1, BrokersPerMachine: 2, Topics: []TopicSpec{
		{Name: "t", Partitions: 1, RF: 3, RateMsgsPerSec: 10, MsgBytes: 100, Age: time.Hour},
		{Name: "politique.t", Partitions: 1, RF: 3, RateMsgsPerSec: 10, MsgBytes: 100, Age: time.Hour},
	}}, clk)
}

// The policy of the cluster refuses the topics politique.*, in a validation as in a write; nothing is written
// by a validation.
func TestValidateCodePolicy(t *testing.T) {
	c := validCluster()
	ctx := context.Background()
	topics := map[string]source.TopicThrottle{"t": {Leader: "*"}, "politique.t": {Leader: "*"}, "gone": {}}
	topo, err := c.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	v, err := c.ThrottleValidate(ctx, topics, []int32{topo.Brokers[0].ID, 99}, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	var r *kafkaclient.Refusal
	if len(v.Topics) != 1 || !errors.As(v.Topics["politique.t"], &r) || r.Code != "POLICY_VIOLATION" || r.Text == "" {
		t.Errorf("topics: %v", v.Topics)
	}
	if len(v.Brokers) != 1 || v.Brokers[99] == nil {
		t.Errorf("brokers: %v", v.Brokers)
	}
	cfg, _ := c.TopicConfig(ctx, "t")
	for _, e := range cfg {
		if e.Key == source.ThrottleKeys[2] && e.Value != "" {
			t.Errorf("a validation wrote %v", e)
		}
	}
	err = c.ThrottleTopics(ctx, topics)
	var tr *kafkaclient.TopicsRefused
	if !errors.As(err, &tr) || len(tr.Topics) != 1 || !errors.Is(tr.Topics["politique.t"], kerr.PolicyViolation) {
		t.Errorf("a write is refused as well: %v", err)
	}
	if ok, err := NewRestricted(c).AlterAllowed(ctx); err != nil || ok {
		t.Errorf("restricted: %v %v", ok, err)
	}
	if ok, err := c.AlterAllowed(ctx); err != nil || !ok {
		t.Errorf("full: %v %v", ok, err)
	}
}

// The simulator says its refusals as Kafka does: by code.
func TestReassignRefusalsHaveCodes(t *testing.T) {
	c := validCluster()
	ctx := context.Background()
	want := map[string]error{"unknown": kerr.UnknownTopicOrPartition, "empty": kerr.InvalidReplicaAssignment, "twice": kerr.InvalidReplicaAssignment, "down": kerr.InvalidReplicaAssignment}
	got := map[string]error{
		"unknown": c.Reassign("nope", 0, []int32{0}),
		"empty":   c.Reassign("t", 0, nil),
		"twice":   c.Reassign("t", 0, []int32{1, 1}),
		"down":    c.Reassign("t", 0, []int32{99}),
	}
	for k, w := range want {
		if !errors.Is(got[k], w) {
			t.Errorf("%s: %v", k, got[k])
		}
	}
	refused, _ := c.ReplicasCancel(ctx, []source.PartitionRef{{Topic: "t", Partition: 0}})
	var r *kafkaclient.Refusal
	if !errors.As(refused[source.PartitionRef{Topic: "t", Partition: 0}], &r) || r.Code != "NO_REASSIGNMENT_IN_PROGRESS" || r.Text != "" {
		t.Errorf("cancel at rest: %v", refused)
	}
}
