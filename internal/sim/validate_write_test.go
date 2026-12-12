package sim

import (
	"context"
	"testing"

	"koncierge/internal/source"
)

// The policy of the cluster refuses the creation and the configuration of the topics
// politique.*, tried or made; it never judges the addition of partitions (fact 4 of the bench);
// a try writes nothing.
func TestWriteValidationPolicyJudgesCreationAndConfigurationNotPartitions(t *testing.T) {
	c := validCluster()
	ctx := context.Background()
	three := "3"
	cfg := map[string]*string{"retention.ms": &three}

	if r, ok := source.RefusedForGood(c.TopicCreateValidate(ctx, "politique.neuf", 3, 3, nil)); !ok || r.Code != "POLICY_VIOLATION" {
		t.Errorf("a creation tried under the policy: %v %v", r, ok)
	}
	if _, ok := source.RefusedForGood(c.TopicCreateValidate(ctx, "libre", 3, 3, nil)); ok {
		t.Error("a creation outside the policy is accepted")
	}
	if r, ok := source.RefusedForGood(c.TopicAlterValidate(ctx, "politique.t", cfg)); !ok || r.Code != "POLICY_VIOLATION" {
		t.Errorf("a configuration tried under the policy: %v %v", r, ok)
	}
	if err := c.TopicAlterValidate(ctx, "t", cfg); err != nil {
		t.Errorf("a configuration outside the policy: %v", err)
	}
	// The addition: accepted on the topic of the policy, tried and made.
	if err := c.TopicPartitionsValidate(ctx, "politique.t", 4); err != nil {
		t.Errorf("no policy judges an addition: %v", err)
	}
	if _, ok := source.RefusedForGood(c.TopicPartitionsValidate(ctx, "t", 1)); !ok {
		t.Error("a count that does not grow is refused (37)")
	}
	if err := c.TopicPartitionsValidate(ctx, "t", 2); err != nil {
		t.Errorf("a count that grows: %v", err)
	}

	// Nothing was written by the tries.
	topo, _ := c.Topology(ctx)
	for _, tp := range topo.Topics {
		if tp.Name == "libre" || tp.Name == "politique.neuf" || len(tp.Partitions) != 1 {
			t.Errorf("a try wrote: %s %d partitions", tp.Name, len(tp.Partitions))
		}
	}

	// The same policy, made for real.
	if _, ok := source.RefusedForGood(c.TopicCreate(ctx, "politique.neuf", 3, 3, nil)); !ok {
		t.Error("a creation under the policy is refused for real")
	}
	if _, ok := source.RefusedForGood(c.TopicAlter(ctx, "politique.t", cfg)); !ok {
		t.Error("a configuration under the policy is refused for real")
	}
	if err := c.TopicPartitions(ctx, "politique.t", 4); err != nil {
		t.Errorf("an addition is made under the policy: %v", err)
	}
}
