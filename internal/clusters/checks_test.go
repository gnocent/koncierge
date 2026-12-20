package clusters

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/checks"
	"koncierge/internal/diag"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The route judges the configuration the collection holds, with no call to the cluster: a key set on one broker is a
// finding of broker_config_differs, and the throttle keys and process.roles are not.
func TestChecksRouteFromTheViewWithoutACall(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	r.run(2)
	if err := r.sim.SetBrokerConfig(2, "num.partitions", "17"); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.SetBrokerConfig(2, "process.roles", "broker"); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	orig := r.c.src
	t.Cleanup(func() { r.c.src = orig })
	r.c.src = untouched{}

	var got struct {
		Live     bool
		Findings []checks.Finding
		Skipped  []checks.Skipped
	}
	if status := r.get("/api/v1/clusters/demo/checks", &got); status != 200 {
		t.Fatalf("status %d", status)
	}
	if !got.Live || got.Findings == nil || got.Skipped == nil {
		t.Fatalf("answer %+v", got)
	}
	var keys []string
	for _, f := range got.Findings {
		if f.Check == checks.CheckBrokerConfigDiffers {
			keys = append(keys, f.Expected+" | "+f.Found)
			if f.Severity != "warn" || f.Scope != checks.ScopeBroker || !slices.Equal(f.Objects, []string{"2"}) || f.Total != 1 {
				t.Errorf("finding %+v", f)
			}
		}
	}
	if len(keys) != 1 || !strings.HasSuffix(keys[0], "| num.partitions=17") {
		t.Fatalf("broker_config_differs: %v", keys)
	}
	if status := r.get("/api/v1/clusters/nope/checks", nil); status != 404 {
		t.Errorf("unknown cluster: %d", status)
	}
}

// A cluster that the caller has no role on is told as one that does not exist.
func TestChecksRouteNotVisible(t *testing.T) {
	rr := serveRoles(t, "auth:\n  mode: local\nclusters:\n  - {id: a, sim: small}\n  - {id: b, sim: small}\n")
	rr.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleReader})
	alice := rr.must("alice", localPassword)
	if status, _ := alice.do("GET", "/api/v1/clusters/a/checks", nil); status != 200 {
		t.Errorf("visible: %d", status)
	}
	sb, bodyB := alice.do("GET", "/api/v1/clusters/b/checks", nil)
	sn, bodyN := alice.do("GET", "/api/v1/clusters/nope/checks", nil)
	if sb != 404 || sn != 404 || bodyB != bodyN {
		t.Errorf("not visible: %d %s, unknown: %d %s", sb, bodyB, sn, bodyN)
	}
}

type morningOut struct {
	At       int64
	Clusters []struct {
		ID, Name, State string
		Counts          FleetCounts
		Issues          []FleetIssue
		Alerts          []morningAlert
		Config          *morningConfig
	}
}

func (rr *rolesRig) morning(who, query string) (int, string, morningOut) {
	rr.t.Helper()
	status, body := rr.must(who, localPassword).do("GET", "/api/v1/checks/morning"+query, nil)
	var out morningOut
	if status == 200 {
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			rr.t.Fatalf("%v: %s", err, body)
		}
	}
	return status, body, out
}

// The morning check serves the memo of the fleet, the alerts going on and the counts of the findings, for the clusters
// the caller sees; a cluster named that is not visible is refused as an unknown one.
func TestMorningCheck(t *testing.T) {
	rr := serveRoles(t, "auth:\n  mode: local\nclusters:\n  - {id: a, name: Alpha, sim: small}\n  - {id: b, name: Bravo, sim: small}\n")
	ctx := context.Background()
	for _, id := range []string{"a", "b"} {
		c, _ := rr.reg.Get(id)
		if _, _, err := c.liveIssues(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := rr.st.EnsureEpisode(ctx, store.Alert{Cluster: "b", ID: "x", Kind: "k", Severity: "warn", Total: 2, Since: rr.clk.Now().UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	rr.addLocal("root", auth.RoleOperator, nil)
	rr.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleReader})

	status, _, all := rr.morning("root", "")
	if status != 200 || len(all.Clusters) != 2 || all.Clusters[0].ID != "a" || all.Clusters[1].ID != "b" {
		t.Fatalf("root: %d %+v", status, all)
	}
	a, b := all.Clusters[0], all.Clusters[1]
	ca, _ := rr.reg.Get("a")
	if a.State != StateOK || a.Counts != ca.fleetNow().Counts || len(a.Issues) != len(ca.fleetNow().Issues) || a.Config == nil || len(a.Alerts) != 0 {
		t.Errorf("a: %+v, memo %+v", a, ca.fleetNow().Counts)
	}
	if len(b.Alerts) != 1 || b.Alerts[0].Alert != "x" || b.Alerts[0].Severity != "warn" || b.Alerts[0].Total != 2 {
		t.Errorf("b alerts: %+v", b.Alerts)
	}
	if rr.clk.Now().UnixMilli() != all.At {
		t.Errorf("at %d, clock %d", all.At, rr.clk.Now().UnixMilli())
	}

	status, _, mine := rr.morning("alice", "")
	if status != 200 || len(mine.Clusters) != 1 || mine.Clusters[0].ID != "a" {
		t.Fatalf("alice: %d %+v", status, mine)
	}
	if status, _, one := rr.morning("alice", "?cluster=a"); status != 200 || len(one.Clusters) != 1 {
		t.Errorf("alice on a: %d", status)
	}
	sb, bodyB, _ := rr.morning("alice", "?cluster=b")
	sn, bodyN, _ := rr.morning("alice", "?cluster=nope")
	if sb != 404 || sn != 404 || bodyB != bodyN {
		t.Errorf("not visible: %d %s, unknown: %d %s", sb, bodyB, sn, bodyN)
	}
}

// The preset checks carries one of each finding the simulator is meant to show, with values that read.
func TestChecksRouteOnPresetChecks(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    sim: checks\n")
	r.run(2)
	var got struct{ Findings []checks.Finding }
	if status := r.get("/api/v1/clusters/demo/checks", &got); status != 200 {
		t.Fatalf("status %d", status)
	}
	var family, broker *checks.Finding
	for i, f := range got.Findings {
		switch f.Check {
		case checks.CheckFamilyOutlier:
			family = &got.Findings[i]
		case checks.CheckBrokerConfigDiffers:
			broker = &got.Findings[i]
		}
	}
	if family == nil || !slices.Equal(family.Objects, []string{"metrics.eu.f"}) || !strings.Contains(family.Expected, "7 days") || !strings.Contains(family.Found, "1 day") {
		t.Errorf("family_outlier: %+v", family)
	}
	if broker == nil || !slices.Equal(broker.Objects, []string{"7"}) || !strings.Contains(broker.Found, "log.retention.hours=72") {
		t.Errorf("broker_config_differs: %+v", broker)
	}
}

// On the preset drift the brokers differ: a retention on broker 7 and a listener more on broker 11, found from the configuration the
// collection holds.
func TestChecksRouteOnPresetDrift(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    sim: drift\n")
	r.run(2)
	var got struct{ Findings []checks.Finding }
	if status := r.get("/api/v1/clusters/demo/checks", &got); status != 200 {
		t.Fatalf("status %d", status)
	}
	var retention, listeners *checks.Finding
	for i, f := range got.Findings {
		t.Logf("%s %s %v", f.Check, f.Key, f.Objects)
		switch {
		case f.Check == checks.CheckBrokerConfigDiffers && f.Key == "log.retention.hours":
			retention = &got.Findings[i]
		case f.Check == checks.CheckListenersDiffer:
			listeners = &got.Findings[i]
		}
	}
	if retention == nil || !slices.Equal(retention.Objects, []string{"7"}) || !strings.Contains(retention.Found, "log.retention.hours=72") {
		t.Errorf("broker_config_differs on log.retention.hours: %+v", retention)
	}
	if listeners == nil || !slices.Equal(listeners.Objects, []string{"11"}) || !strings.Contains(listeners.Found, "EXTERNAL") {
		t.Errorf("listeners_differ: %+v", listeners)
	}
}

// What the checks take of a topology: a topic not described is unread, the replicas being added are not the factor, and
// the factor is unknown while the moves were not read.
func TestChecksInputOfATopology(t *testing.T) {
	c := &Cluster{}
	parts := func(replicas, adding []int32) []source.Partition {
		return []source.Partition{{Replicas: replicas, Adding: adding}}
	}
	topo := &source.Topology{Topics: []source.Topic{
		{Name: "bad", Err: "not checked", Partitions: parts([]int32{1, 2, 3}, nil)},
		{Name: "moving", Partitions: parts([]int32{1, 2, 3, 4}, []int32{4})},
		{Name: "plain", Partitions: parts([]int32{1, 2, 3}, nil)},
	}}
	by := func(in checks.Input, name string) checks.Topic {
		for _, tp := range in.Topics {
			if tp.Name == name {
				return tp
			}
		}
		t.Fatalf("no topic %s", name)
		return checks.Topic{}
	}
	in := c.checksInput(topo)
	if bad := by(in, "bad"); !bad.ConfigUnread || bad.Settings != nil {
		t.Errorf("bad: %+v", bad)
	}
	if mv := by(in, "moving"); mv.Replication != 3 || !mv.Reassigning {
		t.Errorf("moving: %+v", mv)
	}
	topo.MovesUnread = true
	if !c.checksInput(topo).ReplicationUnread {
		t.Error("the unread moves are not carried to the checks")
	}
	if pl := by(c.checksInput(topo), "plain"); pl.Replication != 0 {
		t.Errorf("plain with the moves unread: %+v", pl)
	}
}

// The checks judge the latest reading only: a past state is refused.
func TestChecksRouteRefusesAt(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    sim: small\n")
	r.run(2)
	if status := r.get("/api/v1/clusters/demo/checks?at=-1h", nil); status != 400 {
		t.Errorf("at: %d", status)
	}
	if status := r.get("/api/v1/clusters/demo/checks", nil); status != 200 {
		t.Errorf("latest: %d", status)
	}
}

// The counts of the morning check are made again only when the time of the reading changes, and say which reading.
func TestMorningCountsMemo(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    sim: small\n")
	r.run(2)
	top := r.c.coll.Latest().Topology
	first := r.c.configCounts(top)
	if first.At != top.At {
		t.Fatalf("at %d, reading %d", first.At, top.At)
	}
	r.c.counts.Severe = 99 // a mark: a recount would erase it
	if got := r.c.configCounts(top); got.Severe != 99 {
		t.Error("counted again on the same reading")
	}
	other := *top
	other.At++
	if got := r.c.configCounts(&other); got.Severe == 99 || got.At != other.At {
		t.Errorf("not counted again on a new reading: %+v", got)
	}
}

// The brokers' gaps carry the structured fields: the key, each value found with its brokers, the majority and the
// number of brokers compared.
func TestBrokerGapFindingsStructured(t *testing.T) {
	p := diag.ConfigPeers{Brokers: 5, Gaps: []diag.ConfigGap{
		{Key: "num.partitions", Majority: "6", Differ: []diag.PeerValue{{Broker: 2, Value: "17"}, {Broker: 4, Value: "9"}, {Broker: 5, Absent: true}}},
		{Key: "x", Tie: true, Differ: []diag.PeerValue{{Broker: 1, Value: "a"}, {Broker: 2, Value: "b"}}},
	}}
	fs := brokerGapFindings(p)
	if len(fs) != 2 {
		t.Fatalf("findings %+v", fs)
	}
	f := fs[0]
	if f.Key != "num.partitions" || f.MajorityValue != "6" || f.MajorityCount != 2 || f.Of != 5 || len(f.Values) != 3 {
		t.Fatalf("finding %+v", f)
	}
	if v := f.Values[0]; !v.Absent || !slices.Equal(v.Objects, []string{"5"}) {
		t.Errorf("absent value: %+v", v)
	}
	if v := f.Values[1]; v.Value != "17" || v.Total != 1 {
		t.Errorf("value: %+v", v)
	}
	if fs[0].Tie {
		t.Error("majority finding marked as a tie")
	}
	if tie := fs[1]; !tie.Tie || tie.MajorityCount != 0 || tie.MajorityValue != "" || tie.Of != 5 {
		t.Errorf("tie: %+v", tie)
	}
}

// The checks of a topology carry the number of partitions of each topic.
func TestChecksInputPartitions(t *testing.T) {
	c := &Cluster{}
	topo := &source.Topology{Topics: []source.Topic{{Name: "t", Partitions: make([]source.Partition, 4)}}}
	if got := c.checksInput(topo).Topics[0].Partitions; got != 4 {
		t.Errorf("partitions = %d", got)
	}
}

// A reading without any broker configuration leaves the two broker checks unjudged, on top of what the report skips.
func TestUnjudged(t *testing.T) {
	rep := checks.Report{Skipped: []checks.Skipped{
		{Check: checks.CheckAutoCreate, Reason: checks.ReasonNoBrokerRead},
		{Check: checks.CheckAutoCreate, Reason: checks.ReasonNoMajority, Detail: "x"},
		{Check: checks.CheckUncleanElection, Reason: checks.ReasonNoBrokerRead}}}
	unread := &source.Topology{Brokers: []source.Broker{{ID: 1}}}
	if got := unjudged(rep, unread); got != 4 {
		t.Errorf("unread: %d", got)
	}
	read := &source.Topology{Brokers: []source.Broker{{ID: 1, Config: map[string]string{"a": "b"}}}}
	if got := unjudged(rep, read); got != 2 {
		t.Errorf("read: %d", got)
	}
	if got := unjudged(checks.Report{}, read); got != 0 {
		t.Errorf("all judged: %d", got)
	}
}

// Without any broker configuration the two checks of the brokers are skipped in the report (route and assistant say so);
// the count of the unjudged does not count them twice.
func TestChecksReportSkipsBrokerChecksWhenUnread(t *testing.T) {
	c := &Cluster{}
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1}, {ID: 2}}}
	rep := c.checksReport(topo)
	var got []string
	for _, s := range rep.Skipped {
		if s.Reason == checks.ReasonNoBrokerRead && (s.Check == checks.CheckBrokerConfigDiffers || s.Check == checks.CheckListenersDiffer) {
			got = append(got, s.Check)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{checks.CheckBrokerConfigDiffers, checks.CheckListenersDiffer}) {
		t.Fatalf("skipped = %+v", rep.Skipped)
	}
	if n := unjudged(rep, topo); n != 4 {
		t.Errorf("unjudged = %d, want 4", n)
	}
	read := &source.Topology{Brokers: []source.Broker{{ID: 1, Config: map[string]string{"a": "b"}}}}
	for _, s := range c.checksReport(read).Skipped {
		if s.Check == checks.CheckBrokerConfigDiffers || s.Check == checks.CheckListenersDiffer {
			t.Errorf("skipped with a broker read: %+v", s)
		}
	}
}

// A family without a norm is not a missing reading: it does not make a check unjudged for the cluster.
func TestUnjudgedIgnoresNoMajority(t *testing.T) {
	rep := checks.Report{Skipped: []checks.Skipped{
		{Check: checks.CheckFamilyOutlier, Reason: checks.ReasonNoMajority, Detail: "a retention.ms"},
		{Check: checks.CheckAutoCreate, Reason: checks.ReasonNoMajority}}}
	read := &source.Topology{Brokers: []source.Broker{{ID: 1, Config: map[string]string{"a": "b"}}}}
	if got := unjudged(rep, read); got != 0 {
		t.Errorf("unjudged = %d", got)
	}
}

// listeners_differ says how many brokers hold the expected set and how many were compared.
func TestListenerFindingsCounts(t *testing.T) {
	l := func(names ...string) []diag.Listener {
		var out []diag.Listener
		for _, n := range names {
			out = append(out, diag.Listener{Name: n})
		}
		return out
	}
	ids := map[int32]diag.Identity{
		1: {Source: diag.IdentityAdvertised, Listeners: l("PLAIN")},
		2: {Source: diag.IdentityAdvertised, Listeners: l("PLAIN")},
		3: {Source: diag.IdentityAdvertised, Listeners: l("PLAIN")},
		4: {Source: diag.IdentityAdvertised, Listeners: l("PLAIN", "SSL"), Odd: []string{diag.OddListeners}},
		5: {Source: diag.IdentityCollected, Listeners: l("")},
	}
	fs := listenerFindings(ids)
	if len(fs) != 1 || fs[0].MajorityCount != 3 || fs[0].Of != 4 {
		t.Fatalf("findings %+v", fs)
	}
}
