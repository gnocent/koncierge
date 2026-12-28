package clusters

import (
	"slices"
	"testing"
)

// A partition with no known end is not 0 message: the estimate is left out and the partition is named.
func TestEstimateWithAnUnknownEndSaysNoTotal(t *testing.T) {
	one := int32(2)
	for _, mode := range []string{modeLast, modeDate, modeAround, modeOffset} {
		in := costIn(mode)
		in.UntilMS = 60_000
		if mode == modeAround || mode == modeOffset {
			in.Partition = &one
		}
		delete(in.End, 2)
		e := estimateRead(in)
		if e.Messages != nil || e.Bytes != nil || !slices.Equal(e.UnknownPartitions, []int32{2}) {
			t.Errorf("%s: %+v", mode, e)
		}
		if mode != modeDate && e.Kept != nil {
			t.Errorf("%s: kept %d", mode, *e.Kept)
		}
	}
}
