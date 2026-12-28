package security

import (
	"slices"
	"testing"
)

func TestAccountReview(t *testing.T) {
	x := NewIndex([]ACL{
		acl(Topic, Literal, "*", "User:etl", "*", Read, Allow),
		acl(Topic, Literal, "*", "User:etl", "*", Write, Allow),
		acl(Topic, Literal, "orders", "User:app", "*", Read, Allow),
		acl(Topic, Literal, "old", "User:app", "*", Write, Allow),
		acl(Topic, Literal, "older", "User:app", "*", Write, Allow),
		acl(Topic, Literal, "later", "User:maker", "*", Write, Allow),
		acl(Topic, Literal, "later", "User:maker", "*", Create, Allow),
		acl(Topic, Literal, "orders", "User:maker", "*", Read, Allow),
		acl(Cluster, Literal, ClusterName, "User:boss", "*", All, Allow),
	})
	var users []SCRAMUser
	for _, n := range []string{"etl", "app", "maker", "boss", "idle", "root"} {
		users = append(users, SCRAMUser{Name: n, Mechanisms: []SCRAMMechanism{{Mechanism: "SCRAM-SHA-512", Iterations: 8192}}})
	}
	users[0].Mechanisms = []SCRAMMechanism{{Mechanism: "SCRAM-SHA-256", Iterations: 4096}}
	s := Settings{SuperUsersKnown: true, SuperUsers: []string{"User:root"}}
	q := AccountRightsQuery{TopicRightsQuery: TopicRightsQuery{Topology: true, Topics: []string{"orders"}, AllTopics: true, Settings: s}, Users: users, UsersRead: true}
	got := x.ReviewAccounts(q)
	for who, want := range map[string][]Review{
		"etl":   {{Reason: ReviewAllRights}},
		"app":   {{Reason: ReviewGoneTopic, Topic: "old", More: 1}},
		"maker": {},
		"boss":  {},
		"idle":  {{Reason: ReviewNoACL}},
		"root":  {},
	} {
		if r := got.Accounts["User:"+who].Review; !slices.Equal(r, want) {
			t.Errorf("%s: %+v, expected %+v", who, r, want)
		}
	}
	if !got.Accounts["User:boss"].Admin || got.Accounts["User:app"].Admin {
		t.Errorf("admin: %+v", got.Accounts)
	}
	// Neither etl, which can do everything, nor a super user counts in a family.
	i := slices.IndexFunc(got.Families, func(f Family) bool { return f.Name == "orders" })
	if i < 0 || got.Families[i].Readers != 2 || got.Families[i].Writers != 0 || slices.ContainsFunc(got.Families, func(f Family) bool { return f.Name == Wildcard }) {
		t.Errorf("families: %+v", got.Families)
	}
	sum := SummarizeUsers(users, s, &got, true)
	if sum.Accounts != 6 || sum.Weak != 1 || sum.SHA256 != 1 || sum.SHA512Only != 5 || *sum.Supers != 1 ||
		sum.Review.NoACL != 1 || sum.Review.AllRights != 1 || *sum.Review.GoneTopic != 1 {
		t.Errorf("summary: %+v %+v", sum, sum.Review)
	}
	// Without every topic in sight nothing is told gone, and without ACLs nothing is reviewed.
	q.AllTopics = false
	if r := x.ReviewAccounts(q).Accounts["User:app"].Review; len(r) != 0 {
		t.Errorf("unseen: %+v", r)
	}
	if sum := SummarizeUsers(users, Settings{}, nil, false); sum.Review != nil || sum.Supers != nil {
		t.Errorf("no ACL: %+v", sum)
	}
}
