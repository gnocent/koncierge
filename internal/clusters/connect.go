package clusters

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/clock"
	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/connect"
	connectfake "koncierge/internal/connect/fake"
	connecthistory "koncierge/internal/connect/history"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// connectEvery is how often the state of a Connect cluster is read, for the
// problems, the alerts and the journal. A reading serves the routes for as long.
const connectEvery = 30 * time.Second

// connectRound bounds one reading of a Connect cluster, all its calls together.
const connectRound = 25 * time.Second

// topicsEvery is how often the topics of a connector are asked of Connect: they
// are one call for each connector, where the state of all of them is one call,
// and they change when a connector is configured, not when it fails.
const topicsEvery = 5 * time.Minute

// connectWorkers is how many connectors are asked for their topics at once.
const connectWorkers = 8

// topicsListed bounds the topics a connector shows in a list.
const topicsListed = 50

// connectCluster is one Kafka Connect cluster of a cluster, and what was read of
// it last.
type connectCluster struct {
	cfg    config.Connect
	client *connect.Client // nil when it could not be built
	err    error           // why: a CA file, a certificate

	jnl *connecthistory.Journal // the history of its connectors; nil when the cluster has none (connect_journal.go)

	hr        healthRound // /health of each address, apart from the readings (connect_health.go)
	refreshMu sync.Mutex  // one reading at a time
	mu        sync.Mutex  // the last reading
	last      connectReading
}

// connectReading is the state of a Connect cluster at a date.
type connectReading struct {
	tried bool  // a reading was attempted
	ok    bool  // and one succeeded, at okAt
	at    int64 // the date of the last attempt, in ms
	okAt  int64 // the date of the last success
	err   error // why the last attempt failed: what is below is then the last state known

	info connect.Info
	list []connect.Connector // by name
	// topics are those a connector works on, by connector: the settings that name
	// them and what Connect says it has worked on.
	topics   map[string][]string
	topicsAt map[string]int64 // when Connect was asked for them
	// topicsFailed are those whose topics Connect failed to give at this reading: topics then holds the ones known before.
	topicsFailed map[string]bool
	// offsets are those of the sources, by connector (connect_offsets.go).
	offsets map[string]sourceOffsets
	// failedSince is when each failed connector was first seen failed; downSince
	// when the cluster stopped answering.
	failedSince map[string]int64
	downSince   int64
	// plugins are those the Connect cluster can create, read in the background once an hour (connect_plugins.go), and pluginsAt the
	// date of the reading that gave them: they stay, with that date, while Connect does not answer.
	plugins   []connect.Plugin
	pluginsAt int64
	// pluginsTried is when the plugins were last asked for, whether they came or not: a reading that fails is tried again every topicsEvery.
	pluginsTried int64
	// dlq is what came into the dead letter queues of the sinks, by topic (connect_dlq.go); counted from the collection, so
	// it follows whether Connect answers or not.
	dlq map[string]dlqStat
	// health is what /health said of each address, by address, as of the readings that succeeded (connect_health.go).
	health map[string]addrHealth
	// suspects are the workers that seem unusable, by worker_id, and unassigned is when tasks were first seen unassigned (0 for none;
	// at least when the first reading to show them was the first of Koncierge): both as of the readings that succeeded.
	suspects          map[string]suspect
	unassignedSince   int64
	unassignedAtLeast bool
	unassignedDelay   int64 // the rebalance delay the wait is judged against, frozen at the readings that succeeded (kept for a reading without a date)
	unassignedDue     int64 // the date the wait is normal up to, the largest one of the readings that succeeded (0 for none)
}

// openConnects builds the clients of the Connect clusters of a cluster. A
// simulated cluster can have clusters that live in the process, with a few
// connectors on the topics of its presets.
func openConnects(cfg config.Cluster, clk clock.Clock, end time.Time) []*connectCluster {
	var out []*connectCluster
	for _, cn := range cfg.Connect {
		cc := &connectCluster{cfg: cn}
		if cn.Sim {
			simulated := cn
			simulated.URLs = []string{connectfake.SimURL}
			demo := connectfake.Demo()
			if cfg.Sim == "video-analytics" { // the Connect of the demo of the video, whose failure has a date on the clock of the cluster
				demo = connectfake.VideoAnalytics(clk.Now, end)
			}
			demo.Distribution(cn.Name)
			cc.client, cc.err = connect.New(simulated, demo.Transport())
		} else {
			cc.client, cc.err = connect.New(cn, nil)
		}
		out = append(out, cc)
	}
	return out
}

// connectNamed finds a Connect cluster of a cluster by its name.
func (c *Cluster) connectNamed(name string) *connectCluster {
	for _, cc := range c.connects {
		if cc.cfg.Name == name {
			return cc
		}
	}
	return nil
}

// holds says whether the reading has the connector as it is now, in its state and
// in the state of each of its tasks.
func (rd connectReading) holds(cn connect.Connector) bool {
	i := slices.IndexFunc(rd.list, func(x connect.Connector) bool { return x.Name == cn.Name })
	if i < 0 {
		return false
	}
	was := rd.list[i]
	return was.State == cn.State && slices.EqualFunc(was.Tasks, cn.Tasks, func(a, b connect.Task) bool { return a.ID == b.ID && a.State == b.State })
}

// snapshot gives the last reading; it never waits for one in progress.
func (cc *connectCluster) snapshot() connectReading {
	cc.mu.Lock()
	defer cc.mu.Unlock()
	return cc.last
}

// readConnects reads every Connect cluster of the cluster that has not been
// read for connectEvery, or all of them when force is set. A Connect cluster
// that does not answer stays as it was, with the reason.
func (c *Cluster) readConnects(ctx context.Context, force bool) {
	var wg sync.WaitGroup
	for _, cc := range c.connects {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.refreshConnect(ctx, cc, force)
		}()
	}
	wg.Wait()
}

// ReadConnectNow reads the Connect clusters of the cluster now, as the reading of the background does every connectEvery.
// No route reads Connect while it answers: a bench or a test that wants what Connect holds read asks for it here.
func (c *Cluster) ReadConnectNow(ctx context.Context) { c.readConnects(ctx, true) }

// refreshConnect reads one Connect cluster, and writes into the journal what its
// connectors did since the reading before (connect_journal.go).
func (c *Cluster) refreshConnect(ctx context.Context, cc *connectCluster, force bool) {
	cc.refreshMu.Lock()
	defer cc.refreshMu.Unlock()
	now := c.clk.Now().UnixMilli()
	prev := cc.snapshot()
	if !force && prev.tried && now-prev.at < connectEvery.Milliseconds() {
		return
	}
	cc.hr.start(ctx, cc.client)
	next := prev
	next.tried, next.at = true, now
	if cc.client == nil {
		next.err = &connect.Error{Message: "Kafka Connect not started: " + cc.err.Error()}
	} else {
		rctx, cancel := context.WithTimeout(ctx, connectRound)
		var err error
		if next, err = c.readConnect(rctx, cc, prev, next); err != nil {
			// What was known stays, with the reason it is not new.
			next = prev
			next.tried, next.at, next.err = true, now, err
		}
		cancel()
	}
	if ctx.Err() != nil {
		return // the process ends: that is not a Connect that fails
	}
	if next.err != nil && prev.err == nil {
		next.downSince = now
	}
	if next.err == nil {
		next.downSince = 0
	}
	next.dlq = c.readDLQs(ctx, next, c.clk.Now())
	if raw := cc.hr.take(); next.err == nil {
		next.health = foldHealth(prev.health, raw, now)
		next.suspects = foldSuspects(prev.suspects, next, c.workerGroupOf(next), now)
		next.unassignedSince, next.unassignedAtLeast = foldUnassigned(prev, next, now)
		next.unassignedDelay = foldUnassignedDelay(prev, next, c.workerGroupOf(next))
		next.unassignedDue = foldUnassignedDue(prev, next, c.workerGroupOf(next), now)
	}
	cc.mu.Lock()
	cc.last = next
	cc.mu.Unlock()
	c.journalConnect(ctx, cc, next)
}

// readConnect asks Connect for its version, its connectors and, now and then, the
// topics of each. It gives the reading that results from base, and leaves prev, the
// one before, as it is.
func (c *Cluster) readConnect(ctx context.Context, cc *connectCluster, prev, base connectReading) (connectReading, error) {
	info, err := cc.client.Info(ctx)
	if err != nil {
		return prev, err
	}
	list, err := cc.client.Connectors(ctx)
	if err != nil {
		return prev, err
	}
	next := base
	next.err, next.info, next.list, next.ok, next.okAt = nil, info, list, true, base.at
	next.topics = make(map[string][]string, len(list))
	next.topicsAt = make(map[string]int64, len(list))
	next.topicsFailed = map[string]bool{}
	next.failedSince = map[string]int64{}
	var ask []int
	for i, cn := range list {
		if cn.Failed() {
			next.failedSince[cn.Name] = cmp.Or(prev.failedSince[cn.Name], next.at)
		}
		if at, known := prev.topicsAt[cn.Name]; known && next.at-at < topicsEvery.Milliseconds() {
			next.topics[cn.Name], next.topicsAt[cn.Name] = prev.topics[cn.Name], at
		} else {
			ask = append(ask, i)
		}
	}
	// Each connector that is due is asked for its topics. Connect may have nothing to
	// say (a cluster older than the route, a connector gone since the list): the
	// settings of the connector name them then. Any other failure is tried again at
	// the next reading, with the topics known meanwhile.
	type said struct {
		topics []string
		err    error
	}
	answers := make([]said, len(ask))
	var cursor atomic.Int64
	var wg sync.WaitGroup
	for range min(connectWorkers, len(ask)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				k := int(cursor.Add(1)) - 1
				if k >= len(ask) {
					return
				}
				answers[k].topics, answers[k].err = cc.client.Topics(ctx, list[ask[k]].Name)
			}
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return prev, err
	}
	for k, i := range ask {
		name := list[i].Name
		if a := answers[k]; a.err == nil || connect.NotFound(a.err) {
			next.topics[name] = a.topics
			// Connect lists the topics a source writes to once it has written to them: a
			// connector that works on nothing yet (found on a real Connect, a source that has
			// produced no record) is asked again at the next reading, not in topicsEvery.
			if a.err != nil || len(topicsOfConnector(list[i], a.topics)) > 0 {
				next.topicsAt[name] = next.at
			}
		} else {
			next.topics[name], next.topicsFailed[name] = prev.topics[name], true
		}
	}
	// The offsets of the sources come last: a reading cut short keeps what it has, and the offsets it did not reach.
	c.readSourceOffsets(ctx, cc, &prev, &next)
	// The plugins come after everything else, and under their own budget: Connect that does not answer them does not make it unreachable.
	c.readPlugins(ctx, cc, &next)
	return next, nil
}

// failureStart gives the start of the trace of a connector that failed: its own,
// or the one of its first task that failed.
func failureStart(cn connect.Connector) string {
	if cn.State == connect.Failed && cn.Trace != "" {
		return connect.TraceStart(cn.Trace)
	}
	for _, t := range cn.Tasks {
		if t.State == connect.Failed {
			return connect.TraceStart(t.Trace)
		}
	}
	return ""
}

// connectIssues says what is wrong with the Connect clusters, as they were last
// read: a connector or a task that failed, a cluster that does not answer. A
// cluster that does not answer keeps the problems it had.
func (c *Cluster) connectIssues() []diag.Issue {
	var out []diag.Issue
	for _, cc := range c.connects {
		rd, name := cc.snapshot(), cc.cfg.Name
		if rd.err != nil {
			out = append(out, diag.Issue{ID: diag.KindConnectUnreachable + ":" + name, Kind: diag.KindConnectUnreachable, Severity: diag.Info,
				Subject: name, Total: 1, Detail: cut(rd.err.Error(), 300), Since: rd.downSince})
		}
		for _, cn := range rd.list {
			if !cn.Failed() {
				continue
			}
			subject := name + "/" + cn.Name
			out = append(out, diag.Issue{ID: diag.KindConnectorFailed + ":" + subject, Kind: diag.KindConnectorFailed, Severity: diag.Warn,
				Subject: subject, Counts: diag.Counts{FailedTasks: cn.FailedTasks()}, Total: 1, Detail: failureStart(cn), Since: rd.failedSince[cn.Name], Cause: causeCodeOf(cn)})
		}
		out = append(out, dlqIssues(name, rd)...)
		out = append(out, workerIssues(name, rd)...)
	}
	return out
}

// connectorTopics gives the topics of every connector, destination or source, by the subject of its problem (cluster/name), as
// the last reading of each Connect cluster holds them: nothing is asked of Connect.
func (c *Cluster) connectorTopics() map[string][]string {
	out := map[string][]string{}
	for _, cc := range c.connects {
		rd := cc.snapshot()
		for _, cn := range rd.list {
			out[cc.cfg.Name+"/"+cn.Name] = topicsOfConnector(cn, rd.topics[cn.Name])
		}
	}
	return out
}

// connectorGroups gives the consumer group of each connector (as connectorTopics keys it), as its configuration sets it.
func (c *Cluster) connectorGroups() map[string]string {
	out := map[string]string{}
	for _, cc := range c.connects {
		for _, cn := range cc.snapshot().list {
			out[cc.cfg.Name+"/"+cn.Name] = groupOf(cn)
		}
	}
	return out
}

// cut keeps the first n characters of s.
func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// bySeverity orders issues, the worst first, keeping the order of those that are
// as bad.
func bySeverity(items []diag.Issue) {
	slices.SortStableFunc(items, func(a, b diag.Issue) int {
		switch {
		case diag.Worse(a.Severity, b.Severity):
			return -1
		case diag.Worse(b.Severity, a.Severity):
			return 1
		}
		return 0
	})
}

// followConnect reads the Connect clusters of a cluster now, then every
// connectEvery, until ctx ends.
func (r *Registry) followConnect(ctx context.Context, c *Cluster) {
	for {
		func() {
			defer func() {
				if p := recover(); p != nil {
					r.log.Error("connect: the reading broke", "cluster", c.Cfg.ID, "panic", p)
				}
			}()
			c.readConnects(ctx, true)
		}()
		select {
		case <-ctx.Done():
			return
		case <-c.connectWait():
		}
	}
}

// connectWait waits for the next reading of the Connect clusters of a cluster. It runs on the clock of the cluster, the one that dates
// the readings and that measures the stretch without reading a gap: on a cluster that replays its past at a speed, the clock goes faster
// than the real one, and a reading every 30 real seconds would be one every 2 minutes for the journal, and a gap each time.
func (c *Cluster) connectWait() <-chan time.Time { return c.clk.After(connectEvery) }

// --- routes ----------------------------------------------------------------------

func registerConnect(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/connect", api.Reader, h.connectList)
	s.Handle("GET /api/v1/clusters/{id}/connect-health", api.Reader, h.connectHealth)
	s.Handle("GET /api/v1/clusters/{id}/connect/{connect}/{connector}", api.Reader, h.connectDetail)
	s.Handle("GET /api/v1/clusters/{id}/connect/{connect}/{connector}/history", api.Reader, h.connectHistory)
	s.Handle("GET /api/v1/clusters/{id}/connect/{connect}/{connector}/recurrence", api.Reader, h.connectRecurrence)
	registerConnectPlugins(s, h)
}

// connectOf resolves {id} for a route of Connect: a cluster that declares
// none answers 404 no_connect.
func (h *handlers) connectOf(w http.ResponseWriter, r *http.Request) (*Cluster, bool) {
	c, ok := h.cluster(w, r)
	if !ok {
		return nil, false
	}
	if len(c.connects) == 0 {
		h.s.Fail(w, r, api.Error(http.StatusNotFound, "no_connect", "this cluster has no Kafka Connect"))
		return nil, false
	}
	return c, true
}

// connectError turns what Connect did into an answer: 404 for a connector it
// does not have, 502 with its reason for the rest (unreachable, a fault).
func connectError(err error) error {
	var he *connect.Error
	switch {
	case connect.NotFound(err):
		return api.NotFound(err.Error())
	case connect.Unreachable(err):
		return api.Error(http.StatusBadGateway, "connect_unreachable", err.Error())
	case errors.As(err, &he):
		return api.Error(http.StatusBadGateway, "connect_error", err.Error())
	}
	return err
}

// Health, the state of a connector as one word for a filter: what failed first.
const (
	healthFailed  = "FAILED"
	healthOther   = "OTHER"
	healthPaused  = "PAUSED"
	healthRunning = "RUNNING"
)

// healthRank orders the healths in a list, what is wrong first.
var healthRank = map[string]int{healthFailed: 0, healthOther: 1, healthPaused: 2, healthRunning: 3}

// healthOf says where a connector stands: failed, itself or by a task, paused,
// running (it and all its tasks), or in between (unassigned, restarting, stopped: of the
// connector, or of one of its tasks, which a worker that left leaves with nowhere to run;
// or running with no task at all, which moves nothing).
func healthOf(cn connect.Connector) string {
	switch {
	case cn.Failed():
		return healthFailed
	case cn.State == connect.Paused:
		return healthPaused
	case cn.State == connect.Running && len(cn.Tasks) > 0:
		for _, t := range cn.Tasks {
			if t.State != connect.Running {
				return healthOther
			}
		}
		return healthRunning
	}
	return healthOther
}

// connectorItem is a connector in a list.
type connectorItem struct {
	Connect string `json:"connect"`
	Name    string `json:"name"`
	// Type is source or sink.
	Type  string `json:"type"`
	Class string `json:"class"`
	// State is the one of the connector itself; Health tells FAILED when it or one
	// of its tasks failed, and is what the filter takes.
	State  string `json:"state"`
	Health string `json:"health"`
	// TaskStates counts its tasks by state.
	TaskStates map[string]int `json:"task_states"`
	// Topics are those it works on, at most topicsListed, and TopicsTotal how many.
	Topics      []string `json:"topics"`
	TopicsTotal int      `json:"topics_total"`
	// Group is the consumer group of a sink, when the cluster has it.
	Group string `json:"group,omitempty"`
	// Failures7d is how many times it failed in the 7 days before now, by the journal; Lag the lag of its group, as the list of the groups
	// gives it (nil: not read, or not a sink).
	Failures7d int    `json:"failures_7d"`
	Lag        *int64 `json:"lag,omitempty"`
	// Cause is the code of the probable cause that the trace of its failure shows, the deepest one recognised (see connect.Classify);
	// absent when it did not fail or no pattern is recognised in its trace.
	Cause string `json:"cause,omitempty"`
	// CauseText is what the trace of the first of what failed says in its own words; Setting the key of the configuration that
	// the cause is about. Both absent when not found.
	CauseText string `json:"cause_text,omitempty"`
	Setting   string `json:"setting,omitempty"`
	// FailedSince is when the oldest of what is failed now was seen to fail, Unix ms, by the marks of the journal;
	// FailedSinceAtLeast says that it was failed already at the first reading. Absent: not failed, or never kept.
	FailedSince        int64 `json:"failed_since,omitempty"`
	FailedSinceAtLeast bool  `json:"failed_since_at_least,omitempty"`
	// TaskList is its tasks, without their traces; the detail has them with, under the same name.
	TaskList []connectItemTask `json:"tasks"`
	// Outside is the system at the other end of it; absent for a connector never read.
	Outside *outsideOut `json:"outside,omitempty"`
	// BehindMs is the estimated age of the oldest message the group of a sink has not read, over its partitions, 0 when
	// nothing waits; nil when it is not dated. For the connectors of the page and the detail.
	BehindMs *int64 `json:"behind_ms,omitempty"`
	// Week is its last 7 days, when the list is asked for them (week=1); absent when not asked or not wholly read.
	Week []weekSegment `json:"week,omitempty"`
	// DLQ is the dead letter queue of a sink that names one (nil for a source and for a sink with none): its hours, for the list.
	DLQ *connectDLQOut `json:"dlq,omitempty"`
	// cn is the connector, for the queue computed once the page is cut (not part of the answer).
	cn connect.Connector
}

// connectItemTask is a task of a connector in a list.
type connectItemTask struct {
	ID                 int    `json:"id"`
	State              string `json:"state"`
	Worker             string `json:"worker,omitempty"`
	FailedSince        int64  `json:"failed_since,omitempty"`
	FailedSinceAtLeast bool   `json:"failed_since_at_least,omitempty"`
}

// groupOf names the consumer group of a sink: the one it sets, connect-<name> by
// default. Empty for a source.
func groupOf(cn connect.Connector) string { return cn.Group() }

// topicsOfConnector joins what the settings of a connector name and what Connect
// says it works on, sorted. A connector that has none yet (a source that has produced
// nothing) has an empty list, which the interface reads: never null.
func topicsOfConnector(cn connect.Connector, known []string) []string {
	out := []string{}
	for _, t := range strings.Split(cn.Config["topics"], ",") {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	out = append(out, known...)
	slices.Sort(out)
	return slices.Compact(out)
}

func (c *Cluster) connectorItem(connectName string, cn connect.Connector, known []string, topo *source.Topology) (connectorItem, []string) {
	it := connectorItem{Connect: connectName, Name: cn.Name, Type: cn.Type, Class: cn.Class, State: cn.State, Health: healthOf(cn), TaskStates: map[string]int{}, CauseText: causeTextOf(cn), Outside: outsideOf(cn)}
	if cause := causeOf(cn); cause != nil {
		it.Cause, it.Setting = cause.Code, settingOf(cn, *cause)
	}
	it.TaskList = make([]connectItemTask, len(cn.Tasks))
	for i, t := range cn.Tasks {
		it.TaskStates[t.State]++
		it.TaskList[i] = connectItemTask{ID: t.ID, State: t.State, Worker: t.Worker}
	}
	topics := topicsOfConnector(cn, known)
	it.TopicsTotal = len(topics)
	it.Topics = topics[:min(len(topics), topicsListed)]
	if g := groupOf(cn); g != "" && topo != nil && topo.Group(g) != nil {
		it.Group = g
	}
	return it, topics
}

// connectClusterOut is a Connect cluster in the list: its version, and whether
// it answered the last time it was asked.
type connectClusterOut struct {
	Name      string `json:"name"`
	Version   string `json:"version,omitempty"`
	Reachable bool   `json:"reachable"`
	// Err is why it did not answer; what is shown of it is then the last state known.
	Err        string `json:"err,omitempty"`
	Connectors int    `json:"connectors"`
	Failed     int    `json:"failed"`
	// Managed is what the configuration says of who drives the connectors: repository, none, or empty (not known).
	Managed string `json:"managed,omitempty"`
	// VersionGates say which gestures this version of Connect has (all of them when the version is not known).
	VersionGates versionGates `json:"version_gates"`
	// At is when it was read, Unix ms; 0 when it never was.
	At int64 `json:"at"`
	// Reading says that it was never read: the first reading is under way, and there is nothing to show yet. Reason
	// is, when it did not answer, a class of why (unreachable, rebalancing, error, not_started), for the screen to word.
	Reading bool   `json:"reading,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

// connectListOut is the answer of the list: the Connect clusters, the counts of
// the connectors by health under the filters but the health, and a page of them.
type connectListOut struct {
	// Reading says that none of the Connect clusters was ever read: the first reading is under way.
	Reading  bool                `json:"reading,omitempty"`
	Clusters []connectClusterOut `json:"clusters"`
	Counts   map[string]int      `json:"counts"`
	// Types counts the connectors by type (source, sink) under every filter but the type; Classes the most common classes, under every filter
	// but the class, and OtherClasses how many are of the others.
	Types        map[string]int `json:"types"`
	Classes      []classCount   `json:"classes"`
	OtherClasses int            `json:"other_classes"`
	// Totals are those of all the connectors, before any filter, sort or page.
	Totals connectTotals `json:"totals"`
	api.Page[connectorItem]
}

func (h *handlers) connectList(w http.ResponseWriter, r *http.Request) {
	c, ok := h.connectOf(w, r)
	if !ok {
		return
	}
	f, err := connectFiltersOf(r)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	var snap *collector.Snapshot
	var topo *source.Topology
	if c.coll != nil {
		latest := c.coll.Latest()
		snap, topo = &latest, latest.Topology
	}
	out := connectListOut{Clusters: []connectClusterOut{}, Counts: map[string]int{"ALL": 0, healthFailed: 0, healthPaused: 0, healthRunning: 0, healthOther: 0}, Types: map[string]int{connect.Source: 0, connect.Sink: 0}}
	classes := map[string]int{}
	// The topics each group of a sink is there to read, its dead letter queues aside.
	read := map[string][]string{}
	var items []connectorItem
	tried := false
	shares := c.dlqShares()
	for _, cc := range c.connects {
		rd := cc.snapshot()
		co := connectClusterOut{Name: cc.cfg.Name, Version: rd.info.Version, Reachable: rd.tried && rd.err == nil, Connectors: len(rd.list), At: rd.okAt, Reading: !rd.tried, Managed: cc.cfg.Managed, VersionGates: gatesOf(rd.info.Version)}
		if rd.err != nil {
			co.Err, co.Reason = rd.err.Error(), connecthistory.Reason(rd.err)
			if cc.client == nil {
				co.Reason = connecthistory.ReasonNotStarted
			}
		}
		tried = tried || rd.tried
		var failures map[string]int
		if f.only == "" || f.only == cc.cfg.Name {
			failures = c.failures7d(r.Context(), cc.cfg.Name)
		}
		marks := c.failedMarks(r.Context(), cc.cfg.Name)
		var groups []source.Group
		if topo != nil {
			groups = topo.Groups
		}
		out.Totals.addWorkers(groups, rd.list)
		lagsOf := map[string][]diag.GroupLag{}
		if c.coll != nil && snap != nil {
			for _, l := range c.coll.Live().Lags {
				lagsOf[l.Group] = append(lagsOf[l.Group], l)
			}
		}
		for _, cn := range rd.list {
			if cn.Failed() {
				co.Failed++
			}
			it, topics := c.connectorItem(cc.cfg.Name, cn, rd.topics[cn.Name], topo)
			it.sayFailedSince(marks[cn.Name], cn)
			it.Lag = sinkLagOf(it, snap, lagsOf[it.Group])
			if it.Group != "" {
				dlq := dlqTopicOf(cn)
				read[it.Group] = append(read[it.Group], slices.DeleteFunc(slices.Clone(topics), func(t string) bool { return t == dlq })...)
			}
			out.Totals.add(it)
			if f.only != "" && cc.cfg.Name != f.only {
				continue
			}
			switch {
			case f.text != "" && !strings.Contains(strings.ToLower(it.Name), f.text) && !strings.Contains(strings.ToLower(it.Class), f.text) &&
				!slices.ContainsFunc(topics, func(t string) bool { return strings.Contains(strings.ToLower(t), f.text) }):
				continue
			case f.topic != "" && !slices.Contains(topics, f.topic):
				continue
			case f.group != "" && groupOf(cn) != f.group:
				continue
			}
			it.cn = cn
			it.Failures7d = failures[cc.cfg.Name+"/"+cn.Name]
			typeOK, classOK := f.typ == "" || it.Type == f.typ, f.class == "" || it.Class == f.class
			healthOK := len(f.healths) == 0 || slices.Contains(f.healths, it.Health)
			if typeOK && classOK {
				out.Counts["ALL"]++
				out.Counts[it.Health]++
			}
			if typeOK && healthOK {
				classes[it.Class]++
			}
			if classOK && healthOK {
				out.Types[it.Type]++
			}
			if typeOK && classOK && healthOK {
				items = append(items, it)
			}
		}
		out.Clusters = append(out.Clusters, co)
	}
	// Nothing was ever tried: the first reading is under way. What was tried without success says why in its cluster.
	out.Reading = !tried
	out.Classes, out.OtherClasses = topClasses(classes)
	sortConnectors(items, f.sortBy)
	page, err := api.Paginate(r, items)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// The queue (the sinks that share it) is computed for the connectors of the page only, and its names are bounded.
	var behind func(group, topic string, p int32) (int64, bool)
	if snap != nil {
		behind = c.behindOf(&view{Snapshot: *snap})
	}
	if worst := out.Totals.Worst; worst != nil && out.Totals.late(worst.group) {
		worst.BehindMs = wholeBehind(worst.group, read[worst.group], snap, behind)
	}
	for group := range out.Totals.counted {
		out.Totals.addAge(group, wholeBehind(group, read[group], snap, behind))
	}
	for i := range page.Items {
		page.Items[i].BehindMs = wholeBehind(page.Items[i].Group, read[page.Items[i].Group], snap, behind)
		if it := &page.Items[i]; dlqTopicOf(it.cn) != "" {
			it.DLQ = c.dlqOutFrom(shares, it.Connect, it.cn)
			it.DLQ.SharedWith = it.DLQ.SharedWith[:min(len(it.DLQ.SharedWith), dlqSharedShown)]
		}
	}
	if r.URL.Query().Get("week") == "1" {
		for _, cc := range c.connects {
			var names []string
			for _, it := range page.Items {
				if it.Connect == cc.cfg.Name {
					names = append(names, it.Name)
				}
			}
			if len(names) == 0 {
				continue
			}
			week := c.weekOf(r.Context(), cc, names)
			for i := range page.Items {
				if it := &page.Items[i]; it.Connect == cc.cfg.Name {
					it.Week = week[it.Name]
				}
			}
		}
	}
	out.Page = page
	api.WriteJSON(w, http.StatusOK, out)
}

// connectTaskOut is a task of a connector in its detail.
type connectTaskOut struct {
	connectItemTask
	Trace string `json:"trace,omitempty"`
	// CauseText is what the trace says in its own words, for a task that failed.
	CauseText string `json:"cause_text,omitempty"`
}

// connectorOut is a connector, read from Connect when it is asked for.
type connectorOut struct {
	connectorItem
	Worker string `json:"worker,omitempty"`
	// Trace is the failure of the connector itself, when it failed.
	Trace string           `json:"trace,omitempty"`
	Tasks []connectTaskOut `json:"tasks"`
	// Config is its configuration, the secrets masked.
	Config map[string]string `json:"config"`
	// AllTopics are all the topics it works on, TopicsTotal being how many.
	AllTopics []string `json:"all_topics"`
	// At is when it was read, Unix ms.
	At int64 `json:"at"`
	// Reading says that Connect was never read: the first reading is under way, and the rest is empty.
	Reading bool `json:"reading,omitempty"`
	// Managed is that of its Connect cluster (see connectClusterOut).
	Managed string `json:"managed,omitempty"`
	// Offsets are those of a source, as the last reading of the background has them; nil for a sink, whose positions are those of its group.
	Offsets *connectOffsetsOut `json:"offsets,omitempty"`
	// Causes are the probable causes that the traces of its failures show, by task (-1: the connector itself), the deepest first. The
	// line recognised is for the screen only: the assistant gets the code and the class of the exception.
	Causes []connectCauseOut `json:"causes"`
	// Sink is the group of a sink as the collection last read it; nil for a source.
	Sink *connectSinkOut `json:"sink,omitempty"`
	// Flows is, by topic of the connector, what the collection saw of it (connect_flow.go); from the series, never from Connect.
	Flows []connectFlowOut `json:"flows"`
	// ReadersCut is how many topics have their readers left out, and Others counts the other groups that read them (readers=1 only,
	// connect_readers.go).
	ReadersCut int            `json:"readers_cut,omitempty"`
	Others     *connectOthers `json:"others,omitempty"`
	// FirstLoss is the nearest loss of a sink over all its topics (readers=1); absent when nothing waits.
	FirstLoss *diag.RetentionLeftOut `json:"first_loss,omitempty"`
	// Producers is how many distinct producers write to the topics of a sink (readers=1); absent when not known.
	Producers *int `json:"producers,omitempty"`
}

// connectDetail serves one connector from the last reading of Connect, as the list does: it asks Connect for nothing.
// The one exception is for the person who has just acted on the connector (settle=1, an operator's): Connect changes the
// state a moment after it answers, and the screen follows the gesture by reading the connector now.
func (h *handlers) connectDetail(w http.ResponseWriter, r *http.Request) {
	c, ok := h.connectOf(w, r)
	if !ok {
		return
	}
	cc := c.connectNamed(r.PathValue("connect"))
	if cc == nil {
		h.s.Fail(w, r, api.NotFound("unknown Kafka Connect cluster"))
		return
	}
	if cc.client == nil {
		h.s.Fail(w, r, api.Error(http.StatusBadGateway, "connect_unreachable", "Kafka Connect not started: "+cc.err.Error()))
		return
	}
	var topo *source.Topology
	if c.coll != nil {
		topo = c.coll.Latest().Topology
	}
	name := r.PathValue("connector")
	if r.URL.Query().Get("settle") == "1" {
		if !h.operates(w, r, c.Cfg.ID) {
			return
		}
		h.connectDetailLive(w, r, c, cc, name, topo)
		return
	}
	rd := cc.snapshot()
	if !rd.tried {
		api.WriteJSON(w, http.StatusOK, connectorOut{Managed: cc.cfg.Managed, Reading: true, Causes: []connectCauseOut{}, Tasks: []connectTaskOut{}, Config: map[string]string{}, AllTopics: []string{}, Flows: []connectFlowOut{}, connectorItem: connectorItem{Connect: cc.cfg.Name, Name: name, Topics: []string{}, TaskStates: map[string]int{}}})
		return
	}
	i := slices.IndexFunc(rd.list, func(x connect.Connector) bool { return x.Name == name })
	switch {
	case i < 0 && !rd.ok:
		h.s.Fail(w, r, connectError(rd.err))
		return
	case i < 0:
		h.s.Fail(w, r, api.NotFound("unknown connector"))
		return
	}
	out := c.connectorOutOf(cc.cfg.Name, rd.list[i], rd.topics[name], topo, rd.okAt)
	out.Offsets = rd.offsetsOut(rd.list[i])
	c.fillReadDetail(r.Context(), &out, rd.list[i])
	c.fillFlowReaders(r.Context(), &out, rd.list[i], r.URL.Query().Get("readers") == "1")
	api.WriteJSON(w, http.StatusOK, out)
}

// connectDetailLive reads the connector from Connect itself, and has the reading made again when it differs from the last one,
// so that the list, the problems and the journal follow what this screen sees.
func (h *handlers) connectDetailLive(w http.ResponseWriter, r *http.Request, c *Cluster, cc *connectCluster, name string, topo *source.Topology) {
	ctx := r.Context()
	cn, err := cc.client.Connector(ctx, name)
	if err != nil {
		h.s.Fail(w, r, connectError(err))
		return
	}
	if !cc.snapshot().holds(cn) {
		rctx, cancel := context.WithTimeout(context.WithValue(ctx, noOffsetsKey{}, true), connectSettle)
		c.refreshConnect(rctx, cc, true)
		cancel()
	}
	// A cluster older than the route has no topics to say; the settings name them.
	known, err := cc.client.Topics(ctx, cn.Name)
	if err != nil && !connect.NotFound(err) {
		h.s.Fail(w, r, connectError(err))
		return
	}
	out := c.connectorOutOf(cc.cfg.Name, cn, known, topo, c.clk.Now().UnixMilli())
	out.Offsets = cc.snapshot().offsetsOut(cn) // the last reading of the background: /offsets is never asked here
	c.fillReadDetail(r.Context(), &out, cn)
	api.WriteJSON(w, http.StatusOK, out)
}

// connectorOutOf is the detail of a connector as it was read at at.
func (c *Cluster) connectorOutOf(connectName string, cn connect.Connector, known []string, topo *source.Topology, at int64) connectorOut {
	it, topics := c.connectorItem(connectName, cn, known, topo)
	out := connectorOut{connectorItem: it, Worker: cn.Worker, Trace: cn.Trace, Config: cn.Config, AllTopics: topics, At: at, Tasks: make([]connectTaskOut, len(cn.Tasks))}
	if cc := c.connectNamed(connectName); cc != nil {
		out.Managed = cc.cfg.Managed
	}
	if out.Config == nil {
		out.Config = map[string]string{}
	}
	out.Causes = causesOf(cn)
	out.DLQ = c.dlqOutOf(connectName, cn)
	for i, t := range cn.Tasks {
		out.Tasks[i] = connectTaskOut{connectItemTask: it.TaskList[i], Trace: t.Trace}
		if t.State == connect.Failed {
			out.Tasks[i].CauseText = connect.Words(t.Trace)
		}
	}
	return out
}

// simulatedConnect says whether the cluster declares a Connect cluster that
// Koncierge simulates.
func simulatedConnect(cfg config.Cluster) bool {
	return slices.ContainsFunc(cfg.Connect, func(cn config.Connect) bool { return cn.Sim })
}
