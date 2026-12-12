//go:build bench

package recette

import (
	"context"
	byteorder "encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/sasl/plain"
)

// Lot 2 of the v11, step 1a: what the metadata log (__cluster_metadata) holds for each gesture an
// operator makes, on a real Kafka. The bench is banc-consoles/meta: four brokers in KRaft, three of
// them controllers (the voters, whose listener CONTROLLER is SASL PLAIN), the fourth a broker only.
// The image is KC_KAFKA_IMAGE (apache/kafka:4.4.0 by default; the capture is made on 3.9.2 and on
// 4.4.0).
//
// The test reads the log the way the reader of Koncierge will: a Fetch loop on the leader of the
// quorum (franz-go, Broker.Request, SASL PLAIN as "broker"), starting at the high watermark. It
// keeps every batch as received. Each gesture is done after the reader has caught up, and ends,
// after the effect is seen by Kafka and a small margin, when it has caught up again: the offsets read
// in between are the window of the gesture. For each gesture it stores, in
// internal/metalog/testdata/<version>/:
//   - <gesture>.batches: the batches of the window, byte for byte (the input of the decoder);
//   - <gesture>.hw: the high watermark of the response that carried the last of them;
//   - <gesture>.txt: the same batches as kafka-dump-log --cluster-metadata-decoder prints them
//     (the oracle of the decoder).
//
// The facts that the run finds out are logged as "fact: ..." lines.

const metaCompose = "../banc-consoles/meta/compose.yaml"

var (
	// metaCtl are the controller listeners of the nodes 1 to 3 (the node id is the index plus one).
	metaCtl = []string{"127.0.0.1:18131", "127.0.0.1:18132", "127.0.0.1:18133"}
	// metaPlain are the plaintext listeners of the nodes 1 to 4.
	metaPlain = []string{"127.0.0.1:18141", "127.0.0.1:18142", "127.0.0.1:18143", "127.0.0.1:18144"}
)

// metadataTopicID is Uuid.METADATA_TOPIC_ID (0, 1) in Kafka.
var metadataTopicID = [16]byte{15: 1}

// --- the bench ------------------------------------------------------------------------

func metaDown() {
	exec.Command("docker", "compose", "-f", metaCompose, "down", "-v").Run()
}

// metaDocker runs a docker command and fails the test when it fails.
func metaDocker(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// metaBench is the bench, a client of each plaintext listener of the nodes 1 to 3 (a super user,
// ANONYMOUS) and the reader of the log.
type metaBench struct {
	t       *testing.T
	image   string
	version string
	seeds   []*kgo.Client // one seed broker each, so a request never goes to the node 4
	adm     *kadm.Client
	tail    *metaTail
	windows []metaWindow
}

// metaUp starts the bench (one left by an earlier run is removed first) and removes it at the end
// of the test, whatever happens. Compose files of a variant (compose.scram.yaml,
// compose.snapshots.yaml in banc-consoles/meta) are merged over compose.yaml.
func metaUp(t *testing.T, variants ...string) *metaBench {
	t.Helper()
	metaDown()
	t.Cleanup(func() {
		if t.Failed() {
			for _, c := range []string{"kc-meta-n1", "kc-meta-n4"} {
				out, _ := exec.Command("docker", "logs", "--tail", "15", c).CombinedOutput()
				t.Logf("docker logs %s:\n%s", c, out)
			}
		}
		metaDown()
	})
	up := exec.Command("bash", "../banc-consoles/meta/up.sh")
	up.Env = append(os.Environ(), "KC_META_COMPOSE_OVERRIDE="+strings.Join(variants, " "))
	if out, err := up.CombinedOutput(); err != nil {
		t.Fatalf("up: %v\n%s", err, out)
	}
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	b := &metaBench{t: t, image: image, version: metaVersion(image)}
	for _, addr := range metaPlain[:3] {
		cl, err := kgo.NewClient(kgo.SeedBrokers(addr), kgo.ClientID("recette-meta"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(cl.Close)
		b.seeds = append(b.seeds, cl)
	}
	b.adm = kadm.NewClient(b.seeds[0])
	return b
}

// metaVersion is the tag of the image: the name of the folder of the captures.
func metaVersion(image string) string {
	if i := strings.LastIndex(image, ":"); i >= 0 && !strings.Contains(image[i:], "/") {
		return image[i+1:]
	}
	return image
}

// tool runs a tool of Kafka in the first container, through its plaintext listener. The heap of
// the tool is small: the container holds a broker already.
func (b *metaBench) tool(name string, args ...string) string {
	b.t.Helper()
	cmd := append([]string{"exec", "-e", "KAFKA_HEAP_OPTS=-Xms64m -Xmx128m", "kc-meta-n1", "/opt/kafka/bin/" + name, "--bootstrap-server", "kc-meta-n1:9092"}, args...)
	return metaDocker(b.t, cmd...)
}

// ask sends a request to the first of the nodes 1 to 3 that answers.
func (b *metaBench) ask(req kmsg.Request) (kmsg.Response, error) {
	var last error
	for _, cl := range b.seeds {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		resp, err := cl.SeedBrokers()[0].Request(ctx, req)
		cancel()
		if err == nil {
			return resp, nil
		}
		last = err
	}
	return nil, last
}

// metaPart is a partition as Metadata shows it.
type metaPart struct {
	id, leader int32
	replicas   []int32
	isr        []int32
}

// metaView is the brokers Metadata lists and the topics asked for (nil when the topic is unknown).
type metaView struct {
	brokers map[int32]bool
	topics  map[string][]metaPart
}

func (b *metaBench) view(topics ...string) (metaView, error) {
	req := kmsg.NewPtrMetadataRequest()
	req.Topics = []kmsg.MetadataRequestTopic{}
	for _, name := range topics {
		rt := kmsg.NewMetadataRequestTopic()
		rt.Topic = kmsg.StringPtr(name)
		req.Topics = append(req.Topics, rt)
	}
	resp, err := b.ask(req)
	if err != nil {
		return metaView{}, err
	}
	mr := resp.(*kmsg.MetadataResponse)
	v := metaView{brokers: map[int32]bool{}, topics: map[string][]metaPart{}}
	for _, br := range mr.Brokers {
		v.brokers[br.NodeID] = true
	}
	for _, t := range mr.Topics {
		if t.Topic == nil || t.ErrorCode != 0 {
			continue
		}
		parts := make([]metaPart, 0, len(t.Partitions))
		for _, p := range t.Partitions {
			parts = append(parts, metaPart{id: p.Partition, leader: p.Leader, replicas: p.Replicas, isr: p.ISR})
		}
		sort.Slice(parts, func(i, j int) bool { return parts[i].id < parts[j].id })
		v.topics[*t.Topic] = parts
	}
	return v, nil
}

// settled says whether the topic is there with a leader and a full ISR on every partition (a topic
// that is not there is settled: there is nothing to wait for).
func (v metaView) settled(topic string) bool {
	for _, p := range v.topics[topic] {
		if p.leader < 0 || len(p.isr) != len(p.replicas) {
			return false
		}
	}
	return true
}

func has(ids []int32, id int32) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// until polls cond every 100 ms and returns the time it took.
func (b *metaBench) until(what string, timeout time.Duration, cond func() bool) time.Duration {
	b.t.Helper()
	start := time.Now()
	for time.Since(start) < timeout {
		if cond() {
			return time.Since(start)
		}
		time.Sleep(100 * time.Millisecond)
	}
	b.t.Fatalf("timeout (%s) waiting for %s", timeout, what)
	return 0
}

// topicConfig is the value of a key of a topic and whether it is set for the topic itself.
func (b *metaBench) topicConfig(topic, key string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	rcs, err := b.adm.DescribeTopicConfigs(ctx, topic)
	if err != nil {
		return "", false
	}
	for _, rc := range rcs {
		for _, c := range rc.Configs {
			if c.Key == key && c.Value != nil {
				return *c.Value, c.Source == kmsg.ConfigSourceDynamicTopicConfig
			}
		}
	}
	return "", false
}

func (b *metaBench) brokerConfig(id int32, key string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	rcs, err := b.adm.DescribeBrokerConfigs(ctx, id)
	if err != nil {
		return "", false
	}
	for _, rc := range rcs {
		for _, c := range rc.Configs {
			if c.Key == key && c.Value != nil {
				return *c.Value, c.Source == kmsg.ConfigSourceDynamicBrokerConfig
			}
		}
	}
	return "", false
}

// waitBack4 waits until the broker 4 is listed by Metadata and the topic kc-meta-t is full in ISR.
func (b *metaBench) waitBack4(timeout time.Duration) time.Duration {
	b.t.Helper()
	return b.until("the broker 4 to be back", timeout, func() bool {
		v, err := b.view("kc-meta-t")
		return err == nil && v.brokers[4] && v.settled("kc-meta-t")
	})
}

// --- the reader of the log ------------------------------------------------------------

// metaBatch is a batch as the Fetch carried it.
type metaBatch struct {
	first, last int64
	epoch       int32
	attrs       int16
	hw          int64 // of the response
	raw         []byte
}

type metaQuorum struct {
	leader, epoch int32
	hw            int64
	voters        []int32
	observers     []int32
}

// metaTail reads __cluster_metadata from the high watermark it found at its start, on the leader
// of the quorum, and keeps every batch below the high watermark.
type metaTail struct {
	t      *testing.T
	ctls   []*kgo.Client // the controllers 1 to 3, one seed each
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}

	mu        sync.Mutex
	batches   []metaBatch
	next      int64 // the first offset not read
	lastEpoch int32
	fatal     error
	errs      map[string]int
	fetches   int
	leaders   []string
}

func (b *metaBench) startTail() *metaTail {
	t := b.t
	t.Helper()
	m := &metaTail{t: t, done: make(chan struct{}), errs: map[string]int{}}
	m.ctx, m.cancel = context.WithCancel(context.Background())
	for _, addr := range metaCtl {
		cl, err := kgo.NewClient(kgo.SeedBrokers(addr), kgo.ClientID("recette-meta-tail"), kgo.SASL(plain.Auth{User: "broker", Pass: "broker-banc"}.AsMechanism()))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(cl.Close)
		m.ctls = append(m.ctls, cl)
	}
	var q metaQuorum
	b.until("the quorum to answer DescribeQuorum", 60*time.Second, func() bool {
		var err error
		q, err = m.quorum(m.ctx)
		return err == nil && q.leader > 0 && q.hw >= 0
	})
	// The reader asks for the offset that follows the last one it saw, with the epoch of that one,
	// and Kafka refuses an epoch under 0: at the start the current epoch is the best guess.
	m.next, m.lastEpoch = q.hw, q.epoch
	t.Logf("fact: the reader starts at the high watermark %d, leader %d epoch %d, voters %v observers %v", q.hw, q.leader, q.epoch, q.voters, q.observers)
	t.Cleanup(func() { m.cancel(); <-m.done })
	go m.run()
	b.tail = m
	return m
}

// quorum is DescribeQuorum, asked of each controller until one answers.
func (m *metaTail) quorum(ctx context.Context) (metaQuorum, error) {
	var last error = errors.New("no controller")
	for _, cl := range m.ctls {
		req := kmsg.NewPtrDescribeQuorumRequest()
		rt := kmsg.NewDescribeQuorumRequestTopic()
		rt.Topic = "__cluster_metadata"
		rt.Partitions = append(rt.Partitions, kmsg.NewDescribeQuorumRequestTopicPartition())
		req.Topics = append(req.Topics, rt)
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		resp, err := cl.SeedBrokers()[0].Request(cctx, req)
		cancel()
		if err != nil {
			last = err
			continue
		}
		for _, tp := range resp.(*kmsg.DescribeQuorumResponse).Topics {
			for _, p := range tp.Partitions {
				if p.ErrorCode != 0 {
					last = kerr.ErrorForCode(p.ErrorCode)
					continue
				}
				q := metaQuorum{leader: p.LeaderID, epoch: p.LeaderEpoch, hw: p.HighWatermark}
				for _, r := range p.CurrentVoters {
					q.voters = append(q.voters, r.ReplicaID)
				}
				for _, r := range p.Observers {
					q.observers = append(q.observers, r.ReplicaID)
				}
				return q, nil
			}
		}
	}
	return metaQuorum{}, last
}

func (m *metaTail) count(what string) {
	if len(what) > 100 {
		what = what[:100]
	}
	m.mu.Lock()
	m.errs[what]++
	m.mu.Unlock()
}

func (m *metaTail) run() {
	defer close(m.done)
	sleep := func(d time.Duration) {
		select {
		case <-m.ctx.Done():
		case <-time.After(d):
		}
	}
	lastLeader := ""
	for m.ctx.Err() == nil {
		q, err := m.quorum(m.ctx)
		if err != nil || q.leader < 1 || int(q.leader) > len(m.ctls) {
			if err != nil {
				m.count("quorum: " + err.Error())
			}
			sleep(300 * time.Millisecond)
			continue
		}
		if l := fmt.Sprintf("%d@%d", q.leader, q.epoch); l != lastLeader {
			lastLeader = l
			m.mu.Lock()
			m.leaders = append(m.leaders, l)
			m.mu.Unlock()
		}
		leader := m.ctls[q.leader-1].SeedBrokers()[0]
		for m.ctx.Err() == nil {
			m.mu.Lock()
			off, lastEp := m.next, m.lastEpoch
			m.mu.Unlock()
			req := kmsg.NewPtrFetchRequest()
			req.ReplicaID = -1
			req.ReplicaState.ID = -1
			req.ReplicaState.Epoch = -1
			req.MaxWaitMillis = 1000
			req.MinBytes = 1
			req.MaxBytes = 1 << 20
			req.SessionID = 0
			req.SessionEpoch = -1
			rt := kmsg.NewFetchRequestTopic()
			rt.TopicID = metadataTopicID
			rp := kmsg.NewFetchRequestTopicPartition()
			rp.CurrentLeaderEpoch = q.epoch
			rp.FetchOffset = off
			rp.LastFetchedEpoch = lastEp
			rp.LogStartOffset = -1
			rp.PartitionMaxBytes = 1 << 20
			rt.Partitions = append(rt.Partitions, rp)
			req.Topics = append(req.Topics, rt)
			cctx, cancel := context.WithTimeout(m.ctx, 10*time.Second)
			resp, err := leader.Request(cctx, req)
			cancel()
			if err != nil {
				m.count("fetch: " + err.Error())
				sleep(300 * time.Millisecond)
				break
			}
			fr := resp.(*kmsg.FetchResponse)
			if fr.ErrorCode != 0 {
				m.count("fetch top-level: " + kerr.ErrorForCode(fr.ErrorCode).Error())
				sleep(300 * time.Millisecond)
				break
			}
			m.mu.Lock()
			m.fetches++
			m.mu.Unlock()
			refresh := false
			for _, tp := range fr.Topics {
				for _, p := range tp.Partitions {
					if p.ErrorCode != 0 {
						name := kerr.ErrorForCode(p.ErrorCode).Error()
						m.count("fetch partition: " + name)
						switch p.ErrorCode {
						case 1, 29, 31: // OFFSET_OUT_OF_RANGE, authorization
							m.mu.Lock()
							m.fatal = fmt.Errorf("fetch at %d: %s (HW %d)", off, name, p.HighWatermark)
							m.mu.Unlock()
							return
						}
						refresh = true
						continue
					}
					if p.DivergingEpoch.Epoch >= 0 || p.DivergingEpoch.EndOffset >= 0 {
						m.count("fetch: diverging epoch")
						m.mu.Lock()
						if len(m.batches) == 0 {
							// The guess of the start was wrong: keep the offset, take the epoch Kafka gives.
							m.lastEpoch = p.DivergingEpoch.Epoch
							m.mu.Unlock()
							continue
						}
						m.next, m.lastEpoch = p.DivergingEpoch.EndOffset, p.DivergingEpoch.Epoch
						keep := m.batches[:0]
						for _, bt := range m.batches {
							if bt.first < p.DivergingEpoch.EndOffset {
								keep = append(keep, bt)
							}
						}
						m.batches = keep
						m.mu.Unlock()
						continue
					}
					m.ingest(p.HighWatermark, p.RecordBatches)
				}
			}
			if refresh {
				sleep(300 * time.Millisecond)
				break
			}
		}
	}
}

// ingest keeps the batches of a response that are below the high watermark and not read yet. A
// batch is 12 bytes (base offset, length) plus the length; one that the response cuts is left.
func (m *metaTail) ingest(hw int64, raw []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for len(raw) >= 12 {
		length := int(byteorder.BigEndian.Uint32(raw[8:12]))
		if length < 49 || 12+length > len(raw) {
			return
		}
		b := raw[:12+length]
		raw = raw[12+length:]
		first := int64(byteorder.BigEndian.Uint64(b[0:8]))
		last := first + int64(int32(byteorder.BigEndian.Uint32(b[23:27])))
		if last < m.next {
			continue
		}
		if last >= hw {
			return
		}
		m.batches = append(m.batches, metaBatch{
			first: first, last: last,
			epoch: int32(byteorder.BigEndian.Uint32(b[12:16])),
			attrs: int16(byteorder.BigEndian.Uint16(b[21:23])),
			hw:    hw,
			raw:   append([]byte(nil), b...),
		})
		m.next, m.lastEpoch = last+1, m.batches[len(m.batches)-1].epoch
	}
}

func (m *metaTail) position() (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.next, m.fatal
}

// catchUp waits until the reader has read everything below the high watermark that DescribeQuorum
// gives, and returns the offset it stands at.
func (m *metaTail) catchUp() int64 {
	m.t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		q, err := m.quorum(m.ctx)
		next, fatal := m.position()
		if fatal != nil {
			m.t.Fatalf("the reader failed: %v", fatal)
		}
		if err == nil && q.hw >= 0 && next >= q.hw {
			return next
		}
		time.Sleep(100 * time.Millisecond)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.t.Fatalf("the reader did not catch up with the high watermark (at %d, %d fetches, leaders %v, errors %v)", m.next, m.fetches, m.leaders, m.errs)
	return 0
}

// --- the gestures ---------------------------------------------------------------------

type metaWindow struct {
	name   string
	lo, hi int64 // offsets [lo, hi)
	took   time.Duration
}

// gesture runs do between two catch-ups of the reader, after a margin that lets the effect reach
// the log, and records the window of offsets.
func (b *metaBench) gesture(name string, do func()) {
	b.t.Helper()
	lo := b.tail.catchUp()
	start := time.Now()
	do()
	time.Sleep(2 * time.Second)
	hi := b.tail.catchUp()
	b.windows = append(b.windows, metaWindow{name: name, lo: lo, hi: hi, took: time.Since(start)})
	b.t.Logf("fact: gesture %s: window [%d, %d), %s", name, lo, hi, time.Since(start).Round(100*time.Millisecond))
}

func TestMetaCapture(t *testing.T) {
	b := metaUp(t)
	b.startTail()

	const topic = "kc-meta-t"
	view := func() metaView {
		v, err := b.view(topic)
		if err != nil {
			return metaView{brokers: map[int32]bool{}, topics: map[string][]metaPart{}}
		}
		return v
	}
	// The broker 4 is a follower of every partition it holds (never the preferred leader).
	b.gesture("topic_create", func() {
		b.tool("kafka-topics.sh", "--create", "--topic", topic, "--replica-assignment", "1:2:4,2:3:4,3:4:1")
		d := b.until("the topic to be settled", 60*time.Second, func() bool {
			v := view()
			return len(v.topics[topic]) == 3 && v.settled(topic)
		})
		t.Logf("fact: topic_create: the topic is settled in Metadata after %s", d.Round(100*time.Millisecond))
	})

	b.gesture("topic_config", func() {
		b.tool("kafka-configs.sh", "--alter", "--entity-type", "topics", "--entity-name", topic, "--add-config", "retention.ms=3600000")
		b.until("retention.ms to be read back", 30*time.Second, func() bool {
			v, dyn := b.topicConfig(topic, "retention.ms")
			return dyn && v == "3600000"
		})
	})

	b.gesture("topic_config_delete", func() {
		b.tool("kafka-configs.sh", "--alter", "--entity-type", "topics", "--entity-name", topic, "--delete-config", "retention.ms")
		b.until("retention.ms to be back to its default", 30*time.Second, func() bool {
			v, dyn := b.topicConfig(topic, "retention.ms")
			return !dyn && v != "3600000"
		})
	})

	b.gesture("broker_config", func() {
		b.tool("kafka-configs.sh", "--alter", "--entity-type", "brokers", "--entity-name", "4", "--add-config", "log.retention.ms=259200000")
		b.until("log.retention.ms of the broker 4 to be read back", 30*time.Second, func() bool {
			v, dyn := b.brokerConfig(4, "log.retention.ms")
			return dyn && v == "259200000"
		})
	})

	// Risk 6: does a broker that left disappear from Metadata? Asked at each way of leaving.
	left := func(how string, timeout time.Duration) {
		d := b.until("the broker 4 to leave Metadata", timeout, func() bool {
			v, err := b.view()
			return err == nil && !v.brokers[4]
		})
		q, err := b.tail.quorum(context.Background())
		t.Logf("fact: %s: the broker 4 is absent from Metadata after %s; DescribeQuorum then: voters %v observers %v (err %v)", how, d.Round(100*time.Millisecond), q.voters, q.observers, err)
	}

	b.gesture("broker_stop", func() {
		metaDocker(t, "stop", "-t", "60", "kc-meta-n4")
		left("broker_stop", 60*time.Second)
	})

	b.gesture("broker_start", func() {
		metaDocker(t, "start", "kc-meta-n4")
		d := b.waitBack4(120 * time.Second)
		t.Logf("fact: broker_start: the broker 4 is back in Metadata and in the ISR after %s", d.Round(100*time.Millisecond))
	})

	b.gesture("broker_kill", func() {
		metaDocker(t, "kill", "kc-meta-n4")
		left("broker_kill", 90*time.Second)
	})

	b.gesture("broker_restart", func() {
		metaDocker(t, "start", "kc-meta-n4")
		d := b.waitBack4(180 * time.Second)
		t.Logf("fact: broker_restart: the broker 4 is back in Metadata and in the ISR after %s", d.Round(100*time.Millisecond))
	})

	// A pause longer than replica.lag.time.max.ms (3 s) and shorter than broker.session.timeout.ms
	// (9 s): the broker 4 drops out of the ISRs without being fenced.
	// A partition that nobody writes to has no follower behind, however long the follower sleeps:
	// the topic is written to all along the pause.
	b.gesture("isr", func() {
		prod, err := kgo.NewClient(kgo.SeedBrokers(metaPlain[:3]...), kgo.ClientID("recette-meta-prod"), kgo.RecordPartitioner(kgo.RoundRobinPartitioner()), kgo.DisableIdempotentWrite())
		if err != nil {
			t.Fatal(err)
		}
		defer prod.Close()
		stopWrites := make(chan struct{})
		go func() {
			for {
				select {
				case <-stopWrites:
					return
				case <-time.After(50 * time.Millisecond):
					prod.Produce(context.Background(), &kgo.Record{Topic: topic, Value: []byte("kc-meta")}, nil)
				}
			}
		}()
		metaDocker(t, "pause", "kc-meta-n4")
		start := time.Now()
		shrunk := false
		for time.Since(start) < 6500*time.Millisecond {
			v := view()
			for _, p := range v.topics[topic] {
				if has(p.replicas, 4) && !has(p.isr, 4) {
					shrunk = true
				}
			}
			if shrunk {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		paused := time.Since(start)
		metaDocker(t, "unpause", "kc-meta-n4")
		close(stopWrites)
		t.Logf("fact: isr: ISR shrunk as Metadata shows it: %v, after %s of pause", shrunk, paused.Round(100*time.Millisecond))
		d := b.waitBack4(120 * time.Second)
		t.Logf("fact: isr: the broker 4 is back in the ISRs %s after the pause was lifted", d.Round(100*time.Millisecond))
	})

	// Moves the partition 0 from 1,2,4 to 1,2,3.
	b.gesture("reassign", func() {
		const file = "/tmp/kc-meta-reassign.json"
		cmd := exec.Command("docker", "exec", "-i", "kc-meta-n1", "sh", "-c", "cat > "+file)
		cmd.Stdin = strings.NewReader(`{"version":1,"partitions":[{"topic":"` + topic + `","partition":0,"replicas":[1,2,3]}]}`)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("write the plan: %v\n%s", err, out)
		}
		b.tool("kafka-reassign-partitions.sh", "--reassignment-json-file", file, "--execute")
		b.until("the reassignment to end", 120*time.Second, func() bool {
			v := view()
			ps := v.topics[topic]
			if len(ps) != 3 || !v.settled(topic) || !has(ps[0].replicas, 3) || has(ps[0].replicas, 4) {
				return false
			}
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			r, err := b.adm.ListPartitionReassignments(ctx, kadm.TopicsSet{topic: {0: {}}})
			return err == nil && len(r.Sorted()) == 0
		})
	})

	b.gesture("topic_flash", func() {
		b.tool("kafka-topics.sh", "--create", "--topic", "kc-meta-flash", "--partitions", "1", "--replication-factor", "3")
		b.until("the flash topic to be settled", 60*time.Second, func() bool {
			v, err := b.view("kc-meta-flash")
			return err == nil && len(v.topics["kc-meta-flash"]) == 1 && v.settled("kc-meta-flash")
		})
		time.Sleep(time.Second)
		b.tool("kafka-topics.sh", "--delete", "--topic", "kc-meta-flash")
		b.until("the flash topic to be gone", 60*time.Second, func() bool {
			v, err := b.view("kc-meta-flash")
			return err == nil && len(v.topics["kc-meta-flash"]) == 0
		})
	})

	b.gesture("topic_delete", func() {
		b.tool("kafka-topics.sh", "--delete", "--topic", topic)
		b.until("the topic to be gone", 60*time.Second, func() bool {
			v, err := b.view(topic)
			return err == nil && len(v.topics[topic]) == 0
		})
	})

	b.store()
}

// --- the files and the assertions -----------------------------------------------------

// metaTypeNames are the names of the types of record (kafka-dump-log, same numbers).
var metaTypeNames = map[uint64]string{
	0: "RegisterBrokerRecord", 1: "UnregisterBrokerRecord", 2: "TopicRecord", 3: "PartitionRecord",
	4: "ConfigRecord", 5: "PartitionChangeRecord", 6: "FenceBrokerRecord", 7: "UnfenceBrokerRecord",
	9: "RemoveTopicRecord", 12: "FeatureLevelRecord", 15: "ProducerIdsRecord",
	17: "BrokerRegistrationChangeRecord", 20: "NoOpRecord", 23: "BeginTransactionRecord",
	24: "EndTransactionRecord", 27: "RegisterControllerRecord",
}

type metaFrame struct {
	offset   int64
	typ, ver uint64
	payload  []byte
}

// metaFrames reads the records of a batch. A control batch has none that matter, a compressed
// batch is not read (the caller counts it).
func metaFrames(raw []byte) (frames []metaFrame, control, compressed bool, err error) {
	var rb kmsg.RecordBatch
	if err = rb.ReadFrom(raw); err != nil {
		return nil, false, false, err
	}
	if rb.Attributes&7 != 0 {
		return nil, false, true, nil
	}
	if rb.Attributes&0x20 != 0 {
		return nil, true, false, nil
	}
	rest := rb.Records
	for i := int32(0); i < rb.NumRecords && len(rest) > 0; i++ {
		l, k := byteorder.Varint(rest)
		if k <= 0 || k+int(l) > len(rest) {
			return frames, false, false, errors.New("record cut")
		}
		var rec kmsg.Record
		if err = rec.ReadFrom(rest[:k+int(l)]); err != nil {
			return frames, false, false, err
		}
		rest = rest[k+int(l):]
		fv, n1 := byteorder.Uvarint(rec.Value)
		if n1 <= 0 || fv != 1 {
			return frames, false, false, fmt.Errorf("offset %d: frame version %d", rb.FirstOffset+int64(rec.OffsetDelta), fv)
		}
		typ, n2 := byteorder.Uvarint(rec.Value[n1:])
		ver, n3 := byteorder.Uvarint(rec.Value[n1+n2:])
		if n2 <= 0 || n3 <= 0 {
			return frames, false, false, errors.New("frame header cut")
		}
		frames = append(frames, metaFrame{offset: rb.FirstOffset + int64(rec.OffsetDelta), typ: typ, ver: ver, payload: rec.Value[n1+n2+n3:]})
	}
	return frames, false, false, nil
}

// metaConfigRecord reads a ConfigRecord: type of resource, name, key and value (nil when null).
func metaConfigRecord(p []byte) (rt int8, name, key string, val *string, ok bool) {
	if len(p) < 1 {
		return
	}
	rt, p = int8(p[0]), p[1:]
	str := func() (*string, bool) {
		n, k := byteorder.Uvarint(p)
		if k <= 0 {
			return nil, false
		}
		p = p[k:]
		if n == 0 {
			return nil, true
		}
		if int(n-1) > len(p) {
			return nil, false
		}
		s := string(p[:n-1])
		p = p[n-1:]
		return &s, true
	}
	a, ok1 := str()
	k, ok2 := str()
	v, ok3 := str()
	if !ok1 || !ok2 || !ok3 || a == nil || k == nil {
		return
	}
	return rt, *a, *k, v, true
}

// metaWants is, per gesture, the types of record that its window must hold: each group needs one
// of its types.
var metaWants = map[string][][]uint64{
	"topic_create":        {{2}},
	"topic_config":        {{4}},
	"topic_config_delete": {{4}},
	"broker_config":       {{4}},
	"broker_stop":         {{17, 1, 0}},
	"broker_start":        {{17, 1, 0}},
	"broker_kill":         {{17, 1, 0}},
	"broker_restart":      {{17, 1, 0}},
	"isr":                 {{5}},
	"reassign":            {{5}},
	"topic_flash":         {{2}, {9}},
	"topic_delete":        {{9}},
}

type metaDumpChunk struct {
	first, last int64
	text        string
}

// metaDumpChunks cuts the output of kafka-dump-log in batches: a "baseOffset: N lastOffset: M ..."
// line and the lines of its records.
func metaDumpChunks(dump string) []metaDumpChunk {
	var out []metaDumpChunk
	for _, line := range strings.Split(dump, "\n") {
		if strings.HasPrefix(line, "baseOffset: ") {
			var c metaDumpChunk
			if _, err := fmt.Sscanf(line, "baseOffset: %d lastOffset: %d", &c.first, &c.last); err == nil {
				out = append(out, c)
			}
		}
		if len(out) > 0 {
			out[len(out)-1].text += line + "\n"
		}
	}
	return out
}

// dump is the log of the controllers as kafka-dump-log prints it, from a controller that holds it
// up to the offset wanted.
func (b *metaBench) dump(upTo int64) []metaDumpChunk {
	b.t.Helper()
	const sh = `/opt/kafka/bin/kafka-dump-log.sh --cluster-metadata-decoder --files "$(ls /tmp/kraft-logs/__cluster_metadata-0/*.log | tr '\n' ',' | sed 's/,$//')"`
	var chunks []metaDumpChunk
	for try := 0; try < 9; try++ {
		node := "kc-meta-n" + strconv.Itoa(try%3+1)
		out, err := exec.Command("docker", "exec", "-e", "KAFKA_HEAP_OPTS=-Xms64m -Xmx128m", node, "sh", "-c", sh).Output()
		if err != nil {
			b.t.Fatalf("kafka-dump-log on %s: %v", node, err)
		}
		chunks = metaDumpChunks(string(out))
		if len(chunks) > 0 && chunks[len(chunks)-1].last >= upTo {
			return chunks
		}
		time.Sleep(time.Second)
	}
	b.t.Fatalf("kafka-dump-log never reached the offset %d", upTo)
	return nil
}

// store writes the files of the windows, then checks them and logs what they show.
func (b *metaBench) store() {
	t := b.t
	t.Helper()
	b.tail.mu.Lock()
	batches := append([]metaBatch(nil), b.tail.batches...)
	errs := map[string]int{}
	for k, v := range b.tail.errs {
		errs[k] = v
	}
	leaders, fetches := append([]string(nil), b.tail.leaders...), b.tail.fetches
	b.tail.mu.Unlock()
	t.Logf("fact: the reader made %d fetches, saw the leaders %v, and met these errors: %v", fetches, leaders, errs)
	if len(b.windows) == 0 {
		t.Fatal("no gesture")
	}
	chunks := b.dump(b.windows[len(b.windows)-1].hi - 1)

	dir := filepath.Join("..", "internal", "metalog", "testdata", b.version)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, w := range b.windows {
		var raw []byte
		var hw int64 = -1
		var in []metaBatch
		for _, bt := range batches {
			if bt.last >= w.lo && bt.first < w.hi {
				in = append(in, bt)
				raw = append(raw, bt.raw...)
				hw = bt.hw
			}
		}
		var txt string
		for _, c := range chunks {
			if c.last >= w.lo && c.first < w.hi {
				txt += c.text
			}
		}
		write := func(ext string, data []byte) {
			if err := os.WriteFile(filepath.Join(dir, w.name+ext), data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		write(".batches", raw)
		write(".hw", []byte(strconv.FormatInt(hw, 10)+"\n"))
		write(".txt", []byte(txt))

		// What the batches hold, by (type, version).
		seen := map[uint64]bool{}
		kinds := map[string]int{}
		control, compressed := 0, 0
		for _, bt := range in {
			frames, ctl, comp, err := metaFrames(bt.raw)
			if err != nil {
				t.Errorf("%s: batch at %d: %v", w.name, bt.first, err)
			}
			if ctl {
				control++
			}
			if comp {
				compressed++
			}
			for _, f := range frames {
				seen[f.typ] = true
				name := metaTypeNames[f.typ]
				if name == "" {
					name = "type" + strconv.FormatUint(f.typ, 10)
				}
				kinds[fmt.Sprintf("%s(%d)v%d", name, f.typ, f.ver)]++
				if f.typ == 4 && (strings.HasPrefix(w.name, "topic_config") || w.name == "broker_config") {
					if rt, name, key, val, ok := metaConfigRecord(f.payload); ok {
						v := "<null>"
						if val != nil {
							v = *val
						}
						t.Logf("fact: %s: ConfigRecord at offset %d: resource type %d, name %q, %s = %s", w.name, f.offset, rt, name, key, v)
					}
				}
			}
		}
		var list []string
		for k, n := range kinds {
			list = append(list, fmt.Sprintf("%s x%d", k, n))
		}
		sort.Strings(list)
		t.Logf("fact: %s: [%d, %d): %d batches (%d control, %d compressed), hw %d, %d bytes of batches, %d bytes of dump; records: %s", w.name, w.lo, w.hi, len(in), control, compressed, hw, len(raw), len(txt), strings.Join(list, ", "))

		if len(in) == 0 || len(raw) == 0 {
			t.Errorf("%s: no batch in [%d, %d)", w.name, w.lo, w.hi)
		}
		if strings.TrimSpace(txt) == "" {
			t.Errorf("%s: nothing from kafka-dump-log in [%d, %d)", w.name, w.lo, w.hi)
		}
		if compressed > 0 {
			t.Errorf("%s: %d compressed batch(es), the frames of which are not read here", w.name, compressed)
		}
		for _, group := range metaWants[w.name] {
			ok := false
			for _, typ := range group {
				ok = ok || seen[typ]
			}
			if !ok {
				t.Errorf("%s: none of the types %v in [%d, %d): %s", w.name, group, w.lo, w.hi, strings.Join(list, ", "))
			}
		}
	}
	_, fatal := b.tail.position()
	if fatal != nil {
		t.Errorf("the reader failed: %v", fatal)
	}
}
