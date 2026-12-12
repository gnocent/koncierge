package collector

import (
	"context"
	"maps"
	"time"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The last sign of activity of each topic and group is kept without a limit, as long as the object exists: the series
// that could tell it are gone after their retention, and a topic that nobody has written to for a month is exactly the
// one a person asks about. Three signals only, all drawn from what the collection already reads (no request is added):
//
//   - topic, write: the last reading in which an end offset rose;
//   - group, commit: the last commit read in the stream of __consumer_offsets, else the last reading in which a
//     position changed;
//   - group, member: the last reading of the topology in which the group had at least one member.
//
// Nothing is deduced from before Koncierge watched: the dates are those it observed, and the row "cluster, since" says
// when it began. They are written once an hour, the rows whose date changed, and at a clean stop (flushLastActivity).
const (
	ActivityTopic   = "topic"
	ActivityGroup   = "group"
	ActivityCluster = "cluster"

	ActivityWrite  = "write"
	ActivityCommit = "commit"
	ActivityMember = "member"
	ActivitySince  = "since"
	// ActivityGone dates the first reading that did not list the object (ms): the row that says since when it is gone,
	// kept until it comes back or retention.events has passed (purgeLastActivity).
	ActivityGone = "gone"
)

// actKey is one row of the table of the last activity.
type actKey struct{ kind, name, what string }

var sinceKey = actKey{kind: ActivityCluster, what: ActivitySince}

// noteAct dates a sign of activity, the later date winning. The caller holds bufMu.
func (c *Cluster) noteAct(kind, name, what string, at int64) {
	k := actKey{kind, name, what}
	if at > c.lastAct[k] {
		c.lastAct[k] = at
	}
}

// noteSince dates the beginning of the observation by the first reading that comes, when no run before dated it. The
// caller holds bufMu.
func (c *Cluster) noteSince(at int64) {
	if _, ok := c.lastAct[sinceKey]; !ok {
		c.lastAct[sinceKey] = at
	}
}

// noteMembers dates the groups that have at least one member in the reading of the topology.
func (c *Cluster) noteMembers(t *source.Topology) {
	c.bufMu.Lock()
	defer c.bufMu.Unlock()
	c.noteSince(t.At)
	for i := range t.Groups {
		if g := &t.Groups[i]; len(g.Members) > 0 {
			c.noteAct(ActivityGroup, g.Name, ActivityMember, t.At)
		}
	}
}

// noteStreamCommits dates the commits that the stream read: for each group, the time of its last commit.
func (c *Cluster) noteStreamCommits(last map[string]int64) {
	if len(last) == 0 {
		return
	}
	c.bufMu.Lock()
	defer c.bufMu.Unlock()
	for group, at := range last {
		c.noteAct(ActivityGroup, group, ActivityCommit, at)
	}
}

// readLastActivity picks up the rows of the last run.
func (c *Cluster) readLastActivity(ctx context.Context) {
	rows, err := c.hist.LastActivity(ctx)
	if err != nil {
		c.log.Warn("last activity not read", "err", err)
		return
	}
	c.bufMu.Lock()
	for _, r := range rows {
		c.lastAct[actKey{r.Kind, r.Name, r.What}] = r.At
	}
	c.lastActSaved = maps.Clone(c.lastAct)
	c.bufMu.Unlock()
}

// flushLastActivity writes the rows whose date changed since the last write, when due (once an hour, and at a stop) or
// when the last write is older than an hour; with nothing changed it writes nothing.
func (c *Cluster) flushLastActivity(ctx context.Context, due bool) error {
	if c.putActivity == nil {
		return nil
	}
	now := c.clk.Now()
	if !due && now.Sub(c.lastActWritten) < marksInterval {
		return nil
	}
	c.bufMu.RLock()
	var rows []store.Activity
	for k, at := range c.lastAct {
		if c.lastActSaved[k] != at {
			rows = append(rows, store.Activity{Kind: k.kind, Name: k.name, What: k.what, At: at})
		}
	}
	c.bufMu.RUnlock()
	if len(rows) == 0 {
		c.lastActWritten = now
		return nil
	}
	if err := c.putActivity(ctx, rows); err != nil {
		return err
	}
	if c.lastActSaved == nil {
		c.lastActSaved = map[actKey]int64{}
	}
	for _, r := range rows {
		c.lastActSaved[actKey{r.Kind, r.Name, r.What}] = r.At
	}
	c.lastActWritten = now
	return nil
}

// LastActivity says when the object was last seen active, by the signal: ms, false when never seen since the
// observation began (ObservedSince).
func (c *Cluster) LastActivity(kind, name, what string) (int64, bool) {
	c.bufMu.RLock()
	defer c.bufMu.RUnlock()
	at, ok := c.lastAct[actKey{kind, name, what}]
	return at, ok
}

// ObservedSince is when Koncierge began to watch this cluster (ms), 0 before its first reading.
func (c *Cluster) ObservedSince() int64 {
	at, _ := c.LastActivity(ActivityCluster, "", ActivitySince)
	return at
}

// purgeLastActivity forgets the objects that are gone. Without a limit as long as an object exists, the rows of an object
// that a reading no longer lists are dated "gone" at the first such reading, and removed with it once retention.events has
// passed since: the journal no longer tells that the object was there, and a topic made again under the name starts over. An
// object that comes back before that loses its "gone" row and keeps its dates. A reading that may be short (a group whose
// coordinator did not answer, an error of the topology) says nothing: a missing name there is not a gone object.
func (c *Cluster) purgeLastActivity(ctx context.Context, now time.Time) error {
	if c.delActivity == nil {
		return nil
	}
	topo := c.Latest().Topology
	if topo == nil || topo.GroupsIncomplete || len(topo.Errors) > 0 {
		return nil
	}
	here := map[actKey]bool{}
	for i := range topo.Topics {
		here[actKey{kind: ActivityTopic, name: topo.Topics[i].Name}] = true
	}
	for i := range topo.Groups {
		here[actKey{kind: ActivityGroup, name: topo.Groups[i].Name}] = true
	}
	limit := now.Add(-c.cfg.Retention.EventsKept()).UnixMilli()
	var drop []store.Activity
	c.bufMu.Lock()
	for k := range c.lastAct {
		if (k.kind != ActivityTopic && k.kind != ActivityGroup) || k.what == ActivityGone {
			continue
		}
		obj := actKey{kind: k.kind, name: k.name}
		gone := actKey{kind: k.kind, name: k.name, what: ActivityGone}
		switch since, was := c.lastAct[gone]; {
		case here[obj]:
			if was {
				delete(c.lastAct, gone)
				delete(c.lastActSaved, gone)
				drop = append(drop, store.Activity{Kind: gone.kind, Name: gone.name, What: gone.what})
			}
		case !was:
			c.lastAct[gone] = now.UnixMilli()
		case since < limit:
			drop = append(drop, store.Activity{Kind: k.kind, Name: k.name, What: k.what})
		}
	}
	// A "gone" row whose object has no other row left, or that is past its time with them, goes too; the rows dropped
	// above are taken out of memory with them.
	for _, r := range drop {
		delete(c.lastAct, actKey{r.Kind, r.Name, r.What})
		delete(c.lastActSaved, actKey{r.Kind, r.Name, r.What})
	}
	for k, since := range c.lastAct {
		if k.what != ActivityGone || since >= limit {
			continue
		}
		drop = append(drop, store.Activity{Kind: k.kind, Name: k.name, What: k.what})
		delete(c.lastAct, k)
		delete(c.lastActSaved, k)
	}
	c.bufMu.Unlock()
	return c.delActivity(ctx, drop)
}
