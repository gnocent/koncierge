package series

import "testing"

// A slot of AddHighest keeps its highest measure; the next slot starts from its own.
func TestBufferAddHighest(t *testing.T) {
	b := NewBuffer(300, 86400)
	for _, m := range []struct{ t, v int64 }{{0, 10}, {60, 40}, {120, 5}, {299, 0}} {
		b.AddHighest("k", m.t, m.v)
	}
	if at, v, ok := b.Last("k"); !ok || at != 0 || v != 40 {
		t.Errorf("first slot: %d %d %v", at, v, ok)
	}
	b.AddHighest("k", 300, 7)
	b.AddHighest("k", 100, 99) // older than the last slot
	blk, ok := b.Get("k")
	if !ok || len(blk.Vals) != 2 || blk.Vals[0] != 40 || blk.Vals[1] != 7 {
		t.Errorf("block: %+v", blk)
	}
}
