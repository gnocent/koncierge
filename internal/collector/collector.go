// Package collector runs the two sampling loops of one cluster: the
// topology every topology_interval (ingested into the history as validity
// intervals) and the offsets every offsets_interval (kept in series blocks:
// fine per partition, coarse per partition, aggregates per topic and per
// group), and keeps the latest reading in memory for the live views.
package collector

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/hostmetrics"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/metalog"
	"koncierge/internal/series"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// Series kinds and steps.
const (
	KindEnd         = "end"          // per partition, fine (15 s) then coarse (60 s)
	KindStart       = "start"        // per partition, coarse only
	KindCommit      = "commit"       // per group|partition, fine then coarse
	KindTopicEnd    = "topic_end"    // per topic, sum of end offsets, 5 min
	KindGroupLag    = "group_lag"    // per group|topic, sum of lags, 5 min
	KindGroupCommit = "group_commit" // per group|topic, sum of commits, 5 min

	KindTopicBytes      = "topic_bytes"       // per topic, sum of its replicas, 5 min
	KindGroupTotal      = "group_total"       // per group, sum of lags, 5 min
	KindGroupBehind     = "group_behind"      // per group, most it can be behind, in seconds, 5 min
	KindGroupPairBehind = "group_pair_behind" // per "group|topic" pair, most it can be behind, in seconds, 5 min (a gauge)
	KindBrokerReplicas  = "broker_replicas"   // per broker, replicas held, 5 min
	KindBrokerLeaders   = "broker_leaders"    // per broker, partitions led, 5 min
	KindBrokerOutOfISR  = "broker_out_of_isr" // per broker, replicas held outside the ISR (all of them when it is down), 5 min
	KindBrokerDisk      = "broker_disk"       // per broker, bytes used on its disks, 5 min

	KindBrokerDiskRatio = "broker_disk_ratio" // per broker, share used of its fullest log dir, in thousandths (MetricScale), 5 min

	// KindCaptureAt keeps, under the key CaptureKey, the Unix second of the last capture of each slice of 5
	// minutes: a slice keeps the last sample it got, and without this date a slice that the collection
	// left at its second minute is not told from a whole one.
	KindCaptureAt = "capture_at"
	CaptureKey    = "end"

	StepFine   int32 = 15
	StepCoarse int32 = 60
	StepAgg    int32 = 300
	StepHour   int32 = 3600 // part_bytes (see newseries.go)
	spanHour   int64 = 3600
	spanDay    int64 = 86400

	refreshRetry = 100 * time.Millisecond // between the readings of a Refresh
)

// flushInterval is the period of the persistence of the blocks in progress. A
// crash loses at most that much of the offsets series; a clean stop loses
// nothing. Each flush rewrites every block in progress: at 100,000 partitions
// it takes seconds, so it has its own loop and a period well above the
// collection cycles.
const flushInterval = 5 * time.Minute

// marksInterval is the period of the persistence of the end marks, written
// whole (tens of MiB at 100,000 partitions), and at a clean stop. A crash
// loses at most that much of them: the bounds of a delay are then wider, by
// up to that much, until new readings tighten them.
const marksInterval = time.Hour

// Options tunes a collector; zero values take the defaults.
type Options struct {
	Clock clock.Clock
	Log   *slog.Logger
	// BrokerReader and HostReader read the agents of the brokers and of the hosts in place
	// of the HTTP readers that the configuration asks for: the agents of a simulated
	// cluster, and the tests.
	BrokerReader brokermetrics.Reader
	HostReader   hostmetrics.Reader
	// OffsetStream is the stream of __consumer_offsets of a cluster that does not read it from
	// Kafka: the one a simulated cluster plays, and the tests'. The collector does not close it.
	OffsetStream OffsetStream
	// MetaLog tunes the reading of the log of the metadata of a cluster that declares its controllers: only the delays
	// (Step, MaxWait, ErrorRetry, DeniedRetry), for the tests. The clock is the collector's.
	MetaLog metalog.Options
	// Releases keeps the versions of the brokers; nil, they are not read.
	Releases ReleaseStore
	// FirstRead, when given, is called once by Run, after the first reading of the topology and of the offsets.
	FirstRead func()
}

// Health is the state of the collection itself.
type Health struct {
	LastTopologyAt   int64  `json:"last_topology_at"`
	LastTopologyOK   bool   `json:"last_topology_ok"`
	TopologyError    string `json:"topology_error,omitempty"`
	TopologyDuration int64  `json:"topology_ms"`
	LastOffsetsAt    int64  `json:"last_offsets_at"`
	LastOffsetsOK    bool   `json:"last_offsets_ok"`
	OffsetsError     string `json:"offsets_error,omitempty"`
	OffsetsDuration  int64  `json:"offsets_ms"`
	PartialErrors    int    `json:"partial_errors"`
	// StableLeftOut counts the partitions whose last stable offset was not read at the last offsets cycle, past the
	// bound of the reading (stable.go); left out when none.
	StableLeftOut int `json:"stable_left_out,omitempty"`
	// PersistDuration is how long the last flush of the series took.
	PersistDuration int64 `json:"persist_ms"`
	// TopologyFailures and OffsetsFailures count the readings that failed
	// since the start, for /metrics.
	TopologyFailures int64 `json:"topology_failures,omitempty"`
	OffsetsFailures  int64 `json:"offsets_failures,omitempty"`
	// OffsetsErrors says what the last offsets cycle could not read, while
	// the rest came back.
	OffsetsErrors []string `json:"offsets_errors,omitempty"`
	// StoreError is why the history no longer takes writes: the direct goes on.
	StoreError string `json:"store_error,omitempty"`
	// StoreErrorSince is when the first write of the period in progress failed (Unix ms), kept while
	// StoreError is set and 0 once everything writes again.
	StoreErrorSince int64 `json:"store_error_since,omitempty"`
	// StoreDiskFull says that StoreError is a write refused for want of room (store.IsDiskFull).
	StoreDiskFull bool `json:"store_disk_full,omitempty"`
	// Panics counts the cycles that broke, each one logged.
	Panics int64 `json:"panics,omitempty"`
	// PacedMs is the wait in force when the collection slowed down, 0 otherwise.
	PacedMs int64 `json:"paced_ms,omitempty"`
	// OffsetStream is the state of the stream of __consumer_offsets; left out without one.
	OffsetStream *StreamHealth `json:"offset_stream,omitempty"`
	// MetaLog is the state of the reading of the log of the metadata; left out without a controller section.
	MetaLog *MetaLogHealth `json:"metadata_log,omitempty"`
	// ClusterChanged is set while the address answers for another cluster id than the history keeps: nothing
	// is written then, and the last reading of the first cluster is served stale. Left out otherwise.
	ClusterChanged *ClusterChange `json:"cluster_changed,omitempty"`
	// ReadingIncomplete is set while the last reading of the topology is said incomplete (see incomplete.go): the
	// collector goes on as ever, and the actions that compute on the whole cluster refuse. Left out otherwise.
	ReadingIncomplete *ReadingIncomplete `json:"reading_incomplete,omitempty"`
}

// Snapshot is the latest reading: the topology and the last two offsets
// samples (for rates).
type Snapshot struct {
	Topology *source.Topology
	Offsets  *source.OffsetsSample
	Previous *source.OffsetsSample
	// Stale lists the brokers that the latest topology or offsets cycle set aside, with their
	// dates; nil when there is none. Never written again once given: readers may keep it.
	Stale map[int32]source.Stale
	// SizesBefore are the sizes of the replicas of the reading of the log directories that came before the one of the topology
	// (SizesBeforeAt, ms), nil at the first. They give the movement of a replica over a few minutes: the gap of one that catches up,
	// the copy of one that arrives. Kept in memory only, replaced each time the sizes are read again.
	SizesBefore   []source.ReplicaSize
	SizesBeforeAt int64
	// SizesSteady lists the brokers whose sizes were read at both readings: not those silent at one (their sizes are kept from
	// before, or taken back since) or absent from it. The movement of their copies over the two readings says a speed.
	SizesSteady []int32
	// paces is the speed of each partition at this reading, over the last lagWindow readings; nil for a snapshot that no
	// collector made, which then gives the speed between its two samples.
	paces *paceBook
}

// SteadySizesBefore is SizesBefore without the brokers that are not steady: what a speed and an end are said from.
func (s Snapshot) SteadySizesBefore() []source.ReplicaSize {
	return slices.DeleteFunc(slices.Clone(s.SizesBefore), func(r source.ReplicaSize) bool { return !slices.Contains(s.SizesSteady, r.Broker) })
}

// Lag returns end - commit for one partition of one group, when both are
// known.
func (s *Snapshot) Lag(group, topic string, partition int32) (int64, bool) {
	if s == nil || s.Offsets == nil {
		return 0, false
	}
	end, ok := s.Offsets.End[topic][partition]
	if !ok {
		return 0, false
	}
	c, ok := s.Offsets.Commits[group][topic][partition]
	if !ok {
		return 0, false
	}
	if c > end {
		return 0, true
	}
	return end - c, true
}

// BeyondEnd gives how many offsets the commit of a partition stands past its end, when that is confirmed
// by the reading and the one before (see beyondOf); false otherwise. Lag never says it: it is 0 then.
func (s *Snapshot) BeyondEnd(group, topic string, partition int32) (int64, bool) {
	if s == nil || s.Offsets == nil || s.Previous == nil {
		return 0, false
	}
	n, st := beyondOf(s.Previous, s.Offsets, group, topic, partition)
	return n, st == beyondYes
}

// Rate returns the production rate of a partition in messages per second,
// from the last two samples.
func (s *Snapshot) Rate(topic string, partition int32) (float64, bool) {
	if s != nil && s.paces != nil {
		return s.paces.topic(topic).at(partition)
	}
	if s == nil || s.Offsets == nil || s.Previous == nil || s.Offsets.At <= s.Previous.At {
		return 0, false
	}
	a, ok := s.Previous.End[topic][partition]
	if !ok {
		return 0, false
	}
	b, ok := s.Offsets.End[topic][partition]
	if !ok || b < a {
		return 0, false
	}
	return float64(b-a) * 1000 / float64(s.Offsets.At-s.Previous.At), true
}

// ConsumeRate returns the commit rate of a group on a partition.
func (s *Snapshot) ConsumeRate(group, topic string, partition int32) (float64, bool) {
	if s != nil && s.paces != nil {
		return s.paces.pair(group, topic).at(partition)
	}
	if s == nil || s.Offsets == nil || s.Previous == nil || s.Offsets.At <= s.Previous.At {
		return 0, false
	}
	a, ok := s.Previous.Commits[group][topic][partition]
	if !ok {
		return 0, false
	}
	b, ok := s.Offsets.Commits[group][topic][partition]
	if !ok || b < a {
		return 0, false
	}
	return float64(b-a) * 1000 / float64(s.Offsets.At-s.Previous.At), true
}

// SpeedsOfMany gives Rate and ConsumeRate for who asks partition after partition: the maps of a topic, and of a group
// on it, are looked up once for as long as they are asked, which counts over a whole cluster. One goroutine only.
func (s *Snapshot) SpeedsOfMany() (rate func(topic string, partition int32) (float64, bool), consume func(group, topic string, partition int32) (float64, bool)) {
	if s != nil && s.paces != nil {
		var topic, group, read string
		var ts, ps *paceSet
		return func(t string, p int32) (float64, bool) {
				if ts == nil || t != topic {
					topic, ts = t, s.paces.topic(t)
				}
				return ts.at(p)
			}, func(g, t string, p int32) (float64, bool) {
				if ps == nil || g != group || t != read {
					group, read, ps = g, t, s.paces.pair(g, t)
				}
				return ps.at(p)
			}
	}
	if s == nil || s.Offsets == nil || s.Previous == nil || s.Offsets.At <= s.Previous.At {
		return s.Rate, s.ConsumeRate
	}
	ms := float64(s.Offsets.At - s.Previous.At)
	between := func(before, after map[int32]int64, partition int32) (float64, bool) {
		a, ok := before[partition]
		if !ok {
			return 0, false
		}
		b, ok := after[partition]
		if !ok || b < a {
			return 0, false
		}
		return float64(b-a) * 1000 / ms, true
	}
	var topic, group, read string
	var ends, commits [2]map[int32]int64
	rate = func(t string, p int32) (float64, bool) {
		if t != topic || ends[1] == nil {
			topic, ends = t, [2]map[int32]int64{s.Previous.End[t], s.Offsets.End[t]}
		}
		return between(ends[0], ends[1], p)
	}
	consume = func(g, t string, p int32) (float64, bool) {
		if g != group || t != read || commits[1] == nil {
			group, read, commits = g, t, [2]map[int32]int64{s.Previous.Commits[g][t], s.Offsets.Commits[g][t]}
		}
		return between(commits[0], commits[1], p)
	}
	return rate, consume
}

// Cluster collects one cluster.
type Cluster struct {
	cfg  config.Cluster
	src  source.Source
	hist *store.History
	clk  clock.Clock
	log  *slog.Logger

	// replayCap holds the reads of the two loops that write the series (replay_limit.go).
	replayCap replayCap

	// incomplete is the reference of the last complete reading of the topology (incomplete.go).
	incomplete incompleteTracker

	// featuresRead says that the finalized features were read once (features.go).
	featuresRead atomic.Bool
	// offsetsWait is the wait in force of the loop of the offsets, ms (readEvery); 0 before its first cycle.
	offsetsWait atomic.Int64
	// rel and relStore are the versions of the brokers (releases.go).
	rel      releaseState
	relStore ReleaseStore
	// defaults is what each release says of the settings of a broker (broker_defaults.go).
	defaults defaultsState
	// firstRead is Options.FirstRead.
	firstRead func()

	// topoMu and offsMu let Refresh run next to the loops.
	topoMu, offsMu sync.Mutex

	// refreshMu guards the refresh in flight, the context of Run and its end.
	refreshMu  sync.Mutex
	refreshing chan struct{} // closed when the refresh in flight ends, nil without one
	// refreshes numbers the refreshes in the order they began, lastRefresh is the end of
	// the last one (closed once it is over): a call that came before a refresh began
	// is served by it, whether it is under way or already over.
	refreshes   uint64
	lastRefresh chan struct{}
	runCtx      context.Context
	stopped     bool

	mu                           sync.RWMutex
	latest                       Snapshot
	readTook                     time.Duration // duration of the last successful reading of the topology, guarded by mu
	paceMarks                    []paceMark    // the last readings, one a step of the fine series, guarded by mu (pacebook.go)
	paceWindow                   []counter     // the dates of the readings that the windows of the live tracks hold (push), guarded by mu
	paceHeld                     int64         // the slot that the series had reached when the clock went back, guarded by mu
	mute                         muteTrack     // guarded by mu, like latest
	health                       Health
	ingestFailure, seriesFailure storeFault // what makes up health.StoreError
	// gen counts the transitions of the state of the cluster change (raised at the entry and at the exit, with the
	// state), and transMu keeps them one at a time (clusterid.go). gen and idAsked are guarded by mu; idAsked says that
	// the guard has had a first verdict that tells something (AwaitingVerdict).
	gen     uint64
	idAsked bool
	// sameAt is the instant (clock of the collector) of the last verdict "the id is the one the history keeps"; the start
	// of the collector before any (guarded by mu). What the connections noted after it may be the other cluster's.
	sameAt  time.Time
	transMu sync.Mutex

	// bufMu guards the buffers: the offsets loop writes them, the API reads
	// the blocks in progress.
	bufMu                  sync.RWMutex
	nextReader             int               // the number the next read of EachBlockUnder gets, guarded by bufMu
	active                 map[int]struct{}  // the numbers of the reads of EachBlockUnder in progress, guarded by bufMu
	deferred               []deferredRelease // the releases of a flush that wait for them, guarded by bufMu
	fineEnd, fineCommit    *series.Buffer
	coarseEnd, coarseStart *series.Buffer
	coarseCommit           *series.Buffer
	aggTopicEnd            *series.Buffer
	aggCaptureAt           *series.Buffer
	aggGroupLag            *series.Buffer
	aggGroupCommit         *series.Buffer
	aggTopicBytes          *series.Buffer
	aggGroupTotal          *series.Buffer
	aggGroupBehind         *series.Buffer
	aggGroupPairBehind     *series.Buffer
	aggBrokerReplicas      *series.Buffer
	aggBrokerLeaders       *series.Buffer
	aggBrokerOutOfISR      *series.Buffer
	aggBrokerDisk          *series.Buffer
	aggBrokerDiskRatio     *series.Buffer
	// The series of the lot 6 of the v28 (newseries.go). manual, advanced and advancedSlot are guarded by bufMu.
	aggPartBytes, aggPartReaders, aggGroupParts, aggBrokerEst *series.Buffer
	partBytesHour                                             int64                   // the hour of the last write of part_bytes
	readerMemo                                                map[string][]readerMemo // what part_readers last wrote, by topic and partition
	routes                                                    map[string]*route       // where the partitions are led, by topic
	sizes                                                     []source.ReplicaSize    // the sizes of the last reading of the log directories (c.mu), see rememberSizes
	sizesAt                                                   int64
	sizesRead                                                 []int32                // the brokers read then
	est                                                       map[int32]*brokerEst   // the counters of broker_est, by broker
	aggTopicEst                                               *series.Buffer         // topic_est (newseries.go)
	topicEst                                                  map[string]float64     // the bytes produced into each topic since the start of the run, for topic_est (bufMu)
	manual                                                    map[string]bool        // the groups that assign their partitions themselves
	advanced, advancedPrev                                    map[commitRef]struct{} // the positions of those that moved forward in the slice, and in the one before
	advancedSlot                                              int64
	// The metrics of the agents: a value a minute and the mean of five minutes, for the
	// brokers and for the hosts (see agents.go).
	bm60, bm300, hm60, hm300 *series.Buffer
	lastCoarseSlot           int64
	// The commits the stream read, by slice of 30 s and as the mean of five minutes (see commits.go).
	// gc30, gc300 and commitMeans are guarded by bufMu, commitTrack by commitsMu.
	gc30, gc300 *series.Buffer
	commitMeans map[string]*slotMean
	commitsMu   sync.Mutex
	commitTrack commitTrack

	agents *agentStore
	// The stream of __consumer_offsets: injected is the one given in the options, stream the one in
	// use (guarded by mu; nil without one), trail what is remembered of what it told (owned by
	// the capture).
	injected OffsetStream
	stream   OffsetStream
	trail    exactTrail
	// rebal follows how the groups rebalance between captures (rebalance.go).
	rebal rebalanceWatch
	// noPos follows the groups that have members on a topic and no position on it (noposition.go).
	noPos noPositionWatch
	// coordLost follows the groups that were read and whose coordinator is not reached any more (coordlost.go).
	coordLost coordLostWatch
	// rw is what the rewinds of the positions are told from (see rewinds.go), under its own lock.
	rw rewindTrail
	// bey is what the positions past the end of the log are told from (see beyond.go), under its own lock.
	bey beyondTrail
	// acl is what the changes of the ACLs are told from (see acls.go), under its own lock.
	acl aclWatch
	// streamCtx is the context the stream lives in, streamTried the date of the last try to open it
	// and streamErr why it did not (owned by the capture, like trail).
	streamCtx    context.Context
	streamTried  time.Time
	streamErr    string
	lags         map[string]*lagTrack             // group|topic, guarded by bufMu
	topics       map[string]*topicTrack           // guarded by bufMu
	ends         map[string]*topicMarks           // what is remembered of the ends, guarded by bufMu
	topicIDs     map[string]string                // the ID of each topic as the last captures listed it, guarded by bufMu
	stable       map[string]map[int32]int64       // the last stable offset of the partitions that seem still (stable.go), guarded by bufMu
	leftAsked    map[source.PartitionRef]leftMemo // what was answered of the partitions behind a transaction aborted (stable.go), guarded by bufMu
	activeAt     map[string]int64                 // by group, the later of its first sight and its last advance (ms), guarded by bufMu (active.go)
	retention    map[string]int64                 // ms by topic, guarded by bufMu
	retExtra     map[string]retExtra              // the topics that compaction cleans alone or that keep a retention in bytes, guarded by bufMu
	aggs         aggCache
	aggMu        sync.Mutex       // one reading of aggregates at a time
	lastPrune    time.Time        // the last attempt of the retention, owned by the maintenance loop
	pruneWait    time.Duration    // wait after a failed attempt, 0 for the hour
	flushMu      sync.Mutex       // one flush at a time: the loop of the flushes and the retry of the offsets cycle
	marksAt      time.Time        // last write of the end marks, owned by flush
	activeSaved  map[string]int64 // activeAt as last written, owned by flush
	lastAct      map[actKey]int64 // the last sign of activity of each topic and group, guarded by bufMu (lastactivity.go)
	lastActSaved map[actKey]int64 // lastAct as last written, owned by flush
	seriesFailed bool             // the last flush could not write the series, owned by flush
	beforePut    func()           // test hook: called by a flush once its blocks are taken, before they are written
	afterStored  func()           // test hook: called by a read of blocks once it has read the store, before it reads the buffer
	// The writes that the flush and its retry make on the history, as fields so that a test can refuse them.
	probe     func(context.Context) error
	putMarks  func(context.Context, []byte) error
	putActive func(context.Context, map[string]int64) error
	// putClients is the write of the client names seen (clients_cluster.go); clients their follow, guarded by clientMu.
	putClients   func(context.Context, []store.ClientSeen, []store.ClientSeenKey) error
	clients      *ClientTracker
	clientEvents []store.ClientChange // the changes of the groups' clients waiting for a capture to write them (clientMu)
	clientMu     sync.Mutex
	clientsLost  bool       // the rows of the last run could not be read: nothing is written over them (clientMu)
	clientWrite  sync.Mutex // one write of the clients at a time, from the snapshot to the end: a stale snapshot is never written after a newer one
	// putActivity is the write of the last activity (lastactivity.go), delActivity the removal of the rows of the objects gone.
	putActivity func(context.Context, []store.Activity) error
	delActivity func(context.Context, []store.Activity) error

	lastActWritten time.Time // when lastActSaved was written, owned by flush
	// newest is the largest timestamp of each partition, read in the background (newest.go).
	newest newestState

	activeWritten time.Time // when activeSaved was written, owned by flush

	// The reading of the log of the metadata, when the cluster declares its controllers (guarded by mu): the reader, or
	// why it could not be built (metalog.go). metaOpts are its delays.
	metaLog    *metalog.Reader
	metaFailed *MetaLogHealth
	metaOpts   metalog.Options
	// metaCtx is the context the reader was started with, to start it again where the state of the cluster change ends.
	metaCtx context.Context
	// metaBuf holds the records of the log that no capture has taken, and the last one of each subject (guarded by mu),
	// metaTrail what is remembered of the log between two captures and topoBegan when the capture in progress began to
	// read, which the configuration records that came since are kept for the next capture (owned by the capture, like
	// trail).
	metaBuf   *metaBuffer
	metaTrail metaTrail
	topoBegan int64

	// certs is the end of validity of the certificates of the cluster, as the last readings showed it (certs.go).
	certs certWatch
}

// New builds a collector; nothing runs until Run.
func New(cfg config.Cluster, src source.Source, hist *store.History, o Options) *Cluster {
	if o.Clock == nil {
		o.Clock = clock.Real{}
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	c := &Cluster{
		cfg: cfg, src: src, hist: hist, clk: o.Clock, log: o.Log.With("cluster", cfg.ID), sameAt: o.Clock.Now(),
		fineEnd:        series.NewBuffer(StepFine, spanHour),
		fineCommit:     series.NewBuffer(StepFine, spanHour),
		coarseEnd:      series.NewBuffer(StepCoarse, spanHour),
		coarseStart:    series.NewBuffer(StepCoarse, spanHour),
		coarseCommit:   series.NewBuffer(StepCoarse, spanHour),
		aggTopicEnd:    series.NewBuffer(StepAgg, spanDay),
		aggGroupLag:    series.NewBuffer(StepAgg, spanDay),
		aggGroupCommit: series.NewBuffer(StepAgg, spanDay),
		aggCaptureAt:   series.NewBuffer(StepAgg, spanDay),
		aggTopicBytes:  series.NewBuffer(StepAgg, spanDay), aggGroupTotal: series.NewBuffer(StepAgg, spanDay), aggGroupBehind: series.NewBuffer(StepAgg, spanDay), aggGroupPairBehind: series.NewBuffer(StepAgg, spanDay),
		aggBrokerReplicas: series.NewBuffer(StepAgg, spanDay), aggBrokerLeaders: series.NewBuffer(StepAgg, spanDay), aggBrokerOutOfISR: series.NewBuffer(StepAgg, spanDay), aggBrokerDisk: series.NewBuffer(StepAgg, spanDay), aggBrokerDiskRatio: series.NewBuffer(StepAgg, spanDay),
		aggPartBytes: series.NewBuffer(StepHour, spanDay), aggPartReaders: series.NewBuffer(StepAgg, spanDay), aggGroupParts: series.NewBuffer(StepAgg, spanDay), aggBrokerEst: series.NewBuffer(StepAgg, spanDay), aggTopicEst: series.NewBuffer(StepAgg, spanDay), topicEst: map[string]float64{},
		lastCoarseSlot: -1,
		lags:           map[string]*lagTrack{}, topics: map[string]*topicTrack{}, ends: map[string]*topicMarks{}, topicIDs: map[string]string{},
		activeAt: map[string]int64{}, lastAct: map[actKey]int64{}, est: map[int32]*brokerEst{}, gc30: series.NewBuffer(StepCommits, spanHour), gc300: series.NewBuffer(StepAgg, spanDay), commitMeans: map[string]*slotMean{},
	}
	c.newAgentBuffers()
	c.agents = newAgents(cfg, o)
	c.relStore = o.Releases
	c.firstRead = o.FirstRead
	c.injected, c.stream = o.OffsetStream, o.OffsetStream
	c.metaOpts = o.MetaLog
	if hist != nil {
		// A stop of the collection longer than three intervals is a gap that the journal tells.
		hist.SetGapOver(gapFactor * cfg.Collect.TopologyInterval)
		c.probe, c.putMarks, c.putActive, c.putActivity, c.delActivity = hist.Probe, hist.PutMarks, hist.PutGroupActive, hist.PutLastActivity, hist.DeleteLastActivity
		c.putClients = hist.PutClientSeen
		c.readEnds(context.Background())
		c.readActive(context.Background())
		c.readClients(context.Background())
		c.readLastActivity(context.Background())
		c.readCoordinators(context.Background())
		c.readNewest(context.Background())
		c.restoreEstimates(context.Background())
	}
	return c
}

// readEnds picks up the marks of the last run. Without them the bounds start
// over, wider for a while, and nothing else is lost.
func (c *Cluster) readEnds(ctx context.Context) {
	data, err := c.hist.Marks(ctx)
	if err == nil && len(data) > 0 {
		var ends map[string]*topicMarks
		if ends, err = decodeEnds(data); err == nil {
			c.ends = ends
		}
	}
	if err != nil {
		c.log.Warn("end marks not read", "err", err)
	}
}

// aggKinds are the series of slices of a day, with their buffer.
func (c *Cluster) aggKinds() []struct {
	kind string
	buf  *series.Buffer
} {
	return []struct {
		kind string
		buf  *series.Buffer
	}{
		{KindTopicEnd, c.aggTopicEnd}, {KindCaptureAt, c.aggCaptureAt}, {KindGroupLag, c.aggGroupLag}, {KindGroupCommit, c.aggGroupCommit},
		{KindTopicBytes, c.aggTopicBytes}, {KindGroupTotal, c.aggGroupTotal}, {KindGroupBehind, c.aggGroupBehind}, {KindGroupPairBehind, c.aggGroupPairBehind},
		{KindBrokerReplicas, c.aggBrokerReplicas}, {KindBrokerLeaders, c.aggBrokerLeaders}, {KindBrokerOutOfISR, c.aggBrokerOutOfISR}, {KindBrokerDisk, c.aggBrokerDisk}, {KindBrokerDiskRatio, c.aggBrokerDiskRatio},
		{KindBrokerMetric, c.bm300}, {KindHostMetric, c.hm300}, {KindGroupCommits, c.gc300},
		{KindPartBytes, c.aggPartBytes}, {KindPartReaders, c.aggPartReaders}, {KindGroupParts, c.aggGroupParts}, {KindBrokerEst, c.aggBrokerEst}, {KindTopicEst, c.aggTopicEst},
	}
}

// SetSource replaces the source; for tests of a cluster that stops answering.
func (c *Cluster) SetSource(src source.Source) { c.src = src }

// Latest returns the latest reading (nil fields before the first one).
func (c *Cluster) Latest() Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.latest
}

// ReadTook is the duration of the last successful reading of the topology; 0 before the first. A failed reading
// does not change it (TopologyDuration takes the failures too).
func (c *Cluster) ReadTook() time.Duration {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.readTook
}

// Health returns the collection state.
func (c *Cluster) Health() Health {
	c.mu.RLock()
	h := c.health
	c.mu.RUnlock()
	h.OffsetStream = c.StreamHealth()
	h.MetaLog = c.MetaLogHealth()
	return h
}

// Run collects until ctx ends: one topology reading at once, then the
// loops. It flushes the series before returning.
func (c *Cluster) Run(ctx context.Context) {
	c.refreshMu.Lock()
	c.runCtx, c.stopped = ctx, false
	c.refreshMu.Unlock()
	// Before the first reading of the topology: a certificate that has expired leaves none.
	defer c.startCerts(ctx)()
	// Before the first capture describes the groups: nothing written after is missed.
	c.startStream(ctx)
	c.StartMetaLog(ctx)
	c.guard(ctx, c.CollectFeatures)
	c.guard(ctx, c.CollectTopology)
	c.guard(ctx, c.CollectOffsets)
	c.replayCap.start(c.clk.Now())
	if c.firstRead != nil {
		c.firstRead()
	}
	var wg sync.WaitGroup
	c.startFeaturesLoop(ctx, &wg)
	c.startReleasesLoop(ctx, &wg)
	wg.Add(5)
	go func() {
		defer wg.Done()
		c.loop(ctx, c.cfg.Collect.TopologyInterval, c.capped(&c.replayCap.topo, c.topologyCycle), c.expectNext)
	}()
	go func() {
		defer wg.Done()
		c.loop(ctx, c.cfg.Collect.OffsetsInterval, c.capped(&c.replayCap.offsets, c.CollectOffsets), func(wait time.Duration) { c.offsetsWait.Store(wait.Milliseconds()) })
	}()
	go func() {
		defer wg.Done()
		// Without the end of ctx: a stop in the middle of a flush would lose
		// what it took out of the buffers.
		c.every(ctx, func(ctx context.Context) { c.flush(context.WithoutCancel(ctx)) })
	}()
	go func() {
		defer wg.Done()
		c.every(ctx, c.pruneDue)
	}()
	go func() {
		defer wg.Done()
		c.newestLoop(ctx)
	}()
	// The agents of the brokers and of the hosts, each in a loop of its own: a silent agent
	// holds back neither the other nor the capture.
	for _, agent := range []struct {
		on   bool
		read func(context.Context)
	}{{c.cfg.Metrics != nil, c.CollectBrokerAgents}, {c.cfg.Hosts.ReadsHosts(), c.CollectHostAgents}} {
		if !agent.on {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.agentLoop(ctx, agent.read)
		}()
	}
	// The ACLs, read at the pace of the configurations (see acls.go).
	wg.Add(1)
	go func() {
		defer wg.Done()
		c.aclLoop(ctx)
	}()
	// The commits that the stream reads, counted by slices of 30 s where a stream may be read.
	if c.injected != nil || c.cfg.ReadsConsumerOffsets() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.commitLoop(ctx)
		}()
	}
	wg.Wait()
	c.agents.close()
	c.stopStream()
	c.stopMetaLog()
	// No refresh starts any more, and the one in flight ends with ctx: the
	// history is closed after Run.
	c.refreshMu.Lock()
	c.stopped = true
	inFlight := c.refreshing
	c.refreshMu.Unlock()
	if inFlight != nil {
		<-inFlight
	}
	c.marksAt = time.Time{} // a clean stop writes the marks
	c.flush(context.Background())
}

// Pace of the collection on a cluster that slows down: the wait is at least
// paceFactor times what the last cycle took, so that a cycle never takes more
// than a quarter of the time, and at most paceLimit times the normal one.
const (
	paceFactor = 3
	paceLimit  = 20
	// A gap is a stop longer than that many planned waits.
	gapFactor = 3
	// Budgets of a cycle: past it the cycle is over, whatever a broker does.
	topologyBudget = 2 * time.Minute
	offsetsBudget  = time.Minute
)

// A Throttled source says how long is left of the longest delay a broker asked for:
// both loops of the collection ask, and each one sees it until it is over.
type Throttled interface {
	Throttled() time.Duration
}

// loop runs f, one cycle at a time: the wait follows the end of the last one,
// so that cycles cannot overlap and a cluster in trouble is asked less.
func (c *Cluster) loop(ctx context.Context, every time.Duration, f func(context.Context), planned func(wait time.Duration)) {
	wait := every
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.clk.After(wait):
			wait = c.cycle(ctx, every, f, planned)
		}
	}
}

// cycle runs f once and gives the wait that follows it; planned, when given, hears it.
func (c *Cluster) cycle(ctx context.Context, every time.Duration, f func(context.Context), planned func(wait time.Duration)) time.Duration {
	start, replayed := c.clk.Now(), c.replaying()
	c.guard(ctx, f)
	took := c.clk.Now().Sub(start)
	if replayed {
		took = 0 // timed on the clock of the replay, even when the cycle ends in the present: it says nothing of the cluster
	}
	wait := c.pace(every, took)
	if planned != nil {
		planned(wait)
	}
	return wait
}

// every runs f at flushInterval, without the pace of the collection: that wait
// is the bound of what a crash loses, and a long purge must not push it back.
func (c *Cluster) every(ctx context.Context, f func(context.Context)) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.clk.After(flushInterval):
			c.guard(ctx, f)
		}
	}
}

// replaying says that the clock replays the past (sim_replay): it runs thousands of times faster than the machine, and
// a cycle of a few milliseconds lasts minutes on it.
func (c *Cluster) replaying() bool {
	r, ok := c.clk.(interface{ CaughtUp() bool })
	return ok && !r.CaughtUp()
}

// pace gives the wait before the next cycle of a loop of period every.
func (c *Cluster) pace(every, took time.Duration) time.Duration {
	// Slowing down on the durations of a replay would leave slices of it with no reading.
	if c.replaying() {
		return every
	}
	wait := max(every, took*paceFactor)
	if t, ok := c.src.(Throttled); ok {
		wait = max(wait, t.Throttled())
	}
	wait = min(wait, every*paceLimit)
	c.mu.Lock()
	c.health.PacedMs = 0
	if wait > every {
		c.health.PacedMs = wait.Milliseconds()
		c.log.Info("collection slowed down", "wait", wait, "took", took)
	}
	c.mu.Unlock()
	return wait
}

// guard keeps a broken cycle to itself: the loop, the other clusters and the
// instance go on, and the fault is told.
func (c *Cluster) guard(ctx context.Context, f func(context.Context)) {
	defer func() {
		if r := recover(); r != nil {
			c.log.Error("collection cycle broke", "panic", r, "stack", string(debug.Stack()))
			c.mu.Lock()
			c.health.Panics++
			c.mu.Unlock()
		}
	}()
	f(ctx)
}

// Refresh reads the cluster again after a change, waiting for the reading at
// most that long: past it, the reading ends on its own. A broker learns of a
// change a few milliseconds after the answer to it: the topology is read again
// until shown accepts it, when it is given. A call while a refresh is in flight
// waits for that one, and is served by the next when shown does not accept
// what it read, or when there is no shown: the reading in flight began before
// the call, and nothing else says that it saw what changed. Only one next
// reading is made, whatever the number of callers and the order in which they
// come to ask for it: one that began after a call, under way or already over,
// serves it. N clicks are two readings of the whole cluster, not N.
func (c *Cluster) Refresh(wait time.Duration, shown func(*source.Topology) bool) {
	deadline := time.Now().Add(wait)
	timeout := time.NewTimer(wait)
	defer timeout.Stop()
	missing := func() bool {
		topo := c.Latest().Topology
		return shown != nil && (topo == nil || !shown(topo))
	}
	c.refreshMu.Lock()
	after := c.refreshes // the refreshes begun before this call: only a later one is made for it
	c.refreshMu.Unlock()
	for {
		done, seq, own := c.refresh(deadline, missing, after)
		select {
		case <-done:
		case <-timeout.C:
			return
		}
		if own || (!missing() && (shown != nil || seq > after)) {
			return
		}
		after = max(after, seq) // what ended did not serve: only a refresh that begins now will
	}
}

// refresh gives the refresh that serves a call made when after refreshes had begun,
// with its number: the one that began since, under way or over, else a new one that
// it starts, and own says so. It is guarded like a cycle, ends with the context
// of Run, and at the latest one cycle after deadline.
func (c *Cluster) refresh(deadline time.Time, missing func() bool, after uint64) (done chan struct{}, seq uint64, own bool) {
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()
	if c.refreshing != nil { // the latest to begin
		return c.refreshing, c.refreshes, false
	}
	if c.refreshes > after {
		return c.lastRefresh, c.refreshes, false
	}
	done = make(chan struct{})
	if c.stopped {
		close(done)
		return done, c.refreshes, true
	}
	parent := c.runCtx
	if parent == nil { // before Run
		parent = context.Background()
	}
	ctx, cancel := context.WithDeadline(parent, deadline.Add(topologyBudget+offsetsBudget))
	c.refreshing, c.lastRefresh = done, done
	c.refreshes++
	seq = c.refreshes
	go func() {
		defer func() {
			cancel()
			c.refreshMu.Lock()
			c.refreshing = nil
			c.refreshMu.Unlock()
			close(done)
		}()
		c.guard(ctx, func(ctx context.Context) {
			c.CollectTopology(ctx)
			for missing() && time.Now().Before(deadline) {
				select {
				case <-ctx.Done():
					return
				case <-time.After(refreshRetry):
				}
				c.CollectTopology(ctx)
			}
			c.CollectOffsets(ctx)
		})
	}()
	return done, seq, true
}

// topologyCycle is one turn of the topology loop: the files of the certificates that changed are read
// again first (a stat each), so that a renewed certificate is told at once, even when the topology is slow.
func (c *Cluster) topologyCycle(ctx context.Context) {
	c.refreshCertFiles(ctx)
	c.CollectTopology(ctx)
	c.featuresMissing(ctx)
}

// CollectTopology reads and ingests one topology.
func (c *Cluster) CollectTopology(ctx context.Context) {
	c.topoMu.Lock()
	defer c.topoMu.Unlock()
	gen, changed := c.begin()
	if changed {
		if !c.topologyDuringChange(ctx, c.clk.Now()) {
			return
		}
		gen, _ = c.begin() // the reading that follows the exit begins after it
	}
	start := c.clk.Now()
	c.topoBegan = start.UnixMilli()
	read, cancel := context.WithTimeout(ctx, topologyBudget)
	defer cancel()
	seeds := c.askSeeds(ctx) // while the cycle reads: see seedRead
	cycle := kafkaclient.Cycle(read)
	topo, err := c.src.Topology(cycle)
	dur := c.clk.Now().Sub(start)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) { // a stop, not a failure of the cluster
			return
		}
		c.log.Warn("topology", "err", err, "ms", dur.Milliseconds())
		// In the state of the cluster change the history is suspended: it writes nothing, and says so.
		ferr := c.hist.RecordFailure(ctx, start.UnixMilli(), err)
		if ferr != nil && !errors.Is(ferr, store.ErrSuspended) {
			c.log.Error("record failure", "err", ferr)
		}
		c.storeHealth(&c.ingestFailure, ferr)
		c.mu.Lock()
		c.health.LastTopologyAt, c.health.LastTopologyOK, c.health.TopologyError, c.health.TopologyDuration = start.UnixMilli(), false, err.Error(), dur.Milliseconds()
		c.health.TopologyFailures++
		c.mu.Unlock()
		return
	}
	// Before anything that remembers or writes: what was read is kept once the id is confirmed after the reading.
	if ok, why := c.admitTopology(kafkaclient.InCycleOf(ctx, cycle), gen, topo, seeds); !ok {
		if !errors.Is(ctx.Err(), context.Canceled) {
			c.noteRefused(start.UnixMilli(), c.clk.Now().Sub(start).Milliseconds(), why)
		}
		return
	}
	status := "ok"
	if len(topo.Errors) > 0 {
		status = "partial"
		c.log.Info("topology partial", "errors", len(topo.Errors), "first", topo.Errors[0])
	}
	c.freshen(ctx, cycle, topo)
	c.keepOfflineSizes(topo)
	c.observeClients(topo)
	exact, taken := c.exactFor(topo)
	if exact == nil {
		exact = &store.Exact{}
	}
	exact.HoldAbsent = true // a topic the reading lacks is closed once the reading is judged complete (followReading)
	topo.Stale = c.staleWith(topo)
	topo.OldestLine = c.oldestLine(topo)
	capture, evs, ingestErr := c.hist.IngestWith(ctx, topo, status, dur, exact)
	if ingestErr != nil {
		if !errors.Is(ingestErr, store.ErrSuspended) {
			c.log.Error("ingest", "err", ingestErr)
		}
		// The records of the log that this capture took are gone with it: the next capture has lost part of its window.
		c.metaTrail.live = false
		c.metaTrail.noteLoss(topo.At)
	} else {
		taken()
		c.noteReturns(evs)
		c.flushUrgentClients(ctx)
	}
	c.feedTopology(topo)
	c.noteMembers(topo)
	c.rebal.observe(topo)
	c.coordLost.observe(topo, c.clk.Now().UnixMilli())
	var absent []string
	if ingestErr == nil && capture.Held != nil {
		absent = capture.Held.Absent
	}
	incomplete, closing := c.followReading(ctx, cycle, gen, topo, absent)
	if len(closing) > 0 {
		// An error is told and the next cycle starts again: the absence is computed anew from the history.
		if _, err := c.hist.CloseAbsent(ctx, capture, closing); err != nil {
			if !errors.Is(err, store.ErrSuspended) && !errors.Is(err, context.Canceled) {
				c.log.Error("close absent topics", "err", err)
			}
			ingestErr = err
		}
	}
	c.readDefaults(kafkaclient.InCycleOf(ctx, cycle), topo)
	c.storeHealth(&c.ingestFailure, ingestErr)
	c.mu.Lock()
	c.health.ReadingIncomplete = incomplete
	c.latest.Topology = topo
	c.rememberSizes(topo)
	c.noteMute(topo.At, true)
	c.health.LastTopologyAt, c.health.LastTopologyOK, c.health.TopologyError, c.health.TopologyDuration = topo.At, true, "", dur.Milliseconds()
	c.readTook = dur
	c.health.PartialErrors = len(topo.Errors)
	c.mu.Unlock()
	c.kickCerts(topo)
}

// CollectOffsets reads one offsets sample and feeds the series.
func (c *Cluster) CollectOffsets(ctx context.Context) {
	c.offsMu.Lock()
	defer c.offsMu.Unlock()
	// Another cluster at the address: nothing is asked of it, and nothing goes into the buffers.
	gen, changed := c.begin() // before anything is read: see admit
	if changed {
		return
	}
	defer c.retryFlush(ctx)
	topo := c.Latest().Topology
	if topo == nil {
		return
	}
	start := c.clk.Now()
	read, cancel := context.WithTimeout(ctx, offsetsBudget)
	defer cancel()
	cycle := kafkaclient.Cycle(read)
	s, err := c.src.Offsets(cycle, topo.Readable(), topo.GroupNames())
	dur := c.clk.Now().Sub(start)
	if err != nil {
		c.mu.Lock()
		c.health.LastOffsetsAt, c.health.LastOffsetsOK, c.health.OffsetsError, c.health.OffsetsDuration = start.UnixMilli(), false, err.Error(), dur.Milliseconds()
		c.health.OffsetsFailures++
		c.mu.Unlock()
		c.log.Warn("offsets", "err", err, "ms", dur.Milliseconds())
		return
	}
	// The last stable offsets are read before the verdict, and kept after it, like the sample: both are read from the
	// address, which may answer for another cluster by then.
	stable, left, asked, stableRead := c.readStable(cycle, topo, s)
	// The sample is kept once the id, read after it, is the one the history keeps: the client may have reconnected to
	// another cluster inside the cycle, with no error of its own.
	if ok, why := c.admit(cycle, gen); !ok {
		c.offsetsSkipped(ctx, start, why)
		return
	}
	c.mu.Lock()
	before := c.latest.Offsets
	c.latest.Previous, c.latest.Offsets = c.latest.Offsets, s
	hot := c.latest.paces != nil && c.latest.paces.asked.Load()
	book := c.newPaceBook(s)
	c.latest.paces = book
	c.noteMute(s.At, false)
	c.health.LastOffsetsAt, c.health.LastOffsetsOK, c.health.OffsetsError, c.health.OffsetsDuration = s.At, true, "", dur.Milliseconds()
	c.health.OffsetsErrors = offsetErrors(s)
	c.mu.Unlock()
	func() {
		defer book.open() // whatever feed does, a request for a speed is not left waiting
		c.feed(s, topo.GroupsIncomplete)
	}()
	if hot {
		go book.warm()
	}
	c.followNoPosition(topo, s)
	c.rewindSample(before, s)
	c.beyondSample(before, s, topo.GroupsIncomplete)
	if stableRead {
		c.keepStable(stable, left, asked)
	}
}

// offsetsSkipped notes in the health a cycle whose sample was not taken, for the reason why (none when the
// state of the cluster change says it, or when the collector stops).
func (c *Cluster) offsetsSkipped(ctx context.Context, start time.Time, why string) {
	if why == "" || errors.Is(ctx.Err(), context.Canceled) {
		return
	}
	dur := c.clk.Now().Sub(start)
	c.mu.Lock()
	c.health.LastOffsetsAt, c.health.LastOffsetsOK, c.health.OffsetsError, c.health.OffsetsDuration = start.UnixMilli(), false, why, dur.Milliseconds()
	c.health.OffsetsFailures++
	c.mu.Unlock()
	c.log.Warn("offsets skipped", "why", why, "ms", dur.Milliseconds())
}

// maxOffsetErrors bounds what a cycle keeps of its errors.
const maxOffsetErrors = 20

// offsetErrors says what a sample could not read, grouped on its text: a
// coordinator gone is one line, not the hundreds of groups it holds.
func offsetErrors(s *source.OffsetsSample) []string {
	out := slices.Clone(s.Errors)
	by := map[string]int{}
	for _, text := range s.GroupErrors {
		by[text]++
	}
	for _, text := range slices.Sorted(maps.Keys(by)) {
		out = append(out, fmt.Sprintf("commits: %d groups: %s", by[text], text))
	}
	return out[:min(len(out), maxOffsetErrors)]
}

// retryFlush writes again, at the offsets cycle, what the last flush could not: a disk that has room again is
// known within a cycle, not at the flush of five minutes later. It does nothing while the series wrote. A minuscule
// write goes first: while it fails the flush is not tried, for it would encode every buffer again, at each cycle,
// for nothing. Once it goes through, only what failed is written: the end marks alone when the series went.
func (c *Cluster) retryFlush(ctx context.Context) {
	c.mu.RLock()
	failing := c.seriesFailure.text != ""
	c.mu.RUnlock()
	if !failing || ctx.Err() != nil {
		return
	}
	ctx = context.WithoutCancel(ctx)
	if err := c.probe(ctx); err != nil {
		c.log.Debug("the history still takes no write, the flush is not tried", "err", err)
		return
	}
	c.flushPart(ctx, true)
}

// storeFault is why a kind of write failed: the text of the error, and whether it is a want of room.
type storeFault struct {
	text string
	full bool
}

// storeHealth says whether the history takes the writes: the direct goes on
// without it, and that must be said. Captures and series each note their own
// failure, and neither clears what the other said. A suspended history (store.ErrSuspended) is no failure
// of the storage: nothing was written, so nothing is learned, and the health stays as it was.
func (c *Cluster) storeHealth(failure *storeFault, err error) {
	if errors.Is(err, store.ErrSuspended) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	*failure = storeFault{}
	if err != nil && !errors.Is(err, context.Canceled) {
		*failure = storeFault{text: err.Error(), full: store.IsDiskFull(err)}
	}
	was := c.health.StoreError
	shown := c.ingestFailure
	if shown.text == "" {
		shown = c.seriesFailure
	}
	c.health.StoreError, c.health.StoreDiskFull = shown.text, shown.full
	switch {
	case c.health.StoreError == "":
		c.health.StoreErrorSince = 0
	case was == "":
		c.health.StoreErrorSince = c.clk.Now().UnixMilli()
	}
}

// maintain persists the series and, once an hour, applies the retention.
func (c *Cluster) maintain(ctx context.Context) {
	c.flush(ctx)
	c.pruneDue(ctx)
}

// pruneDue applies the retention once an hour. A purge that failed is tried again at the next turn of the
// maintenance, then the wait doubles at each failure up to the hour: a week that the compaction cannot rewrite for
// want of room would else fail, with its lines of error, every five minutes. A success brings back the hour.
func (c *Cluster) pruneDue(ctx context.Context) {
	now := c.clk.Now()
	if now.Sub(c.lastPrune) < cmp.Or(c.pruneWait, time.Hour) {
		return
	}
	c.lastPrune = now
	if c.prune(ctx, now) {
		c.pruneWait = 0
		return
	}
	c.pruneWait = cmp.Or(min(2*c.pruneWait, time.Hour), flushInterval)
	c.log.Warn("retention failed, it will be tried again", "in", c.pruneWait)
}

// feed adds a sample to the buffers: fine every cycle, coarse once a
// minute, aggregates once per 5 minutes. groupsIncomplete says that a group
// absent from the sample may still exist.
func (c *Cluster) feed(s *source.OffsetsSample, groupsIncomplete bool) {
	c.mu.Lock()
	book, prev := c.latest.paces, c.latest.Previous
	c.mu.Unlock()
	if prev == nil {
		prev = &source.OffsetsSample{}
	}
	c.bufMu.Lock()
	defer c.bufMu.Unlock()
	t := s.At / 1000
	// last is the measure of a partition before this one: that of the reading before, else the last that the series keep. They keep none
	// from when the clock went back until it has caught up.
	last := func(was map[int32]int64, p int32, buf *series.Buffer, key string) (int64, bool) {
		if v, ok := was[p]; ok {
			return v, true
		}
		at, v, ok := buf.Last(key)
		return v, ok && at <= t
	}
	coarse := t/int64(StepCoarse) != c.lastCoarseSlot
	if len(s.End) > 0 {
		c.aggCaptureAt.Add(CaptureKey, t, t)
	}
	began, done := cmp.Or(s.Began, s.At), cmp.Or(s.Done, s.At)
	if len(s.End) > 0 {
		c.noteSince(s.At)
	}
	for topic, parts := range s.End {
		var sum int64
		rose := false
		tm := c.ends[topic]
		if tm == nil {
			tm = &topicMarks{parts: make(map[int32]marks, len(parts))}
			c.ends[topic] = tm
			if tr := c.topics[topic]; tr != nil {
				tr.ends = tr.ends[:0] // another topic of the same name: its count does not go on from the one before
			}
		}
		tm.seen = s.At
		rt := c.routes[topic]
		var produced float64
		for p, v := range parts {
			key := source.PartitionKey(topic, p)
			if tm.missed[p] { // it had no leader until now: its millions are not a burst of traffic
				delete(tm.missed, p)
				if v > 0 {
					tm.skip, tm.quietTo = tm.skip+v, t/int64(StepAgg)+quietSlices
				}
			}
			if before, ok := last(prev.End[topic], p, c.fineEnd, key); ok && v > before && rt != nil {
				produced += c.estimate(rt, p, v-before, false)
			}
			c.fineEnd.Add(key, t, v)
			if coarse {
				c.coarseEnd.Add(key, t, v)
				if sv, ok := s.Start[topic][p]; ok {
					c.coarseStart.Add(key, t, sv)
				}
			}
			if last, ok := tm.last(p); ok && v > last {
				rose = true
			}
			tm.parts[p] = tm.parts[p].observe(v, began, s.At)
			sum += v
		}
		if produced > 0 {
			c.topicEst[topic] += produced
		}
		if rose {
			c.noteAct(ActivityTopic, topic, ActivityWrite, s.At)
		}
		// A partition that did not answer counts for its last end: a sum that
		// falls and comes back would read as traffic. Those the topology no
		// longer lists are already forgotten (forgetPartitions).
		for p := range tm.parts {
			if _, ok := parts[p]; !ok {
				last, _ := tm.last(p)
				sum += last
			}
		}
		if rt != nil && len(tm.parts) < len(rt.leader) {
			for p := range int32(len(rt.leader)) {
				if _, ok := tm.parts[p]; !ok && !tm.missed[p] {
					if tm.missed == nil {
						tm.missed = map[int32]bool{}
					}
					tm.missed[p] = true
				}
			}
		}
		c.trackTopic(topic, sum-tm.skip, s.At)
		if t/int64(StepAgg) >= tm.quietTo {
			c.aggTopicEnd.Add(topic, t, sum)
		}
	}
	for group, topics := range s.Commits {
		var groupLag, groupParts int64
		moved := false // a position changed in this sample
		var late worstBehind
		manual := c.manual[group]
		for topic, parts := range topics {
			groupParts += int64(len(parts))
			rt := c.routes[topic]
			var lagSum, lagTop, commitSum, readSum int64
			var w worstBehind
			var lost lostCount
			endsUnknown := false
			tm := c.ends[topic]
			for p, v := range parts {
				key := source.CommitKey(group, topic, p)
				before, seen := last(prev.Commits[group][topic], p, c.fineCommit, key)
				moved = moved || seen && v != before
				if seen && v > before { // a fall counts for nothing
					readSum += v - before
					if manual {
						c.noteAdvance(commitRef{group, topic, p}, t)
					}
					if rt != nil {
						c.estimate(rt, p, v-before, true)
					}
				}
				c.fineCommit.Add(key, t, v)
				if coarse {
					c.coarseCommit.Add(key, t, v)
				}
				commitSum += v
				end, ok := s.End[topic][p]
				if !ok {
					end, ok = tm.last(p)
				}
				if ok && end > v {
					lagSum += end - v
					lagTop = max(lagTop, end-v)
				}
				if !ok {
					endsUnknown = true
				}
				if tm != nil {
					if m := tm.parts[p]; len(m) > 0 {
						lo, hi, open := m.behind(v, s.At, done)
						w.add(lo, hi, open)
						w.addAge(m.age(v, s.At))
					}
				}
				switch start, read := s.Start[topic][p]; {
				case !read:
					lost.unknown = true
				case v < start:
					lost.some = true
					if ok {
						lost.messages += diag.LostBefore(start, v, end)
					} else {
						lost.unknown = true
					}
				case ok && end > v && start > 0: // a log that starts at 0 was never purged: it has no room to measure
					if room := v - start; !lost.roomKnown || room < lost.room {
						lost.room, lost.roomKnown = room, true
					}
				}
			}
			c.trackLag(group, topic, lagSum, lagTop, commitSum, readSum, s.At, began, w, lost, endsUnknown)
			book.keepReads(group, topic, c.lags[group+"|"+topic])
			groupLag += lagSum
			if w.known {
				late.add(w.lo, w.hi, w.open)
				late.addAge(w.est)
			}
			// Every sample: a slice keeps its last value, so that two slices
			// are 5 minutes apart even when the collection started inside one.
			// A delay keeps the highest of the slice, so that a peak is not lost.
			gk := group + "|" + topic
			c.aggGroupLag.Add(gk, t, lagSum)
			c.aggGroupCommit.Add(gk, t, commitSum)
			if w.known {
				c.aggGroupPairBehind.AddHighest(gk, t, behindSeconds(w.est))
			}
		}
		if moved {
			c.noteAct(ActivityGroup, group, ActivityCommit, s.At)
		}
		c.aggGroupTotal.Add(group, t, groupLag)
		c.aggGroupParts.Add(group, t, groupParts)
		if late.known {
			c.aggGroupBehind.AddHighest(group, t, behindSeconds(late.est))
		}
	}
	c.feedShare(s, t)
	c.writeEstimates(t, s.Mute)
	c.dropTracks(s, groupsIncomplete)
	if coarse {
		c.lastCoarseSlot = t / int64(StepCoarse)
	}
}

// behindSeconds is what the series of a delay keep of an estimated age in ms: whole seconds, and at least 1 for a late
// message, as 0 says up to date.
func behindSeconds(est int64) int64 {
	if est > 0 {
		return max(est/1000, 1)
	}
	return 0
}

// flush persists the finished blocks and the blocks in progress that
// changed; those of a failed write go back to their buffer for the next one.
// The end marks are written once per marksInterval.
// The buffers are locked only while the blocks are taken: the writes to the
// store do not hold back the API.
func (c *Cluster) flush(ctx context.Context) { c.flushPart(ctx, false) }

// flushPart is flush; onlyFailed leaves the series alone when the last flush wrote them.
func (c *Cluster) flushPart(ctx context.Context, onlyFailed bool) {
	c.flushMu.Lock()
	defer c.flushMu.Unlock()
	withSeries := !onlyFailed || c.seriesFailed
	type batch struct {
		kind   string
		buf    *series.Buffer
		keyed  []series.Keyed // the closed and the dirty blocks: what Restore takes back when the write fails
		held   []series.Keyed // the closed ones only, which Hold keeps: what the release lets go
		blocks []store.SeriesBlock
	}
	var batches []batch
	var sources []struct {
		kind string
		buf  *series.Buffer
	}
	if withSeries {
		sources = append([]struct {
			kind string
			buf  *series.Buffer
		}{
			{KindEnd, c.fineEnd}, {KindCommit, c.fineCommit},
			{KindEnd, c.coarseEnd}, {KindStart, c.coarseStart}, {KindCommit, c.coarseCommit},
			{KindBrokerMetric, c.bm60}, {KindHostMetric, c.hm60}, {KindGroupCommits, c.gc30},
		}, c.aggKinds()...)
	}
	c.bufMu.Lock()
	// The blocks kept for the speeds of the partitions are let go once the window of a reading is out of their slice.
	forget := c.clk.Now().Add(-2 * lagWindow * time.Duration(StepFine) * time.Second).Unix()
	c.fineEnd.Forget(forget)
	c.fineCommit.Forget(forget)
	for _, b := range sources {
		closed := b.buf.Finished()
		b.buf.Hold(closed) // readable until the write is over: it is neither finished nor stored in between
		held := closed[:len(closed):len(closed)]
		keyed := append(closed, b.buf.Dirty()...)
		if len(keyed) == 0 {
			continue
		}
		blocks := make([]store.SeriesBlock, 0, len(keyed))
		for _, k := range keyed {
			blocks = append(blocks, store.SeriesBlock{Key: k.Key, Start: k.Start, Step: b.buf.Step(), Data: k.Data})
		}
		batches = append(batches, batch{b.kind, b.buf, keyed, held, blocks})
	}
	c.bufMu.Unlock()
	var ends []byte
	now := c.clk.Now()
	marksDue := now.Sub(c.marksAt) >= marksInterval
	if marksDue {
		c.bufMu.RLock()
		ends = encodeEnds(c.ends)
		c.bufMu.RUnlock()
	}
	start := time.Now()
	var failed error
	if withSeries {
		c.seriesFailed = false
	}
	if c.beforePut != nil {
		c.beforePut()
	}
	for _, b := range batches {
		err := c.hist.PutSeries(ctx, b.kind, b.blocks)
		if err == nil {
			c.bufMu.Lock()
			c.releaseHeld(b.buf, b.held)
			if b.buf == c.fineEnd || b.buf == c.fineCommit {
				// The window of the speeds of the partitions still runs over the slice that has just closed.
				b.buf.Keep(b.held)
			}
			c.bufMu.Unlock()
		} else {
			// A suspended history is not a failure: the buffers are kept as they are and nothing is said.
			suspended := errors.Is(err, store.ErrSuspended)
			if suspended {
				if failed == nil {
					failed = err // storeHealth leaves the health alone for it, unless a real failure comes
				}
			} else {
				c.seriesFailed = true
				c.log.Error("put series", "kind", b.kind, "blocks", len(b.blocks), "err", err)
				failed = err
			}
			c.bufMu.Lock()
			b.buf.Unhold(b.held)
			dropped := b.buf.Restore(b.keyed)
			c.bufMu.Unlock()
			if dropped > 0 && !suspended {
				c.log.Error("series blocks dropped", "kind", b.kind, "blocks", dropped)
			}
		}
	}
	if marksDue {
		if err := c.flushActive(ctx); err != nil {
			if errors.Is(err, store.ErrSuspended) {
				if failed == nil {
					failed = err
				}
			} else {
				c.log.Error("put group dates", "err", err)
				failed = err
			}
		}
		c.flushClientsLogged(ctx, &failed)
		if err := c.flushLastActivity(ctx, true); err != nil {
			if errors.Is(err, store.ErrSuspended) {
				if failed == nil {
					failed = err
				}
			} else {
				c.log.Error("put last activity", "err", err)
				failed = err
			}
		}
		if err := c.putMarks(ctx, ends); err != nil {
			if errors.Is(err, store.ErrSuspended) {
				if failed == nil {
					failed = err
				}
			} else {
				c.log.Error("put marks", "err", err)
				failed = err
			}
		} else {
			c.marksAt = now
		}
	}
	c.storeHealth(&c.seriesFailure, failed)
	c.mu.Lock()
	c.health.PersistDuration = time.Since(start).Milliseconds()
	c.mu.Unlock()
}

// prune applies the retention of each series kind and of the topology. A
// block goes once its whole slice is older than the retention, hence the
// span removed from the limit. It says whether it went through: a cancel is not a failure.
func (c *Cluster) prune(ctx context.Context, now time.Time) bool {
	ok := true
	ret := c.cfg.Retention
	type rule struct {
		kind string
		step int32
		keep time.Duration
		span int64
	}
	rules := []rule{
		{KindEnd, c.fineEnd.Step(), ret.Fine, spanHour}, {KindCommit, c.fineCommit.Step(), ret.Fine, spanHour},
		{KindEnd, StepCoarse, ret.Coarse, spanHour}, {KindStart, StepCoarse, ret.Coarse, spanHour}, {KindCommit, StepCoarse, ret.Coarse, spanHour},
		{KindBrokerMetric, StepCoarse, ret.Coarse, spanHour}, {KindHostMetric, StepCoarse, ret.Coarse, spanHour},
		{KindGroupCommits, StepCommits, ret.Coarse, spanHour},
	}
	for _, a := range c.aggKinds() {
		rules = append(rules, rule{a.kind, a.buf.Step(), ret.Aggregates, spanDay})
	}
	for _, p := range rules {
		if _, err := c.hist.PruneSeries(ctx, p.kind, p.step, now.Add(-p.keep).Unix()-p.span); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, store.ErrSuspended) {
			c.log.Error("prune series", "kind", p.kind, "err", err)
			ok = false
		}
	}
	c.sweepBuffers(now)
	if err := c.hist.Retention(ctx, now.UnixMilli()); err != nil && !errors.Is(err, store.ErrSuspended) {
		c.log.Error("retention", "err", err)
		ok = false
	}
	if err := c.hist.Compact(ctx, now.UnixMilli()); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, store.ErrSuspended) {
		c.log.Error("compact", "err", err)
		ok = false
	}
	if err := c.purgeLastActivity(ctx, now); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, store.ErrSuspended) {
		c.log.Error("purge last activity", "err", err)
		ok = false
	}
	return ok
}

// sweepBuffers drops, from every buffer, the keys silent for two slices (see series.Buffer.Sweep), so that
// the partitions of a topic that is gone do not stay in memory.
//
// Accepted effect: fineEnd.Last and fineCommit.Last (feed) give the previous value of a partition to
// produced, moved and noteAdvance; a partition silent for more than two slices and then back has no previous
// value, so the delta of the gap is lost (counted today as one peak).
func (c *Cluster) sweepBuffers(now time.Time) {
	bufs := []*series.Buffer{c.fineEnd, c.fineCommit, c.coarseEnd, c.coarseStart, c.coarseCommit, c.bm60, c.hm60, c.gc30}
	for _, a := range c.aggKinds() {
		bufs = append(bufs, a.buf)
	}
	c.bufMu.Lock()
	defer c.bufMu.Unlock()
	for _, b := range bufs {
		b.Sweep(now.Unix() - 2*b.Span())
	}
}

// Series reads a series over [from, to] (seconds), merging the stored
// blocks with the one still in memory; step picks fine or coarse.
func (c *Cluster) Series(ctx context.Context, kind, key string, step int32, from, to int64) (series.Block, error) {
	span := spanOf(step)
	// The buffer is read before the store: a flush that commits in between leaves the closed
	// slice in the store, read after, and a block read on both sides is a repeat that Merge
	// settles. The other way round, the slice is in neither.
	var buffered []series.Block
	if buf := c.buffer(kind, step); buf != nil {
		c.bufMu.RLock()
		pending := buf.Pending([]string{key}) // the slice that has just closed, not stored yet
		b, ok := buf.Get(key)
		c.bufMu.RUnlock()
		buffered = pending[key]
		if ok {
			buffered = append(buffered, b)
		}
	}
	blocks, err := c.hist.SeriesSlices(ctx, kind, key, step, series.SpanStart(from, span), to)
	if err != nil {
		return series.Block{}, err
	}
	if c.afterStored != nil {
		c.afterStored()
	}
	var decoded []series.Block
	for _, b := range blocks {
		d, err := series.Decode(b.Data)
		if err != nil {
			c.log.Warn("corrupt series block", "kind", kind, "key", key, "start", b.Start, "err", err)
			continue
		}
		decoded = append(decoded, d)
	}
	decoded = append(decoded, buffered...)
	if len(decoded) == 0 {
		return series.Block{Step: step}, nil
	}
	return series.Merge(decoded...), nil
}

// EachBlock calls f with every block of a kind and step in the slices of
// [from, to] (seconds), key by key, one at a time: those stored, week by week
// in time order, then those in progress in memory, which may repeat what a
// flush stored of them. A block stored is valid until f returns.
func (c *Cluster) EachBlock(ctx context.Context, kind string, step int32, from, to int64, f func(key string, b series.Block)) error {
	return c.EachBlockUnder(ctx, kind, "", step, from, to, f)
}

// EachBlockUnder is EachBlock for the keys that start with prefix (the
// partitions of a topic are "topic/"): the store reads only those, a topic of
// a cluster of 100,000 partitions does not cost the others.
func (c *Cluster) EachBlockUnder(ctx context.Context, kind, prefix string, step int32, from, to int64, f func(key string, b series.Block)) error {
	buf := c.buffer(kind, step)
	// While this read runs, a flush that has stored the closed slices does not release them: the read
	// of the store may be past them already, and the callbacks below may be slow.
	reader := c.beginRead()
	defer c.endRead(reader)
	// The slices that have just closed are taken before the store is read: a flush that commits
	// during that read leaves them in the store, which the read may already have passed, and out
	// of the buffer. They are taken again after it, for those that closed since, and a block seen
	// twice is read once.
	var before []series.PendingBlock
	if buf != nil {
		c.bufMu.RLock()
		before = buf.PendingUnder(prefix)
		c.bufMu.RUnlock()
	}
	if err := c.EachStoredBlockUnder(ctx, kind, prefix, step, from, to, f); err != nil {
		return err
	}
	if c.afterStored != nil {
		c.afterStored()
	}
	if buf != nil {
		// The blocks are copied under the read lock, by batches of eachBatch keys, and f is called
		// outside it: a slow reader (a heat map, a usual pass) must not hold up feed, which takes the
		// write lock. Get and Pending give copies (they decode what they encode afresh).
		type closed struct {
			key   string
			start int64
		}
		seen := make(map[closed]bool, len(before))
		var after []series.PendingBlock
		var keys []string
		c.bufMu.RLock()
		after = buf.PendingUnder(prefix)
		for _, key := range buf.Keys() {
			if strings.HasPrefix(key, prefix) {
				keys = append(keys, key)
			}
		}
		c.bufMu.RUnlock()
		// The slices that have just closed come first, as the oldest: a reader that keeps the last
		// point of a key (the peaks of the throughput) wants them in time order.
		for _, p := range before {
			seen[closed{p.Key, p.Start}] = true
			f(p.Key, p.Block)
		}
		for _, p := range after {
			if !seen[closed{p.Key, p.Start}] {
				seen[closed{p.Key, p.Start}] = true
				f(p.Key, p.Block)
			}
		}
		type copied struct {
			key     string
			pending []series.Block
			cur     series.Block
			ok      bool
		}
		for from := 0; from < len(keys); from += eachBatch {
			batch := keys[from:min(from+eachBatch, len(keys))]
			out := make([]copied, 0, len(batch))
			c.bufMu.RLock()
			// A slice that closed since the pending ones above were taken is in the pending blocks of
			// the keys of this batch, read together with the block in progress: none is lost.
			pend := buf.Pending(batch)
			for _, key := range batch {
				cp := copied{key: key}
				for _, p := range pend[key] {
					if !seen[closed{key, p.Start}] {
						cp.pending = append(cp.pending, p)
					}
				}
				cp.cur, cp.ok = buf.Get(key)
				out = append(out, cp)
			}
			c.bufMu.RUnlock()
			for _, cp := range out {
				for _, p := range cp.pending {
					f(cp.key, p)
				}
				if cp.ok {
					f(cp.key, cp.cur)
				}
			}
		}
	}
	return nil
}

// releaseHeld ends the Hold of blocks once they are stored; with a reader of EachBlockUnder in progress it
// waits for the readers that entered before it, not for those that come after. Only the keys and the starts
// are kept for it. The caller holds bufMu.
func (c *Cluster) releaseHeld(buf *series.Buffer, blocks []series.Keyed) {
	if len(blocks) == 0 {
		return
	}
	if len(c.active) == 0 {
		buf.Unhold(blocks)
		return
	}
	ids := make([]series.Keyed, len(blocks))
	for i, k := range blocks {
		ids[i] = series.Keyed{Key: k.Key, Start: k.Start}
	}
	c.deferred = append(c.deferred, deferredRelease{buf, ids, c.nextReader})
}

// beginRead is the entry of a reader of EachBlockUnder: it gets the next number and is active until endRead.
func (c *Cluster) beginRead() int {
	c.bufMu.Lock()
	defer c.bufMu.Unlock()
	reader := c.nextReader
	c.nextReader++
	if c.active == nil {
		c.active = map[int]struct{}{}
	}
	c.active[reader] = struct{}{}
	return reader
}

// endRead is the exit of a reader of EachBlockUnder: it applies, in order, the releases whose readers have all left.
func (c *Cluster) endRead(reader int) {
	c.bufMu.Lock()
	defer c.bufMu.Unlock()
	delete(c.active, reader)
	oldest := -1
	for id := range c.active {
		if oldest < 0 || id < oldest {
			oldest = id
		}
	}
	n := 0
	for n < len(c.deferred) && (oldest < 0 || oldest >= c.deferred[n].before) {
		c.deferred[n].buf.Unhold(c.deferred[n].blocks)
		n++
	}
	c.deferred = append(c.deferred[:0:0], c.deferred[n:]...)
}

// deferredRelease is a release of the blocks of a flush that waits for the readers that entered before it
// (those numbered below before).
type deferredRelease struct {
	buf    *series.Buffer
	blocks []series.Keyed
	before int
}

// eachBatch is how many keys EachBlockUnder copies under one read lock of the buffers.
const eachBatch = 1000

// EachStoredBlockUnder is EachBlockUnder for the blocks the store holds: those
// of the keys that start with prefix, not those in progress in memory.
func (c *Cluster) EachStoredBlockUnder(ctx context.Context, kind, prefix string, step int32, from, to int64, f func(key string, b series.Block)) error {
	span := spanOf(step)
	var vals []int64
	return c.hist.EachSeriesBlockUnder(ctx, kind, prefix, step, series.SpanStart(from, span), to, func(sb store.SeriesBlock) error {
		b, err := series.DecodeInto(sb.Data, vals)
		vals = b.Vals
		if err != nil {
			c.log.Warn("corrupt series block", "kind", kind, "key", sb.Key, "start", sb.Start, "err", err)
			return nil
		}
		f(sb.Key, b)
		return nil
	})
}

// storedBatch is how many keys EachStoredBlockOf reads at once: the encoded slices of a batch are all it holds.
const storedBatch = 500

// EachStoredBlockOf is EachStoredBlockUnder for keys that are named, read together: key after key in the order given,
// the blocks of each in time order.
func (c *Cluster) EachStoredBlockOf(ctx context.Context, kind string, keys []string, step int32, from, to int64, f func(key string, b series.Block)) error {
	span := spanOf(step)
	var vals []int64
	for lo := 0; lo < len(keys); lo += storedBatch {
		batch := keys[lo:min(lo+storedBatch, len(keys))]
		stored, err := c.hist.SeriesSlicesOf(ctx, kind, batch, step, series.SpanStart(from, span), to)
		if err != nil {
			return err
		}
		for _, key := range batch {
			for _, sb := range stored[key] {
				b, err := series.DecodeInto(sb.Data, vals)
				vals = b.Vals
				if err != nil {
					c.log.Warn("corrupt series block", "kind", kind, "key", key, "start", sb.Start, "err", err)
					continue
				}
				f(key, b)
			}
		}
	}
	return nil
}

// EachBufferedBlock calls f with the blocks in memory of each of the keys named: those of the
// slices that have just closed and are not stored yet, then the one in progress. A caller that knows the keys it wants (the partitions
// of the topics of a group) pays for them, not for a walk through all the keys
// of the buffer, which holds every partition of the cluster.
func (c *Cluster) EachBufferedBlock(kind string, step int32, keys []string, f func(key string, b series.Block)) {
	buf := c.buffer(kind, step)
	if buf == nil {
		return
	}
	c.bufMu.RLock()
	defer c.bufMu.RUnlock()
	pending := buf.Pending(keys) // the slices that have just closed, older than the ones in progress
	for _, key := range keys {
		for _, b := range pending[key] {
			f(key, b)
		}
		if b, ok := buf.Get(key); ok {
			f(key, b)
		}
	}
}

// BufferedCommitTopics names the topics a group has a commit series on in the buffer of a step: what the
// collection itself kept of the group, not what the last reading says of it (which is the reading of
// whatever answers at the address now, and a past date must not lean on it). The buffer holds every partition
// of the cluster, so this is a walk through its keys: for the pages of one group.
func (c *Cluster) BufferedCommitTopics(group string, step int32) []string {
	buf := c.buffer(KindCommit, step)
	if buf == nil {
		return nil
	}
	prefix := group + "|"
	seen := map[string]bool{}
	c.bufMu.RLock()
	for _, key := range buf.Keys() {
		rest, ok := strings.CutPrefix(key, prefix)
		if !ok {
			continue
		}
		// "group|topic/partition": a topic name holds no "|", a group name may.
		if i := strings.LastIndexByte(rest, '/'); i >= 0 && !strings.Contains(rest[:i], "|") {
			seen[rest[:i]] = true
		}
	}
	c.bufMu.RUnlock()
	return slices.Sorted(maps.Keys(seen))
}

func (c *Cluster) buffer(kind string, step int32) *series.Buffer {
	switch {
	case kind == KindEnd && step == c.fineEnd.Step():
		return c.fineEnd
	case kind == KindCommit && step == c.fineCommit.Step():
		return c.fineCommit
	case kind == KindEnd && step == StepCoarse:
		return c.coarseEnd
	case kind == KindStart && step == StepCoarse:
		return c.coarseStart
	case kind == KindCommit && step == StepCoarse:
		return c.coarseCommit
	case kind == KindBrokerMetric && step == StepCoarse:
		return c.bm60
	case kind == KindHostMetric && step == StepCoarse:
		return c.hm60
	case kind == KindGroupCommits && step == StepCommits:
		return c.gc30
	}
	for _, a := range c.aggKinds() {
		if a.kind == kind {
			return a.buf
		}
	}
	return nil
}

// expectNext tells the history how long the loop of the topology now waits: two captures further
// apart than three times that are a stop of Koncierge, no more (a cluster that answers slowly or not
// at all is waited for up to twenty intervals).
func (c *Cluster) expectNext(wait time.Duration) {
	if c.hist != nil {
		c.hist.SetGapOver(gapOver(c.clk, wait))
	}
}

// gapOver is the delay over which two captures are a gap, given the wait of the loop. A replay (sim_replay) reads
// the past thousands of times faster than the machine: a slow cycle skips minutes of it, an artefact of the speed
// and not a stop of Koncierge, so while it catches up only a longer hole is told.
func gapOver(clk any, wait time.Duration) time.Duration {
	over := gapFactor * wait
	if r, ok := clk.(interface{ CaughtUp() bool }); ok && !r.CaughtUp() {
		over = max(over, replayGap)
	}
	return over
}

// replayGap is the shortest hole that a replay tells as a gap.
const replayGap = 30 * time.Minute
