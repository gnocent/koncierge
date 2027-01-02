package security

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
)

// reachByAuthorize is TopicReach worked out topic by topic with Authorize: what an empty host is given, what
// some machines only are given, and what User:* and the default of the brokers give alone.
func reachByAuthorize(acls []ACL, principal string, topics []string, s Settings, hosts []string) (out NameReach) {
	x := NewIndex(acls)
	var noStar []ACL
	for _, a := range acls {
		if !(a.Principal == WildcardPrincipal && a.Permission == Allow) {
			noStar = append(noStar, a)
		}
	}
	alone := NewIndex(noStar)
	deny := false
	apart := s
	apart.AllowEveryone = &deny
	for _, n := range topics {
		for i, op := range []Operation{Read, Write} {
			r := &out.Read
			if i == 1 {
				r = &out.Write
			}
			v := x.Authorize(principal, "", Topic, n, op, s)
			switch {
			case v.Result == Allowed:
				r.Topics++
				if alone.Authorize(principal, "", Topic, n, op, apart).Result != Allowed {
					r.Everyone++
				}
				refused := slices.DeleteFunc(slices.Clone(hosts), func(h string) bool { return x.Authorize(principal, h, Topic, n, op, s).Result == Allowed })
				if len(refused) > 0 {
					r.ExceptTopics++
					r.Except = append(r.Except, refused...)
				}
			case v.Result == Unknown && i == 0:
				out.Unknown++
			case slices.ContainsFunc(hosts, func(h string) bool { return x.Authorize(principal, h, Topic, n, op, s).Result == Allowed }):
				r.HostsTopics++
			}
		}
	}
	for _, r := range []*ReachOp{&out.Read, &out.Write} {
		slices.Sort(r.Except)
		r.Except = slices.Compact(r.Except)
	}
	return out
}

func TestTopicReachAnswersLikeAuthorize(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 11))
	topics := []string{}
	for _, p := range []string{"a", "a.b", "b", "orders.", "orders.eu", "pay.x", "pay.y", "z"} {
		topics = append(topics, p)
	}
	slices.Sort(topics)
	names := []string{"a", "a.b", "b", "orders.", "orders.eu", "pay.", "pay.x", "gone", WildcardPrincipal}
	hosts := []string{"*", "10.0.0.1", "10.0.0.2"}
	principals := []string{"User:me", "User:other", WildcardPrincipal}
	allow, deny := true, false
	settings := []Settings{
		{}, {AllowEveryone: &allow}, {AllowEveryone: &deny},
		{SuperUsersKnown: true, SuperUsers: []string{"User:me"}, AllowEveryone: &deny},
		{SuperUsersKnown: true, AllowEveryone: &allow},
	}
	for round := 0; round < 400; round++ {
		var acls []ACL
		for n := rng.IntN(7); n >= 0; n-- {
			name := names[rng.IntN(len(names))]
			pattern := Literal
			switch {
			case name == WildcardPrincipal:
				name = Wildcard
			case rng.IntN(2) == 0:
				pattern = Prefixed
			}
			op := []Operation{Read, Write, All}[rng.IntN(3)]
			perm := Allow
			if rng.IntN(4) == 0 {
				perm = Deny
			}
			acls = append(acls, acl(Topic, pattern, name, principals[rng.IntN(len(principals))], hosts[rng.IntN(len(hosts))], op, perm))
		}
		acls = append(acls, acl(Group, Literal, "g", "User:me", "*", Read, Allow))
		s := settings[round%len(settings)]
		got := NewIndex(acls).TopicReach(context.Background(), "User:me", topics, s)
		want := reachByAuthorize(acls, "User:me", topics, s, hosts[1:])
		counts := func(r ReachOp) string {
			return fmt.Sprint(r.Topics, r.Everyone, r.HostsTopics, r.ExceptTopics, r.Except)
		}
		if !got.Computed || counts(got.Read) != counts(want.Read) || counts(got.Write) != counts(want.Write) || got.Unknown != want.Unknown {
			t.Fatalf("round %d, settings %d, ACLs %v\n got read %+v write %+v unknown %d\nwant read %+v write %+v unknown %d", round, round%len(settings), acls,
				got.Read, got.Write, got.Unknown, want.Read, want.Write, want.Unknown)
		}
	}
}

func TestUnknownFallbackIsSaid(t *testing.T) {
	x := NewIndex([]ACL{acl(Topic, Literal, "a", "User:me", "*", Read, Allow)})
	got := x.TopicReach(context.Background(), "User:me", []string{"a", "b", "c"}, Settings{})
	if got.Unknown != 2 || got.Read.Topics != 1 || got.Write.Topics != 0 || got.ACLs != 1 || got.SuperUser != nil {
		t.Errorf("%+v", got)
	}
}

func TestAnAccountWithoutACLGetsWhatEveryoneIsGiven(t *testing.T) {
	x := NewIndex([]ACL{acl(Topic, Prefixed, "pay.", WildcardPrincipal, "*", Read, Allow), acl(Topic, Literal, "pay.x", "User:me", "10.0.0.1", Write, Allow)})
	deny := false
	got := x.TopicReach(context.Background(), "User:nobody", []string{"a", "pay.x", "pay.y"}, Settings{AllowEveryone: &deny})
	if got.ACLs != 0 || got.Read.Topics != 2 || got.Read.Everyone != 2 || got.Write.Topics != 0 {
		t.Errorf("%+v", got)
	}
	got = x.TopicReach(context.Background(), "User:me", []string{"a", "pay.x", "pay.y"}, Settings{AllowEveryone: &deny})
	if got.Write.Topics != 0 || got.Write.HostsTopics != 1 || !slices.Equal(got.Write.Hosts, []string{"10.0.0.1"}) || got.Read.Everyone != 2 {
		t.Errorf("a machine only: %+v", got)
	}
}

func TestADenialFromAMachineIsTold(t *testing.T) {
	x := NewIndex([]ACL{acl(Topic, Prefixed, "pay.", "User:me", "*", Read, Allow), acl(Topic, Literal, "pay.x", "User:me", "10.1.2.3", Read, Deny)})
	got := x.TopicReach(context.Background(), "User:me", []string{"a", "pay.x", "pay.y"}, Settings{})
	if got.Read.Topics != 2 || got.Read.ExceptTopics != 1 || !slices.Equal(got.Read.Except, []string{"10.1.2.3"}) || got.Write.Except == nil || got.Write.ExceptTopics != 0 {
		t.Errorf("%+v", got)
	}
}

func TestTopicReachStopsWhenTheTimeIsOut(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	x := NewIndex([]ACL{acl(Topic, Literal, "a", "User:me", "*", Read, Allow)})
	if got, _ := json.Marshal(x.TopicReach(ctx, "User:me", []string{"a"}, Settings{})); string(got) != `{"computed":false,"topics":1,"acls":1,"read":{"topics":0,"everyone":0,"hosts_topics":0},"write":{"topics":0,"everyone":0,"hosts_topics":0},"unknown":0}` {
		t.Errorf("past the time: %s", got)
	}
	// Out in the middle: the reading is done, the writing is not, and neither is told.
	half := &countedContext{Context: context.Background(), left: 1}
	if got := x.TopicReach(half, "User:me", []string{"a"}, Settings{}); got.Computed || got.Read.Topics != 0 || got.Read.Hosts == nil || got.Write.Hosts == nil {
		t.Errorf("half done: %+v", got)
	}
}

// countedContext is out of time after a few looks at it.
type countedContext struct {
	context.Context
	left int
}

func (c *countedContext) Err() error {
	if c.left--; c.left < 0 {
		return context.DeadlineExceeded
	}
	return nil
}

func BenchmarkTopicReach(b *testing.B) {
	var acls []ACL
	topics := make([]string, 25000)
	for i := range topics {
		topics[i] = fmt.Sprintf("team%03d.topic%05d", i%500, i)
	}
	slices.Sort(topics)
	for i := 0; i < 500; i++ {
		acls = append(acls, acl(Topic, Prefixed, fmt.Sprintf("team%03d.", i), "User:me", "*", Read, Allow))
	}
	x := NewIndex(acls)
	for b.Loop() {
		x.TopicReach(context.Background(), "User:me", topics, Settings{})
	}
}
