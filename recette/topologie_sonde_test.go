//go:build bench

package recette

import (
	"context"
	bin "encoding/binary"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// Probe of the lot B3 of v31 on a real Kafka: the facts
// the plan leans on. The bench is banc-consoles/offsets with the override b3-sonde.yaml; the image is KC_KAFKA_IMAGE
// (3.9.2 or 4.4.0). Writes stay on groups and topics named sonde-*. The facts are logged as "fact: ..." lines.
//
//	KC_KAFKA_IMAGE=apache/kafka:3.9.2 go test -tags bench -count=1 -timeout 30m -run TestTopologyProbe ./recette/

const probeOffsetsParts = 12 // KAFKA_OFFSETS_TOPIC_NUM_PARTITIONS of the bench

// probeRec is a record of __consumer_offsets, decoded as far as the probe needs.
type probeRec struct {
	at     time.Time // when the probe saw it
	ts     time.Time // the timestamp of the record
	part   int32
	ver    int16
	group  string
	null   bool
	topic  string
	p      int32
	meta   *kmsg.GroupMetadataValue
	metaOK bool
}

type probeStream struct {
	mu   sync.Mutex
	recs []probeRec
}

func (s *probeStream) run(ctx context.Context, t *testing.T) {
	cl, err := kgo.NewClient(kgo.SeedBrokers(offsPlain...), kgo.ClientID("sonde-stream"), kgo.ConsumeTopics("__consumer_offsets"),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()), kgo.FetchMaxWait(300*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	go func() {
		for ctx.Err() == nil {
			fs := cl.PollFetches(ctx)
			fs.EachRecord(func(r *kgo.Record) {
				if len(r.Key) < 2 {
					return
				}
				pr := probeRec{at: time.Now(), ts: r.Timestamp, part: r.Partition, ver: int16(bin.BigEndian.Uint16(r.Key)), null: r.Value == nil}
				switch pr.ver {
				case 0, 1:
					var k kmsg.OffsetCommitKey
					if k.ReadFrom(r.Key) == nil {
						pr.group, pr.topic, pr.p = k.Group, k.Topic, k.Partition
					}
				case 2:
					var k kmsg.GroupMetadataKey
					if k.ReadFrom(r.Key) == nil {
						pr.group = k.Group
					}
					if r.Value != nil {
						var v kmsg.GroupMetadataValue
						if v.ReadFrom(r.Value) == nil {
							pr.meta, pr.metaOK = &v, true
						}
					}
				default: // the new coordinator: the group id comes first
					if n := int(int16(bin.BigEndian.Uint16(r.Key[2:]))); len(r.Key) >= 4+n && n >= 0 {
						pr.group = string(r.Key[4 : 4+n])
					}
				}
				s.mu.Lock()
				s.recs = append(s.recs, pr)
				s.mu.Unlock()
			})
		}
	}()
}

func (s *probeStream) of(group string) []probeRec {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []probeRec
	for _, r := range s.recs {
		if r.group == group {
			out = append(out, r)
		}
	}
	return out
}

// slowBalancer is a balancer whose assignment takes d, and that says it ran (so that the leader is known).
type slowBalancer struct {
	kgo.GroupBalancer
	d   time.Duration
	ran *atomic.Bool
}

func (s slowBalancer) MemberBalancer(m []kmsg.JoinGroupResponseMember) (kgo.GroupMemberBalancer, map[string]struct{}, error) {
	b, topics, err := s.GroupBalancer.MemberBalancer(m)
	return slowMember{b, s.d, s.ran}, topics, err
}

type slowMember struct {
	kgo.GroupMemberBalancer
	d   time.Duration
	ran *atomic.Bool
}

// BalanceOrError is what the client calls (the ConsumerBalancer that it wraps has it, and its Balance panics).
func (m slowMember) BalanceOrError(topics map[string]int32) (kgo.IntoSyncAssignment, error) {
	m.ran.Store(true)
	time.Sleep(m.d)
	if b, ok := m.GroupMemberBalancer.(kgo.GroupMemberBalancerOrError); ok {
		return b.BalanceOrError(topics)
	}
	return m.GroupMemberBalancer.Balance(topics), nil
}

// SetBalanceInfo hands to the wrapped balancer what the client knows of the group.
func (m slowMember) SetBalanceInfo(i kgo.BalanceInfo) {
	if b, ok := m.GroupMemberBalancer.(kgo.GroupMemberBalancerInfo); ok {
		b.SetBalanceInfo(i)
	}
}

// javaAbsHash is abs(hashCode(group)) of Java, as Kafka picks the partition of __consumer_offsets.
func javaAbsHash(s string) int32 {
	var h int32
	for _, c := range s { // the groups of the probe are ASCII
		h = 31*h + int32(c)
	}
	if h == -2147483648 {
		return 0
	}
	if h < 0 {
		return -h
	}
	return h
}

func probeUp(t *testing.T) *offsBench {
	t.Helper()
	offsDown()
	t.Cleanup(offsDown)
	dir := "../banc-consoles/offsets"
	cmd := exec.Command("docker", "compose", "-f", "compose.yaml", "-f", "b3-sonde.yaml", "up", "-d", "--wait", "--pull", "never")
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "KC_KAFKA_IMAGE="+env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("up: %v\n%s", err, out)
	}
	for i := 0; ; i++ {
		out, err := exec.Command("docker", "exec", "kc-offsets-n1", "/opt/kafka/bin/kafka-topics.sh", "--bootstrap-server", "kc-offsets-n1:9092",
			"--create", "--if-not-exists", "--topic", "kc-offsets-ready", "--partitions", "1", "--replication-factor", "4").CombinedOutput()
		if err == nil {
			break
		}
		if i > 60 {
			t.Fatalf("the four brokers are not registered: %s", out)
		}
		time.Sleep(2 * time.Second)
	}
	prod, err := kgo.NewClient(kgo.SeedBrokers(offsPlain...), kgo.ClientID("sonde-admin"), kgo.RecordPartitioner(kgo.ManualPartitioner()), kgo.DisableIdempotentWrite())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(prod.Close)
	return &offsBench{t: t, image: env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0"), prod: prod, adm: kadm.NewClient(prod)}
}

func fact(t *testing.T, format string, a ...any) { t.Helper(); t.Logf("fact: "+format, a...) }

func (b *offsBench) coordinatorOf(group string) int32 {
	req := kmsg.NewPtrFindCoordinatorRequest()
	req.CoordinatorKey = group
	req.CoordinatorKeys = []string{group}
	resp, err := req.RequestWith(context.Background(), b.prod)
	if err != nil {
		b.t.Fatal(err)
	}
	if len(resp.Coordinators) > 0 {
		return resp.Coordinators[0].NodeID
	}
	return resp.NodeID
}

func (b *offsBench) offsetsLeaders() map[int32]int32 {
	ts, err := b.adm.Metadata(context.Background(), "__consumer_offsets")
	if err != nil {
		b.t.Fatal(err)
	}
	out := map[int32]int32{}
	for _, p := range ts.Topics["__consumer_offsets"].Partitions {
		out[p.Partition] = p.Leader
	}
	return out
}

func TestTopologyProbe(t *testing.T) {
	b := probeUp(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	st := &probeStream{}
	st.run(ctx, t)
	fact(t, "image %s", b.image)

	b.topic("sonde-t", 4)
	b.produce("sonde-t", 40, 4)

	// A. a classic group, two members, an assignor that takes 3 s, a rebalance timeout written by the client.
	const slow = 3 * time.Second
	var ranA, ranB atomic.Bool
	mk := func(group, client string, ran *atomic.Bool, extra ...kgo.GroupOpt) *kgo.Client {
		opts := []kgo.Opt{kgo.SeedBrokers(offsPlain...), kgo.ClientID(client), kgo.ConsumerGroup(group), kgo.ConsumeTopics("sonde-t"),
			kgo.Balancers(slowBalancer{kgo.RangeBalancer(), slow, ran}), kgo.RebalanceTimeout(90 * time.Second), kgo.DisableAutoCommit()}
		cl, err := kgo.NewClient(opts...)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(cl.Close)
		go func() {
			for ctx.Err() == nil {
				if cl.PollFetches(ctx).IsClientClosed() {
					return
				}
			}
		}()
		return cl
	}
	a1 := mk("sonde-a", "sonde-a-1", &ranA)
	a2 := mk("sonde-a", "sonde-a-2", &ranB)
	deadline := time.Now().Add(90 * time.Second)
	var last *probeRec
	for time.Now().Before(deadline) {
		for _, r := range st.of("sonde-a") {
			if r.metaOK && len(r.meta.Members) == 2 {
				rr := r
				last = &rr
			}
		}
		if last != nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if last == nil {
		t.Fatal("no metadata record with two members for sonde-a")
	}
	id1, _ := a1.GroupMetadata()
	id2, _ := a2.GroupMetadata()
	m := last.meta
	fact(t, "metadata v%d of sonde-a: leader=%s (member 1 %s ran balance=%v; member 2 %s ran balance=%v)", m.Version, ptrS(m.Leader), id1, ranA.Load(), id2, ranB.Load())
	cur := time.UnixMilli(m.CurrentStateTimestamp)
	fact(t, "CurrentStateTimestamp=%d (v2+), record timestamp=%s: record minus CurrentStateTimestamp = %s (the assignor slept %s)",
		m.CurrentStateTimestamp, last.ts.Format(time.RFC3339Nano), last.ts.Sub(cur).Round(time.Millisecond), slow)
	for _, mm := range m.Members {
		fact(t, "member %s: client_id=%q client_host=%q session=%dms rebalance=%dms instance=%v", mm.MemberID, mm.ClientID, mm.ClientHost,
			mm.SessionTimeoutMillis, mm.RebalanceTimeoutMillis, mm.InstanceID)
	}
	fact(t, "state of the group in the record: protocol_type=%q protocol=%v generation=%d", m.ProtocolType, m.Protocol, m.Generation)
	// the same records, one by one: when each was written
	for i, r := range st.of("sonde-a") {
		if r.metaOK {
			fact(t, "sonde-a record %d: partition %d, %d members, generation %d, ts %s, current_state_ts %s, leader %s", i, r.part, len(r.meta.Members), r.meta.Generation,
				r.ts.Format("15:04:05.000"), time.UnixMilli(r.meta.CurrentStateTimestamp).Format("15:04:05.000"), ptrS(r.meta.Leader))
		}
	}
	if dg, err := b.adm.DescribeGroups(ctx, "sonde-a"); err == nil {
		for _, g := range dg {
			for _, mm := range g.Members {
				fact(t, "DescribeGroups member %s: client_id=%q client_host=%q", mm.MemberID, mm.ClientID, mm.ClientHost)
			}
		}
	}

	// B. the coordinator, and the partition of __consumer_offsets that the name designates.
	leaders := b.offsetsLeaders()
	for _, g := range []string{"sonde-a", "sonde-c", "sonde-d1", "sonde-d2", "sonde-d3"} {
		part := javaAbsHash(g) % probeOffsetsParts
		coord := b.coordinatorOf(g)
		seen := map[int32]bool{}
		for _, r := range st.of(g) {
			seen[r.part] = true
		}
		fact(t, "coordinator of %s: FindCoordinator=%d, leader of partition abs(hash)%%%d=%d is %d, partitions where the stream saw its records %v: match=%v",
			g, coord, probeOffsetsParts, part, leaders[part], probeKeys(seen), coord == leaders[part])
	}

	// C. a group of the consumer protocol.
	cl, err := kgo.NewClient(kgo.SeedBrokers(offsPlain...), kgo.ClientID("sonde-c-1"), kgo.ConsumerGroup("sonde-c"), kgo.ConsumeTopics("sonde-t"), kgo.ServerSideBalancer(), kgo.Rack("rack-x"))
	if err == nil {
		t.Cleanup(cl.Close)
		go func() {
			for ctx.Err() == nil {
				if cl.PollFetches(ctx).IsClientClosed() {
					return
				}
			}
		}()
		time.Sleep(10 * time.Second)
		req := kmsg.NewPtrConsumerGroupDescribeRequest()
		req.Groups = []string{"sonde-c"}
		resp, err := req.RequestWith(ctx, b.prod)
		if err != nil || len(resp.Groups) == 0 {
			fact(t, "ConsumerGroupDescribe sonde-c: err=%v (consumer protocol not served by this image?)", err)
		} else {
			g := resp.Groups[0]
			fact(t, "ConsumerGroupDescribe sonde-c: error_code=%d state=%s members=%d", g.ErrorCode, g.State, len(g.Members))
			for _, mm := range g.Members {
				fact(t, "consumer-protocol member %s: client_id=%s client_host=%s rack=%s instance=%v assigned=%v (no leader field in the response)", mm.MemberID, mm.ClientID, mm.ClientHost, ptrS(mm.RackID), mm.InstanceID, mm.Assignment.TopicPartitions)
			}
		}
		for _, r := range st.of("sonde-c") {
			fact(t, "sonde-c stream record: key version %d, null=%v, metaOK=%v", r.ver, r.null, r.metaOK)
		}
		if out, err := exec.Command("docker", "exec", "kc-offsets-n1", "/opt/kafka/bin/kafka-configs.sh", "--bootstrap-server", "kc-offsets-n1:9092",
			"--describe", "--entity-type", "groups", "--entity-name", "sonde-c", "--all").CombinedOutput(); err != nil {
			fact(t, "group configs of sonde-c: %v: %s", err, firstLine(string(out)))
		} else {
			for _, l := range strings.Split(string(out), "\n") {
				if strings.Contains(l, "session.timeout") || strings.Contains(l, "heartbeat.interval") {
					fact(t, "group config of sonde-c: %s", strings.TrimSpace(l))
				}
			}
		}
	}

	// D. the empty values: OffsetDelete, DeleteGroups, expiry.
	for _, g := range []string{"sonde-d1", "sonde-d2", "sonde-d3"} {
		if err := b.commitAdmin(g, "sonde-t", 4, 5); err != nil {
			t.Fatalf("commit %s: %v", g, err)
		}
	}
	if _, err := b.adm.DeleteOffsets(ctx, "sonde-d1", kadm.TopicsSet{"sonde-t": {0: {}, 1: {}}}); err != nil {
		fact(t, "DeleteOffsets sonde-d1: %v", err)
	}
	if _, err := b.adm.DeleteGroups(ctx, "sonde-d2"); err != nil {
		fact(t, "DeleteGroups sonde-d2: %v", err)
	}
	time.Sleep(5 * time.Second)
	dump := func(g string) {
		for _, r := range st.of(g) {
			fact(t, "%s: partition %d key v%d topic=%q p=%d null=%v", g, r.part, r.ver, r.topic, r.p, r.null)
		}
	}
	dump("sonde-d1")
	dump("sonde-d2")
	// expiry: wait for the retention of one minute (a check every 5 s) after the last commit
	t0 := time.Now()
	for time.Since(t0) < 150*time.Second {
		n := 0
		for _, r := range st.of("sonde-d3") {
			if r.null && r.ver <= 1 {
				n++
			}
		}
		if n > 0 {
			fact(t, "sonde-d3: %d null offset values after %s (retention 1 min)", n, time.Since(t0).Round(time.Second))
			break
		}
		time.Sleep(2 * time.Second)
	}
	dump("sonde-d3")
}

func ptrS(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}

func probeKeys(m map[int32]bool) []int32 {
	var out []int32
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func firstLine(s string) string { return strings.SplitN(strings.TrimSpace(s), "\n", 2)[0] }

var _ = fmt.Sprint
