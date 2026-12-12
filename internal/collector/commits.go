package collector

import (
	"context"
	"time"

	"koncierge/internal/offsetstream"
)

// The commits that the stream of __consumer_offsets reads are counted by slice of 30 s for each group
// and kept like the other series: a point per slice for the retention of the coarse series (30 s, retention.coarse,
// 72 h by default, so that the bands of 6 and 24 hours are drawn at 30 s), then the mean of each five minutes for
// that of the aggregates (retention.aggregates). A value is a number of commits in a slice of 30 s, in
// thousandths like the metrics of the agents (MetricScale): the mean of five minutes is not a whole number.
//
// The count of a slice is the difference between what the stream had read of the group at its two ends,
// taken on the boundaries of the clock (every 30 s, on a multiple of 30 s). A slice that was not read has no
// point, which is not a zero: the stream was not live at one of its ends, or it is not the reading that began
// the slice (it was opened again, or it reported a loss of data), or Koncierge was not running. A group whose
// commits are those of the captures has no series, as its page says.
const (
	// KindGroupCommits is keyed by the name of the group.
	KindGroupCommits = "group_commits"
	// StepCommits is the length of a slice, and the step of the series of 30 s, in seconds.
	StepCommits int32 = 30
)

// commitTrack is what the boundaries remember of the one before: the reading it took and what it was a
// reading of. It is guarded by commitsMu.
type commitTrack struct {
	at      int64 // the boundary, in Unix seconds; 0 when there is no reference
	started time.Time
	gaps    uint64
	errors  uint64
	// total is what the stream had read of each group it follows, 0 for a group of the capture that it does not hold.
	total map[string]uint64
}

// commitLoop takes the boundary of the clock every 30 s. It runs where a stream may be read.
func (c *Cluster) commitLoop(ctx context.Context) {
	step := int64(StepCommits)
	for {
		now := c.clk.Now()
		next := time.Unix((now.Unix()/step+1)*step, 0)
		select {
		case <-ctx.Done():
			return
		case <-c.clk.After(next.Sub(now)):
			c.guard(ctx, c.CollectCommits)
		}
	}
}

// CollectCommits takes the boundary of the clock that has just passed: what the stream has read of each group
// of the latest capture, and the count of the slice that ends there when the one before was taken from the same
// reading. Called twice for one boundary, it takes it once.
func (c *Cluster) CollectCommits(ctx context.Context) {
	step := int64(StepCommits)
	t := c.clk.Now().Unix() / step * step
	gen, changed := c.begin() // before anything is read: see admit
	c.commitsMu.Lock()
	prev := c.commitTrack
	c.commitsMu.Unlock()
	if t == prev.at {
		return
	}
	if changed { // the stream reads the other cluster now: no slice of it is counted
		c.startCommitsOver(gen)
		return
	}
	s, topo := c.OffsetStream(), c.Latest().Topology
	var st offsetstream.Status
	if s != nil {
		st = s.Status()
	}
	if s == nil || topo == nil || st.State != offsetstream.Live {
		c.startCommitsOver(gen)
		return
	}
	// The slice that ends here counts if the one before was read by the same stream, which neither lost
	// data nor failed since.
	counted := prev.total != nil && prev.at == t-step && prev.started.Equal(st.StartedAt) && prev.gaps == st.Gaps && prev.errors == st.Errors
	total := make(map[string]uint64, len(topo.Groups))
	counts := map[string]uint64{}
	lastCommit := map[string]int64{} // the time of the last commit read, for the last activity (lastactivity.go)
	for _, g := range topo.Groups {
		gi, held := s.Group(g.Name)
		if held && gi.CommitsUntracked || !held && st.Dropped.Groups > 0 {
			continue // its commits are those of the captures
		}
		if held && !gi.LastCommit.IsZero() {
			lastCommit[g.Name] = gi.LastCommit.UnixMilli()
		}
		n := gi.CommitsTotal
		total[g.Name] = n
		if !counted {
			continue
		}
		before, known := prev.total[g.Name]
		switch {
		case !known && n > 0:
			continue // it began to be read inside the slice, and the commits read before it are not its own
		case n < before:
			before = 0 // the stream forgot the group and holds it again
		}
		counts[g.Name] = n - before
	}
	// What the stream has read is kept (as the reference of the next boundary, and as the count of the slice) once the
	// id, read after it, is the one the history keeps: the stream reads whatever answers at the address.
	if ok, _ := c.admit(ctx, gen); !ok {
		c.startCommitsOver(gen)
		return
	}
	c.commitsMu.Lock()
	defer c.commitsMu.Unlock()
	if !c.genIs(gen) || c.commitTrack.at != prev.at { // a transition, or another call for a boundary, came meanwhile
		return
	}
	c.noteStreamCommits(lastCommit)
	c.commitTrack = commitTrack{at: t, started: st.StartedAt, gaps: st.Gaps, errors: st.Errors, total: total}
	if counted {
		c.putCommits(t-step, counts)
	}
}

// startCommitsOver forgets the reference of the boundaries, unless a transition did meanwhile (gen is the count of them
// when the boundary began).
func (c *Cluster) startCommitsOver(gen uint64) {
	c.commitsMu.Lock()
	defer c.commitsMu.Unlock()
	if c.genIs(gen) {
		c.commitTrack = commitTrack{}
	}
}

// putCommits adds the counts of the slice that began at slice to the series of 30 s and to the mean of the five
// minutes it is in.
func (c *Cluster) putCommits(slice int64, counts map[string]uint64) {
	c.bufMu.Lock()
	defer c.bufMu.Unlock()
	slot := slice / int64(StepAgg)
	for group, n := range counts {
		c.gc30.Add(group, slice, int64(n)*MetricScale)
		m := c.commitMeans[group]
		if m == nil || m.slot != slot {
			m = &slotMean{slot: slot}
			c.commitMeans[group] = m
		}
		m.sum += float64(n)
		m.n++
		c.gc300.Add(group, slice, scaled(m.sum/float64(m.n)))
	}
	// The mean of a slot that is over is of no use: a group that goes on starts a new one, and one that stopped leaves nothing.
	for group, m := range c.commitMeans {
		if m.slot < slot {
			delete(c.commitMeans, group)
		}
	}
}
