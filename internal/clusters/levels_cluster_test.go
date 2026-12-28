package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// The level of a cluster is the worst of its points of attention, a deadline to come included; a problem that only
// informs colors nothing; a cluster still being read is mute; one never joined is to watch.
func TestTheClusterLevelIsTheWorstOfItsPoints(t *testing.T) {
	point := func(kind, severity, class string) FleetIssue {
		return FleetIssue{Issue: diag.Issue{Kind: kind, Severity: severity}, Class: class}
	}
	lost := point("broker_lost", diag.Severe, ClassProblem)
	stopped := point("stopped_with_lag", diag.Warn, ClassProblem)
	deadline := point("cert_expiring", diag.Severe, ClassRisk)
	for name, tc := range map[string]struct {
		state  string
		points []FleetIssue
		want   diag.Level
	}{
		"healthy":                   {StateOK, nil, diag.Level{State: diag.LevelOK}},
		"a lost broker":             {StateOK, []FleetIssue{stopped, lost}, diag.Level{State: diag.LevelBad, Cause: "broker_lost"}},
		"a red group, a warn point": {StateOK, []FleetIssue{stopped}, diag.Level{State: diag.LevelWarn, Cause: "stopped_with_lag"}},
		"a severe deadline":         {StateOK, []FleetIssue{deadline}, diag.Level{State: diag.LevelBad, Cause: "cert_expiring"}},
		"a severe deadline, a warn": {StateOK, []FleetIssue{stopped, deadline}, diag.Level{State: diag.LevelBad, Cause: "cert_expiring"}},
		"only an info":              {StateOK, []FleetIssue{point("no_reader", diag.Info, ClassProblem)}, diag.Level{State: diag.LevelOK}},
		"only an operation":         {StateOK, []FleetIssue{point("reassignment", diag.Warn, ClassOperation)}, diag.Level{State: diag.LevelOK}},
		"an exposed machine":        {StateOK, []FleetIssue{point("exposed_machine", diag.Warn, ClassProblem)}, diag.Level{State: diag.LevelWarn, Cause: "exposed_machine"}},
		"a late group":              {StateOK, []FleetIssue{point("group_late", diag.Warn, ClassProblem)}, diag.Level{State: diag.LevelWarn, Cause: "group_late"}},
		"being read":                {StateReading, []FleetIssue{lost}, diag.Level{State: diag.LevelMute, Cause: StateReading}},
		"unreachable":               {StateUnreachable, nil, diag.Level{State: diag.LevelBad, Cause: StateUnreachable}},
		"never joined":              {StateNever, nil, diag.Level{State: diag.LevelWarn, Cause: StateNever}},
		"did not start":             {StateFailed, nil, diag.Level{State: diag.LevelBad, Cause: StateFailed}},
	} {
		if got := clusterLevel(tc.state, tc.points); got != tc.want {
			t.Errorf("%s: %+v, want %+v", name, got, tc.want)
		}
	}
}

// A stopped group that the retention has caught is red, its cluster only to watch: the point is a medium one.
func TestAStoppedGroupPastItsRetentionLeavesTheClusterToWatch(t *testing.T) {
	in := diag.Input{
		Topology: &source.Topology{
			Topics: []source.Topic{{Name: "orders"}},
			Groups: []source.Group{{Name: "app", Type: "classic", ProtocolType: "consumer", State: "Empty"}},
		},
		Lags: []diag.GroupLag{{Group: "app", Topic: "orders", Lag: 10, Lost: true}},
	}
	if st := diag.GroupStates(in)["app"]; st != diag.LevelBad {
		t.Fatalf("group: %s", st)
	}
	points, _ := classify(diag.Issues(in), 0)
	if got := clusterLevel(StateOK, points); got.State != diag.LevelWarn {
		t.Errorf("cluster: %+v %+v", got, points)
	}
}

// The fleet serves the level of the cluster, computed in the cycle of the alerts; the detail of a broker says the level of the map.
func TestTheFleetAndTheBrokerDetailCarryTheirLevel(t *testing.T) {
	r := newMuteRig(t)
	r.topology()
	r.offsets()
	var first mapLevelBody
	r.get("/api/v1/clusters/demo/map", &first)
	full := first.Racks[0].Machines[0].Brokers[0].ID
	r.c.coll.SetSource(&disk96{Source: r.q, id: full})
	r.topology()
	r.offsets()
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	var m mapLevelBody
	r.get("/api/v1/clusters/demo/map", &m)
	_, _, own := m.find(full)
	var d struct {
		Level *mapLevelOut `json:"level"`
	}
	if status := r.get("/api/v1/clusters/demo/brokers/"+itoa(int64(full)), &d); status != 200 || d.Level == nil || own == nil || *d.Level != *own {
		t.Errorf("detail %d %+v, map %+v", status, d.Level, own)
	}
	if d.Level != nil && d.Level.State != "bad" {
		t.Errorf("disk at 96 %%: %+v", d.Level)
	}
	var fl struct {
		Items []struct {
			ID    string       `json:"id"`
			Level *mapLevelOut `json:"level"`
		} `json:"items"`
	}
	if status := r.get("/api/v1/fleet", &fl); status != 200 || len(fl.Items) == 0 || fl.Items[0].Level == nil || fl.Items[0].Level.State != "bad" {
		t.Errorf("fleet %d %+v", status, fl.Items)
	}
}

func TestTheFirstLineIsTheCauseOfTheLevel(t *testing.T) {
	point := func(kind, severity, class string) FleetIssue {
		return FleetIssue{Issue: diag.Issue{Kind: kind, Severity: severity}, Class: class}
	}
	r := newRig(t)
	memo := &fleetMemo{State: StateOK, Issues: []FleetIssue{
		point("no_reader", diag.Info, ClassProblem),
		point("reassignment", diag.Warn, ClassOperation),
		point("cert_expiring", diag.Warn, ClassRisk),
		point("stopped_with_lag", diag.Warn, ClassProblem),
		point("disk_saturation", diag.Severe, ClassRisk),
		point("growing_lag", diag.Warn, ClassProblem),
	}}
	r.c.fleet.Store(memo)
	var got []string
	for _, l := range r.c.blockOf(r.ctx, true).Lines {
		got = append(got, l.Kind)
	}
	want := []string{"disk_saturation", "stopped_with_lag", "growing_lag", "cert_expiring", "no_reader"}
	if !slices.Equal(got, want) {
		t.Errorf("lines %v, want %v", got, want)
	}
	if lv := clusterLevel(StateOK, memo.Issues); lv.Cause != want[0] {
		t.Errorf("cause %+v", lv)
	}
}
