package clusters

import "testing"

func TestPartitionSizeZeroIsRead(t *testing.T) {
	sizes := map[int32]int64{0: 0}
	if got := partitionSize(sizes, 0); got == nil || *got != 0 {
		t.Errorf("read, empty: %v", got)
	}
	if got := partitionSize(sizes, 1); got != nil {
		t.Errorf("not read: %d", *got)
	}
}
