package clusters

import (
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/diag"
	"koncierge/internal/security"
)

func init() {
	builders["leaders_not_preferred.elect"] = whole(&actionBody{Kind: actLeaders}, "cluster")
	builders["leadership_away.elect"] = electAway
	builders["leadership_away.back"] = perItem(giveBack)
	builders["exposed_broker.replication"] = perItem(moreCopies)
	for _, k := range []string{"exposed_machine", "exposed_rack"} {
		builders[k+".rebalance"] = rebalanceTopics
	}
	builders["collection_partial.acl"] = perItem(grantRefused)
}

// whole is the gesture of a problem that has one for all its objects.
func whole(body *actionBody, page string) builder {
	return func(*remedyCtx, FleetIssue) ([]Prepared, int) {
		return []Prepared{{Kind: body.Kind, Body: body, Page: page}}, 0
	}
}

// moreCopies gives a topic held once (or too few times) as many copies as the cluster can give it, three at most: the replication
// of the placement, with its own preview. A topic that already has that many is left out.
func moreCopies(rc *remedyCtx, is FleetIssue, it diag.Item) (Prepared, bool) {
	tp := rc.in.Topology.Topic(it.Name)
	if tp == nil {
		return Prepared{Reason: reasonNotSeen}, true
	}
	// the control of the copies takes the smallest count of the partitions: so does the gesture
	have := 0
	for i, p := range tp.Partitions {
		if i == 0 || len(p.Replicas) < have {
			have = len(p.Replicas)
		}
	}
	want := min(3, len(rc.in.Topology.Brokers))
	if have >= want {
		return Prepared{}, false
	}
	return Prepared{Kind: actReplication, Body: &actionBody{Kind: actReplication, Topic: it.Name, Replication: int16(want)}, Page: "t/" + esc(it.Name),
		Params: map[string]any{"topic": it.Name, "from": have, "to": want}}, true
}

// rebalanceTopics spreads the topics that a machine or a rack failure would leave under their minimum, and only them: a rebalance
// limited to these topics, with the criteria and the rule of the racks that every rebalance keeps. One gesture for the problem.
func rebalanceTopics(rc *remedyCtx, is FleetIssue) ([]Prepared, int) {
	// The items of the problem stop at fifty: the list is read whole from the topology.
	topics := diag.ExposedTopics(rc.in, is.Kind)
	if len(topics) == 0 {
		for _, it := range is.Items {
			topics = append(topics, it.Name)
		}
	}
	if len(topics) == 0 {
		return nil, 0
	}
	body := &actionBody{Kind: actRebalance, Within: &placementScope{Topics: topics}}
	return []Prepared{{Kind: actRebalance, Body: body, Page: "cluster", Params: map[string]any{"topics": len(topics)}}}, 0
}

// grantRefused gives Koncierge the right that the cluster refused it, when the line of the problem says that a right was refused (a
// refusal of the cluster, not an expired certificate or a lost connection) and the right is one that the reading needs. The account is
// the one Koncierge signs in as; without it, no gesture.
func grantRefused(rc *remedyCtx, is FleetIssue, it diag.Item) (Prepared, bool) {
	text := strings.ToLower(it.Name)
	if rc.principal == "" || !strings.Contains(text, "authoriz") {
		return Prepared{}, false
	}
	acl := security.ACL{Principal: rc.principal, Host: security.Wildcard, Permission: security.Allow}
	switch {
	case strings.HasPrefix(text, "topic configs"):
		acl.ResourceType, acl.Pattern, acl.Name, acl.Operation = security.Topic, security.Literal, security.Wildcard, security.DescribeConfigs
	case strings.HasPrefix(text, "metadata"):
		acl.ResourceType, acl.Pattern, acl.Name, acl.Operation = security.Topic, security.Literal, security.Wildcard, security.Describe
	case strings.HasPrefix(text, "broker configs"):
		acl.ResourceType, acl.Pattern, acl.Name, acl.Operation = security.Cluster, security.Literal, security.ClusterName, security.DescribeConfigs
	case strings.HasPrefix(text, "groups:"), strings.HasPrefix(text, "members:"), strings.HasPrefix(text, "commits:"):
		// Listing the groups, describing them and reading their commits all ask Describe on the group.
		acl.ResourceType, acl.Pattern, acl.Name, acl.Operation = security.Group, security.Literal, security.Wildcard, security.Describe
	case strings.HasPrefix(text, "log dirs"), strings.HasPrefix(text, "reassignments"), strings.HasPrefix(text, "quorum"):
		acl.ResourceType, acl.Pattern, acl.Name, acl.Operation = security.Cluster, security.Literal, security.ClusterName, security.Describe
	default:
		return Prepared{}, false
	}
	return Prepared{Kind: actACLCreate, Body: &actionBody{Kind: actACLCreate, ACLs: []security.ACL{acl}}, Page: "security",
		Params: map[string]any{"principal": rc.principal, "resource_type": string(acl.ResourceType), "name": acl.Name, "operation": string(acl.Operation)}}, true
}

// giveBack returns a demotion that is still open: the undo of its job, the old order back. The object is the number of the job.
func giveBack(rc *remedyCtx, is FleetIssue, it diag.Item) (Prepared, bool) {
	id, err := strconv.ParseInt(it.Name, 10, 64)
	if err != nil {
		return Prepared{}, false
	}
	return Prepared{Kind: actUndo, Body: &actionBody{Kind: actUndo, Job: id}, Page: "cluster", Params: map[string]any{"job": id, "held": it.Value}}, true
}

// electAway elects the leaders of the demotion's own partitions, never the cluster: the preferred election of the cluster would
// give back to an away broker the partitions left, or those of a topic created since, whose first replica it is.
func electAway(_ *remedyCtx, is FleetIssue) ([]Prepared, int) {
	if len(is.Focus.Brokers) == 0 {
		return nil, 0
	}
	body := &actionBody{Kind: actLeaders, Away: slices.Clone(is.Focus.Brokers)}
	return []Prepared{{Kind: actLeaders, Body: body, Page: "cluster"}}, 0
}
