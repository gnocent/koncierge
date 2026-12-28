package source

import "testing"

// Two directories on one disk count once; a directory that is not read makes the sums a floor, said not whole.
func TestDiskBytes(t *testing.T) {
	topo := &Topology{LogDirs: []LogDir{
		{Broker: 1, Dir: "/a", Total: 1000, Usable: 400},
		{Broker: 1, Dir: "/b", Total: 1000, Usable: 400}, // same disk as /a
		{Broker: 2, Dir: "/a", Total: 1000, Usable: 500},
		{Broker: 2, Dir: "/b", Total: -1, Usable: -1, Offline: true},
		{Broker: 3, Dir: "/a", Total: 1000, Usable: 500},
		{Broker: 3, Dir: "/b", Total: 2000, Usable: 1000},
	}}
	if u, tot, whole := topo.DiskBytes(1); u != 600 || tot != 1000 || !whole {
		t.Errorf("one disk: %d of %d whole=%v, want 600 of 1000", u, tot, whole)
	}
	if u, tot, whole := topo.DiskBytes(2); u != 500 || tot != 1000 || whole {
		t.Errorf("a directory offline: %d of %d whole=%v, want a floor of 500 of 1000", u, tot, whole)
	}
	if u, tot, whole := topo.DiskBytes(3); u != 1500 || tot != 3000 || !whole {
		t.Errorf("two disks: %d of %d whole=%v, want 1500 of 3000", u, tot, whole)
	}
	if _, _, whole := topo.DiskBytes(9); whole {
		t.Error("a broker with no directory read is not whole")
	}
}

// Two disks of one model, as full as each other, are two disks: what each has used does not hold the replicas of both. On one
// disk it does. Two that hold next to nothing are two.
func TestSameDiskReadsWhatEachDirectoryHolds(t *testing.T) {
	const tib = int64(1) << 40
	dirs := []LogDir{{Broker: 1, Dir: "/a", Total: 10 * tib, Usable: 5 * tib}, {Broker: 1, Dir: "/b", Total: 10 * tib, Usable: 5*tib + 1<<30}}
	with := func(a, b int64) *Topology {
		return &Topology{LogDirs: dirs, ReplicaSizes: []ReplicaSize{{Topic: "t", Broker: 1, Dir: "/a", Size: a}, {Topic: "t", Partition: 1, Broker: 1, Dir: "/b", Size: b}}}
	}
	for _, c := range []struct {
		name  string
		a, b  int64
		total int64
	}{
		{"two disks, half full each", 5 * tib, 5 * tib, 20 * tib},
		{"one disk that both fill by half", 3 * tib, 2 * tib, 10 * tib},
		{"one disk, one directory empty", 5 * tib, 0, 10 * tib},
		{"two disks that hold next to nothing", 1 << 20, 1 << 20, 20 * tib},
		{"two disks with a reserve larger than what they hold", 101 << 30, 100 << 30, 20 * tib},
	} {
		if _, total, whole := with(c.a, c.b).DiskBytes(1); total != c.total || !whole {
			t.Errorf("%s: %d TiB, want %d", c.name, total/tib, c.total/tib)
		}
	}
	// Nearly empty: on one disk the free space is one, whatever each holds; on two it differs by what they hold.
	near := func(freeB int64) int64 {
		topo := with(3<<30, 1<<30)
		topo.LogDirs = []LogDir{{Broker: 1, Dir: "/a", Total: 10 * tib, Usable: 9 * tib}, {Broker: 1, Dir: "/b", Total: 10 * tib, Usable: freeB}}
		_, total, _ := topo.DiskBytes(1)
		return total / tib
	}
	if one, two := near(9*tib), near(9*tib+2<<30); one != 10 || two != 20 {
		t.Errorf("nearly empty: one disk %d TiB, two disks %d", one, two)
	}
}
