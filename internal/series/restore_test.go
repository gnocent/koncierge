package series

import (
	"fmt"
	"testing"
)

func TestRestoreAfterAFailedWrite(t *testing.T) {
	b := NewBuffer(15, 3600)
	b.Add("a", 0, 1)
	b.Add("b", 0, 1)
	b.Add("a", 3600, 2) // closes the first slice of a
	taken := append(b.Finished(), b.Dirty()...)
	if len(taken) != 3 {
		t.Fatalf("took %d blocks", len(taken))
	}
	if n := b.Restore(taken); n != 0 {
		t.Fatalf("dropped %d", n)
	}
	if got := b.Finished(); len(got) != 1 || got[0].Key != "a" || got[0].Start != 0 {
		t.Errorf("closed blocks: %+v", got)
	}
	if got := b.Dirty(); len(got) != 2 {
		t.Errorf("blocks in progress: %+v", got)
	}
}

// A block taken in progress and closed before its write failed: the closed one
// is newer, and PutSeries keeps no order between two versions of a block.
func TestRestoreKeepsTheNewerBlock(t *testing.T) {
	b := NewBuffer(15, 3600)
	b.Add("k", 0, 1)
	stale := b.Dirty()
	b.Add("k", 15, 2)
	b.Add("k", 3600, 3)
	b.Restore(stale)
	got := b.Finished()
	if len(got) != 1 {
		t.Fatalf("%d blocks", len(got))
	}
	blk, err := Decode(got[0].Data)
	if err != nil {
		t.Fatal(err)
	}
	if n := blk.Present(); n != 2 {
		t.Errorf("%d measures, the block restored won", n)
	}
}

func TestRestoreIsBounded(t *testing.T) {
	b := NewBuffer(15, 3600)
	const size = 1 << 20
	var blocks []Keyed
	for i := range maxFinished/size + 10 {
		blocks = append(blocks, Keyed{Key: fmt.Sprint("k", i), Start: int64(i), Data: make([]byte, size)})
	}
	if n := b.Restore(blocks); n != 10 {
		t.Errorf("dropped %d", n)
	}
	got := b.Finished()
	if last := got[len(got)-1].Key; last != blocks[len(blocks)-1].Key {
		t.Errorf("the newest went: %s", last)
	}
	if got[0].Key != blocks[10].Key {
		t.Errorf("the oldest stayed: %s", got[0].Key)
	}
}
