package clusters

import (
	"testing"

	"koncierge/internal/diag"
)

func levelOfIssues(state string, issues ...diag.Issue) diag.Level {
	lv := diag.LevelsOf(diag.Input{}, issues, nil)
	return clusterLevel(state, &lv)
}

// The level of a cluster is the worst of its objects; a problem that only informs colors nothing; a cluster still being
// read is mute; one that cannot be reached is bad, with the reason.
func TestTheClusterLevelIsTheWorstOfItsObjects(t *testing.T) {
	lost := diag.Issue{Kind: "broker_lost", Severity: diag.Severe, Focus: diag.Focus{Brokers: []int32{2}}}
	info := diag.Issue{Kind: "topic_unread", Severity: diag.Info, Focus: diag.Focus{Topics: []string{"t"}}}
	for name, tc := range map[string]struct {
		state  string
		issues []diag.Issue
		want   string
	}{
		"healthy":             {StateOK, nil, diag.LevelOK},
		"a lost broker":       {StateOK, []diag.Issue{lost}, diag.LevelBad},
		"only an info":        {StateOK, []diag.Issue{info}, diag.LevelOK},
		"being read":          {StateReading, nil, diag.LevelMute},
		"unreachable":         {StateUnreachable, nil, diag.LevelBad},
		"never joined":        {StateNever, nil, diag.LevelBad},
		"did not start":       {StateFailed, nil, diag.LevelBad},
		"a lost broker, read": {StateReading, []diag.Issue{lost}, diag.LevelMute},
	} {
		if got := levelOfIssues(tc.state, tc.issues...); got.State != tc.want {
			t.Errorf("%s: %+v, want %s", name, got, tc.want)
		}
	}
	if got := levelOfIssues(StateUnreachable); got.Cause != StateUnreachable {
		t.Errorf("unreachable cause: %+v", got)
	}
	if got := levelOfIssues(StateOK, lost); got.Cause != "broker_lost" {
		t.Errorf("cause of a lost broker: %+v", got)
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
