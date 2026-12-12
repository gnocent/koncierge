package clusters

import (
	"context"
	"strings"
	"sync"

	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/source"
)

// The last read of a topic (TPL-6): the last instant a group moved its position on it, read in the series
// group_commit (one point in five minutes over 15 days, keyed "group|topic"), the date of the first point that
// shows a rise, like the last write. A fall of the sum (a group put back) is not a read, and a share group,
// which has no position, has no series. No series for the topic: no group read it in the data.

// lastRead is the answer for one topic, At in ms. Open says that no rise is in the data (the read is older
// than 15 days) and Gone that the group that read last no longer exists. None is a topic that no group ever
// read, as far as the data go. The zero value is unknown.
type lastRead struct {
	At   int64
	Open bool
	Gone bool
	None bool
}

// pairRead is one group of a topic: its series mark, and whether the group is still there.
type pairRead struct {
	gone bool
	mark *writeMark
}

// resolveRead dates the last read of a topic from the pairs that the data hold for it.
func resolveRead(pairs []pairRead) lastRead {
	if len(pairs) == 0 {
		return lastRead{None: true}
	}
	var best lastRead
	open, covered := int64(0), false
	for _, p := range pairs {
		if p.mark == nil {
			continue
		}
		at := p.mark.change * 1000
		switch {
		case p.mark.change > 0 && (at > best.At || (at == best.At && best.Gone && !p.gone)):
			best = lastRead{At: at, Gone: p.gone}
		case p.mark.covered() && p.mark.change == 0 && (!covered || p.mark.first < open):
			open, covered = p.mark.first, true
		}
	}
	switch {
	case best.At > 0:
		return best
	case covered:
		return lastRead{At: open * 1000, Open: true}
	}
	return lastRead{}
}

// readMemo holds the marks of the pairs group|topic, extended from what the readings added since.
type readMemo struct {
	mu    sync.Mutex
	at    int64
	pairs map[string]*writeMark
}

// scanReads reads the series of the commits up to to (seconds) from from, into pairs.
func (c *Cluster) scanReads(ctx context.Context, from, to int64, pairs map[string]*writeMark) error {
	var cur *writeMark
	var last string
	return c.coll.EachBlock(ctx, collector.KindGroupCommit, collector.StepAgg, from, to, func(key string, b series.Block) {
		if cur == nil || key != last {
			if cur = pairs[key]; cur == nil {
				cur = &writeMark{}
				pairs[key] = cur
			}
			last = key
		}
		for i, v := range b.Vals {
			if t := b.Start + int64(i)*int64(b.Step); v != series.Missing && t >= from && t <= to {
				cur.add(t, v)
			}
		}
	})
}

// topicReads dates the last read of every topic of a topology, by name, as of to (seconds). The latest
// reading (live) extends the marks held; a past date reads the series up to it and keeps nothing.
func (c *Cluster) topicReads(ctx context.Context, topo *source.Topology, to int64, live bool) (map[string]lastRead, error) {
	groups := make(map[string]bool, len(topo.Groups))
	for _, g := range topo.Groups {
		groups[g.Name] = true
	}
	build := func(pairs map[string]*writeMark) map[string]lastRead {
		by := make(map[string][]pairRead, len(topo.Topics))
		for key, m := range pairs {
			// A group ID may hold "|", a topic name cannot: the last one splits.
			if i := strings.LastIndexByte(key, '|'); i >= 0 {
				by[key[i+1:]] = append(by[key[i+1:]], pairRead{gone: !groups[key[:i]], mark: m})
			}
		}
		out := make(map[string]lastRead, len(topo.Topics))
		for i := range topo.Topics {
			out[topo.Topics[i].Name] = resolveRead(by[topo.Topics[i].Name])
		}
		return out
	}
	window := int64(c.Cfg.Retention.Aggregates.Seconds())
	if !live {
		pairs := map[string]*writeMark{}
		if err := c.scanReads(ctx, to-window, to, pairs); err != nil {
			return nil, err
		}
		return build(pairs), nil
	}
	cm := &c.cols
	cm.mu.Lock()
	defer cm.mu.Unlock()
	if cm.reads != nil && cm.readsTopo == topo && cm.readsTo == to {
		return cm.reads, nil
	}
	m := &c.reads
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pairs == nil || to-m.at > writeKept {
		m.pairs = map[string]*writeMark{}
		if err := c.scanReads(ctx, to-window, to, m.pairs); err != nil {
			m.pairs = nil
			return nil, err
		}
	} else if to > m.at {
		if err := c.scanReads(ctx, m.at-int64(collector.StepAgg), to, m.pairs); err != nil {
			m.pairs = nil
			return nil, err
		}
	}
	m.at = max(m.at, to)
	// The pairs of a topic that is gone are dropped; those of a group that is gone stay, they date its last read.
	known := make(map[string]struct{}, len(topo.Topics))
	for i := range topo.Topics {
		known[topo.Topics[i].Name] = struct{}{}
	}
	for key := range m.pairs {
		if i := strings.LastIndexByte(key, '|'); i < 0 {
			delete(m.pairs, key)
		} else if _, ok := known[key[i+1:]]; !ok {
			delete(m.pairs, key)
		}
	}
	cm.reads, cm.readsTopo, cm.readsTo = build(m.pairs), topo, to
	return cm.reads, nil
}
