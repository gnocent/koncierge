package diag

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"koncierge/internal/source"
)

// exposureInput has brokers 0 to 2 on three racks and one topic of minimum 2.
func exposureInput(parts ...source.Partition) Input {
	topo := &source.Topology{
		Brokers: []source.Broker{{ID: 0, Host: "h0", Rack: "a"}, {ID: 1, Host: "h1", Rack: "b"}, {ID: 2, Host: "h2", Rack: "c"}},
		Topics:  []source.Topic{{Name: "t", MinISR: 2, Partitions: parts}},
	}
	return Input{Topology: topo}
}

// Partitions already closed or offline are counted as such but not as added by the stop.
func TestExposureAdded(t *testing.T) {
	in := exposureInput(
		source.Partition{ID: 0, Leader: -1, Replicas: []int32{1, 2}, ISR: []int32{1}},
		source.Partition{ID: 1, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1}},
		source.Partition{ID: 2, Leader: 1, Replicas: []int32{1, 0}, ISR: []int32{1, 0}},
	)
	e, _ := Expose(in, ScopeBroker, "1")
	if e.Offline != 2 || e.UnderMinISR != 1 || e.OfflineAdded != 1 || e.UnderMinISRAdded != 1 {
		t.Errorf("%+v", e)
	}
	if et := e.Topics[0]; et.OfflineAdded != 1 || et.UnderMinISRAdded != 1 || et.LeadersMoved != 1 {
		t.Errorf("topic: %+v", et)
	}
}

// Broker 0 is a broker like any other; a partition that nobody takes over names no one.
func TestExposureTakers(t *testing.T) {
	in := exposureInput(
		source.Partition{ID: 0, Leader: 1, Replicas: []int32{1, 0, 2}, ISR: []int32{2, 0, 1}},
		source.Partition{ID: 1, Leader: 1, Replicas: []int32{1, 2, 0}, ISR: []int32{1, 2, 0}},
		source.Partition{ID: 2, Leader: 1, Replicas: []int32{1, 0}, ISR: []int32{1, 0}},
		source.Partition{ID: 3, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1}},
	)
	e, _ := Expose(in, ScopeBroker, "1")
	want := []Taker{{Broker: 0, Leaders: 2}, {Broker: 2, Leaders: 1}}
	if !reflect.DeepEqual(e.Takers, want) || e.LeadersMoved != 3 || e.Topics[0].LeadersMoved != 3 {
		t.Errorf("%+v", e)
	}
}

func TestExposureQuorum(t *testing.T) {
	in := exposureInput(source.Partition{ID: 0, Leader: 0, Replicas: []int32{0}, ISR: []int32{0}})
	if e, _ := Expose(in, ScopeRack, "a"); e.Quorum != nil {
		t.Errorf("quorum not read: %+v", e.Quorum)
	}
	in.Topology.Quorum = &source.Quorum{LeaderID: 0, Voters: []int32{0, 1, 2}}
	if e, _ := Expose(in, ScopeRack, "a"); e.Quorum == nil || *e.Quorum != (QuorumLeft{Voters: 3, Kept: 2, Need: 2}) {
		t.Errorf("%+v", e.Quorum)
	}
}

// 36 brokers on 3 racks of 3 machines, with partitions of every kind: offline, without a leader, out of sync.
func TestExposeAll(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	topo := &source.Topology{Quorum: &source.Quorum{LeaderID: 1, Voters: []int32{1, 13, 25}}}
	for id := range int32(36) {
		topo.Brokers = append(topo.Brokers, source.Broker{ID: id + 1, Host: fmt.Sprint("h", id/4), Rack: fmt.Sprint("r", id/12)})
	}
	for i := range 200 {
		tp := source.Topic{Name: fmt.Sprint("t", i), MinISR: int32(r.IntN(3))}
		for j := range int32(1 + r.IntN(4)) {
			var ids []int32
			for _, id := range r.Perm(36)[:1+r.IntN(3)] {
				ids = append(ids, int32(id+1))
			}
			p := source.Partition{ID: j, Replicas: ids, ISR: ids, Leader: ids[0]}
			switch r.IntN(20) {
			case 0:
				p.ISR = ids[:1]
			case 1:
				p.Leader, p.ISR = -1, ids[:1]
			case 2:
				p.Leader, p.ISR = -1, nil
			case 3:
				p.Offline = ids[len(ids)-1:]
			}
			tp.Partitions = append(tp.Partitions, p)
		}
		topo.Topics = append(topo.Topics, tp)
	}
	in := Input{Topology: topo}
	all := ExposeAll(in)
	if len(all.Racks) != 3 || len(all.Machines) != 9 || len(all.Brokers) != 36 || all.Brokers[9].Name != "10" {
		t.Fatalf("%d %d %d", len(all.Racks), len(all.Machines), len(all.Brokers))
	}
	for _, got := range slices.Concat(all.Racks, all.Machines, all.Brokers) {
		want, ok := Expose(in, got.Scope, got.Name)
		want.Topics = nil
		if !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("%s %s:\n%+v\n%+v", got.Scope, got.Name, got, want)
		}
	}
}

// A reading of the past dates no fetch: a voter that the layout says lost is not kept.
func TestExposureQuorumOfThePast(t *testing.T) {
	in := exposureInput(source.Partition{ID: 0, Leader: 0, Replicas: []int32{0, 3}, ISR: []int32{0}})
	in.Known = map[int32]source.Broker{3: {ID: 3, Host: "h3", Rack: "c"}}
	in.Topology.Quorum = &source.Quorum{LeaderID: 0, Voters: []int32{0, 1, 3}}
	want := QuorumLeft{Voters: 3, Kept: 1, Need: 2}
	if e, _ := Expose(in, ScopeBroker, "1"); e.Quorum == nil || *e.Quorum != want {
		t.Errorf("expose: %+v", e.Quorum)
	}
	if e := ExposeAll(in).Brokers[1]; e.Quorum == nil || *e.Quorum != want {
		t.Errorf("expose all: %+v", e.Quorum)
	}
}

// A dedicated controller is on no rack that is known: the loss of a rack or of a machine does not say it keeps it.
func TestExposureQuorumPlaceUnknown(t *testing.T) {
	in := exposureInput(source.Partition{ID: 0, Leader: 0, Replicas: []int32{0}, ISR: []int32{0}})
	in.Topology.Quorum = &source.Quorum{LeaderID: 10, Voters: []int32{10, 11, 1}}
	want := QuorumLeft{Voters: 3, Kept: 1, Need: 2, Unknown: 2}
	for _, scope := range [][2]string{{ScopeRack, "a"}, {ScopeMachine, "h0"}} {
		if e, ok := Expose(in, scope[0], scope[1]); !ok || e.Quorum == nil || *e.Quorum != want {
			t.Errorf("%v: %+v", scope, e.Quorum)
		}
	}
	all := ExposeAll(in)
	if *all.Racks[0].Quorum != want || *all.Machines[0].Quorum != want {
		t.Errorf("all: %+v %+v", all.Racks[0].Quorum, all.Machines[0].Quorum)
	}
	if e, _ := Expose(in, ScopeBroker, "0"); *e.Quorum != (QuorumLeft{Voters: 3, Kept: 3, Need: 2}) {
		t.Errorf("a broker is not a dedicated controller: %+v", e.Quorum)
	}
}

// A partition without a leader is offline already, whatever its ISR still says.
func TestExposureOfflineBefore(t *testing.T) {
	in := exposureInput(source.Partition{ID: 0, Leader: -1, Replicas: []int32{1, 2}, ISR: []int32{1}})
	in.Topology.Topics[0].MinISR = 1
	e, _ := Expose(in, ScopeBroker, "2")
	if e.OfflineBefore != 1 || e.Offline != 0 || e.Topics[0].OfflineBefore != 1 {
		t.Errorf("%+v", e)
	}
	// Broker 0 holds none of it: the pass over all the domains counts it all the same.
	if all := ExposeAll(in); all.Brokers[0].OfflineBefore != 1 || all.Racks[2].OfflineBefore != 1 {
		t.Errorf("all: %+v", all)
	}
}
