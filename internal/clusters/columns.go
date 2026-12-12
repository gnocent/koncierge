package clusters

import (
	"context"
	"sync"

	"koncierge/internal/source"
)

// columnsMemo holds what the list of the topics draws from a reading, made once for it: the dates
// of the last writes (topicWrites) and the mean sizes. They are the same for every call that
// follows the same reading, and at 100,000 partitions each costs a good part of a second to make
// again (the keys of the partitions are spelled, the series marks looked up). Read only once made.
type columnsMemo struct {
	mu sync.Mutex

	writesOff  *source.OffsetsSample
	writesTopo *source.Topology
	writes     map[string]lastWrite

	readsTopo *source.Topology
	readsTo   int64
	reads     map[string]lastRead

	meansOff  *source.OffsetsSample
	meansTopo *source.Topology
	means     map[string]int64

	// pastReads: the last reads at the dates already asked (a view at a past date reads 15 days of commits for each of them).
	pastMu    sync.Mutex
	pastReads []pastRead
}

type pastRead struct {
	topoAt, to int64
	reads      map[string]lastRead
}

const pastReadsKept = 4

// topicReadsAt is topicReads for a view: the latest reading goes its way, a past date is made once and kept (the last few dates),
// for the reads of a date do not change and each costs the series of 15 days. Nothing here holds the lock of the latest reading.
func (c *Cluster) topicReadsAt(ctx context.Context, topo *source.Topology, to int64, live bool) (map[string]lastRead, error) {
	if live {
		return c.topicReads(ctx, topo, to, true)
	}
	m := &c.cols
	m.pastMu.Lock()
	defer m.pastMu.Unlock()
	for _, p := range m.pastReads {
		if p.topoAt == topo.At && p.to == to {
			return p.reads, nil
		}
	}
	reads, err := c.topicReads(ctx, topo, to, false)
	if err != nil {
		return nil, err
	}
	m.pastReads = append(m.pastReads, pastRead{topo.At, to, reads})
	if len(m.pastReads) > pastReadsKept {
		m.pastReads = m.pastReads[1:]
	}
	return reads, nil
}

// topicMeans is meanSizes, made once for a reading. The map is shared: read only.
func (c *Cluster) topicMeans(topo *source.Topology, off *source.OffsetsSample) map[string]int64 {
	m := &c.cols
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.means == nil || m.meansTopo != topo || m.meansOff != off {
		m.means, m.meansTopo, m.meansOff = meanSizes(topo, off), topo, off
	}
	return m.means
}
