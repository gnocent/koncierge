package clusters

import (
	"context"
	"sync"
	"sync/atomic"

	"koncierge/internal/config"
)

// partKey says which capture and which thresholds a kept answer was made from.
type partKey struct {
	topoAt, offsetsAt int64
	cfg               *config.Partitioning
}

// partMemo keeps, for the capture of the moment (the offsets up to a minute old), what the verdicts of the partitioning share and the answer of the view of the
// cluster: a new reading of the topology or of the offsets, or a change of the thresholds, makes them again. The zero value is ready.
type partMemo struct {
	mu  sync.Mutex
	key partKey
	w   *partWorld
	// base is the world made in full, and ratedAt the reading of the offsets whose rates w holds.
	base    *partWorld
	ratedAt int64
	view    map[string]*partitioningView
	// counts are those of the last summaries made, read without mu, which is held while a world is made.
	counts atomic.Pointer[partCounts]
}

// partCounts counts the topics under and over partitioned of a world, and those that could not be judged, with when
// and on which thresholds.
type partCounts struct {
	under, over, unjudged int
	at                    int64
	cfg                   config.Partitioning
}

// partRefresh is how stale the topology and the offsets of a kept world may grow before it is made again: the verdicts stand on a day's mean and
// on the last two readings, which do not need to follow every cycle of the collection, and a world costs seconds at 100,000
// partitions.
const partRefresh = 60 * 1000

func keyOf(c *Cluster, v *view) partKey {
	k := partKey{topoAt: v.Topology.At, cfg: c.partCfg.Load()}
	if v.Snapshot.Offsets != nil {
		k.offsetsAt = v.Snapshot.Offsets.At
	}
	return k
}

// fresh says whether the world kept for key still serves a view whose key is k.
func (key partKey) fresh(k partKey) bool {
	// Both readings have the same tolerance: a topology read again every few minutes must not make the world again each time.
	return key.cfg == k.cfg && k.topoAt >= key.topoAt && k.topoAt-key.topoAt < partRefresh && k.offsetsAt >= key.offsetsAt && k.offsetsAt-key.offsetsAt < partRefresh
}

// world gives the world of the live view, made once per capture.
func (m *partMemo) world(ctx context.Context, c *Cluster, v *view) *partWorld {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.refreshLocked(ctx, c, v)
	return m.w
}

func (m *partMemo) refreshLocked(ctx context.Context, c *Cluster, v *view) {
	k := keyOf(c, v)
	if m.w != nil && m.key.fresh(k) && k.offsetsAt > m.ratedAt && v.Snapshot.Offsets != nil {
		// The sizes and the placement may be a minute old, the rates are those of the last reading, like the lists.
		m.w, m.ratedAt, m.view = m.base.rated(&v.Snapshot), k.offsetsAt, nil
		return
	}
	if m.w == nil || !m.key.fresh(k) {
		m.key, m.w, m.view = k, c.partitioningWorld(ctx, v), nil
		m.base, m.ratedAt = m.w, k.offsetsAt
		at, cfg := k.topoAt, c.partitioningCfg()
		m.w.counted = func(sums map[string]*topicSplit) {
			n := &partCounts{at: at, cfg: cfg}
			for _, t := range sums {
				switch p := t.Verdict; {
				case p.Verdict == "under":
					n.under++
				case p.Verdict == "over":
					n.over++
				case p.Verdict != "fine" && p.Reason != "not_user":
					n.unjudged++
				}
			}
			m.counts.Store(n)
		}
	}
}

// viewOf gives the answer of the view of the cluster for a key of filters, made once per capture.
func (m *partMemo) viewOf(ctx context.Context, c *Cluster, v *view, filters string, build func(*partWorld) *partitioningView) *partitioningView {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.refreshLocked(ctx, c, v)
	if got := m.view[filters]; got != nil {
		return got
	}
	if m.view == nil || len(m.view) >= 16 {
		m.view = map[string]*partitioningView{}
	}
	got := build(m.w)
	m.view[filters] = got
	return got
}
