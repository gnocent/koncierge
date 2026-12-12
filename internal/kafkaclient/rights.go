package kafkaclient

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// RightsSampleGroups bounds the groups whose authorized operations are asked: a sample, which the screen says.
const RightsSampleGroups = 200

// AuthorizedOps is what the brokers say that the account may do, as they compute it themselves (the operations authorized of each
// resource), which the ACLs alone never tell: nothing of super.users, of the rule that maps a certificate to a principal, of another
// authorizer. A part that the brokers do not report is not known: it is nil with its flag false, never an empty list (which would say
// "may do nothing").
type AuthorizedOps struct {
	// Cluster is what the account may do on the cluster (names as the ACLs write them: Describe, DescribeConfigs, Alter...).
	Cluster      []string
	ClusterKnown bool
	// Topics are the topics that the account sees (Describe) with what it may do on each; a topic without Describe is not in the list.
	Topics      map[string][]string
	TopicsKnown bool
	// Groups are the sampled groups with what the account may do on each; GroupsAsked is how many were sampled out of GroupsTotal.
	Groups                   map[string][]string
	GroupsKnown              bool
	GroupsAsked, GroupsTotal int
	// Err says that a part of the answer is missing for a failure that is not a refusal (a request that timed out, a broker that did not
	// answer): the reading is partial and is tried again soon. A refusal is not an error here: the part is unknown, and that is all.
	Err string
}

// AuthorizedOperations asks the brokers what the account may do: on the cluster (DescribeCluster), on every topic (Metadata of all the
// topics) and on a sample of the groups (DescribeGroups, and ConsumerGroupDescribe for those of the new protocol). Each part that fails
// is left unknown. Nothing is tried: no gesture, no probe. For a cluster whose account may not describe it, DescribeCluster is
// refused by the broker (and logged there once): the caller asks rarely.
func (c *Client) AuthorizedOperations(ctx context.Context, groups []string) (*AuthorizedOps, error) {
	out := &AuthorizedOps{GroupsTotal: len(groups)}
	ctx, cancel := withStep(ctx)
	defer cancel()

	var failed []error
	var cerr error
	out.Cluster, out.ClusterKnown, cerr = c.describeClusterOps(ctx)
	if cerr != nil {
		failed = append(failed, fmt.Errorf("DescribeCluster: %w", cerr))
	}

	meta := kmsg.NewPtrMetadataRequest()
	meta.Topics = nil
	meta.IncludeTopicAuthorizedOperations = true
	mresp, merr := meta.RequestWith(ctx, c.cl)
	if merr != nil {
		failed = append(failed, fmt.Errorf("Metadata: %w", merr))
	}
	if merr == nil {
		out.Topics = map[string][]string{}
		for _, tp := range mresp.Topics {
			if tp.Topic == nil || tp.AuthorizedOperations == math.MinInt32 || kerr.ErrorForCode(tp.ErrorCode) != nil {
				continue
			}
			out.Topics[*tp.Topic] = opNames(tp.AuthorizedOperations)
			out.TopicsKnown = true
		}
	}

	sample := slices.Clone(groups)
	slices.Sort(sample)
	if len(sample) > RightsSampleGroups {
		sample = sample[:RightsSampleGroups]
	}
	out.GroupsAsked = len(sample)
	if len(sample) > 0 {
		out.Groups = map[string][]string{}
		if gerr := c.groupOps(ctx, sample, out); gerr != nil {
			failed = append(failed, fmt.Errorf("DescribeGroups: %w", gerr))
		}
	}
	if cerr != nil && merr != nil {
		return nil, errors.Join(cerr, merr)
	}
	if len(failed) > 0 {
		out.Err = errors.Join(failed...).Error()
	}
	return out, nil
}

// describeClusterOps asks DescribeCluster alone what the account may do on the cluster. known is false when the brokers do not say
// (a refusal, an old broker): that is not an error, err is only a request that failed.
func (c *Client) describeClusterOps(ctx context.Context) (ops []string, known bool, err error) {
	cluster := kmsg.NewPtrDescribeClusterRequest()
	cluster.IncludeClusterAuthorizedOperations = true
	resp, err := cluster.RequestWith(ctx, c.cl)
	if err != nil {
		return nil, false, err
	}
	if kerr.ErrorForCode(resp.ErrorCode) != nil || resp.ClusterAuthorizedOperations == math.MinInt32 {
		return nil, false, nil
	}
	return opNames(resp.ClusterAuthorizedOperations), true, nil
}

// ClusterAuthorizedOperations is DescribeCluster alone: what the account may do on the cluster, without the Metadata of every topic.
func (c *Client) ClusterAuthorizedOperations(ctx context.Context) (ops []string, known bool, err error) {
	ctx, cancel := withStep(ctx)
	defer cancel()
	return c.describeClusterOps(ctx)
}

// groupOps reads the operations authorized of the groups: DescribeGroups first (the classic protocol, and whatever the brokers
// answer for the others), then ConsumerGroupDescribe for those that DescribeGroups does not know (the new protocol, from Kafka 4).
func (c *Client) groupOps(ctx context.Context, groups []string, out *AuthorizedOps) error {
	var failed error
	req := kmsg.NewPtrDescribeGroupsRequest()
	req.Groups = groups
	req.IncludeAuthorizedOperations = true
	left := map[string]bool{}
	for _, g := range groups {
		left[g] = true
	}
	for _, sh := range c.cl.RequestSharded(ctx, req) {
		resp, ok := sh.Resp.(*kmsg.DescribeGroupsResponse)
		if sh.Err != nil || !ok {
			if sh.Err != nil {
				failed = errors.Join(failed, sh.Err)
			}
			continue
		}
		for _, g := range resp.Groups {
			if kerr.ErrorForCode(g.ErrorCode) != nil || g.AuthorizedOperations == math.MinInt32 {
				continue
			}
			if g.ProtocolType == "" && g.State == "Dead" {
				continue // not a group of this protocol: the other request knows it
			}
			out.Groups[g.Group], out.GroupsKnown = opNames(g.AuthorizedOperations), true
			delete(left, g.Group)
		}
	}
	if len(left) == 0 {
		return failed
	}
	next := kmsg.NewPtrConsumerGroupDescribeRequest()
	next.Groups = slices.Sorted(func(yield func(string) bool) {
		for g := range left {
			if !yield(g) {
				return
			}
		}
	})
	next.IncludeAuthorizedOperations = true
	for _, sh := range c.cl.RequestSharded(ctx, next) {
		resp, ok := sh.Resp.(*kmsg.ConsumerGroupDescribeResponse)
		if sh.Err != nil || !ok {
			continue
		}
		for _, g := range resp.Groups {
			if kerr.ErrorForCode(g.ErrorCode) != nil || g.AuthorizedOperations == math.MinInt32 {
				continue
			}
			out.Groups[g.Group], out.GroupsKnown = opNames(g.AuthorizedOperations), true
		}
	}
	// A broker that does not know the new protocol (before Kafka 4) cannot answer the second request: it is no failure of the reading.
	return failed
}

// opNames names the operations of a bitfield as the ACLs write them (DescribeConfigs, not DESCRIBE_CONFIGS), in a stable order.
func opNames(bitfield int32) []string {
	var out []string
	for _, op := range kadm.DecodeACLOperations(bitfield) {
		if op == kadm.OpAny || op == kadm.OpUnknown {
			continue
		}
		var b strings.Builder
		for _, w := range strings.Split(strings.ToLower(op.String()), "_") {
			if w != "" {
				b.WriteString(strings.ToUpper(w[:1]) + w[1:])
			}
		}
		out = append(out, b.String())
	}
	slices.Sort(out)
	return out
}
