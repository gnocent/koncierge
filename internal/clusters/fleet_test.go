package clusters

import (
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// Only a deadline to come takes a problem out of the counts: the certificate that has ended, the group that the
// retention has caught already and the disk that is full now stay problems, counted at their level (arbitrage 1).
func TestClassOnlyAFutureDeadlineIsARisk(t *testing.T) {
	const now = int64(1_000_000)
	later := &diag.Deadline{Topic: "t", At: now + 60_000}
	past := &diag.Deadline{Topic: "t", At: now - 60_000}
	for _, tc := range []struct {
		name string
		is   diag.Issue
		want string
	}{
		{"cert to come", diag.Issue{Kind: diag.KindCertExpiring, Items: []diag.Item{{NotAfter: now + 1}}}, ClassRisk},
		{"cert ended", diag.Issue{Kind: diag.KindCertExpiring, Items: []diag.Item{{NotAfter: now - 1, Expired: true}}}, ClassProblem},
		{"one cert ended, others to come", diag.Issue{Kind: diag.KindCertExpiring, Items: []diag.Item{{NotAfter: now + 5}, {NotAfter: now - 1, Expired: true}}}, ClassProblem},
		{"group about to be caught", diag.Issue{Kind: diag.KindRetentionRisk, Items: []diag.Item{{Next: later}}}, ClassRisk},
		{"group already caught", diag.Issue{Kind: diag.KindRetentionRisk, Items: []diag.Item{{Overrun: 1, Next: later}}}, ClassProblem},
		{"deadline past or unknown", diag.Issue{Kind: diag.KindRetentionRisk, Items: []diag.Item{{Next: past}}}, ClassProblem},
		{"no deadline said", diag.Issue{Kind: diag.KindRetentionRisk, Items: []diag.Item{{}}}, ClassProblem},
		{"disk fills later", diag.Issue{Kind: diag.KindDiskSaturation, Items: []diag.Item{{Value: 30, Timed: true}}}, ClassRisk},
		{"disk full now", diag.Issue{Kind: diag.KindDiskSaturation, Items: []diag.Item{{Value: 0, Timed: true}}}, ClassProblem},
		{"no item, no deadline", diag.Issue{Kind: diag.KindCertExpiring}, ClassProblem},
		{"reassignment", diag.Issue{Kind: diag.KindReassignment, Severity: diag.Info}, ClassOperation},
		{"any other", diag.Issue{Kind: diag.KindOffline, Severity: diag.Severe}, ClassProblem},
	} {
		if got := classOf(tc.is, now); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
}

// The counts leave out the risks and the operations; a problem counts once, at its level.
func TestClassifyCounts(t *testing.T) {
	items := []diag.Issue{
		{Kind: diag.KindOffline, Severity: diag.Severe},
		{Kind: diag.KindCertExpiring, Severity: diag.Severe, Items: []diag.Item{{Expired: true}}},
		{Kind: diag.KindCertExpiring, Severity: diag.Warn, Items: []diag.Item{{NotAfter: 10}}},
		{Kind: diag.KindReassignment, Severity: diag.Warn},
		{Kind: diag.KindGrowingLag, Severity: diag.Warn},
		{Kind: diag.KindCollectionPartial, Severity: diag.Info},
	}
	out, n := classify(items, 1)
	if len(out) != 6 || n != (FleetCounts{Severe: 2, Warn: 1, Info: 1, Upcoming: 1}) {
		t.Errorf("%+v %+v", n, out)
	}
}

// The state follows the last readings: unreachable with data, never joined without, being read before any attempt;
// a reading that misses a part of the cluster is ok and partial.
func TestFleetStateOf(t *testing.T) {
	topo := &source.Topology{}
	ok := collector.Health{LastTopologyAt: 5, LastTopologyOK: true, LastOffsetsAt: 5, LastOffsetsOK: true}
	failed := collector.Health{LastTopologyAt: 5, TopologyError: "dial"}
	changed := ok
	changed.ClusterChanged = &collector.ClusterChange{}
	partialOffsets := ok
	partialOffsets.LastOffsetsOK = false
	partialErrors := ok
	partialErrors.OffsetsErrors = []string{"x"}
	for _, tc := range []struct {
		name    string
		hl      collector.Health
		topo    *source.Topology
		data    bool
		state   string
		partial bool
	}{
		{"read", ok, topo, true, StateOK, false},
		{"no attempt", collector.Health{}, nil, false, StateReading, false},
		{"failed with data", failed, nil, true, StateUnreachable, false},
		{"failed in the process", failed, topo, true, StateUnreachable, false},
		{"failed without data", failed, nil, false, StateNever, false},
		{"another cluster answers", changed, topo, true, StateUnreachable, false},
		{"offsets lacking", partialOffsets, topo, true, StateOK, true},
		{"errors of the offsets", partialErrors, topo, true, StateOK, true},
		{"topology errors", ok, &source.Topology{Errors: []string{"e"}}, true, StateOK, true},
	} {
		if st, p := fleetStateOf(tc.hl, tc.topo, tc.data); st != tc.state || p != tc.partial {
			t.Errorf("%s: %s %v, want %s %v", tc.name, st, p, tc.state, tc.partial)
		}
	}
}

// A cluster has no memo before the first pass of the alerts and is being read; the pass fills it without any other
// reading, and the memo says the counts of the problems.
func TestFleetMemoFilledByTheLiveIssues(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: kafka4\n")
	if r.c.fleetNow() != nil || r.c.FleetState() != StateReading {
		t.Fatalf("before the pass: %v %s", r.c.fleetNow(), r.c.FleetState())
	}
	r.run(2)
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	m := r.c.fleetNow()
	if m == nil || m.State != StateOK || r.c.FleetState() != StateOK || m.LastContact == 0 {
		t.Fatalf("%+v", m)
	}
	// the certificate of the registry has ended: a problem, counted, with the others of its line
	var cert *FleetIssue
	for i := range m.Issues {
		if m.Issues[i].Kind == diag.KindCertExpiring {
			cert = &m.Issues[i]
		}
	}
	if cert == nil || cert.Class != ClassProblem || cert.Severity != diag.Severe {
		t.Fatalf("cert: %+v", cert)
	}
	if m.Counts.Severe < 1 || m.Totals.Brokers == 0 {
		t.Errorf("counts: %+v %+v", m.Counts, m.Totals)
	}
	if m.At != r.clk.Now().UnixMilli() {
		t.Errorf("at: %d", m.At)
	}
}

// A collection that fails after a reading makes the cluster unreachable; its memo keeps no problem of risk.
func TestFleetMemoOfAnUnreachableCluster(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.c.health = func() collector.Health {
		return collector.Health{LastTopologyAt: r.clk.Now().UnixMilli(), TopologyError: "dial tcp: refused", LastOffsetsAt: 1}
	}
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	m := r.c.fleetNow()
	if m == nil || m.State != StateUnreachable || m.Error != "dial tcp: refused" || len(m.Issues) != 0 || m.Counts != (FleetCounts{}) {
		t.Fatalf("%+v", m)
	}
	r.clk.Advance(time.Minute)
}

// A cluster that is lost keeps the figures of its last reading, dated; what moves (the lags in resorption, the leaders
// away) is not kept.
func TestAnUnreachableClusterKeepsItsLastFigures(t *testing.T) {
	r := newRig(t)
	r.run(2)
	pass := func() *fleetMemo {
		if _, _, err := r.c.liveIssues(r.ctx); err != nil {
			t.Fatal(err)
		}
		return r.c.fleetNow()
	}
	read := pass()
	topics := 0
	for _, tp := range r.c.coll.Latest().Topology.Topics {
		if !tp.Internal {
			topics++
		}
	}
	if read.Logical == nil || read.Logical.Topics != topics || read.Logical.Partitions == 0 || read.Summary.Produce == nil || read.Summary.Storage == nil {
		t.Fatalf("read: %+v %+v", read.Logical, read.Summary)
	}
	if it := entryOf(r.c, auth.RoleOperator).item; it.SummaryAt != 0 || it.Logical == nil {
		t.Errorf("ok line: %+v", it)
	}
	read.Summary.LeadersOff, read.Summary.Resorbing = 3, []FleetResorption{{Group: "g"}}
	r.c.health = func() collector.Health {
		return collector.Health{LastTopologyAt: r.clk.Now().UnixMilli(), TopologyError: "dial tcp: refused", LastOffsetsAt: 1}
	}
	for range 2 {
		r.clk.Advance(time.Minute)
		m := pass()
		if m.State != StateUnreachable || m.SummaryAt != read.At || m.Logical == nil || m.Summary.Produce == nil || m.Summary.Storage == nil ||
			m.Summary.Resorbing != nil || m.Summary.LeadersOff != 0 {
			t.Fatalf("lost: %d %+v %+v", m.SummaryAt, m.Logical, m.Summary)
		}
	}
	if it := entryOf(r.c, auth.RoleOperator).item; it.SummaryAt != read.At || it.Logical == nil || it.Summary.Produce == nil {
		t.Errorf("lost line: %+v", it)
	}
}
