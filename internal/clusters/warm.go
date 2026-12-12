package clusters

import (
	"context"
	"sync"
	"time"
)

// The series that the list of the topics and the problem producer_silent read, a day of the starts,
// three hours of the ends, a week and more of the totals of the topics, take seconds to read at
// 100,000 partitions. Read one after the other, they made the first call after the start of the
// server wait for the sum; warm reads them together, once the first reading of the offsets is
// there and again when a memo has run out of time, and a call that comes while a warming is under
// way waits for it instead of reading the same series itself.

// warmMemo is the warming in flight, if any: closed when it has ended.
type warmMemo struct {
	mu   sync.Mutex
	done chan struct{}
}

// warm fills the memos of the series of the view (live, with its offsets) that are empty or out of
// date: what the diagnosis reads (warmInput) and the purge rates, which only the list of the topics
// reads. The memos hold their own locks: whoever asks for one while it is being read waits for its
// result. A series that cannot be read is left to the caller, which meets the error and says it.
func (c *Cluster) warm(ctx context.Context, v *view) {
	c.warmInput(ctx, v)
	if off := v.Snapshot.Offsets; v.Live && c.coll != nil && off != nil && v.Topology != nil {
		c.purgeRates(ctx, v.Topology, off.At/1000)
		c.messageRates(ctx, off.At/1000) // the volume of the brokers and the placement stand on them
		c.usualPassNow()                 // in the background: the first list does not find it empty
	}
}

// warmPurge reads the purge rates in the background, out of the call that asks for the diagnosis:
// the day of the starts takes seconds at 100,000 partitions, and only the list of the topics reads
// them (it waits for the memo, which is locked while it is read). One reading at a time; none when
// the cluster is not open, or after it was closed.
func (c *Cluster) warmPurge(v *view) {
	off := v.Snapshot.Offsets
	if !v.Live || c.coll == nil || off == nil || v.Topology == nil || c.bgCtx == nil || c.bgCtx.Err() != nil {
		return
	}
	if !c.purgeWarming.CompareAndSwap(false, true) {
		return
	}
	if !c.background(func() {
		defer c.purgeWarming.Store(false)
		c.purgeRates(c.bgCtx, v.Topology, off.At/1000)
	}) {
		c.purgeWarming.Store(false)
	}
}

// warmInput is warm for what the diagnosis needs: the last writes and, with the detector on, the
// rates of the topics. A call that comes while it is under way waits for it.
func (c *Cluster) warmInput(ctx context.Context, v *view) {
	off := v.Snapshot.Offsets
	if !v.Live || c.coll == nil || off == nil || v.Topology == nil {
		return
	}
	m := &c.warming
	m.mu.Lock()
	if m.done != nil {
		wait := m.done
		m.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
		}
		return
	}
	done := make(chan struct{})
	m.done = done
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.done = nil
		m.mu.Unlock()
		close(done)
	}()

	to := off.At / 1000
	var wg sync.WaitGroup
	run := func(f func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f()
		}()
	}
	run(func() { c.topicWrites(ctx, v.Topology, off) })
	run(func() { c.topicReads(ctx, v.Topology, to, true) })
	if c.producerSilent().Enabled() {
		run(func() { c.silentRates(ctx, to) })
	}
	wg.Wait()
}

// warmFirst warms the memos of a cluster as soon as its first reading of the offsets is there,
// out of the collection: it waits for it, a second at a time, then warms once.
func (r *Registry) warmFirst(ctx context.Context, c *Cluster) {
	for {
		if snap := c.coll.Latest(); snap.Topology != nil && snap.Offsets != nil {
			c.warm(ctx, &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap})
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-r.clk.After(time.Second):
		}
	}
}
