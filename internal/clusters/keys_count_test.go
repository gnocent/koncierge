package clusters

import (
	"math"
	"testing"
)

func shareNear(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func feed(k *keyCount, p int32, window int64, keys ...string) {
	k.Window(p, window)
	for _, s := range keys {
		var key []byte
		if s != "" {
			key = []byte(s)
		}
		k.Add(p, key)
	}
}

// Partitions of unequal weight: a key that fills a light partition weighs little; a key on two partitions adds its parts.
func TestKeysCountWeighsThePartitionsByTheirWindow(t *testing.T) {
	k := newKeyCount()
	feed(k, 0, 900, "a", "a", "a", "a", "b")
	feed(k, 1, 100, "c", "c", "c", "c", "a")
	r := k.Result(2)
	if len(r.Keys) != 2 || string(r.Keys[0].Key) != "a" || !shareNear(r.Keys[0].Share, 0.8*0.9+0.2*0.1) {
		t.Fatalf("%+v", r.Keys)
	}
	if string(r.Keys[1].Key) != "b" || !shareNear(r.Keys[1].Share, 0.2*0.9) || r.Keys[1].OnlyOn == nil || *r.Keys[1].OnlyOn != 0 {
		t.Errorf("b: %+v", r.Keys[1])
	}
	if r.Keys[0].OnlyOn != nil || r.RestKeys != 1 || !shareNear(r.RestShare, 0.8*0.1) || r.Distinct != 3 || r.Messages != 10 {
		t.Errorf("rest %+v", r)
	}
	if r.Keys[0].Size != 1 || len(r.Keys[0].Partitions) != 2 {
		t.Errorf("a: %+v", r.Keys[0])
	}
}

// A partition that was cut counts for what was read, and is said; one not read is outside the total, and said; a partition without
// message or window weighs nothing.
func TestKeysCountCountsCutAndLeavesOutUnreadPartitions(t *testing.T) {
	k := newKeyCount()
	feed(k, 0, 10, "a", "", "a")
	feed(k, 1, 1000, "z", "z")
	k.Cut(1)
	k.Window(2, 50)
	k.Unread(2)
	k.Window(3, 0)
	r := k.Result(10)
	if len(r.Keys) != 2 || string(r.Keys[0].Key) != "z" || !shareNear(r.Keys[0].Share, 1000.0/1010) || string(r.Keys[1].Key) != "a" || !shareNear(r.Keys[1].Share, 2.0/3*10/1010) || r.NullKeys != 1 || r.Messages != 5 {
		t.Fatalf("%+v", r)
	}
	if len(r.Cut) != 1 || r.Cut[0] != 1 || len(r.Unread) != 1 || r.Unread[0] != 2 || len(r.Counted) != 2 {
		t.Errorf("outside: %+v", r)
	}
	k2 := newKeyCount()
	k2.Window(0, 5)
	k2.Cut(0) // cut before anything was read: nothing to count
	if r := k2.Result(10); len(r.Counted) != 0 || len(r.Cut) != 1 {
		t.Errorf("cut without a message: %+v", r)
	}
}

// The table is bounded: a distinct key that does not fit is refused, one already in the table still counts.
func TestKeysCountTableIsBounded(t *testing.T) {
	k := newKeyCount()
	k.Window(0, 1)
	k.Add(0, []byte("a"))
	k.table = maxKeyTable - len("b") - keyCost + 1
	if k.Add(0, []byte("b")) {
		t.Error("a key past the bound was taken")
	}
	if !k.Add(0, []byte("a")) || k.parts[0].counts["a"] != 2 || k.parts[0].read != 2 {
		t.Errorf("%+v", k.parts[0])
	}
}
