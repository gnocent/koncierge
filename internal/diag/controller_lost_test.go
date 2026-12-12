package diag

import (
	"testing"

	"koncierge/internal/clock"
	"koncierge/internal/sim"
	"koncierge/internal/source"
)

// downPreset reads a preset of dedicated controllers of which some do not answer.
func downPreset(t *testing.T, name string) (*source.Topology, Input) {
	t.Helper()
	spec, err := sim.Preset(name)
	if err != nil {
		t.Fatal(err)
	}
	topo := read(t, sim.NewSpec(spec, clock.NewManual(t0)))
	return topo, Input{Topology: topo, Known: known(topo)}
}

// One dedicated controller out of three that does not answer: controller_lost, warn, two voters out
// of three answer; no lost broker, nothing of it on the map.
func TestOneDedicatedControllerLostIsWarn(t *testing.T) {
	topo, in := downPreset(t, "controllers-down")
	issues := Issues(in)
	iss := byKind(issues, KindControllerLost)
	if iss == nil || iss.Severity != Warn || iss.ID != KindControllerLost || iss.Total != 1 {
		t.Fatalf("controller lost: %+v", iss)
	}
	if q := iss.Quorum; q == nil || q.Responding != 2 || q.Voters != 3 {
		t.Errorf("quorum: %+v", iss.Quorum)
	}
	if len(iss.Items) != 1 || iss.Items[0].Name != "3002" {
		t.Errorf("items: %+v", iss.Items)
	}
	for _, k := range []string{KindBrokerLost, KindMachineLost, KindRackLost} {
		if byKind(issues, k) != nil {
			t.Errorf("%s raised for a controller", k)
		}
	}
	for _, r := range BuildMap(in).Racks {
		for _, m := range r.Machines {
			for _, b := range m.Brokers {
				if b.Lost || b.ID >= 3000 {
					t.Errorf("a controller on the map: %+v", b)
				}
			}
		}
	}
	if q := topo.Quorum; q.LastFetchOf(3002) != 0 || q.LastFetchOf(3001) != topo.At {
		t.Errorf("fetches: %+v", q.LastFetch)
	}
}

// Two out of three: the quorum has lost its majority, and a real cluster does not answer its reading
// then (the simulator does as it does): severe, no voter counted as answering, the quorum named as lost.
func TestTwoDedicatedControllersLostIsSevere(t *testing.T) {
	topo, in := downPreset(t, "controllers-down2")
	if topo.Quorum != nil || topo.QuorumLost == nil {
		t.Fatalf("quorum %+v, lost %+v", topo.Quorum, topo.QuorumLost)
	}
	issues := Issues(in)
	iss := byKind(issues, KindControllerLost)
	if iss == nil || iss.Severity != Severe || iss.Total != 2 {
		t.Fatalf("controller lost: %+v", iss)
	}
	if q := iss.Quorum; q == nil || !q.Unread || q.Voters != 3 {
		t.Errorf("quorum: %+v", iss.Quorum)
	}
	if len(iss.Items) != 2 || iss.Items[0].Name != "3001" || iss.Items[1].Name != "3002" {
		t.Errorf("items: %+v", iss.Items)
	}
	if byKind(issues, KindBrokerLost) != nil {
		t.Error("broker_lost raised for controllers")
	}
}

// A controller that was lost and comes back clears the problem, and the one of the plain preset has none.
func TestDedicatedControllersHealthyRaiseNothing(t *testing.T) {
	_, in := downPreset(t, "controllers")
	if iss := byKind(Issues(in), KindControllerLost); iss != nil {
		t.Errorf("controller lost on a healthy quorum: %+v", iss)
	}
	spec, _ := sim.Preset("controllers-down")
	c := sim.NewSpec(spec, clock.NewManual(t0))
	if err := c.ControllerUp(3002); err != nil {
		t.Fatal(err)
	}
	topo := read(t, c)
	if iss := byKind(Issues(Input{Topology: topo, Known: known(topo)}), KindControllerLost); iss != nil {
		t.Errorf("controller lost after its return: %+v", iss)
	}
}

// The date of the last fetch of a controller is when it left, and the problem is as old as the last one.
func TestControllerLostSince(t *testing.T) {
	at := int64(1_800_000_000_000)
	topo := quorumAt(3000, []int32{3000, 3001, 3002}, map[int32]int64{3001: at - 1000, 3002: at - 90_000})
	iss := byKind(Issues(Input{Topology: topo}), KindControllerLost)
	if iss == nil || iss.Since != at-90_000 || iss.Items[0].Since != at-90_000 {
		t.Fatalf("controller lost: %+v", iss)
	}
}

// A voter of the combined mode that is mute stays a lost broker, the history knowing it or not,
// and raises no controller_lost.
func TestCombinedVoterMuteStaysBrokerLost(t *testing.T) {
	at := int64(1_800_000_000_000)
	topo := quorumAt(1, []int32{1, 2, 3}, map[int32]int64{2: at - 1000})
	topo.Brokers = topo.Brokers[:2]
	for _, kn := range []map[int32]source.Broker{nil, {3: {ID: 3, Rack: "c"}}} {
		issues := Issues(Input{Topology: topo, Known: kn})
		if iss := byKind(issues, KindBrokerLost); iss == nil || iss.Subject != "3" {
			t.Errorf("broker lost (known %v): %+v", kn, iss)
		}
		if iss := byKind(issues, KindControllerLost); iss != nil {
			t.Errorf("controller lost for a combined voter: %+v", iss)
		}
	}
}

// A quorum that cannot be read (nil, no right, no KRaft) or that dates nothing says nothing.
func TestControllerLostNeedsAReadableQuorum(t *testing.T) {
	topo := quorumAt(3000, []int32{3000, 3001, 3002}, nil)
	if iss := byKind(Issues(Input{Topology: topo}), KindControllerLost); iss != nil {
		t.Errorf("no dates: %+v", iss)
	}
	topo.Quorum = nil
	issues := Issues(Input{Topology: topo})
	if byKind(issues, KindControllerLost) != nil || byKind(issues, KindBrokerLost) != nil {
		t.Errorf("no quorum: %+v", issues)
	}
}

// quorumLostTopo is a reading whose brokers answer and whose quorum, read before (three dedicated
// controllers, 3001 silent already), no longer answers.
func quorumLostTopo() *source.Topology {
	at := int64(1_800_000_000_000)
	last := &source.Quorum{LeaderID: 3000, Voters: []int32{3000, 3001, 3002}, LastFetch: map[int32]int64{3002: at - 1000, 3001: at - 80_000}, Newest: at}
	topo := quorumAt(3000, []int32{3000, 3001, 3002}, nil)
	topo.Quorum = nil
	topo.QuorumLost = &source.QuorumLost{Last: last, Since: at + 1000, Cycles: 3, Err: "context deadline exceeded"}
	topo.Errors = []string{"quorum: context deadline exceeded"}
	return topo
}

// The quorum that no longer answers while the brokers do is the worst case of a lost controller: severe,
// the number of voters it had, none counted as answering, the controllers already silent before named.
func TestAQuorumThatNoLongerAnswersIsControllerLostSevere(t *testing.T) {
	topo := quorumLostTopo()
	issues := Issues(Input{Topology: topo})
	iss := byKind(issues, KindControllerLost)
	if iss == nil || iss.Severity != Severe || iss.ID != KindControllerLost {
		t.Fatalf("controller lost: %+v", iss)
	}
	if q := iss.Quorum; q == nil || !q.Unread || q.Voters != 3 || q.Responding != 0 {
		t.Errorf("quorum: %+v", iss.Quorum)
	}
	if len(iss.Items) != 1 || iss.Items[0].Name != "3001" || iss.Total != 1 {
		t.Errorf("items: %+v", iss.Items)
	}
	if iss.Since != topo.QuorumLost.Since {
		t.Errorf("since %d, want the first failure %d", iss.Since, topo.QuorumLost.Since)
	}
	if byKind(issues, KindBrokerLost) != nil {
		t.Error("broker_lost raised for a quorum that does not answer")
	}
}

// Between the first failure of the reading and the loss, the last quorum read is the state that is known: a
// controller that was silent stays a problem (warn, 2 of 3), it does not vanish because the quorum is no
// longer readable. The loss, when it comes, takes the place of it.
func TestAQuorumThatFailsOnceKeepsTheLastStateKnown(t *testing.T) {
	topo := quorumLostTopo()
	topo.QuorumHeld, topo.QuorumLost = topo.QuorumLost.Last, nil
	iss := byKind(Issues(Input{Topology: topo}), KindControllerLost)
	if iss == nil || iss.Severity != Warn || iss.Quorum == nil || iss.Quorum.Unread || iss.Quorum.Voters != 3 || iss.Quorum.Responding != 2 {
		t.Fatalf("controller lost: %+v", iss)
	}
	if len(iss.Items) != 1 || iss.Items[0].Name != "3001" {
		t.Errorf("items: %+v", iss.Items)
	}
	// A quorum that had no controller silent has nothing to keep.
	healthy := quorumLostTopo()
	healthy.QuorumHeld, healthy.QuorumLost = &source.Quorum{LeaderID: 3000, Voters: []int32{3000, 3001, 3002}, LastFetch: map[int32]int64{3002: 1_800_000_000_000, 3001: 1_800_000_000_000}, Newest: 1_800_000_000_000}, nil
	if iss := byKind(Issues(Input{Topology: healthy}), KindControllerLost); iss != nil {
		t.Errorf("controller lost for a held quorum without silent controller: %+v", iss)
	}
	// Lost, the problem is the severe one, not the held one.
	lost := quorumLostTopo()
	lost.QuorumHeld = lost.QuorumLost.Last
	if iss := byKind(Issues(Input{Topology: lost}), KindControllerLost); iss == nil || iss.Severity != Severe || !iss.Quorum.Unread {
		t.Errorf("lost: %+v", iss)
	}
}

// Without a loss told by the source (the quorum never read, a right refused, a first reading, a failure
// too short) nothing is raised, and it is retired when the quorum answers again.
func TestAQuorumNotLostRaisesNothing(t *testing.T) {
	topo := quorumLostTopo()
	topo.QuorumLost = nil
	if iss := byKind(Issues(Input{Topology: topo}), KindControllerLost); iss != nil {
		t.Errorf("controller lost for a quorum that failed once: %+v", iss)
	}
	back := quorumLostTopo()
	back.Quorum, back.QuorumLost = back.QuorumLost.Last, nil
	if iss := byKind(Issues(Input{Topology: back}), KindControllerLost); iss != nil && iss.Quorum.Unread {
		t.Errorf("controller lost after the quorum answered: %+v", iss)
	}
}

// The quorum of three voters that is read with one left answering, which no real cluster does, is still severe.
func TestAReadableQuorumWithoutAMajorityIsSevere(t *testing.T) {
	at := int64(1_800_000_000_000)
	topo := quorumAt(3000, []int32{3000, 3001, 3002}, map[int32]int64{})
	topo.Quorum.Newest = at
	iss := byKind(Issues(Input{Topology: topo}), KindControllerLost)
	if iss == nil || iss.Severity != Severe || iss.Quorum == nil || iss.Quorum.Responding != 1 || iss.Quorum.Unread {
		t.Fatalf("controller lost: %+v", iss)
	}
}
