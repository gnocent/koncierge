package diag

import (
	"slices"
	"testing"

	"koncierge/internal/source"
)

// fencedTopology has brokers 1 and 2 listed and the replicas of broker 3 (absent from the listing) on
// three partitions: one under-replicated, one offline with an ELR, one under its min ISR.
func fencedTopology(fenced ...source.Fenced) *source.Topology {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1, Rack: "a"}, {ID: 2, Rack: "b"}}, Fenced: fenced}
	topo.Topics = []source.Topic{{Name: "t", MinISR: 2, Partitions: []source.Partition{
		{ID: 0, Leader: 1, Replicas: brk(1, 2, 3), ISR: brk(1, 2)},
		{ID: 1, Leader: -1, Replicas: brk(3, 1, 2), ISR: []int32{}, ELR: brk(1), LastKnownELR: brk(3)},
		{ID: 2, Leader: 1, Replicas: brk(1, 2, 3), ISR: brk(1)},
	}}}
	topo.Sort()
	return topo
}

func isolated(id int32) source.Fenced {
	return source.Fenced{ID: id, Host: "h3", Port: 9092, Since: 1_000}
}

// A broker that answers out of the listing is broker_fenced, a warning, and no longer broker_lost; it
// takes the partitions that broker_lost took, and no problem of partitions comes back for them.
func TestAFencedBrokerIsFencedAndNotLost(t *testing.T) {
	lost := Issues(Input{Topology: fencedTopology()})
	was := byKind(lost, KindBrokerLost)
	if was == nil || was.Severity != Severe || was.ID != "broker_lost:3" {
		t.Fatalf("lost: %+v", was)
	}

	issues := Issues(Input{Topology: fencedTopology(isolated(3))})
	iss := byKind(issues, KindBrokerFenced)
	if iss == nil || iss.ID != "broker_fenced:3" || iss.Severity != Warn || iss.Subject != "3" || iss.Since != 1_000 {
		t.Fatalf("fenced: %+v", iss)
	}
	if byKind(issues, KindBrokerLost) != nil {
		t.Errorf("broker_lost raised for a fenced broker: %+v", issues)
	}
	if iss.Counts != was.Counts || iss.Total != was.Total || !slices.Equal(iss.Focus.Brokers, was.Focus.Brokers) {
		t.Errorf("the counts of a fenced broker are those of a lost one: %+v, was %+v", iss.Counts, was.Counts)
	}
	if iss.Counts.Partitions != 3 || iss.Counts.Offline != 1 || iss.Counts.UnderMinISR != 1 || iss.Counts.UnderReplicated != 2 {
		t.Errorf("counts: %+v", iss.Counts)
	}
	if iss.ELR == nil || iss.ELR.Resumable != 1 || !slices.Equal(iss.ELR.Brokers, brk(1)) {
		t.Errorf("the ELR line of the offline partition: %+v", iss.ELR)
	}
	// absorbed once: nothing of the partitions comes back in the generic lines
	for _, k := range []string{KindOffline, KindUnderMinISR, KindOutOfISR} {
		if byKind(issues, k) != nil {
			t.Errorf("%s raised for partitions that broker_fenced explains: %+v", k, byKind(issues, k))
		}
	}
}

// The map shows it next to the lost state, which it keeps for what reads a broker as out of the cluster.
func TestTheMapMarksAFencedBroker(t *testing.T) {
	var got *MapBroker
	for _, r := range BuildMap(Input{Topology: fencedTopology(isolated(3))}).Racks {
		for _, m := range r.Machines {
			for i, b := range m.Brokers {
				if b.ID == 3 {
					got = &m.Brokers[i]
				}
			}
		}
	}
	if got == nil || !got.Fenced || !got.Lost || got.Replicas != 3 || got.Host != "h3" {
		t.Errorf("broker 3 on the map: %+v", got)
	}
	for _, r := range BuildMap(Input{Topology: fencedTopology()}).Racks {
		for _, m := range r.Machines {
			for _, b := range m.Brokers {
				if b.Fenced {
					t.Errorf("a lost broker is not fenced: %+v", b)
				}
			}
		}
	}
}

// A fenced broker and a lost one are two causes, each with its own kind.
func TestOneBrokerFencedAndOneLost(t *testing.T) {
	topo := fencedTopology(isolated(3))
	topo.Topics = append(topo.Topics, source.Topic{Name: "u", MinISR: 1, Partitions: []source.Partition{
		{ID: 0, Leader: 1, Replicas: brk(1, 4), ISR: brk(1)},
	}})
	topo.Sort()
	issues := Issues(Input{Topology: topo})
	if f := byKind(issues, KindBrokerFenced); f == nil || f.Subject != "3" || f.Severity != Warn {
		t.Errorf("fenced: %+v", f)
	}
	if l := byKind(issues, KindBrokerLost); l == nil || l.Subject != "4" || l.Severity != Severe {
		t.Errorf("lost: %+v", l)
	}
}

// Two fenced brokers of one machine are two problems, not a lost machine.
func TestFencedBrokersOfOneMachineAreNotAMachineLost(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1, Host: "h1", Rack: "a"}},
		Fenced: []source.Fenced{{ID: 2, Host: "h2", Port: 9092, Since: 5}, {ID: 3, Host: "h2", Port: 9093, Since: 7}}}
	topo.Topics = []source.Topic{{Name: "t", MinISR: 1, Partitions: []source.Partition{
		{ID: 0, Leader: 1, Replicas: brk(1, 2, 3), ISR: brk(1)},
	}}}
	topo.Sort()
	issues := Issues(Input{Topology: topo})
	var ids []string
	for _, i := range issues {
		if i.Kind == KindBrokerFenced {
			ids = append(ids, i.ID)
		}
	}
	if !slices.Equal(ids, []string{"broker_fenced:2", "broker_fenced:3"}) {
		t.Errorf("fenced problems: %v", ids)
	}
	if byKind(issues, KindMachineLost) != nil || byKind(issues, KindBrokerLost) != nil {
		t.Errorf("lost raised: %+v", issues)
	}
}

// A fenced broker that holds nothing is still told, and the ones the listing holds are not fenced.
func TestAFencedBrokerWithoutReplicasIsTold(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1}, {ID: 2}}, Fenced: []source.Fenced{isolated(3), isolated(2)}}
	topo.Sort()
	issues := Issues(Input{Topology: topo})
	if f := byKind(issues, KindBrokerFenced); f == nil || f.ID != "broker_fenced:3" || f.Total != 0 {
		t.Errorf("fenced: %+v", f)
	}
	for _, i := range issues {
		if i.ID == "broker_fenced:2" {
			t.Errorf("a listed broker is fenced: %+v", i)
		}
	}
}

// An offline partition never leaves its topic green, whichever cause is kept for it: a fenced broker colors no topic by
// itself, but the partition it leaves without a leader does.
func TestAnOfflinePartitionColorsItsTopicWhateverTheCause(t *testing.T) {
	cases := map[string]struct {
		replicas []int32
		fenced   []source.Fenced
	}{
		"fenced then lost": {brk(3, 4), []source.Fenced{isolated(3)}},
		"all fenced":       {brk(3, 5), []source.Fenced{isolated(3), isolated(5)}},
	}
	for name, c := range cases {
		topo := &source.Topology{Brokers: []source.Broker{{ID: 1, Rack: "a"}}, Fenced: c.fenced}
		topo.Topics = []source.Topic{{Name: "t", MinISR: 1, Partitions: []source.Partition{{ID: 0, Leader: -1, Replicas: c.replicas, ISR: []int32{}}}}}
		topo.Sort()
		in := Input{Topology: topo}
		if lv := LevelsOf(in, Issues(in), nil); lv.Topics["t"].State != LevelBad {
			t.Errorf("%s: topic t is %+v", name, lv.Topics["t"])
		}
	}
}
