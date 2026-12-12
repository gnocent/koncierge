package clusters

import (
	"strings"
	"testing"
	"time"
)

// The preset kafka4 gives the groups of Kafka 4.x: through the API, as the interface reads them.
const kafka4Cluster = "clusters:\n  - id: demo\n    name: Demo\n    sim: kafka4\n    actions: {enabled: true}\n"

type kafka4Row struct {
	Name          string `json:"name"`
	Type          string `json:"type"`
	ProtocolType  string `json:"protocol_type"`
	Protocol      string `json:"protocol"`
	State         string `json:"state"`
	Members       int    `json:"members"`
	Lag           *int64 `json:"lag"`
	LagUnreadable string `json:"lag_unreadable"`
	Verdict       *struct {
		Name string `json:"name"`
	} `json:"verdict"`
}

func (r *rig) kafka4Groups(query string) (rows map[string]kafka4Row, total int, counts map[string]int) {
	r.t.Helper()
	var list struct {
		Items  []kafka4Row `json:"items"`
		Total  int         `json:"total"`
		Counts struct {
			Type map[string]int `json:"type"`
		} `json:"counts"`
	}
	if status := r.get("/api/v1/clusters/demo/groups?limit=10000&"+query, &list); status != 200 {
		r.t.Fatalf("groups?%s: %d", query, status)
	}
	rows = map[string]kafka4Row{}
	for _, g := range list.Items {
		rows[g.Name] = g
	}
	return rows, list.Total, list.Counts.Type
}

func verdictOf(g kafka4Row) string {
	if g.Verdict == nil {
		return ""
	}
	return g.Verdict.Name
}

// The groups are counted by type, the filter keeps the three share groups, and each type carries its
// protocol: an assignor for the classic and the consumer groups, none for a streams group.
func TestTheGroupsOfKafka4AreCountedAndFilteredByType(t *testing.T) {
	r := rigWith(t, kafka4Cluster)
	r.run(6)
	rows, total, counts := r.kafka4Groups("")
	want := map[string]int{"classic": 9, "consumer": 2, "share": 3, "streams": 1}
	if total != 15 || len(counts) != 4 {
		t.Errorf("%d groups, counts %v", total, counts)
	}
	for typ, n := range want {
		if counts[typ] != n {
			t.Errorf("type %s: %d groups, want %d (%v)", typ, counts[typ], n, counts)
		}
	}
	shares, n, _ := r.kafka4Groups("type=share")
	if n != 3 || shares["notifications-mail-dispatch"].Type != "share" || shares["paiements-relances-batch"].Type != "share" || shares["securite-alertes-triage"].Type != "share" {
		t.Errorf("type=share: %d %v", n, shares)
	}
	if _, n, _ := r.kafka4Groups("type=streams"); n != 1 {
		t.Errorf("type=streams: %d", n)
	}
	for name, w := range map[string]struct{ typ, protocolType, protocol string }{
		"fraud-scorer":                         {"classic", "consumer", "cooperative-sticky"},
		"commandes-facturation":                {"classic", "consumer", "range"},
		"legacy-kstreams-reporting-app":        {"classic", "consumer", "stream"},
		"flink-commandes-agregation":           {"classic", "", ""},
		"inventory-sync":                       {"consumer", "consumer", "uniform"},
		"prod-paiements-ordres-enrichment-app": {"streams", "streams", ""},
		"notifications-mail-dispatch":          {"share", "share", "simple"},
		"paiements-relances-batch":             {"share", "share", "simple"},
	} {
		if g := rows[name]; g.Type != w.typ || g.ProtocolType != w.protocolType || g.Protocol != w.protocol {
			t.Errorf("%s: %+v, want %+v", name, g, w)
		}
	}
	long := false
	for name := range rows {
		long = long || len(name) > 60
	}
	if !long {
		t.Error("no group name longer than 60 characters")
	}
	if g := rows["prod-paiements-ordres-enrichment-app"]; g.Members != 3 {
		t.Errorf("the streams group has %d members, want 3", g.Members)
	}
}

// The three share groups have the three verdicts that a share group has, and their lag is the one the
// broker counts: varying but bounded with members, fixed without, unknown when it cannot be read.
func TestTheShareGroupsOfKafka4AreJudgedOnTheirLag(t *testing.T) {
	r := rigWith(t, kafka4Cluster)
	r.run(6)
	rows, _, _ := r.kafka4Groups("type=share")

	active := rows["notifications-mail-dispatch"]
	if verdictOf(active) != "healthy" || active.State != "Stable" || active.Members != 4 || active.Lag == nil {
		t.Errorf("notifications-mail-dispatch: %+v", active)
	}
	stopped := rows["paiements-relances-batch"]
	if verdictOf(stopped) != "stopped" || stopped.State != "Empty" || stopped.Members != 0 || stopped.Lag == nil || *stopped.Lag != 2310 {
		t.Errorf("paiements-relances-batch: %+v", stopped)
	}
	unknown := rows["securite-alertes-triage"]
	if verdictOf(unknown) != "unknown" || unknown.Lag != nil || !strings.Contains(unknown.LagUnreadable, "GROUP_AUTHORIZATION_FAILED") {
		t.Errorf("securite-alertes-triage: %+v", unknown)
	}

	// The lag of the active group moves, within bounds, and the fixed one does not.
	lo, hi := *active.Lag, *active.Lag
	for i := 0; i < 20; i++ {
		r.clk.Advance(30 * time.Second)
		r.run(2)
		rows, _, _ = r.kafka4Groups("type=share")
		if l := rows["notifications-mail-dispatch"].Lag; l == nil {
			t.Fatal("no lag")
		} else {
			lo, hi = min(lo, *l), max(hi, *l)
		}
		if l := rows["paiements-relances-batch"].Lag; l == nil || *l != 2310 {
			t.Fatalf("the lag of the group with no member moved: %v", l)
		}
	}
	if hi-lo < 1000 || hi > 11_500*135/100+6 || lo < 11_500*65/100-6 {
		t.Errorf("lag of notifications-mail-dispatch between %d and %d", lo, hi)
	}
}

// The page of the active share group has its partitions: the start of the share is behind and is not the
// end minus the lag, several members read a partition, and the partitions give the lag of the group.
func TestThePageOfAShareGroupOfKafka4HasItsPartitions(t *testing.T) {
	r := rigWith(t, kafka4Cluster)
	r.run(6)
	var page sharePage
	if status := r.get("/api/v1/clusters/demo/groups/notifications-mail-dispatch", &page); status != 200 {
		t.Fatalf("page: %d", status)
	}
	if len(page.Positions) != 6 || page.Summary.Lag == nil {
		t.Fatalf("positions %d, lag %v", len(page.Positions), page.Summary.Lag)
	}
	var sum int64
	several := false
	for _, p := range page.Positions {
		if p.Lag == nil || p.End == nil || p.StartOffset == nil || p.Members == nil || p.Commit != nil {
			t.Fatalf("partition %d: %+v", p.Partition, p)
		}
		sum += *p.Lag
		several = several || *p.Members > 1
		if *p.Lag > 0 && *p.End-*p.StartOffset <= *p.Lag {
			t.Errorf("partition %d: end %d - start %d = lag %d: the start is not behind", p.Partition, *p.End, *p.StartOffset, *p.Lag)
		}
		if *p.Members == 0 {
			t.Errorf("partition %d: no member", p.Partition)
		}
	}
	if sum != *page.Summary.Lag {
		t.Errorf("the partitions add up to %d, the group says %d", sum, *page.Summary.Lag)
	}
	if !several {
		t.Error("no partition is held by several members")
	}

	// A share group with no member still has its partitions, held by nobody; and one whose lag cannot be
	// read has none that it could say.
	var empty sharePage
	if status := r.get("/api/v1/clusters/demo/groups/paiements-relances-batch", &empty); status != 200 || len(empty.Positions) != 3 || *empty.Positions[0].Members != 0 {
		t.Errorf("group with no member: %d %+v", status, empty.Positions)
	}
	var unreadable sharePage
	if status := r.get("/api/v1/clusters/demo/groups/securite-alertes-triage", &unreadable); status != 200 || unreadable.Summary.Lag != nil || unreadable.Summary.LagUnreadable == "" {
		t.Errorf("unreadable group: %d %+v", status, unreadable.Summary)
	}
}

// The guard on the type refuses the reset of a share group of the preset, from its preview.
func TestAShareGroupOfKafka4RefusesAReset(t *testing.T) {
	r := rigWith(t, kafka4Cluster)
	r.run(6)
	r.refused("reset", actionBody{Kind: actOffsetsReset, Group: "paiements-relances-batch", To: "earliest", Topics: []string{"prod.paiements.relances"}})
	// A group of another type is not refused for its type: its plan is made.
	if status, out := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actOffsetsReset, Group: "prod-paiements-ordres-enrichment-app", To: "earliest", Topics: []string{"prod.paiements.ordres"}}); status == 409 && strings.Contains(string(out), "share_group") {
		t.Errorf("a streams group is refused as a share group: %s", out)
	}
}
