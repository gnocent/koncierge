package source

import (
	"context"

	"koncierge/internal/kafkaclient"
)

// RightsReader is implemented by the sources that can ask the brokers what the account may do. It is optional: the interface Source does
// not change, the simulator compiles without it, and a cluster whose source is not a RightsReader has its rights "unknown" (never "missing").
type RightsReader interface {
	// AuthorizedOperations asks what the account may do on the cluster, on the topics and on a sample of at most 200 of the groups.
	AuthorizedOperations(ctx context.Context, groups []string) (*kafkaclient.AuthorizedOps, error)
}

// ClusterRightsReader is the lighter question of the sources that can ask the cluster operations alone (DescribeCluster, no Metadata of
// every topic). known is false when the brokers do not say.
type ClusterRightsReader interface {
	ClusterAuthorizedOperations(ctx context.Context) (ops []string, known bool, err error)
}

// ClusterAuthorizedOperations makes Kafka a ClusterRightsReader.
func (k *Kafka) ClusterAuthorizedOperations(ctx context.Context) ([]string, bool, error) {
	return k.cl.ClusterAuthorizedOperations(ctx)
}

var _ ClusterRightsReader = (*Kafka)(nil)

// AuthorizedOperations makes Kafka a RightsReader.
func (k *Kafka) AuthorizedOperations(ctx context.Context, groups []string) (*kafkaclient.AuthorizedOps, error) {
	return k.cl.AuthorizedOperations(ctx, k.withoutRefusedGroups(groups))
}

// withoutRefusedGroups leaves out of the sample the groups that a broker refused less than an hour ago (the memory of the refusals): asking about
// them would be one more refusal each in its log. The number that the reading reports as described is the number of the groups that remain.
func (k *Kafka) withoutRefusedGroups(groups []string) []string {
	now := k.opts.Clock.Now()
	out := make([]string, 0, len(groups))
	for _, g := range groups {
		if _, held := k.refused.held(kindGroup, g, now); !held {
			out = append(out, g)
		}
	}
	return out
}

var _ RightsReader = (*Kafka)(nil)
