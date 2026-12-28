package clusters

import (
	"sync"

	"koncierge/internal/source"
)

// topoMemoKept bounds the answers of the topology that a cluster keeps for its latest reading (one per set of filters).
const topoMemoKept = 16

// topoMemo keeps the answers of the topology of the consumers, by set of filters, for the reading of the topology and of the offsets
// that they were made from: at the scale of the preset large they cost seconds (the groups of a cluster are all read), and the screen
// asks again at each pace of the collection. A new reading drops them all.
type topoMemo struct {
	mu      sync.Mutex
	topo    *source.Topology
	offAt   int64
	entries map[string]any
	// building holds one lock per key, held while its answer is being made (once).
	building map[string]*sync.Mutex
}

// once gives the answer kept under key, or builds it: whoever asks while it is being built waits for it instead of
// building it again. mu is never held during the build, and an error is not kept.
func (m *topoMemo) once(key string, topo *source.Topology, offAt int64, build func() (any, error)) (any, error) {
	m.mu.Lock()
	lock := m.building[key]
	if lock == nil {
		if m.building == nil {
			m.building = map[string]*sync.Mutex{}
		}
		lock = &sync.Mutex{}
		m.building[key] = lock
	}
	m.mu.Unlock()
	lock.Lock()
	defer lock.Unlock()
	if v, ok := m.get(key, topo, offAt); ok {
		return v, nil
	}
	v, err := build()
	if err == nil {
		m.put(key, topo, offAt, v)
	}
	return v, err
}

func (m *topoMemo) get(key string, topo *source.Topology, offAt int64) (any, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.topo != topo || m.offAt != offAt {
		return nil, false
	}
	v, ok := m.entries[key]
	return v, ok
}

// drop forgets the answers: what Koncierge itself says of the objects (a mark, the teams) changed under the same reading.
func (m *topoMemo) drop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	clear(m.entries)
}

func (m *topoMemo) put(key string, topo *source.Topology, offAt int64, v any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.topo != topo || m.offAt != offAt || m.entries == nil {
		m.topo, m.offAt, m.entries = topo, offAt, map[string]any{}
	}
	if len(m.entries) >= topoMemoKept {
		clear(m.entries)
	}
	m.entries[key] = v
}
