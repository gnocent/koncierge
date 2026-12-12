package sim

import (
	"context"
	"errors"
	"slices"
	"testing"

	"koncierge/internal/clock"
	"koncierge/internal/security"
)

func TestTheAccessIsDrawnFromTheTopology(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewManual(t0)
	a, err := New("small", clk)
	if err != nil {
		t.Fatal(err)
	}
	b, err := New("small", clk)
	if err != nil {
		t.Fatal(err)
	}
	acls, err := a.ACLs(ctx)
	if err != nil || len(acls) < 40 {
		t.Fatalf("%d ACLs, %v", len(acls), err)
	}
	// The same preset draws the same access.
	again, _ := b.ACLs(ctx)
	if !slices.Equal(acls, again) {
		t.Errorf("two clusters of the same preset have other ACLs")
	}
	// A copy: what the caller does with it does not reach the cluster.
	acls[0].Name = "changed"
	if fresh, _ := a.ACLs(ctx); fresh[0].Name == "changed" {
		t.Errorf("the list is the one of the cluster")
	}

	types, denies, wildcard, hosts := map[security.ResourceType]bool{}, 0, false, false
	seen := map[security.ACL]bool{}
	for _, acl := range again {
		types[acl.ResourceType] = true
		if acl.Permission == security.Deny {
			denies++
		}
		wildcard = wildcard || acl.Principal == security.WildcardPrincipal
		hosts = hosts || acl.Host != security.Wildcard
		if seen[acl] {
			t.Errorf("%+v is listed twice", acl)
		}
		seen[acl] = true
		if acl.Pattern != security.Literal && acl.Pattern != security.Prefixed || acl.Name == "" || acl.Principal == "" || !acl.ResourceType.Valid() {
			t.Errorf("%+v", acl)
		}
	}
	for _, want := range []security.ResourceType{security.Topic, security.Group, security.Cluster, security.TransactionalID} {
		if !types[want] {
			t.Errorf("no ACL on a %s", want)
		}
	}
	if denies == 0 || !wildcard || !hosts {
		t.Errorf("%d denials, a User:* ACL: %v, an ACL by host: %v", denies, wildcard, hosts)
	}

	users, err := a.SCRAMUsers(ctx)
	if err != nil || len(users) == 0 {
		t.Fatalf("%v, %v", users, err)
	}
	mechanisms := map[string]bool{}
	for _, u := range users {
		for _, m := range u.Mechanisms {
			mechanisms[m.Mechanism] = true
			if m.Iterations < 4096 {
				t.Errorf("%s: %d iterations", u.Name, m.Iterations)
			}
		}
	}
	if !mechanisms["SCRAM-SHA-256"] || !mechanisms["SCRAM-SHA-512"] {
		t.Errorf("mechanisms: %v", mechanisms)
	}
	quotas, err := a.Quotas(ctx)
	if err != nil {
		t.Fatal(err)
	}
	types2 := map[string]bool{}
	for _, q := range quotas {
		for _, e := range q.Entity {
			types2[e.Type] = true
		}
	}
	if !types2["user"] || !types2["client-id"] || !types2["ip"] {
		t.Errorf("entities: %v", types2)
	}
}

// The default of a Spec is no authorizer, and wide is the preset that has none.
func TestNoAuthorizer(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]*Cluster{
		"a Spec":      NewSpec(Spec{Topics: []TopicSpec{{Name: "t", Partitions: 1}}}, clock.NewManual(t0)),
		"preset wide": mustNew(t, "wide"),
	} {
		if _, err := c.ACLs(ctx); !errors.Is(err, security.ErrNoAuthorizer) || security.StateOf(err) != security.StateNoAuthorizer {
			t.Errorf("%s: %v", name, err)
		}
		// The accounts and the quotas need none: the cluster has none to list.
		if users, err := c.SCRAMUsers(ctx); err != nil || len(users) != 0 {
			t.Errorf("%s: %v, %v", name, users, err)
		}
		if quotas, err := c.Quotas(ctx); err != nil || len(quotas) != 0 {
			t.Errorf("%s: %v, %v", name, quotas, err)
		}
		topo, err := c.Topology(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := topo.Brokers[0].Config["authorizer.class.name"]; ok {
			t.Errorf("%s: a broker names an authorizer", name)
		}
	}
}

func mustNew(t *testing.T, preset string) *Cluster {
	t.Helper()
	c, err := New(preset, clock.NewManual(t0))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// The brokers of a preset tell the settings of the authorizer, but for large's.
func TestTheBrokersTellTheSettingsOrNot(t *testing.T) {
	for preset, shown := range map[string]bool{"small": true, "demo": true, "large": false} {
		topo, err := mustNew(t, preset).Topology(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range topo.Brokers {
			_, super := b.Config["super.users"]
			_, allow := b.Config["allow.everyone.if.no.acl.found"]
			if b.Config["authorizer.class.name"] == "" || super != shown || allow != shown {
				t.Fatalf("%s: broker %d: %v", preset, b.ID, b.Config)
			}
		}
	}
}

// Tens of thousands of ACLs for the 25,000 topics of large, none twice.
func TestLargeHasTensOfThousandsOfACLs(t *testing.T) {
	acls, err := mustNew(t, "large").ACLs(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(acls) < 15_000 || len(acls) > 30_000 {
		t.Errorf("%d ACLs", len(acls))
	}
	seen := make(map[security.ACL]bool, len(acls))
	for _, a := range acls {
		if seen[a] {
			t.Fatalf("%+v is listed twice", a)
		}
		seen[a] = true
	}
}
