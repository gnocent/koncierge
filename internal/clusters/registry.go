// Package clusters keeps every configured cluster: its source (Kafka or
// simulator), its history store, its collector, and answers the API with
// the latest reading or the stored state at a date.
package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/clock"
	"koncierge/internal/collector"
	"koncierge/internal/config"
	connectfake "koncierge/internal/connect/fake"
	"koncierge/internal/diag"
	"koncierge/internal/export"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/masking"
	"koncierge/internal/model"
	"koncierge/internal/moves"
	"koncierge/internal/operations"
	"koncierge/internal/registry"
	"koncierge/internal/registry/decode"
	"koncierge/internal/registry/fake"
	"koncierge/internal/replay"
	"koncierge/internal/rules"
	"koncierge/internal/series"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// Cluster is one configured cluster.
type Cluster struct {
	// restarts is the count of the returns of each broker over 24 hours, read in the history once a capture (the seuil broker_restarts).
	stops    stopsMemo
	restarts restartsMemo
	// replicaGrowth is what the tab Replicas of a broker compares with (broker_replicas.go).
	replicaGrowth sharedMemo[growthKey, comparison]
	// brokerChangesMemo keeps what touched a broker over a period (broker_changes.go).
	brokerChangesMemo sharedMemo[changesKey, brokerChangesRead]
	// replicaLate keeps the dates of the copies out of the ISR (same file).
	replicaLate sharedMemo[lateKey, map[string]int64]
	// rebalanceJournal keeps the counted rebalances of the journal, by group, that complete the hour of the groups (rebalance_journal.go).
	rebalanceJournal sharedMemo[journalKey, journalRebalances]
	Cfg              config.Cluster

	// counts is the memo of the morning check: the findings by severity of the topology read at counts.At.
	countsMu sync.Mutex
	counts   *morningConfig

	// logWaits is, by line of levels, why the last attempt of the return waited when the line itself does not say (the journal refused).
	logWaits sync.Map

	src   source.Source
	hist  *store.History
	coll  *collector.Cluster
	moves *moves.Runner
	// outside keeps the readings of the reassignments that no job of Koncierge started (outside.go), in memory only.
	outside moves.OutsideTrack
	ops     *operations.Runner  // the operation declared on it (v31, F2), followed by the captures
	seen    *operations.Watcher // the restarts nobody declared (v32, F2b)
	replays *replay.Runner      // its replays of messages, apart from the moves: neither holds the other up
	clk     clock.Clock         // the time of its captures, a replay's own
	err     error               // why Open could not start it; the other clusters run without it

	// restoreFrom is the application at which the restorations are judged from at the next pass: the budget of a pass
	// stops where it ends, the next one goes on from there so that no application waits for ever.
	restoreFrom atomic.Int64
	// restorePurged is the date of the last purge of the old lines of the restorations.
	restorePurged atomic.Int64

	producers producerCache // the producers of the topics a flow showed lately
	rates     rateMemo      // the messages per second of its partitions, lately
	purges    purgeMemo     // the messages purged per second by retention, lately
	sums      summaries     // the spreads that a rebalance left, by job and capture
	named     namedMemo     // the follower each slow broker waited for at the last pass of the rules, by limit (writes_rule.go)
	writes    writeMemo     // the marks of the last write of its partitions and topics
	reads     readMemo      // the marks of the last read of its pairs group|topic (lastread.go)
	batches   batchMemo     // the last count of the batches of each topic (K-33), in memory only
	topoMemo  topoMemo      // the answers of the topology of the consumers for the latest reading
	cols      columnsMemo   // what the list of the topics draws from them, for the latest reading
	eager     eagerMemo     // the rebalances of the day counted by group, for the note on the assignor
	warming   warmMemo      // the reading of those series together, when one is under way
	retention retentionMemo // the corridor of retention of the groups of the problem retention_risk, lately
	// commitDates dates the message each partition of a topic is about to hand to a group; nil: as the collector
	// remembers it. A field so that a test says what the marks hold.
	commitDates func(group, topic string) map[int32]collector.Bracket
	// foldSeries reads the series of the curves of a flow; nil: as the collector does. A field so that a test makes the
	// reading fail while the rest of the store answers, or counts what is read.
	foldSeries func(ctx context.Context, kind string, keys []string, step int32, from, to int64, emit func(key string, b series.Block)) error
	curves     flowSeriesMemo // the curves of the flows served lately, by query and window

	// health says what the collection could not do; nil: as the collector has it. A field so that a test says that the disk is full.
	health func() collector.Health

	// The purge rates are read in the background, a reading at a time, until the cluster is closed.
	bgCtx        context.Context
	bgStop       context.CancelFunc
	bgWG         sync.WaitGroup
	bgMu         sync.Mutex // makes the stop and the start of a task one at a time (see background)
	purgeWarming atomic.Bool

	sec securityCache // its ACLs, accounts and quotas, as read lately

	schemas    *registry.Client // its Schema Registry; nil when it declares none
	schemasErr error            // why that client could not be built (a CA file, a certificate)
	schemaTx   schemaTexts      // the texts of the versions that a screen asked for lately (schema_text.go)
	decoder    *decode.Decoder  // reads the messages in the wire format of that registry; nil with none
	keysBusy   atomic.Bool      // an analysis of the keys is on (one at a time, keys_route.go)
	analyses   analysisMemo     // the summaries of the structure of the last readings (analysis_memo.go)

	connects []*connectCluster            // its Kafka Connect clusters, in the order of the configuration
	audits   atomic.Pointer[auditTrail]   // the audit trail, where the gestures on its connectors are found (rewinds.go); nil before it is given
	teamsRef *atomic.Pointer[model.Teams] // the teams of the registry, for the alerts: shared, read while they are replaced; none: nil

	satDays    atomic.Int32 // alerts.saturation_days: 0 turns the projection of the disks off
	diskTarget atomic.Int32 // alerts.disk_target of this cluster, in percent
	abandoned  atomic.Int32 // alerts.abandoned_days: 0 never sets a stopped group aside
	// unprojected is how many groups of unknown age the last projection of the retention left unread (retention.go).
	unprojected  atomic.Int32
	sat          satCache                               // that projection, read again every five minutes at most
	silent       silentMemo                             // the topics usually written to, for the problem producer_silent
	silentCfg    atomic.Pointer[config.ProducerSilent]  // alerts.producer_silent; nil: the defaults
	partCfg      atomic.Pointer[config.Partitioning]    // alerts.partitioning; nil: the defaults
	futureCfg    atomic.Pointer[time.Duration]          // alerts.future_timestamp.ahead; nil: the default
	partMemo     partMemo                               // the verdicts of the partitioning, kept by capture
	usual        usualMemo                              // the usual values of the topics and the groups, read in the background
	streamsStore *store.Store                           // where the restorations seen are kept (nil: none are kept)
	streamsMemo  streamsMemo                            // the last pass of the Kafka Streams applications, made in the background
	usualZone    *time.Location                         // the zone of the hours of the day; nil: that of the server
	computes     atomic.Pointer[func(kind string) bool] // whether the diagnosis makes a kind of shipped problem here (the engine's cuts); nil: by the defaults
	rules        atomic.Pointer[ruleSet]                // the thresholds of alerts.rules that are about this cluster; nil: none
	replay       replayMemo                             // what its rules would have done over its history, made in the background
	log          *slog.Logger

	certProblem certProblem // alerts.certificates, and when cert_expiring was first seen (certs.go)

	fleet atomic.Pointer[fleetMemo] // what the last pass of the alerts found, for the home screen (fleet.go); nil before it
	// remedies is what the last pass that read the cluster says to do about its problems (remedies_routes.go), kept after the cluster
	// stops answering, with its date; nil before the first such pass.
	remedies atomic.Pointer[remedySet]
	// preferredSince is since when each partition has its leader away from its preferred replica, in ms of the clock of the cluster (preferred.go).
	preferredAt preferredDates
	// unbalanced is since when each group has been unbalanced, without a break (group_issues.go).
	unbalanced unbalancedWatch
	// failingSince is when the pass of the alerts began to fail, in ms of the clock of the cluster, without a success since:
	// the memo is then the last one that went through, and the home screen says so (fleet.go). 0: it goes through.
	failingSince atomic.Int64
	// readersUnread says that the last pass could not tell who reads the topics: it raises no no_reader, and ends none.
	readersUnread atomic.Bool
	// resumeChecked says that the first pass of the alerts of this run looked for a stop of Koncierge before it (observe).
	resumeChecked atomic.Bool
	ivs           issueTrack    // its open intervals of problems, in memory (fleet_intervals.go)
	startedAt     int64         // when this run opened it, Unix ms of its clock
	probe         registryProbe // the last probe of its Schema Registry, every minute (registry_probe.go)
	schemaSt      schemaState   // what the last passes read of that registry (schema_state.go)
	schemaHist    schemaHistory // the reader of the topic where it keeps its schemas (schema_history.go)
	flowRates     ratesMemo     // the rates of its block, kept for five minutes (fleet_rates.go)
	weekRates     ratesMemo     // those of 7 days, kept for an hour
	levelMemo     levelsMemo    // the strip of the levels of the home screen (fleet_levels.go)
	bands         bandMemo      // the band of the health of its block, kept for a minute (fleet_blocks.go)

	unevenMemo topoMemo // the brokers, machines and racks apart from their peers (broker_lot.go)
	adviceMemo topoMemo // what the advice of the brokers, machines and racks rests on (advice_index.go)
	exposeMemo topoMemo // the loss of failure domains, for the latest topology alone
	ledMemo    topoMemo // the leaders of each broker just before a departure, for the latest topology alone
	// who led what before a reading, for every scope of the activity (through_leaders.go), and the same at past dates
	ledOverMemo, ledOverPastMemo topoMemo
	exchangeMemo                 topoMemo     // who exchanges with whom, by unit, for the latest reading of the topology and of the offsets
	goneMemo                     topoMemo     // the deletions of the journal, read once per reading (notes_gone.go)
	courses                      courseMemory // the captures of the courses of operations (operations_course.go)
}

// teamsNow is the teams in force (nil: none).
func (c *Cluster) teamsNow() *model.Teams {
	if c.teamsRef == nil {
		return nil
	}
	return c.teamsRef.Load()
}

// Collector returns the collector (nil before Open).
func (c *Cluster) Collector() *collector.Cluster { return c.coll }

// History returns the stored history (nil before Open).
func (c *Cluster) History() *store.History { return c.hist }

// LayoutOf arranges the brokers of a reading by rack and machine.
func LayoutOf(topo *source.Topology, hosts config.Hosts) model.Layout {
	return layoutWith(topo, hosts, nil)
}

// layoutWith is LayoutOf with the dates of the brokers that the collection set aside.
func layoutWith(topo *source.Topology, hosts config.Hosts, stale map[int32]source.Stale) model.Layout {
	brokers := make([]model.Broker, 0, len(topo.Brokers))
	for _, b := range topo.Brokers {
		s := stale[b.ID]
		brokers = append(brokers, model.Broker{ID: b.ID, Host: b.Host, Port: b.Port, Rack: b.Rack, StaleSince: s.Since, ValuesAt: s.ValuesAt})
	}
	grouped, racks := model.GroupBrokers(brokers, hosts)
	return model.Layout{ClusterID: topo.ClusterID, Brokers: grouped, Racks: racks}
}

// Registry holds every configured cluster in configuration order.
type Registry struct {
	// diskTargets is alerts.disk_target as set, which tells the clusters that have an objective of their own.
	diskTargets  atomic.Pointer[config.DiskTarget]
	metricsToken string                             // server.metrics_token_file; empty: /metrics is open
	procedures   atomic.Pointer[[]config.Procedure] // alerts.procedures, in force without a restart (remedies_routes.go)
	list         []*Cluster
	byID         map[string]*Cluster
	// changedThresholds are the shipped thresholds whose setting changed while they sounded, by cluster: their alert is retired
	// without a message at the next retirement (RetireCutAlerts), the threshold starting again.
	// shippedRules are the shipped thresholds as the settings have them, for every cluster (the route of the rules says which a cluster follows).
	shippedRules      atomic.Pointer[[]*rules.Rule]
	changedMu         sync.Mutex
	changedThresholds map[string]map[string]bool
	clk               clock.Clock
	log               *slog.Logger
	// holdReplays: the clocks of the clusters that replay their past stand at their start until their first reading (HoldReplays).
	holdReplays bool
	alerts      *alerts.Engine // nil: nothing follows the problems
	msgStore    *store.Store   // the log of sent messages (set by Register); nil: none
	// finishPause waits between two tries to write the end of a line of the log (try: 1, 2...); nil: the real time. Tests give theirs.
	finishPause func(try int)
	export      *export.Runner // nil: nothing is sent out
	// teams and masker are replaced while the server runs (SetTeams, SetMasking), under what reads them: read them
	// with teamsNow and maskerNow. Nil: no team owns anything, no rule hides anything of the messages.
	teams   atomic.Pointer[model.Teams]
	teamCfg atomic.Pointer[[]config.Team] // the same teams as configured, for the channel each one is told on (never served whole: a webhook holds a secret)
	masker  atomic.Pointer[masking.Masker]
	// maskGone is closed when the masking changes, and a new one takes its place (see MaskingWatch).
	maskMu   sync.Mutex
	maskGone chan struct{}
	// approvals is where the requests for approval are kept: Run expires those that waited too long. Nil: none.
	approvals *store.Store
	events    *eventAlerts // the rules of alerts.events; nil: none
	// orgMemo keeps the grids of the lists over 7 days and more (heat_org_memo.go).
	orgMemo orgMemo
	// chronicleMem keeps the answers of the chronicle a minute (chronicle_assemble.go).
	chronicleMem chronicleCache
	lanesMem     lanesCache
	aroundMem    lanesCache // the lanes read for the audit of every cluster
}

// alertEvery is how often the problems of a cluster are compared with its
// alerts, a capture at the default pace.
const alertEvery = 30 * time.Second

// SetAlerts has Run follow the problems of every cluster.
func (r *Registry) SetAlerts(e *alerts.Engine) {
	r.alerts = e
	if e != nil {
		e.SetRuleFollowed(r.ruleFollowed)
		e.SetMeasures(func(cluster, alert string) []byte {
			c, ok := r.Get(cluster)
			if !ok {
				return nil
			}
			m := firstMeasures(c.measuresOf(alert))
			if len(m) == 0 {
				return nil
			}
			raw, _ := json.Marshal(m)
			return raw
		})
		e.SetExpected(func(cluster string, iss *diag.Issue) (alerts.Expectation, bool) {
			if c, ok := r.Get(cluster); ok && c.ops != nil {
				id, kind, ok := c.ops.Expects(iss)
				return alerts.Expectation{Operation: id, Kind: kind}, ok
			}
			return alerts.Expectation{}, false
		})
		e.SetExpectedLinked(func(cluster string, root, iss *diag.Issue) (alerts.Expectation, bool) {
			if c, ok := r.Get(cluster); ok && c.ops != nil {
				id, kind, ok := c.ops.ExpectsLinked(root, iss)
				return alerts.Expectation{Operation: id, Kind: kind}, ok
			}
			return alerts.Expectation{}, false
		})
		e.SetExpectedEvents(func(cluster string, ev store.Event) (alerts.Expectation, bool) {
			if c, ok := r.Get(cluster); ok && c.ops != nil {
				id, kind, ok := c.ops.ExpectsEvent(ev)
				return alerts.Expectation{Operation: id, Kind: kind}, ok
			}
			return alerts.Expectation{}, false
		})
	}
	for _, c := range r.list {
		if e == nil {
			c.computes.Store(nil)
			continue
		}
		id := c.Cfg.ID
		f := func(kind string) bool { return e.Computed(id, kind) }
		c.computes.Store(&f)
	}
}

// SetMasking gives the rules that hide fields of the messages from the callers
// that are not exempted.
func (r *Registry) SetMasking(rules []config.MaskRule, opts ...masking.Option) {
	r.maskMu.Lock()
	defer r.maskMu.Unlock()
	r.masker.Store(masking.New(rules, opts...))
	// After the new masker is in place: whoever took the channel before it is told, whoever takes it
	// from now on sees the new masker.
	if r.maskGone != nil {
		close(r.maskGone)
		r.maskGone = nil
	}
	// What was kept of the structure of the readings was read under the rules that are gone.
	for _, c := range r.list {
		c.analyses.clear()
	}
}

// MaskingWatch gives a channel that is closed when the masking changes: a reading that stays open
// (a live tail, an export) takes it BEFORE it takes its masking (maskView), and ends when it is
// closed, so that nothing that was opened under a rule goes on under another.
func (r *Registry) MaskingWatch() <-chan struct{} {
	r.maskMu.Lock()
	defer r.maskMu.Unlock()
	if r.maskGone == nil {
		r.maskGone = make(chan struct{})
	}
	return r.maskGone
}

// maskerNow is the masking in force.
func (r *Registry) maskerNow() *masking.Masker { return r.masker.Load() }

// SetTeams gives the teams that own the topics, the groups and the principals. It may be called while
// the server runs.
func (r *Registry) SetTeams(cfg []config.Team) {
	r.teams.Store(model.NewTeams(cfg))
	cp := slices.Clone(cfg)
	r.teamCfg.Store(&cp)
	for _, c := range r.list {
		c.topoMemo.drop()
	}
}

// teamsNow is the teams in force.
func (r *Registry) teamsNow() *model.Teams { return r.teams.Load() }

// runMoves gives every opened cluster what runs its jobs of moves.
func (r *Registry) runMoves(st *store.Store) {
	for _, c := range r.list {
		if c.coll != nil {
			c.moves = moves.New(c.Cfg.ID, c.src, st, func() *source.Topology { return c.coll.Latest().Topology }, c.clk, r.log)
			c.moves.GuardChange(c.changedNow)
			c.moves.GuardStart(c.awaiting)
			c.moves.MeasureEnd(c.measureEnd)
		}
	}
}

// runOperations gives every opened cluster what follows its declared operation: it reads the collection only, never the cluster.
func (r *Registry) runOperations(st *store.Store) {
	for _, c := range r.list {
		if c.coll == nil {
			continue
		}
		c.ops = operations.New(operations.Deps{
			Cluster: c.Cfg.ID, Store: st, Clock: c.clk, Log: r.log,
			EveryMs:  everyOr(c.Cfg.Collect.TopologyInterval, 30*time.Second),
			Interval: c.seenEvery,
			Input:    c.operationInput,
			Latest:   c.latestCaptureAt,
			Agents:   c.agentsAnswering,
			Around:   c.aroundOf(st),
			Usual:    c.usualStops,
		})
		c.seen = c.seenWatchOf(st)
		c.coll.SetReleaseStore(st) // the versions of the brokers are kept with the operations they are read for
	}
}

// latestCaptureAt is the date of the latest capture, 0 when there is none.
func (c *Cluster) latestCaptureAt() int64 {
	if t := c.coll.Latest().Topology; t != nil {
		return t.At
	}
	return 0
}

// lastReadAt is latestCaptureAt, else the last capture of the history that read the cluster: a restart in front of a cluster
// that does not answer must still say since when nothing is read.
func (c *Cluster) lastReadAt(ctx context.Context, now int64) int64 {
	if at := c.latestCaptureAt(); at != 0 || c.hist == nil {
		return at
	}
	if last, err := c.hist.CaptureAt(ctx, now); err == nil && last != nil {
		return last.TS
	}
	return 0
}

// operationInput is the latest capture, light: what the follow-up of an operation reads (the topology, the brokers ever seen,
// the hosts, those set aside), not the whole of the diagnosis. False when there is none.
func (c *Cluster) operationInput(ctx context.Context) (diag.Input, bool) {
	snap := c.coll.Latest()
	if snap.Topology == nil {
		return diag.Input{}, false
	}
	known, err := c.hist.KnownBrokers(ctx, snap.Topology.At)
	if err != nil {
		return diag.Input{}, false
	}
	return diag.Input{Topology: snap.Topology, Known: known, Hosts: c.Cfg.Hosts, Stale: snap.Stale}, true
}

// agentsAnswering are the brokers whose agent gave its last reading.
func (c *Cluster) agentsAnswering() map[int32]bool {
	out := map[int32]bool{}
	for _, b := range c.coll.Agents().Brokers {
		if id, err := strconv.Atoi(b.Name); err == nil && b.OK {
			out[int32(id)] = true
		}
	}
	return out
}

// New builds the registry; nothing is opened yet.
func New(cfgs []config.Cluster) *Registry {
	r := &Registry{byID: make(map[string]*Cluster, len(cfgs)), clk: clock.Real{}, log: slog.Default()}
	for _, cfg := range cfgs {
		c := &Cluster{Cfg: cfg, teamsRef: &r.teams}
		c.satDays.Store(config.DefaultSaturationDays)
		c.diskTarget.Store(config.DefaultDiskTarget)
		c.abandoned.Store(config.DefaultAbandonedDays)
		r.list = append(r.list, c)
		r.byID[cfg.ID] = c
	}
	return r
}

// List returns the clusters in configuration order.
func (r *Registry) List() []*Cluster { return r.list }

// Get returns the cluster with that ID.
func (r *Registry) Get(id string) (*Cluster, bool) {
	c, ok := r.byID[id]
	return c, ok
}

// replayBack gives how far back a replay starts: at least back, 30 s before
// the end of a slice of aggregates. Whatever the second the server starts,
// a scenario falls on the same slices and reads the same at the same date,
// with a first slice that holds a few samples.
func replayBack(now time.Time, back time.Duration) time.Duration {
	slice := time.Duration(collector.StepAgg) * time.Second
	start := now.Add(-back)
	aligned := start.Truncate(slice).Add(slice - 30*time.Second)
	if aligned.After(start) {
		aligned = aligned.Add(-slice)
	}
	return now.Sub(aligned)
}

// HoldReplays makes the clock of a cluster that replays its past (sim_replay) stand at its start, from its opening to its first reading: the
// opening of the clusters that follow, the setup of the server and the first readings of all the clusters at once then take none of the replay,
// whose first slice of aggregates keeps its 30 s and its point whatever the startup lasts. To be called before Open; without it the clocks run from their opening.
func (r *Registry) HoldReplays() { r.holdReplays = true }

// Open opens the source, the history and the collector of every cluster. A
// cluster that does not open stays failed without stopping the others; the
// instance only gives up when none opens.
func (r *Registry) Open(ctx context.Context, dataDir string, clk clock.Clock, log *slog.Logger) error {
	if clk != nil {
		r.clk = clk
	}
	if log != nil {
		r.log = log
	}
	var errs []error
	for _, c := range r.list {
		if c.err = r.open(ctx, c, dataDir); c.err != nil {
			r.log.Error("cluster not started", "cluster", c.Cfg.ID, "err", c.err)
			errs = append(errs, fmt.Errorf("cluster %s: %w", c.Cfg.ID, c.err))
		}
	}
	if len(errs) == len(r.list) {
		return errors.Join(errs...)
	}
	return nil
}

func (r *Registry) open(ctx context.Context, c *Cluster, dataDir string) error {
	clk := r.clk
	if c.Cfg.SimReplay > 0 {
		sc := clock.NewScaled(r.clk, replayBack(r.clk.Now(), c.Cfg.SimReplay), c.Cfg.SimSpeed)
		if r.holdReplays {
			sc.Hold()
		}
		clk = sc
	}
	src, err := openSource(c.Cfg, clk)
	if err != nil {
		return err
	}
	hist, err := store.OpenHistory(ctx, dataDir, c.Cfg.ID, clk, c.Cfg.Retention)
	if err != nil {
		src.Close()
		return err
	}
	for _, w := range config.RetentionWarnings(c.Cfg.Retention) {
		r.log.Warn(w, "cluster", c.Cfg.ID)
	}
	c.src, c.hist, c.clk = src, hist, clk
	if kn, ok := src.(source.TopicKnower); ok {
		if topo, _, err := hist.StateAt(ctx, clk.Now().UnixMilli()); err != nil {
			r.log.Warn("the topics of the history could not be read", "cluster", c.Cfg.ID, "err", err)
		} else if topo != nil {
			names := make([]string, len(topo.Topics))
			for i := range topo.Topics {
				names[i] = topo.Topics[i].Name
			}
			kn.KnowTopics(names)
		}
	}
	c.startedAt = clk.Now().UnixMilli()
	c.bgCtx, c.bgStop = context.WithCancel(context.Background())
	c.producers.clk = clk.Now
	opts := collector.Options{Clock: clk, Log: r.log}
	if sc, ok := clk.(*clock.Scaled); ok {
		opts.FirstRead = sc.Release
	}
	if s, ok := simOf(src); ok {
		// The agents of metrics of a simulated cluster live in the process, where it asks for them.
		if m := c.Cfg.Metrics; m != nil && m.Sim {
			opts.BrokerReader = s.BrokerAgents()
		}
		if c.Cfg.Hosts.Sim {
			opts.HostReader = s.HostAgents()
		}
		// A cluster that is slow to answer a read, for the specs of a reading that goes on.
		if d := c.Cfg.SimFetchDelay; d > 0 {
			s.SetFetchDelay(d)
		}
		// Its commits and rebalances are played as the stream of __consumer_offsets, when it asks for one.
		if c.Cfg.ReadsConsumerOffsets() {
			opts.OffsetStream = s.OffsetStream()
		}
	}
	c.coll = collector.New(c.Cfg, src, hist, opts)
	if s, ok := simOf(src); ok {
		// A simulated cluster has no certificate to read: its spec gives their ends.
		c.coll.SetSimCerts(func() []collector.CertState { return simCertStates(s.CertEnds(), clk.Now()) })
	}
	// A registry that cannot be joined does not stop the cluster: its screens say why.
	if c.schemas, c.schemasErr = openSchemas(c.Cfg, src, clk); c.schemasErr != nil {
		r.log.Error("schema registry not started", "cluster", c.Cfg.ID, "err", c.schemasErr)
	}
	if c.schemas != nil {
		c.decoder = decode.New(c.schemas, nil)
	}
	// A Connect cluster that cannot be joined does not stop the cluster either: it is a problem.
	c.connects, c.log = openConnects(c.Cfg, clk, replayEnd(src, r.clk.Now())), r.log
	for _, cc := range c.connects {
		if cc.err != nil {
			r.log.Error("kafka connect not started", "cluster", c.Cfg.ID, "connect", cc.cfg.Name, "err", cc.err)
		}
	}
	c.openJournals(r.clk)
	c.watchServiceCerts()
	return nil
}

// replayEnd is the end of the replay that the dates of the demo are counted from: the sim's own (the start of its script plus the
// replay, which differs from the real now by the alignment of replayBack), the same for the cluster and for its Connect; fallback otherwise.
func replayEnd(src source.Source, fallback time.Time) time.Time {
	if s, ok := simOf(src); ok {
		if end, ok := s.VideoEnd(); ok {
			return end
		}
	}
	return fallback
}

// simOf gives the simulator that a source is or wraps (the preset partial).
func simOf(src source.Source) (*sim.Cluster, bool) {
	switch s := src.(type) {
	case *sim.Cluster:
		return s, true
	case *sim.Partial:
		return s.Cluster, true
	case *sim.Restricted:
		return s.Cluster, true
	}
	return nil, false
}

func openSource(cfg config.Cluster, clk clock.Clock) (source.Source, error) {
	if cfg.Sim != "" {
		c, err := sim.New(cfg.Sim, clk)
		if err == nil && cfg.SchemaRegistry != nil && cfg.SchemaRegistry.Sim {
			// A simulated registry has its messages written for it: it is the other half of the demonstration.
			c.SetWire(fake.DemoWire())
		}
		if err == nil && simulatedConnect(cfg) {
			// The sink of the simulated Connect has the consumer group that Connect gives
			// it, on the topic it reads. A preset without that topic has no such group.
			_ = c.CreateGroup(sim.GroupSpec{Name: "connect-" + connectfake.SinkConnector, Topics: []string{"payments"}, Members: 2})
		}
		if err == nil && cfg.Sim == "partial" {
			// The preset partial reads incompletely, and its other brokers say so: the source that gives the second
			// opinion is this one, never the simulator that is not wrapped.
			return sim.NewPartial(c), nil
		}
		if err == nil && cfg.Sim == "refuse" {
			// The preset refuse is an account that may not describe the groups: its readings say which right is missing.
			return sim.NewRestricted(c), nil
		}
		return c, err
	}
	cl, err := kafkaclient.New(cfg)
	if err != nil {
		return nil, err
	}
	return source.NewKafka(cl, source.KafkaOptions{Clock: clk, ConfigInterval: cfg.Collect.ConfigInterval, LogDirInterval: cfg.Collect.LogDirInterval}), nil
}

// Run collects every cluster until ctx ends.
func (r *Registry) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, c := range r.list {
		if sc, ok := c.clk.(*clock.Scaled); ok && c.coll == nil {
			sc.Release() // the others run from their first reading (open)
		}
	}
	for _, c := range r.list {
		if c.coll == nil {
			continue
		}
		wg.Add(1)
		go func(c *Cluster) {
			defer wg.Done()
			c.coll.Run(ctx)
		}(c)
		if c.moves != nil {
			wg.Add(1)
			go func(c *Cluster) {
				defer wg.Done()
				c.moves.Run(ctx)
			}(c)
		}
		if c.ops != nil {
			wg.Add(1)
			go func(c *Cluster) {
				defer wg.Done()
				c.ops.Run(ctx)
			}(c)
			wg.Add(1)
			go func(c *Cluster) {
				defer wg.Done()
				c.ops.RunAround(ctx)
			}(c)
			wg.Add(1)
			go func(c *Cluster) {
				defer wg.Done()
				c.seen.Run(ctx)
			}(c)
		}
		if c.replays != nil {
			wg.Add(1)
			go func(c *Cluster) {
				defer wg.Done()
				c.replays.Run(ctx)
			}(c)
		}
		wg.Add(1)
		go func(c *Cluster) {
			defer wg.Done()
			r.warmFirst(ctx, c)
		}(c)
		// The loop also keeps the memo of the home screen (fleet.go): it runs without an alert engine.
		wg.Add(1)
		go func(c *Cluster) {
			defer wg.Done()
			r.follow(ctx, c)
		}(c)
		if r.alerts != nil && r.events != nil && c.hist != nil {
			wg.Add(1)
			go func(c *Cluster) {
				defer wg.Done()
				r.followEvents(ctx, c)
			}(c)
		}
		wg.Add(1)
		go func(c *Cluster) {
			defer wg.Done()
			c.streamsRun(ctx, firstPass)
		}(c)
		if len(c.connects) > 0 {
			wg.Add(1)
			go func(c *Cluster) {
				defer wg.Done()
				r.followConnect(ctx, c)
			}(c)
		}
		if c.schemas != nil {
			wg.Add(1)
			go func(c *Cluster) {
				defer wg.Done()
				r.followRegistry(ctx, c)
			}(c)
		}
	}
	r.followConnectLogs(ctx, &wg)
	if r.approvals != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.sweepApprovals(ctx)
		}()
	}
	if r.alerts != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.alerts.Run(ctx)
		}()
	}
	if r.export != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.export.Run(ctx)
		}()
	}
	wg.Wait()
}

// firstPass is how long after the start the first pass of the alerts is made, which fills the memo of the home screen (before it
// a cluster is being read): the pace of the loop, 30 s. The suite of the screens shortens it (KONCIERGE_TEST_FIRST_PASS, a
// duration, set by web/e2e/serve.sh), so that a replay of 15 minutes in 30 s is seen twice and holds the ten minutes of a gap of
// leaders (preferred.go); nothing else reads that variable, as for KONCIERGE_TEST_CONN_IDLE (store/db.go).
var firstPass = func() time.Duration {
	if d, err := time.ParseDuration(os.Getenv("KONCIERGE_TEST_FIRST_PASS")); err == nil && d > 0 {
		return d
	}
	return alertEvery
}()

// follow keeps the alerts of a cluster up to date.
func (r *Registry) follow(ctx context.Context, c *Cluster) {
	wait := firstPass
	// While the cluster replays its past, its clock runs far faster than the passes: a light pass of the intervals
	// follows the clock of the cluster (fleet_intervals.go), until it has caught up.
	var light <-chan time.Time
	if c.replaying() {
		light = c.clk.After(replayStep)
	}
	tick := r.clk.After(wait) // kept between the turns: the light pass must not push the pass of the alerts back
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick:
			wait = alertEvery
			r.observe(ctx, c)
			c.keepRates()
			tick = r.clk.After(wait)
		case <-light:
			r.lightPass(ctx, c)
			light = nil
			if c.replaying() {
				light = c.clk.After(replayStep)
			}
		}
	}
}

// observe compares a cluster with its alerts once; a fault in the diagnosis
// stays there, like one in a collection cycle.
func (r *Registry) observe(ctx context.Context, c *Cluster) {
	defer func() {
		if p := recover(); p != nil {
			r.log.Error("alerts: the diagnosis broke", "cluster", c.Cfg.ID, "panic", p)
		}
	}()
	issues, known, err := c.liveIssues(ctx)
	if r.alerts == nil {
		return
	}
	if c.resumeChecked.CompareAndSwap(false, true) && c.hist != nil {
		// The first pass of this run: whatever the stop, the problems are judged anew; one longer than three rhythms of the
		// alerts hides the end of the problems that went away.
		var lastTS int64
		if last, err := c.hist.CaptureAt(ctx, c.startedAt); err == nil && last != nil {
			lastTS = last.TS
		}
		r.alerts.Restart(c.Cfg.ID, c.startedAt, lastTS, lastTS != 0 && c.startedAt-lastTS > 3*alertEvery.Milliseconds())
	}
	if err == nil {
		var unjudged []string
		if c.readersUnread.Load() {
			unjudged = []string{diag.KindNoReader}
		}
		err = r.alerts.Observe(ctx, c.Cfg.ID, issues, known, unjudged...)
	}
	if err != nil && ctx.Err() == nil {
		r.log.Error("alerts", "cluster", c.Cfg.ID, "err", err)
		for _, iss := range issues {
			if iss.Kind == diag.KindStorageFailed {
				r.alerts.Bypass(ctx, c.Cfg.ID, iss)
			}
		}
	}
}

// background runs f in the background, unless the cluster is closed or closing, and says whether it did.
// The check and the start are made together with the stop (stopBackground): a task cannot be added to the
// group while the close waits for it.
func (c *Cluster) background(f func()) bool {
	c.bgMu.Lock()
	defer c.bgMu.Unlock()
	if c.bgCtx == nil || c.bgCtx.Err() != nil {
		return false
	}
	c.bgWG.Add(1)
	go func() {
		defer c.bgWG.Done()
		f()
	}()
	return true
}

// stopBackground cancels the tasks of the background and waits for them.
func (c *Cluster) stopBackground() {
	c.bgMu.Lock()
	c.bgStop()
	c.bgMu.Unlock()
	c.bgWG.Wait()
}

// Close releases every connection and store.
func (r *Registry) Close() {
	for _, c := range r.list {
		if c.bgStop != nil {
			c.stopBackground()
		}
		if c.src != nil {
			c.src.Close()
		}
		if c.hist != nil {
			c.hist.Close()
		}
	}
}
