package kafkaclient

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

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// Configs: resource name -> key -> value, with the source of each key.
type Configs map[string]map[string]ConfigValue

// ConfigValue is one configuration entry.
type ConfigValue struct {
	Value     string
	Source    string // DYNAMIC_TOPIC_CONFIG, DYNAMIC_BROKER_CONFIG, STATIC_BROKER_CONFIG, DEFAULT_CONFIG...
	Sensitive bool
	ReadOnly  bool // Kafka says it applies at a restart only (not always right, franz-go#91: see source.ConfigEntry.Hot)
	// Type and Synonyms come from a reading that asks for them (one resource, or the brokers): Type
	// is the type Kafka gives the entry (STRING, INT, LONG, BOOLEAN, LIST, CLASS, PASSWORD, DOUBLE, SHORT;
	// "" when Kafka does not say), Synonyms the chain from what applies to what would apply without it.
	Type     string
	Synonyms []ConfigSynonym
}

// ConfigSynonym is one link of the chain of an entry: the key under which Kafka reads the value (the broker's
// name for a topic setting, for one), the value (empty when the entry is sensitive) and its source.
type ConfigSynonym struct {
	Name   string
	Value  string
	Source string
}

// A request for 6,000 topics goes past the read timeout of a real Kafka on one
// CPU, measured: about 1.5 ms per topic.
const (
	configBatch = 1000 // topics in a request
	configCalls = 4    // requests at once
)

// TopicConfigs describes the configuration of the given topics (every key,
// with its effective value and source). Topics in error come back in the
// map of errors; err says that a batch was lost, what the others read still
// comes back.
func (c *Client) TopicConfigs(ctx context.Context, topics []string) (Configs, map[string]error, error) {
	out := make(Configs, len(topics))
	errs := map[string]error{}
	var (
		lost  error
		mu    sync.Mutex
		wg    sync.WaitGroup
		slots = make(chan struct{}, configCalls)
	)
	for part := range slices.Chunk(topics, configBatch) {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			cfgs, refused, err := c.configs(ctx, kmsg.ConfigResourceTypeTopic, part, false)
			mu.Lock()
			defer mu.Unlock()
			lost = cmp.Or(lost, err)
			maps.Copy(out, cfgs)
			maps.Copy(errs, refused)
		})
	}
	wg.Wait()
	return out, errs, lost
}

// BrokerConfigs describes the configuration of the given brokers; the map
// is keyed by the broker ID as text. A broker that fails comes back in err,
// with what the others read.
func (c *Client) BrokerConfigs(ctx context.Context, brokers []int32) (Configs, map[string]error, error) {
	var aside []int32 // the brokers a cycle has set aside are not asked
	if s := muteOf(ctx); s != nil {
		brokers = slices.DeleteFunc(slices.Clone(brokers), func(id int32) bool {
			off := s.muted(id)
			if off {
				aside = append(aside, id)
			}
			return off
		})
	}
	names := make([]string, len(brokers))
	for i, id := range brokers {
		names[i] = strconv.Itoa(int(id))
	}
	// The brokers are few: their chains are asked at each reading, unlike those of the topics.
	cfgs, errs, err := c.configs(ctx, kmsg.ConfigResourceTypeBroker, names, true)
	if len(aside) > 0 {
		err = errors.Join(append([]error{err}, asideErrs(aside)...)...)
	}
	return cfgs, errs, err
}

// TopicConfigWithSynonyms describes the configuration of one topic with, for each key, its type and the chain of
// its synonyms. The periodic reading of the topics does not ask for them (TopicConfigs).
func (c *Client) TopicConfigWithSynonyms(ctx context.Context, topic string) (map[string]ConfigValue, error) {
	return c.oneConfig(ctx, kmsg.ConfigResourceTypeTopic, topic)
}

// BrokerConfigWithSynonyms is the same for one broker.
func (c *Client) BrokerConfigWithSynonyms(ctx context.Context, id int32) (map[string]ConfigValue, error) {
	return c.oneConfig(ctx, kmsg.ConfigResourceTypeBroker, strconv.Itoa(int(id)))
}

func (c *Client) oneConfig(ctx context.Context, kind kmsg.ConfigResourceType, name string) (map[string]ConfigValue, error) {
	cfgs, errs, err := c.configs(ctx, kind, []string{name}, true)
	if err != nil {
		return nil, err
	}
	if e := errs[name]; e != nil {
		return nil, e
	}
	return cfgs[name], nil
}

// configs asks by a raw request: kadm gives up on the whole answer at the
// first resource refused, and a principal often has Describe on every topic
// and DescribeConfigs on some. The brokers that fail (no answer within the
// delay of the step, for one) come back in err with what the others read; the
// resources of a failed broker are in neither of the maps.
func (c *Client) configs(ctx context.Context, kind kmsg.ConfigResourceType, names []string, synonyms bool) (Configs, map[string]error, error) {
	if len(names) == 0 {
		return Configs{}, nil, nil
	}
	req := kmsg.NewPtrDescribeConfigsRequest()
	req.IncludeSynonyms = synonyms // from v1; Kafka 3.9 answers v0 to v4
	for _, name := range names {
		r := kmsg.NewDescribeConfigsRequestResource()
		r.ResourceType, r.ResourceName = kind, name
		req.Resources = append(req.Resources, r)
	}
	out := make(Configs, len(names))
	errs := map[string]error{}
	var failed []error
	var shards []kgo.ResponseShard
	if muteOf(ctx) != nil && kind == kmsg.ConfigResourceTypeTopic {
		// the topics are read from any broker, one after the other in a cycle
		resp, err := c.ask(ctx, req, true)
		shards = []kgo.ResponseShard{{Meta: kgo.BrokerMetadata{NodeID: -1}, Req: req, Resp: resp, Err: err}}
	} else {
		sctx, cancel := withStep(ctx)
		defer cancel()
		shards = c.cl.RequestSharded(sctx, req)
		setAsideShards(ctx, shards)
	}
	for _, sh := range shards {
		if sh.Err != nil {
			err := sh.Err
			if sh.Meta.NodeID >= 0 { // -1: failed before it reached a broker
				err = fmt.Errorf("broker %d: %w", sh.Meta.NodeID, err)
			}
			failed = append(failed, err)
			continue
		}
		resp, ok := sh.Resp.(*kmsg.DescribeConfigsResponse)
		if !ok {
			continue
		}
		for _, rc := range resp.Resources {
			if err := kerr.ErrorForCode(rc.ErrorCode); err != nil {
				errs[rc.ResourceName] = err
				continue
			}
			m := make(map[string]ConfigValue, len(rc.Configs))
			for _, kv := range rc.Configs {
				v := ConfigValue{Source: kv.Source.String(), Sensitive: kv.IsSensitive, ReadOnly: kv.ReadOnly}
				// A secret is dropped here, before anything can keep it: some brokers say it.
				if kv.Value != nil && !kv.IsSensitive {
					v.Value = *kv.Value
				}
				if synonyms {
					v.Type = typeOf(kv.ConfigType)
					for _, sy := range kv.ConfigSynonyms {
						l := ConfigSynonym{Name: sy.Name, Source: sy.Source.String()}
						if sy.Value != nil && !kv.IsSensitive {
							l.Value = *sy.Value
						}
						v.Synonyms = append(v.Synonyms, l)
					}
				}
				m[kv.Name] = v
			}
			out[rc.ResourceName] = m
		}
	}
	if len(failed) > 0 && len(failed) == len(shards) {
		return nil, nil, errors.Join(failed...)
	}
	return out, errs, errors.Join(failed...)
}

// typeOf names the type of an entry; "" when Kafka does not say (before v3 the field is not in the answer).
func typeOf(t kmsg.ConfigType) string {
	if t == kmsg.ConfigTypeUnknown {
		return ""
	}
	return t.String()
}

// LogDir is one log directory of one broker with the size of each replica
// it holds.
type LogDir struct {
	Broker int32
	Dir    string
	Total  int64 // -1 when the broker does not report it
	Usable int64
	Err    error
	// Replicas: topic -> partition -> size in bytes.
	Replicas map[string]map[int32]ReplicaDir
}

// ReplicaDir is one replica in a log dir.
type ReplicaDir struct {
	Size     int64
	IsFuture bool
}

// LogDirs describes every log directory of every broker (one request per
// broker). Brokers that fail come back as a LogDir with Err set; err is set
// only if nothing was read.
func (c *Client) LogDirs(ctx context.Context) ([]LogDir, error) {
	var (
		all    map[int32]kadm.DescribedLogDirs
		failed []LogDir
	)
	sctx, cancel := withStep(ctx)
	defer cancel()
	if live, aside, ok := c.roster(ctx); ok {
		// in a cycle, broker by broker, without those set aside
		type described struct {
			dirs kadm.DescribedLogDirs
			err  error
		}
		res := make([]described, len(live))
		var wg sync.WaitGroup
		for i, id := range live {
			wg.Go(func() {
				res[i].dirs, res[i].err = c.adm.DescribeBrokerLogDirs(sctx, id, nil)
				setAside(ctx, id, res[i].err)
			})
		}
		wg.Wait()
		all = make(map[int32]kadm.DescribedLogDirs, len(live))
		var errs []error
		for i, id := range live {
			if res[i].err != nil {
				failed = append(failed, LogDir{Broker: id, Err: res[i].err})
				errs = append(errs, fmt.Errorf("broker %d: %w", id, res[i].err))
				continue
			}
			all[id] = res[i].dirs
		}
		if len(all) == 0 {
			return nil, errors.Join(append(errs, errors.New("no broker answered"))...)
		}
		for _, id := range aside {
			failed = append(failed, LogDir{Broker: id, Err: ErrAside})
		}
	} else {
		var err error
		if all, err = c.adm.DescribeAllLogDirs(sctx, nil); err != nil {
			var se *kadm.ShardErrors
			if !errors.As(err, &se) || se.AllFailed {
				return nil, err
			}
			for _, e := range se.Errs {
				failed = append(failed, LogDir{Broker: e.Broker.NodeID, Err: e.Err})
			}
		}
	}
	return logDirsOut(all, failed), nil
}

// LogDirsOf describes the log directories of the given brokers only, one request to each, all
// at once, within one step. Those that fail come back as a LogDir with Err set, and those set
// aside in the cycle of ctx are left out (they are not asked); a broker that fails sets itself
// aside as in LogDirs.
func (c *Client) LogDirsOf(ctx context.Context, ids []int32) []LogDir {
	sctx, cancel := withStep(ctx)
	defer cancel()
	set := muteOf(ctx)
	res := make([]kadm.DescribedLogDirs, len(ids))
	errs := make([]error, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		if set != nil && set.muted(id) {
			errs[i] = ErrAside
			continue
		}
		wg.Go(func() {
			res[i], errs[i] = c.adm.DescribeBrokerLogDirs(sctx, id, nil)
			setAside(ctx, id, errs[i])
		})
	}
	wg.Wait()
	all := make(map[int32]kadm.DescribedLogDirs, len(ids))
	var failed []LogDir
	for i, id := range ids {
		switch {
		case errors.Is(errs[i], ErrAside):
		case errs[i] != nil:
			failed = append(failed, LogDir{Broker: id, Err: errs[i]})
		default:
			all[id] = res[i]
		}
	}
	return logDirsOut(all, failed)
}

// logDirsOut turns what the brokers said into LogDirs, sorted, with the failures after them.
func logDirsOut(all map[int32]kadm.DescribedLogDirs, failed []LogDir) []LogDir {
	var out []LogDir
	for broker, dirs := range all {
		if len(dirs) == 0 {
			continue
		}
		for _, d := range dirs {
			ld := LogDir{Broker: broker, Dir: d.Dir, Total: d.TotalBytes, Usable: d.UsableBytes, Err: d.Err}
			if d.Err == nil {
				ld.Replicas = make(map[string]map[int32]ReplicaDir, len(d.Topics))
				for topic, parts := range d.Topics {
					m := make(map[int32]ReplicaDir, len(parts))
					for p, dp := range parts {
						m[p] = ReplicaDir{Size: dp.Size, IsFuture: dp.IsFuture}
					}
					ld.Replicas[topic] = m
				}
			}
			out = append(out, ld)
		}
	}
	out = append(out, failed...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Broker != out[j].Broker {
			return out[i].Broker < out[j].Broker
		}
		return out[i].Dir < out[j].Dir
	})
	return out
}

// Reassignment is a partition being moved.
type Reassignment struct {
	Topic            string
	Partition        int32
	Adding, Removing []int32
}

// ErrNoReassignments is returned when the cluster refuses to list the
// reassignments: no Describe on the cluster, or an old platform.
var ErrNoReassignments = errors.New("reassignments not available")

// Reassignments lists the reassignments in progress on the whole cluster.
//
// In a cycle whose reading of the quorum has failed it asks nothing and gives ErrQuorumDown: the brokers
// hand this request to the same controllers, and hold it until they answer.
func (c *Client) Reassignments(ctx context.Context) ([]Reassignment, error) {
	if s := muteOf(ctx); s != nil && s.isQuorumDown() {
		return nil, ErrQuorumDown
	}
	req := kmsg.NewPtrListPartitionReassignmentsRequest()
	req.Topics = nil // every topic
	kresp, err := c.ask(ctx, req, true)
	if err != nil {
		if errors.Is(err, kerr.UnsupportedVersion) {
			return nil, ErrNoReassignments
		}
		return nil, err
	}
	resp := kresp.(*kmsg.ListPartitionReassignmentsResponse)
	if err := kerr.ErrorForCode(resp.ErrorCode); err != nil {
		if errors.Is(err, kerr.ClusterAuthorizationFailed) || errors.Is(err, kerr.UnsupportedVersion) {
			return nil, ErrNoReassignments
		}
		return nil, err
	}
	var out []Reassignment
	for _, t := range resp.Topics {
		for _, p := range t.Partitions {
			out = append(out, Reassignment{Topic: t.Topic, Partition: p.Partition, Adding: p.AddingReplicas, Removing: p.RemovingReplicas})
		}
	}
	return out, nil
}

// Quorum is the KRaft metadata quorum.
type Quorum struct {
	LeaderID    int32
	LeaderEpoch int32
	Voters      []int32
	Observers   []int32
	// LastFetch gives, by node, when it last fetched the metadata from the leader (ms). A
	// node without a date (the leader, an answer of version 0) is absent.
	LastFetch map[int32]int64
	// Newest is the most recent fetch or catch-up date of any voter or observer (ms, the clock of
	// the brokers): what the dates of the others are read against; 0 when none is given.
	Newest int64
}

// ErrNoQuorum is returned when the cluster does not answer DescribeQuorum:
// ZooKeeper mode, a platform without KRaft, or no Describe on the cluster.
var ErrNoQuorum = errors.New("DescribeQuorum not available")

// ErrQuorumDenied is what ErrNoQuorum also is when the cluster knows DescribeQuorum and refuses it for the right Describe
// on the cluster: a cluster that knows the request is KRaft, so the quorum exists and is not read for want of a right. A
// cluster that does not know the request (ZooKeeper, a platform without KRaft) is ErrNoQuorum alone.
var ErrQuorumDenied = errors.New("DescribeQuorum refused: the right Describe on the cluster is missing")

// tooOld says that a broker does not know a request: franz-go keeps this error
// to itself.
func tooOld(err error) bool {
	return err != nil && strings.Contains(err.Error(), "broker is too old")
}

// Quorum reads the KRaft quorum of the cluster metadata partition.
func (c *Client) Quorum(ctx context.Context) (Quorum, error) {
	q, err := c.quorum(ctx)
	// Only a request that the brokers hold says that the controllers do not answer: the reassignments,
	// which they hold the same way, are then not asked. Any other failure is a quorum not read.
	if errors.Is(err, ErrQuorumHeld) {
		if s := muteOf(ctx); s != nil {
			s.setQuorumDown()
		}
	}
	return q, err
}

func (c *Client) quorum(ctx context.Context) (Quorum, error) {
	req := kmsg.NewPtrDescribeQuorumRequest()
	t := kmsg.NewDescribeQuorumRequestTopic()
	t.Topic = "__cluster_metadata"
	p := kmsg.NewDescribeQuorumRequestTopicPartition()
	p.Partition = 0
	t.Partitions = append(t.Partitions, p)
	req.Topics = append(req.Topics, t)
	kresp, err := c.ask(ctx, quorumRequest{req}, true)
	if err != nil {
		if errors.Is(err, kerr.UnsupportedVersion) || tooOld(err) {
			return Quorum{}, ErrNoQuorum
		}
		return Quorum{}, err
	}
	resp := kresp.(*kmsg.DescribeQuorumResponse)
	if err := kerr.ErrorForCode(resp.ErrorCode); err != nil {
		if errors.Is(err, kerr.ClusterAuthorizationFailed) {
			return Quorum{}, fmt.Errorf("%w: %w", ErrNoQuorum, ErrQuorumDenied)
		}
		return Quorum{}, fmt.Errorf("%w: %w", ErrQuorumUnread, err)
	}
	q, err := quorumOf(resp)
	if err != nil {
		return Quorum{}, fmt.Errorf("%w: %w", ErrQuorumUnread, err)
	}
	return q, nil
}

// quorumOf reads the answer of DescribeQuorum.
func quorumOf(resp *kmsg.DescribeQuorumResponse) (Quorum, error) {
	for _, rt := range resp.Topics {
		for _, rp := range rt.Partitions {
			if err := kerr.ErrorForCode(rp.ErrorCode); err != nil {
				return Quorum{}, err
			}
			q := Quorum{LeaderID: rp.LeaderID, LeaderEpoch: rp.LeaderEpoch}
			note := func(r kmsg.DescribeQuorumResponseTopicPartitionReplicaState) {
				q.Newest = max(q.Newest, r.LastFetchTimestamp, r.LastCaughtUpTimestamp)
				if r.LastFetchTimestamp > 0 {
					if q.LastFetch == nil {
						q.LastFetch = map[int32]int64{}
					}
					q.LastFetch[r.ReplicaID] = r.LastFetchTimestamp
				}
			}
			for _, v := range rp.CurrentVoters {
				q.Voters = append(q.Voters, v.ReplicaID)
				note(v)
			}
			for _, o := range rp.Observers {
				q.Observers = append(q.Observers, o.ReplicaID)
				note(o)
			}
			sort.Slice(q.Voters, func(i, j int) bool { return q.Voters[i] < q.Voters[j] })
			sort.Slice(q.Observers, func(i, j int) bool { return q.Observers[i] < q.Observers[j] })
			return q, nil
		}
	}
	return Quorum{}, fmt.Errorf("DescribeQuorum: empty response")
}

// PartitionProducers is what the leader of a partition tells of its producers.
type PartitionProducers struct {
	// Unknown is set when the leader did not answer for this partition (no leader,
	// refusal, broker out of reach): Active and OpenTxn mean nothing then.
	Unknown bool
	// Active holds the distinct IDs, sorted, of the producers whose last write is within
	// the window asked.
	Active []int64
	// OpenTxn is the offset where the oldest open transaction on the partition began,
	// whatever the age of its producer's last write; -1 when none is open.
	OpenTxn int64
}

// Producers asks the leader of every partition of topics for its active
// producers (DescribeProducers, KIP-664) and gives, by topic and partition, the
// distinct IDs of those whose last write is at or after since (ms) (Kafka keeps
// the state of an idle producer for producer.id.expiration.ms, a day by
// default) and the start offset of the oldest transaction still open. A topic
// is in the answer when its metadata is read and has partitions; a partition
// that did not answer is Unknown, the others stay. err only when nothing could
// be asked.
//
// Both requests are raw: kadm gives up on the whole metadata at the first topic
// refused, and on the answer of a broker at its first partition refused, which
// would leave out topics that answered. A topic refused is left out, the
// others stay.
func (c *Client) Producers(ctx context.Context, topics []string, since int64) (map[string]map[int32]PartitionProducers, error) {
	out := map[string]map[int32]PartitionProducers{}
	if len(topics) == 0 {
		return out, nil
	}
	md := kmsg.NewPtrMetadataRequest()
	for _, name := range topics {
		t := kmsg.NewMetadataRequestTopic()
		t.Topic = kmsg.StringPtr(name)
		md.Topics = append(md.Topics, t)
	}
	listed, err := md.RequestWith(ctx, c.cl)
	if err != nil {
		return nil, err
	}
	req := kmsg.NewPtrDescribeProducersRequest()
	want := map[string][]int32{}
	for _, t := range listed.Topics {
		if t.Topic == nil || t.ErrorCode != 0 || len(t.Partitions) == 0 {
			continue
		}
		rt := kmsg.NewDescribeProducersRequestTopic()
		rt.Topic = *t.Topic
		for _, p := range t.Partitions {
			rt.Partitions = append(rt.Partitions, p.Partition)
		}
		req.Topics = append(req.Topics, rt)
		want[rt.Topic] = rt.Partitions
	}
	if len(req.Topics) == 0 {
		return out, nil
	}
	var resps []*kmsg.DescribeProducersResponse
	var failed []error
	shards := c.cl.RequestSharded(ctx, req)
	for _, sh := range shards {
		if sh.Err != nil {
			failed = append(failed, sh.Err)
			continue
		}
		if resp, ok := sh.Resp.(*kmsg.DescribeProducersResponse); ok {
			resps = append(resps, resp)
		}
	}
	if len(failed) > 0 && len(failed) == len(shards) {
		return nil, errors.Join(failed...)
	}
	return foldProducers(want, resps, since), nil
}

// foldProducers puts the answers of the leaders together by partition: every
// partition asked is in the result, Unknown unless a leader answered for it
// without error.
func foldProducers(want map[string][]int32, resps []*kmsg.DescribeProducersResponse, since int64) map[string]map[int32]PartitionProducers {
	out := make(map[string]map[int32]PartitionProducers, len(want))
	for topic, parts := range want {
		m := make(map[int32]PartitionProducers, len(parts))
		for _, p := range parts {
			m[p] = PartitionProducers{Unknown: true, OpenTxn: -1}
		}
		out[topic] = m
	}
	for _, resp := range resps {
		for _, rt := range resp.Topics {
			m, ok := out[rt.Topic]
			if !ok {
				continue
			}
			for _, rp := range rt.Partitions {
				if _, ok := m[rp.Partition]; !ok || rp.ErrorCode != 0 {
					continue
				}
				pp := PartitionProducers{OpenTxn: -1}
				seen := map[int64]bool{}
				for _, p := range rp.ActiveProducers {
					if p.LastTimestamp >= since {
						seen[p.ProducerID] = true
					}
					// An open transaction counts at any age: its producer's last write
					// may be long past while the transaction holds the stable offset.
					if p.CurrentTxnStartOffset >= 0 && (pp.OpenTxn < 0 || p.CurrentTxnStartOffset < pp.OpenTxn) {
						pp.OpenTxn = p.CurrentTxnStartOffset
					}
				}
				pp.Active = slices.Sorted(maps.Keys(seen))
				m[rp.Partition] = pp
			}
		}
	}
	return out
}
