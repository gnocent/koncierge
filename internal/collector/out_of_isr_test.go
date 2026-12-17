package collector

import (
	"testing"

	"koncierge/internal/source"
)

// A broker keeps the count of its replicas outside the ISR, as the map counts them: a replica being added is not one,
// and a broker that is down (no longer listed) holds all its replicas outside the ISR.
func TestTheReplicasOutOfTheISRAreKeptByBroker(t *testing.T) {
	r := newRig(t)
	r.coll.feedTopology(&source.Topology{At: start.UnixMilli(),
		Brokers: []source.Broker{{ID: 1}, {ID: 2}, {ID: 3}}, // broker 4 is down
		Topics: []source.Topic{{Name: "t", Partitions: []source.Partition{
			{ID: 0, Leader: 1, Replicas: []int32{1, 2, 4}, ISR: []int32{1, 2}},
			{ID: 1, Leader: 2, Replicas: []int32{2, 3, 4}, ISR: []int32{2}, Adding: []int32{3}},
			{ID: 2, Leader: 1, Replicas: []int32{1, 3, 2}, ISR: []int32{1}},
		}}},
	})
	for id, want := range map[string]int64{"1": 0, "2": 1, "3": 1, "4": 2} {
		if _, v, ok := r.coll.aggBrokerOutOfISR.Last(id); !ok || v != want {
			t.Errorf("broker %s: %d (%v), want %d", id, v, ok, want)
		}
	}
}

// The series is kept like the other slices of a day: it survives a restart.
func TestTheReplicasOutOfTheISRAreKept(t *testing.T) {
	r := newRig(t)
	r.coll.feedTopology(&source.Topology{At: start.UnixMilli(),
		Brokers: []source.Broker{{ID: 1}, {ID: 2}},
		Topics:  []source.Topic{{Name: "t", Partitions: []source.Partition{{ID: 0, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1}}}}},
	})
	r.coll.flush(r.ctx)
	r.open()
	b, err := r.coll.Series(r.ctx, KindBrokerOutOfISR, "2", StepAgg, start.Unix()-3600, start.Unix()+3600)
	if err != nil {
		t.Fatal(err)
	}
	if pts := b.Points(start.Unix()-3600, start.Unix()+3600); len(pts) != 1 || pts[0].V != 1 {
		t.Errorf("after a restart: %+v", pts)
	}
}
