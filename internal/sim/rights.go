package sim

import (
	"context"
	"fmt"

	"github.com/twmb/franz-go/pkg/kerr"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// Restricted is the simulator as the preset refuse serves it: the account of Koncierge may describe the cluster and its topics, but not the
// groups. As with a real cluster, the reading comes with what it could not do, in the line that the source writes for it ("members: N refused:
// GROUP_AUTHORIZATION_FAILED: ..."), so that the collection and the health of Koncierge see a source that is refused for a right. Nothing in the
// cluster itself is changed: it is the account that lacks.
type Restricted struct {
	*Cluster
}

// NewRestricted wraps c for the preset refuse.
func NewRestricted(c *Cluster) *Restricted { return &Restricted{Cluster: c} }

// RefusedGroup is the right that the account of the preset lacks, as the brokers say it.
var RefusedGroup = kerr.GroupAuthorizationFailed

// Topology is the reading of the simulator, with the line of the groups that the account may not describe.
func (r *Restricted) Topology(ctx context.Context) (*source.Topology, error) {
	t, err := r.Cluster.Topology(ctx)
	if err != nil || t == nil {
		return t, err
	}
	if n := len(t.Groups); n > 0 {
		t.Errors = append(t.Errors, fmt.Sprintf("members: %d refused: %v", n, RefusedGroup))
	}
	return t, nil
}

// AuthorizedOperations is what the brokers of the preset say that its account may do: describe the cluster, its configurations and its topics
// (and read them), nothing else. About the groups they say nothing here: the account may not describe them, which the collection learns from
// its own refusals, not from a list. Nothing is tried and nothing is asked of the simulated cluster but its topics.
func (r *Restricted) AuthorizedOperations(ctx context.Context, groups []string) (*kafkaclient.AuthorizedOps, error) {
	t, err := r.Cluster.Topology(ctx)
	if err != nil {
		return nil, err
	}
	out := &kafkaclient.AuthorizedOps{
		Cluster: []string{"Describe", "DescribeConfigs"}, ClusterKnown: true,
		Topics: map[string][]string{}, TopicsKnown: len(t.Topics) > 0,
		GroupsTotal: len(groups), GroupsAsked: min(len(groups), kafkaclient.RightsSampleGroups),
	}
	for _, tp := range t.Topics {
		out.Topics[tp.Name] = []string{"Describe", "DescribeConfigs", "Read"}
	}
	return out, nil
}

// ClusterAuthorizedOperations is the cluster part of the same answer.
func (r *Restricted) ClusterAuthorizedOperations(ctx context.Context) ([]string, bool, error) {
	return []string{"Describe", "DescribeConfigs"}, true, nil
}

var _ source.ClusterRightsReader = (*Restricted)(nil)
var _ source.RightsReader = (*Restricted)(nil)
