package collector

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The pace of the reading of the versions of the brokers: every hour, and every minute while the cluster is mixed or an operation
// of version upgrade is active (the next version is then being installed, broker after broker).
const (
	ReleasesEvery = time.Hour
	ReleasesFast  = time.Minute
)

// ReleaseStore is what the collector asks of the store to keep the versions of the brokers.
type ReleaseStore interface {
	AddRelease(ctx context.Context, r store.BrokerRelease) error
	CompleteRelease(ctx context.Context, cluster string, broker int32, line, patch, source string) error
	LastReleases(ctx context.Context, cluster string) (map[int32]store.BrokerRelease, error)
	LiveOperations(ctx context.Context, cluster string) ([]store.Operation, error)
}

// SetReleaseStore gives the collector the store of the versions, before it runs: without one, they are not read.
func (c *Cluster) SetReleaseStore(st ReleaseStore) { c.relStore = st }

// releaseState is what the collection keeps of the versions between two readings.
type releaseState struct {
	mu      sync.Mutex
	last    map[int32]store.BrokerRelease // nil: not loaded from the store yet
	back    map[int32]int64               // the brokers that came back, with the date of their return, to read again
	readAt  time.Time                     // the last reading, zero when none
	mixed   bool                          // two lines or two patches known in the last reading
	upgrade bool                          // an operation of version upgrade is active, as the last cycle saw it
}

// releasesDue says whether the versions are to be read at this moment: never read, a broker that came back, the cluster mixed or an
// upgrade active (every minute), else every hour.
func (c *Cluster) releasesDue(now time.Time) bool {
	s := &c.rel
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.readAt.IsZero(), len(s.back) > 0:
		return true
	case s.mixed || s.upgrade:
		return now.Sub(s.readAt) >= ReleasesFast
	}
	return now.Sub(s.readAt) >= ReleasesEvery
}

// noteReturns keeps the date of the brokers that the capture says came back (broker_joined, broker_restarted): they are read again at
// the next cycle, and their new version dates from the return, never from the reading. The date is the one the details give when the
// log did not date the event exactly, else the end of the window of the event.
func (c *Cluster) noteReturns(evs []store.Event) {
	for _, e := range evs {
		if e.Type != store.EvBrokerJoined && e.Type != store.EvBrokerRestarted {
			continue
		}
		id, err := strconv.ParseInt(e.Subject, 10, 32)
		if err != nil {
			continue
		}
		at := e.TsHi
		var d struct {
			At int64 `json:"at"`
		}
		if json.Unmarshal(e.Details, &d) == nil && d.At > 0 {
			at = d.At
		}
		c.rel.mu.Lock()
		if c.rel.back == nil {
			c.rel.back = map[int32]int64{}
		}
		if old, ok := c.rel.back[int32(id)]; !ok || at < old {
			c.rel.back[int32(id)] = at
		}
		c.rel.mu.Unlock()
	}
}

// CollectReleases reads the version of each broker of the last topology and writes what changed. The protocol gives the line; the agent,
// when it says the patch, completes it; an agent that contradicts the protocol loses (the protocol is what the broker runs). A broker
// that does not answer keeps the last version known: an absence does not erase it.
func (c *Cluster) CollectReleases(ctx context.Context) {
	if c.relStore == nil {
		return
	}
	rr, ok := source.ReleasesOf(c.src)
	topo := c.Latest().Topology
	if !ok || topo == nil {
		return
	}
	gen, changed := c.begin()
	if changed {
		return
	}
	s := &c.rel
	if err := c.loadReleases(ctx); err != nil {
		c.log.Debug("releases", "err", err)
		return
	}
	ids := make([]int32, 0, len(topo.Brokers))
	for _, b := range topo.Brokers {
		ids = append(ids, b.ID)
	}
	got := rr.Releases(ctx, ids)
	if ctx.Err() != nil {
		return
	}
	if ok, _ := c.admit(ctx, gen); !ok {
		return
	}
	now := c.clk.Now()
	s.mu.Lock()
	back := s.back
	s.back = nil
	s.mu.Unlock()
	for _, r := range got {
		if r.Err != nil {
			if d, wait := back[r.Broker]; wait { // not answered yet: read again at the next cycle, with the same date
				s.mu.Lock()
				if s.back == nil {
					s.back = map[int32]int64{}
				}
				s.back[r.Broker] = d
				s.mu.Unlock()
			}
			continue
		}
		at := now.UnixMilli()
		if d, ok := back[r.Broker]; ok {
			at = d
		}
		c.noteRelease(ctx, r, at)
	}
	c.settleReleases(ctx, now)
}

// loadReleases reads the last rows of the store once.
func (c *Cluster) loadReleases(ctx context.Context) error {
	s := &c.rel
	s.mu.Lock()
	loaded := s.last != nil
	s.mu.Unlock()
	if loaded {
		return nil
	}
	last, err := c.relStore.LastReleases(ctx, c.cfg.ID)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.last = last
	s.mu.Unlock()
	return nil
}

// lineOf is the line of a patch: "3.9.1" is "3.9".
func lineOf(patch string) string {
	parts := strings.Split(patch, ".")
	if len(parts) < 2 {
		return ""
	}
	return parts[0] + "." + parts[1]
}

// noteRelease merges the reading of a broker with the agent and writes what it changes, from the date at.
func (c *Cluster) noteRelease(ctx context.Context, r source.Release, at int64) {
	s := &c.rel
	line, patch, src := r.Line, c.agentPatch(r.Broker), r.Source
	switch {
	case patch != "" && line != "" && lineOf(patch) != line:
		c.log.Info("version of the agent contradicts the protocol, the protocol wins", "broker", r.Broker, "agent", patch, "protocol", line)
		patch = ""
	case patch != "":
		line, src = lineOf(patch), store.ReleaseFromAgent
	}
	if line == "" {
		return // nothing read: the last version stays
	}
	s.mu.Lock()
	prev, had := s.last[r.Broker]
	s.mu.Unlock()
	row := store.BrokerRelease{Cluster: c.cfg.ID, Broker: r.Broker, From: at, Line: line, Patch: patch, Source: src}
	var err error
	switch {
	case !had: // a first reading: no event
		err = c.relStore.AddRelease(ctx, row)
	case prev.Line == "" || (prev.Line == line && (prev.Patch == "" || patch == "" || prev.Patch == patch)):
		if prev.Line == line && prev.Patch == patch && prev.Source == src {
			return
		}
		err = c.relStore.CompleteRelease(ctx, c.cfg.ID, r.Broker, line, patch, src)
		row.From = prev.From
	default: // another line, or another known patch
		if err = c.relStore.AddRelease(ctx, row); err == nil {
			c.tellRelease(ctx, prev, row)
		}
	}
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			c.log.Warn("releases", "broker", r.Broker, "err", err)
		}
		return
	}
	s.mu.Lock()
	s.last[r.Broker] = row
	s.mu.Unlock()
}

// tellRelease writes the event of a version that changed.
func (c *Cluster) tellRelease(ctx context.Context, before, now store.BrokerRelease) {
	d := map[string]any{"line_before": before.Line, "line": now.Line, "at": now.From}
	if before.Patch != "" {
		d["patch_before"] = before.Patch
	}
	if now.Patch != "" {
		d["patch"] = now.Patch
	}
	if _, err := c.hist.RecordEvent(ctx, store.EvBrokerReleaseChanged, store.SevInfo, strconv.Itoa(int(now.Broker)), before.From, d); err != nil {
		c.log.Debug("release event", "err", err)
	}
}

// agentPatch is the patch that the agent of the broker says.
func (c *Cluster) agentPatch(id int32) string {
	a := c.agents
	a.mu.RLock()
	defer a.mu.RUnlock()
	if r := a.brokers[id]; r != nil {
		return r.Version
	}
	return ""
}

// settleReleases says whether the cluster is mixed (two known lines or two known patches) and whether an upgrade is active: they
// set the pace of the next readings.
func (c *Cluster) settleReleases(ctx context.Context, now time.Time) {
	s := &c.rel
	upgrade := false
	if ops, err := c.relStore.LiveOperations(ctx, c.cfg.ID); err == nil {
		for _, o := range ops {
			if o.Kind == store.OperationVersionUpgrade && o.Started > 0 {
				upgrade = true
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var lines, patches []string
	for _, r := range s.last {
		if r.Line != "" && !slices.Contains(lines, r.Line) {
			lines = append(lines, r.Line)
		}
		if r.Patch != "" && !slices.Contains(patches, r.Patch) {
			patches = append(patches, r.Patch)
		}
	}
	s.mixed, s.upgrade, s.readAt = len(lines) > 1 || len(patches) > 1, upgrade, now
}

// startReleasesLoop reads the versions, then looks every ReleasesFast whether they are due, until ctx ends. A loop of its own from the
// first reading on: a broker that is slow to answer holds back none of the others.
func (c *Cluster) startReleasesLoop(ctx context.Context, wg *sync.WaitGroup) {
	wg.Go(func() {
		c.guard(ctx, c.CollectReleases)
		for {
			select {
			case <-ctx.Done():
				return
			case <-c.clk.After(ReleasesFast):
				if c.releasesDue(c.clk.Now()) {
					c.guard(ctx, c.CollectReleases)
				}
			}
		}
	})
}

// Releases gives the last version read of each broker, by broker; empty before the first reading or without a store.
func (c *Cluster) Releases() []store.BrokerRelease {
	c.rel.mu.Lock()
	defer c.rel.mu.Unlock()
	out := make([]store.BrokerRelease, 0, len(c.rel.last))
	for _, id := range slices.Sorted(maps.Keys(c.rel.last)) {
		out = append(out, c.rel.last[id])
	}
	return out
}

// oldestLine is the oldest line of the brokers of a reading, from the versions last read; "" when one of them was not read yet.
func (c *Cluster) oldestLine(topo *source.Topology) string {
	c.rel.mu.Lock()
	defer c.rel.mu.Unlock()
	lines := make([]string, 0, len(topo.Brokers))
	for _, b := range topo.Brokers {
		lines = append(lines, c.rel.last[b.ID].Line)
	}
	return source.OldestLine(lines)
}
