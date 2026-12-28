package security

import (
	"slices"
	"testing"
)

func TestRightsSummary(t *testing.T) {
	x := NewIndex([]ACL{
		acl(Cluster, Literal, ClusterName, "User:ops", "*", Alter, Allow),
		acl(Topic, Literal, "*", "User:etl", "*", Read, Allow),
		acl(Topic, Prefixed, "pub.", "User:*", "*", Read, Allow),
		acl(Topic, Literal, "orders", "User:*", "*", Describe, Allow),
		acl(Topic, Literal, "orders", "User:old", "*", Write, Deny),
		acl(Group, Literal, "billing", "User:app", "*", Read, Allow),
		acl(Group, Literal, "billing", "User:late", "*", Read, Deny),
	})
	q := TopicRightsQuery{Topology: true, Topics: []string{"orders", "pub.a", "pub.b"}, AllTopics: true,
		Settings: Settings{SuperUsersKnown: true, SuperUsers: []string{"User:root"}}}
	b, s := x.RightsSummary(q, x.TopicRights(q), x.AccountRights(AccountRightsQuery{TopicRightsQuery: q}))
	if b.Supers.Count != 1 || !slices.Equal(b.Admins.Sample, []string{"User:ops"}) || !slices.Equal(b.Everywhere.Sample, []string{"User:etl"}) {
		t.Errorf("beyond: %+v", b)
	}
	if b.Groups.Named.Count != 1 || !slices.Equal(b.Groups.Accounts.Sample, []string{"User:app"}) || b.Uncovered.Count != 0 || b.StarOnly.Count != 0 {
		t.Errorf("groups: %+v", b)
	}
	if s.Accounts != 5 || s.ACLs != 7 || s.Denies != 2 || s.Denied.Count != 2 || s.Fallback != FallbackUnknown {
		t.Errorf("summary: %+v", s)
	}
	e := s.Everyone
	if *e.Read != 2 || *e.Written != 0 || e.Grants != 1 || !slices.Equal(e.Operations, []Operation{Read}) || !slices.Equal(e.Sample, []string{"pub.a", "pub.b"}) {
		t.Errorf("everyone: %+v", e)
	}
	q.Topology, q.Topics, q.Settings = false, nil, Settings{}
	b, s = x.RightsSummary(q, x.TopicRights(q), nil)
	if b.Supers != nil || b.Uncovered != nil || s.Everyone.Read != nil || s.Everyone.Grants != 1 {
		t.Errorf("unread: %+v %+v", b, s)
	}
}

// What everyone is given and refused at once is not one of its rights.
func TestEveryoneGrantsAreThoseThatRemain(t *testing.T) {
	x := NewIndex([]ACL{
		acl(Topic, Literal, "orders", "User:*", "*", Create, Allow), acl(Topic, Literal, "orders", "User:*", "*", Create, Deny),
		acl(Group, Literal, "g", "User:*", "*", All, Allow), acl(Group, Literal, "g", "User:*", "*", Delete, Deny),
	})
	_, s := x.RightsSummary(TopicRightsQuery{}, TopicRights{}, nil)
	if e := s.Everyone; e.Grants != 1 || !slices.Equal(e.Operations, []Operation{Read}) {
		t.Errorf("%+v", e)
	}
}

// A topic open to everyone from one machine is not open from everywhere, and a prefix of groups is not a group.
func TestRightsSummarySaysTheMachinesAndThePatterns(t *testing.T) {
	x := NewIndex([]ACL{
		acl(Topic, Literal, "orders", "User:*", "10.0.0.1", Write, Allow),
		acl(Group, Literal, "app-", "User:a", "*", Read, Allow), acl(Group, Prefixed, "app-", "User:a", "*", Read, Allow),
	})
	q := TopicRightsQuery{Topology: true, Topics: []string{"orders"}}
	b, s := x.RightsSummary(q, x.TopicRights(q), nil)
	if w := s.Everyone.WrittenFrom; w == nil || !slices.Equal(w.OnlyFrom, []string{"10.0.0.1"}) || s.Everyone.ReadFrom != nil {
		t.Errorf("%+v", s.Everyone)
	}
	if want := []RowKey{{Literal, "app-"}, {Prefixed, "app-"}}; b.Groups.Named.Count != 2 || !slices.Equal(b.Groups.Named.Sample, want) {
		t.Errorf("%+v", b.Groups.Named)
	}
}

func TestRightsSummaryEveryoneAnyCountsDescribe(t *testing.T) {
	x := NewIndex([]ACL{
		acl(Topic, Prefixed, "", "User:*", "*", Describe, Allow),
		acl(Cluster, Literal, "kafka-cluster", "User:*", "*", DescribeConfigs, Allow),
		acl(Topic, Literal, "orders", "User:*", "*", Read, Deny),
	})
	q := TopicRightsQuery{Settings: Settings{}}
	_, s := x.RightsSummary(q, x.TopicRights(q), nil)
	if s.Everyone.Any != 2 || s.Everyone.Grants != 0 {
		t.Errorf("everyone: %+v", s.Everyone)
	}
}
