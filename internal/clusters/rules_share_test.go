package clusters

import (
	"context"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/source"
)

// shareSim adds a share group without member to the simulator, whose lag the test chooses.
type shareSim struct {
	source.Source
	lag   int64
	cause string // the group is unreadable
}

func (s *shareSim) Topology(ctx context.Context) (*source.Topology, error) {
	topo, err := s.Source.Topology(ctx)
	if err != nil {
		return nil, err
	}
	topo.Groups = append(topo.Groups, source.Group{Name: "share-g", State: "Empty", Type: "share", ProtocolType: "share"})
	slices.SortFunc(topo.Groups, func(a, b source.Group) int { return strings.Compare(a.Name, b.Name) })
	return topo, nil
}

func (s *shareSim) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	out, err := s.Source.Offsets(ctx, topics, groups)
	if err != nil {
		return nil, err
	}
	sl := source.ShareLag{Unreadable: s.cause}
	if s.cause == "" {
		sl.Topics = map[string]map[int32]source.SharePartition{"orders": {0: {Start: 0, Lag: s.lag}}}
	}
	out.Share = map[string]source.ShareLag{"share-g": sl}
	return out, nil
}

// A rule on the messages to read crosses for a share group, whose lag is the one of the broker
// and which has no member to read the topic from; a lag that is not read is no reading, so that
// a rule that fires under a threshold does not fire for it.
func TestAThresholdOnTheLagOfAShareGroup(t *testing.T) {
	r := rigRules(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\nalerts:\n  rules:\n"+
		"    - {name: share-backlog, metric: group.lag_messages, op: \">=\", value: 300, match: \"^share-\"}\n"+
		"    - {name: share-quiet, metric: group.lag_messages, op: \"<\", value: 10, match: \"^share-\"}\n")
	sh := &shareSim{Source: r.sim, lag: 509}
	r.c.coll.SetSource(sh)
	r.sampleEvaluating(6)
	back, ok := r.ruleIssueOf("share-backlog")
	if !ok || back.Total != 1 || back.Items[0].Name != "share-g" || back.Items[0].Reading == nil || *back.Items[0].Reading != 509 {
		t.Fatalf("a share group with 509 messages to read: %+v", back)
	}
	if _, ok := r.ruleIssueOf("share-quiet"); ok {
		t.Error("509 messages are under 10")
	}

	sh.cause = "GROUP_AUTHORIZATION_FAILED: Group authorization failed."
	r.sampleEvaluating(6)
	if _, ok := r.ruleIssueOf("share-quiet"); ok {
		t.Error("a lag that is not read was taken for 0 and crossed the threshold under 10")
	}
	// The group still exists and its lag is no longer read: it stays in the problem, not measured, with the last value it had.
	if back, ok := r.ruleIssueOf("share-backlog"); !ok || back.Total != 1 || *back.Items[0].Reading != 509 {
		t.Errorf("a lag that is no longer read closes the alert: %+v", back)
	}
}
