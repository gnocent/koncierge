package clusters

import (
	"net/url"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/sim"
)

// topologieRig reads the preset topologie for a while: the rates of the partitions are measured.
func topologieRig(t *testing.T) *rig {
	t.Helper()
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: topologie\n    collect: {consumer_offsets: true}\n")
	r.run(12)
	return r
}

type groupList struct {
	Items  []groupOut  `json:"items"`
	Counts groupCounts `json:"counts"`
}

func (r *rig) groupList(t *testing.T, query string) (groupList, int) {
	t.Helper()
	var l groupList
	s := r.get("/api/v1/clusters/demo/groups?limit=200"+query, &l)
	return l, s
}

func byGroupName(l groupList) map[string]groupOut {
	m := map[string]groupOut{}
	for _, o := range l.Items {
		m[o.Name] = o
	}
	return m
}

func TestTheListOfGroupsTellsTheCoordinatorAndTheBalance(t *testing.T) {
	r := topologieRig(t)
	l, s := r.groupList(t, "")
	if s != 200 {
		t.Fatalf("groups: %d", s)
	}
	by := byGroupName(l)
	if g := by[sim.TopologieBusy]; g.Coordinator != sim.TopologieBusyBroker || g.CoordinatorUnreachable {
		t.Errorf("busy: coordinator %d unreachable %v", g.Coordinator, g.CoordinatorUnreachable)
	}
	// 3 members for 4 partitions of equal rates, 12 members for 6: unbalanced, the partitions allow no better; 12 members leave 6 idle
	if b := by["orders-enricher"].Balance; b == nil || b.State != diag.BalanceUnbalanced {
		t.Errorf("orders-enricher: %+v", b)
	}
	if b := by["notifications-dispatcher"].Balance; b == nil || b.State != diag.BalanceUnbalanced || b.Idle != 6 {
		t.Errorf("notifications-dispatcher: %+v", b)
	}
	if b := by["mail-queue"].Balance; b == nil || b.State != diag.BalanceNotApplicable {
		t.Errorf("share: %+v", b)
	}
	if b := by["archive-loader"].Balance; b == nil || b.State == diag.BalanceBalanced {
		t.Errorf("a group with no member is never balanced: %+v", b)
	}
	total := 0
	for _, n := range l.Counts.Balance {
		total += n
	}
	if total != len(l.Items) {
		t.Errorf("counts.balance adds up to %d, %d groups: %v", total, len(l.Items), l.Counts.Balance)
	}
	if len(l.Counts.Balance) != len(balanceStates) {
		t.Errorf("counts: %v", l.Counts.Balance)
	}
}

func TestTheFiltersOfWhereAGroupRuns(t *testing.T) {
	r := topologieRig(t)
	one := func(q string) map[string]groupOut {
		l, s := r.groupList(t, q)
		if s != 200 {
			t.Fatalf("%s: %d", q, s)
		}
		return byGroupName(l)
	}
	if got := one("&host=" + sim.TopologieSharedHost); len(got) != 1 || got["livraisons-sync"].Name == "" {
		t.Errorf("host: %v", got)
	} else if h := got["livraisons-sync"]; h.MembersHere == nil || *h.MembersHere != 37 {
		// the panel of a machine says how many members of each group are on it
		t.Errorf("members here: %+v", h.MembersHere)
	}
	// without the filter, nothing is said of "here"
	if all := one(""); all["livraisons-sync"].MembersHere != nil || all["livraisons-sync"].LeaderHere {
		t.Errorf("members here without a filter: %+v", all["livraisons-sync"])
	}
	if got := one("&net=" + url.QueryEscape("10.20.2.0/24")); got["livraisons-sync"].Name == "" || got["report-builder"].Name == "" || got["orders-enricher"].Name != "" {
		t.Errorf("net: %d groups", len(got))
	}
	if got := one("&net=" + url.QueryEscape("fd00:10:5::/48")); len(got) != 1 || got["edge-gateway"].Name == "" {
		t.Errorf("net v6: %v", got)
	}
	got := one("&coordinator=7")
	if got[sim.TopologieBusy].Name == "" {
		t.Errorf("coordinator 7: %v", got)
	}
	for _, g := range got {
		if g.Coordinator != 7 {
			t.Errorf("%s coordinated by %d", g.Name, g.Coordinator)
		}
	}
	// the groups that read a partition that broker 7 leads, listed once
	exposed := one("&broker=7")
	if len(exposed) == 0 {
		t.Error("broker 7: no group exposed")
	}
	both := one("&broker=1,99")
	none := one("&broker=99")
	if len(none) != 0 || len(both) < len(one("&broker=1")) {
		t.Errorf("broker=1,99: %d, broker=99: %d", len(both), len(none))
	}
	// a block: the counts of the others keep their own filter off
	l, _ := r.groupList(t, "&balance=unbalanced")
	if len(l.Items) == 0 || l.Counts.Balance[diag.BalanceUnbalanced] != len(l.Items) || l.Counts.Balance[diag.BalanceBalanced] == 0 && l.Counts.Balance[diag.BalanceIdle] == 0 && l.Counts.Balance[diag.BalanceNoMember] == 0 {
		t.Errorf("balance=unbalanced: %d items, counts %v", len(l.Items), l.Counts.Balance)
	}
	for _, o := range l.Items {
		if o.Balance == nil || o.Balance.State != diag.BalanceUnbalanced {
			t.Errorf("%s: %+v", o.Name, o.Balance)
		}
	}
}

func TestTheFiltersOfWhereAGroupRunsRefuseWhatIsNotTheirs(t *testing.T) {
	r := topologieRig(t)
	for _, q := range []string{"&net=abc", "&net=10.0.0.1", "&coordinator=x", "&coordinator=-1", "&broker=a", "&broker=1,b", "&balance=fair"} {
		if _, s := r.groupList(t, q); s != 400 {
			t.Errorf("%s: %d", q, s)
		}
	}
	if _, s := r.groupList(t, "&broker=1,99"); s != 200 {
		t.Errorf("broker=1,99: %d", s)
	}
}

func TestACoordinatorSetAsideIsUnreachable(t *testing.T) {
	r := topologieRig(t)
	r.run(12) // the broker is muted 5 s after the start
	l, _ := r.groupList(t, "")
	g := byGroupName(l)[sim.TopologieAsideGroup]
	if g.Coordinator != sim.TopologieAside || !g.CoordinatorUnreachable {
		t.Errorf("audit-trail: coordinator %d unreachable %v", g.Coordinator, g.CoordinatorUnreachable)
	}
}

// The zoom on a machine counts the groups its brokers expose: the classes under the filter `broker` add up to the groups listed.
func TestTheClassCountsFollowTheFilterBroker(t *testing.T) {
	r := topologieRig(t)
	l, s := r.groupList(t, "&broker=7&limit=1")
	if s != 200 {
		t.Fatalf("broker=7: %d", s)
	}
	all, _ := r.groupList(t, "&limit=1")
	sum := func(c map[string]int) (n int) {
		for _, v := range c {
			n += v
		}
		return n
	}
	exposed, total := sum(l.Counts.Class), sum(all.Counts.Class)
	if exposed == 0 || exposed >= total {
		t.Errorf("class counts under broker=7: %v, without: %v", l.Counts.Class, all.Counts.Class)
	}
	if _, ok := l.Counts.Class[classNone]; !ok {
		t.Errorf("class counts miss %q: %v", classNone, l.Counts.Class)
	}
}

// What a broker, a machine or a rack says « late » is what the board that its link opens calls late.
func TestTheLateCountIsThatOfTheBoard(t *testing.T) {
	r := topologieRig(t)
	r.run(120)
	l, s := r.groupList(t, "&limit=1")
	if s != 200 {
		t.Fatalf("list: %d", s)
	}
	var b boardOut
	if s := r.get("/api/v1/clusters/demo/consumers/board", &b); s != 200 {
		t.Fatalf("board: %d", s)
	}
	late := 0
	for i := range b.Rows {
		if b.Rows[i].Behind != nil && b.Rows[i].Behind.Age() >= lateAgeMs {
			late++
		}
	}
	if late == 0 || l.Counts.Late != late {
		t.Errorf("counts.late %d, late rows of the board %d", l.Counts.Late, late)
	}
}
