// Package source defines what the collector reads from a cluster, whether
// a real Kafka (source/kafka) or the in-process simulator (internal/sim):
// a Topology (slow-changing structure, probed every topology_interval) and
// an OffsetsSample (end offsets and commits, probed every offsets_interval).
// Every time is a Unix millisecond.
package source

import (
	"context"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/security"
)

// Reader reads partitions of a topic one after the other on one connection that it keeps between
// them. A source that can open one (a Kafka, which would otherwise open a client for each partition)
// has an OpenReader() Reader, as does one that lists in few requests, for all the partitions of a topic, the
// offsets that a reading of every partition needs: EndOffsets(ctx, topic) (map[int32]int64, error), and the
// OffsetsAfter that the actions use. It is not for concurrent use.
type Reader interface {
	// ScanTo is Scan up to the end offset given, which the caller listed.
	ScanTo(ctx context.Context, topic string, partition int32, from, end int64, fn func(Record) bool) error
	Close()
}

// PartitionTailer is what a source gives when it can follow one partition of a topic without reading the others
// (Tail reads them all). A source that has none is followed by Tail, and the records of the other partitions are
// left out by the caller.
type PartitionTailer interface {
	// TailPartition is Tail of one partition.
	TailPartition(ctx context.Context, topic string, partition int32, fn func(Record) bool) error
}

// BatchReader is what a source gives when it can count the batches of a partition, as the log holds them, without
// reading a message (Kafka: one Fetch of at most kafkaclient.BatchesBytes by partition, a batch more when the first is
// bigger). It gives, by partition, the count of the headers or why there is none; the error is for a topic that cannot be
// located. What a source without it answers is that the cluster cannot be asked.
type BatchReader interface {
	BatchesOf(ctx context.Context, topic string, from map[int32]int64) (map[int32]kafkaclient.BatchRead, error)
}

// Source is one cluster as seen by the collector.
type Source interface {
	// Topology reads brokers, quorum, topics with partitions and configs,
	// log dir sizes and consumer groups with their members. Partial
	// failures (a broker that does not answer) are reported in
	// Topology.Errors; the error is returned only when nothing was read.
	Topology(ctx context.Context) (*Topology, error)
	// ClusterID reads the id of the cluster and nothing else, by a request for the metadata of no topic.
	// The collector asks it after each reading it means to keep (the guard of clusterid.go), and alone while
	// the address answers for another cluster, to know whether it answers for the cluster whose history it
	// keeps. "" when the cluster gives none.
	ClusterID(ctx context.Context) (string, error)
	// Offsets reads the end and start offsets of every partition and the
	// committed offsets of every group; groups lists the groups to ask
	// (nil: every group of the last topology). An empty topics reads no
	// topic, only the commits.
	Offsets(ctx context.Context, topics []string, groups []string) (*OffsetsSample, error)
	// Scan reads a partition from an offset up to its end at the time of the
	// call, until fn returns false. It leaves no state on the cluster.
	Scan(ctx context.Context, topic string, partition int32, from int64, fn func(Record) bool) error
	// ScanCommitted is Scan as a consumer in read_committed reads: the messages of an
	// aborted transaction are left out, and the end is the last stable offset, before the
	// first transaction still open. The markers of the transactions are given, with
	// Control set and no message in them, so that a caller sees its position move over
	// them; a silence before the end is kafkaclient.ErrScanIdle, never an end. What a
	// replay reads.
	ScanCommitted(ctx context.Context, topic string, partition int32, from int64, fn func(Record) bool) error
	// ScanCommittedTo is ScanCommitted up to a stable offset that the caller listed (see
	// StableOffsets), not one listed again: a caller that decides from that offset reads up to
	// the same one. A stable offset that went back since leaves a silence, never an end.
	ScanCommittedTo(ctx context.Context, topic string, partition int32, from, stable int64, fn func(Record) bool) error
	// StableOffsets gives, by partition of a topic, the start of the log and its last
	// stable offset: where a read_committed consumer begins and where it stops. A
	// partition that could not be read is absent.
	StableOffsets(ctx context.Context, topic string) (start, stable map[int32]int64, err error)
	// Tail reads what is written on a topic from now on, every partition, until
	// fn returns false or ctx ends. It leaves no state on the cluster.
	Tail(ctx context.Context, topic string, fn func(Record) bool) error
	// OffsetAfter gives the first offset at or after a date (ms), the end
	// offset when there is none.
	OffsetAfter(ctx context.Context, topic string, partition int32, ms int64) (int64, error)
	// Producers gives, by topic and partition, the IDs of the producers seen
	// writing to it within ProducerWindow, as the leader of the partition knows
	// them (DescribeProducers): Kafka only keeps the idempotent and transactional
	// ones. It also gives where the oldest transaction still open on the
	// partition began, whatever its age. It asks every leader of the topics: give
	// it few. A topic absent from the answer could not be counted; a partition
	// whose leader did not answer is Unknown, the others of its topic stay.
	Producers(ctx context.Context, topics []string) (map[string]map[int32]PartitionProducers, error)
	// Topic reads one topic by its name and nothing else of the cluster (its partitions, not its
	// configuration, which TopicConfig lists); nil when there is none. What a replay to another
	// cluster reads of the cluster it writes to.
	Topic(ctx context.Context, name string) (*Topic, error)
	// RefreshConfigs has the next Topology read every configuration again.
	RefreshConfigs()
	// Features reads the finalized features of the cluster (one ApiVersions request to
	// one broker) and keeps them: the Topology that follows carries them. A cluster that
	// does not answer leaves what was kept, which the call gives back with the error
	// (nil when nothing was ever read); one that tells none gives nil and no error.
	Features(ctx context.Context) (*kafkaclient.Features, error)
	// TopicConfig and BrokerConfig list the whole configuration, as it is now.
	TopicConfig(ctx context.Context, topic string) ([]ConfigEntry, error)
	BrokerConfig(ctx context.Context, id int32) ([]ConfigEntry, error)
	// The writes check nothing: the plans of the actions do. A nil value in
	// a configuration removes the key.
	TopicCreate(ctx context.Context, name string, partitions int32, replication int16, config map[string]*string) error
	TopicAlter(ctx context.Context, name string, config map[string]*string) error
	TopicPartitions(ctx context.Context, name string, total int) error
	TopicDelete(ctx context.Context, name string) error
	// RecordsDelete deletes the messages of a topic before the offsets given,
	// by partition (DeleteRecords). A partition it refuses is told in the
	// error, with the others done: a topic kept by compaction only refuses all
	// of them.
	RecordsDelete(ctx context.Context, topic string, before map[int32]int64) error
	// Produce writes one record and gives its partition and offset; a
	// negative Partition lets the key decide.
	Produce(ctx context.Context, topic string, rec Record) (int32, int64, error)
	// ProduceBatch writes records to a topic in order and returns once every one
	// is acknowledged. The records go to their Partition when all of them have
	// one (a replay into a topic of as many partitions), else all of them go
	// where their key decides (a mix of the two is refused). Their timestamp is
	// the time of the write. An error may leave a part of the records written: a
	// *kafkaclient.PartialWrite says how many, from the first, are acknowledged; the
	// caller that tries again may double the others.
	ProduceBatch(ctx context.Context, topic string, recs []Record) error
	// ProduceRecords writes records as ProduceBatch does and says for each one, in the order they were
	// given, the partition and the offset it was acknowledged at, or why it was not (Written). A
	// record that is refused does not make the call fail: the others are told as they are. The error
	// is for a call that wrote nothing (an unknown topic, a mix of records with and without a
	// partition, no client).
	ProduceRecords(ctx context.Context, topic string, recs []Record) ([]Written, error)
	OffsetsCommit(ctx context.Context, group string, offsets map[string]map[int32]int64) error
	OffsetsDelete(ctx context.Context, group string, partitions map[string][]int32) error
	// ReplicasMove starts moves, ReplicasCancel stops those in progress, and
	// both give back what the cluster refused; a move goes on without Koncierge.
	ReplicasMove(ctx context.Context, moves []Move) (map[PartitionRef]error, error)
	ReplicasCancel(ctx context.Context, parts []PartitionRef) (map[PartitionRef]error, error)
	// ReplicasMoving lists the moves in progress: one request, however large
	// the cluster.
	ReplicasMoving(ctx context.Context) ([]PartitionRef, error)
	// LeadersElect gives partitions back to their first replica.
	LeadersElect(ctx context.Context, parts []PartitionRef) (map[PartitionRef]error, error)
	// ThrottleBrokers sets the rate of a throttle, in bytes per second; 0
	// removes it. ThrottleTopics sets the replicas it applies to.
	ThrottleBrokers(ctx context.Context, brokers []int32, rate int64) error
	ThrottleTopics(ctx context.Context, topics map[string]TopicThrottle) error
	// ACLs, SCRAMUsers and Quotas read the security of the cluster as it is now:
	// the captures hold none of it. Each says, by an error of the package
	// security, why it has nothing to give rather than give an empty list:
	// ErrNoAuthorizer (no authorizer on the cluster, so no ACL to list),
	// ErrDenied (the account of Koncierge may not read it) or ErrUnsupported
	// (the cluster does not know the request). A SCRAM account never comes with
	// its secret.
	ACLs(ctx context.Context) ([]security.ACL, error)
	SCRAMUsers(ctx context.Context) ([]security.SCRAMUser, error)
	Quotas(ctx context.Context) ([]security.Quota, error)
	// The writes of the security check nothing, like the others. ACLsCreate
	// writes the ACLs exactly as given; ACLsDelete deletes those that match
	// exactly (the resource, the pattern, the principal, the host, the
	// operation and the permission) and counts them. SCRAMUpsert creates an
	// account or changes its password for a mechanism, SCRAMDelete removes the
	// credential: the password goes to the cluster salted and is kept nowhere.
	// QuotaSet sets limits of an entity and leaves its others; QuotaRemove
	// removes the limits named.
	ACLsCreate(ctx context.Context, acls []security.ACL) error
	ACLsDelete(ctx context.Context, acls []security.ACL) (int, error)
	SCRAMUpsert(ctx context.Context, user, mechanism string, iterations int32, password string) error
	// SCRAMUpsertDerived is SCRAMUpsert for a password already salted (the approval of a
	// request keeps that, never the password): the cluster gets the salt and the salted
	// password as they are.
	SCRAMUpsertDerived(ctx context.Context, user string, secret security.SCRAMSecret) error
	SCRAMDelete(ctx context.Context, user, mechanism string) error
	QuotaSet(ctx context.Context, entity []security.QuotaEntity, values map[string]float64) error
	QuotaRemove(ctx context.Context, entity []security.QuotaEntity, keys []string) error
	// Close releases the connection.
	Close()
	// GroupDelete deletes a group that has no member, and the positions it holds (DeleteGroups): Kafka refuses a group that has
	// members (NON_EMPTY_GROUP) and one that does not exist (GROUP_ID_NOT_FOUND).
	GroupDelete(ctx context.Context, group string) error
	// MemberRemove makes a static member leave its group (LeaveGroup with its member id and its instance, both read at the
	// preview): Kafka refuses itself, member by member, an identity that is no longer the one of the instance
	// (FENCED_INSTANCE_ID) and an unknown member (UNKNOWN_MEMBER_ID).
	MemberRemove(ctx context.Context, group, member, instance string) error
}

// RackAwareSelector is the replica.selector.class that lets a consumer read a
// copy of its rack (KIP-392); without it, every consumer reads the leader.
const RackAwareSelector = "org.apache.kafka.common.replica.RackAwareReplicaSelector"

// ProducerWindow is how recent the last write of a producer must be for it to
// count: Kafka keeps the state of an idle producer for a day by default
// (producer.id.expiration.ms).
const ProducerWindow = 15 * time.Minute

// PartitionProducers is what the leader of a partition tells of its producers:
// the distinct IDs active within ProducerWindow, the start offset of the oldest
// open transaction (-1 when none), or Unknown when it did not answer.
type PartitionProducers = kafkaclient.PartitionProducers

// ProducerIDs gives the distinct IDs by topic of an answer of Producers, for the
// topics whose every partition answered: a topic with a partition Unknown is
// left out, as it could not be counted.
func ProducerIDs(got map[string]map[int32]PartitionProducers) map[string][]int64 {
	out := make(map[string][]int64, len(got))
topics:
	for topic, parts := range got {
		seen := map[int64]bool{}
		for _, p := range parts {
			if p.Unknown {
				continue topics
			}
			for _, id := range p.Active {
				seen[id] = true
			}
		}
		out[topic] = slices.Sorted(maps.Keys(seen))
	}
	return out
}

// PartitionRef names a partition.
type PartitionRef struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
}

// Move is where the replicas of a partition go.
type Move struct {
	PartitionRef
	Replicas []int32
	// FactorChange says that the move may change the replication factor of the partition (a
	// job of replication, or what undoes or retries one): zero forbids it, as Kafka 4.1 does.
	FactorChange bool
}

// TopicThrottle names the replicas a topic throttles, as partition:broker lists;
// empty removes them.
type TopicThrottle struct {
	Leader, Follower string
}

// ThrottleKeys are the configuration keys of a throttle, which a broker and a
// topic carry only for the time of a move: two rates, then two lists of replicas.
var ThrottleKeys = []string{kafkaclient.LeaderThrottleRate, kafkaclient.FollowerThrottleRate, kafkaclient.LeaderThrottleReplicas, kafkaclient.FollowerThrottleReplicas}

// Written is what became of a record of ProduceRecords.
type Written = kafkaclient.Written

// Record is one message.
type Record struct {
	Partition  int32
	Offset     int64
	Timestamp  int64 // ms
	Key, Value []byte
	Headers    []Header
	// Control says that the record is the marker of a transaction (commit or abort):
	// it holds no message. Only ScanCommitted gives them.
	Control bool
	// Meta is what the batch of the record says of how it was written; Known is false for a source that does not tell it.
	Meta RecordMeta
}

// RecordMeta is what the batch that holds a record says of how it was written: the producer that wrote it, the epoch of the leader
// that took it, how the batch was compressed and where its date comes from. The sequence of the producer is not here: the client does
// not give it.
type RecordMeta struct {
	// Known says that the source gave these fields; the others are meaningless without it.
	Known bool
	// ProducerID and ProducerEpoch are those of the producer of the batch; both -1 when it had none (a producer that is not
	// idempotent): a negative ProducerID is "no producer", 0 is an identifier like another.
	ProducerID    int64
	ProducerEpoch int16
	// LeaderEpoch is the epoch of the leader of the partition when the batch was written, -1 when the format of the log has none.
	LeaderEpoch int32
	// Compression is 0 for none, 1 gzip, 2 snappy, 3 lz4, 4 zstd.
	Compression uint8
	// TimestampType is 0 when the date is that of the producer (create time), 1 when the broker gave it (log append time), -1
	// when the record has none.
	TimestampType int8
}

// Header is one header of a message.
type Header struct {
	Key   string
	Value []byte
}

// Sources of a configuration entry, as Kafka names them.
const (
	ConfigDynamicTopic = "DYNAMIC_TOPIC_CONFIG"
	ConfigStaticBroker = "STATIC_BROKER_CONFIG"
	// ConfigDynamicBroker is a value set on the broker itself; ConfigDynamicDefault one set for every broker (entity-default),
	// which a broker without its own takes.
	ConfigDynamicBroker  = "DYNAMIC_BROKER_CONFIG"
	ConfigDynamicDefault = "DYNAMIC_DEFAULT_BROKER_CONFIG"
	ConfigDefault        = "DEFAULT_CONFIG"
)

// ConfigEntry is one configuration key. Value is empty when Sensitive. Type and Synonyms are what Kafka says
// of one resource when it is asked for them ("" and none from the periodic reading): the type of the entry and
// the chain of what could give its value, from the one that applies to the one that would without it.
type ConfigEntry struct {
	Key       string          `json:"key"`
	Value     string          `json:"value"`
	Source    string          `json:"source"`
	Sensitive bool            `json:"sensitive,omitempty"`
	ReadOnly  bool            `json:"-"`
	Type      string          `json:"type,omitempty"`
	Synonyms  []ConfigSynonym `json:"synonyms,omitempty"`
}

// ConfigSynonym is one link of that chain: the key under which Kafka reads the value (the name on the broker
// for a topic setting), its value and its source.
type ConfigSynonym struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Source string `json:"source"`
}

// SortConfig puts what was set on the object first, then the keys by name.
func SortConfig(entries []ConfigEntry) {
	rank := func(e ConfigEntry) int {
		if e.Source == ConfigDefault {
			return 1
		}
		return 0
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if a, b := rank(entries[i]), rank(entries[j]); a != b {
			return a < b
		}
		return entries[i].Key < entries[j].Key
	})
}

// ConfigState is when the configurations were last read, and how often. At is the last full
// reading of the topics; Topic.ConfigAt and Broker.ConfigAt say when each one was really read.
type ConfigState struct {
	At int64 `json:"at"`
	// EveryMs is the period in use, AdviceMs the one the size of the cluster advises.
	EveryMs  int64 `json:"every_ms"`
	AdviceMs int64 `json:"advice_ms"`
}

// Topology is one reading of the cluster structure.
type Topology struct {
	At        int64  `json:"at"`
	ClusterID string `json:"cluster_id"`
	// Brokers are sorted by ID.
	Brokers []Broker `json:"brokers"`
	Quorum  *Quorum  `json:"quorum,omitempty"`
	// Topics are sorted by name.
	Topics []Topic `json:"topics"`
	// Groups are sorted by name.
	Groups []Group `json:"groups"`
	// GroupsIncomplete says that a coordinator did not answer: a group
	// absent from Groups may still exist. Brokers and Topics come from one
	// metadata answer and are always complete: an absent broker is gone.
	GroupsIncomplete bool `json:"groups_incomplete,omitempty"`
	// GroupsAt is when the coordinators had answered about the groups and their members
	// (ms), 0 when not known: after At, and the date a record of __consumer_offsets
	// written before is already shown by Groups. Not part of the answers of the API.
	GroupsAt int64 `json:"-"`
	// GroupsFrom is when the reading of the groups began (ms), 0 when not known: before the
	// coordinators were asked, so that what was written before it is shown by Groups, and what
	// was written between it and GroupsAt may or may not be.
	GroupsFrom int64 `json:"-"`
	// MovesAt is when the moves in progress (Partition.Adding and Removing) were last read (ms),
	// 0 when not known: before At when a reading was lost and the last list stands. Not part of
	// the answers of the API.
	MovesAt int64 `json:"-"`
	// MovesUnread says that no reading of the moves has succeeded since the source started (a
	// restart forgets them): Partition.Adding and Removing are empty for want of a reading, not
	// because nothing moves, and the history keeps the moves it knows. Not part of the answers
	// of the API.
	MovesUnread bool `json:"-"`
	// Config says how fresh the configurations of this reading are.
	Config ConfigState `json:"config"`
	// LogDirs are sorted by broker then dir.
	LogDirs []LogDir `json:"log_dirs"`
	// ReplicaSizes gives the bytes of each replica as its broker reports
	// them (topic, partition, broker), sorted.
	ReplicaSizes []ReplicaSize `json:"replica_sizes"`
	// LogDirsAt is when the sizes of ReplicaSizes were read (ms): the date of the last reading of the log dirs, not of this
	// capture (a capture of every 30 s may carry sizes that are older), 0 when no size was ever read. A Kafka source keeps it
	// between two readings; the simulator sets it at each one. Not part of the answers of the API.
	LogDirsAt int64 `json:"-"`
	// LogDirsEvery is how often the sizes are read (ms), 0 when it is not known; LogDirsKept lists the brokers whose sizes are those
	// of before a silence, kept for want of an answer (the sizes of ReplicaSizes for them are not read, and flat). Not part of the
	// answers of the API.
	LogDirsEvery int64   `json:"-"`
	LogDirsKept  []int32 `json:"-"`
	// ReadBy is the broker that answered the request for the metadata of this reading, nil when it is not known
	// by its ID (a seed answered, or the source is not a Kafka cluster): a second opinion (Kafka.TopicsOpinions,
	// Kafka.TotalOpinion) is asked of the others. Not part of the answers of the API.
	ReadBy *int32 `json:"-"`
	// SizeGaps are the topics that have a replica in a failed log directory (LogDir.Offline) of which no size is
	// known, sorted: their size is short of that replica, and is not told. Set by the collector, never by a source.
	SizeGaps []string `json:"size_gaps,omitempty"`
	// Errors are the partial failures of this reading (text).
	Errors []string `json:"errors,omitempty"`
	// Mute lists, sorted, the brokers that said nothing within a step of this reading
	// and were left out of the steps that followed. A broker that is not in it may
	// still be silent: it was not asked.
	Mute []int32 `json:"mute,omitempty"`
	// Stale lists the brokers that the collection had set aside when this reading was
	// ingested, with their dates: the collector gives it to the history, which keeps it with the
	// capture, and a topology rebuilt from the history carries it again. Not part of the
	// answers of the API, and not set by the sources.
	Stale map[int32]Stale `json:"-"`
	// Features are the finalized features of the cluster as last read (every hour), nil
	// when they never were: the cluster is then taken to bring none of what they allow.
	// Not part of the answers of the API (the summary of the cluster gives them) and not
	// kept in the history.
	Features *kafkaclient.Features `json:"-"`
	// OldestLine is the line ("3.9") of the oldest broker, as the collector read the versions of the brokers when it took this
	// reading; "" when one of them is not known. It stands for metadata.version where that is not read. Live only, as Features.
	OldestLine string `json:"-"`
	// Fenced are the brokers that the metadata no longer lists and that answer ApiVersions at their
	// last address, with no failure, for 30 s since the first reading that did not list them (two probes at least), sorted by ID: isolated, not lost (fenced.go). Live only:
	// not part of the answers of the API and not kept in the history, which shows such a broker lost.
	Fenced []Fenced `json:"-"`
	// QuorumLost is set when the quorum, read before, no longer answers (quorumlost.go): nil while it is read,
	// and for a cluster whose quorum was never read. Live only, as Fenced.
	QuorumLost *QuorumLost `json:"-"`
	// QuorumHeld is the last quorum read, while its reading fails and the loss is not told yet (quorumlost.go): the
	// state that is known of the controllers, which the diagnosis goes on showing. Live only, as Fenced.
	QuorumHeld *Quorum `json:"-"`
	// QuorumUnreadable is set when the quorum of a cluster that is shown KRaft has not been read for three cycles
	// (one when the cluster refuses the request, quorumunreadable.go): the controllers are not watched. nil while it is read, and for a cluster that is not shown KRaft.
	// Live only, as Fenced.
	QuorumUnreadable *QuorumUnreadable `json:"-"`
}

// FeatureAtLeast says whether a feature is finalized at a level of at least n in this
// reading: false when the features were never read, so that nothing is asked of a cluster
// that might not know it.
func (t *Topology) FeatureAtLeast(name string, n int16) bool {
	return t != nil && t.Features.AtLeast(name, n)
}

// Broker is one node, with the configuration keys worth keeping.
type Broker struct {
	ID   int32  `json:"id"`
	Host string `json:"host"`
	Port int32  `json:"port"`
	Rack string `json:"rack"`
	// Config holds selected broker keys (log.dirs, log.retention.hours,
	// min.insync.replicas, default.replication.factor, num.partitions...).
	Config map[string]string `json:"config,omitempty"`
	// ConfigAt is when Config was last read from the broker (ms), 0 when it was not read or when
	// the source does not say. A source that keeps the configurations between two readings gives
	// the date of the reading they come from, not the one of the capture: the store dates a
	// change from it. Not part of the answers of the API.
	ConfigAt int64 `json:"-"`
	// Settings is every setting of the broker, of the same reading as Config: a secret has no value, and the path of a
	// key store is there only. No answer of the API and nothing that is kept carries it.
	Settings []ConfigEntry `json:"-"`
	// ConfigErr is why the last reading of the configuration of the broker failed, nil when it did not.
	ConfigErr *ConfigFailure `json:"-"`
	// Defaults is what the release of the broker says of each ordinary setting, nil when not read.
	Defaults map[string]BrokerDefault `json:"-"`
}

// The reasons of a ConfigFailure.
const (
	ConfigDenied      = "denied"
	ConfigUnreachable = "unreachable"
)

// ConfigFailure is a reading of the configuration of a broker that failed, and when (ms).
type ConfigFailure struct {
	Reason string
	At     int64
}

// BrokerDefault is what a release of Kafka says of one setting: its type, whether it takes a restart and its default, nil
// when it has none.
type BrokerDefault struct {
	Type     string
	ReadOnly bool
	Value    *string
}

// Quorum is the KRaft metadata quorum (DescribeQuorum); nil when the
// cluster does not answer it (ZooKeeper era, serverless platforms).
type Quorum struct {
	LeaderID    int32   `json:"leader_id"`
	LeaderEpoch int32   `json:"leader_epoch"`
	Voters      []int32 `json:"voters"`
	Observers   []int32 `json:"observers"`
	// LastFetch gives, by node, when the controllers last saw it fetch the metadata (ms): a
	// broker that is gone fetches no more, and is listed for a few minutes still. A node whose
	// date is not known (the leader itself, an older Kafka) is absent. It is not part of the
	// answers of the API nor of the history: only the capture that sees a broker gone reads it.
	LastFetch map[int32]int64 `json:"-"`
	// Newest is the most recent fetch or catch-up date of any voter or observer of the answer
	// (ms, the clock of the brokers); 0 when there is none. Not part of the API nor of the history.
	Newest int64 `json:"-"`
}

// LastFetchOf is when the node last fetched, 0 when it is not known. It may be called on a nil
// quorum.
func (q *Quorum) LastFetchOf(node int32) int64 {
	if q == nil {
		return 0
	}
	return q.LastFetch[node]
}

// VoterSilence is how long a voter may go without fetching the metadata, behind the most recent
// date of the quorum, before it counts as out of reach (ms).
const VoterSilence = 30_000

// Silent says whether a voter is out of reach, as the quorum sees it: it is not the leader, and
// its last fetch is more than VoterSilence behind the most recent date that the same answer gives
// (the fetches and the catch-ups of the voters and of the observers: the clock of the brokers, not
// Koncierge's), or it has none while others have one. A quorum that gives no date at all (an older
// Kafka) says nothing: false. It may be called on a nil quorum.
func (q *Quorum) Silent(id int32) bool {
	if q == nil || id == q.LeaderID {
		return false
	}
	ref := q.Newest
	for _, at := range q.LastFetch {
		ref = max(ref, at)
	}
	if ref <= 0 {
		return false
	}
	last, ok := q.LastFetch[id]
	return !ok || ref-last > VoterSilence
}

// Topic is one topic with its partitions and its non-default configuration.
type Topic struct {
	// Undescribable says that Describe is no longer allowed on the topic, or that it is gone: the answer 29 means both,
	// so it is neither "exists" nor "refused". Err is then "undescribable". Not part of the answers of the API.
	Undescribable bool        `json:"-"`
	Name          string      `json:"name"`
	ID            string      `json:"id"`
	Internal      bool        `json:"internal"`
	Partitions    []Partition `json:"partitions"`
	// Config holds the keys set on the topic (DescribeConfigs, sources
	// DYNAMIC_TOPIC_CONFIG only); the effective min.insync.replicas is in
	// MinISR whatever its source, and so is the retention in RetentionMs: the
	// retention.ms in force, which a topic that sets none takes from its broker
	// (log.retention.ms, minutes or hours). 0 when it was not read, -1 for no limit.
	Config      map[string]string `json:"config,omitempty"`
	MinISR      int32             `json:"min_isr"`
	RetentionMs int64             `json:"retention_ms,omitempty"`
	// RetentionRead says that RetentionMs was read from the cluster: 0 is then a value (nothing is kept), not "not read".
	// A source that does not resolve the retention (the simulator) leaves it false. Not part of the answers of the API.
	RetentionRead bool `json:"-"`
	// RetentionBytes, SegmentBytes and MaxMessageBytes are retention.bytes, segment.bytes and max.message.bytes
	// in force, as RetentionMs is (the broker's when the topic sets none); RetentionBytes is -1 for no limit.
	// 0 when not read. RemoteStorage is remote.storage.enable (tiered storage) in force.
	RetentionBytes  int64 `json:"retention_bytes,omitempty"`
	SegmentBytes    int64 `json:"segment_bytes,omitempty"`
	MaxMessageBytes int64 `json:"max_message_bytes,omitempty"`
	RemoteStorage   bool  `json:"remote_storage,omitempty"`
	// TimestampAfterMaxMs is message.timestamp.after.max.ms in force (how far ahead of the broker a message may be dated; math.MaxInt64 for
	// no limit, the default before Kafka 4.0), nil when not read. TimestampType is message.timestamp.type in force (CreateTime or
	// LogAppendTime), empty when not read.
	TimestampAfterMaxMs *int64 `json:"timestamp_after_max_ms,omitempty"`
	TimestampType       string `json:"timestamp_type,omitempty"`
	// CleanupPolicy is cleanup.policy in force, the broker's default included (Config holds only what the topic sets); empty when not read.
	CleanupPolicy string `json:"cleanup_policy,omitempty"`
	// ConfigUnread says that the configuration did not come: a lost request or
	// a refused right, not one emptied.
	ConfigUnread bool `json:"config_unread,omitempty"`
	// ConfigAt is when Config, MinISR and RetentionMs were last read from the cluster (ms), as
	// for Broker.ConfigAt. 0 when ConfigUnread, or when the source does not say. Not part of the
	// answers of the API.
	ConfigAt int64 `json:"-"`
	// Err is set when the topic could not be described (text).
	Err string `json:"err,omitempty"`
}

// Partition is one partition: leader -1 means offline.
type Partition struct {
	ID          int32   `json:"id"`
	Leader      int32   `json:"leader"`
	LeaderEpoch int32   `json:"leader_epoch"`
	Replicas    []int32 `json:"replicas"`
	ISR         []int32 `json:"isr"`
	Offline     []int32 `json:"offline,omitempty"`
	// Adding and Removing are the replicas of a reassignment in progress.
	Adding   []int32 `json:"adding,omitempty"`
	Removing []int32 `json:"removing,omitempty"`
	// ELR and LastKnownELR are the eligible leader replicas of the partition and the last ones
	// known when it has none (Kafka 4.x, KIP-966). They are read for the partitions of a topic that
	// has one without a leader or under its min ISR, and only when the feature
	// eligible.leader.replicas.version is finalized: nil when the partition was not asked, empty
	// when it was and holds none. Neither is part of the answers of the API, nor kept in the history.
	ELR          []int32 `json:"-"`
	LastKnownELR []int32 `json:"-"`
}

// Copies counts the replicas in the ISR out of those the partition has to keep: one being added is not a
// missing copy, in the ISR or not, as in the measure of Kafka.
func (p Partition) Copies() (in, of int) {
	for _, r := range p.Replicas {
		if slices.Contains(p.Adding, r) {
			continue
		}
		of++
		if slices.Contains(p.ISR, r) {
			in++
		}
	}
	return in, of
}

// UnderReplicated says that a copy the partition has to keep is out of the ISR.
func (p Partition) UnderReplicated() bool {
	in, of := p.Copies()
	return in < of
}

// AwayState says what an election of the preferred leader would do for a partition led by another replica.
type AwayState string

const (
	// AwayNone: nothing to elect: the leader is the preferred replica, there is no leader or no other replica, or the partition is
	// being reassigned (its order is going to change).
	AwayNone AwayState = "none"
	// AwayFixable: another replica leads and the preferred one is in the ISR: an election gives it back the lead.
	AwayFixable AwayState = "fixable"
	// AwayWaiting: another replica leads and the preferred one is not in the ISR: no election has an effect until it is back in sync.
	AwayWaiting AwayState = "waiting"
)

// Away is the one rule of "not led by its preferred replica", for every count, list and election of the product.
func (p Partition) Away() AwayState {
	if p.Leader < 0 || len(p.Replicas) < 2 || len(p.Adding) > 0 || len(p.Removing) > 0 || p.Leader == p.Replicas[0] {
		return AwayNone
	}
	if slices.Contains(p.ISR, p.Replicas[0]) {
		return AwayFixable
	}
	return AwayWaiting
}

// Group is one consumer group with its members.
type Group struct {
	Name         string   `json:"name"`
	State        string   `json:"state"`
	Type         string   `json:"type,omitempty"`
	ProtocolType string   `json:"protocol_type,omitempty"`
	Protocol     string   `json:"protocol,omitempty"`
	Coordinator  int32    `json:"coordinator"`
	Members      []Member `json:"members,omitempty"`
	// Undescribed says that the description of the group failed or was refused: its protocol type
	// and its members are unknown, not empty. Not part of the answers of the API.
	Undescribed bool `json:"-"`
	// Epoch is the group epoch of a group of the consumer or share protocol (Kafka 4.x), 0 (so absent)
	// for the others. The collector follows it to see the group rebalance; a member whose epoch is
	// below it has not yet taken the change. Not kept in the history.
	Epoch int32 `json:"epoch,omitempty"`
	// AssignmentEpoch is the epoch of the target assignment of a group of the consumer protocol: the one the
	// members converge to. It stays under Epoch while the target is not computed again, and then no member is
	// behind. 0 (so absent) when the broker does not give it: see TargetEpoch. Not kept in the history.
	AssignmentEpoch int32 `json:"assignment_epoch,omitempty"`
}

// TargetEpoch is the epoch a member of the group must reach not to be behind: the epoch of the target assignment,
// or that of the group when the broker does not give the former.
func (g *Group) TargetEpoch() int32 {
	if g.AssignmentEpoch == 0 {
		return g.Epoch
	}
	return g.AssignmentEpoch
}

// Member is one member of a group.
type Member struct {
	ID         string `json:"id"`
	InstanceID string `json:"instance_id,omitempty"`
	ClientID   string `json:"client_id"`
	ClientHost string `json:"client_host"`
	// Rack is the client.rack the member declares to its group, empty when it
	// declares none or its client does not publish it.
	Rack string `json:"rack,omitempty"`
	// Assigned maps topic -> partitions.
	Assigned map[string][]int32 `json:"assigned,omitempty"`
	// MemberEpoch is the epoch of a member of a group of the consumer or share protocol (Kafka 4.x); nil
	// for a classic group, which has none. Not kept in the history.
	MemberEpoch *int32 `json:"member_epoch,omitempty"`
	// Target is the assignment the group has decided for the member (topic -> partitions), consumer protocol
	// only; nil when the group says none. Not nil but empty when the member must give up everything:
	// it is then written {}. Not kept in the history.
	Target *map[string][]int32 `json:"target,omitempty"`
	// ToGiveUp is what a member behind the epoch of its group must still give up (topic -> partitions), deduced by the
	// collection from the last assignment it saw the member hold while up to date; set by the route of the group alone, live,
	// for a member behind whose last stable assignment was seen. Not nil but empty: nothing to give up; nil: up to date, or unknown.
	ToGiveUp *map[string][]int32 `json:"to_give_up,omitempty"`
	// Worker is what a member of a group of Connect workers says of itself; nil elsewhere. Not in any answer, nor in the history.
	Worker *kafkaclient.ConnectWorker `json:"-"`
}

// LogDir is one log directory of one broker; Total and Usable are -1 when
// the broker does not report them (Kafka before 3.3).
type LogDir struct {
	Broker int32  `json:"broker"`
	Dir    string `json:"dir"`
	Total  int64  `json:"total"`
	Usable int64  `json:"usable"`
	Err    string `json:"err,omitempty"`
	// Offline is a directory the broker reports as failed (the code KAFKA_STORAGE_ERROR on its own line): the broker
	// is alive, and this is not a failed reading, so Err stays empty. Its replicas are not described.
	Offline bool `json:"offline,omitempty"`
}

// ReplicaSize is the bytes of one replica on one broker.
type ReplicaSize struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	Broker    int32  `json:"broker"`
	Size      int64  `json:"size"`
	// Dir is the log directory that holds the replica, only when its broker has more than one (empty otherwise, as
	// when the directory is not known). Shared, not stored: the history keeps no directory.
	Dir string `json:"dir,omitempty"`
}

// OffsetsSample is one reading of the offsets.
type OffsetsSample struct {
	// At is when the end offsets had been read: the date of the figures that the
	// series and the rates stand on, a reading that waits for a slow broker not
	// being older than its answer. Without end offsets it is the end of the reading.
	At int64 `json:"at"`
	// Began is when the reading began, Done when all of it had ended: the end
	// offsets may date from any moment between Began and At, and the commits come
	// after At. Both are 0 when the reading takes no time.
	Began int64 `json:"began,omitempty"`
	Done  int64 `json:"done,omitempty"`
	// End and Start: topic -> partition -> offset.
	End   map[string]map[int32]int64 `json:"end"`
	Start map[string]map[int32]int64 `json:"start"`
	// Commits: group -> topic -> partition -> committed offset.
	Commits map[string]map[string]map[int32]int64 `json:"commits"`
	// GroupErrors names the groups whose commits could not be read.
	GroupErrors map[string]string `json:"group_errors,omitempty"`
	// Share: share group -> its lag. A share group has no commit (it is never in Commits): the
	// broker counts the messages not acknowledged. Only the share groups the last topology knew;
	// nil when there is none, which is also all that Kafka 3.9 gives.
	Share  map[string]ShareLag `json:"share,omitempty"`
	Errors []string            `json:"errors,omitempty"`
	// Mute lists, sorted, the brokers that said nothing within a step of this reading and
	// were left out of the steps that followed, as Topology.Mute does.
	Mute []int32 `json:"mute,omitempty"`
}

// ShareLag is the reading of a share group (DescribeShareGroupOffsets), with the topics it has a
// state for, members or none.
type ShareLag struct {
	// Unreadable is why nothing of the group could be read (request not supported, no right,
	// coordinator out of reach); "" when its answer was read. A lag that is unreadable is
	// unknown, never 0.
	Unreadable string `json:"unreadable,omitempty"`
	// Topics: topic -> partition -> position.
	Topics map[string]map[int32]SharePartition `json:"topics,omitempty"`
}

// SharePartition is where a share group stands on a partition.
type SharePartition struct {
	// Start is the start of the share: approximate, behind what was acknowledged, never a base
	// for a lag. -1 when the broker has none.
	Start int64 `json:"start"`
	// Lag is the number of messages not acknowledged, as the broker counts them; -1 when
	// Unreadable is set.
	Lag int64 `json:"lag"`
	// Unreadable is why the lag of this partition is not known, "" when it is.
	Unreadable string `json:"unreadable,omitempty"`
}

// Stale is a broker that the latest cycles of the collection set aside: what is shown of it
// is what it said before. Not part of a reading, the collector follows it from one to the next.
type Stale struct {
	// Since is the date of the cycle that began the series of silent cycles it is in (ms): a
	// broker that stays silent keeps it, one that answers again and falls silent anew has a
	// new one.
	Since int64
	// ValuesAt is the date of the last topology cycle before that one (ms), the last that did
	// not set it aside: the age of the values shown, which come from the topology. 0 when no
	// such cycle came before.
	ValuesAt int64
}

// Sort puts every slice in its canonical order.
func (t *Topology) Sort() {
	sort.Slice(t.Brokers, func(i, j int) bool { return t.Brokers[i].ID < t.Brokers[j].ID })
	sort.Slice(t.Topics, func(i, j int) bool { return t.Topics[i].Name < t.Topics[j].Name })
	for i := range t.Topics {
		p := t.Topics[i].Partitions
		sort.Slice(p, func(a, b int) bool { return p[a].ID < p[b].ID })
	}
	sort.Slice(t.Groups, func(i, j int) bool { return t.Groups[i].Name < t.Groups[j].Name })
	sort.Slice(t.LogDirs, func(i, j int) bool {
		if t.LogDirs[i].Broker != t.LogDirs[j].Broker {
			return t.LogDirs[i].Broker < t.LogDirs[j].Broker
		}
		return t.LogDirs[i].Dir < t.LogDirs[j].Dir
	})
	sort.Slice(t.ReplicaSizes, func(i, j int) bool {
		a, b := t.ReplicaSizes[i], t.ReplicaSizes[j]
		if a.Topic != b.Topic {
			return a.Topic < b.Topic
		}
		if a.Partition != b.Partition {
			return a.Partition < b.Partition
		}
		return a.Broker < b.Broker
	})
}

// Counts summarizes the partition health of a topology.
type Counts struct {
	Brokers         int `json:"brokers"`
	Topics          int `json:"topics"`
	Partitions      int `json:"partitions"`
	Replicas        int `json:"replicas"`
	Offline         int `json:"offline"`
	UnderReplicated int `json:"under_replicated"`
	UnderMinISR     int `json:"under_min_isr"`
	Groups          int `json:"groups"`
}

// MinBounded says whether the brokers of the cluster bound min.insync.replicas to the copies of a partition (Kafka 3.7
// and later, effectiveMinIsr of Partition.scala): metadata.version says it when it is read, else the oldest broker does;
// false when neither is known, so that the strict rule of the older brokers stands.
func (t *Topology) MinBounded() bool {
	if t == nil {
		return false
	}
	if t.Features.Level(kafkaclient.MetadataVersionFeature) > 0 {
		return t.FeatureAtLeast(kafkaclient.MetadataVersionFeature, kafkaclient.MetadataVersion37)
	}
	return LineAtLeast(t.OldestLine, 3, 7)
}

// parseLine reads "3.9" or "3.9.1" as major and minor.
func parseLine(line string) (major, minor int, ok bool) {
	parts := strings.Split(line, ".")
	if len(parts) < 2 {
		return 0, 0, false
	}
	var err1, err2 error
	major, err1 = strconv.Atoi(parts[0])
	minor, err2 = strconv.Atoi(parts[1])
	return major, minor, err1 == nil && err2 == nil
}

// LineAtLeast says whether a line of Kafka ("3.9") is major.minor or later; false for a line that is not known.
func LineAtLeast(line string, major, minor int) bool {
	a, b, ok := parseLine(line)
	return ok && (a > major || a == major && b >= minor)
}

// OldestLine is the oldest of the lines of the brokers, "" when one of them is not known (the older one could be it).
func OldestLine(lines []string) string {
	oldest, om, on := "", 0, 0
	for _, l := range lines {
		a, b, ok := parseLine(l)
		if !ok {
			return ""
		}
		if oldest == "" || a < om || a == om && b < on {
			oldest, om, on = l, a, b
		}
	}
	return oldest
}

// Need is the number of replicas in sync that the partition needs to take writes with acks=all: its topic's
// min.insync.replicas (one at least: a minimum not read is not judged more strictly), bounded to its copies when bounded
// (see Topology.MinBounded).
func (p Partition) Need(minISR int32, bounded bool) int32 {
	need := max(minISR, 1)
	if bounded {
		need = min(need, max(1, int32(len(p.Replicas))))
	}
	return need
}

// Health is the state of a partition: the one place that says offline, under its minimum, under-replicated.
type Health struct {
	// Offline: no leader or an empty ISR. Then neither of the next two is set: the partition is not counted twice.
	Offline bool
	// UnderMin: online with fewer replicas in sync than it needs (Need).
	UnderMin bool
	// UnderReplicated: a copy it has to keep is out of the ISR (see Copies); an offline partition is not.
	UnderReplicated bool
	// Live is the size of the ISR, Need what the partition needs of it.
	Live, Need int32
}

// Health judges the partition against the min.insync.replicas of its topic (0 when not read).
func (p Partition) Health(minISR int32, bounded bool) Health {
	h := Health{Live: int32(len(p.ISR)), Need: p.Need(minISR, bounded)}
	if p.Leader < 0 || len(p.ISR) == 0 {
		h.Offline = true
		return h
	}
	h.UnderMin = h.Live < h.Need
	h.UnderReplicated = p.UnderReplicated()
	return h
}

// Counts computes the health counters of Partition.Health: a partition is offline without a leader (and not also under-replicated),
// under-replicated when a copy it has to keep is out of the ISR (see Copies), under min ISR when its ISR is smaller than what its
// topic needs. A minimum not read is taken as one.
func (t *Topology) Counts() Counts {
	c := Counts{Brokers: len(t.Brokers), Topics: len(t.Topics), Groups: len(t.Groups)}
	bounded := t.MinBounded()
	for _, tp := range t.Topics {
		for _, p := range tp.Partitions {
			c.Partitions++
			c.Replicas += len(p.Replicas)
			h := p.Health(tp.MinISR, bounded)
			switch {
			case h.Offline:
				c.Offline++
			case h.UnderReplicated:
				c.UnderReplicated++
			}
			if h.UnderMin {
				c.UnderMinISR++
			}
		}
	}
	return c
}

// Topic returns the topic with that name.
func (t *Topology) Topic(name string) *Topic {
	i := sort.Search(len(t.Topics), func(i int) bool { return t.Topics[i].Name >= name })
	if i < len(t.Topics) && t.Topics[i].Name == name {
		return &t.Topics[i]
	}
	return nil
}

// Group returns the group with that name.
func (t *Topology) Group(name string) *Group {
	i := sort.Search(len(t.Groups), func(i int) bool { return t.Groups[i].Name >= name })
	if i < len(t.Groups) && t.Groups[i].Name == name {
		return &t.Groups[i]
	}
	return nil
}

// Broker returns the broker with that ID.
func (t *Topology) Broker(id int32) *Broker {
	for i := range t.Brokers {
		if t.Brokers[i].ID == id {
			return &t.Brokers[i]
		}
	}
	return nil
}

// TopicNames lists the topics.
func (t *Topology) TopicNames() []string {
	out := make([]string, len(t.Topics))
	for i, tp := range t.Topics {
		out[i] = tp.Name
	}
	return out
}

// Readable lists the topics whose offsets can be asked: one that could not be
// described would fail the whole request.
func (t *Topology) Readable() []string {
	out := make([]string, 0, len(t.Topics))
	for i := range t.Topics {
		if t.Topics[i].Err == "" {
			out = append(out, t.Topics[i].Name)
		}
	}
	return out
}

// GroupNames lists the groups.
func (t *Topology) GroupNames() []string {
	out := make([]string, len(t.Groups))
	for i, g := range t.Groups {
		out[i] = g.Name
	}
	return out
}

// PartitionKey names a partition in series and maps: "topic/partition".
func PartitionKey(topic string, partition int32) string {
	return topic + "/" + strconv.Itoa(int(partition))
}

// CommitKey names a group's position on a partition: "group|topic/partition".
func CommitKey(group, topic string, partition int32) string {
	return group + "|" + topic + "/" + strconv.Itoa(int(partition))
}

// BrokerRun is a fact of the run of a broker, as the log of metadata tells it: a registration (a new incarnation and
// the epoch of its session, its log directories), a request for a controlled shutdown, an isolement (fenced or
// unregistered). A source that has no log of metadata (the simulator) may tell them itself (BrokerRunner).
type BrokerRun struct {
	Broker int32
	At     int64 // ms
	Epoch  int64
	Kind   string // BrokerRunRegistered, BrokerRunShutdown, BrokerRunFenced or BrokerRunUnfenced
	// Incarnation and Dirs are the UUIDs, in Kafka's text form, of a registration; empty for the other kinds.
	Incarnation string
	Dirs        []string
}

// The kinds of a BrokerRun.
const (
	BrokerRunRegistered = "registered"
	BrokerRunShutdown   = "shutdown"
	BrokerRunFenced     = "fenced"
	// BrokerRunUnfenced: the broker is let in again (its session lives): an isolement told before it, a pause of the
	// collector or a cut of the network, was not a departure.
	BrokerRunUnfenced = "unfenced"
)

// BrokerRunner is implemented by a source that tells the runs of its brokers itself: the facts dated after since and
// up to until (ms), in order.
type BrokerRunner interface {
	BrokerRuns(since, until int64) []BrokerRun
}

// RunnerOf is the BrokerRunner of a source that tells its runs: one that can say it does not (TellsRuns false) is not one.
func RunnerOf(src any) (BrokerRunner, bool) {
	rr, ok := src.(BrokerRunner)
	if t, has := src.(interface{ TellsRuns() bool }); ok && has && !t.TellsRuns() {
		return nil, false
	}
	return rr, ok
}
