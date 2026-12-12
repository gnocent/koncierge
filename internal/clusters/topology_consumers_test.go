package clusters

import (
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/sim"
)

type topoAnswer struct {
	At     int64  `json:"at"`
	Live   bool   `json:"live"`
	Side   string `json:"side"`
	Groups int    `json:"groups"`
	diag.MachineTopology
	Brokers                []topoBroker `json:"brokers"`
	OffsetsPartitionsTotal int          `json:"offsets_partitions_total"`
	NoCoordinator          int          `json:"no_coordinator"`
	CommitsRateTotal       *float64     `json:"commits_rate_total"`
	Stream                 string       `json:"stream"`
}

func (r *rig) consumerTopology(t *testing.T, query string) (topoAnswer, int) {
	t.Helper()
	var a topoAnswer
	s := r.get("/api/v1/clusters/demo/consumers/topology?"+query, &a)
	return a, s
}

func TestTheTopologyOfTheMachinesGroupsTheMembersByAddress(t *testing.T) {
	r := topologieRig(t)
	a, s := r.consumerTopology(t, "side=machines")
	if s != 200 || a.Side != "machines" || !a.Live || a.Groups == 0 {
		t.Fatalf("%d %+v", s, a)
	}
	by := map[string]diag.HostRow{}
	for _, h := range a.Hosts {
		by[h.Host] = h
	}
	shared := by[sim.TopologieSharedHost]
	if shared.Members != 37 || a.SharedHosts != 1 || shared.Net != "10.20.2.0/24" {
		t.Errorf("shared host: %+v (shared hosts %d)", shared, a.SharedHosts)
	}
	if h := by["fd00:10:5::17"]; h.Net != "fd00:10:5::/64" || h.Members != 2 {
		t.Errorf("ipv6: %+v", h)
	}
	if a.HostsTotal != len(a.Hosts) || a.NoMemberGroups < 1 {
		t.Errorf("hosts %d of %d, groups with no member %d", len(a.Hosts), a.HostsTotal, a.NoMemberGroups)
	}
	if len(a.Nets) < 5 {
		t.Errorf("nets: %+v", a.Nets)
	}
	// the leader of orders-enricher is its second member, who runs on the second machine of its group
	if h := by["10.10.1.22"]; h.Leaders != 1 {
		t.Errorf("leaders on 10.10.1.22: %+v", h)
	}
	// a coarser grouping and none
	b, _ := r.consumerTopology(t, "group_by=16")
	if len(b.Nets) >= len(a.Nets) && len(b.Nets) > 4 {
		t.Errorf("/16: %d nets against %d", len(b.Nets), len(a.Nets))
	}
	n, _ := r.consumerTopology(t, "group_by=0")
	if len(n.Nets) != 2 { // the addresses that are IP ones, and none that is not: IPv4 and IPv6 are both "" with no grouping
		if len(n.Nets) != 1 {
			t.Errorf("no grouping: %+v", n.Nets)
		}
	}
	// the order: by members, the shared address first
	m, _ := r.consumerTopology(t, "tsort=members&limit=3")
	if len(m.Hosts) != 3 || m.Hosts[0].Host != sim.TopologieSharedHost || m.HostsTotal != a.HostsTotal {
		t.Errorf("tsort=members: %+v", m.Hosts)
	}
}

func TestTheTopologyOfTheBrokersTellsWhoCoordinatesAndWhoValidates(t *testing.T) {
	r := topologieRig(t)
	a, s := r.consumerTopology(t, "side=brokers")
	if s != 200 || a.Side != "brokers" || len(a.Brokers) != 12 || a.OffsetsPartitionsTotal != 50 || a.Stream != "live" {
		t.Fatalf("%d %+v", s, a)
	}
	var b7 *topoBroker
	for i := range a.Brokers {
		if a.Brokers[i].ID == sim.TopologieBusyBroker {
			b7 = &a.Brokers[i]
		}
	}
	if b7 == nil || b7.OffsetsPartitions != sim.TopologieBusyLed || b7.Coordinated == 0 {
		t.Fatalf("broker 7: %+v", b7)
	}
	// the group that commits at every message is nearly all the validations of the cluster, through broker 7
	if b7.CommitsShare == nil || *b7.CommitsShare < 0.6 || len(b7.TopCommits) == 0 || b7.TopCommits[0].Group != sim.TopologieBusy || b7.TopCommits[0].ReadRate == nil {
		t.Errorf("broker 7 validations: share %v top %+v", b7.CommitsShare, b7.TopCommits)
	}
	// the groups that read the partitions it leads, with the lag on those partitions only and how many of their partitions they are
	if len(b7.ExposedTop) == 0 || len(b7.ExposedTop) > diag.ExposedTopMax || b7.ExposedTop[0].Partitions == 0 || b7.ExposedTop[0].Of < b7.ExposedTop[0].Partitions {
		t.Errorf("broker 7 exposed: %+v", b7.ExposedTop)
	}
	if a.CommitsRateTotal == nil || *a.CommitsRateTotal <= 0 {
		t.Errorf("total: %v", a.CommitsRateTotal)
	}
	led := 0
	for _, b := range a.Brokers {
		led += b.OffsetsPartitions
	}
	if led != 50 {
		t.Errorf("partitions of __consumer_offsets led: %d", led)
	}
}

func TestTheTopologyTakesTheFiltersOfTheList(t *testing.T) {
	r := topologieRig(t)
	all, _ := r.consumerTopology(t, "")
	st, s := r.consumerTopology(t, "state=Stable")
	if s != 200 || st.Groups == 0 || st.Groups >= all.Groups {
		t.Errorf("state=Stable keeps %d of %d groups", st.Groups, all.Groups)
	}
	one, _ := r.consumerTopology(t, "host="+sim.TopologieSharedHost)
	if one.Groups != 1 || len(one.Hosts) < 1 {
		t.Errorf("host: %+v", one.Groups)
	}
	if _, s := r.consumerTopology(t, "net=abc"); s != 400 {
		t.Errorf("net=abc: %d", s)
	}
	for _, q := range []string{"side=left", "group_by=8", "tsort=name", "limit=0"} {
		if _, s := r.consumerTopology(t, q); s != 400 {
			t.Errorf("%s: %d", q, s)
		}
	}
}

func TestTheTopologyAtAPastDateHasNoValidationAndTheLeaderOfTheEvents(t *testing.T) {
	r := topologieRig(t)
	at := r.clk.Now().Add(-time.Minute).UnixMilli()
	b, s := r.consumerTopology(t, "side=brokers&at="+itoa(at))
	if s != 200 {
		t.Fatalf("past brokers: %d", s)
	}
	if b.CommitsRateTotal != nil {
		t.Errorf("a past date has no validation: %v", *b.CommitsRateTotal)
	}
	exposed := 0
	for _, br := range b.Brokers {
		if br.CommitsRate != nil || len(br.TopCommits) > 0 {
			t.Errorf("broker %d: %+v", br.ID, br)
		}
		if br.Exposed.LagKnown {
			t.Errorf("broker %d: a lag at a past date: %+v", br.ID, br.Exposed)
		}
		exposed += br.Exposed.Groups
	}
	if exposed == 0 { // the groups read through the partitions assigned to their members, not through the positions
		t.Errorf("no group reads through any broker at a past date: %+v", b.Brokers)
	}
	m, s := r.consumerTopology(t, "at="+itoa(at))
	if s != 200 || len(m.Hosts) == 0 {
		t.Fatalf("past machines: %d %+v", s, m)
	}
}
