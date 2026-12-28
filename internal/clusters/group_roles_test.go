package clusters

import (
	"net/url"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/sim"
	"koncierge/internal/source"
)

type roleAnswer struct {
	Roles    rolesOut                  `json:"roles"`
	Balance  diag.Balance              `json:"balance"`
	Timeouts map[string]memberTimeouts `json:"timeouts"`
	Group    struct {
		Members []struct {
			ID string `json:"id"`
		} `json:"members"`
	} `json:"group"`
}

func (r *rig) groupPage(t *testing.T, name, query string) (roleAnswer, int) {
	t.Helper()
	var a roleAnswer
	s := r.get("/api/v1/clusters/demo/groups/"+url.PathEscape(name)+query, &a)
	return a, s
}

func TestThePageOfAClassicGroupTellsTheCoordinatorAndTheLeader(t *testing.T) {
	r := topologieRig(t)
	a, s := r.groupPage(t, "orders-enricher", "")
	if s != 200 {
		t.Fatalf("%d", s)
	}
	co := a.Roles.Coordinator
	if co.Rack == "" || co.Host == "" || co.Unreachable || co.Coordinated < 1 {
		t.Errorf("coordinator: %+v", co)
	}
	l := a.Roles.Leader
	if l == nil || l.Member != a.Group.Members[1].ID || l.From != "stream" || l.AssignMs == nil || *l.AssignMs != 14000 || !l.AssignSlow || l.ClientID != "orders-enricher-2" || l.Host != "10.10.1.22" {
		t.Errorf("leader: %+v (%q)", l, a.Roles.LeaderReason)
	}
	// 3 members for 4 partitions: unbalanced, and the partitions allow no better
	if a.Balance.State != diag.BalanceUnbalanced || a.Balance.Cause != diag.CausePartitions || a.Balance.Even == nil || a.Balance.Even.Partitions != 6 {
		t.Errorf("balance: %+v", a.Balance)
	}
	// the delays that the members declared
	for _, m := range a.Group.Members {
		if tm := a.Timeouts[m.ID]; tm.SessionMs != 45000 || tm.RebalanceMs != 300000 || tm.SessionHigh || tm.RebalanceHigh {
			t.Errorf("timeouts of %s: %+v", m.ID, tm)
		}
	}
	b, _ := r.groupPage(t, "report-builder", "")
	for _, tm := range b.Timeouts {
		if tm.SessionMs != 90000 || !tm.SessionHigh || tm.RebalanceMs != 1800000 || !tm.RebalanceHigh {
			t.Errorf("report-builder: %+v", tm)
		}
	}
}

func TestThePageOfTheOtherGroupsSaysWhyThereIsNoLeader(t *testing.T) {
	r := topologieRig(t)
	for name, why := range map[string]string{"inventory-sync": leaderConsumer, "mail-queue": leaderNone, "delivery-streams": leaderNone, "archive-loader": "not_held"} {
		a, s := r.groupPage(t, name, "")
		if s != 200 || a.Roles.Leader != nil || a.Roles.LeaderReason != why {
			t.Errorf("%s: %d leader %+v reason %q, want %q", name, s, a.Roles.Leader, a.Roles.LeaderReason, why)
		}
	}
	if a, _ := r.groupPage(t, "mail-queue", ""); a.Balance.State != diag.BalanceNotApplicable {
		t.Errorf("share balance: %+v", a.Balance)
	}
}

func TestACoordinatorSetAsideIsSaidOnThePageOfItsGroup(t *testing.T) {
	r := topologieRig(t)
	a, _ := r.groupPage(t, sim.TopologieAsideGroup, "")
	if a.Roles.Coordinator.ID != sim.TopologieAside || !a.Roles.Coordinator.Unreachable {
		t.Errorf("coordinator: %+v", a.Roles.Coordinator)
	}
}

func TestAtAPastDateTheLeaderComesFromTheLastRebalanceEvent(t *testing.T) {
	r := topologieRig(t)
	before := r.clk.Now().UnixMilli()
	if err := r.sim.SetGroupMembers("orders-enricher", 2); err != nil {
		t.Fatal(err)
	}
	r.run(4)
	after := r.clk.Now().UnixMilli()
	a, s := r.groupPage(t, "orders-enricher", "?at="+itoa(after))
	if s != 200 || a.Roles.Leader == nil || a.Roles.Leader.From != "event" || a.Roles.Leader.AssignMs == nil || *a.Roles.Leader.AssignMs != 14000 || a.Roles.Leader.ClientID == "" {
		t.Fatalf("after the rebalance: %d %+v (%q)", s, a.Roles.Leader, a.Roles.LeaderReason)
	}
	// before any rebalance event, nothing is said, with the reason; the balance is that of the speeds of the date
	b, _ := r.groupPage(t, "orders-enricher", "?at="+itoa(before-1))
	if b.Roles.Leader != nil || b.Roles.LeaderReason != leaderNoEvent {
		t.Errorf("before: %+v %q", b.Roles.Leader, b.Roles.LeaderReason)
	}
	if b.Balance.State == diag.BalanceUnmeasured || len(b.Balance.Members) != len(b.Group.Members) {
		t.Errorf("balance at a date: %+v", b.Balance)
	}
	if len(b.Timeouts) != 0 {
		t.Errorf("no delay at a date: %v", b.Timeouts)
	}
}

func TestAManualGroupHasNoLeaderNorAnEmptyGroupAtADate(t *testing.T) {
	manual := &source.Group{Name: "m", State: "Empty"}
	if why := noLeaderBy(manual, true); why != leaderNone {
		t.Errorf("manual, live: %q", why)
	}
	if why := noLeaderBy(manual, false); why != leaderNone {
		t.Errorf("manual, at a date: %q", why)
	}
	gone := &source.Group{Name: "g", State: "Empty", ProtocolType: "consumer"}
	if why := noLeaderBy(gone, false); why != leaderNoMember { // the last rebalance names a leader that left
		t.Errorf("empty, at a date: %q", why)
	}
	if why := noLeaderBy(&source.Group{Name: "g", ProtocolType: "consumer", Members: []source.Member{{ID: "x"}}}, false); why != "" {
		t.Errorf("with a member: %q", why)
	}
}
