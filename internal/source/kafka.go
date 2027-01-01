package source

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"

	"koncierge/internal/clock"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/security"
)

// Configurations and log directories change rarely and cost a lot on a large
// cluster: they are refreshed at their own interval (and configurations also
// when new topics appear), and reused in between.
const (
	settling    = 10 * time.Second // a changed topic is read again that long
	shortestRun = 30 * time.Second // what the size of a cluster advises at least
)

// KafkaOptions wires a Kafka source.
type KafkaOptions struct {
	Clock clock.Clock
	// ConfigInterval and LogDirInterval replace the advice of ConfigAdvice and
	// LogDirAdvice.
	ConfigInterval time.Duration
	LogDirInterval time.Duration
}

// ConfigAdvice is how often to read every configuration: about 30 times what
// the reading takes, measured at 0.8 ms per topic on a real Kafka.
func ConfigAdvice(topics int) time.Duration {
	return max(shortestRun, time.Duration(topics)*24*time.Millisecond)
}

// LogDirAdvice is how often to read the log dirs, on the same reasoning, at
// 40 µs per partition.
func LogDirAdvice(partitions int) time.Duration {
	return max(shortestRun, time.Duration(partitions)*1200*time.Microsecond)
}

// electLot bounds the partitions of an election.
const electLot = 1000

// brokerConfigKeys are the broker keys worth keeping.
var brokerConfigKeys = []string{
	"process.roles", "broker.rack", "log.dirs", "log.retention.hours", "log.retention.minutes", "log.retention.ms", "log.retention.bytes",
	"log.segment.bytes", "min.insync.replicas", "default.replication.factor", "num.partitions",
	"auto.create.topics.enable", "unclean.leader.election.enable", "num.network.threads", "num.io.threads",
	"inter.broker.protocol.version", "log.message.format.version", "compression.type", "message.max.bytes",
	"replica.selector.class", kafkaclient.LeaderThrottleRate, kafkaclient.FollowerThrottleRate,
	// What the security screen needs of the authorizer: a broker usually hides
	// the last two as sensitive, and then nothing is kept of them.
	"authorizer.class.name", "super.users", "allow.everyone.if.no.acl.found",
	// Who the broker is on the network (the identity sheet of a broker, v31): none is sensitive.
	"listeners", "advertised.listeners", "listener.security.protocol.map", "inter.broker.listener.name",
	// What an operation declared on the cluster reads (v31, F2): whether the leaders come back by themselves after a restart.
	"auto.leader.rebalance.enable", "leader.imbalance.check.interval.seconds",
	// What decides whether the positions of a group erased were expired (v32, B3b).
	"offsets.retention.minutes",
}

// Kafka reads a real cluster through the admin API.
type Kafka struct {
	cl   *kafkaclient.Client
	opts KafkaOptions

	// reading keeps one topology reading at a time. mu guards the caches and
	// is never held across a request: forget and RefreshConfigs, called by
	// the handlers and the moves, do not wait for a reading of seconds.
	reading       sync.Mutex
	mu            sync.Mutex
	listed        []string // the topics of the last reading
	hidden        []string // those out of reach, among them
	topicCfgAt    time.Time
	topicCfg      map[string]topicConfig
	askAgain      map[string]bool      // topics whose configuration the next reading asks again
	asked         map[string]bool      // topics the log of the metadata changed since the last reading began (AskConfig)
	changedAt     map[string]time.Time // when Koncierge last changed a topic
	brokerCfgAt   time.Time
	brokerCfg     map[int32]map[string]string
	brokerReadAt  map[int32]int64          // when each broker's configuration was really read (ms)
	brokerAll     map[int32][]ConfigEntry  // every setting of each broker, of the same reading as brokerCfg
	brokerErr     map[int32]*ConfigFailure // the brokers whose last reading of the configuration failed
	topicResets   int                      // RefreshConfigs that took topicCfgAt back
	brokerResets  int                      // the same for brokerCfgAt
	logDirsAt     time.Time
	logDirs       []LogDir
	replicaSizes  []ReplicaSize
	logDirsKept   []int32 // brokers whose log dirs and sizes are those of before a silence, kept for want of an answer
	moves         []kafkaclient.Reassignment
	movesAt       int64 // when moves was last read (ms), 0 before the first reading
	logDirsErrors []string
	shareGroups   map[string]bool       // the share groups of the last groups reading: they have no commit, their lag is asked apart
	features      *kafkaclient.Features // the last finalized features read, nil before the first

	// quorum is what the readings of the quorum have said so far (quorumlost.go), used under reading.
	quorum quorumWatch
	// unread counts the cycles that did not read the quorum (quorumunreadable.go), used under reading.
	unread quorumRead

	// watch and reach are those of the brokers that leave the metadata (fenced.go), used under reading.
	watch watch
	// reach joins the broker that listens at addr (the identity it must have is in ctx, kafkaclient.WithIdentity).
	reach    func(ctx context.Context, addr string) bool
	probeFor time.Duration // the time of the probes of a reading when it is not probeBudget (tests)

	// refused remembers the groups and the topics that a broker refused, so as to ask for them once an hour (refused.go).
	refused refusedMemo
}

type topicConfig struct {
	dynamic       map[string]string
	minISR        int32
	retention     int64 // the retention.ms in force, whatever sets it; 0 when unread
	retentionRead bool  // retention was read: 0 is then a value
	// retention.bytes, segment.bytes and max.message.bytes in force, 0 when unread; remote.storage.enable
	retentionBytes, segmentBytes, maxMessageBytes int64
	remoteStorage                                 bool
	tsAfterMax                                    *int64 // message.timestamp.after.max.ms in force, nil when unread
	tsType                                        string // message.timestamp.type in force
	cleanup                                       string // cleanup.policy in force, whatever sets it; empty when unread
	unread                                        bool   // refused: nothing to say of it
	readAt                                        int64  // when it was really read (ms), whatever the reading that brings it back
}

// NewKafka wraps a connection.
func NewKafka(cl *kafkaclient.Client, o KafkaOptions) *Kafka {
	if o.Clock == nil {
		o.Clock = clock.Real{}
	}
	k := &Kafka{cl: cl, opts: o, reach: cl.Reach}
	k.resetCaches()
	return k
}

// TopicKnower is a source that can be told the topics known before it read any.
type TopicKnower interface{ KnowTopics(names []string) }

// KnowTopics stands for the last reading of a source that has read nothing: a topic that the account cannot describe
// any more since is then asked by name, and said out of reach rather than gone.
func (k *Kafka) KnowTopics(names []string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.listed == nil {
		k.listed = slices.Clone(names)
	}
}

// resetCaches puts every cache, and everything a reading remembers of the one before, in the state of a source that
// has read nothing: what the constructor gives and Forget gives back. The caller holds mu, or owns k alone.
func (k *Kafka) resetCaches() {
	k.listed, k.hidden = nil, nil
	k.refused.forget()
	k.topicCfgAt, k.topicCfg = time.Time{}, map[string]topicConfig{}
	k.askAgain, k.asked, k.changedAt = nil, nil, map[string]time.Time{}
	k.brokerCfgAt, k.brokerCfg, k.brokerReadAt = time.Time{}, map[int32]map[string]string{}, map[int32]int64{}
	k.brokerAll = map[int32][]ConfigEntry{}
	k.brokerErr = map[int32]*ConfigFailure{}
	k.topicResets, k.brokerResets = 0, 0
	k.logDirsAt, k.logDirs, k.replicaSizes, k.logDirsKept, k.logDirsErrors = time.Time{}, nil, nil, nil, nil
	k.moves, k.movesAt = nil, 0
	k.shareGroups, k.features = nil, nil
	k.quorum, k.unread, k.watch = quorumWatch{}, quorumRead{}, watch{}
}

// Forget has the source forget everything it kept of its readings (configurations, sizes, features, the groups
// of the share protocol, the brokers it follows, the quorum), as if it had just been made: the collector asks it
// when the address may answer for another cluster, so that nothing the other one said is carried by the readings
// that follow. It waits for the reading in flight, which would else write its caches after it; that reading ends
// within its own budget.
func (k *Kafka) Forget() {
	k.reading.Lock()
	defer k.reading.Unlock()
	k.mu.Lock()
	defer k.mu.Unlock()
	k.resetCaches()
}

// Close closes the connection.
func (k *Kafka) Close() { k.cl.Close() }

// Topology reads the whole structure. Metadata must succeed; everything
// else degrades into Errors, a broker that does not answer a step within
// kafkaclient.StepTimeout included. That broker is set aside for the steps that
// follow only if ctx carries a cycle (kafkaclient.Cycle, opened by the
// collector); an action calls without one and asks every broker at each step.
// The caches are read before the requests and written after them.
func (k *Kafka) Topology(ctx context.Context) (*Topology, error) {
	k.reading.Lock()
	defer k.reading.Unlock()
	t, err := k.topology(ctx)
	if err != nil {
		return nil, err
	}
	k.readELR(ctx, t) // after the caches are released: it is a request
	k.watchBrokers(ctx, t)
	return t, nil
}

// ClusterID reads the id of the cluster by the lightest request there is: the metadata of no topic. It does
// not take the lock of the readings: it reads nothing that they keep.
func (k *Kafka) ClusterID(ctx context.Context) (string, error) {
	return k.cl.ClusterID(ctx)
}

// SeedClusterIDs reads the id of the cluster at each seed address of the configuration (see kafkaclient.SeedClusterIDs):
// what the collector tells the address from, which the connections of the client to the brokers it knows do not say. Like
// ClusterID it keeps nothing and takes no lock of the readings.
func (k *Kafka) SeedClusterIDs(ctx context.Context) []string {
	return k.cl.SeedClusterIDs(ctx)
}

// topology is the reading of Topology, under the lock of the readings.
func (k *Kafka) topology(ctx context.Context) (*Topology, error) {
	now := k.opts.Clock.Now()
	md, err := k.cl.MetadataChecked(ctx)
	if err != nil {
		return nil, fmt.Errorf("metadata: %w", err)
	}
	// The caches keep the date of the start of the reading, the capture the one
	// of the answer that holds its structure.
	t := &Topology{At: k.opts.Clock.Now().UnixMilli(), ClusterID: md.ClusterID, Features: k.keptFeatures()}
	for _, b := range md.Brokers {
		t.Brokers = append(t.Brokers, Broker{ID: b.ID, Host: b.Host, Port: b.Port, Rack: b.Rack})
	}
	if id, ok := md.AnsweredBy(); ok {
		t.ReadBy = &id
	}
	q, qerr := k.cl.Quorum(ctx)
	if qerr == nil {
		t.Quorum = &Quorum{LeaderID: q.LeaderID, LeaderEpoch: q.LeaderEpoch, Voters: q.Voters, Observers: q.Observers, LastFetch: q.LastFetch, Newest: q.Newest}
	} else if !errors.Is(qerr, kafkaclient.ErrNoQuorum) {
		t.Errors = append(t.Errors, "quorum: "+qerr.Error())
	}
	// Only the readings of the cycles count: an action reads the topology at any time, and a cycle
	// that ends says nothing of the quorum.
	if kafkaclient.InCycle(ctx) && ctx.Err() == nil {
		t.QuorumLost = k.quorum.note(k.opts.Clock.Now(), t.Quorum, qerr)
		if t.Quorum == nil && t.QuorumLost == nil {
			t.QuorumHeld = k.quorum.held()
		}
		t.QuorumUnreadable = k.unread.note(t.Quorum, qerr, t.Features)
	}
	names := make([]string, 0, len(md.Topics))
	partitions := 0
	for name, tm := range md.Topics {
		names = append(names, name)
		partitions += len(tm.Partitions)
	}
	sort.Strings(names)
	every := cmp.Or(k.opts.ConfigInterval, ConfigAdvice(len(names)))

	// What the caches say, before the requests. Configurations: full refresh
	// at the interval, otherwise only the topics never described yet, those
	// changed lately and those the last reading did not get.
	k.mu.Lock()
	asked := k.asked // what is asked from now on is for the next reading
	k.asked = nil
	refresh := now.Sub(k.topicCfgAt) >= every
	var missing []string
	if refresh {
		missing = names
	} else {
		for _, name := range names {
			if _, ok := k.topicCfg[name]; !ok || now.Sub(k.changedAt[name]) < settling || k.askAgain[name] || asked[name] {
				missing = append(missing, name)
			}
		}
	}
	listed, wasHidden := k.listed, k.hidden
	topicResets, brokerResets := k.topicResets, k.brokerResets
	brokersDue := now.Sub(k.brokerCfgAt) >= every
	logDirsDue := now.Sub(k.logDirsAt) >= cmp.Or(k.opts.LogDirInterval, LogDirAdvice(partitions))
	logDirsKept := slices.Clone(k.logDirsKept)
	k.mu.Unlock()

	// A topic out of the list may be gone, or out of reach: Metadata hides
	// what the principal may not describe. Asked by name, Kafka says which.
	hidden, unchecked, herr := k.hiddenTopics(ctx, listed, wasHidden, names)
	var cfgs kafkaclient.Configs
	var cerrs map[string]error
	var cfgErr error
	if len(missing) > 0 {
		cfgs, cerrs, cfgErr = k.cl.TopicConfigs(ctx, missing)
	}
	moves, movesErr := k.cl.Reassignments(ctx)
	var bcfgs kafkaclient.Configs
	var bcerrs map[string]error
	var bErr error
	if brokersDue {
		ids := make([]int32, 0, len(md.Brokers))
		for _, b := range md.Brokers {
			ids = append(ids, b.ID)
		}
		bcfgs, bcerrs, bErr = k.cl.BrokerConfigs(ctx, ids)
	}
	groups := k.groups(ctx, t)
	var dirs []kafkaclient.LogDir
	var dirsErr error
	var back []kafkaclient.LogDir
	if logDirsDue {
		dirs, dirsErr = k.cl.LogDirs(ctx)
	} else if len(logDirsKept) > 0 {
		// The groups step asked every broker: a broker with disks kept from before a silence
		// that is not set aside now has answered, so its disks are read at once, its own
		// alone, without waiting for the interval. One that is still silent is not asked.
		mute := kafkaclient.Mute(ctx)
		if again := slices.DeleteFunc(slices.Clone(logDirsKept), func(id int32) bool { return slices.Contains(mute, id) }); len(again) > 0 {
			back = k.cl.LogDirsOf(ctx, again)
		}
	}

	k.mu.Lock()
	defer k.mu.Unlock()
	// What this reading really reads, it reads after the start of the reading: each
	// configuration keeps that date (a bit early, never late) until a reading brings it
	// back, so that a change found later is dated from the reading that last saw it, and
	// not from a capture that took it out of the cache.
	read := now.UnixMilli()
	k.listed = slices.Concat(names, hidden, unchecked)
	k.hidden = hidden
	if len(missing) > 0 {
		// A lost batch keeps its last values: the next capture asks it again,
		// and only it.
		if cfgErr != nil {
			t.Errors = append(t.Errors, "topic configs: "+cfgErr.Error())
		}
		var lost []string
		for _, name := range missing {
			_, read := cfgs[name]
			if _, refused := cerrs[name]; !read && !refused {
				lost = append(lost, name)
			}
		}
		if refresh && len(lost) < len(missing) {
			fresh := make(map[string]topicConfig, len(names))
			for _, name := range lost {
				if c, ok := k.topicCfg[name]; ok {
					fresh[name] = c
				}
			}
			k.topicCfg = fresh
			if k.topicResets == topicResets { // not asked again during the reading
				k.topicCfgAt = now
			}
		}
		k.askAgain = make(map[string]bool, len(lost))
		for _, name := range lost {
			k.askAgain[name] = true
		}
		for name, kv := range cfgs {
			c := reduceTopicConfig(kv)
			c.readAt = read
			k.topicCfg[name] = c
		}
		// One line for what a refused right says thousands of times, and
		// no new request at each capture for what stays refused.
		for name := range cerrs {
			k.topicCfg[name] = topicConfig{unread: true}
		}
		t.Errors = append(t.Errors, sumErrors("topic configs", cerrs)...)
	}
	// A topic changed during the reading may have been read before the
	// change: the next reading asks it again.
	for name, at := range k.changedAt {
		if at.After(now) {
			if k.askAgain == nil {
				k.askAgain = map[string]bool{}
			}
			k.askAgain[name] = true
		}
	}
	for _, name := range names {
		tm := md.Topics[name]
		tp := Topic{Name: name, ID: tm.ID, Internal: tm.Internal}
		if tm.Err != nil {
			tp.Err = tm.Err.Error()
		}
		for _, p := range tm.Partitions {
			tp.Partitions = append(tp.Partitions, Partition{ID: p.ID, Leader: p.Leader, LeaderEpoch: p.LeaderEpoch, Replicas: p.Replicas, ISR: p.ISR, Offline: p.OfflineReplicas})
		}
		if c, ok := k.topicCfg[name]; ok && !c.unread {
			tp.Config = c.dynamic
			tp.MinISR = c.minISR
			tp.RetentionMs, tp.RetentionRead = c.retention, c.retentionRead
			tp.RetentionBytes, tp.SegmentBytes, tp.MaxMessageBytes, tp.RemoteStorage = c.retentionBytes, c.segmentBytes, c.maxMessageBytes, c.remoteStorage
			tp.TimestampAfterMaxMs, tp.TimestampType, tp.CleanupPolicy = c.tsAfterMax, c.tsType, c.cleanup
			tp.ConfigAt = c.readAt
		} else {
			tp.ConfigUnread = true
		}
		t.Topics = append(t.Topics, tp)
	}
	// A lost reading says nothing of the moves: the last one stands.
	if movesErr == nil || errors.Is(movesErr, kafkaclient.ErrNoReassignments) {
		k.moves, k.movesAt = moves, read
	} else {
		t.Errors = append(t.Errors, "reassignments: "+movesErr.Error())
	}
	t.MovesAt = k.movesAt
	t.MovesUnread = k.movesAt == 0
	for _, m := range k.moves {
		tp := t.Topic(m.Topic) // t.Topics is built in name order
		if tp == nil {
			continue
		}
		for j := range tp.Partitions {
			if p := &tp.Partitions[j]; p.ID == m.Partition {
				p.Adding, p.Removing = m.Adding, m.Removing
			}
		}
	}
	for _, name := range hidden {
		t.Topics = append(t.Topics, Topic{Name: name, Err: "undescribable", Undescribable: true})
	}
	if len(hidden) > 0 {
		t.Errors = append(t.Errors, fmt.Sprintf("metadata: %d topics no longer described: not authorized", len(hidden)))
	}
	for _, name := range unchecked {
		t.Topics = append(t.Topics, Topic{Name: name, Err: "not checked"})
	}
	if herr != nil {
		t.Errors = append(t.Errors, fmt.Sprintf("metadata: %d topics not checked: %v", len(hidden)+len(unchecked), herr))
	}
	// Broker configurations, at the interval.
	if brokersDue {
		if bErr != nil {
			// A broker lost (or all of them) keeps its last values, and the next
			// reading asks again; the others are read.
			t.Errors = append(t.Errors, "broker configs: "+bErr.Error())
		} else {
			k.brokerCfg = make(map[int32]map[string]string, len(bcfgs))
			k.brokerReadAt = make(map[int32]int64, len(bcfgs))
			k.brokerAll = make(map[int32][]ConfigEntry, len(bcfgs))
			if k.brokerResets == brokerResets {
				k.brokerCfgAt = now
			}
		}
		failed := maps.Clone(bcerrs)
		if bErr != nil {
			if failed == nil {
				failed = map[string]error{}
			}
			for _, b := range t.Brokers {
				name := strconv.Itoa(int(b.ID))
				if _, ok := failed[name]; !ok {
					failed[name] = bErr
				}
			}
		} else {
			k.brokerErr = map[int32]*ConfigFailure{}
		}
		for name, err := range failed {
			if _, ok := bcfgs[name]; ok {
				continue
			}
			if id, convErr := strconv.Atoi(name); convErr == nil {
				reason := ConfigUnreachable
				if errors.Is(err, kerr.ClusterAuthorizationFailed) {
					reason = ConfigDenied
				}
				if k.brokerErr == nil {
					k.brokerErr = map[int32]*ConfigFailure{}
				}
				k.brokerErr[int32(id)] = &ConfigFailure{Reason: reason, At: read}
			}
		}
		for name, kv := range bcfgs {
			id, err := strconv.Atoi(name)
			if err != nil {
				continue
			}
			k.brokerCfg[int32(id)] = selectKeys(kv, brokerConfigKeys)
			k.brokerReadAt[int32(id)] = read
			k.brokerAll[int32(id)] = keptChains(configEntries(kv))
			delete(k.brokerErr, int32(id))
		}
		t.Errors = append(t.Errors, configReadErrors(bcerrs, t.Brokers)...)
	}
	for i := range t.Brokers {
		t.Brokers[i].Config = k.brokerCfg[t.Brokers[i].ID]
		t.Brokers[i].ConfigAt = k.brokerReadAt[t.Brokers[i].ID]
		t.Brokers[i].Settings = k.brokerAll[t.Brokers[i].ID]
		t.Brokers[i].ConfigErr = k.brokerErr[t.Brokers[i].ID]
	}
	// A topic whose configuration is refused still has a minimum: the cluster's.
	for i := range t.Topics {
		if tp := &t.Topics[i]; tp.MinISR == 0 {
			tp.MinISR = k.defaultMinISR(t.Brokers)
		}
	}
	t.Groups = groups
	// Log directories and replica sizes, at the interval.
	if logDirsDue {
		if dirsErr != nil {
			t.Errors = append(t.Errors, "log dirs: "+dirsErr.Error())
		} else {
			k.logDirsAt = now
			var read []LogDir
			var sizes []ReplicaSize
			read, sizes, k.logDirsErrors = reduceLogDirs(dirs, t.Brokers...)
			mute := kafkaclient.Mute(ctx)
			k.logDirsKept = keptIDs(mute, k.logDirs)
			k.logDirs, k.replicaSizes = keepMuted(mute, k.logDirs, read, k.replicaSizes, sizes)
		}
	} else if len(back) > 0 {
		k.takeBack(back)
	}
	t.LogDirs = append([]LogDir(nil), k.logDirs...)
	t.ReplicaSizes = append([]ReplicaSize(nil), k.replicaSizes...)
	if !k.logDirsAt.IsZero() {
		t.LogDirsAt = k.logDirsAt.UnixMilli()
	}
	t.LogDirsEvery = cmp.Or(k.opts.LogDirInterval, LogDirAdvice(partitions)).Milliseconds()
	t.LogDirsKept = slices.Clone(k.logDirsKept)
	t.Errors = append(t.Errors, k.logDirsErrors...)
	t.Config = ConfigState{At: k.topicCfgAt.UnixMilli(), EveryMs: every.Milliseconds(), AdviceMs: ConfigAdvice(len(names)).Milliseconds()}
	t.Mute = kafkaclient.Mute(ctx)
	t.Sort()
	return t, nil
}

// groups reads the groups and their members; what it cannot read goes to the
// errors of t, and makes t.GroupsIncomplete.
func (k *Kafka) groups(ctx context.Context, t *Topology) []Group {
	t.GroupsFrom = k.opts.Clock.Now().UnixMilli()
	groups, gerrs, err := k.cl.ListGroups(ctx)
	if err != nil {
		t.GroupsIncomplete = true
		t.Errors = append(t.Errors, "groups: "+err.Error())
		return nil
	}
	t.GroupsIncomplete = len(gerrs) > 0
	for _, e := range gerrs {
		t.Errors = append(t.Errors, "groups: "+e.Error())
	}
	gnames := make([]string, 0, len(groups))
	classic, consumer := map[string]int32{}, map[string]int32{}
	share, streams := map[string]int32{}, map[string]int32{}
	// A silent broker is not asked by ListGroups, so every group listed has a coordinator that
	// has just answered. Each type has its own description: DescribeGroups knows only the classic.
	for name, g := range groups {
		gnames = append(gnames, name)
		switch g.Type {
		case "consumer":
			consumer[name] = g.Coordinator
		case "share":
			share[name] = g.Coordinator
		case "streams":
			streams[name] = g.Coordinator
		default:
			classic[name] = g.Coordinator
		}
	}
	sort.Strings(gnames)
	// In a cycle the members are asked of the coordinators that ListGroups gave, the silent ones left out; a group whose
	// coordinator went silent since is not read, as one that failed for itself.
	views, refused, merr := k.readMembers(ctx, k.cl.MembersAt, classic)
	if merr != nil {
		t.GroupsIncomplete = true
		t.Errors = append(t.Errors, "members: "+merr.Error())
	}
	t.Errors = append(t.Errors, sumErrors("members", refused)...)
	more, refusedMore, merr := k.readMembers(ctx, k.cl.ConsumerMembersAt, consumer)
	if merr != nil {
		t.GroupsIncomplete = true
		t.Errors = append(t.Errors, "members: "+merr.Error())
	}
	t.Errors = append(t.Errors, sumErrors("members", refusedMore)...)
	// A group that failed for itself (coordinator aside, moved, loading) was not read, like one whose coordinator did not
	// answer, and the group is not written with no member as if it had none; a refusal by the ACLs is permanent, no
	// reading to wait for. As for the share and streams groups below.
	for _, e := range slices.Concat(slices.Collect(maps.Values(refused)), slices.Collect(maps.Values(refusedMore))) {
		if !errors.Is(e, kerr.GroupAuthorizationFailed) {
			t.GroupsIncomplete = true
		}
	}
	if views == nil {
		views = more
	} else {
		maps.Copy(views, more)
	}
	for _, own := range []struct {
		groups   map[string]int32
		describe func(context.Context, map[string]int32) (map[string]kafkaclient.GroupView, map[string]error, error)
	}{{share, k.cl.ShareMembers}, {streams, k.cl.StreamsMembers}} {
		got, refused, merr := k.readMembers(ctx, own.describe, own.groups)
		if merr != nil {
			t.GroupsIncomplete = true
			t.Errors = append(t.Errors, "members: "+merr.Error())
		}
		t.Errors = append(t.Errors, sumErrors("members", refused)...)
		// A group that failed for itself (moved coordinator, loading) was not read, like one whose
		// coordinator did not answer; a refusal by the ACLs is permanent, no reading to wait for.
		for _, e := range refused {
			if !errors.Is(e, kerr.GroupAuthorizationFailed) {
				t.GroupsIncomplete = true
			}
		}
		if views == nil {
			views = got
		} else {
			maps.Copy(views, got)
		}
	}
	// What the coordinators said by now: the stream of __consumer_offsets takes it from here (what
	// was written between GroupsFrom and this date may or may not be in it).
	t.GroupsAt = k.opts.Clock.Now().UnixMilli()
	k.mu.Lock()
	k.shareGroups = make(map[string]bool, len(share))
	for name := range share {
		k.shareGroups[name] = true
	}
	k.mu.Unlock()
	var out []Group
	for _, name := range gnames {
		g := groups[name]
		og := Group{Name: name, State: g.State, Type: g.Type, Coordinator: g.Coordinator}
		v, ok := views[name]
		og.Undescribed = !ok
		if ok {
			og.ProtocolType, og.Protocol, og.State, og.Epoch = v.ProtocolType, v.Protocol, v.State, v.Epoch
			og.AssignmentEpoch = v.AssignmentEpoch
			if v.Coordinator != 0 {
				og.Coordinator = v.Coordinator
			}
			for _, m := range v.Members {
				sm := Member{ID: m.ID, InstanceID: m.InstanceID, ClientID: m.ClientID, ClientHost: m.ClientHost, Rack: m.Rack, Assigned: m.Assigned, Worker: m.Worker}
				// Only the groups of the consumer and share types have member epochs; a classic group says none.
				if g.Type == "consumer" || g.Type == "share" {
					e := m.Epoch
					sm.MemberEpoch = &e
				}
				if m.HasTarget {
					tg := m.Target
					if tg == nil {
						tg = map[string][]int32{}
					}
					sm.Target = &tg
				}
				og.Members = append(og.Members, sm)
			}
		}
		out = append(out, og)
	}
	return out
}

// shareLags reads the lag of the share groups among groups, those that the last groups reading
// found: OffsetFetch gives nothing for them, their lag is the one the broker counts. Nothing is
// asked, and nil is given, when there is none (a cluster before Kafka 4.0 has none).
func (k *Kafka) shareLags(ctx context.Context, groups []string) map[string]ShareLag {
	k.mu.Lock()
	names := slices.DeleteFunc(slices.Clone(groups), func(g string) bool { return !k.shareGroups[g] })
	k.mu.Unlock()
	if len(names) == 0 {
		return nil
	}
	read := k.cl.ShareLags(ctx, names)
	out := make(map[string]ShareLag, len(read))
	for name, g := range read {
		sl := ShareLag{}
		if g.Err != nil {
			sl.Unreadable = g.Err.Error()
		}
		if len(g.Topics) > 0 {
			sl.Topics = make(map[string]map[int32]SharePartition, len(g.Topics))
		}
		for topic, parts := range g.Topics {
			pm := make(map[int32]SharePartition, len(parts))
			for p, sp := range parts {
				part := SharePartition{Start: sp.Start, Lag: sp.Lag}
				if sp.Err != nil {
					part.Unreadable = sp.Err.Error()
				}
				pm[p] = part
			}
			sl.Topics[topic] = pm
		}
		out[name] = sl
	}
	return out
}

// hiddenTopics lists, among the topics of the last reading (listed) absent
// from this one, those that still exist out of reach. Without an answer
// nothing is known of them: those hidden stay hidden, the others are
// unchecked, and none reads as deleted.
func (k *Kafka) hiddenTopics(ctx context.Context, listed, wasHidden, names []string) (hidden, unchecked []string, err error) {
	if len(listed) == 0 {
		return nil, nil, nil
	}
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		seen[name] = true
	}
	var gone, back []string
	for _, name := range listed {
		if seen[name] {
			back = append(back, name)
		} else {
			gone = append(gone, name)
		}
	}
	// A topic that is listed again is not refused any more.
	k.refused.unnote(kindTopic, back...)
	if len(gone) == 0 {
		return nil, nil, nil
	}
	// A topic that a broker refused less than an hour ago is not asked for by its name at each cycle: it stays out of reach until then.
	now := k.opts.Clock.Now()
	var held []string
	ask := gone[:0:0]
	for _, name := range gone {
		if _, ok := k.refused.held(kindTopic, name, now); ok {
			held = append(held, name)
		} else {
			ask = append(ask, name)
		}
	}
	sort.Strings(held)
	withHeld := func(h []string) []string {
		if len(held) == 0 {
			return h
		}
		out := append(slices.Clone(h), held...)
		sort.Strings(out)
		return out
	}
	if len(ask) == 0 {
		return held, nil, nil
	}
	gone = ask
	if hidden, err = k.cl.Refused(ctx, gone); err == nil {
		refused := make(map[string]error, len(hidden))
		for _, name := range hidden {
			refused[name] = kerr.TopicAuthorizationFailed
		}
		k.refused.note(kindTopic, refused, now)
		return withHeld(hidden), nil, nil
	}
	before := make(map[string]bool, len(wasHidden))
	for _, name := range wasHidden {
		before[name] = true
	}
	hidden = nil
	for _, name := range gone {
		if before[name] {
			hidden = append(hidden, name)
		} else {
			unchecked = append(unchecked, name)
		}
	}
	return withHeld(hidden), unchecked, err
}

// defaultMinISR is the min.insync.replicas of the brokers, 0 when unknown.
func (k *Kafka) defaultMinISR(brokers []Broker) int32 {
	for i := range brokers {
		if n, err := strconv.Atoi(brokers[i].Config["min.insync.replicas"]); err == nil && n > 0 {
			return int32(n)
		}
	}
	return 0
}

// sumErrors says in one line per cause what a thousand objects report.
// configReadErrors tells the failures of the broker configuration readings: a broker that does not answer (a refused
// connection) is told as BrokerDown, which the verdicts know as a stop; the others are summed as they were.
func configReadErrors(errs map[string]error, brokers []Broker) []string {
	var down []string
	rest := map[string]error{}
	for name, err := range errs {
		id, convErr := strconv.Atoi(name)
		i := slices.IndexFunc(brokers, func(b Broker) bool { return convErr == nil && b.ID == int32(id) })
		if i >= 0 && Unreachable(err) {
			down = append(down, BrokerDown(brokers[i].ID, brokers[i].Host, brokers[i].Port))
			continue
		}
		rest[name] = err
	}
	sort.Strings(down)
	return append(down, sumErrors("broker configs", rest)...)
}

func sumErrors(what string, errs map[string]error) []string {
	by := map[string]int{}
	for _, e := range errs {
		by[e.Error()]++
	}
	var out []string
	for text, n := range by {
		out = append(out, fmt.Sprintf("%s: %d refused: %s", what, n, text))
	}
	sort.Strings(out)
	return out
}

// Load gives what was asked of each broker since the start.
func (k *Kafka) Load() []kafkaclient.BrokerLoad { return k.cl.Load() }

// Features reads the finalized features of the cluster and keeps them for the Topology
// that follows; an error leaves the ones kept, which are given back with it.
func (k *Kafka) Features(ctx context.Context) (*kafkaclient.Features, error) {
	f, err := k.cl.Features(ctx)
	if err != nil {
		return k.keptFeatures(), err
	}
	f.At = k.opts.Clock.Now().UnixMilli()
	k.mu.Lock()
	k.features = f
	k.mu.Unlock()
	return f, nil
}

// keptFeatures gives the last features read, nil before the first. They are never changed
// once kept: a reading replaces them.
func (k *Kafka) keptFeatures() *kafkaclient.Features {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.features
}

// Throttled gives how long is left of the longest delay a broker asked for.
func (k *Kafka) Throttled() time.Duration { return k.cl.Throttled() }

// Check says what the principal of the cluster can read, for koncierge check.
func (k *Kafka) Check(ctx context.Context) []kafkaclient.CheckLine { return k.cl.Check(ctx) }

// reduceTopicConfig keeps the dynamic topic keys, and the min ISR and the retention
// in force: a topic that sets neither has the broker's, which only Kafka resolves
// (log.retention.ms, minutes or hours).
func reduceTopicConfig(kv map[string]kafkaclient.ConfigValue) topicConfig {
	c := topicConfig{dynamic: map[string]string{}}
	for key, v := range kv {
		if v.Source == "DYNAMIC_TOPIC_CONFIG" && !v.Sensitive {
			c.dynamic[key] = v.Value
		}
	}
	if v, ok := kv["min.insync.replicas"]; ok {
		if n, err := strconv.Atoi(v.Value); err == nil && n > 0 {
			c.minISR = int32(n)
		}
	}
	if v, ok := kv["retention.ms"]; ok && !v.Sensitive {
		n, err := strconv.ParseInt(v.Value, 10, 64)
		c.retention, c.retentionRead = n, err == nil
	}
	// The effective values, whatever source sets them: DescribeConfigs gives every key.
	for key, dst := range map[string]*int64{"retention.bytes": &c.retentionBytes, "segment.bytes": &c.segmentBytes, "max.message.bytes": &c.maxMessageBytes} {
		if v, ok := kv[key]; ok && !v.Sensitive {
			*dst, _ = strconv.ParseInt(v.Value, 10, 64)
		}
	}
	if v, ok := kv["message.timestamp.after.max.ms"]; ok && !v.Sensitive {
		if n, err := strconv.ParseInt(v.Value, 10, 64); err == nil {
			c.tsAfterMax = &n
		}
	}
	if v, ok := kv["message.timestamp.type"]; ok && !v.Sensitive {
		c.tsType = v.Value
	}
	if v, ok := kv["cleanup.policy"]; ok && !v.Sensitive {
		c.cleanup = v.Value
	}
	if v, ok := kv["remote.storage.enable"]; ok && v.Value == "true" {
		c.remoteStorage = true
	}
	if len(c.dynamic) == 0 {
		c.dynamic = nil
	}
	return c
}

func selectKeys(kv map[string]kafkaclient.ConfigValue, keys []string) map[string]string {
	out := map[string]string{}
	for _, key := range keys {
		if v, ok := kv[key]; ok && !v.Sensitive {
			out[key] = v.Value
		}
	}
	return out
}

// reduceLogDirs turns the per-broker answers into LogDirs and ReplicaSizes.
//
// A broker that cannot be reached (nothing listens, the connection is refused) is told as BrokerDown tells it, when the
// brokers are given to find its address: the verdicts that wait for a stopped broker read that text and no other.
func reduceLogDirs(dirs []kafkaclient.LogDir, brokers ...Broker) ([]LogDir, []ReplicaSize, []string) {
	var out []LogDir
	var sizes []ReplicaSize
	var errs []string
	count := map[int32]int{} // the directories of each broker: a replica says its own only when there are several
	for _, d := range dirs {
		if d.Dir != "" {
			count[d.Broker]++
		}
	}
	for _, d := range dirs {
		ld := LogDir{Broker: d.Broker, Dir: d.Dir, Total: d.Total, Usable: d.Usable}
		switch {
		case d.Dir != "" && errors.Is(d.Err, kerr.KafkaStorageError):
			ld.Offline, ld.Total, ld.Usable = true, -1, -1 // the directory has failed, the reading has not: no figure
		case d.Err != nil:
			ld.Err = d.Err.Error()
			if i := slices.IndexFunc(brokers, func(b Broker) bool { return b.ID == d.Broker }); i >= 0 && d.Dir == "" && Unreachable(d.Err) {
				errs = append(errs, BrokerDown(d.Broker, brokers[i].Host, brokers[i].Port))
				break
			}
			errs = append(errs, fmt.Sprintf("log dirs of broker %d: %v", d.Broker, d.Err))
		}
		out = append(out, ld)
		for topic, parts := range d.Replicas {
			for p, r := range parts {
				if r.IsFuture {
					continue
				}
				rs := ReplicaSize{Topic: topic, Partition: p, Broker: d.Broker, Size: r.Size}
				if count[d.Broker] > 1 {
					rs.Dir = d.Dir
				}
				sizes = append(sizes, rs)
			}
		}
	}
	return out, sizes, errs
}

// keptIDs gives the brokers set aside that have log directories in the last reading: those
// whose disks keepMuted keeps.
func keptIDs(mute []int32, oldDirs []LogDir) []int32 {
	var keep []int32
	for _, id := range mute {
		if slices.ContainsFunc(oldDirs, func(d LogDir) bool { return d.Broker == id }) {
			keep = append(keep, id)
		}
	}
	return keep
}

// takeBack puts, in place of the disks kept for a broker, what it says now, once it has answered
// again; k.mu is held. A broker that still fails (or says nothing of its disks) stays kept, and
// the absence stays said.
func (k *Kafka) takeBack(back []kafkaclient.LogDir) {
	answered := map[int32]bool{}
	for _, d := range back {
		if d.Err == nil || d.Dir != "" {
			answered[d.Broker] = true
		}
	}
	for _, d := range back {
		if d.Err != nil && d.Dir == "" {
			delete(answered, d.Broker)
		}
	}
	if len(answered) == 0 {
		return
	}
	var fresh []kafkaclient.LogDir
	for _, d := range back {
		if answered[d.Broker] {
			fresh = append(fresh, d)
		}
	}
	read, sizes, errs := reduceLogDirs(fresh)
	k.logDirs = append(slices.DeleteFunc(k.logDirs, func(d LogDir) bool { return answered[d.Broker] }), read...)
	k.replicaSizes = append(slices.DeleteFunc(k.replicaSizes, func(r ReplicaSize) bool { return answered[r.Broker] }), sizes...)
	k.logDirsErrors = slices.DeleteFunc(k.logDirsErrors, func(e string) bool {
		for id := range answered {
			if strings.HasPrefix(e, fmt.Sprintf("log dirs of broker %d:", id)) || IsBrokerDown(e, id) {
				return true
			}
		}
		return false
	})
	k.logDirsErrors = append(k.logDirsErrors, errs...)
	k.logDirsKept = slices.DeleteFunc(k.logDirsKept, func(id int32) bool { return answered[id] })
}

// keepMuted gives, for the brokers that this reading set aside, the log directories and the
// replica sizes of the last reading in place of what this one says of them (the error that
// says they were not asked, and no size): what is shown of a silent broker is what it
// last said. A broker that was never read has nothing to keep.
func keepMuted(mute []int32, oldDirs, dirs []LogDir, oldSizes, sizes []ReplicaSize) ([]LogDir, []ReplicaSize) {
	keep := keptIDs(mute, oldDirs)
	if len(keep) == 0 {
		return dirs, sizes
	}
	outDirs := slices.DeleteFunc(slices.Clone(dirs), func(d LogDir) bool { return slices.Contains(keep, d.Broker) })
	for _, d := range oldDirs {
		if slices.Contains(keep, d.Broker) {
			outDirs = append(outDirs, d)
		}
	}
	outSizes := slices.DeleteFunc(slices.Clone(sizes), func(r ReplicaSize) bool { return slices.Contains(keep, r.Broker) })
	for _, r := range oldSizes {
		if slices.Contains(keep, r.Broker) {
			outSizes = append(outSizes, r)
		}
	}
	return outDirs, outSizes
}

// ACLs lists the ACLs of the cluster.
func (k *Kafka) ACLs(ctx context.Context) ([]security.ACL, error) { return k.cl.ACLs(ctx) }

// SCRAMUsers lists the SCRAM accounts of the cluster.
func (k *Kafka) SCRAMUsers(ctx context.Context) ([]security.SCRAMUser, error) {
	return k.cl.SCRAMUsers(ctx)
}

// Quotas lists the client quotas of the cluster.
func (k *Kafka) Quotas(ctx context.Context) ([]security.Quota, error) { return k.cl.Quotas(ctx) }

// ACLsCreate writes ACLs.
func (k *Kafka) ACLsCreate(ctx context.Context, acls []security.ACL) error {
	return k.cl.CreateACLs(ctx, acls)
}

// ACLsDelete deletes ACLs and counts them.
func (k *Kafka) ACLsDelete(ctx context.Context, acls []security.ACL) (int, error) {
	return k.cl.DeleteACLs(ctx, acls)
}

// SCRAMUpsert creates an account or changes its password.
func (k *Kafka) SCRAMUpsert(ctx context.Context, user, mechanism string, iterations int32, password string) error {
	return k.cl.UpsertSCRAM(ctx, user, mechanism, iterations, password)
}

// SCRAMUpsertDerived creates an account or changes its password, from the salted form.
func (k *Kafka) SCRAMUpsertDerived(ctx context.Context, user string, secret security.SCRAMSecret) error {
	return k.cl.UpsertSCRAMDerived(ctx, user, secret)
}

// SCRAMDelete removes the credential of an account for a mechanism.
func (k *Kafka) SCRAMDelete(ctx context.Context, user, mechanism string) error {
	return k.cl.DeleteSCRAM(ctx, user, mechanism)
}

// QuotaSet sets limits of an entity.
func (k *Kafka) QuotaSet(ctx context.Context, entity []security.QuotaEntity, values map[string]float64) error {
	return k.cl.SetQuota(ctx, entity, values)
}

// QuotaRemove removes limits of an entity.
func (k *Kafka) QuotaRemove(ctx context.Context, entity []security.QuotaEntity, keys []string) error {
	return k.cl.RemoveQuota(ctx, entity, keys)
}

// Scan reads a partition.
func (k *Kafka) Scan(ctx context.Context, topic string, partition int32, from int64, fn func(Record) bool) error {
	return k.cl.Scan(ctx, topic, partition, from, func(r *kgo.Record) bool { return fn(recordOf(r)) })
}

// ScanCommitted reads a partition as a consumer in read_committed does.
func (k *Kafka) ScanCommitted(ctx context.Context, topic string, partition int32, from int64, fn func(Record) bool) error {
	return k.cl.ScanCommitted(ctx, topic, partition, from, func(r *kgo.Record) bool { return fn(recordOf(r)) })
}

// ScanCommittedTo reads a partition as a consumer in read_committed does, up to a stable offset
// that the caller listed.
func (k *Kafka) ScanCommittedTo(ctx context.Context, topic string, partition int32, from, stable int64, fn func(Record) bool) error {
	return k.cl.ScanCommittedTo(ctx, topic, partition, from, stable, func(r *kgo.Record) bool { return fn(recordOf(r)) })
}

// StableOffsets gives the start and the last stable offset of each partition of a topic. A
// listing that ended on its delay, or that lacks partitions (a leader that went mute), has the
// client read the leaders again, so that the next one does not ask the same broker.
func (k *Kafka) StableOffsets(ctx context.Context, topic string) (start, stable map[int32]int64, err error) {
	starts, partialStart, err := k.cl.StartOffsets(ctx, []string{topic})
	if err != nil {
		k.refreshAfter(err)
		return nil, nil, err
	}
	stables, partialStable, err := k.cl.CommittedOffsets(ctx, []string{topic})
	if err != nil {
		k.refreshAfter(err)
		return nil, nil, err
	}
	if len(partialStart)+len(partialStable) > 0 {
		k.cl.RefreshMetadata()
	}
	return starts[topic], stables[topic], nil
}

// StableOffsetsOf gives the last stable offset of the partitions named (collector.StableAsker): one pass, in a cycle of
// the collection the leaders that went silent are left out. A partition that did not answer is absent.
func (k *Kafka) StableOffsetsOf(ctx context.Context, parts map[string][]int32) (map[string]map[int32]int64, error) {
	got, _, err := k.cl.StableOffsetsOf(ctx, parts)
	if err != nil {
		return nil, err
	}
	return map[string]map[int32]int64(got), nil
}

// NewestOf gives the largest timestamp of the partitions named and the position of its message (collector.NewestAsker):
// one pass, in a cycle of the collection the leaders that went silent are left out. A partition that did not answer is
// absent, and a cluster that does not know the request answers kafkaclient.ErrNewestUnsupported.
func (k *Kafka) NewestOf(ctx context.Context, parts map[string][]int32) (map[string]map[int32]kafkaclient.Newest, error) {
	got, _, err := k.cl.NewestOf(ctx, parts)
	return got, err
}

// BatchesOf counts the batches of the partitions of a topic from the offsets given (BatchReader): one Fetch by partition,
// the bytes dropped once counted.
func (k *Kafka) BatchesOf(ctx context.Context, topic string, from map[int32]int64) (map[int32]kafkaclient.BatchRead, error) {
	got, err := k.cl.BatchesOf(ctx, topic, from)
	k.refreshAfter(err)
	return got, err
}

// refreshAfter has the leaders read again when err is a delay.
func (k *Kafka) refreshAfter(err error) {
	if errors.Is(err, context.DeadlineExceeded) {
		k.cl.RefreshMetadata()
	}
}

// Tail reads what is written on a topic from now on.
func (k *Kafka) Tail(ctx context.Context, topic string, fn func(Record) bool) error {
	return k.cl.Tail(ctx, topic, func(r *kgo.Record) bool { return fn(recordOf(r)) })
}

// TailPartition reads what is written on one partition of a topic from now on: only that partition is fetched.
func (k *Kafka) TailPartition(ctx context.Context, topic string, partition int32, fn func(Record) bool) error {
	return k.cl.TailPartition(ctx, topic, partition, func(r *kgo.Record) bool { return fn(recordOf(r)) })
}

func recordOf(r *kgo.Record) Record {
	rec := Record{Partition: r.Partition, Offset: r.Offset, Timestamp: r.Timestamp.UnixMilli(), Key: r.Key, Value: r.Value, Control: r.Attrs.IsControl(),
		Meta: RecordMeta{Known: true, ProducerID: r.ProducerID, ProducerEpoch: r.ProducerEpoch, LeaderEpoch: r.LeaderEpoch,
			Compression: r.Attrs.CompressionType(), TimestampType: r.Attrs.TimestampType()}}
	for _, h := range r.Headers {
		rec.Headers = append(rec.Headers, Header{Key: h.Key, Value: h.Value})
	}
	return rec
}

// OffsetAfter gives the first offset at or after a date.
func (k *Kafka) OffsetAfter(ctx context.Context, topic string, partition int32, ms int64) (int64, error) {
	return k.cl.OffsetAfter(ctx, topic, partition, ms)
}

// OffsetsAfter gives the first offset at or after a date of each partition of
// topics, in one listing; the partitions in error are absent.
func (k *Kafka) OffsetsAfter(ctx context.Context, topics []string, ms int64) (map[string]map[int32]int64, error) {
	return k.cl.OffsetsAfter(ctx, topics, ms)
}

// EndOffsets gives the end offset of each partition of a topic, in one listing; the partitions in
// error are absent.
func (k *Kafka) EndOffsets(ctx context.Context, topic string) (map[int32]int64, error) {
	ends, _, err := k.cl.EndOffsets(ctx, []string{topic})
	if err != nil {
		k.refreshAfter(err)
		return nil, err
	}
	return ends[topic], nil
}

// OpenReader gives a Reader, which reads partitions one after the other on one connection.
func (k *Kafka) OpenReader() Reader { return kafkaReader{k.cl.NewReader()} }

type kafkaReader struct{ r *kafkaclient.Reader }

func (k kafkaReader) ScanTo(ctx context.Context, topic string, partition int32, from, end int64, fn func(Record) bool) error {
	return k.r.ScanTo(ctx, topic, partition, from, end, func(r *kgo.Record) bool { return fn(recordOf(r)) })
}

func (k kafkaReader) Close() { k.r.Close() }

// Producers gives the producers seen on topics within ProducerWindow, by partition, and the open
// transactions.
func (k *Kafka) Producers(ctx context.Context, topics []string) (map[string]map[int32]PartitionProducers, error) {
	return k.cl.Producers(ctx, topics, k.opts.Clock.Now().Add(-ProducerWindow).UnixMilli())
}

// RefreshConfigs has the next reading take every configuration again, unless
// the last one has just done so.
func (k *Kafka) RefreshConfigs() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.opts.Clock.Now().Sub(k.topicCfgAt) >= settling {
		k.topicCfgAt, k.brokerCfgAt = time.Time{}, time.Time{}
		k.topicResets++
		k.brokerResets++
	}
}

// refreshBrokerConfigs has the next reading take the broker configurations
// again, unless the last one has just done so: those of the topics are not
// concerned.
func (k *Kafka) refreshBrokerConfigs() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.opts.Clock.Now().Sub(k.brokerCfgAt) >= settling {
		k.brokerCfgAt = time.Time{}
		k.brokerResets++
	}
}

// AskConfig has the next reading take the configuration of a topic again, whatever the interval and
// however long it comes after: the log of the metadata of the controllers has recorded a change of it,
// and a capture must read the new value to date it. As after a change made here (forget), the topic is
// read again for a few seconds too: a broker may not have applied the record yet. It never waits for a
// reading in flight (it takes mu only), and what it is asked during a reading is for the next. A name
// that is not a topic is no request. Unlike forget it keeps the configuration cached: a reading that
// fails leaves the last values.
func (k *Kafka) AskConfig(name string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.asked == nil {
		k.asked = map[string]bool{}
	}
	k.asked[name] = true
	k.changedAt[name] = k.opts.Clock.Now()
}

// AskBrokerConfigs has the next reading take the configurations of the brokers again, even though the
// last one has just done so (refreshBrokerConfigs does not): the log of the metadata has recorded a
// change of one, and it is the reading after that record that can date it.
func (k *Kafka) AskBrokerConfigs() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.brokerCfgAt = time.Time{}
	k.brokerResets++
}

// TopicConfig lists the whole configuration of a topic.
func (k *Kafka) TopicConfig(ctx context.Context, topic string) ([]ConfigEntry, error) {
	cfg, err := k.cl.TopicConfigWithSynonyms(ctx, topic)
	if err != nil {
		return nil, err
	}
	return configEntries(cfg), nil
}

// BrokerConfig lists the whole configuration of a broker.
func (k *Kafka) BrokerConfig(ctx context.Context, id int32) ([]ConfigEntry, error) {
	cfg, err := k.cl.BrokerConfigWithSynonyms(ctx, id)
	if err != nil {
		return nil, err
	}
	return configEntries(cfg), nil
}

func configEntries(kv map[string]kafkaclient.ConfigValue) []ConfigEntry {
	out := make([]ConfigEntry, 0, len(kv))
	for key, v := range kv {
		e := ConfigEntry{Key: key, Source: v.Source, Sensitive: v.Sensitive, ReadOnly: v.ReadOnly, Type: v.Type}
		if !v.Sensitive {
			e.Value = v.Value
		}
		for _, s := range v.Synonyms {
			e.Synonyms = append(e.Synonyms, ConfigSynonym{Name: s.Name, Value: s.Value, Source: s.Source})
		}
		out = append(out, e)
	}
	SortConfig(out)
	return out
}

// keptChains keeps of the periodic reading only the chains that say something: two origins or more. That of a secret
// holds no value, whatever Kafka says.
func keptChains(entries []ConfigEntry) []ConfigEntry {
	for i := range entries {
		e := &entries[i]
		if len(e.Synonyms) < 2 {
			e.Synonyms = nil
			continue
		}
		if Kind(e.Key, e.Sensitive) == KindSecret {
			for j := range e.Synonyms {
				e.Synonyms[j].Value = ""
			}
		}
	}
	return entries
}

// forget drops what is cached of a topic, so that the next reading shows it.
// A broker learns of a change a few milliseconds after the answer to it and
// could give the old value back: the topic is read again for a while.
func (k *Kafka) forget(name string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.topicCfg, name)
	k.changedAt[name] = k.opts.Clock.Now()
}

// TopicCreate creates a topic.
func (k *Kafka) TopicCreate(ctx context.Context, name string, partitions int32, replication int16, config map[string]*string) error {
	return k.cl.CreateTopic(ctx, name, partitions, replication, config)
}

// TopicAlter sets and removes keys of a topic.
func (k *Kafka) TopicAlter(ctx context.Context, name string, config map[string]*string) error {
	defer k.forget(name)
	return k.cl.AlterTopicConfig(ctx, name, config)
}

// TopicPartitions brings a topic to total partitions.
func (k *Kafka) TopicPartitions(ctx context.Context, name string, total int) error {
	return k.cl.AddPartitions(ctx, name, total)
}

// TopicDelete deletes a topic.
func (k *Kafka) TopicDelete(ctx context.Context, name string) error {
	defer k.forget(name)
	return k.cl.DeleteTopic(ctx, name)
}

// RecordsDelete deletes the messages of a topic before the offsets given.
func (k *Kafka) RecordsDelete(ctx context.Context, topic string, before map[int32]int64) error {
	_, err := k.cl.DeleteRecords(ctx, topic, before)
	return err
}

// Produce writes one record.
func (k *Kafka) Produce(ctx context.Context, topic string, rec Record) (int32, int64, error) {
	r := &kgo.Record{Topic: topic, Key: rec.Key, Value: rec.Value, Partition: rec.Partition}
	for _, h := range rec.Headers {
		r.Headers = append(r.Headers, kgo.RecordHeader{Key: h.Key, Value: h.Value})
	}
	return k.cl.Produce(ctx, r, rec.Partition >= 0)
}

// ProduceBatch writes records in order and waits for every acknowledgment.
func (k *Kafka) ProduceBatch(ctx context.Context, topic string, recs []Record) error {
	if len(recs) == 0 {
		return nil
	}
	manual := recs[0].Partition >= 0
	out := make([]*kgo.Record, len(recs))
	for i, rec := range recs {
		if (rec.Partition >= 0) != manual {
			return errors.New("produce batch: records with a partition and records without one")
		}
		r := &kgo.Record{Topic: topic, Key: rec.Key, Value: rec.Value, Partition: rec.Partition}
		for _, h := range rec.Headers {
			r.Headers = append(r.Headers, kgo.RecordHeader{Key: h.Key, Value: h.Value})
		}
		out[i] = r
	}
	return k.cl.ProduceBatch(ctx, out, manual)
}

// ProduceRecords writes records in order and says for each its partition and offset, or its refusal.
func (k *Kafka) ProduceRecords(ctx context.Context, topic string, recs []Record) ([]Written, error) {
	if len(recs) == 0 {
		return nil, nil
	}
	manual := recs[0].Partition >= 0
	out := make([]*kgo.Record, len(recs))
	for i, rec := range recs {
		if (rec.Partition >= 0) != manual {
			return nil, errors.New("produce records: records with a partition and records without one")
		}
		r := &kgo.Record{Topic: topic, Key: rec.Key, Value: rec.Value, Partition: rec.Partition}
		for _, h := range rec.Headers {
			r.Headers = append(r.Headers, kgo.RecordHeader{Key: h.Key, Value: h.Value})
		}
		out[i] = r
	}
	return k.cl.ProduceRecords(ctx, out, manual)
}

// OffsetsCommit writes offsets of a group.
func (k *Kafka) OffsetsCommit(ctx context.Context, group string, offsets map[string]map[int32]int64) error {
	return k.cl.CommitOffsets(ctx, group, offsets)
}

// OffsetsDelete removes offsets of a group.
func (k *Kafka) OffsetsDelete(ctx context.Context, group string, partitions map[string][]int32) error {
	return k.cl.DeleteOffsets(ctx, group, partitions)
}

// GroupDelete deletes a group that has no member.
func (k *Kafka) GroupDelete(ctx context.Context, group string) error {
	return k.cl.DeleteGroup(ctx, group)
}

// MemberRemove makes a static member leave its group.
func (k *Kafka) MemberRemove(ctx context.Context, group, member, instance string) error {
	return k.cl.RemoveMember(ctx, group, member, instance)
}

// ReplicasMove starts moves.
func (k *Kafka) ReplicasMove(ctx context.Context, moves []Move) (map[PartitionRef]error, error) {
	list := make([]kafkaclient.Assignment, len(moves))
	for i, m := range moves {
		list[i] = kafkaclient.Assignment{Topic: m.Topic, Partition: m.Partition, Replicas: m.Replicas, FactorChange: m.FactorChange}
	}
	return flatRefused(k.cl.AlterAssignments(ctx, list))
}

// ReplicasCancel stops moves in progress.
func (k *Kafka) ReplicasCancel(ctx context.Context, parts []PartitionRef) (map[PartitionRef]error, error) {
	list := make([]kafkaclient.Assignment, len(parts))
	for i, p := range parts {
		list[i] = kafkaclient.Assignment{Topic: p.Topic, Partition: p.Partition}
	}
	return flatRefused(k.cl.AlterAssignments(ctx, list))
}

// ReplicasMoving lists the moves in progress.
func (k *Kafka) ReplicasMoving(ctx context.Context) ([]PartitionRef, error) {
	moves, err := k.cl.Reassignments(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]PartitionRef, len(moves))
	for i, m := range moves {
		out[i] = PartitionRef{m.Topic, m.Partition}
	}
	return out, nil
}

// LeadersElect gives partitions back to their first replica, by lots.
func (k *Kafka) LeadersElect(ctx context.Context, parts []PartitionRef) (map[PartitionRef]error, error) {
	out := map[PartitionRef]error{}
	for lot := range slices.Chunk(parts, electLot) {
		by := map[string][]int32{}
		for _, p := range lot {
			by[p.Topic] = append(by[p.Topic], p.Partition)
		}
		refused, err := flatRefused(k.cl.ElectPreferred(ctx, by))
		if err != nil {
			return nil, err
		}
		maps.Copy(out, refused)
	}
	return out, nil
}

// ThrottleBrokers sets the rate of a throttle, a broker configuration.
func (k *Kafka) ThrottleBrokers(ctx context.Context, brokers []int32, rate int64) error {
	defer k.refreshBrokerConfigs()
	return k.cl.ThrottleBrokers(ctx, brokers, rate)
}

// ThrottleTopics sets the replicas of a throttle.
func (k *Kafka) ThrottleTopics(ctx context.Context, topics map[string]TopicThrottle) error {
	list := make(map[string]kafkaclient.ThrottledReplicas, len(topics))
	for name, t := range topics {
		defer k.forget(name)
		list[name] = kafkaclient.ThrottledReplicas{Leader: t.Leader, Follower: t.Follower}
	}
	return k.cl.ThrottleTopics(ctx, list)
}

func flatRefused(by map[string]map[int32]error, err error) (map[PartitionRef]error, error) {
	if err != nil {
		return nil, err
	}
	out := map[PartitionRef]error{}
	for topic, parts := range by {
		for id, e := range parts {
			out[PartitionRef{topic, id}] = e
		}
	}
	return out, nil
}

// Offsets reads the end and start offsets of the topics and the commits of
// the groups. A broker that does not answer a step within
// kafkaclient.StepTimeout leaves what the others gave, and is told in Errors
// (or GroupErrors for the groups it coordinates). That broker is left out of
// the steps that follow only if ctx carries a cycle (kafkaclient.Cycle, opened
// by the collector); an action calls without one and asks every broker at each
// step.
func (k *Kafka) Offsets(ctx context.Context, topics []string, groups []string) (*OffsetsSample, error) {
	began := k.opts.Clock.Now().UnixMilli()
	s := &OffsetsSample{At: began, Began: began}
	// The admin client reads every topic when it is given none.
	ends := topics == nil || len(topics) > 0
	if ends {
		end, partial, err := k.cl.EndOffsets(ctx, topics)
		if err != nil {
			return nil, fmt.Errorf("end offsets: %w", err)
		}
		s.End, s.At = end, k.opts.Clock.Now().UnixMilli()
		for _, e := range partial {
			s.Errors = append(s.Errors, "end offsets: "+e.Error())
		}
		start, partial, err := k.cl.StartOffsets(ctx, topics)
		if err != nil {
			s.Errors = append(s.Errors, "start offsets: "+err.Error())
		} else {
			s.Start = start
			for _, e := range partial {
				s.Errors = append(s.Errors, "start offsets: "+e.Error())
			}
		}
	}
	commits, gerrs, err := k.commitsOf(ctx, groups)
	if err != nil {
		s.Errors = append(s.Errors, "commits: "+err.Error())
	}
	s.Commits = make(map[string]map[string]map[int32]int64, len(commits))
	for g, topics := range commits {
		m := make(map[string]map[int32]int64, len(topics))
		for topic, parts := range topics {
			pm := make(map[int32]int64, len(parts))
			for p, c := range parts {
				pm[p] = c.Offset
			}
			m[topic] = pm
		}
		s.Commits[g] = m
	}
	if len(gerrs) > 0 {
		s.GroupErrors = make(map[string]string, len(gerrs))
		for g, e := range gerrs {
			s.GroupErrors[g] = e.Error()
		}
	}
	s.Share = k.shareLags(ctx, groups)
	s.Done = k.opts.Clock.Now().UnixMilli()
	if !ends {
		s.At = s.Done
	}
	s.Mute = kafkaclient.Mute(ctx)
	return s, nil
}

// TopicsOpinion is what one broker, other than the one of the first reading, says of a sample of topics.
type TopicsOpinion struct {
	Broker int32
	// Topics gives, for each topic asked, what that broker says of it.
	Topics map[string]kafkaclient.TopicView
}

// TopicsOpinions asks, by name, the brokers other than the one that served topo (Topology.ReadBy), one after the
// other and at most n of them, what they say of the topics (kafkaclient.OpinionSample of them at most), in a cycle
// or out of one. It stops at the first opinion for which stop says true (nil: none stops it), that opinion
// being the last of the result: a caller that has what it wanted does not ask the others. Brokers that do not
// answer are left out of the result, and the error is given only when none answered; the context that runs
// out ends the questions, and the opinions already given stand; each question is also bounded by the read timeout
// of ctx (WithReadTimeout) if it has one. With no other broker to ask, which is not an
// error, it gives no opinion and no error: a caller tells that apart from a failure by the empty list.
func (k *Kafka) TopicsOpinions(ctx context.Context, topo *Topology, names []string, n int, stop func(TopicsOpinion) bool) ([]TopicsOpinion, error) {
	var out []TopicsOpinion
	var last error
	asked := 0
	for _, id := range k.cl.OtherBrokers(ctx, topo.ReadBy, n) {
		if ctx.Err() != nil {
			break
		}
		asked++
		actx, cancel := readContext(ctx)
		views, err := k.cl.TopicsAt(actx, id, names)
		cancel()
		if err != nil {
			last = err
			continue
		}
		o := TopicsOpinion{Broker: id, Topics: views}
		out = append(out, o)
		if stop != nil && stop(o) {
			break
		}
	}
	if len(out) == 0 && asked > 0 {
		if last == nil {
			last = ctx.Err()
		}
		return nil, last
	}
	return out, nil
}

// totalOpinionBrokers is how many other brokers the total of a first reading is asked of: a total is a read of the
// whole metadata, and more than two would cost too much.
const totalOpinionBrokers = 2

type readTimeoutKey struct{}

// WithReadTimeout gives the context of a second opinion (TopicsOpinions, TotalOpinion) a bound for each read of a
// broker: the questions of a preview, which an action waits for, are cut after d where the ones of a cycle keep
// the step of the client (kafkaclient.StepTimeout). The two brokers of a total are asked at once, so that two that
// are mute cost d and not two steps.
func WithReadTimeout(ctx context.Context, d time.Duration) context.Context {
	return context.WithValue(ctx, readTimeoutKey{}, d)
}

// ReadTimeout is the bound of each read of a broker that WithReadTimeout gave ctx, 0 when it has none.
func ReadTimeout(ctx context.Context) time.Duration {
	d, _ := ctx.Value(readTimeoutKey{}).(time.Duration)
	return d
}

// readContext is the context of one read of one broker: ctx itself, or bounded when it has a read timeout.
func readContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if d := ReadTimeout(ctx); d > 0 {
		return context.WithTimeout(ctx, d)
	}
	return ctx, func() {}
}

// rereadBrokers is how many other brokers ReadAgain asks at most.
const rereadBrokers = 3

// ReadAgain asks the brokers other than the one that served topo (Topology.ReadBy), one after the other and three at
// most, for the structure of the topics, each within the read timeout of ctx (WithReadTimeout) if it has one. For
// each one it puts the leader, epoch, replicas, ISR and offline replicas it tells in a copy of topo (the partitions of
// the topics of the same ID; Adding and Removing stay, they come from the controller) and asks fresh whether that copy
// is good enough: if it is, those partitions are put in topo and the broker is given. An answer of another cluster is
// left aside. ok is false when no broker did better, with an error when others were asked and none answered.
func (k *Kafka) ReadAgain(ctx context.Context, topo *Topology, fresh func(*Topology) (bool, error)) (broker int32, ok bool, err error) {
	var last error
	asked := 0
	answered := false // a broker of this cluster gave an answer, whatever its worth: an error of another is not the news
	for _, id := range k.cl.OtherBrokers(ctx, topo.ReadBy, rereadBrokers) {
		if ctx.Err() != nil {
			break
		}
		asked++
		actx, cancel := readContext(ctx)
		md, merr := k.cl.MetadataAt(actx, id)
		cancel()
		if merr != nil {
			last = merr
			continue
		}
		if md.ClusterID != topo.ClusterID {
			continue
		}
		answered = true
		cp := *topo
		cp.Topics = slices.Clone(topo.Topics)
		for i := range cp.Topics {
			tm, found := md.Topics[cp.Topics[i].Name]
			if !found || tm.Err != nil || tm.ID == "" || tm.ID != cp.Topics[i].ID {
				continue
			}
			cp.Topics[i].Partitions = slices.Clone(cp.Topics[i].Partitions)
			for j := range cp.Topics[i].Partitions {
				p := &cp.Topics[i].Partitions[j]
				// tm.Partitions is sorted by ID (topicMetas)
				if x, hit := slices.BinarySearchFunc(tm.Partitions, p.ID, func(m kafkaclient.PartitionMeta, id int32) int { return cmp.Compare(m.ID, id) }); hit {
					m := tm.Partitions[x]
					p.Leader, p.LeaderEpoch, p.Replicas, p.ISR, p.Offline = m.Leader, m.LeaderEpoch, m.Replicas, m.ISR, m.OfflineReplicas
				}
			}
		}
		good, ferr := fresh(&cp)
		if ferr != nil {
			return 0, false, ferr
		}
		if good {
			topo.Topics = cp.Topics
			return id, true, nil
		}
	}
	if asked > 0 && !answered && last != nil {
		return 0, false, last
	}
	return 0, false, nil
}

// TotalOpinion gives the total of the partitions that the brokers other than the one that served topo list: the
// greatest of the totals of two of them (two are asked whether topo says which broker served it or not: a
// broker that lags may be any of them), and the broker that gave it. The two are asked at once, each within the
// read timeout of ctx (WithReadTimeout) if it has one, and both are waited for: the first to answer may be the one that lags, and the greater
// total is what tells it. ok is false, with no error, when there is no other broker to ask; an error when others were
// asked and none answered.
func (k *Kafka) TotalOpinion(ctx context.Context, topo *Topology) (partitions int, broker int32, ok bool, err error) {
	ids := k.cl.OtherBrokers(ctx, topo.ReadBy, totalOpinionBrokers)
	if len(ids) == 0 {
		return 0, 0, false, nil
	}
	type answer struct {
		n   int
		err error
	}
	answers := make([]answer, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Go(func() {
			actx, cancel := readContext(ctx)
			defer cancel()
			answers[i].n, answers[i].err = k.cl.PartitionsAt(actx, id)
		})
	}
	wg.Wait()
	for i, a := range answers { // in the order asked: of two equal totals, the first
		if a.err != nil {
			err = a.err
			continue
		}
		if !ok || a.n > partitions {
			partitions, broker, ok = a.n, ids[i], true
		}
	}
	if ok {
		return partitions, broker, true, nil
	}
	return 0, 0, false, err
}

// NothingLeft says whether a consumer in read_committed that stands at from has nothing to read up to end, the last
// stable offset (collector.LeftAsker); sure is false when the question was not answered (kafkaclient.NothingLeft).
func (k *Kafka) NothingLeft(ctx context.Context, topic string, partition int32, from, end int64) (to int64, none, sure bool) {
	return k.cl.NothingLeft(ctx, topic, partition, from, end)
}

// LeftDenied says whether the last question of NothingLeft on a partition was refused for lack of the right to read it.
func (k *Kafka) LeftDenied(topic string, partition int32) bool {
	return k.cl.LeftDenied(topic, partition)
}
