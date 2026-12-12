package collector

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// A NewestAsker source reads the largest timestamp of partitions, and the position of its message, by topic (ListOffsets
// at -3): the partitions that did not answer are absent (one the broker refused with TOPIC_AUTHORIZATION_FAILED comes with Denied), and a cluster that does not know the request answers
// kafkaclient.ErrNewestUnsupported. The collector asks in the background, a slice at a time, and never when a page opens.
type NewestAsker interface {
	NewestOf(ctx context.Context, parts map[string][]int32) (map[string]map[int32]kafkaclient.Newest, error)
}

const (
	newestEvery  = time.Minute    // one slice per minute
	newestSlice  = 200            // partitions asked at a slice
	newestFuture = 50             // partitions with a message in the future, among them, at most
	newestAgain  = 24 * time.Hour // before it, a partition is read again only if its message has gone or it was recreated
	futureEvery  = time.Hour      // a partition with a message in the future is read again at this pace
	failFirst    = time.Minute    // the wait after a first failure, doubled each time
	failLast     = time.Hour      // and its bound
)

type newestKey = store.NewestKey

// newestState is what the collector knows of the largest timestamps, and the backoff of the partitions that failed.
type newestState struct {
	mu          sync.RWMutex
	rows        map[newestKey]store.NewestStamp
	fails       map[newestKey]newestFail
	denied      map[newestKey]bool // partitions the broker refused at the last reading, cleared by the first one that succeeds
	unsupported bool               // a broker was found too old at the last slice: asked again at the next one, the cluster may have been upgraded
	ver         uint64             // counts the changes of rows and denied (under mu): what the memos below are made for
	ahead       atomic.Int64       // the advance that makes a date a future one (ns); 0: the default
	put         func(context.Context, []store.NewestStamp, []store.NewestKey) error

	memo sync.Mutex // the two memos below: made once for a state of the rows (and of the offsets), read by every call
	tour struct {
		offs        *source.OffsetsSample
		ver         uint64
		read, total int
	}
	future struct {
		ver  uint64
		made bool
		list []store.NewestStamp
	}
}

type newestFail struct {
	next  time.Time
	delay time.Duration
}

// readNewest picks up the stamps of the last run.
func (c *Cluster) readNewest(ctx context.Context) {
	c.newest.put = c.hist.PutNewestStamps
	rows, err := c.hist.NewestStamps(ctx)
	if err != nil {
		c.log.Warn("newest timestamps not read", "err", err)
		return
	}
	c.newest.rows = make(map[newestKey]store.NewestStamp, len(rows))
	for _, r := range rows {
		c.newest.rows[newestKey{Topic: r.Topic, Partition: r.Partition}] = r
	}
	c.newest.ver++
}

// NewestStamp gives the last reading of the largest timestamp of a partition: false when it was not read yet.
func (c *Cluster) NewestStamp(topic string, partition int32) (store.NewestStamp, bool) {
	c.newest.mu.RLock()
	defer c.newest.mu.RUnlock()
	s, ok := c.newest.rows[newestKey{Topic: topic, Partition: partition}]
	return s, ok
}

// SetFutureAhead poses alerts.future_timestamp.ahead: the advance from the reading beyond which a message is in the future.
func (c *Cluster) SetFutureAhead(a time.Duration) { c.newest.ahead.Store(int64(a)) }

// FutureAhead is the advance in force: an hour (the default of Kafka 4.0) while none is posed.
func (c *Cluster) FutureAhead() time.Duration {
	if a := c.newest.ahead.Load(); a > 0 {
		return time.Duration(a)
	}
	return time.Hour
}

// NewestDenied says whether the broker refused the last reading of a partition (TOPIC_AUTHORIZATION_FAILED): a fact of that
// answer, not its cause.
func (c *Cluster) NewestDenied(topic string, partition int32) bool {
	c.newest.mu.RLock()
	defer c.newest.mu.RUnlock()
	return c.newest.denied[newestKey{Topic: topic, Partition: partition}]
}

// NewestReadable says whether the source can read the largest timestamps at all: false without a NewestAsker and once a
// broker was found too old, so that nothing waits for a reading that will not come.
func (c *Cluster) NewestReadable() bool {
	if _, ok := c.src.(NewestAsker); !ok {
		return false
	}
	c.newest.mu.RLock()
	defer c.newest.mu.RUnlock()
	return !c.newest.unsupported
}

// NewestTour says how far the first reading goes: the partitions read out of those of the last offsets, and the time left
// at one slice per minute (ms).
func (c *Cluster) NewestTour() (read, total int, etaMs int64) {
	offs := c.Latest().Offsets
	if offs == nil {
		return 0, 0, 0
	}
	c.newest.mu.RLock()
	ver := c.newest.ver
	c.newest.mu.RUnlock()
	c.newest.memo.Lock()
	defer c.newest.memo.Unlock()
	if m := &c.newest.tour; m.offs != offs || m.ver != ver {
		// Counted once for a reading of the offsets and a state of the stamps, not at each call.
		m.read, m.total = 0, 0
		c.newest.mu.RLock()
		m.ver = c.newest.ver
		for topic, ps := range offs.End {
			for p := range ps {
				m.total++
				k := newestKey{Topic: topic, Partition: p}
				// A partition the broker refuses has no row, and has answered all the same: the tour does not wait for it.
				if _, ok := c.newest.rows[k]; ok || c.newest.denied[k] {
					m.read++
				}
			}
		}
		c.newest.mu.RUnlock()
		m.offs = offs
	}
	read, total = c.newest.tour.read, c.newest.tour.total
	slices := (total - read + newestSlice - 1) / newestSlice
	return read, total, int64(slices) * newestEvery.Milliseconds()
}

// NewestAhead gives the stamps read whose message is dated after the reading that found it: the only ones that can be in the
// future, whatever the advance that makes a date a future one. The slice is made once for a state of the stamps and shared:
// read only.
func (c *Cluster) NewestAhead() []store.NewestStamp {
	c.newest.mu.RLock()
	ver := c.newest.ver
	c.newest.mu.RUnlock()
	c.newest.memo.Lock()
	defer c.newest.memo.Unlock()
	m := &c.newest.future
	if !m.made || m.ver != ver {
		c.newest.mu.RLock()
		m.ver, m.made, m.list = c.newest.ver, true, nil
		for _, r := range c.newest.rows {
			if r.At >= 0 && r.At > r.ReadAt {
				m.list = append(m.list, r)
			}
		}
		c.newest.mu.RUnlock()
	}
	return m.list
}

// newestLoop reads a slice a minute, from the first offsets reading on.
func (c *Cluster) newestLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.clk.After(newestEvery):
		}
		c.guard(ctx, c.CollectNewest)
	}
}

type newestCand struct {
	key   newestKey
	class int // 0 never read, 1 a message in the future, 2 the end moved or the message gone
	at    int64
}

// pickNewest chooses the partitions of one slice among those of the offsets, in this order: never read; a message in the
// future, read again every hour, 50 at most; the end moved for a reading older than 24 h, or the message gone (the start
// went past its position) or a partition that was empty and is not. A partition that failed waits for its date. Within a
// class, the oldest reading first.
func pickNewest(ahead time.Duration, now time.Time, offs *source.OffsetsSample, rows map[newestKey]store.NewestStamp, fails map[newestKey]newestFail) []newestCand {
	var all []newestCand
	ms := now.UnixMilli()
	for topic, ends := range offs.End {
		for p, end := range ends {
			k := newestKey{Topic: topic, Partition: p}
			if f, ok := fails[k]; ok && now.Before(f.next) {
				continue
			}
			r, ok := rows[k]
			class := -1
			switch {
			case !ok:
				class = 0
			case r.Offset >= 0 && offs.Start[topic][p] > r.Offset:
				class = 2 // the message is gone, whatever its date was: read again at once, out of the hourly pace of the futures
			case r.At-r.ReadAt > ahead.Milliseconds():
				if ms-r.ReadAt >= futureEvery.Milliseconds() {
					class = 1
				}
			case r.End != end && ms-r.ReadAt >= newestAgain.Milliseconds(),
				r.At < 0 && end > r.End:
				class = 2
			}
			if class >= 0 {
				all = append(all, newestCand{k, class, r.ReadAt})
			}
		}
	}
	slices.SortFunc(all, func(a, b newestCand) int {
		return cmp.Or(cmp.Compare(a.class, b.class), cmp.Compare(a.at, b.at), cmp.Compare(a.key.Topic, b.key.Topic), cmp.Compare(a.key.Partition, b.key.Partition))
	})
	var out []newestCand
	future := 0
	for _, a := range all {
		if len(out) == newestSlice {
			break
		}
		if a.class == 1 {
			if future == newestFuture {
				continue
			}
			future++
		}
		out = append(out, a)
	}
	return out
}

// CollectNewest reads one slice of the largest timestamps (see NewestAsker). It reads nothing while the cluster is slowed
// down, not answering, read incompletely or changed, and keeps nothing if the id of the cluster is not the one of the
// history once it has read.
func (c *Cluster) CollectNewest(ctx context.Context) {
	asker, ok := c.src.(NewestAsker)
	if !ok {
		return
	}
	c.newest.mu.RLock()
	c.newest.mu.RUnlock()
	gen, changed := c.begin()
	if changed {
		return
	}
	if t, ok := c.src.(Throttled); ok && t.Throttled() > 0 {
		return
	}
	snap := c.Latest()
	c.mu.RLock()
	steady := c.health.LastTopologyOK && c.health.LastOffsetsOK && c.health.ReadingIncomplete == nil
	c.mu.RUnlock()
	if !steady || snap.Topology == nil || snap.Offsets == nil {
		return
	}
	offs, now := snap.Offsets, c.clk.Now()
	// What is gone: a topic that the complete list of topics no longer holds, a partition whose end went under the one
	// of its reading (the topic was made again).
	// A topic made again whose end has already passed the old one is not seen here: the stamp keeps no topic id (a column
	// would be a migration), so only the end that went back, or the start that passed the message, tells it. The stamp is
	// then read again at the latest after 24 h (the end moved).
	topics := map[string]bool{}
	for _, t := range snap.Topology.Topics {
		topics[t.Name] = true
	}
	var gone []newestKey
	c.newest.mu.RLock()
	rows := make(map[newestKey]store.NewestStamp, len(c.newest.rows))
	for k, r := range c.newest.rows {
		if end, ok := offs.End[k.Topic][k.Partition]; !topics[k.Topic] || (ok && end < r.End) {
			gone = append(gone, k)
			continue
		}
		rows[k] = r
	}
	c.newest.mu.RUnlock()
	picked := pickNewest(c.FutureAhead(), now, offs, rows, c.newest.fails)
	if len(picked) == 0 && len(gone) == 0 {
		return
	}
	parts := map[string][]int32{}
	for _, p := range picked {
		parts[p.key.Topic] = append(parts[p.key.Topic], p.key.Partition)
	}
	var got map[string]map[int32]kafkaclient.Newest
	if len(parts) > 0 {
		rctx, cancel := context.WithTimeout(ctx, offsetsBudget)
		var err error
		got, err = asker.NewestOf(rctx, parts)
		cancel()
		if errors.Is(err, kafkaclient.ErrNewestUnsupported) {
			c.newest.mu.Lock()
			c.newest.unsupported = true
			c.newest.mu.Unlock()
			c.log.Debug("largest timestamps not read: a broker does not know ListOffsets version 7")
			return
		}
		if err != nil {
			c.log.Debug("largest timestamps not read", "err", err)
			got = nil
		} else {
			c.newest.mu.Lock()
			c.newest.unsupported = false
			c.newest.mu.Unlock()
		}
	}
	if ok, _ := c.admit(ctx, gen); !ok {
		return
	}
	var put []store.NewestStamp
	c.newest.mu.Lock()
	c.newest.ver++
	for _, k := range gone {
		delete(c.newest.rows, k)
		delete(c.newest.fails, k)
		delete(c.newest.denied, k)
	}
	if c.newest.fails == nil {
		c.newest.fails = map[newestKey]newestFail{}
	}
	for _, p := range picked {
		n, ok := got[p.key.Topic][p.key.Partition]
		if ok && n.Denied {
			if c.newest.denied == nil {
				c.newest.denied = map[newestKey]bool{}
			}
			c.newest.denied[p.key] = true
			ok = false
		} else {
			delete(c.newest.denied, p.key)
		}
		if !ok {
			f := c.newest.fails[p.key]
			f.delay = min(max(failFirst, 2*f.delay), failLast)
			f.next = now.Add(f.delay)
			c.newest.fails[p.key] = f
			continue
		}
		delete(c.newest.fails, p.key)
		s := store.NewestStamp{Topic: p.key.Topic, Partition: p.key.Partition, At: n.At, Offset: n.Offset, End: offs.End[p.key.Topic][p.key.Partition], ReadAt: now.UnixMilli()}
		if c.newest.rows == nil {
			c.newest.rows = map[newestKey]store.NewestStamp{}
		}
		c.newest.rows[p.key] = s
		put = append(put, s)
	}
	write := c.newest.put
	c.newest.mu.Unlock() // the readers do not wait for the transaction
	if write != nil && (len(put) > 0 || len(gone) > 0) {
		if err := write(ctx, put, gone); err != nil {
			c.log.Warn("largest timestamps not written", "err", err)
		}
	}
}
