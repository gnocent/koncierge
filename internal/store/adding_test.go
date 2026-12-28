package store

import "testing"

func TestCountsAddingIsNotAMissingCopy(t *testing.T) {
	cs := &cstate{topics: map[string]*topicIV{"a": {parts: map[int32]*partIV{
		0: {leader: 1, replicas: []int32{4, 1, 2}, isr: []int32{1, 2}, adding: []int32{4}},
		1: {leader: 1, replicas: []int32{4, 1, 2}, isr: []int32{4, 1}, adding: []int32{4}},
	}}}}
	if got := cs.counts().UnderReplicated; got != 1 {
		t.Errorf("under replicated: %d, want 1", got)
	}
}
