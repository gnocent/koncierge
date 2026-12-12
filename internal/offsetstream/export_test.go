package offsetstream

import (
	"sort"
	"time"
)

// Snapshot is the state of the stream and of every group, at one instant. Only the
// tests take one: the caller reads a group at a time.
type Snapshot struct {
	Status Status
	// Groups, sorted by name. The slices they hold (members, rebalances) are not
	// to be changed.
	Groups []GroupInfo
}

// Snapshot copies the state of the stream and of every group, sorted by name.
func (s *Stream) Snapshot() Snapshot { return s.st.snapshot(s.clock.Now()) }

func (st *state) snapshot(now time.Time) Snapshot {
	st.mu.RLock()
	defer st.mu.RUnlock()
	names := make([]string, 0, len(st.groups))
	for n := range st.groups {
		names = append(names, n)
	}
	sort.Strings(names)
	room := make([]uint32, st.window*len(names))
	snap := Snapshot{Status: st.status(now), Groups: make([]GroupInfo, len(names))}
	for i, n := range names {
		snap.Groups[i] = st.info(st.groups[n], now.UnixMilli(), room[i*st.window:(i+1)*st.window:(i+1)*st.window])
	}
	return snap
}
