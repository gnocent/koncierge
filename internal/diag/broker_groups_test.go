package diag

import (
	"testing"

	"koncierge/internal/source"
)

func bgTopo() *source.Topology {
	t := &source.Topology{Brokers: []source.Broker{{ID: 1}, {ID: 2}, {ID: 3}}}
	t.Topics = []source.Topic{{Name: "t", Partitions: []source.Partition{
		{ID: 0, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1, 2}},
		{ID: 1, Leader: 2, Replicas: []int32{2, 1}, ISR: []int32{2, 1}},
		{ID: 2, Leader: -1, Replicas: []int32{1, 2}},
	}}}
	t.Groups = []source.Group{{Name: "g", Coordinator: 3}, {Name: "h", Coordinator: 1}}
	return t
}

func bgOffsets(commits map[string]map[string]map[int32]int64) *source.OffsetsSample {
	return &source.OffsetsSample{Commits: commits}
}

func TestBrokerGroupsLeadersCoordinatorsAndLag(t *testing.T) {
	o := bgOffsets(map[string]map[string]map[int32]int64{"g": {"t": {0: 5, 1: 5, 2: 5}}, "h": {"t": {0: 1}}})
	lag := func(g, tp string, p int32) (int64, bool) {
		switch {
		case g == "g" && p == 0:
			return 40, true
		case g == "g" && p == 1:
			return -3, true // a position beyond the end: counts 0
		}
		return 7, true
	}
	got := BrokerGroups(bgTopo(), o, lag)
	b1 := got[1]
	if len(b1) != 2 || b1[0].Group != "g" || b1[0].Lag != 40 || b1[0].Partitions != 1 || b1[0].Coordinator || !b1[0].LagKnown {
		t.Fatalf("broker 1: %+v", b1)
	}
	if b1[1].Group != "h" || !b1[1].Coordinator || b1[1].Lag != 7 {
		t.Fatalf("broker 1, h: %+v", b1[1])
	}
	// Broker 2 leads partition 1 only; broker 3 coordinates g and reads nothing here.
	if b2 := got[2]; len(b2) != 1 || b2[0].Lag != 0 || b2[0].Partitions != 1 {
		t.Fatalf("broker 2: %+v", b2)
	}
	if b3 := got[3]; len(b3) != 1 || b3[0].Group != "g" || !b3[0].Coordinator || b3[0].Partitions != 0 {
		t.Fatalf("broker 3: %+v", b3)
	}
}

func TestBrokerGroupsUnknownLagAndMissingReading(t *testing.T) {
	o := bgOffsets(map[string]map[string]map[int32]int64{"g": {"t": {0: 5}}})
	got := BrokerGroups(bgTopo(), o, func(string, string, int32) (int64, bool) { return 0, false })
	if g := got[1][1]; g.Group != "g" || g.LagKnown || g.Lag != 0 || g.Partitions != 1 {
		t.Fatalf("unknown lag: %+v", g)
	}
	none := BrokerGroups(bgTopo(), nil, nil)
	if len(none[1]) != 1 || !none[1][0].Coordinator || none[1][0].LagKnown || len(none[2]) != 0 {
		t.Fatalf("no reading: %+v", none)
	}
}

func TestBrokerGroupsOnePassForTwelveBrokers(t *testing.T) {
	tp := &source.Topology{}
	parts := make([]source.Partition, 0, 12)
	for i := range 12 {
		tp.Brokers = append(tp.Brokers, source.Broker{ID: int32(i + 1)})
		parts = append(parts, source.Partition{ID: int32(i), Leader: int32(i + 1), Replicas: []int32{int32(i + 1)}, ISR: []int32{int32(i + 1)}})
	}
	tp.Topics = []source.Topic{{Name: "t", Partitions: parts}}
	c := map[int32]int64{}
	for i := range 12 {
		c[int32(i)] = 1
	}
	got := BrokerGroups(tp, bgOffsets(map[string]map[string]map[int32]int64{"g": {"t": c}}), func(string, string, int32) (int64, bool) { return 2, true })
	if len(got) != 12 {
		t.Fatalf("%d brokers", len(got))
	}
	for id, gs := range got {
		if len(gs) != 1 || gs[0].Lag != 2 || gs[0].Leaders != 1 {
			t.Fatalf("broker %d: %+v", id, gs)
		}
	}
}
