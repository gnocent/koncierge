package clusters

import (
	"cmp"
	"slices"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/moves"
	"koncierge/internal/source"
)

// extremes gives the largest and the smallest partition of the topics of users, by the size of the replica of their leader.
func (r *rig) extremes() (large, small source.ReplicaSize) {
	r.t.Helper()
	topo := r.topology()
	var list []source.ReplicaSize
	for _, s := range topo.ReplicaSizes {
		if tp := topo.Topic(s.Topic); tp != nil && !tp.Internal && int(s.Partition) < len(tp.Partitions) && tp.Partitions[s.Partition].Leader == s.Broker {
			list = append(list, s)
		}
	}
	slices.SortFunc(list, func(a, b source.ReplicaSize) int { return cmp.Compare(a.Size, b.Size) })
	return list[len(list)-1], list[0]
}

// moveAway reassigns, outside Koncierge, one replica of a partition to a broker that has none, and gives the two brokers.
func (r *rig) moveAway(s source.ReplicaSize) (from, to int32) {
	r.t.Helper()
	topo := r.topology()
	replicas := slices.Clone(topo.Topic(s.Topic).Partitions[s.Partition].Replicas)
	from = replicas[len(replicas)-1]
	for _, b := range topo.Brokers {
		if !slices.Contains(replicas, b.ID) {
			to = b.ID
			replicas[len(replicas)-1] = to
			if err := r.sim.Reassign(s.Topic, s.Partition, replicas); err != nil {
				r.t.Fatal(err)
			}
			return from, to
		}
	}
	r.t.Skip("no broker to move to")
	return 0, 0
}

func (r *rig) outside() diag.Outside {
	r.t.Helper()
	var out diag.Outside
	if st := r.get("/api/v1/clusters/demo/moves/outside", &out); st != 200 {
		r.t.Fatalf("outside: %d", st)
	}
	return out
}

func TestOutsideArrivals(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(2)
	large, small := r.extremes()
	_, slow := r.moveAway(large)
	if err := r.sim.ThrottleBrokers(r.ctx, []int32{slow}, 100_000); err != nil {
		t.Fatal(err)
	}
	from, to := r.moveAway(small)
	var out diag.Outside
	for range 500 {
		r.clk.Advance(moves.Every)
		r.c.coll.CollectTopology(r.ctx)
		if out = r.outside(); out.MovePartitions < 2 {
			break
		}
	}
	if out.MovePartitions != 1 || out.SinceMs == 0 || out.Arrived == nil || *out.Arrived != 1 || len(out.Arrivals) != 1 {
		t.Fatalf("%d on the way, since %d, arrivals %+v", out.MovePartitions, out.SinceMs, out.Arrivals)
	}
	a := out.Arrivals[0]
	if a.Topic != small.Topic || a.Partition != small.Partition || !slices.Equal(a.From, []int32{from}) || !slices.Equal(a.To, []int32{to}) || a.Size == nil {
		t.Errorf("arrival: %+v", a)
	}
	if len(out.Receivers) != 1 || len(out.Givers) != 1 {
		t.Errorf("brokers: %+v %+v", out.Receivers, out.Givers)
	}
}

// A move already on the way at the first capture has no start in the history: since when is not said.
func TestOutsideSinceUnknown(t *testing.T) {
	r := rigWith(t, openCluster)
	// Read the simulator without the collector, so that the history begins with the move on the way.
	topo, err := r.sim.Topology(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var tp source.Topic
	for _, t2 := range topo.Topics {
		if !t2.Internal {
			tp = t2
			break
		}
	}
	p := tp.Partitions[0]
	replicas := slices.Clone(p.Replicas)
	for _, b := range topo.Brokers {
		if !slices.Contains(p.Replicas, b.ID) {
			replicas[len(replicas)-1] = b.ID
		}
	}
	if err := r.sim.Reassign(tp.Name, p.ID, replicas); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectTopology(r.ctx)
	if out := r.outside(); out.MovePartitions != 1 || out.SinceMs != 0 || out.Arrived != nil || out.Arrivals != nil {
		t.Errorf("%+v", out)
	}
}

// A move cancelled outside Koncierge ends like one that arrived, but brought nothing.
func TestOutsideCancelledIsNoArrival(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(2)
	large, small := r.extremes()
	_, slow := r.moveAway(large)
	if err := r.sim.ThrottleBrokers(r.ctx, []int32{slow}, 1000); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(moves.Every)
	r.c.coll.CollectTopology(r.ctx)
	_, to := r.moveAway(small)
	if err := r.sim.ThrottleBrokers(r.ctx, []int32{to}, 1); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectTopology(r.ctx)
	if n := r.outside().MovePartitions; n != 2 {
		t.Fatalf("%d on the way", n)
	}
	if _, err := r.sim.ReplicasCancel(r.ctx, []source.PartitionRef{{Topic: small.Topic, Partition: small.Partition}}); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(moves.Every)
	r.c.coll.CollectTopology(r.ctx)
	out := r.outside()
	if out.MovePartitions != 1 || out.Arrived == nil || *out.Arrived != 0 || len(out.Arrivals) != 0 {
		t.Errorf("%d on the way, arrived %v, %+v", out.MovePartitions, out.Arrived, out.Arrivals)
	}
}
