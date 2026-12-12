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
