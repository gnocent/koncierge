package source

import "testing"

// A replica being added is not a missing copy, in the ISR or not; an old one missing during a move is.
func TestCopiesAdding(t *testing.T) {
	topo := Topology{Topics: []Topic{{Name: "a", Partitions: []Partition{
		{ID: 0, Leader: 1, Replicas: []int32{4, 1, 2}, ISR: []int32{1, 2}, Adding: []int32{4}},
		{ID: 1, Leader: 1, Replicas: []int32{4, 1, 2}, ISR: []int32{4, 1}, Adding: []int32{4}},
	}}}}
	if in, of := topo.Topics[0].Partitions[1].Copies(); in != 1 || of != 2 {
		t.Errorf("copies: %d of %d, want 1 of 2", in, of)
	}
	if got := topo.Counts().UnderReplicated; got != 1 {
		t.Errorf("under replicated: %d, want 1", got)
	}
}
