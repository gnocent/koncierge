//go:build bench

package recette

import (
	"context"
	byteorder "encoding/binary"
	"fmt"
	"os/exec"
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
	"github.com/twmb/franz-go/pkg/sasl"
	"github.com/twmb/franz-go/pkg/sasl/plain"
	"github.com/twmb/franz-go/pkg/sasl/scram"
)

// Lot 2 of the v11, step 1b: the facts about the controllers of Kafka that the reader of the
// metadata log relies on, established on a real Kafka before the code is written (the bench of the
// step 1a, banc-consoles/meta, and its variants). A fact is an answer of Kafka, not an assertion on
// what Kafka should answer: the test fails only when a gesture cannot be done (the bench does not
// come up, an ACL is not put). Every answer is logged as a "fact: (n) ..." line, "not provoked: ..."
// when a fact could not be made to happen.
//
//  1. the rights given one by one to the account "reader": a Fetch of the log and DescribeQuorum on
//     the listener CONTROLLER, with no right, ClusterAction, Describe, both;
//  2. SCRAM-SHA-512 on the listener CONTROLLER (variant compose.scram.yaml);
//  3. the answer of a follower voter to a Fetch;
//  4. the high watermark and the errors the reader meets after the leader of the quorum is restarted,
//     killed and started again;
//  5. the batches of a log that grew by thousands of topics (codec, size, limits of a response);
//  6. a Fetch under the start of the log, once the start moved (variant compose.snapshots.yaml);
//  7. a Fetch at a position the log does not know: beyond its end, or naming an epoch it never had (what a
//     reader resumed from the position kept by a restart of Koncierge meets if the cluster was formatted again).
//
// The image is KC_KAFKA_IMAGE (apache/kafka:4.4.0 by default).

func factf(t *testing.T, n int, format string, args ...any) {
	t.Helper()
	t.Logf("fact: (%d) %s", n, fmt.Sprintf(format, args...))
}

// --- the means ------------------------------------------------------------------------

// factCtls are clients of the listeners CONTROLLER of the nodes 1 to 3, signed in with mech.
func factCtls(t *testing.T, mech sasl.Mechanism) []*kgo.Client {
	t.Helper()
	var out []*kgo.Client
	for _, addr := range metaCtl {
		cl, err := kgo.NewClient(kgo.SeedBrokers(addr), kgo.ClientID("recette-meta-facts"), kgo.SASL(mech))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(cl.Close)
		out = append(out, cl)
	}
	return out
}

func factBroker() sasl.Mechanism {
	return plain.Auth{User: "broker", Pass: "broker-banc"}.AsMechanism()
}

// factAdmin is an admin client of the plaintext listeners of the nodes 1 to 3 (a super user).
func factAdmin(t *testing.T) *kadm.Client {
	t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(metaPlain[:3]...), kgo.ClientID("recette-meta-facts-admin"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return kadm.NewClient(cl)
}

// factQuorum is DescribeQuorum, asked of the controllers until one gives a leader.
func (b *metaBench) factQuorum(ctls []*kgo.Client) metaQuorum {
	b.t.Helper()
	var q metaQuorum
	b.until("the quorum to have a leader", 60*time.Second, func() bool {
		var err error
		q, err = (&metaTail{ctls: ctls}).quorum(context.Background())
		return err == nil && q.leader > 0 && q.hw >= 0
	})
	return q
}

func factCall(cl *kgo.Client, req kmsg.Request) (kmsg.Response, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return cl.SeedBrokers()[0].Request(ctx, req)
}

// factFetch is a Fetch of the metadata log the way the reader sends it (ReplicaID -1, the version
// that franz-go and the controller agree on).
func factFetch(cl *kgo.Client, epoch, lastEpoch int32, off int64, wait, maxBytes int32) (*kmsg.FetchRequest, *kmsg.FetchResponse, error) {
	req := kmsg.NewPtrFetchRequest()
	req.ReplicaID = -1
	req.ReplicaState.ID = -1
	req.ReplicaState.Epoch = -1
	req.MaxWaitMillis = wait
	req.MinBytes = 1
	req.MaxBytes = maxBytes
	req.SessionID = 0
	req.SessionEpoch = -1
	rt := kmsg.NewFetchRequestTopic()
	rt.TopicID = metadataTopicID
	rp := kmsg.NewFetchRequestTopicPartition()
	rp.CurrentLeaderEpoch = epoch
	rp.FetchOffset = off
	rp.LastFetchedEpoch = lastEpoch
	rp.LogStartOffset = -1
	rp.PartitionMaxBytes = maxBytes
	rt.Partitions = append(rt.Partitions, rp)
	req.Topics = append(req.Topics, rt)
	resp, err := factCall(cl, req)
	if err != nil {
		return req, nil, err
	}
	return req, resp.(*kmsg.FetchResponse), nil
}

// factFetchAuto is factFetch, and takes the epoch that Kafka gives when the one guessed for the
// offset is not the right one (a diverging epoch).
func factFetchAuto(cl *kgo.Client, epoch int32, off int64, wait, maxBytes int32) (*kmsg.FetchRequest, *kmsg.FetchResponse, error) {
	lastEpoch := epoch
	for try := 0; ; try++ {
		req, resp, err := factFetch(cl, epoch, lastEpoch, off, wait, maxBytes)
		if err != nil || try == 2 {
			return req, resp, err
		}
		again := false
		for _, tp := range resp.Topics {
			for _, p := range tp.Partitions {
				if p.ErrorCode == 0 && p.DivergingEpoch.Epoch >= 0 && p.DivergingEpoch.Epoch != lastEpoch {
					lastEpoch, again = p.DivergingEpoch.Epoch, true
				}
			}
		}
		if !again {
			return req, resp, err
		}
	}
}

func factErr(code int16) string {
	if code == 0 {
		return "NONE"
	}
	if ke, ok := kerr.ErrorForCode(code).(*kerr.Error); ok {
		return fmt.Sprintf("%s(%d)", ke.Message, code)
	}
	return strconv.Itoa(int(code))
}

// factFetchLine says what a Fetch answer holds: the version, the level of each error, the high
// watermark, the start of the log, the current leader, the snapshot id, the endpoints of the nodes.
func factFetchLine(req *kmsg.FetchRequest, resp *kmsg.FetchResponse, err error) string {
	if err != nil {
		return "Fetch: no answer (" + shorten(err.Error(), 160) + ")"
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Fetch v%d: top-level %s", req.GetVersion(), factErr(resp.ErrorCode))
	for _, tp := range resp.Topics {
		for _, p := range tp.Partitions {
			fmt.Fprintf(&sb, "; partition %s, HW %d, log start %d, CurrentLeader %d@%d", factErr(p.ErrorCode), p.HighWatermark, p.LogStartOffset, p.CurrentLeader.LeaderID, p.CurrentLeader.LeaderEpoch)
			if p.SnapshotID.EndOffset >= 0 || p.SnapshotID.Epoch >= 0 {
				fmt.Fprintf(&sb, ", SnapshotID end %d epoch %d", p.SnapshotID.EndOffset, p.SnapshotID.Epoch)
			}
			if p.DivergingEpoch.Epoch >= 0 || p.DivergingEpoch.EndOffset >= 0 {
				fmt.Fprintf(&sb, ", DivergingEpoch %d end %d", p.DivergingEpoch.Epoch, p.DivergingEpoch.EndOffset)
			}
			fmt.Fprintf(&sb, ", %d bytes of batches", len(p.RecordBatches))
		}
	}
	if len(resp.Brokers) == 0 {
		sb.WriteString("; NodeEndpoints empty")
	}
	for _, br := range resp.Brokers {
		fmt.Fprintf(&sb, "; NodeEndpoint %d=%s:%d", br.NodeID, br.Host, br.Port)
	}
	return sb.String()
}

func shorten(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}

func factDescribeQuorum(cl *kgo.Client) (*kmsg.DescribeQuorumRequest, *kmsg.DescribeQuorumResponse, error) {
	req := kmsg.NewPtrDescribeQuorumRequest()
	rt := kmsg.NewDescribeQuorumRequestTopic()
	rt.Topic = "__cluster_metadata"
	rt.Partitions = append(rt.Partitions, kmsg.NewDescribeQuorumRequestTopicPartition())
	req.Topics = append(req.Topics, rt)
	resp, err := factCall(cl, req)
	if err != nil {
		return req, nil, err
	}
	return req, resp.(*kmsg.DescribeQuorumResponse), nil
}

func factQuorumLine(req *kmsg.DescribeQuorumRequest, resp *kmsg.DescribeQuorumResponse, err error) string {
	if err != nil {
		return "DescribeQuorum: no answer (" + shorten(err.Error(), 160) + ")"
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "DescribeQuorum v%d: top-level %s", req.GetVersion(), factErr(resp.ErrorCode))
	if resp.ErrorMessage != nil && *resp.ErrorMessage != "" {
		fmt.Fprintf(&sb, " (%s)", shorten(*resp.ErrorMessage, 100))
	}
	for _, tp := range resp.Topics {
		for _, p := range tp.Partitions {
			fmt.Fprintf(&sb, "; partition %s, leader %d@%d, HW %d, %d voters, %d observers", factErr(p.ErrorCode), p.LeaderID, p.LeaderEpoch, p.HighWatermark, len(p.CurrentVoters), len(p.Observers))
		}
	}
	return sb.String()
}

// factCodes is the part of a Fetch answer that does not move between two asks: what settles says
// that the rights are seen.
func factCodes(resp *kmsg.FetchResponse, err error) string {
	if err != nil {
		return "no answer"
	}
	s := factErr(resp.ErrorCode)
	for _, tp := range resp.Topics {
		for _, p := range tp.Partitions {
			s += "/" + factErr(p.ErrorCode)
		}
	}
	return s
}

func factQuorumCodes(resp *kmsg.DescribeQuorumResponse, err error) string {
	if err != nil {
		return "no answer"
	}
	s := factErr(resp.ErrorCode)
	for _, tp := range resp.Topics {
		for _, p := range tp.Partitions {
			s += "/" + factErr(p.ErrorCode)
		}
	}
	return s
}

// factSettle asks probe every 500 ms and returns its last answer once it is the same four times
// running, no sooner than minWait: a right put in the log reaches each controller after the one that
// wrote it.
func factSettle(t *testing.T, minWait time.Duration, probe func() string) string {
	t.Helper()
	start := time.Now()
	last, same := "", 0
	for time.Since(start) < 60*time.Second {
		got := probe()
		if got == last {
			same++
		} else {
			last, same = got, 1
		}
		if same >= 4 && time.Since(start) >= minWait {
			return last
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Logf("settle: the answers kept moving, the last one is %s", last)
	return last
}

// acl adds or removes a right on the cluster for the account, through the tools of Kafka.
func (b *metaBench) acl(add bool, account string, ops ...string) {
	b.t.Helper()
	for _, op := range ops {
		flag := "--add"
		if !add {
			flag = "--remove"
		}
		args := []string{"--cluster", flag, "--allow-principal", "User:" + account, "--operation", op}
		if !add {
			args = append(args, "--force")
		}
		b.tool("kafka-acls.sh", args...)
	}
}

// authLines counts the lines of the authorizer log of a node (0 when there is none).
func authLines(node int) int {
	out, err := exec.Command("docker", "exec", "kc-meta-n"+strconv.Itoa(node), "sh", "-c",
		`f=$(find / -name kafka-authorizer.log -not -path '/proc/*' 2>/dev/null | head -1); [ -n "$f" ] && wc -l < "$f" || echo 0`).Output()
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return n
}

// authSince is what the authorizer log of a node says of the account since the line since, the
// same lines grouped.
func authSince(node, since int, account string) string {
	script := `f=$(find / -name kafka-authorizer.log -not -path '/proc/*' 2>/dev/null | head -1); [ -n "$f" ] || { echo "no kafka-authorizer.log"; exit 0; }; ` +
		`tail -n +` + strconv.Itoa(since+1) + ` "$f" | grep 'User:` + account + `' | sed -E 's/^\[[^]]*\] //; s/ \([^)]*\)$//; s/from host = [^ ]*/from host = H/' | sort | uniq -c | cut -c1-330`
	out, err := exec.Command("docker", "exec", "kc-meta-n"+strconv.Itoa(node), "sh", "-c", script).CombinedOutput()
	if err != nil {
		return "error: " + err.Error()
	}
	s := strings.TrimSpace(string(out))
	if s == "" {
		return "no line"
	}
	return strings.ReplaceAll(s, "\n", " || ")
}

// --- the facts ------------------------------------------------------------------------

func TestMetaFacts(t *testing.T) {
	t.Run("bench", func(t *testing.T) {
		b := metaUp(t)
		admin := factCtls(t, factBroker())
		t.Run("fact1_rights", func(t *testing.T) { b.t = t; b.fact1(admin) })
		t.Run("fact3_follower", func(t *testing.T) { b.t = t; b.fact3(admin) })
		t.Run("fact4_election", func(t *testing.T) { b.t = t; b.fact4(admin) })
		t.Run("fact5_batches", func(t *testing.T) { b.t = t; b.fact5(admin) })
		t.Run("fact7_position", func(t *testing.T) { b.t = t; b.fact7(admin) })
	})
	t.Run("fact2_scram", func(t *testing.T) {
		b := metaUp(t, "compose.scram.yaml")
		b.fact2()
	})
	t.Run("fact6_log_start", func(t *testing.T) {
		b := metaUp(t, "compose.snapshots.yaml")
		b.fact6()
	})
}

// fact1: the rights of the account "reader", given one by one on the cluster.
func (b *metaBench) fact1(admin []*kgo.Client) {
	t := b.t
	q := b.factQuorum(admin)
	factf(t, 1, "the quorum: leader %d epoch %d, HW %d, voters %v", q.leader, q.epoch, q.hw, q.voters)
	reader := factCtls(t, plain.Auth{User: "reader", Pass: "reader-banc"}.AsMechanism())
	cases := []struct {
		name string
		ops  []string
	}{
		{"no right", nil},
		{"ClusterAction only", []string{"ClusterAction"}},
		{"Describe only", []string{"Describe"}},
		{"ClusterAction and Describe", []string{"ClusterAction", "Describe"}},
	}
	var have []string
	for _, c := range cases {
		var drop, add []string
		for _, op := range have {
			if !has2(c.ops, op) {
				drop = append(drop, op)
			}
		}
		for _, op := range c.ops {
			if !has2(have, op) {
				add = append(add, op)
			}
		}
		b.acl(false, "reader", drop...)
		b.acl(true, "reader", add...)
		have = c.ops
		var marks [3]int
		for i := range marks {
			marks[i] = authLines(i + 1)
		}
		q = b.factQuorum(admin)
		leaderCl := reader[q.leader-1]
		factSettle(t, 3*time.Second, func() string {
			_, fr, ferr := factFetchAuto(leaderCl, q.epoch, q.hw, 100, 1<<20)
			_, qr, qerr := factDescribeQuorum(leaderCl)
			return factCodes(fr, ferr) + " | " + factQuorumCodes(qr, qerr)
		})
		for i, cl := range reader {
			role := "follower"
			if int32(i+1) == q.leader {
				role = "leader"
			}
			freq, fr, ferr := factFetch(cl, q.epoch, q.epoch, q.hw, 100, 1<<20)
			dreq, dr, derr := factDescribeQuorum(cl)
			factf(t, 1, "%s, node %d (%s): %s; %s", c.name, i+1, role, factFetchLine(freq, fr, ferr), factQuorumLine(dreq, dr, derr))
		}
		for i := range marks {
			factf(t, 1, "%s, authorizer log of node %d: %s", c.name, i+1, authSince(i+1, marks[i], "reader"))
		}
	}
	b.acl(false, "reader", have...)
}

func has2(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// fact2: the account "scramreader", a SCRAM-SHA-512 credential put in the log at the formatting.
func (b *metaBench) fact2() {
	t := b.t
	admin := factCtls(t, factBroker())
	q := b.factQuorum(admin)
	factf(t, 2, "the quorum: leader %d epoch %d, HW %d", q.leader, q.epoch, q.hw)
	if out, err := exec.Command("docker", "exec", "kc-meta-n1", "sh", "-c", "grep -i scram /opt/kafka/config/server.properties | cut -c1-200").CombinedOutput(); err == nil {
		factf(t, 2, "server.properties of the node 1 on SCRAM: %s", shorten(string(out), 500))
	}
	out, err := exec.Command("docker", "exec", "-e", "KAFKA_HEAP_OPTS=-Xms64m -Xmx128m", "kc-meta-n1", "/opt/kafka/bin/kafka-configs.sh", "--bootstrap-server", "kc-meta-n1:9092", "--describe", "--entity-type", "users", "--entity-name", "scramreader").CombinedOutput()
	factf(t, 2, "kafka-configs --describe the user scramreader: %s (err %v)", shorten(string(out), 300), err)

	probe := func(label string, ctls []*kgo.Client) {
		for i, cl := range ctls {
			role := "follower"
			if int32(i+1) == q.leader {
				role = "leader"
			}
			freq, fr, ferr := factFetch(cl, q.epoch, q.epoch, q.hw, 100, 1<<20)
			dreq, dr, derr := factDescribeQuorum(cl)
			factf(t, 2, "%s, node %d (%s): %s; %s", label, i+1, role, factFetchLine(freq, fr, ferr), factQuorumLine(dreq, dr, derr))
		}
	}
	good := factCtls(t, scram.Auth{User: "scramreader", Pass: "scramreader-banc"}.AsSha512Mechanism())
	probe("SCRAM-SHA-512 scramreader, no right", good)
	bad := factCtls(t, scram.Auth{User: "scramreader", Pass: "not-the-password"}.AsSha512Mechanism())
	probe("SCRAM-SHA-512 scramreader, wrong password (control)", bad)
	sha256 := factCtls(t, scram.Auth{User: "scramreader", Pass: "scramreader-banc"}.AsSha256Mechanism())
	probe("SCRAM-SHA-256 scramreader (a mechanism not enabled, control)", sha256)

	b.acl(true, "scramreader", "ClusterAction", "Describe")
	leaderCl := good[q.leader-1]
	factSettle(t, 3*time.Second, func() string {
		_, fr, ferr := factFetchAuto(leaderCl, q.epoch, q.hw, 100, 1<<20)
		_, qr, qerr := factDescribeQuorum(leaderCl)
		return factCodes(fr, ferr) + " | " + factQuorumCodes(qr, qerr)
	})
	probe("SCRAM-SHA-512 scramreader, ClusterAction and Describe", good)
	b.acl(false, "scramreader", "ClusterAction", "Describe")
	for _, n := range []string{"kc-meta-n1", "kc-meta-n2", "kc-meta-n3"} {
		out, _ := exec.Command("sh", "-c", "docker logs "+n+" 2>&1 | grep -i 'scram\\|authentication failed' | tail -n 4 | cut -c1-300").CombinedOutput()
		factf(t, 2, "log of %s about SCRAM or failed authentication: %s", n, shorten(string(out), 700))
	}
}

// fact3: what a voter that is not the leader answers to a Fetch.
func (b *metaBench) fact3(admin []*kgo.Client) {
	t := b.t
	q := b.factQuorum(admin)
	factf(t, 3, "the quorum: leader %d epoch %d, HW %d, voters %v observers %v", q.leader, q.epoch, q.hw, q.voters, q.observers)
	for i, cl := range admin {
		role := "follower"
		if int32(i+1) == q.leader {
			role = "leader"
		}
		freq, fr, ferr := factFetch(cl, q.epoch, q.epoch, q.hw, 100, 1<<20)
		dreq, dr, derr := factDescribeQuorum(cl)
		factf(t, 3, "node %d (%s): %s; %s", i+1, role, factFetchLine(freq, fr, ferr), factQuorumLine(dreq, dr, derr))
		// The same Fetch under a stale and an unknown leader epoch, as a reader that lost the
		// election would send it.
		if int32(i+1) != q.leader {
			for _, ep := range []int32{q.epoch - 1, q.epoch + 1, -1} {
				freq, fr, ferr = factFetch(cl, ep, q.epoch, q.hw, 100, 1<<20)
				factf(t, 3, "node %d (follower), CurrentLeaderEpoch %d: %s", i+1, ep, factFetchLine(freq, fr, ferr))
			}
		}
	}
}

// --- fact 4: the reader across an election ------------------------------------------------

type factStep struct {
	at      time.Duration
	node    int32
	epoch   int32
	what    string
	hw      int64
	next    int64 // where the reader stood before the answer
	batches int
	beyond  bool // the answer carried a batch above its high watermark
}

// factTail is a reader of the log like the one of the lot, which keeps a step per answer and checks
// what it reads: the batches follow each other, and the configurations written by factWriter are
// read once each.
type factTail struct {
	ctls   []*kgo.Client
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	t0     time.Time
	topic  string

	mu          sync.Mutex
	steps       []factStep
	next        int64
	lastEpoch   int32
	gaps        int
	overlaps    int
	redelivered int
	diverged    int
	seen        map[int]int
	seenAt      map[int][]int64 // the offsets at which each value was read
}

func startFactTail(t *testing.T, ctls []*kgo.Client, q metaQuorum, topic string) *factTail {
	f := &factTail{ctls: ctls, done: make(chan struct{}), t0: time.Now(), topic: topic, next: q.hw, lastEpoch: q.epoch, seen: map[int]int{}, seenAt: map[int][]int64{}}
	f.ctx, f.cancel = context.WithCancel(context.Background())
	t.Cleanup(func() { f.cancel(); <-f.done })
	go f.run()
	return f
}

func (f *factTail) step(s factStep) {
	f.mu.Lock()
	s.at = time.Since(f.t0)
	f.steps = append(f.steps, s)
	f.mu.Unlock()
}

func (f *factTail) run() {
	defer close(f.done)
	sleep := func(d time.Duration) {
		select {
		case <-f.ctx.Done():
		case <-time.After(d):
		}
	}
	qr := &metaTail{ctls: f.ctls}
	for f.ctx.Err() == nil {
		q, err := qr.quorum(f.ctx)
		if err != nil || q.leader < 1 || int(q.leader) > len(f.ctls) {
			what := "quorum without leader"
			if err != nil {
				what = "quorum: " + shorten(err.Error(), 80)
			}
			f.step(factStep{node: -1, epoch: -1, what: what})
			sleep(200 * time.Millisecond)
			continue
		}
		cl := f.ctls[q.leader-1]
		for f.ctx.Err() == nil {
			f.mu.Lock()
			off, last := f.next, f.lastEpoch
			f.mu.Unlock()
			_, resp, err := factFetch(cl, q.epoch, last, off, 1000, 1<<20)
			s := factStep{node: q.leader, epoch: q.epoch, hw: -2, next: off}
			if err != nil {
				s.what = "connection: " + shorten(err.Error(), 80)
				f.step(s)
				sleep(200 * time.Millisecond)
				break
			}
			if resp.ErrorCode != 0 {
				s.what = "top-level " + factErr(resp.ErrorCode)
				f.step(s)
				sleep(200 * time.Millisecond)
				break
			}
			redo := false
			for _, tp := range resp.Topics {
				for _, p := range tp.Partitions {
					s.hw = p.HighWatermark
					switch {
					case p.ErrorCode != 0:
						s.what = fmt.Sprintf("%s (leader %d@%d)", factErr(p.ErrorCode), p.CurrentLeader.LeaderID, p.CurrentLeader.LeaderEpoch)
						redo = true
					case p.DivergingEpoch.Epoch >= 0 || p.DivergingEpoch.EndOffset >= 0:
						s.what = fmt.Sprintf("diverging epoch %d end %d", p.DivergingEpoch.Epoch, p.DivergingEpoch.EndOffset)
						f.mu.Lock()
						f.diverged++
						f.next, f.lastEpoch = p.DivergingEpoch.EndOffset, p.DivergingEpoch.Epoch
						f.mu.Unlock()
						redo = true
					default:
						s.what = "ok"
						s.batches, s.beyond = f.ingest(p.HighWatermark, p.RecordBatches)
					}
					f.step(s)
				}
			}
			if redo {
				sleep(200 * time.Millisecond)
				break
			}
		}
	}
}

// ingest takes the batches of an answer that are under its high watermark.
func (f *factTail) ingest(hw int64, raw []byte) (n int, beyond bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for len(raw) >= 12 {
		length := int(byteorder.BigEndian.Uint32(raw[8:12]))
		if length < 49 || 12+length > len(raw) {
			return n, beyond
		}
		b := raw[:12+length]
		raw = raw[12+length:]
		first := int64(byteorder.BigEndian.Uint64(b[0:8]))
		last := first + int64(int32(byteorder.BigEndian.Uint32(b[23:27])))
		if last < f.next {
			f.redelivered++
			continue
		}
		if last >= hw {
			beyond = true
			return n, beyond
		}
		switch {
		case first > f.next:
			f.gaps++
		case first < f.next:
			f.overlaps++
		}
		frames, _, _, _ := metaFrames(b)
		for _, fr := range frames {
			if fr.typ != 4 {
				continue
			}
			if rt, name, key, val, ok := metaConfigRecord(fr.payload); ok && rt == 2 && name == f.topic && key == "retention.ms" && val != nil {
				if v, err := strconv.Atoi(*val); err == nil {
					f.seen[v-3600000]++
					f.seenAt[v-3600000] = append(f.seenAt[v-3600000], fr.offset)
				}
			}
		}
		n++
		f.next = last + 1
		f.lastEpoch = int32(byteorder.BigEndian.Uint32(b[12:16]))
	}
	return n, beyond
}

func (f *factTail) mark() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.steps)
}

// catchUp waits until the reader stands at the high watermark of the quorum.
func (f *factTail) catchUp(admin []*kgo.Client, timeout time.Duration) bool {
	end := time.Now().Add(timeout)
	for time.Now().Before(end) {
		q, err := (&metaTail{ctls: admin}).quorum(context.Background())
		f.mu.Lock()
		next := f.next
		f.mu.Unlock()
		if err == nil && q.hw >= 0 && next >= q.hw {
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}

// report says what the reader saw after the step from, leader by leader: the first answers, the
// errors, whether the high watermark was behind what the reader had read, and how long it took.
func (f *factTail) report(t *testing.T, label string, from int) {
	f.mu.Lock()
	steps := append([]factStep(nil), f.steps[from:]...)
	f.mu.Unlock()
	type group struct {
		node, epoch      int32
		first, firstOK   time.Duration
		errs             map[string]int
		hwFirst, nextAt  int64
		covered, newData time.Duration
		oks              int
	}
	var order []*group
	byKey := map[string]*group{}
	noLeader, noLeaderFirst, noLeaderLast := 0, time.Duration(0), time.Duration(0)
	shown := map[*group]int{}
	lines := 0
	for _, s := range steps {
		if s.node < 0 {
			if noLeader == 0 {
				noLeaderFirst = s.at
			}
			noLeader++
			noLeaderLast = s.at
			continue
		}
		key := fmt.Sprintf("%d@%d", s.node, s.epoch)
		g := byKey[key]
		if g == nil {
			g = &group{node: s.node, epoch: s.epoch, first: s.at, firstOK: -1, covered: -1, newData: -1, errs: map[string]int{}, hwFirst: -1}
			byKey[key] = g
			order = append(order, g)
		}
		if s.what != "ok" {
			g.errs[s.what]++
		} else {
			g.oks++
			if g.firstOK < 0 {
				g.firstOK, g.hwFirst, g.nextAt = s.at, s.hw, s.next
			}
			if g.covered < 0 && s.hw >= g.nextAt {
				g.covered = s.at
			}
			if g.newData < 0 && s.batches > 0 {
				g.newData = s.at
			}
		}
		if shown[g] < 5 && lines < 70 && (s.what != "ok" || s.hw < s.next || shown[g] < 3) {
			shown[g]++
			lines++
			factf(t, 4, "%s: +%.1fs leader %s asked: %s, HW %d, reader at %d, %d new batches%s", label, s.at.Seconds(), key, s.what, s.hw, s.next, s.batches, map[bool]string{true: ", the answer carried batches that its HW does not cover", false: ""}[s.beyond])
		}
	}
	if noLeader > 0 {
		factf(t, 4, "%s: %d times without a leader from DescribeQuorum or without answer to it, between +%.1fs and +%.1fs", label, noLeader, noLeaderFirst.Seconds(), noLeaderLast.Seconds())
	}
	for _, g := range order {
		d := func(x time.Duration) string {
			if x < 0 {
				return "never"
			}
			return fmt.Sprintf("+%.1fs", (x - g.first).Seconds())
		}
		var errs []string
		for k, n := range g.errs {
			errs = append(errs, fmt.Sprintf("%s x%d", k, n))
		}
		sort.Strings(errs)
		factf(t, 4, "%s: leader %d@%d seen from +%.1fs: first good answer %s after the first ask (HW %d, reader at %d, HW behind the reader: %v); HW back at the offset read %s, a new batch %s; %d good answers; errors: %s",
			label, g.node, g.epoch, g.first.Seconds(), d(g.firstOK), g.hwFirst, g.nextAt, g.hwFirst >= 0 && g.hwFirst < g.nextAt, d(g.covered), d(g.newData), g.oks, strings.Join(errs, ", "))
	}
}

// factWriter changes retention.ms of a topic every 150 ms, to a new value each time, so that the
// log never stops growing and every record can be told from the others.
type factWriter struct {
	stop   chan struct{}
	done   chan struct{}
	mu     sync.Mutex
	acked  []int
	failed []int
}

func startFactWriter(adm *kadm.Client, topic string) *factWriter {
	w := &factWriter{stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(w.done)
		for i := 0; ; i++ {
			select {
			case <-w.stop:
				return
			case <-time.After(150 * time.Millisecond):
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			rs, err := adm.AlterTopicConfigs(ctx, []kadm.AlterConfig{{Op: kadm.SetConfig, Name: "retention.ms", Value: kadm.StringPtr(strconv.Itoa(3600000 + i))}}, topic)
			cancel()
			ok := err == nil && len(rs) > 0
			for _, r := range rs {
				ok = ok && r.Err == nil
			}
			w.mu.Lock()
			if ok {
				w.acked = append(w.acked, i)
			} else {
				w.failed = append(w.failed, i)
			}
			w.mu.Unlock()
		}
	}()
	return w
}

func (w *factWriter) finish() {
	close(w.stop)
	<-w.done
}

// fact4: the leader of the quorum restarted (docker restart), then killed and started again, while
// the reader runs.
func (b *metaBench) fact4(admin []*kgo.Client) {
	t := b.t
	const topic = "kc-fact4"
	adm := factAdmin(t)
	b.tool("kafka-topics.sh", "--create", "--topic", topic, "--partitions", "1", "--replication-factor", "3")
	healthy := func() {
		b.until("the bench to be healthy", 240*time.Second, func() bool {
			v, err := b.view(topic)
			if err != nil || len(v.brokers) != 4 || !v.settled(topic) {
				return false
			}
			_, err = (&metaTail{ctls: admin}).quorum(context.Background())
			return err == nil
		})
		time.Sleep(5 * time.Second)
	}
	healthy()
	q := b.factQuorum(admin)
	f := startFactTail(t, admin, q, topic)
	w := startFactWriter(adm, topic)
	time.Sleep(5 * time.Second)

	scenario := func(label string, do func(leader int32)) {
		q := b.factQuorum(admin)
		from := f.mark()
		factf(t, 4, "%s: the leader is %d@%d, HW %d, the reader stands at %d", label, q.leader, q.epoch, q.hw, func() int64 { f.mu.Lock(); defer f.mu.Unlock(); return f.next }())
		do(q.leader)
		healthy()
		time.Sleep(5 * time.Second)
		f.report(t, label, from)
	}
	scenario("docker restart of the leader", func(leader int32) {
		metaDocker(t, "restart", "-t", "30", "kc-meta-n"+strconv.Itoa(int(leader)))
	})
	scenario("docker kill of the leader, started 8 s later", func(leader int32) {
		metaDocker(t, "kill", "kc-meta-n"+strconv.Itoa(int(leader)))
		time.Sleep(8 * time.Second)
		metaDocker(t, "start", "kc-meta-n"+strconv.Itoa(int(leader)))
	})

	w.finish()
	caught := f.catchUp(admin, 60*time.Second)
	f.mu.Lock()
	defer f.mu.Unlock()
	w.mu.Lock()
	defer w.mu.Unlock()
	var missing, doubled []int
	var doubledAt []string
	for _, i := range w.acked {
		if f.seen[i] == 0 {
			missing = append(missing, i)
		}
	}
	for v, n := range f.seen {
		if n > 1 {
			doubled = append(doubled, v)
			doubledAt = append(doubledAt, fmt.Sprintf("%d at offsets %v", v, f.seenAt[v]))
		}
	}
	sort.Ints(doubled)
	var failedSeen, failedNot int
	for _, i := range w.failed {
		if f.seen[i] > 0 {
			failedSeen++
		} else {
			failedNot++
		}
	}
	factf(t, 4, "integrity: reader caught up at the end: %v, standing at %d; %d configurations acknowledged to the writer, %d of them never read: %v; %d values read twice: %v (%s); %d writes failed (%d read anyway, %d not read); batches out of line: %d gaps, %d overlaps; %d batches returned that the reader had already read; %d diverging epochs",
		caught, f.next, len(w.acked), len(missing), missing, len(doubled), doubled, strings.Join(doubledAt, ", "), len(w.failed), failedSeen, failedNot, f.gaps, f.overlaps, f.redelivered, f.diverged)
}

// --- fact 5: the batches of a log that grew ---------------------------------------------

// factBatch is the header of a batch in an answer.
type factBatch struct {
	first, last int64
	attrs       int16
	size        int
	records     int
}

// factBatches cuts the batches an answer holds; whole is false when its last batch is cut.
func factBatches(raw []byte) (out []factBatch, whole bool) {
	for len(raw) >= 12 {
		length := int(byteorder.BigEndian.Uint32(raw[8:12]))
		if length < 49 || 12+length > len(raw) {
			return out, false
		}
		first := int64(byteorder.BigEndian.Uint64(raw[0:8]))
		out = append(out, factBatch{
			first: first, last: first + int64(int32(byteorder.BigEndian.Uint32(raw[23:27]))),
			attrs: int16(byteorder.BigEndian.Uint16(raw[21:23])), size: 12 + length,
			records: int(byteorder.BigEndian.Uint32(raw[57:61])),
		})
		raw = raw[12+length:]
	}
	return out, len(raw) == 0
}

func (b *metaBench) fact5(admin []*kgo.Client) {
	t := b.t
	adm := factAdmin(t)
	q := b.factQuorum(admin)
	start := q.hw
	const total = 2000
	names := make([]string, total)
	for i := range names {
		names[i] = fmt.Sprintf("kc-f5-%04d", i)
	}
	created, deleted := 0, 0
	began := time.Now()
	for i := 0; i < total; i += 250 {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		rs, err := adm.CreateTopics(ctx, 1, 1, nil, names[i:i+250]...)
		cancel()
		if err != nil {
			t.Fatalf("create topics %d..%d: %v", i, i+250, err)
		}
		for _, r := range rs {
			if r.Err == nil {
				created++
			}
		}
	}
	factf(t, 5, "created %d of %d topics (1 partition, rf 1) in %s", created, total, time.Since(began).Round(time.Second))
	began = time.Now()
	for i := 0; i < total; i += 500 {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		rs, err := adm.DeleteTopics(ctx, names[i:i+500]...)
		cancel()
		if err != nil {
			t.Fatalf("delete topics %d..%d: %v", i, i+500, err)
		}
		for _, r := range rs {
			if r.Err == nil {
				deleted++
			}
		}
	}
	factf(t, 5, "deleted %d topics in %s", deleted, time.Since(began).Round(time.Second))
	// One request that makes a batch of thousands of records: a topic of 4000 partitions.
	{
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		rs, err := adm.CreateTopics(ctx, 4000, 1, nil, "kc-f5-wide")
		if err == nil {
			_, err = adm.DeleteTopics(ctx, "kc-f5-wide")
		}
		cancel()
		var terr error
		for _, r := range rs {
			terr = r.Err
		}
		factf(t, 5, "a topic of 4000 partitions made and deleted: %v, %v", err, terr)
	}
	b.until("the topics to be gone", 5*time.Minute, func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		ts, err := adm.ListTopics(ctx)
		if err != nil {
			return false
		}
		for name := range ts {
			if strings.HasPrefix(name, "kc-f5-") {
				return false
			}
		}
		return true
	})
	time.Sleep(3 * time.Second)

	// Everything written since the start, read with the limit of the reader (1 MiB), then more.
	q = b.factQuorum(admin)
	cl := admin[q.leader-1]
	var all []factBatch
	off, maxBytes := start, int32(1<<20)
	maxResponse, responses := 0, 0
	for off < q.hw {
		_, resp, err := factFetchAuto(cl, q.epoch, off, 200, maxBytes)
		if err != nil || resp.ErrorCode != 0 || len(resp.Topics) == 0 || len(resp.Topics[0].Partitions) == 0 {
			t.Fatalf("read the log at %d: %v %v", off, err, resp)
		}
		p := resp.Topics[0].Partitions[0]
		if p.ErrorCode != 0 {
			t.Fatalf("read the log at %d: %s", off, factErr(p.ErrorCode))
		}
		bs, _ := factBatches(p.RecordBatches)
		responses++
		if len(p.RecordBatches) > maxResponse {
			maxResponse = len(p.RecordBatches)
		}
		progress := false
		for _, bt := range bs {
			if bt.last >= q.hw {
				break
			}
			if bt.first == off {
				all = append(all, bt)
				off = bt.last + 1
				progress = true
			}
		}
		if !progress {
			if maxBytes >= 64<<20 {
				factf(t, 5, "the reader stalls at %d with MaxBytes %d (%d bytes returned, %d whole batches)", off, maxBytes, len(p.RecordBatches), len(bs))
				break
			}
			maxBytes *= 4
			factf(t, 5, "no whole batch at %d: the limit of the reader is raised to %d", off, maxBytes)
		}
	}
	codecs := map[int16]int{}
	var bytes, records, control int
	var biggest factBatch
	var maxRecords factBatch
	for _, bt := range all {
		codecs[bt.attrs&7]++
		if bt.attrs&0x20 != 0 {
			control++
		}
		bytes += bt.size
		records += bt.records
		if bt.size > biggest.size {
			biggest = bt
		}
		if bt.records > maxRecords.records {
			maxRecords = bt
		}
	}
	var cs []string
	for c, n := range codecs {
		cs = append(cs, fmt.Sprintf("codec %d x%d", c, n))
	}
	sort.Strings(cs)
	factf(t, 5, "the log from %d to %d: %d batches (%d control), %d records, %d bytes, %d answers of at most %d bytes with MaxBytes 1 MiB; attributes: %s",
		start, off, len(all), control, records, bytes, responses, maxResponse, strings.Join(cs, ", "))
	factf(t, 5, "largest batch: %d bytes, %d records, at offset %d; batch with the most records: %d records, %d bytes", biggest.size, biggest.records, biggest.first, maxRecords.records, maxRecords.size)

	// What the leader returns when the limit is under the size of a batch, and at most.
	if biggest.size > 0 {
		for _, limit := range []int32{1, 1024, int32(biggest.size) - 1, 64 << 20} {
			req, resp, err := factFetchAuto(cl, q.epoch, biggest.first, 200, limit)
			if err != nil || len(resp.Topics) == 0 || len(resp.Topics[0].Partitions) == 0 {
				factf(t, 5, "MaxBytes %d at the largest batch: %s", limit, factFetchLine(req, resp, err))
				continue
			}
			p := resp.Topics[0].Partitions[0]
			bs, whole := factBatches(p.RecordBatches)
			factf(t, 5, "MaxBytes and PartitionMaxBytes %d at the largest batch (%d bytes): %d bytes returned, %d whole batches, last one whole: %v, partition error %s", limit, biggest.size, len(p.RecordBatches), len(bs), whole, factErr(p.ErrorCode))
		}
		// The whole log in one answer, if the leader gives it.
		req, resp, err := factFetchAuto(cl, q.epoch, start, 200, 64<<20)
		if err == nil && len(resp.Topics) > 0 && len(resp.Topics[0].Partitions) > 0 {
			p := resp.Topics[0].Partitions[0]
			bs, whole := factBatches(p.RecordBatches)
			factf(t, 5, "MaxBytes 64 MiB from %d: one answer of %d bytes, %d batches, last one whole: %v, HW %d", start, len(p.RecordBatches), len(bs), whole, p.HighWatermark)
		} else {
			factf(t, 5, "MaxBytes 64 MiB from %d: %s", start, factFetchLine(req, resp, err))
		}
	}
}

// --- fact 6: a Fetch under the start of the log -------------------------------------------

func (b *metaBench) fact6() {
	t := b.t
	admin := factCtls(t, factBroker())
	adm := factAdmin(t)
	q := b.factQuorum(admin)
	factf(t, 6, "the quorum: leader %d epoch %d, HW %d", q.leader, q.epoch, q.hw)
	if out, err := exec.Command("docker", "exec", "kc-meta-n1", "sh", "-c", "grep -i 'metadata.log\\|metadata.max' /opt/kafka/config/server.properties | tr '\\n' ' '").CombinedOutput(); err == nil {
		factf(t, 6, "the retention settings of the node 1: %s", shorten(string(out), 500))
	}
	logDir := func() string {
		var parts []string
		for n := 1; n <= 3; n++ {
			out, _ := exec.Command("docker", "exec", "kc-meta-n"+strconv.Itoa(n), "sh", "-c", "ls /tmp/kraft-logs/__cluster_metadata-0 | grep -v '\\.index$\\|\\.timeindex$\\|leader-epoch\\|partition.metadata' | tr '\\n' ' '").CombinedOutput()
			parts = append(parts, fmt.Sprintf("node %d: %s", n, shorten(string(out), 330)))
		}
		return strings.Join(parts, " || ")
	}
	factf(t, 6, "the files of the log at the start: %s", logDir())

	logStart := func() (metaQuorum, int64) {
		q := b.factQuorum(admin)
		_, resp, err := factFetchAuto(admin[q.leader-1], q.epoch, q.hw, 100, 1<<20)
		if err == nil && resp.ErrorCode == 0 && len(resp.Topics) > 0 && len(resp.Topics[0].Partitions) > 0 && resp.Topics[0].Partitions[0].ErrorCode == 0 {
			return q, resp.Topics[0].Partitions[0].LogStartOffset
		}
		return q, -1
	}
	// The log is made to grow and to be covered by snapshots: topics made and deleted, for a few
	// minutes at most, until its start moves.
	deadline := time.Now().Add(6 * time.Minute)
	lastReport := time.Time{}
	var start int64
	for cycle := 0; time.Now().Before(deadline); cycle++ {
		names := make([]string, 40)
		for i := range names {
			names[i] = fmt.Sprintf("kc-f6-%d-%02d", cycle, i)
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		_, err := adm.CreateTopics(ctx, 1, 1, nil, names...)
		if err == nil {
			_, err = adm.DeleteTopics(ctx, names...)
		}
		cancel()
		if err != nil {
			t.Logf("churn: %v", err)
		}
		var q metaQuorum
		q, start = logStart()
		if start > 0 {
			factf(t, 6, "the log start moved to %d (HW %d) after %d cycles", start, q.hw, cycle+1)
			break
		}
		if time.Since(lastReport) > 45*time.Second {
			lastReport = time.Now()
			factf(t, 6, "after %d cycles: HW %d, log start %d; files: %s", cycle+1, q.hw, start, logDir())
		}
		time.Sleep(time.Second)
	}
	if start <= 0 {
		q, start = logStart()
		factf(t, 6, "not provoked: the start of the log stayed at %d in 6 minutes of churn (HW %d); files: %s", start, q.hw, logDir())
		return
	}
	factf(t, 6, "the files of the log now: %s", logDir())
	q = b.factQuorum(admin)
	cl := admin[q.leader-1]
	for _, c := range []struct {
		what      string
		off       int64
		lastEpoch int32
	}{
		{"offset 0, LastFetchedEpoch = current epoch", 0, q.epoch},
		{"offset 0, LastFetchedEpoch 0", 0, 0},
		{"offset 0, LastFetchedEpoch -1", 0, -1},
		{"offset log start - 1, LastFetchedEpoch = current epoch", start - 1, q.epoch},
		{"offset log start, LastFetchedEpoch = current epoch", start, q.epoch},
	} {
		req, resp, err := factFetch(cl, q.epoch, c.lastEpoch, c.off, 100, 1<<20)
		factf(t, 6, "%s: %s", c.what, factFetchLine(req, resp, err))
	}
}

// fact7: what the leader answers to a Fetch at a position it does not know.
func (b *metaBench) fact7(admin []*kgo.Client) {
	t := b.t
	q := b.factQuorum(admin)
	factf(t, 7, "the quorum: leader %d epoch %d, HW %d", q.leader, q.epoch, q.hw)
	cl := admin[q.leader-1]
	for _, c := range []struct {
		what      string
		off       int64
		lastEpoch int32
	}{
		{"offset HW, LastFetchedEpoch = current epoch (the position of a reader up to date)", q.hw, q.epoch},
		{"offset HW - 1, LastFetchedEpoch = current epoch", q.hw - 1, q.epoch},
		{"offset HW + 1, LastFetchedEpoch = current epoch", q.hw + 1, q.epoch},
		{"offset HW + 50, LastFetchedEpoch = current epoch", q.hw + 50, q.epoch},
		{"offset HW - 1, LastFetchedEpoch = current epoch + 3", q.hw - 1, q.epoch + 3},
		{"offset HW + 50, LastFetchedEpoch = current epoch + 3", q.hw + 50, q.epoch + 3},
		{"offset HW, LastFetchedEpoch = current epoch + 3", q.hw, q.epoch + 3},
	} {
		req, resp, err := factFetch(cl, q.epoch, c.lastEpoch, c.off, 100, 1<<20)
		factf(t, 7, "%s: %s", c.what, factFetchLine(req, resp, err))
	}
}
