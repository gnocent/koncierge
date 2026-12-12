package source

import "testing"

func offsetsTopology(leaders ...int32) *Topology {
	t := &Topology{Brokers: []Broker{{ID: 1}, {ID: 2}}}
	tp := Topic{Name: OffsetsTopic}
	for i, l := range leaders {
		tp.Partitions = append(tp.Partitions, Partition{ID: int32(i), Leader: l})
	}
	t.Topics = []Topic{tp}
	return t
}

func TestOffsetsPartition(t *testing.T) {
	if got := OffsetsPartition("billing", 50); got != JavaAbsHash("billing")%50 {
		t.Errorf("partition: %d", got)
	}
	if OffsetsPartition("billing", 0) != -1 {
		t.Error("no partitions")
	}
	if JavaAbsHash("polygenelubricants") != 0 { // Integer.MIN_VALUE
		t.Error("minimum value")
	}
	// A pair of UTF-16 units (a character above U+FFFF) counts for two, as in Java: "a" + U+1F600.
	want := int32(97)*31*31 + int32(0xD83D)*31 + int32(0xDE00)
	if got := JavaAbsHash("a\U0001F600"); got != want {
		t.Errorf("units: %d, want %d", got, want)
	}
}

func TestGroupUnread(t *testing.T) {
	const g = "billing"
	n := 4
	idx := int(OffsetsPartition(g, n))
	for name, tc := range map[string]struct {
		leader int32
		want   bool
	}{"alive": {1, false}, "no leader": {-1, true}, "absent broker": {9, true}} {
		leaders := []int32{1, 2, 1, 2}
		leaders[idx] = tc.leader
		topo := offsetsTopology(leaders...)
		if got := topo.GroupUnread(g); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
		// The other groups are judged by their own partition.
		other := "x"
		for OffsetsPartition(other, n) == int32(idx) {
			other += "x"
		}
		if topo.GroupUnread(other) {
			t.Errorf("%s: another group is unread", name)
		}
	}
	topo := offsetsTopology(1, 2, 1, 2)
	topo.GroupsIncomplete = true
	if !topo.GroupUnread(g) {
		t.Error("incomplete reading")
	}
	if (&Topology{}).GroupUnread(g) {
		t.Error("topic absent: nothing is guessed")
	}
}
