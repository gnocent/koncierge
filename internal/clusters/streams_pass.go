package clusters

import (
	"context"
	"sync"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/source"
	"koncierge/internal/streams"
)

// The background pass of the Kafka Streams applications: what needs the history (the members before, the changes of
// topology, the last writes, the restorations) is computed here every streamsEvery, resumed at the start, and
// never in a request. The screens read the last report; before the first pass is over they say "calculation under
// way" (Ready false).
const streamsEvery = 10 * time.Minute

// streamsReport is what one pass published.
type streamsReport struct {
	// At is the date of the pass (ms).
	At int64
	// Brokers is how many brokers the topology of the pass held: a second copy needs a second broker.
	Brokers int
	// Apps are the applications that the pass deduced, by name; the steps that follow fill each one.
	Apps map[string]*streamsAppReport
	// Lives is the life of every internal topic of the cluster that belongs to an application, by topic, the
	// abandoned ones included; Abandoned names those, which are out of Apps.
	Lives     map[string]streamsLifeOut
	Abandoned map[string]bool
	// Seen are the names of the groups seen in the 15 days, the gone ones included: a live view attaches the internal
	// topics as the pass did.
	Seen []string
	// Orphans are what the applications left behind (arbitration 9); not Judged says nothing could be told.
	Orphans streamsOrphansOut
	// Checks are the topics of the three problems of the internal topics (the kinds of diag), of the certain applications.
	Checks map[string][]diag.StreamsTopic
	// HistoryStart is the date (ms) from which the history of the internal topics is told: the first capture that read the
	// cluster, no older than the 15 days shown; 0 when the history was not read.
	HistoryStart int64
}

// streamsAppReport is what the pass holds of one application.
type streamsAppReport struct {
	Members streamsMembersOut
	// StateWhy says why a size of the state is unknown (a Why code, empty when none is), StoreWhy the same by changelog.
	StateWhy string
	StoreWhy map[string]string
	// StoreCopies is the number of copies of each changelog that the topology knows, by changelog.
	StoreCopies map[string]int
	// State is the state the application keeps (sizes of the leaders of its changelogs, abandoned ones out).
	State *streams.State
	// Restores are the restorations kept for the application, newest first; nil: the store could not be read (unknown,
	// never none). Estimates say how long each instance would need, from the retained ones.
	Restores  []streamRestoreView
	Estimates []streamEstimateView
	// Changes are the changes of topology over the 15 days, oldest first.
	Changes []streams.Change
	// ChangesRead: the history was read, so no change in Changes means none (otherwise the changes are unknown).
	ChangesRead bool
	// Lags is the lag of each sub-topology over the 15 days.
	Lags []streamsSubLag
	// Grids are the curves of the application (day and hours), as the sheet and the list draw them.
	Grids streamsGrids
}

// streamsMemo keeps the last report; nil until the first pass is over.
type streamsMemo struct {
	mu   sync.RWMutex
	last *streamsReport
	// journal is the journal of the topics read by the passes, kept from one to the next.
	journal streamsJournal
	// compute makes a report; nil: (*Cluster).streamsCompute. A test swaps it.
	compute func(c *Cluster, ctx context.Context, now time.Time) *streamsReport
}

// streamsLast is the report of the last pass that was over, nil while the first is not (the screens then say that the
// calculation is under way).
func (c *Cluster) streamsLast() *streamsReport {
	c.streamsMemo.mu.RLock()
	defer c.streamsMemo.mu.RUnlock()
	return c.streamsMemo.last
}

// streamsPass makes one pass and publishes its report. A fault in the pass stays there, as one in a collection cycle:
// the previous report is kept and the next pass tries again. It says whether a report was published.
func (c *Cluster) streamsPass(ctx context.Context) (published bool) {
	defer func() {
		if p := recover(); p != nil {
			if c.log != nil {
				c.log.Error("streams: the pass broke", "cluster", c.Cfg.ID, "panic", p)
			}
			published = false
		}
	}()
	compute := c.streamsMemo.compute
	if compute == nil {
		compute = (*Cluster).streamsCompute
	}
	rep := compute(c, ctx, c.clk.Now())
	if rep == nil || ctx.Err() != nil {
		return false
	}
	c.streamsMemo.mu.Lock()
	c.streamsMemo.last = rep
	c.streamsMemo.mu.Unlock()
	return true
}

// streamsRun makes a pass at the start (after first, as the alerts do) and then every streamsEvery.
func (c *Cluster) streamsRun(ctx context.Context, first time.Duration) {
	wait := first
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.clk.After(wait):
			wait = streamsEvery
			c.streamsPass(ctx)
		}
	}
}

// streamsCompute deduces the applications of the last capture and gives them a report. nil while the cluster has
// no topology yet.
func (c *Cluster) streamsCompute(ctx context.Context, now time.Time) *streamsReport {
	var topo *source.Topology
	if c.coll != nil {
		topo = c.coll.Latest().Topology
	}
	if topo == nil {
		return nil
	}
	off := c.coll.Latest().Offsets
	at := now.UnixMilli()
	in := streamsInput(topo, off, nil)
	if c.hist != nil {
		seen, err := c.hist.GroupsSeen(ctx, at-streamsHistoryMs, at)
		if err != nil {
			// without the groups of the 15 days the topics would be attached to the wrong applications: no report
			return nil
		}
		in.SeenGroups = seen
	}
	apps := streams.Deduce(in)
	names, topics := streamsNamesAndTopics(apps)
	notJudged, denied := c.describeRights(ctx)
	facts := streamsFactsOf(topo, names, topics, denied)
	facts.NoDescribe = notJudged
	hist := c.streamsHistoryOf(ctx, names, in.SeenGroups, at)
	writes := c.streamsWritesOf(ctx, topo, off)
	lives := streamsLivesFrom(streamsLivesIn{Apps: apps, Facts: facts, Hist: hist,
		Writes: writes, Frozen: c.streamsFrozenOf(ctx, apps, at), Now: at})
	in.Abandoned = streamsAbandonedOf(lives)
	orphans := c.streamsOrphansOf(ctx, in, lives, names, writes, facts, at)
	if len(in.Abandoned) > 0 {
		// the abandoned are out of the deduction, and so of everything that follows
		apps = streams.Deduce(in)
	}
	rep := &streamsReport{At: at, Brokers: len(topo.Brokers), Apps: make(map[string]*streamsAppReport, len(apps)), Lives: lives, Abandoned: in.Abandoned, Seen: in.SeenGroups, Orphans: orphans, Checks: c.streamsChecksOf(ctx, apps, facts, at), HistoryStart: streamsHistoryStart(hist, at)}
	if last := c.streamsLast(); last != nil {
		streamsKeepSince(rep.Checks, last.Checks)
	} else {
		// after a restart only: the date of an episode of one topic in the base is the one that was told
		streamsKeepSince(rep.Checks, c.streamsEpisodeDates(ctx))
	}
	okAt := c.streamsOkCaptures(ctx, at-streamsHistoryMs, at)
	c.streamsRestores(ctx, apps, facts, hist, at)
	lagsAll := c.streamsLagsAll(ctx, apps, at)
	gapsOf := streamsGapsOnce(func() ([][2]int64, bool) { return c.streamsCollectionGaps(ctx, at-streamsHistoryMs, at) })
	for i := range apps {
		lagCurves, grids := c.streamsLagsOf(&apps[i], lagsAll, at)
		m := c.streamsMembersWith(ctx, apps[i].Name, at, okAt, facts, gapsOf)
		st := streams.StateOf(apps[i], facts.Sizes, m.Instances)
		st.CopiesMin, st.CopiesMax = streamsCopiesOf(&apps[i], facts)
		restores, estimates := c.streamsRestoreViewsOf(ctx, apps[i].Name, st)
		storeWhy, stateWhy := streamsSizeWhy(&apps[i], facts)
		rep.Apps[apps[i].Name] = &streamsAppReport{Members: m, StateWhy: stateWhy, StoreWhy: storeWhy, StoreCopies: streamsStoreCopiesOf(&apps[i], facts), State: &st, Restores: restores, Estimates: estimates, Changes: streamsChangesSince(c.streamsChanges(hist, apps[i].Name), at), ChangesRead: hist.Read, Lags: lagCurves, Grids: grids}
	}
	return rep
}

// streamsNamesAndTopics lists the applications and their internal topics.
func streamsNamesAndTopics(apps []streams.Application) (names, topics []string) {
	names = make([]string, len(apps))
	for i := range apps {
		names[i] = apps[i].Name
		topics = append(topics, internalTopics(&apps[i])...)
	}
	return names, topics
}
