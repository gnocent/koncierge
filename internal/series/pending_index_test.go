package series

import (
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"
)

// closedBuffer is a buffer of n keys whose slice of a day has just closed: n blocks wait to be written.
func closedBuffer(n int) (*Buffer, int64) {
	b := NewBuffer(300, 86400)
	day := int64(1793000000) / 86400 * 86400
	for i := range n {
		key := fmt.Sprintf("t%d/%d", i%100, i)
		b.Add(key, day+86100, int64(i))
		b.Add(key, day+86400+60, int64(i))
	}
	return b, day
}

// perCall is the time of one Pending of three keys, the index being built already.
func perCall(b *Buffer, keys []string) time.Duration {
	b.Pending(keys)
	const calls = 2000
	start := time.Now()
	for range calls {
		b.Pending(keys)
	}
	return time.Since(start) / calls
}

// A reader that asks for a few keys (the partitions of a topic, 2 x topics + 1 times per group) does not
// pay for the blocks of the other keys: at a change of hour there are 100,000.
func TestBufferPendingCostsWhatIsAskedNotWhatIsHeld(t *testing.T) {
	small, large := 1000, 100000
	if testing.Short() {
		large = 20000
	}
	few, _ := closedBuffer(small)
	big, _ := closedBuffer(large)
	keys := []string{"t1/1", "t2/2", "absent"} // present in both: i%100 is the topic, i the partition
	a, b := perCall(few, keys), perCall(big, keys)
	if got := big.Pending(keys); len(got) != 2 {
		t.Fatalf("pending: %v", got)
	}
	if b > 10*a+20*time.Microsecond {
		t.Errorf("%d blocks held: %v a call, against %v with %d: the cost follows what is held", large, b, a, small)
	}
}

// pendingOf is what Pending must give, from the walk through everything pending.
func pendingOf(b *Buffer, keys []string) map[string][]Block {
	var out map[string][]Block
	for _, p := range b.PendingUnder("") {
		for _, k := range keys {
			if p.Key == k {
				if out == nil {
					out = map[string][]Block{}
				}
				out[k] = append(out[k], p.Block)
			}
		}
	}
	return out
}

// Pending keeps giving what is pending, oldest first (those being written, then those finished), through
// every change of the buffer, the index being asked in between.
func TestBufferPendingFollowsEveryChange(t *testing.T) {
	b := NewBuffer(300, 86400)
	day := int64(1793000000) / 86400 * 86400
	keys := []string{"a", "b", "c"}
	check := func(step string) {
		t.Helper()
		if got, want := b.Pending(keys), pendingOf(b, keys); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: Pending %v, want %v", step, got, want)
		}
	}
	check("empty")
	for _, k := range keys {
		b.Add(k, day+86100, 1)
	}
	check("nothing closed")
	for _, k := range []string{"a", "b"} {
		b.Add(k, day+86400+60, 2)
	}
	check("two closed")
	taken := b.Finished()
	check("taken")
	b.Hold(taken)
	check("held")
	b.Add("b", day+2*86400+60, 3)
	b.Add("c", day+86400+60, 3)
	check("one more closed while held")
	if n := len(b.Pending(keys)["b"]); n != 2 {
		t.Fatalf("b: %d pending, want the held one then the closed since", n)
	}
	b.Release()
	check("released")
	b.Restore(taken)
	check("restored")
	b.Finished()
	check("finished again")
}

// Readers come together under a read lock: the index they build is theirs to share (run with -race).
func TestBufferPendingReadersShareTheIndex(t *testing.T) {
	b, _ := closedBuffer(500)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 50 {
				if got := b.Pending([]string{"t1/1", "t2/2"}); len(got) != 2 {
					t.Errorf("pending: %v", got)
				}
			}
		}()
	}
	wg.Wait()
}
