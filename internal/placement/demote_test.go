package placement

import (
	"slices"
	"testing"
)

func demoted(m []Move, topic string, id int32) []int32 {
	for _, x := range m {
		if x.Topic == topic && x.Partition == id {
			return x.To
		}
	}
	return nil
}

func plain(ids ...int32) []Broker {
	var out []Broker
	for _, id := range ids {
		out = append(out, Broker{ID: id, Machine: "m", DiskTotal: -1, DiskUsable: -1})
	}
	return out
}

// Each choice counts for the next: the leaders spread over the replicas instead of piling on the lowest identifier.
func TestDemoteCascadeSpreadsTheLeaders(t *testing.T) {
	c := Cluster{Brokers: plain(1, 2, 3)}
	for i := int32(0); i < 4; i++ {
		c.Partitions = append(c.Partitions, Partition{Topic: "t", ID: i, Replicas: []int32{1, 2, 3}, Leader: 1})
	}
	d := Demote(c, []int32{1}, nil)
	firsts := map[int32]int{}
	for _, m := range d.Moves {
		firsts[m.To[0]]++
		if m.Bytes != 0 || m.To[2] != 1 {
			t.Errorf("a reorder copies nothing and the old first goes last: %+v", m)
		}
	}
	if firsts[2] != 2 || firsts[3] != 2 || len(d.Moves) != 4 {
		t.Errorf("firsts %v", firsts)
	}
}

// A broker that already has the leaders of another demotion is not a target; a second broker away is not either.
func TestDemoteOpenDemotionAndSeveralBrokersAway(t *testing.T) {
	c := Cluster{Brokers: plain(1, 2, 3, 4), Partitions: []Partition{{Topic: "t", ID: 0, Replicas: []int32{1, 2, 3, 4}, Leader: 1}}}
	if got := demoted(Demote(c, []int32{1}, []int32{2}).Moves, "t", 0); !slices.Equal(got, []int32{3, 2, 4, 1}) {
		t.Errorf("held 2: %v", got)
	}
	if got := demoted(Demote(c, []int32{1, 2}, nil).Moves, "t", 0); !slices.Equal(got, []int32{3, 2, 4, 1}) {
		t.Errorf("two away: %v", got)
	}
}

// Left and counted: not in sync, reassigning, nobody else; an election alone when the first is elsewhere already.
func TestDemoteLeavesWhatItCannotTakeAndElectsWhatIsAlreadyFirst(t *testing.T) {
	c := Cluster{Brokers: plain(1, 2, 3), Partitions: []Partition{
		{Topic: "a", ID: 0, Replicas: []int32{1, 2, 3}, Leader: 1, ISR: []int32{1}},
		{Topic: "b", ID: 0, Replicas: []int32{1, 2, 3}, Leader: 1, Moving: true},
		{Topic: "c", ID: 0, Replicas: []int32{1}, Leader: 1},
		{Topic: "d", ID: 0, Replicas: []int32{2, 1, 3}, Leader: 1},
		{Topic: "e", ID: 0, Replicas: []int32{2, 3, 1}, Leader: 2},
		{Topic: "f", ID: 0, Replicas: []int32{1, 2, 3}, Leader: 1, ISR: []int32{1, 3}},
	}}
	d := Demote(c, []int32{1}, nil)
	why := map[string]string{}
	for _, l := range d.Left {
		why[l.Topic] = l.Reason
	}
	if why["a"] != ReasonNotInSync || why["b"] != ReasonReassigning || why["c"] != ReasonNoOther || len(why) != 3 {
		t.Errorf("left %v", why)
	}
	if !slices.Equal(d.Elect, []Ref{{"d", 0}}) {
		t.Errorf("elect %v", d.Elect)
	}
	if got := demoted(d.Moves, "f", 0); !slices.Equal(got, []int32{3, 2, 1}) {
		t.Errorf("the one in sync is taken: %v", got)
	}
	if len(d.Moves) != 1 {
		t.Errorf("moves %v", d.Moves)
	}
}

// Giving back a reorder is not a move: a partition whose rack was broken already (all copies in one rack) comes back
// to its old order, as a real move to that place would stay.
func TestUndoOfAReorderIgnoresTheRuleOfRack(t *testing.T) {
	brokers := []Broker{{ID: 1, Rack: "a", Machine: "m1"}, {ID: 2, Rack: "a", Machine: "m2"}, {ID: 3, Rack: "b", Machine: "m3"}}
	was := []int32{1, 2}
	c := Cluster{Brokers: brokers, Partitions: []Partition{{Topic: "t", ID: 0, Replicas: []int32{2, 1}, Leader: 2}}}
	back, s := Undo(c, []Move{{Topic: "t", Partition: 0, From: was, To: []int32{2, 1}}})
	if len(back) != 1 || !slices.Equal(back[0].To, was) || back[0].Bytes != 0 || s.Rule != 0 {
		t.Errorf("back %+v skipped %+v", back, s)
	}
	// A real move to a place that breaks the rule stays refused.
	c.Partitions[0].Replicas = []int32{3, 1}
	back, s = Undo(c, []Move{{Topic: "t", Partition: 0, From: was, To: []int32{3, 1}}})
	if len(back) != 0 || s.Rule != 1 {
		t.Errorf("a real move is still weighed: %+v %+v", back, s)
	}
}

// An election gives the leader to the first replica: it must be in sync, alive and outside the brokers held. Otherwise the
// replicas are reordered, or the partition is left and counted.
func TestDemoteElectsOnlyAFirstReplicaThatCanLead(t *testing.T) {
	cases := []struct {
		name string
		isr  []int32
		held []int32
		lost bool
	}{
		{"held", nil, []int32{1}, false},
		{"not in sync", []int32{2, 3}, nil, false},
		{"lost", nil, nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := Cluster{Brokers: plain(1, 2, 3), Partitions: []Partition{{Topic: "t", ID: 0, Replicas: []int32{1, 2, 3}, Leader: 2, ISR: tc.isr}}}
			c.Brokers[0].Lost = tc.lost
			d := Demote(c, []int32{2}, tc.held)
			if len(d.Elect) != 0 {
				t.Fatalf("the first replica cannot lead, yet it is elected: %+v", d)
			}
			if to := demoted(d.Moves, "t", 0); len(to) == 0 || to[0] != 3 {
				t.Errorf("the replicas should be reordered with 3 first: %+v", d)
			}
		})
	}
	// No other replica fit: left and counted.
	c := Cluster{Brokers: plain(1, 2), Partitions: []Partition{{Topic: "t", ID: 0, Replicas: []int32{1, 2}, Leader: 2}}}
	if d := Demote(c, []int32{2}, []int32{1}); len(d.Elect)+len(d.Moves) != 0 || len(d.Left) != 1 {
		t.Errorf("%+v", d)
	}
}
