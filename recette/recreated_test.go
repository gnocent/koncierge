//go:build bench

package recette

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// A topic deleted and made again while a consumer stays connected (item C0 of the v19, the base of the
// test of C8), on a real Kafka, on the bench banc-consoles/offsets (recette/pass-recreated.sh plays 3.9.2
// and 4.4.0). One Koncierge collects two clusters of the bench: main (with the stream of
// __consumer_offsets) and caps (consumer_offsets: false, the captures alone).
//
// Each variant of the member runs side by side, on a topic and groups of its own:
//   - franz-classic: a member of franz-go (the client of the tests of stuck_test.go, here with its own
//     commits and its own account of the errors), classic protocol;
//   - franz-consumer: the same on the consumer protocol of KIP-848 (4.x only);
//   - java-classic, java-consumer: kafka-console-consumer.sh of the image, a client of Java that commits
//     by itself every 5 s (a container kc-offsets-c-..., which the pass removes).
//
// The scenario: the topic T (3 partitions) is written to at 20 msg/s, the group g1 has one member that
// reads and commits; T is deleted, made again (same name, same number of partitions, another identifier),
// and the writing goes on. The test READS what happens, every 12 s for 7 minutes and a half (the grace of
// 5 minutes is in it), and logs it as "fact:" lines at the marks (before, after, 2 min, 6 min, end) and as
// "sample:" lines at every reading. A group g2 that joins T 30 s after the recreation and commits normally
// is the witness of a group that has just joined. What is read:
//   - Kafka (the truth): DescribeGroups, and ConsumerGroupDescribe for the consumer protocol (state, members,
//     what each member is assigned, with the identifier of the topic in it); OffsetFetch (the positions of
//     the group); the ends of the log of T; what the member itself says (errors of commit, rebalances);
//   - Koncierge, on both clusters: the page of the group (verdict, state, members, assignments), the
//     reading of T by the group (holders, position of each partition, health), the problems that name the
//     group, and on main the last commits that the stream saw.
//
// What is asserted (item C8, criterion 9), by the problems that Koncierge serves for the cluster
// (/issues, the kind group_no_position), on both clusters:
//   - the topic was made again with another identifier, and the member was still in its group just after;
//   - before the recreation, and until the grace of 5 minutes (counted from the deletion, the first moment
//     that a group can be without a position: the product counts it from its first reading of the pair, and
//     never tells sooner than it saw) none names g1 or g2;
//   - franz-go (classic, and consumer on 4.x): the problem is raised for g1 after the grace and before
//     recGrace + recRaiseMargin counted from the recreation, and names g1 and the topic; the remedy that the
//     help text gives is then played: the member is stopped, a new member of the same group is started, its
//     positions come back on the topic and the problem falls within recDropBound and stays down;
//   - java (the console consumer, classic and consumer): never signalled, as they take over by themselves
//     (auto.offset.reset=earliest): that is the limit, the test fixes it;
//   - the witness g2, that joins 30 s after the recreation and commits: never signalled.

const (
	recParts   = 3
	recRate    = 20 // msg/s written to T
	recEvery   = 12 * time.Second
	recObserve = 7*time.Minute + 30*time.Second // from the recreation, over the grace of 5 minutes
	recG2After = 30 * time.Second

	// recKind is the problem of C4; recGrace is its grace (collector.noPositionGrace). recRaiseMargin is what
	// the test allows past the grace for the problem to show: the pair is seen at the first offsets reading after
	// the commits are gone (a cycle of 2 s here), the problem comes out of the next topology reading (2 s) and
	// the test reads the problems every 2 s; 60 s is thirty times that, for the slow cores of the machine.
	// recDropBound is the same for the problem to fall after the new member of the group was started: it has
	// to join (a few seconds), read from the beginning and commit (every 5 s), and be read twice.
	recKind        = "group_no_position"
	recGrace       = 5 * time.Minute
	recRaiseMargin = 60 * time.Second
	recDropBound   = 90 * time.Second
)

// recVariant is one way for the member of g1 to be.
type recVariant struct {
	name  string
	short string
	java  bool
	// consumer is the protocol of KIP-848 (group.protocol=consumer), classic otherwise.
	consumer bool
}

func (v recVariant) topic() string { return "rec-" + v.short + "-t" }
func (v recVariant) g1() string    { return "rec-" + v.short + "-g1" }
func (v recVariant) g2() string    { return "rec-" + v.short + "-g2" }

func recVariants(image string) []recVariant {
	vs := []recVariant{{name: "franz-classic", short: "fc"}, {name: "java-classic", short: "jc", java: true}}
	if strings.Contains(image, ":4.") {
		vs = append(vs, recVariant{name: "franz-consumer", short: "fk", consumer: true}, recVariant{name: "java-consumer", short: "jk", java: true, consumer: true})
	}
	return vs
}

// --- small formats -----------------------------------------------------------------------------------

func recShort(id string) string {
	if len(id) > 6 {
		return id[len(id)-6:]
	}
	return id
}

func recInt(p *int64) string {
	if p == nil {
		return "-"
	}
	return fmt.Sprint(*p)
}

func recList[T any](xs []T) string {
	s := make([]string, len(xs))
	for i, x := range xs {
		s[i] = fmt.Sprint(x)
	}
	return "[" + strings.Join(s, ",") + "]"
}

func recErrText(err error) string {
	var ke *kerr.Error
	if errors.As(err, &ke) {
		return fmt.Sprintf("%s (%d)", ke.Message, ke.Code)
	}
	s := err.Error()
	if len(s) > 100 {
		s = s[:100]
	}
	return s
}

func recCounts(m map[string]int) string {
	if len(m) == 0 {
		return "none"
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s x%d", k, m[k])
	}
	return strings.Join(parts, "; ")
}

// --- the writer --------------------------------------------------------------------------------------

// recWriter writes perSec records a second to a topic, round-robin over its partitions, until the test
// ends; it can be paused (the topic is not there). Its producer is made again by renew after the
// recreation: a producer of franz-go that holds the identifier of the old topic goes on being refused
// with UNKNOWN_TOPIC_ID, and the writing of the test is not what the test observes.
type recWriter struct {
	paused     atomic.Bool
	cl         atomic.Pointer[kgo.Client]
	ok, failed atomic.Int64
	mu         sync.Mutex
	errs       map[string]int
}

func recProducer() (*kgo.Client, error) {
	return kgo.NewClient(kgo.SeedBrokers(offsPlain...), kgo.ClientID("recette-rec-writer"), kgo.RecordPartitioner(kgo.ManualPartitioner()), kgo.DisableIdempotentWrite())
}

func (w *recWriter) renew() error {
	cl, err := recProducer()
	if err != nil {
		return err
	}
	if old := w.cl.Swap(cl); old != nil {
		old.Close()
	}
	return nil
}

func (b *offsBench) recWriteStart(topic string, perSec int) *recWriter {
	w := &recWriter{errs: map[string]int{}}
	if err := w.renew(); err != nil {
		b.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	b.t.Cleanup(func() {
		cancel()
		w.cl.Load().Close()
	})
	go func() {
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		i := 0
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			if w.paused.Load() {
				continue
			}
			for k := 0; k < perSec/10; k++ {
				w.cl.Load().Produce(ctx, &kgo.Record{Topic: topic, Partition: int32(i % recParts), Value: []byte("x")}, func(_ *kgo.Record, err error) {
					if err == nil {
						w.ok.Add(1)
						return
					}
					w.failed.Add(1)
					w.mu.Lock()
					w.errs[recErrText(err)]++
					w.mu.Unlock()
				})
				i++
			}
		}
	}()
	return w
}

func (w *recWriter) status() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return fmt.Sprintf("writer ok=%d failed=%d errs=%s", w.ok.Load(), w.failed.Load(), recCounts(w.errs))
}

// --- the members ---------------------------------------------------------------------------------------

// recMember is a consumer of the test.
type recMember interface {
	// status is what the consumer itself says, as one line.
	status() string
	// drain gives the events it logged since the last call (rebalances, errors).
	drain() []string
	alive() bool
	stop()
}

// recFranz is a member of franz-go that commits by itself every commitEvery, what it read, and keeps the
// account of what goes wrong: the errors of its commits and of its fetches, its rebalances.
type recFranz struct {
	cl     *kgo.Client
	cancel context.CancelFunc
	done   chan struct{}
	once   sync.Once

	mu         sync.Mutex
	errs       map[string]int
	events     []string
	assigned   map[int32]bool
	ok, failed int
	read       int64
	next       map[int32]int64
}

func (b *offsBench) recFranzStart(group, topic string, consumerProtocol bool, commitEvery time.Duration) *recFranz {
	b.t.Helper()
	m := &recFranz{errs: map[string]int{}, assigned: map[int32]bool{}, next: map[int32]int64{}, done: make(chan struct{})}
	note := func(what string, parts map[string][]int32) {
		m.mu.Lock()
		defer m.mu.Unlock()
		for _, p := range parts[topic] {
			switch what {
			case "assigned":
				m.assigned[p] = true
			default:
				delete(m.assigned, p)
			}
		}
		m.events = append(m.events, fmt.Sprintf("%s %v", what, parts[topic]))
	}
	opts := []kgo.Opt{kgo.SeedBrokers(offsPlain...), kgo.ClientID("recette-" + group), kgo.ConsumerGroup(group), kgo.ConsumeTopics(topic),
		kgo.Balancers(kgo.RangeBalancer()), kgo.DisableAutoCommit(), kgo.HeartbeatInterval(time.Second), kgo.FetchMaxWait(500 * time.Millisecond),
		kgo.OnPartitionsAssigned(func(_ context.Context, _ *kgo.Client, a map[string][]int32) { note("assigned", a) }),
		kgo.OnPartitionsRevoked(func(_ context.Context, _ *kgo.Client, a map[string][]int32) { note("revoked", a) }),
		kgo.OnPartitionsLost(func(_ context.Context, _ *kgo.Client, a map[string][]int32) { note("lost", a) })}
	if consumerProtocol {
		opts = append(opts, kgo.ServerSideBalancer())
	}
	cl, err := kgo.NewClient(opts...)
	if err != nil {
		b.t.Fatal(err)
	}
	m.cl = cl
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	b.t.Cleanup(m.stop)
	fail := func(what string, err error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if _, seen := m.errs[what+": "+recErrText(err)]; !seen {
			m.events = append(m.events, "first "+what+" error: "+recErrText(err))
		}
		m.errs[what+": "+recErrText(err)]++
	}
	go func() {
		defer close(m.done)
		lastCommit := time.Now()
		for ctx.Err() == nil {
			pctx, pc := context.WithTimeout(ctx, time.Second)
			f := cl.PollRecords(pctx, 1000)
			pc()
			if f.IsClientClosed() {
				m.mu.Lock()
				m.events = append(m.events, "the client is closed")
				m.mu.Unlock()
				return
			}
			for _, fe := range f.Errors() {
				if errors.Is(fe.Err, context.DeadlineExceeded) || errors.Is(fe.Err, context.Canceled) {
					continue
				}
				fail("fetch", fe.Err)
			}
			m.mu.Lock()
			f.EachRecord(func(r *kgo.Record) {
				m.next[r.Partition] = r.Offset + 1
				m.read++
			})
			var offs map[int32]kgo.EpochOffset
			if time.Since(lastCommit) >= commitEvery && len(m.next) > 0 {
				offs = map[int32]kgo.EpochOffset{}
				for p, o := range m.next {
					offs[p] = kgo.EpochOffset{Epoch: -1, Offset: o}
				}
			}
			m.mu.Unlock()
			if offs == nil {
				continue
			}
			lastCommit = time.Now()
			cctx, cc := context.WithTimeout(ctx, 10*time.Second)
			var failed error
			cl.CommitOffsetsSync(cctx, map[string]map[int32]kgo.EpochOffset{topic: offs}, func(_ *kgo.Client, _ *kmsg.OffsetCommitRequest, resp *kmsg.OffsetCommitResponse, err error) {
				failed = err
				if err != nil {
					return
				}
				for _, t := range resp.Topics {
					for _, p := range t.Partitions {
						if e := kerr.ErrorForCode(p.ErrorCode); e != nil && failed == nil {
							failed = e
						}
					}
				}
			})
			cc()
			if failed != nil {
				if ctx.Err() == nil {
					fail("commit", failed)
					m.mu.Lock()
					m.failed++
					m.mu.Unlock()
				}
				continue
			}
			m.mu.Lock()
			m.ok++
			m.mu.Unlock()
		}
	}()
	return m
}

func (m *recFranz) status() string {
	member, gen := m.cl.GroupMetadata()
	m.mu.Lock()
	defer m.mu.Unlock()
	var asg []int32
	for p := range m.assigned {
		asg = append(asg, p)
	}
	slices.Sort(asg)
	var pos []string
	for _, p := range slices.Sorted(mapKeys(m.next)) {
		pos = append(pos, fmt.Sprintf("p%d=%d", p, m.next[p]))
	}
	return fmt.Sprintf("member %s gen=%d own-assignment=%s read=%d next=%s commits ok=%d failed=%d errs: %s", recShort(member), gen, recList(asg), m.read, strings.Join(pos, ","), m.ok, m.failed, recCounts(m.errs))
}

func (m *recFranz) drain() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.events
	m.events = nil
	return out
}

func (m *recFranz) alive() bool {
	select {
	case <-m.done:
		return false
	default:
		return true
	}
}

func (m *recFranz) stop() {
	m.once.Do(func() {
		m.cancel()
		<-m.done
		m.cl.Close()
	})
}

// recJava is kafka-console-consumer.sh of the image, in a container of the bench: a client of Java, that
// commits every 5 s what it consumed. What it says is what its log holds (WARN and above).
type recJava struct {
	name string
	seen int
	dups map[string]int
}

func (b *offsBench) recJavaStart(name, group, topic string, consumerProtocol bool) *recJava {
	b.t.Helper()
	cname := "kc-offsets-c-" + name
	args := []string{"run", "-d", "--pull", "never", "--name", cname, "--network", "kc-offsets_default", "-m", "400m", "-e", "KAFKA_HEAP_OPTS=-Xmx128m",
		b.image, "/opt/kafka/bin/kafka-console-consumer.sh", "--bootstrap-server", "kc-offsets-n1:9092", "--topic", topic, "--group", group, "--from-beginning",
		"--property", "print.value=false", "--consumer-property", "client.id=" + name, "--consumer-property", "auto.commit.interval.ms=5000"}
	if strings.Contains(b.image, ":4.") {
		proto := "classic"
		if consumerProtocol {
			proto = "consumer"
		}
		args = append(args, "--consumer-property", "group.protocol="+proto)
	}
	if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
		b.t.Fatalf("java consumer %s: %v\n%s", name, err, out)
	}
	j := &recJava{name: cname, dups: map[string]int{}}
	b.t.Cleanup(j.stop)
	return j
}

func (j *recJava) running() (string, bool) {
	out, err := exec.Command("docker", "inspect", "-f", "{{.State.Status}} exit={{.State.ExitCode}}", j.name).CombinedOutput()
	s := strings.TrimSpace(string(out))
	if err != nil {
		return "gone", false
	}
	return s, strings.HasPrefix(s, "running")
}

func (j *recJava) status() string {
	s, _ := j.running()
	return fmt.Sprintf("java container %s; distinct messages of its log so far: %d", s, len(j.dups))
}

// recJavaNorm gives a line of the log of Java without its date and its numbers, to count the same line once.
func recJavaNorm(line string) string {
	if i := strings.Index(line, "] "); strings.HasPrefix(line, "[") && i > 0 {
		line = line[i+2:]
	}
	var sb strings.Builder
	digits := false
	for _, r := range line {
		if r >= '0' && r <= '9' {
			if !digits {
				sb.WriteByte('#')
			}
			digits = true
			continue
		}
		digits = false
		sb.WriteRune(r)
	}
	return sb.String()
}

func (j *recJava) drain() []string {
	out, _ := exec.Command("docker", "logs", j.name).CombinedOutput()
	lines := strings.Split(string(out), "\n")
	var events []string
	for _, l := range lines[min(j.seen, len(lines)):] {
		if !strings.HasPrefix(l, "[20") && !strings.Contains(l, "Exception") {
			continue
		}
		k := recJavaNorm(l)
		if j.dups[k]++; j.dups[k] == 1 {
			if len(l) > 400 {
				l = l[:400]
			}
			events = append(events, "log: "+l)
		}
	}
	j.seen = len(lines)
	return events
}

func (j *recJava) alive() bool { _, ok := j.running(); return ok }

func (j *recJava) stop() { exec.Command("docker", "rm", "-f", j.name).Run() }

// --- what Kafka says -----------------------------------------------------------------------------------

// recKafka is one reading of Kafka about a group and a topic.
type recKafka struct {
	line    string
	state   string
	members int
	// commits is what OffsetFetch gives on the topic, by partition; ends the ends of the log.
	commits map[int32]int64
	ends    []int64
	topicID string
}

func (b *offsBench) recTopicID(topic string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ts, err := b.adm.ListTopics(ctx, topic)
	if err != nil || ts[topic].Err != nil {
		return "none"
	}
	return ts[topic].ID.String()
}

func (b *offsBench) recKafka(group, topic string, consumer bool) recKafka {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	k := recKafka{commits: map[int32]int64{}, topicID: b.recTopicID(topic)}
	var parts []string

	// DescribeGroups: the state and the members as the classic API gives them.
	dreq := kmsg.NewPtrDescribeGroupsRequest()
	dreq.Groups = []string{group}
	if resp, err := dreq.RequestWith(ctx, b.prod); err != nil {
		parts = append(parts, "DescribeGroups error "+recErrText(err))
	} else if len(resp.Groups) == 1 {
		g := resp.Groups[0]
		if e := kerr.ErrorForCode(g.ErrorCode); e != nil {
			parts = append(parts, "DescribeGroups "+recErrText(e))
		} else {
			k.state, k.members = g.State, len(g.Members)
			var ms []string
			for _, m := range g.Members {
				asg := "?"
				if a := kmsg.NewConsumerMemberAssignment(); g.ProtocolType == "consumer" && a.ReadFrom(m.MemberAssignment) == nil {
					asg = "none"
					others := 0
					for _, tp := range a.Topics {
						if tp.Topic == topic {
							asg = recList(tp.Partitions)
						} else {
							others++
						}
					}
					if others > 0 {
						asg += fmt.Sprintf("+%d other topics", others)
					}
				}
				ms = append(ms, fmt.Sprintf("%s(%s):%s", recShort(m.MemberID), m.ClientID, asg))
			}
			parts = append(parts, fmt.Sprintf("DescribeGroups state=%s type=%q protocol=%q members=%d %s", g.State, g.ProtocolType, g.Protocol, len(g.Members), strings.Join(ms, " ")))
		}
	}
	// ConsumerGroupDescribe: the members of the consumer protocol, with the identifier of the topic in
	// what they are assigned, and what the coordinator wants them to hold (the target).
	if consumer {
		creq := kmsg.NewPtrConsumerGroupDescribeRequest()
		creq.Groups = []string{group}
		if resp, err := creq.RequestWith(ctx, b.prod); err != nil {
			parts = append(parts, "ConsumerGroupDescribe error "+recErrText(err))
		} else if len(resp.Groups) == 1 {
			g := resp.Groups[0]
			if e := kerr.ErrorForCode(g.ErrorCode); e != nil {
				parts = append(parts, "ConsumerGroupDescribe "+recErrText(e))
			} else {
				k.state, k.members = g.State, len(g.Members)
				of := func(a kmsg.Assignment) string {
					for _, tp := range a.TopicPartitions {
						if tp.Topic == topic {
							return fmt.Sprintf("%s id=%s", recList(tp.Partitions), recShort(kadm.TopicID(tp.TopicID).String()))
						}
					}
					return "none"
				}
				var ms []string
				for _, m := range g.Members {
					ms = append(ms, fmt.Sprintf("%s(e%d assigned %s, target %s)", recShort(m.MemberID), m.MemberEpoch, of(m.Assignment), of(m.TargetAssignment)))
				}
				parts = append(parts, fmt.Sprintf("ConsumerGroupDescribe state=%s epoch=%d members=%d %s", g.State, g.Epoch, len(g.Members), strings.Join(ms, " ")))
			}
		}
	}
	// OffsetFetch: the positions of the group.
	if rs, err := b.adm.FetchOffsets(ctx, group); err != nil {
		parts = append(parts, "OffsetFetch error "+recErrText(err))
	} else {
		other := map[string]int{}
		rs.Each(func(o kadm.OffsetResponse) {
			switch {
			case o.Err != nil:
				parts = append(parts, fmt.Sprintf("OffsetFetch %s/%d: %s", o.Topic, o.Partition, recErrText(o.Err)))
			case o.Topic == topic:
				k.commits[o.Partition] = o.At
			default:
				other[o.Topic]++
			}
		})
		desc := "none"
		if len(k.commits) > 0 {
			var cs []string
			for _, p := range slices.Sorted(mapKeys(k.commits)) {
				cs = append(cs, fmt.Sprintf("p%d=%d", p, k.commits[p]))
			}
			desc = strings.Join(cs, ",")
		}
		if len(other) > 0 {
			desc += fmt.Sprintf(" (+ other topics %v)", other)
		}
		parts = append(parts, "commits on T: "+desc)
	}
	// The ends of the log of T.
	if ends, err := b.adm.ListEndOffsets(ctx, topic); err != nil {
		parts = append(parts, "ListEndOffsets error "+recErrText(err))
	} else {
		ends.Each(func(o kadm.ListedOffset) {
			if o.Err != nil {
				return
			}
			for int(o.Partition) >= len(k.ends) {
				k.ends = append(k.ends, -1)
			}
			k.ends[o.Partition] = o.Offset
		})
		parts = append(parts, "ends "+recList(k.ends))
		var beyond []string
		for _, p := range slices.Sorted(mapKeys(k.commits)) {
			if int(p) < len(k.ends) && k.commits[p] > k.ends[p] {
				beyond = append(beyond, fmt.Sprintf("p%d %d>%d", p, k.commits[p], k.ends[p]))
			}
		}
		if len(beyond) > 0 {
			parts = append(parts, "COMMIT BEYOND THE END: "+strings.Join(beyond, ","))
		}
	}
	parts = append(parts, "topic id "+recShort(k.topicID))
	k.line = strings.Join(parts, " | ")
	return k
}

// recPositions is how many partitions of the topic the group has a position on, for Kafka.
func (b *offsBench) recPositions(group, topic string) int {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	rs, err := b.adm.FetchOffsets(ctx, group)
	if err != nil {
		return 0
	}
	n := 0
	rs.Each(func(o kadm.OffsetResponse) {
		if o.Err == nil && o.Topic == topic {
			n++
		}
	})
	return n
}

// recIssueTopics gives the topics that the problem group_no_position of the cluster says of the group, and
// whether it names the group at all.
func recIssueTopics(c *client, cluster, group string) ([]string, bool) {
	var issues struct {
		Items []struct {
			Kind  string `json:"kind"`
			Items []struct {
				Name   string   `json:"name"`
				Topics []string `json:"topics"`
			} `json:"items"`
		} `json:"items"`
	}
	if c.get("/api/v1/clusters/"+cluster+"/issues", &issues) != 200 {
		return nil, false
	}
	for _, is := range issues.Items {
		if is.Kind != recKind {
			continue
		}
		for _, it := range is.Items {
			if it.Name == group {
				return it.Topics, true
			}
		}
	}
	return nil, false
}

// recUntil waits for cond until the deadline, and says whether it held.
func recUntil(deadline time.Time, cond func() bool) bool {
	for {
		if cond() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(time.Second)
	}
}

// --- what Koncierge says ---------------------------------------------------------------------------------

// recGroupPage is the page of a group, what the test reads of it.
type recGroupPage struct {
	Summary struct {
		Lag     *int64 `json:"lag"`
		Members int    `json:"members"`
		Verdict struct {
			Name   string `json:"name"`
			Proofs []struct {
				Code string `json:"code"`
			} `json:"proofs"`
		} `json:"verdict"`
		StalledTotal int `json:"stalled_total"`
	} `json:"summary"`
	Group struct {
		State   string `json:"state"`
		Members []struct {
			ID       string             `json:"id"`
			Assigned map[string][]int32 `json:"assigned"`
		} `json:"members"`
	} `json:"group"`
}

// recTopicPage is the reading of a topic by a group.
type recTopicPage struct {
	State   string `json:"state"`
	Members int    `json:"members"`
	Reading *struct {
		Health  string  `json:"health"`
		Rate    float64 `json:"rate"`
		Lag     int64   `json:"lag"`
		Growing bool    `json:"growing"`
		Lost    bool    `json:"lost"`
	} `json:"reading"`
	Positions []struct {
		Partition int32  `json:"partition"`
		Commit    *int64 `json:"commit"`
		End       *int64 `json:"end"`
		Lag       *int64 `json:"lag"`
	} `json:"positions"`
	Holders []struct {
		ID         string  `json:"id"`
		Partitions []int32 `json:"partitions"`
	} `json:"holders"`
}

// recKoncierge is what the API of Koncierge says of a group on a cluster, as one line.
func (r *recRun) recKoncierge(c *client, cluster, group, topic string) string {
	var pg recGroupPage
	var tp recTopicPage
	st1 := c.get("/api/v1/clusters/"+cluster+"/groups/"+group, &pg)
	st2 := c.get("/api/v1/clusters/"+cluster+"/groups/"+group+"/topics/"+topic, &tp)
	if st1 != 200 {
		return fmt.Sprintf("group page: HTTP %d", st1)
	}
	codes := []string{}
	for _, p := range pg.Summary.Verdict.Proofs {
		codes = append(codes, p.Code)
	}
	var asg []string
	for _, m := range pg.Group.Members {
		asg = append(asg, fmt.Sprintf("%s:%s", recShort(m.ID), recList(m.Assigned[topic])))
	}
	obs, _ := r.w.latest(cluster, group)
	line := fmt.Sprintf("verdict=%s%s state=%s members=%d lag=%s stalled=%d assigned T=%v | issues naming it=%v", pg.Summary.Verdict.Name, recList(codes), pg.Group.State, pg.Summary.Members,
		recInt(pg.Summary.Lag), pg.Summary.StalledTotal, asg, obs.issues)
	if st2 != 200 {
		return line + fmt.Sprintf(" | reading of T: HTTP %d", st2)
	}
	var commits, ends, lags []string
	for _, p := range tp.Positions {
		commits = append(commits, recInt(p.Commit))
		ends = append(ends, recInt(p.End))
		lags = append(lags, recInt(p.Lag))
	}
	var holders []string
	for _, h := range tp.Holders {
		holders = append(holders, fmt.Sprintf("%s:%s", recShort(h.ID), recList(h.Partitions)))
	}
	health := "none"
	if tp.Reading != nil {
		health = fmt.Sprintf("%s lag=%d rate=%.1f growing=%v lost=%v", tp.Reading.Health, tp.Reading.Lag, tp.Reading.Rate, tp.Reading.Growing, tp.Reading.Lost)
	}
	line += fmt.Sprintf(" | reading of T: health=%s holders=%v positions commit=%s end=%s lag=%s", health, holders, recList(commits), recList(ends), recList(lags))
	if cluster == "main" {
		gc, st := offsCommits(c, cluster, group, 100)
		if st == 200 {
			n := 0
			var newest int64
			for _, p := range gc.Partitions {
				if p.Topic == topic {
					n++
					newest = max(newest, p.At)
				}
			}
			age := "never"
			if newest > 0 {
				age = time.Since(time.UnixMilli(newest)).Round(time.Second).String() + " ago"
			}
			line += fmt.Sprintf(" | stream %s: %d partitions of T with a commit seen, newest %s, commits since the stream began %d", gc.Stream, n, age, gc.CommitsTotal)
		}
	}
	return line
}

// --- the run ---------------------------------------------------------------------------------------------

type recRun struct {
	b     *offsBench
	c     *client
	w     *stkWatcher
	start time.Time
}

func TestRecreatedTopicOnARealKafka(t *testing.T) {
	b := offsUp(t)
	variants := recVariants(b.image)
	for _, v := range variants {
		b.topic(v.topic(), recParts)
		b.produce(v.topic(), 30, recParts)
	}
	// The internal topic is made by the first commit, and the stream of main reads it from there.
	if err := b.commitAdmin("rec-boot", variants[0].topic(), recParts, 1); err != nil {
		t.Fatal(err)
	}
	s := offsKoncierge(t, offsCluster("main", offsPlain, offsFast, asgActions), offsCluster("caps", offsPlain, offsFastNoStream, asgActions))
	c := s.client()
	for _, id := range stkClusters {
		waitFor(t, "the first reading of "+id, 90*time.Second, func() bool {
			var sum struct{ Counts struct{ Brokers int } }
			return c.get("/api/v1/clusters/"+id+"/summary", &sum) == 200
		})
	}
	offsLive(t, c, "main")
	r := &recRun{b: b, c: c, w: stkWatch(t, s), start: time.Now()}
	t.Logf("fact: image %s, variants %d", b.image, len(variants))

	t.Run("variants", func(t *testing.T) {
		for _, v := range variants {
			t.Run(v.name, func(t *testing.T) {
				t.Parallel()
				r.play(t, v)
			})
		}
	})
}

// member starts a consumer of the variant for a group.
func (r *recRun) member(b *offsBench, v recVariant, group string, java bool) recMember {
	if java {
		return b.recJavaStart(v.short+"-"+group[len(group)-2:], group, v.topic(), v.consumer)
	}
	return b.recFranzStart(group, v.topic(), v.consumer, 5*time.Second)
}

func (r *recRun) play(t *testing.T, v recVariant) {
	b, c := r.b.as(t), r.c.as(t)
	topic, g1, g2 := v.topic(), v.g1(), v.g2()
	w := b.recWriteStart(topic, recRate)
	m1 := r.member(b, v, g1, v.java)

	var t0 time.Time
	label := func() string {
		if t0.IsZero() {
			return fmt.Sprintf("[%s before]", v.name)
		}
		return fmt.Sprintf("[%s +%ds]", v.name, int(time.Since(t0).Seconds()))
	}
	// show logs one reading of a group: at the marks as a fact, always as a sample.
	show := func(mark bool, which string, group string, m recMember) recKafka {
		k := b.recKafka(group, topic, v.consumer)
		lines := []string{
			fmt.Sprintf("%s %s kafka: %s", label(), which, k.line),
			fmt.Sprintf("%s %s consumer: %s", label(), which, m.status()),
			fmt.Sprintf("%s %s koncierge main: %s", label(), which, r.recKoncierge(c, "main", group, topic)),
			fmt.Sprintf("%s %s koncierge caps: %s", label(), which, r.recKoncierge(c, "caps", group, topic)),
		}
		for _, l := range lines {
			if mark {
				t.Logf("fact: %s", l)
			} else {
				t.Logf("sample: %s", l)
			}
		}
		for _, e := range m.drain() {
			t.Logf("sample: %s %s consumer event: %s", label(), which, e)
		}
		return k
	}

	// Before: g1 reads, commits, and Koncierge shows it so.
	waitDump(t, g1+" to have its positions in Kafka and on both clusters", 150*time.Second, func() bool {
		if k := b.recKafka(g1, topic, v.consumer); len(k.commits) < recParts || k.members < 1 {
			return false
		}
		for _, cluster := range stkClusters {
			var tp recTopicPage
			if c.get("/api/v1/clusters/"+cluster+"/groups/"+g1+"/topics/"+topic, &tp) != 200 {
				return false
			}
			for _, p := range tp.Positions {
				if p.Commit == nil {
					return false
				}
			}
			if len(tp.Positions) < recParts {
				return false
			}
		}
		return true
	}, func() {
		t.Logf("dump: kafka: %s", b.recKafka(g1, topic, v.consumer).line)
		t.Logf("dump: consumer: %s %v", m1.status(), m1.drain())
	})
	time.Sleep(10 * time.Second) // a few commits more, seen by both clusters
	before := show(true, "g1", g1, m1)
	t.Logf("fact: %s g1 %s", label(), w.status())

	// The topic is deleted and made again, the writing stops for that time and goes on.
	w.paused.Store(true)
	time.Sleep(2 * time.Second)
	deleted := time.Now()
	oldID := b.recTopicID(topic)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if rs, err := b.adm.DeleteTopics(ctx, topic); err != nil {
		t.Fatalf("delete %s: %v", topic, err)
	} else if err := rs.Error(); err != nil {
		t.Fatalf("delete %s: %v", topic, err)
	}
	waitFor(t, topic+" to be gone", 60*time.Second, func() bool { return b.recTopicID(topic) == "none" })
	var newID string
	waitFor(t, topic+" to be made again", 60*time.Second, func() bool {
		rs, err := b.adm.CreateTopic(ctx, recParts, 3, nil, topic)
		if err != nil || rs.Err != nil {
			return false
		}
		newID = rs.ID.String()
		return true
	})
	t0 = time.Now()
	if err := w.renew(); err != nil {
		t.Fatal(err)
	}
	w.paused.Store(false)
	waitDump(t, topic+" to be written to again", 60*time.Second, func() bool { return b.endsSum(topic) > 0 }, func() {
		t.Logf("dump: %s; topic id %s; ends %v", w.status(), recShort(b.recTopicID(topic)), b.recKafka(g1, topic, v.consumer).ends)
	})
	t.Logf("fact: %s the topic %s was deleted at %s and made again %s later (the writing resumed %s later): identifier %s then %s; the log of the old one ended at %v",
		label(), topic, deleted.Format("15:04:05"), t0.Sub(deleted).Round(100*time.Millisecond), time.Since(t0).Round(100*time.Millisecond), recShort(oldID), recShort(newID), before.ends)
	if oldID == newID || newID == "" {
		t.Fatalf("the topic was made again with the same identifier %q", newID)
	}

	var m2 recMember
	started2 := false
	marks := []time.Duration{0, 2 * time.Minute, 6 * time.Minute}
	markNames := []string{"after", "2 min", "6 min"}
	nextMark := 0
	firstIssue := map[string]bool{}
	left := false
	for first := true; ; first = false {
		el := time.Since(t0)
		if !started2 && el >= recG2After {
			m2 = r.member(b, v, g2, false)
			started2 = true
			t.Logf("fact: %s g2 joins %s (franz-go, %s protocol)", label(), topic, map[bool]string{true: "consumer", false: "classic"}[v.consumer])
		}
		mark := nextMark < len(marks) && el >= marks[nextMark]
		last := el >= recObserve
		if first {
			time.Sleep(3 * time.Second) // what the member and the coordinator do first
			mark = true
		}
		if mark || last {
			t.Logf("fact: %s mark %q", label(), map[bool]string{true: markNames[min(nextMark, len(markNames)-1)], false: "end"}[mark && !last])
		}
		k1 := show(mark || last, "g1", g1, m1)
		if started2 {
			show(mark || last, "g2", g2, m2)
		}
		t.Logf("sample: %s %s", label(), w.status())
		if first && k1.members < 1 {
			t.Errorf("%s no member in %s just after the topic was made again: the reading is meaningless", label(), g1)
		}
		if k1.members == 0 && !left {
			left = true
			t.Logf("fact: %s g1 has no member in Kafka any more (member alive on its side: %v)", label(), m1.alive())
		}
		for _, cluster := range stkClusters {
			for _, g := range []string{g1, g2} {
				if o, ok := r.w.latest(cluster, g); ok && len(o.issues) > 0 && !firstIssue[cluster+g] {
					firstIssue[cluster+g] = true
					t.Logf("fact: %s Koncierge names %s on %s in a problem for the first time: %v", label(), g, cluster, o.issues)
				}
			}
		}
		if mark {
			nextMark++
		}
		if last {
			break
		}
		time.Sleep(recEvery)
	}

	// --- What is asserted (C8): the problems that Koncierge serves, on both clusters. ---
	raisedEverywhere := true
	for _, cluster := range stkClusters {
		if _, ok := r.w.first(cluster, g1, time.Time{}, func(o stkObs) bool { return o.at.Before(deleted) }); !ok {
			t.Errorf("%s the test saw %s on %s before the deletion: nothing is asserted about the time before", label(), g1, cluster)
		}
		if _, ok := r.w.first(cluster, g2, time.Time{}, func(stkObs) bool { return true }); !ok {
			t.Errorf("%s the test never saw the witness %s on %s", label(), g2, cluster)
		}
		if o, ok := r.w.first(cluster, g2, time.Time{}, func(o stkObs) bool { return o.has(recKind) }); ok {
			t.Errorf("%s the witness %s, that joined after the recreation and commits, was named by %s on %s at +%ds: %v", label(), g2, recKind, cluster, int(o.at.Sub(t0).Seconds()), o)
		} else {
			t.Logf("fact: %s the witness %s was never named by %s on %s", v.name, g2, recKind, cluster)
		}
		o, raised := r.w.first(cluster, g1, time.Time{}, func(o stkObs) bool { return o.has(recKind) })
		switch {
		case v.java && raised:
			t.Errorf("%s the Java consumer's group %s was named by %s on %s at +%ds: %v", label(), g1, recKind, cluster, int(o.at.Sub(t0).Seconds()), o)
		case v.java:
			t.Logf("fact: %s the group %s of the Java consumer was never named by %s on %s (it takes over by itself: the limit)", v.name, g1, recKind, cluster)
		case !raised:
			raisedEverywhere = false
			t.Errorf("%s the problem %s was not raised for %s on %s in %s after the recreation (grace %s + margin %s)", label(), recKind, g1, cluster, time.Since(t0).Round(time.Second), recGrace, recRaiseMargin)
		default:
			if o.at.Before(deleted.Add(recGrace)) {
				t.Errorf("%s the problem %s was raised for %s on %s at +%ds, before the grace counted from the deletion (+%ds)", label(), recKind, g1, cluster, int(o.at.Sub(t0).Seconds()), int(deleted.Add(recGrace).Sub(t0).Seconds()))
			}
			if o.at.After(t0.Add(recGrace + recRaiseMargin)) {
				t.Errorf("%s the problem %s was raised for %s on %s at +%ds, after %s", label(), recKind, g1, cluster, int(o.at.Sub(t0).Seconds()), recGrace+recRaiseMargin)
			}
			topics, named := recIssueTopics(c, cluster, g1)
			if !named || !slices.Contains(topics, topic) {
				t.Errorf("%s the problem %s on %s does not name %s and %s (named: %v, topics %v)", label(), recKind, cluster, g1, topic, named, topics)
			}
			t.Logf("fact: %s problem %s raised for %s on %s %s after the recreation (%s after the deletion, grace %s), naming topics %v", v.name, recKind, g1, cluster,
				o.at.Sub(t0).Round(time.Second), o.at.Sub(deleted).Round(time.Second), recGrace, topics)
		}
	}

	// The remedy that the help text gives: restart the consumer (a member stopped, a new one of the group).
	var current recMember = m1
	if !v.java && raisedEverywhere {
		current = r.remedy(t, b, c, v, m1, t0)
	}

	// What the run found out, whole.
	for _, cluster := range stkClusters {
		for _, g := range []string{g1, g2} {
			t.Logf("fact: %s timeline of %s on %s: %s", v.name, g, cluster, r.w.timeline(cluster, g, t0))
		}
	}
	t.Logf("fact: %s g1 consumer at the end (alive %v): %s", v.name, current.alive(), current.status())
	t.Logf("fact: %s %s", v.name, w.status())
	if j, ok := current.(*recJava); ok {
		var keys []string
		for k, n := range j.dups {
			keys = append(keys, fmt.Sprintf("%s x%d", k, n))
		}
		sort.Strings(keys)
		for _, k := range keys {
			t.Logf("fact: %s java log, distinct line: %s", v.name, k)
		}
	}
	_ = before
}

// remedy plays what the help text says: the member of g1 is stopped, a new member of the group is started (a
// client that never knew the old topic). It asserts that its positions come back on the topic and that the
// problem falls on both clusters within recDropBound of the start, and stays down. It gives the new member.
func (r *recRun) remedy(t *testing.T, b *offsBench, c *client, v recVariant, m1 recMember, t0 time.Time) recMember {
	topic, g1 := v.topic(), v.g1()
	lbl := func() string { return fmt.Sprintf("[%s +%ds]", v.name, int(time.Since(t0).Seconds())) }
	tR := time.Now()
	m1.stop()
	stopped := time.Since(tR)
	m1b := r.member(b, v, g1, false)
	started := time.Since(tR)
	t.Logf("fact: %s remedy: the member of %s was stopped (took %s), a new member of the group started %s after the stop", lbl(), g1, stopped.Round(100*time.Millisecond), started.Round(100*time.Millisecond))

	var posAt time.Time
	if !recUntil(tR.Add(3*time.Minute), func() bool {
		if b.recPositions(g1, topic) >= recParts {
			posAt = time.Now()
			return true
		}
		return false
	}) {
		t.Errorf("%s remedy: the new member of %s has no position on all of %s in 3 minutes; kafka: %s; consumer: %s %v", lbl(), g1, topic, b.recKafka(g1, topic, v.consumer).line, m1b.status(), m1b.drain())
		return m1b
	}
	t.Logf("fact: %s remedy: positions of %s back on %s for all %d partitions %s after the restart", v.name, g1, topic, recParts, posAt.Sub(tR).Round(time.Second))

	dropped := map[string]time.Time{}
	for _, cluster := range stkClusters {
		// The problem as it stood while the group was empty or joining: the first reading without it after the stop.
		if o, ok := r.w.first(cluster, g1, tR, func(o stkObs) bool { return !o.has(recKind) }); ok {
			t.Logf("fact: %s remedy: first reading without the problem on %s %s after the restart (positions back at %s)", v.name, cluster, o.at.Sub(tR).Round(time.Second), posAt.Sub(tR).Round(time.Second))
		}
		var dropAt time.Time
		if !recUntil(tR.Add(3*time.Minute), func() bool {
			o, ok := r.w.first(cluster, g1, posAt, func(o stkObs) bool { return !o.has(recKind) })
			dropAt = o.at
			return ok
		}) {
			t.Errorf("%s remedy: the problem %s still names %s on %s 3 minutes after the restart, the positions being back since %s; kafka: %s | koncierge: %s | consumer: %s %v",
				lbl(), recKind, g1, cluster, posAt.Sub(tR).Round(time.Second), b.recKafka(g1, topic, v.consumer).line, r.recKoncierge(c, cluster, g1, topic), m1b.status(), m1b.drain())
			continue
		}
		dropped[cluster] = dropAt
		t.Logf("fact: %s remedy: problem %s for %s fell on %s %s after the restart (%s after the positions came back)", v.name, recKind, g1, cluster, dropAt.Sub(tR).Round(time.Second), dropAt.Sub(posAt).Round(time.Second))
		if dropAt.Sub(tR) > recDropBound {
			t.Errorf("%s remedy: the problem fell on %s %s after the restart, more than %s", lbl(), cluster, dropAt.Sub(tR).Round(time.Second), recDropBound)
		}
	}
	time.Sleep(20 * time.Second)
	for cluster, at := range dropped {
		if o, ok := r.w.first(cluster, g1, at, func(o stkObs) bool { return o.has(recKind) }); ok {
			t.Errorf("%s remedy: the problem %s names %s again on %s %s after it fell: %v", lbl(), recKind, g1, cluster, o.at.Sub(at).Round(time.Second), o)
		}
	}
	t.Logf("fact: %s remedy: the new member says: %s", v.name, m1b.status())
	return m1b
}
