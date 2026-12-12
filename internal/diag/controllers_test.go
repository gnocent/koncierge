package diag

import (
	"testing"

	"koncierge/internal/clock"
	"koncierge/internal/sim"
	"koncierge/internal/source"
)

// A dedicated controller votes in the quorum and is no broker: never seen by the metadata of the
// brokers, it is neither on the map nor lost.
func TestDedicatedControllerIsNoBroker(t *testing.T) {
	spec, err := sim.Preset("controllers")
	if err != nil {
		t.Fatal(err)
	}
	c := sim.NewSpec(spec, clock.NewManual(t0))
	topo := read(t, c)
	if q := topo.Quorum; q == nil || len(q.Voters) != 3 || q.Voters[0] != 3000 || q.LeaderID != 3000 {
		t.Fatalf("quorum: %+v", topo.Quorum)
	}
	// The followers fetch, as real ones do: none is out of reach.
	for _, v := range []int32{3001, 3002} {
		if at := topo.Quorum.LastFetchOf(v); at != topo.At || topo.Quorum.Silent(v) {
			t.Errorf("controller %d: last fetch %d, read at %d", v, at, topo.At)
		}
	}
	in := Input{Topology: topo, Known: known(topo)}
	issues := Issues(in)
	for _, iss := range issues {
		switch iss.Kind {
		case KindBrokerLost, KindMachineLost, KindRackLost:
			t.Errorf("a controller is no loss: %+v", iss)
		}
	}
	n := 0
	for _, r := range BuildMap(in).Racks {
		for _, m := range r.Machines {
			for _, b := range m.Brokers {
				n++
				if b.ID >= 3000 || b.Voter {
					t.Errorf("a broker of the map: %+v", b)
				}
			}
		}
	}
	if n != 12 {
		t.Errorf("%d brokers on the map, want 12", n)
	}
}

// The same without any history at all (first reading).
func TestDedicatedControllerWithoutHistory(t *testing.T) {
	spec, _ := sim.Preset("controllers")
	c := sim.NewSpec(spec, clock.NewManual(t0))
	if iss := byKind(Issues(Input{Topology: read(t, c)}), KindBrokerLost); iss != nil {
		t.Errorf("broker lost: %+v", iss)
	}
}

// A broker of the combined mode, a voter, that was seen and disappears with nothing on it is lost.
func TestCombinedVoterThatDisappearsIsLost(t *testing.T) {
	topo := &source.Topology{
		Brokers: []source.Broker{{ID: 1, Rack: "a"}, {ID: 2, Rack: "b"}},
		Quorum:  &source.Quorum{LeaderID: 1, Voters: []int32{1, 2, 3}},
	}
	kn := map[int32]source.Broker{1: {ID: 1, Rack: "a"}, 2: {ID: 2, Rack: "b"}, 3: {ID: 3, Rack: "c"}}
	iss := byKind(Issues(Input{Topology: topo, Known: kn}), KindBrokerLost)
	if iss == nil || iss.Subject != "3" {
		t.Fatalf("broker lost: %+v", iss)
	}
	m := BuildMap(Input{Topology: topo, Known: kn})
	var lost *MapBroker
	for _, r := range m.Racks {
		for _, mc := range r.Machines {
			for i := range mc.Brokers {
				if mc.Brokers[i].ID == 3 {
					lost = &mc.Brokers[i]
				}
			}
		}
	}
	if lost == nil || !lost.Lost || !lost.Voter {
		t.Errorf("broker 3 on the map: %+v", lost)
	}
}

// A broker that is not a voter and disappears is lost, whether a replica names it or not
// (here it holds nothing: the history is what makes it a broker).
func TestNonVoterThatDisappearsIsLost(t *testing.T) {
	spec, _ := sim.Preset("controllers")
	spec.Topics = []sim.TopicSpec{{Name: "t", Partitions: 12, RF: 3}}
	spec.Groups = nil
	spec.Script = nil
	c := sim.NewSpec(spec, clock.NewManual(t0))
	kn := known(read(t, c))
	if err := c.BrokerDown(2); err != nil {
		t.Fatal(err)
	}
	iss := byKind(Issues(Input{Topology: read(t, c), Known: kn}), KindBrokerLost)
	if iss == nil || iss.Subject != "2" {
		t.Fatalf("broker lost: %+v", iss)
	}
}

// quorumAt is a quorum read at at (ms) with the given last fetches.
func quorumAt(leader int32, voters []int32, fetch map[int32]int64) *source.Topology {
	return &source.Topology{
		At:      1_800_000_000_000,
		Brokers: []source.Broker{{ID: 1, Rack: "a"}, {ID: 2, Rack: "b"}, {ID: 3, Rack: "c"}},
		Quorum:  &source.Quorum{LeaderID: leader, Voters: voters, LastFetch: fetch},
	}
}

// A voter of the combined mode that is down, and that the history has forgotten, is lost still:
// the quorum shows that it fetches no more.
func TestCombinedVoterForgottenByTheHistoryAndMuteIsLost(t *testing.T) {
	at := int64(1_800_000_000_000)
	topo := quorumAt(1, []int32{1, 2, 3}, map[int32]int64{2: at - 1000})
	topo.Brokers = topo.Brokers[:2] // broker 3 is gone
	iss := byKind(Issues(Input{Topology: topo}), KindBrokerLost)
	if iss == nil || iss.Subject != "3" {
		t.Fatalf("broker lost: %+v", iss)
	}
	topo = quorumAt(1, []int32{1, 2, 3}, map[int32]int64{2: at - 1000, 3: at - 120_000})
	topo.Brokers = topo.Brokers[:2]
	if iss := byKind(Issues(Input{Topology: topo}), KindBrokerLost); iss == nil || iss.Subject != "3" {
		t.Fatalf("broker lost, old fetch: %+v", iss)
	}
}

// A dedicated controller that fetches is no loss, the leader or not.
func TestLiveDedicatedControllersAreNoLoss(t *testing.T) {
	at := int64(1_800_000_000_000)
	topo := quorumAt(3000, []int32{3000, 3001, 3002}, map[int32]int64{3001: at - 1000, 3002: at - 29_000})
	if iss := byKind(Issues(Input{Topology: topo}), KindBrokerLost); iss != nil {
		t.Errorf("broker lost: %+v", iss)
	}
	if n := len(BuildMap(Input{Topology: topo}).Racks); n != 3 {
		t.Errorf("%d racks on the map", n)
	}
}

// A dedicated controller that fetches no more is lost, as a controller (v17) and no more as a broker.
func TestMuteDedicatedControllerIsLost(t *testing.T) {
	at := int64(1_800_000_000_000)
	topo := quorumAt(3000, []int32{3000, 3001, 3002}, map[int32]int64{3001: at - 1000, 3002: at - 60_000})
	iss := byKind(Issues(Input{Topology: topo}), KindControllerLost)
	if iss == nil || len(iss.Items) != 1 || iss.Items[0].Name != "3002" {
		t.Fatalf("controller lost: %+v", iss)
	}
	// No date at all for it while the other follower has one.
	topo = quorumAt(3000, []int32{3000, 3001, 3002}, map[int32]int64{3001: at - 1000})
	if iss := byKind(Issues(Input{Topology: topo}), KindControllerLost); iss == nil || len(iss.Items) != 1 || iss.Items[0].Name != "3002" {
		t.Fatalf("controller lost, no date: %+v", iss)
	}
	// No date for anyone (an older Kafka): nothing says that it is gone.
	topo = quorumAt(3000, []int32{3000, 3001, 3002}, nil)
	if iss := byKind(Issues(Input{Topology: topo}), KindControllerLost); iss != nil {
		t.Errorf("controller lost without any date: %+v", iss)
	}
}

// The brokers' clock is not Koncierge's: a quorum whose dates are all ten minutes behind the
// reading says nobody is silent, and one that is 60 s behind the others still is.
func TestVoterSilenceFollowsTheClockOfTheBrokers(t *testing.T) {
	at := int64(1_800_000_000_000)
	skew := int64(600_000)
	topo := quorumAt(3000, []int32{3000, 3001, 3002}, map[int32]int64{3001: at - skew - 1000, 3002: at - skew - 2000})
	if iss := byKind(Issues(Input{Topology: topo}), KindControllerLost); iss != nil {
		t.Errorf("a skewed clock lost a controller: %+v", iss)
	}
	topo = quorumAt(3000, []int32{3000, 3001, 3002}, map[int32]int64{3001: at - skew - 1000, 3002: at - skew - 61_000})
	if iss := byKind(Issues(Input{Topology: topo}), KindControllerLost); iss == nil || len(iss.Items) != 1 || iss.Items[0].Name != "3002" {
		t.Errorf("a mute controller on a skewed clock: %+v", iss)
	}
	// An observer that fetches is a witness too.
	topo = quorumAt(3000, []int32{3000, 3001, 3002}, map[int32]int64{1: at - skew, 3001: at - skew - 1000, 3002: at - skew - 61_000})
	topo.Quorum.Observers = []int32{1}
	if iss := byKind(Issues(Input{Topology: topo}), KindControllerLost); iss == nil || len(iss.Items) != 1 || iss.Items[0].Name != "3002" {
		t.Errorf("with an observer: %+v", iss)
	}
}
