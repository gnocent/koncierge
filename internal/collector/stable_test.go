package collector

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// lsoSource is the source of proofRig that also tells the last stable offset of the partitions of clickstream, as the
// test sets it (what a transaction left open holds back), and notes which partitions it was asked.
type lsoSource struct {
	*proofSource
	stable map[int32]int64
	err    error
	asked  map[int32]bool
}

func (s *lsoSource) StableOffsetsOf(_ context.Context, parts map[string][]int32) (map[string]map[int32]int64, error) {
	if s.err != nil {
		return nil, s.err
	}
	out := map[string]map[int32]int64{}
	for topic, ps := range parts {
		out[topic] = map[int32]int64{}
		for _, p := range ps {
			s.asked[p] = true
			if v, ok := s.stable[p]; ok {
				out[topic][p] = v
			}
		}
	}
	return out, nil
}

// stuckBehind plays what TestAPartitionThatHoldsAnOldMessageIsStalledAfterTheWindow plays, five messages that wait on
// the partition 0 while the others are read, with the source of the last stable offset set by set; it returns the
// partitions told stalled at the end of the seven minutes, and those that the source was asked.
func stuckBehind(t *testing.T, set func(s *lsoSource)) (stalled []int32, asked []int32) {
	t.Helper()
	p := newProofRig(t)
	src := &lsoSource{proofSource: p.src, stable: map[int32]int64{}, asked: map[int32]bool{}}
	set(src)
	p.coll.SetSource(src)
	p.src.ends[0], p.src.commits[0] = 1500, 1495
	p.advanced(0)
	for range 4 * 7 {
		for _, part := range []int32{1, 2} {
			p.src.ends[part] += 10
			p.src.commits[part] = p.src.ends[part]
			p.advanced(part)
		}
		stalled = stalledParts(p.tick())
	}
	for part := range src.asked {
		asked = append(asked, part)
	}
	slices.Sort(asked)
	return stalled, asked
}

// A group that stands at the last stable offset of a partition has read all it can: the messages that wait beyond it
// are held by a transaction left open (a producer of Flink that has not committed), which no consumer of the group
// can read. It is not stalled, however long it waits; only the partition that stands still is asked.
func TestAGroupAtTheLastStableOffsetBehindAnOpenTransactionIsNotStalled(t *testing.T) {
	stalled, asked := stuckBehind(t, func(s *lsoSource) { s.stable[0] = 1495 })
	if len(stalled) != 0 {
		t.Errorf("stalled %v behind an open transaction", stalled)
	}
	if !slices.Equal(asked, []int32{0}) {
		t.Errorf("the last stable offset was asked of %v, of the partition that stands still alone", asked)
	}
}

// A group whose position is below the last stable offset has messages it could read and does not: it is stalled, as
// before; so is one whose last stable offset could not be read.
func TestAGroupBelowTheLastStableOffsetIsStalledAsBefore(t *testing.T) {
	stalled, _ := stuckBehind(t, func(s *lsoSource) { s.stable[0] = 1500 })
	if !slices.Equal(stalled, []int32{0}) {
		t.Errorf("stalled %v below the last stable offset, want [0]", stalled)
	}
	stalled, _ = stuckBehind(t, func(s *lsoSource) { s.err = errors.New("broker 2: request timed out") })
	if !slices.Equal(stalled, []int32{0}) {
		t.Errorf("stalled %v when the offset is not read, want [0]", stalled)
	}
}

// A client that commits the offset after the last message it read (franz-go, librdkafka) stops before the marker that
// closes the last transaction, one offset below the last stable offset that a transaction left open after it holds
// back: it has read all it can, as the lag of one message of the end is not a proof either (laggingOf). Two offsets
// below it, there is a message that it could read.
func TestAGroupOneOffsetBelowTheLastStableOffsetHasReadAllItCan(t *testing.T) {
	stalled, _ := stuckBehind(t, func(s *lsoSource) { s.stable[0] = 1496 })
	if len(stalled) != 0 {
		t.Errorf("stalled %v one offset below the last stable offset (the marker of a transaction)", stalled)
	}
	stalled, _ = stuckBehind(t, func(s *lsoSource) { s.stable[0] = 1497 })
	if !slices.Equal(stalled, []int32{0}) {
		t.Errorf("stalled %v two offsets below the last stable offset, want [0]", stalled)
	}
}
