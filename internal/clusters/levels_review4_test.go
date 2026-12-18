package clusters

import (
	"testing"
)

// Live, before the cycle of the alerts has given its levels, the objects are mute (cause: the state of the cluster), not
// ok: nothing was measured, and no diagnosis is made for the request.
func TestUnmeasuredObjectsAreMute(t *testing.T) {
	r := newRig(t)
	r.c.coll.CollectTopology(r.ctx)
	if m := r.c.fleetNow(); m != nil && m.Levels != nil {
		t.Fatal("the rig has levels before any cycle")
	}
	var list levelRows
	if st := r.get("/api/v1/clusters/demo/topics?internal=true&limit=500", &list); st != 200 || len(list.Items) == 0 {
		t.Fatalf("topics: %d, %d items", st, len(list.Items))
	}
	for _, it := range list.Items {
		if it.Level == nil || it.Level.State != "mute" || it.Level.Cause != StateReading {
			t.Fatalf("%s before the first cycle: %+v, want mute/reading", it.Name, it.Level)
		}
	}
	var d struct {
		Summary objLevelOut `json:"summary"`
	}
	if st := r.get("/api/v1/clusters/demo/topics/"+list.Items[0].Name, &d); st != 200 || d.Summary.Level == nil || d.Summary.Level.State != "mute" {
		t.Errorf("detail: %d %+v, want mute", st, d.Summary.Level)
	}
	var m mapLevelBody
	if st := r.get("/api/v1/clusters/demo/map", &m); st != 200 {
		t.Fatalf("map: %d", st)
	}
	for _, rk := range m.Racks {
		if rk.Level == nil || rk.Level.State != "mute" {
			t.Errorf("rack %s: %+v, want mute", rk.Name, rk.Level)
		}
	}
	if _, _, own := m.find(m.Racks[0].Machines[0].Brokers[0].ID); own == nil || own.State != "mute" {
		t.Errorf("broker: %+v, want mute", own)
	}
}

// Between two cycles, the map and the detail of a broker that the reading lost say bad at once, not the ok of the last cycle.
func TestALostBrokerIsBadBeforeTheNextCycle(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: jbod\n")
	r.run(8)
	if _, _, err := r.c.liveIssues(r.ctx); err != nil { // the cycle of the alerts: the levels of a cluster whose brokers are all there
		t.Fatal(err)
	}
	if err := r.sim.KillBroker(1); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectTopology(r.ctx) // the reading loses it; the cycle of the alerts has not run
	var m mapLevelBody
	if st := r.get("/api/v1/clusters/demo/map", &m); st != 200 {
		t.Fatalf("map: %d", st)
	}
	if _, _, own := m.find(1); own == nil || own.State != "bad" || own.Cause != "broker_lost" {
		t.Errorf("map: lost broker %+v, want bad/broker_lost", own)
	}
	var d struct {
		Level *mapLevelOut `json:"level"`
	}
	if st := r.get("/api/v1/clusters/demo/brokers/1", &d); st != 200 || d.Level == nil || d.Level.State != "bad" {
		t.Errorf("detail: %d %+v, want bad", st, d.Level)
	}
}

// At a past date nothing judges the flow of the groups: a group without problem is mute ("past"), not ok.
func TestAGroupAtAPastDateIsNotJudgedOk(t *testing.T) {
	r := newRig(t)
	r.c.coll.CollectTopology(r.ctx)
	r.c.coll.CollectOffsets(r.ctx)
	at := r.c.coll.Latest().Topology.At
	var list levelRows
	if st := r.get("/api/v1/clusters/demo/groups?at="+itoa(at), &list); st != 200 || len(list.Items) == 0 {
		t.Fatalf("groups at a date: %d, %d items", st, len(list.Items))
	}
	mutes := 0
	for _, it := range list.Items {
		if it.Level == nil {
			t.Fatalf("%s: no level", it.Name)
		}
		if it.Level.State == "ok" {
			t.Errorf("%s at a past date: ok, the flow is not judged then", it.Name)
		}
		if it.Level.State == "mute" && it.Level.Cause == "past" {
			mutes++
		}
	}
	if mutes == 0 {
		t.Error("no group is mute/past")
	}
}
