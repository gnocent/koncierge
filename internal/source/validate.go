package source

import (
	"context"
	"slices"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/security"
)

// Validation is what a cluster says, without writing, of throttles.
type Validation = kafkaclient.Validation

// Validator is a source that can try a write on the cluster without making it (ValidateOnly),
// for the preview of a plan. It is optional: a source without it is not validated, and the
// plan says nothing of it.
type Validator interface {
	// ThrottleValidate tries the throttles of topics and the rate of brokers (0 removes it).
	// The refusals are final (a right, a policy); the error says what could not be judged,
	// and comes with the refusals found.
	ThrottleValidate(ctx context.Context, topics map[string]TopicThrottle, brokers []int32, rate int64) (*Validation, error)
	// AlterAllowed says whether the account may Alter the cluster, as reassignments ask.
	AlterAllowed(ctx context.Context) (bool, error)
}

// ThrottleValidate tries throttles with ValidateOnly.
func (k *Kafka) ThrottleValidate(ctx context.Context, topics map[string]TopicThrottle, brokers []int32, rate int64) (*Validation, error) {
	list := make(map[string]kafkaclient.ThrottledReplicas, len(topics))
	for name, t := range topics {
		list[name] = kafkaclient.ThrottledReplicas{Leader: t.Leader, Follower: t.Follower}
	}
	return k.cl.ValidateThrottles(ctx, list, slices.Clone(brokers), rate)
}

// AlterAllowed says whether the account may Alter the cluster.
func (k *Kafka) AlterAllowed(ctx context.Context) (bool, error) { return k.cl.AlterAllowed(ctx) }

var _ Validator = (*Kafka)(nil)

// WriteValidator is a source that can try, without making it (ValidateOnly), the creation of a
// topic, the change of its configuration, the addition of partitions and a change of quota. It
// is optional and distinct from Validator. Each verdict is nil when the cluster accepts, a
// refusal (RefusedForGood) when it refuses for good, any other error when the try could not
// judge (a passing code, a cut, a silence, a broker that does not know the flag): that is no
// refusal. The creation and the addition go once to the cluster and never when the quota of
// mutations could be spent: that condition is the caller's. The policy of the cluster judges
// the creation and the configuration, never the addition (only its count and its brokers).
type WriteValidator interface {
	TopicCreateValidate(ctx context.Context, name string, partitions int32, replication int16, config map[string]*string) error
	TopicAlterValidate(ctx context.Context, name string, config map[string]*string) error
	TopicPartitionsValidate(ctx context.Context, name string, total int) error
	QuotaValidate(ctx context.Context, entity []security.QuotaEntity, values map[string]float64, remove []string) error
}

// RefusedForGood says whether the verdict of a WriteValidator is a refusal of the cluster, and gives it.
func RefusedForGood(err error) (*kafkaclient.Refusal, bool) { return kafkaclient.RefusedForGood(err) }

// TopicCreateValidate tries the creation of a topic with ValidateOnly.
func (k *Kafka) TopicCreateValidate(ctx context.Context, name string, partitions int32, replication int16, config map[string]*string) error {
	return k.cl.ValidateCreateTopic(ctx, name, partitions, replication, config)
}

// TopicAlterValidate tries a change of configuration with ValidateOnly.
func (k *Kafka) TopicAlterValidate(ctx context.Context, name string, config map[string]*string) error {
	return k.cl.ValidateAlterTopicConfig(ctx, name, config)
}

// TopicPartitionsValidate tries the addition of partitions with ValidateOnly.
func (k *Kafka) TopicPartitionsValidate(ctx context.Context, name string, total int) error {
	return k.cl.ValidateAddPartitions(ctx, name, total)
}

// QuotaValidate tries a change of quota with ValidateOnly.
func (k *Kafka) QuotaValidate(ctx context.Context, entity []security.QuotaEntity, values map[string]float64, remove []string) error {
	return k.cl.ValidateQuota(ctx, entity, values, remove)
}

var _ WriteValidator = (*Kafka)(nil)
