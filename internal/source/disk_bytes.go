package source

import (
	"runtime"
	"slices"
	"sync"
	"weak"
)

// sameDiskShare is how far apart the free space of two directories may be, as a share of their total, to be taken for one disk:
// two disks of the same model have the same total and nearly never the same free space.
const sameDiskShare = 0.001

// sameDiskNoise is what two directories may hold more than each other without telling anything: what is written between the reading
// of the one and of the other.
const sameDiskNoise = 16 << 20

// dirKey is a log directory of a broker.
type dirKey struct {
	broker int32
	dir    string
}

// dirsKey is the identity of the sizes of the replicas of one reading; it does not keep the reading alive.
type dirsKey struct {
	first weak.Pointer[ReplicaSize]
	n     int
}

// dirsHeld keeps what the replicas of each directory weigh, by reading (dirsKey -> map[dirKey]int64): it walks every replica.
// An entry goes away with its topology.
var dirsHeld sync.Map

// heldByDir gives the bytes of the replicas of each directory, for the brokers that have several (ReplicaSize.Dir).
func (t *Topology) heldByDir() map[dirKey]int64 {
	if len(t.ReplicaSizes) == 0 {
		return nil
	}
	k := dirsKey{weak.Make(&t.ReplicaSizes[0]), len(t.ReplicaSizes)}
	if m, ok := dirsHeld.Load(k); ok {
		return m.(map[dirKey]int64)
	}
	m := map[dirKey]int64{}
	for i := range t.ReplicaSizes {
		if r := &t.ReplicaSizes[i]; r.Dir != "" {
			m[dirKey{r.Broker, r.Dir}] += r.Size
		}
	}
	if _, loaded := dirsHeld.LoadOrStore(k, m); !loaded {
		runtime.AddCleanup(t, func(k dirsKey) { dirsHeld.Delete(k) }, k)
	}
	return m
}

// SameDisk says whether two directories of a broker are on one disk: the same total, a free space equal to 0.1 % of the total near
// (the total alone would take two disks of one model for one), and, when what they hold is known, a used space that holds both:
// two disks of one model as full as each other hold each its own replicas. Their free spaces also differ by what they hold on two
// disks and not on one. Nearly empty with nothing to go by, they are two disks. A directory whose figures are not read is on no disk.
func (t *Topology) SameDisk(a, b LogDir) bool {
	if a.Broker != b.Broker || !a.read() || !b.read() || a.Total != b.Total {
		return false
	}
	near, apart := sameDiskShare*float64(a.Total), float64(max(a.Usable-b.Usable, b.Usable-a.Usable))
	if apart > near {
		return false
	}
	held := t.heldByDir()
	x, okX := held[dirKey{a.Broker, a.Dir}]
	y, okY := held[dirKey{b.Broker, b.Dir}]
	if !okX && !okY {
		return true // what they hold is not known (a past date): the free space decides
	}
	if x+y > a.Total-max(a.Usable, b.Usable)+int64(near) {
		return false
	}
	if diff := max(x-y, y-x); diff > sameDiskNoise {
		return 2*apart < float64(diff)
	}
	return float64(x+y) > near
}

// read says that the figures of the directory were read.
func (d LogDir) read() bool { return d.Total > 0 && d.Usable >= 0 && !d.Offline && d.Err == "" }

// DiskBytes is what the log directories of a broker hold and can hold, the one reading of the occupation of a broker: two
// directories on one disk count once (SameDisk). whole is false as soon as a directory of the broker is not read (offline,
// refused, no figure) or when none is: the sums are then a floor, and no point should be kept of them.
func (t *Topology) DiskBytes(broker int32) (used, total int64, whole bool) {
	var seen []LogDir
	whole = true
	for _, d := range t.LogDirs {
		if d.Broker != broker {
			continue
		}
		if !d.read() {
			whole = false
			continue
		}
		if slices.ContainsFunc(seen, func(x LogDir) bool { return t.SameDisk(x, d) }) {
			continue
		}
		seen = append(seen, d)
		used, total = used+d.Total-d.Usable, total+d.Total
	}
	return used, total, whole && len(seen) > 0
}
