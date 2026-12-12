package sim

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"

	"koncierge/internal/clock"
)

// The preset gestes has the groups and the topics that the gestures of a group are played on.
func TestThePresetGestesHasItsGroups(t *testing.T) {
	c, err := New("gestes", clock.NewManual(time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	topo, err := c.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if tp := topo.Topic("orders"); tp == nil || len(tp.Partitions) != 24 {
		t.Fatalf("orders: %+v", tp)
	}
	if tp := topo.Topic("customers"); tp == nil || tp.Config["cleanup.policy"] != "compact" {
		t.Errorf("customers: %+v", tp)
	}
	sink := topo.Group("billing-sink")
	if sink == nil || len(sink.Members) != 3 {
		t.Fatalf("billing-sink: %+v", sink)
	}
	hosts := map[string]bool{}
	for _, m := range sink.Members {
		hosts[m.ClientHost] = true
	}
	if len(hosts) != 3 {
		t.Errorf("hosts: %v", hosts)
	}
	for _, name := range []string{"orders-archive", "customers-sync"} {
		if g := topo.Group(name); g == nil || g.State != "Empty" {
			t.Errorf("%s: %+v", name, g)
		}
	}
}

// B2b (v30): the preset also holds the group with a static member, the group never seen with members and the group of 200
// partitions whose 41st and 133rd are blocked.
func TestThePresetGestesHasTheGroupsOfB2b(t *testing.T) {
	c, err := New("gestes", clock.NewManual(time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	topo, err := c.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	inv := topo.Group("invoices-static")
	if inv == nil || len(inv.Members) != 2 || inv.Members[0].InstanceID != "" || inv.Members[1].InstanceID != "invoices-pod-2" {
		t.Fatalf("invoices-static: %+v", inv)
	}
	if g := topo.Group("legacy-reporting"); g == nil || g.State != "Empty" || len(g.Members) != 0 {
		t.Errorf("legacy-reporting: %+v", g)
	}
	if tp := topo.Topic("orders.history"); tp == nil || len(tp.Partitions) != 200 {
		t.Fatalf("orders.history: %+v", tp)
	}
	if g := topo.Group("history-sink"); g == nil || len(g.Members) != 2 {
		t.Errorf("history-sink: %+v", g)
	}
	// The frozen partitions are the ones that fall behind alone.
	off, err := c.Offsets(context.Background(), []string{"orders.history"}, []string{"history-sink"})
	if err != nil {
		t.Fatal(err)
	}
	if len(off.Commits["history-sink"]["orders.history"]) != 200 {
		t.Errorf("commits of history-sink: %d", len(off.Commits["history-sink"]["orders.history"]))
	}
}

// Deleting a group, as Kafka does: refused for a group that has members and for one that does not exist, done for a group
// without member, which leaves the topology with its positions.
func TestGroupDeleteRefusesMembersAndTakesTheEmptyOnes(t *testing.T) {
	c, err := New("gestes", clock.NewManual(time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := c.GroupDelete(ctx, "invoices-static"); !errors.Is(err, kerr.NonEmptyGroup) {
		t.Errorf("a group that has members: %v", err)
	}
	if err := c.GroupDelete(ctx, "nobody"); !errors.Is(err, kerr.GroupIDNotFound) {
		t.Errorf("an unknown group: %v", err)
	}
	if err := c.GroupDelete(ctx, "legacy-reporting"); err != nil {
		t.Fatalf("an empty group: %v", err)
	}
	topo, _ := c.Topology(ctx)
	if topo.Group("legacy-reporting") != nil {
		t.Error("the group is still in the topology")
	}
	off, _ := c.Offsets(ctx, nil, []string{"legacy-reporting"})
	if len(off.Commits["legacy-reporting"]) != 0 {
		t.Errorf("its positions stay: %v", off.Commits["legacy-reporting"])
	}
	if err := c.GroupDelete(ctx, "legacy-reporting"); !errors.Is(err, kerr.GroupIDNotFound) {
		t.Errorf("the second time: %v", err)
	}
}

// Removing a static member: only by the id and the instance read together; the others stay under their ids, the last one leaves an
// empty group.
func TestMemberRemoveChecksTheIdentityOfTheStaticMember(t *testing.T) {
	c, err := New("gestes", clock.NewManual(time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	topo, _ := c.Topology(ctx)
	members := topo.Group("invoices-static").Members
	static, dynamic := members[1], members[0]
	if err := c.MemberRemove(ctx, "invoices-static", "somebody-else", static.InstanceID); !errors.Is(err, kerr.FencedInstanceID) {
		t.Errorf("an id that is not the instance's: %v", err)
	}
	if err := c.MemberRemove(ctx, "invoices-static", static.ID, "no-such-pod"); !errors.Is(err, kerr.UnknownMemberID) {
		t.Errorf("an instance that nobody holds: %v", err)
	}
	if err := c.MemberRemove(ctx, "invoices-static", dynamic.ID, ""); !errors.Is(err, kerr.UnknownMemberID) {
		t.Errorf("a dynamic member has no instance to be removed by: %v", err)
	}
	if err := c.MemberRemove(ctx, "invoices-static", static.ID, static.InstanceID); err != nil {
		t.Fatalf("the member as read: %v", err)
	}
	topo, _ = c.Topology(ctx)
	left := topo.Group("invoices-static")
	if len(left.Members) != 1 || left.Members[0].ID != dynamic.ID || len(left.Members[0].Assigned["orders.retry"]) != 6 {
		t.Errorf("the other member keeps its id and takes all the partitions: %+v", left.Members)
	}
	// The same pair a second time: the member is gone.
	if err := c.MemberRemove(ctx, "invoices-static", static.ID, static.InstanceID); !errors.Is(err, kerr.UnknownMemberID) {
		t.Errorf("a member already gone: %v", err)
	}
}

// A second group with a static member, for the specs that must not depend on the removal played on invoices-static.
func TestThePresetGestesHasASecondStaticGroup(t *testing.T) {
	c, err := New("gestes", clock.NewManual(time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	topo, err := c.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	g := topo.Group("invoices-pods")
	if g == nil || len(g.Members) != 2 || g.Members[0].InstanceID != "" || g.Members[1].InstanceID != "invoices-pod-7" {
		t.Fatalf("invoices-pods: %+v", g)
	}
}
