package clusters

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/brokermetrics"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/moves"
	"koncierge/internal/rules"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// registerHome adds the routes of the home screen.
func registerHome(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/issues", api.Reader, h.issues)
	s.Handle("GET /api/v1/clusters/{id}/map", api.Reader, h.clusterMap)
	s.Handle("GET /api/v1/clusters/{id}/exposure", api.Reader, h.exposure)
	s.Handle("GET /api/v1/clusters/{id}/brokers/{broker}", api.Reader, h.broker)
}

// input gathers what the diagnosis needs for a view.
func (c *Cluster) input(ctx context.Context, v *view) (diag.Input, error) {
	in := diag.Input{Topology: v.Topology, Hosts: c.Cfg.Hosts}
	known, err := c.hist.KnownBrokers(ctx, v.At)
	if err != nil {
		return in, err
	}
	in.Known = known
	in.Stale = v.stale()
	if v.Live {
		a := c.coll.Live()
		in.Manual, in.Activity = a.Manual, a.Activity
		in.Rebalancing, in.ShareUnreadable = a.Rebalancing, a.ShareUnreadable
		in.NoPosition, in.CoordLost = a.NoPosition, a.CoordLost
		in.Lags, in.Rates, in.Ends = withoutIdleRates(a.Lags, v.Topology, a.Manual), a.Rates, a.Ends
		in.RateUnknown = a.RateUnknown
		setAsideAbandoned(in.Lags, v.Topology, a.Manual, a.Activity, c.clk.Now().UnixMilli(), int(c.abandoned.Load()))
		in.ShareNotRead = shareNotRead(v, in.Lags)
		if v.Snapshot.Offsets != nil {
			in.Means = c.topicMeans(v.Topology, v.Snapshot.Offsets)
		}
		c.warmInput(ctx, v)
		c.warmPurge(v) // for the list of the topics, which waits for it; the diagnosis does not
		in.Silent, in.SilentAt = c.silentTopics(ctx, v)
		in.Future, in.FutureAhead = c.futureStamps(v.Topology), c.futureAhead()
		in.ActiveControllers = activeControllers(c.coll.Agents(), v.Topology, c.clk.Now().UnixMilli())
		if c.computed(diag.KindGroupEmptied) { // cut by default: not even read until someone follows it
			in.Seen, in.SeenAt = c.groupsSeen(v.Topology), c.clk.Now().UnixMilli()
		}
		return in, nil
	}
	a, err := c.coll.AggregatesAt(ctx, v.At)
	if err != nil {
		return in, err
	}
	// At a date nothing says whether a group that assigns its partitions itself ran: the judgement
	// of the v14 stands, a group without member does not read (a limit, said in the notes).
	in.Lags, in.Rates, in.Ends = withoutIdleRates(a.Lags, v.Topology, nil), a.Rates, a.Ends
	in.ShareNotRead = shareNotRead(v, in.Lags)
	return in, nil
}

// activeControllers are the nodes whose agent, in a reading no older than staleAfter, says that it is the
// active controller. A reading counts only if its broker is in the current topology and if it is of the same
// collection cycle as the freshest reading of the agents (no more than half a period before it): the agent of
// a controller that fell keeps its last reading (a 1) for minutes, and the one that took over would make two
// of them when it is not so. A node that no agent reads is not in it, so is not a reading that is too old.
func activeControllers(a collector.Agents, topo *source.Topology, now int64) []int32 {
	var freshest int64
	for _, b := range a.Brokers {
		freshest = max(freshest, b.ValuesAt)
	}
	cycle := collector.AgentEvery.Milliseconds() / 2
	var out []int32
	for _, b := range a.Brokers {
		id, err := strconv.ParseInt(b.Name, 10, 32)
		if err != nil || b.ValuesAt <= 0 || now-b.ValuesAt > staleAfter.Milliseconds() || freshest-b.ValuesAt > cycle || b.Values[brokermetrics.ActiveController] < 1 {
			continue
		}
		if topo == nil || !slices.ContainsFunc(topo.Brokers, func(x source.Broker) bool { return x.ID == int32(id) }) {
			continue
		}
		out = append(out, int32(id))
	}
	slices.Sort(out)
	return out
}

// computed says whether the diagnosis makes a kind of shipped problem on this cluster at all: not one that is cut by
// default and not followed in its environment, nor one cut everywhere (rules.Shipped.Computed). Without an engine,
// the defaults of the catalog stand.
func (c *Cluster) computed(kind string) bool {
	if f := c.computes.Load(); f != nil {
		return (*f)(kind)
	}
	s, ok := rules.LookupShipped(kind)
	return !ok || s.Computed(c.Cfg.Environment, nil)
}

// groupsSeen gives, for each group of the topology that has no member now, the last member and the last commit
// that the collection saw (LastMember and LastCommit of the group). A group with members is not asked.
func (c *Cluster) groupsSeen(topo *source.Topology) map[string]diag.GroupSeen {
	out := map[string]diag.GroupSeen{}
	for i := range topo.Groups {
		g := &topo.Groups[i]
		if len(g.Members) > 0 || g.Undescribed {
			continue
		}
		var s diag.GroupSeen
		if at, ok := c.coll.LastActivity(collector.ActivityGroup, g.Name, collector.ActivityMember); ok {
			s.Member = at
		}
		if at, ok := c.coll.LastActivity(collector.ActivityGroup, g.Name, collector.ActivityCommit); ok {
			s.Commit = at
		}
		if s.Member > 0 && s.Commit > 0 {
			out[g.Name] = s
		}
	}
	return out
}

// withoutIdleRates gives no speed to the groups that nobody reads: without members, their commits
// can move, after a reset, but nobody reads; a group that assigns its partitions itself and is
// judged active (manual) keeps it. The aggregates are shared: this works on a copy.
func withoutIdleRates(lags []diag.GroupLag, topo *source.Topology, manual map[string]diag.Activity) []diag.GroupLag {
	out := slices.Clone(lags)
	for i := range out {
		if g := topo.Group(out[i].Group); g != nil && !diag.GroupReads(g, manual) {
			out[i].Rate = 0
		}
	}
	return out
}

// setAsideAbandoned marks the pairs of the groups that nobody reads and whose position has not moved for more than days
// days (diag.Activity.ActiveAt): they are no longer judged, so they leave the color of their family, and stay listed.
// Live only (the dates are those of the collection); days 0 sets none aside. lags is the copy that withoutIdleRates made.
func setAsideAbandoned(lags []diag.GroupLag, topo *source.Topology, manual, activity map[string]diag.Activity, now int64, days int) {
	if days <= 0 {
		return
	}
	limit := int64(days) * 24 * 3_600_000
	for i := range lags {
		g := topo.Group(lags[i].Group)
		if g == nil || diag.GroupReads(g, manual) {
			continue
		}
		if at := activity[g.Name].ActiveAt; at > 0 && now-at > limit {
			lags[i].Abandoned = true
		}
	}
}

func (h *handlers) issues(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	if r.URL.Query().Get("at") == "" && c.coll.Latest().Topology == nil {
		// No reading yet: what does not depend on one is still said (a collection that fails, a
		// certificate that ends), and reading=false says that the rest is not known.
		no := false
		api.WriteJSON(w, http.StatusOK, struct {
			At      int64        `json:"at"`
			Live    bool         `json:"live"`
			Reading *bool        `json:"reading,omitempty"`
			Items   []diag.Issue `json:"items"`
		}{c.clk.Now().UnixMilli(), true, &no, h.forReader(r, c, c.unreadIssues())})
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	items, err := c.viewIssues(r.Context(), v)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// What is under way is live: a reading of the past has none (fleet_ops.go).
	var ops []FleetOperation
	if v.Live {
		ops = c.operationsOf(r.Context(), v.Topology)
	}
	api.WriteJSON(w, http.StatusOK, struct {
		At         int64            `json:"at"`
		Live       bool             `json:"live"`
		Counts     source.Counts    `json:"counts"`
		Items      []diag.Issue     `json:"items"`
		Operations []FleetOperation `json:"operations,omitempty"`
	}{v.At, v.Live, v.Topology.Counts(), h.forReader(r, c, diag.WithLinked(c.withLinks(v, items, h.engineLinks(r.Context(), c)))), ops})
}

// engineLinks gives the root that the engine tied each alert of the cluster to, once it judged it (announced alerts only): the
// engine applies the window of the link, the diagnosis does not. An alert not yet announced is not in it.
func (h *handlers) engineLinks(ctx context.Context, c *Cluster) map[string]string {
	st := h.s.Store()
	if st == nil {
		return nil
	}
	as, err := st.Alerts(ctx, c.Cfg.ID)
	if err != nil {
		return nil
	}
	return tiedRoots(as, c.fleet.Load())
}

// tiedRoots maps each announced alert to the root the engine tied it to. After a succession the alert keeps the old root while the
// diagnosis gives the new one: the two are the same opening when their alerts carry the same Link.Opened, and the new root is told.
func tiedRoots(as []store.Alert, memo *fleetMemo) map[string]string {
	opened := make(map[string]int64, len(as))
	for _, a := range as {
		opened[a.ID] = a.Link.Opened
	}
	now := map[string]string{}
	if memo != nil {
		for _, is := range memo.Issues {
			if is.Link != nil {
				now[is.ID] = is.Link.Root
			}
		}
	}
	out := make(map[string]string, len(as))
	for _, a := range as {
		if a.Notified == 0 {
			continue
		}
		root := a.Link.Root
		if nr, ok := now[a.ID]; ok && nr != root && opened[root] != 0 && opened[root] == opened[nr] {
			root = nr
		}
		out[a.ID] = root
	}
	return out
}

// withLinks puts on the live problems the links that the last diagnosis judged (correlate): an answer correlates nothing itself.
// An alert that the engine announced keeps the link only if the engine tied it to that same root, in the window (D7): a problem
// that opens ten days after a root does not sit under it. An alert not announced yet keeps the diagnosis's, which is judged soon.
func (c *Cluster) withLinks(v *view, items []diag.Issue, tied map[string]string) []diag.Issue {
	memo := c.fleet.Load()
	if !v.Live || memo == nil {
		return items
	}
	links := map[string]*diag.LinkTo{}
	for _, is := range memo.Issues {
		if root, announced := tied[is.ID]; is.Link != nil && (!announced || root == is.Link.Root) {
			links[is.ID] = is.Link
		}
	}
	if len(links) == 0 {
		return items
	}
	out := slices.Clone(items)
	for i := range out {
		out[i].Link = links[out[i].ID]
	}
	return out
}

// forReader says of the problems what whoever asks may be told: the data directory of a full disk is for the
// operators of the cluster, a reader is told the room left and no path.
func (h *handlers) forReader(r *http.Request, c *Cluster, items []diag.Issue) []diag.Issue {
	return withoutPaths(items, h.s.User(r).RoleOn(c.Cfg.ID) == auth.RoleOperator)
}

// withoutPaths takes the path of the data directory out of the problems, unless the caller operates the cluster. The
// problems are shared: the ones that change are copied.
func withoutPaths(items []diag.Issue, operator bool) []diag.Issue {
	if operator || !slices.ContainsFunc(items, func(i diag.Issue) bool { return i.Disk != nil }) {
		return items
	}
	out := slices.Clone(items)
	for i := range out {
		if out[i].Disk != nil {
			d := *out[i].Disk
			d.Path = ""
			out[i].Disk = &d
		}
	}
	return out
}

// unreadIssues is what is wrong with a cluster that has not been read yet: the problems that do
// not need a topology. Items is never nil, for the JSON.
func (c *Cluster) unreadIssues() []diag.Issue {
	items := slices.Concat(c.collectionIssue(), c.metaLogIssue(), c.certIssue(), c.versionsIssue(), c.connectIssues(), c.registryIssue())
	bySeverity(items)
	if items == nil {
		items = []diag.Issue{}
	}
	return items
}

// viewIssues is what is wrong in a view, and live what the collection cannot do.
func (c *Cluster) viewIssues(ctx context.Context, v *view) ([]diag.Issue, error) {
	in, err := c.input(ctx, v)
	if err != nil {
		return nil, err
	}
	return c.issuesOf(ctx, v, in)
}

// issuesOf is viewIssues on the input of the view, already gathered.
func (c *Cluster) issuesOf(ctx context.Context, v *view, in diag.Input) ([]diag.Issue, error) {
	// The objective of today, also for a date in the past and for the export: said in the bubble of the problem.
	in.DiskWarn = c.DiskTarget()
	if v.Live { // the trend of the disks is that of now
		if fills, _ := c.saturation(ctx); fills != nil {
			in.DiskFills, in.SaturationDays = diskFills(fills), int(c.satDays.Load())
		}
	}
	c.projectRetention(ctx, v, in.Lags)
	items := diag.Issues(in)
	if v.Live { // the thresholds keep the names of their objects when there is a root to correlate them with
		in.KeepObjects = len(diag.Roots(items)) > 0
	}
	drainHours(v, items)
	c.retentionDeadlines(ctx, v, items)
	if err := c.dateCauses(ctx, v, items); err != nil {
		return nil, err
	}
	if v.Live {
		items = slices.Concat(c.collectionIssue(), c.moveIssue(ctx), c.replayIssue(ctx), items)
		// The connectors, the agents of metrics and the thresholds of the operators come in among the rest by their severity;
		// a cluster without Connect and without agents keeps the order it always had.
		if extra := slices.Concat(c.connectIssues(), c.agentIssues(ctx, in.KeepObjects), c.metaLogIssue(), c.quorumIssue(), c.certIssue(), c.versionsIssue(), c.ruleIssues(v, in), c.preferredIssue(in), c.leadershipIssue(ctx, in.Topology), c.unbalancedIssue(v, in), c.eagerIssue(ctx, in), c.streamsIssues(in), c.registryIssue()); len(extra) > 0 {
			items = append(items, extra...)
			bySeverity(items)
		}
	}
	return items, nil
}

// liveLevels is what a live view serves without a diagnosis: the levels of the last cycle of the alerts, or, when the cycle
// has none (before the first reading, a cluster out of reach or still read), levels that name no object (unmeasured): its
// objects are mute, for the state of the cluster. false at a past date, which computes them (levelsOf).
func (c *Cluster) liveLevels(v *view) (diag.Levels, bool) {
	if !v.Live {
		return diag.Levels{}, false
	}
	if m := c.fleetNow(); m != nil && m.Levels != nil {
		return *m.Levels, true
	}
	cause := c.FleetState()
	if cause == StateOK {
		cause = StateReading // read, but the cycle has not given its levels yet
	}
	return unmeasuredLevels(cause), true
}

// levelsOf is the level of every object of a view (diag.LevelsOf): live, the one of the last cycle of the alerts (never a
// diagnosis per request); at a past date, computed from the problems of the view.
// issues are those the answer already holds; nil makes issuesOf draw them (a second pass of the diagnosis, which a response
// without problems pays). The judgement of the flow of the groups is taken live only: at a past date the groups it does not
// name as a problem are mute ("past"), not ok. V3b and V3c read it too.
func (c *Cluster) levelsOf(ctx context.Context, v *view, in diag.Input, issues []diag.Issue) (diag.Levels, error) {
	if lv, ok := c.liveLevels(v); ok {
		return lv, nil
	}
	if issues == nil {
		var err error
		if issues, err = c.issuesOf(ctx, v, in); err != nil {
			return diag.Levels{}, err
		}
	}
	lv := diag.LevelsOf(in, issues, nil)
	if in.Topology != nil {
		for i := range in.Topology.Groups {
			if name := in.Topology.Groups[i].Name; lv.Groups[name].State == "" {
				lv.Groups[name] = diag.Level{State: diag.LevelMute, Cause: "past"}
			}
		}
	}
	return lv, nil
}

// moveIssue says that a job of moves waits for an operator: lots no longer go,
// and its throttle stays on.
func (c *Cluster) moveIssue(ctx context.Context) []diag.Issue {
	if c.moves == nil {
		return nil
	}
	job, err := c.moves.Waiting(ctx)
	if err != nil || job == nil {
		return nil
	}
	return []diag.Issue{{ID: diag.KindMovePaused, Kind: diag.KindMovePaused, Severity: diag.Warn, Subject: moves.ReasonSubject(job.Reason), Since: job.Updated}}
}

// replayIssue says that a replay of messages waits for an operator, in pause: no lot
// goes until it is resumed or cancelled. Its reason is the subject, as for the moves.
func (c *Cluster) replayIssue(ctx context.Context) []diag.Issue {
	if c.replays == nil {
		return nil
	}
	job, err := c.replays.Active(ctx)
	if err != nil || job == nil || job.State != store.ReplayPaused {
		return nil
	}
	return []diag.Issue{{ID: diag.KindReplayPaused, Kind: diag.KindReplayPaused, Severity: diag.Warn, Subject: job.Reason, Since: job.Updated}}
}

// maxPartialItems bounds the errors listed in the problem collection_partial (Total keeps their number).
const maxPartialItems = 50

// dataDisk says where the history is kept (the data directory, two levels above the directory of the cluster)
// and how many bytes are free there; nil without a history.
func (c *Cluster) dataDisk() *diag.DiskInfo {
	if c.hist == nil {
		return nil
	}
	dir := filepath.Dir(filepath.Dir(c.hist.Dir()))
	d := &diag.DiskInfo{Path: dir}
	if free, ok := store.FreeSpace(dir); ok {
		n := int64(min(free, math.MaxInt64))
		d.Free = &n
	}
	return d
}

// storageFailed is the problem of a history that takes no write. The subject is the error as the system says it;
// the cause says it when the disk is full, for the interface to say it in its words, not in SQLite's.
func storageFailed(hl collector.Health) diag.Issue {
	is := diag.Issue{ID: diag.KindStorageFailed, Kind: diag.KindStorageFailed, Severity: diag.Severe, Subject: hl.StoreError, Since: hl.StoreErrorSince}
	if hl.StoreDiskFull {
		is.Cause = diag.CauseDiskFull
	}
	return is
}

// collectionIssue says what the collection itself cannot do: read the cluster,
// read all of it, or keep what it reads. The rest of the screen stands on that.
func (c *Cluster) collectionIssue() []diag.Issue {
	if c.health != nil {
		return c.collectionIssueOf(c.health())
	}
	return c.collectionIssueOf(c.coll.Health())
}

// collectionIssueOf is collectionIssue for a health that is given (a test says what the collection could not do).
func (c *Cluster) collectionIssueOf(hl collector.Health) []diag.Issue {
	// An address that answers for another cluster is not a failure to read: the problem says so, alone, with
	// the ids and since when. The offsets and the storage are not cycled nor written meanwhile.
	if ch := hl.ClusterChanged; ch != nil {
		return []diag.Issue{diag.ClusterChangedIssue(ch.Expected, ch.Received, ch.Since)}
	}
	var out []diag.Issue
	if !hl.LastTopologyOK && hl.LastTopologyAt != 0 {
		out = append(out, diag.Issue{ID: diag.KindCollectionFailed, Kind: diag.KindCollectionFailed, Severity: diag.Severe, Subject: hl.TopologyError, Since: hl.LastTopologyAt})
	}
	if !hl.LastOffsetsOK && hl.LastOffsetsAt != 0 {
		out = append(out, diag.Issue{ID: diag.KindCollectionFailed + ":offsets", Kind: diag.KindCollectionFailed, Severity: diag.Severe, Subject: hl.OffsetsError, Since: hl.LastOffsetsAt})
	}
	if hl.StoreError != "" {
		is := storageFailed(hl)
		if hl.StoreDiskFull {
			is.Disk = c.dataDisk()
		}
		out = append(out, is)
	}
	var partial []string
	if t := c.coll.Latest().Topology; hl.LastTopologyOK && t != nil {
		partial = t.Errors
	}
	partial = append(partial[:len(partial):len(partial)], hl.OffsetsErrors...)
	if len(partial) > 0 {
		// One line by error, so that the count says what is listed (the first maxItems when there are more).
		items := make([]diag.Item, min(len(partial), maxPartialItems))
		for i := range items {
			items[i] = diag.Item{Name: partial[i]}
		}
		out = append(out, diag.Issue{ID: diag.KindCollectionPartial, Kind: diag.KindCollectionPartial, Severity: diag.Info, Subject: partial[0], Items: items, Total: len(partial)})
	}
	// A reading that lags behind the other brokers: one problem, beside the ones that say the reading did not go through.
	if ri := hl.ReadingIncomplete; ri != nil {
		out = append(out, diag.ReadingIncompleteIssue(ri.Topics, ri.Partitions, ri.Broker, ri.Since))
	}
	return out
}

// metaLogIssue says that the log of the metadata cannot be read, when the cluster declares its controllers: the
// controller refuses the account (the subject is the right it lacks) or does not answer. Koncierge goes on with the
// captures, so it is a warning, and it ends as soon as the reader reads again. A reader that is starting is not one.
func (c *Cluster) metaLogIssue() []diag.Issue {
	m := c.coll.Health().MetaLog
	if !m.Unreadable() {
		return nil
	}
	return []diag.Issue{{ID: diag.KindMetadataLogUnreadable, Kind: diag.KindMetadataLogUnreadable, Severity: diag.Warn,
		Subject: m.Right, Total: 1, Detail: cut(m.Error, 300)}}
}

// quorumIssue says that the quorum of the cluster, which is KRaft, cannot be read: the controllers are not watched. The
// cluster refuses the request (the subject is the right it lacks) or it has not answered for three cycles. Koncierge goes on
// with the rest, so it is a warning, and it ends at the first cycle that reads the quorum.
func (c *Cluster) quorumIssue() []diag.Issue {
	t := c.coll.Latest().Topology
	if t == nil || t.QuorumUnreadable == nil || t.Quorum != nil || t.QuorumLost != nil {
		return nil // a quorum that was read and is lost is controller_lost's to say
	}
	subject := ""
	if t.QuorumUnreadable.Denied {
		subject = "Describe"
	}
	return []diag.Issue{{ID: diag.KindQuorumUnreadable, Kind: diag.KindQuorumUnreadable, Severity: diag.Warn, Subject: subject, Total: 1}}
}

// liveIssues is what the home screen says now. Known is false before any
// reading: what is not listed then is unknown, not gone. It keeps its result in the memo of the fleet (fleet.go).
func (c *Cluster) liveIssues(ctx context.Context) (issues []diag.Issue, known bool, err error) {
	issues, known, err = c.diagnose(ctx)
	// A pass that fails leaves the memo as it was: the home screen is told, so that it does not show it as fresh (fleet.go).
	if err == nil {
		c.failingSince.Store(0)
	} else {
		c.failingSince.CompareAndSwap(0, c.clk.Now().UnixMilli())
	}
	return issues, known, err
}

// diagnose is the pass itself: it reads the collection and the history, and stores the memo when it goes through.
func (c *Cluster) diagnose(ctx context.Context) (issues []diag.Issue, known bool, err error) {
	items, in, known, err := c.issuesNow(ctx)
	if err != nil {
		return nil, false, err
	}
	if in != nil {
		c.correlate(*in, items)
	}
	c.remember(ctx, items, in)
	return items, known, nil
}

// issuesNow makes the diagnosis alone: the problems of the latest reading and the input they were drawn from (nil before
// the first reading of the topology, when only the unread ones are told). It stores nothing.
func (c *Cluster) issuesNow(ctx context.Context) (items []diag.Issue, in *diag.Input, known bool, err error) {
	snap := c.coll.Latest()
	if snap.Topology == nil {
		return c.unreadIssues(), nil, false, nil
	}
	v := &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap}
	inp, err := c.input(ctx, v)
	if err != nil {
		return nil, nil, false, err
	}
	// The alerts go to the teams of all the objects of a problem, not of the fifty it shows.
	inp.Teams = c.teamsNow()
	items, err = c.issuesOf(ctx, v, inp)
	if err != nil {
		return nil, nil, false, err
	}
	return items, &inp, true, nil
}

// correlate says which root problem each problem coincides with (diag.Correlate). Without a root nothing is computed, and
// no Connect cluster is asked for anything: the topics of a connector are those the collection holds.
func (c *Cluster) correlate(in diag.Input, items []diag.Issue) {
	if len(diag.Roots(items)) == 0 {
		return
	}
	for i := range items {
		iss := &items[i]
		if len(iss.Objects) > 0 || iss.Total == 0 {
			continue
		}
		switch iss.Kind {
		case diag.KindConnectorFailed: // one problem per connector, named by its subject
			iss.Objects = []string{iss.Subject}
		case diag.KindAgentSilent, diag.KindHostAgentSilent: // the agents are few, and all named
			if len(iss.Items) == iss.Total {
				for _, it := range iss.Items {
					iss.Objects = append(iss.Objects, it.Name)
				}
			}
		}
	}
	in.Correlate(items, c.connectorTopics())
}

// lostWindow is how far back the departure of a broker is looked for: the
// retention of the topology, at most.
const lostWindow = 15 * 24 * 3600 * 1000

// dateCauses sets when each lost broker left, from the events: the latest
// departure of a domain lost whole, an incident being as old as its last blow.
func (c *Cluster) dateCauses(ctx context.Context, v *view, items []diag.Issue) error {
	lost := false
	for i := range items {
		switch items[i].Kind {
		case diag.KindRackLost, diag.KindMachineLost, diag.KindBrokerLost:
			lost = true
		}
	}
	if !lost {
		return nil
	}
	events, _, err := c.hist.Events(ctx, v.At-lostWindow, v.At, []string{"broker_left"}, 5000, nil)
	if err != nil {
		return err
	}
	left := make(map[string]int64, len(events))
	howOf := make(map[string]diag.DepartureInfo, len(events))
	for _, e := range events {
		if _, seen := left[e.Subject]; !seen { // newest first
			left[e.Subject] = e.TsHi
			var d struct {
				How   string `json:"how"`
				HowBy string `json:"how_by"`
			}
			_ = json.Unmarshal(e.Details, &d) // an event of before A2b has no verdict: unknown
			if d.How != diag.DepartureClean && d.How != diag.DepartureAbrupt {
				d.How, d.HowBy = "", ""
			}
			howOf[e.Subject] = diag.DepartureInfo{How: d.How, HowBy: d.HowBy, At: e.TsHi}
		}
	}
	for i := range items {
		switch items[i].Kind {
		case diag.KindRackLost, diag.KindMachineLost, diag.KindBrokerLost:
			var dep *diag.DepartureInfo
			unknown := false
			for _, id := range items[i].Focus.Brokers {
				key := strconv.Itoa(int(id))
				items[i].Since = max(items[i].Since, left[key])
				one := howOf[key] // a broker without event, or whose verdict is unknown, proves nothing
				if one.How != diag.DepartureClean && one.How != diag.DepartureAbrupt {
					unknown = true
					continue
				}
				switch {
				case dep == nil:
					cp := one
					dep = &cp
				case dep.How != one.How:
					dep.How, dep.HowBy = diag.DepartureMixed, ""
				case dep.HowBy != one.HowBy:
					dep.HowBy = ""
				}
			}
			// Said only what the journal proved: one broker unknown makes the verdict of the domain unknown, unless the
			// others already differ among themselves.
			if dep != nil && (!unknown || dep.How == diag.DepartureMixed) && items[i].Since > 0 {
				dep.At = items[i].Since
				items[i].Departure = dep
			}
		}
	}
	return nil
}

func (h *handlers) clusterMap(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	in, err := c.input(r.Context(), v)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	var config *source.ConfigState
	if v.Live {
		config = &v.Topology.Config
	}
	m := diag.BuildMap(in)
	lv, err := c.levelsOf(r.Context(), v, in, nil)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	applyLevels(&m, lv, v.Live)
	api.WriteJSON(w, http.StatusOK, struct {
		At   int64 `json:"at"`
		Live bool  `json:"live"`
		diag.Map
		// Config says how fresh the configurations are, live only.
		Config *source.ConfigState `json:"config,omitempty"`
	}{v.At, v.Live, m, config})
}

// refresh reads every configuration again, for what changed outside Koncierge.
// A large cluster takes longer than the wait: its reading ends on its own.
func (h *handlers) refresh(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	c.src.RefreshConfigs()
	c.coll.Refresh(refreshWait, nil)
	var config source.ConfigState
	if t := c.coll.Latest().Topology; t != nil {
		config = t.Config
	}
	api.WriteJSON(w, http.StatusOK, config)
}

func (h *handlers) exposure(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	scope, name := q.Get("scope"), q.Get("name")
	switch scope {
	case diag.ScopeRack, diag.ScopeMachine, diag.ScopeBroker:
	default:
		h.s.Fail(w, r, api.BadRequest("scope must be rack, machine or broker"))
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	in, err := c.input(r.Context(), v)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	e, found := diag.Expose(in, scope, name)
	if !found {
		h.s.Fail(w, r, api.NotFound("unknown "+scope))
		return
	}
	api.WriteJSON(w, http.StatusOK, struct {
		At   int64 `json:"at"`
		Live bool  `json:"live"`
		diag.Exposure
	}{v.At, v.Live, e})
}

func (h *handlers) broker(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("broker"), 10, 32)
	if err != nil {
		h.s.Fail(w, r, api.BadRequest("the broker is a number"))
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	in, err := c.input(r.Context(), v)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	b, found := diag.BrokerDetail(in, int32(id))
	if !found {
		h.s.Fail(w, r, api.NotFound("unknown broker"))
		return
	}
	if lv, err := c.levelsOf(r.Context(), v, in, nil); err != nil {
		c.log.Warn("broker: the level could not be computed", "cluster", c.Cfg.ID, "broker", id, "err", err)
	} else {
		l := brokerLevel(lv, int32(id), b.Lost && v.Live)
		b.Level = &l
	}
	families := model.NewFamilies(c.Cfg.Families)
	for i := range b.Items {
		b.Items[i].Family = families.Topic(b.Items[i].Topic)
		// The rate of a partition is the one of the last two readings of the offsets: live only, as the page of a topic has it.
		if v.Live {
			if rt, ok := v.Snapshot.Rate(b.Items[i].Topic, b.Items[i].Partition); ok {
				b.Items[i].Rate = &rt
			}
		}
	}
	// What the partitions that the broker leads carry, live only: the lag of the groups on them, and what retention removes from them.
	var ledLag *int64
	var deleted *float64
	if v.Live {
		snap := v.Snapshot
		if lag, known := diag.LedLag(diag.BrokerGroups(v.Topology, snap.Offsets, snap.Lag)[int32(id)]); known && snap.Offsets != nil {
			ledLag = &lag
		}
		deleted = diag.DeletedRate(v.Topology, int32(id), snap.Previous, snap.Offsets)
	}
	api.WriteJSON(w, http.StatusOK, struct {
		At   int64 `json:"at"`
		Live bool  `json:"live"`
		diag.BrokerView
		// LedLag is the lag of the groups on the partitions the broker leads (messages), DeletedRate the messages per second that
		// retention removed from them between the last two readings; live only, absent when not known.
		LedLag      *int64   `json:"led_lag,omitempty"`
		DeletedRate *float64 `json:"deleted_rate,omitempty"`
		// Largest are the 10 topics that hold the most bytes on the broker, from the sizes of its directories (absent when not read).
		Largest []diag.TopicShare `json:"largest_topics,omitempty"`
	}{v.At, v.Live, b, ledLag, deleted, diag.LargestTopics(v.Topology, int32(id), 10)})
}
