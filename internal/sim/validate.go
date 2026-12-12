package sim

import (
	"context"
	"strings"

	"koncierge/internal/security"
	"koncierge/internal/source"
)

// policyPrefix names the topics that the simulated cluster protects by a policy of
// alteration (alter.config.policy.class.name): it refuses any change of their configuration,
// as POLICY_VIOLATION, in a ValidateOnly as in a write.
const policyPrefix = "politique."

func policyRefuses(topic string) bool { return strings.HasPrefix(topic, policyPrefix) }

func policyRefusal(topic string) error {
	return refusal(44, "Topic %s: the policy of the cluster refuses this change of configuration", topic)
}

// ThrottleValidate answers as Kafka does to a ValidateOnly: nothing is written. A topic
// that is gone has nothing to refuse; a broker unknown is refused.
func (c *Cluster) ThrottleValidate(ctx context.Context, topics map[string]source.TopicThrottle, brokers []int32, _ int64) (*source.Validation, error) {
	if _, err := c.readTime(ctx); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := &source.Validation{Topics: map[string]error{}, Brokers: map[int32]error{}}
	for name := range topics {
		if c.byName[name] != nil && policyRefuses(name) {
			out.Topics[name] = policyRefusal(name)
		}
	}
	for _, id := range brokers {
		if c.byID[id] == nil {
			out.Brokers[id] = refusal(42, "Unknown broker id %d", id)
		}
	}
	return out, nil
}

// AlterAllowed says that the account of the simulator may Alter the cluster.
func (c *Cluster) AlterAllowed(ctx context.Context) (bool, error) {
	if _, err := c.readTime(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// AlterAllowed says that the account of the preset refuse lacks the right: it may only describe.
func (r *Restricted) AlterAllowed(ctx context.Context) (bool, error) {
	if _, err := r.Cluster.AlterAllowed(ctx); err != nil {
		return false, err
	}
	return false, nil
}

// TopicCreateValidate tries a creation: the policy refuses the topics of policyPrefix, a name
// taken is refused, nothing is written.
func (c *Cluster) TopicCreateValidate(ctx context.Context, name string, partitions int32, replication int16, _ map[string]*string) error {
	if _, err := c.readTime(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case policyRefuses(name):
		return policyRefusal(name)
	case c.byName[name] != nil:
		return refusal(36, "Topic '%s' already exists.", name)
	case partitions < 1:
		return refusal(37, "Number of partitions must be larger than 0.")
	case int(replication) > len(c.aliveOrder()):
		return refusal(38, "Replication factor: %d larger than available brokers: %d.", replication, len(c.aliveOrder()))
	}
	return nil
}

// TopicAlterValidate tries a change of configuration: the policy refuses it for the topics of policyPrefix.
func (c *Cluster) TopicAlterValidate(ctx context.Context, name string, _ map[string]*string) error {
	if _, err := c.readTime(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byName[name] != nil && policyRefuses(name) {
		return policyRefusal(name)
	}
	return nil
}

// TopicPartitionsValidate tries an addition as Kafka does: its count and its brokers, never a
// policy (no policy of Kafka judges CreatePartitions).
func (c *Cluster) TopicPartitionsValidate(ctx context.Context, name string, total int) error {
	if _, err := c.readTime(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	tp := c.byName[name]
	switch {
	case tp == nil:
		return nil
	case total <= len(tp.parts):
		return refusal(37, "Topic already has %d partitions.", len(tp.parts))
	case tp.rf > len(c.aliveOrder()):
		return refusal(39, "Replication factor %d exceeds the %d alive brokers.", tp.rf, len(c.aliveOrder()))
	}
	return nil
}

// QuotaValidate accepts: nothing is written.
func (c *Cluster) QuotaValidate(ctx context.Context, _ []security.QuotaEntity, _ map[string]float64, _ []string) error {
	_, err := c.readTime(ctx)
	return err
}

var (
	_ source.WriteValidator = (*Cluster)(nil)
	_ source.WriteValidator = (*Restricted)(nil)
	_ source.Validator      = (*Cluster)(nil)
	_ source.Validator      = (*Restricted)(nil)
)
