//go:build bench

package recette

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// The v33, lot F3a, step 0a: the facts of the demotion of a broker (the leaders taken away without a copy), played on a cluster of
// three brokers of our own (kc-f3a-1 to kc-f3a-3, network kc-f3a-net, ports 29601 to 29603; never the main bench, never a veille-*
// container). KC_KAFKA_IMAGE gives the image of the three (3.9.2, 4.0.2, 4.4.0 one after the other: recette/pass-f3a.sh is not written,
// the plan's note holds the three commands).
//
// Facts 3, 4, 5, 7 and 8: a reorder of the replicas without change of the set (no copy,
// the leader does not change before an election), the election of the preferred replica (its refusals), the automatic rebalance (300 s)
// that does not bring the leaders back, a topic created later, the coordinators of a group and of a transaction.
//
// An experiment: it logs "fact:" lines and fails only when the bench does not come up. It needs about 8 minutes.
const f3aNet = "kc-f3a-net"

var (
	f3aExt = map[int]int{1: 29601, 2: 29602, 3: 29603}
	f3aJmx = map[int]int{1: 29611, 2: 29612, 3: 29613}
)

// f3aRacks gives a rack to a node (broker.rack); the facts test leaves it empty.
var f3aRacks map[int]string

func f3aName(id int) string { return fmt.Sprintf("kc-f3a-%d", id) }
func f3aVol(id int) string  { return fmt.Sprintf("kc-f3a-data-%d", id) }

// f3aSetup removes what a previous run left (our containers, volumes and network, by name) and again at the end.
func f3aSetup(t *testing.T) {
	t.Helper()
	clean := func() {
		for id := 1; id <= 3; id++ {
			exec.Command("docker", "rm", "-fv", f3aName(id)).Run()
			exec.Command("docker", "volume", "rm", "-f", f3aVol(id)).Run()
		}
		exec.Command("docker", "network", "rm", f3aNet).Run()
	}
	clean()
	t.Cleanup(clean)
	if out, err := exec.Command("docker", "network", "create", f3aNet).CombinedOutput(); err != nil {
		t.Fatalf("network: %v\n%s", err, out)
	}
}

// f3aRun starts the node id (combined broker and controller, quorum of three) on the image; the data stays in a volume of ours.
// withAgent adds the jmx_exporter agent with the rules of banc-consoles/collect/jmx-exporter-kafka.yml (port 2961x).
func f3aRun(t *testing.T, id int, image string, withAgent bool) {
	t.Helper()
	ext := f3aExt[id]
	args := []string{"run", "-d", "--pull=never", "--name", f3aName(id), "--network", f3aNet,
		"-p", fmt.Sprintf("127.0.0.1:%d:%d", ext, ext), "-v", f3aVol(id) + ":/var/lib/kafka/data",
		"-e", fmt.Sprintf("KAFKA_NODE_ID=%d", id), "-e", "CLUSTER_ID=MkU3OEVBNTcwNTJENDM2Qg", "-e", "KAFKA_PROCESS_ROLES=broker,controller",
		"-e", "KAFKA_CONTROLLER_QUORUM_VOTERS=1@kc-f3a-1:9093,2@kc-f3a-2:9093,3@kc-f3a-3:9093", "-e", "KAFKA_CONTROLLER_LISTENER_NAMES=CONTROLLER",
		"-e", fmt.Sprintf("KAFKA_LISTENERS=EXTERNAL://:%d,INTERNAL://:9092,CONTROLLER://:9093", ext),
		"-e", fmt.Sprintf("KAFKA_ADVERTISED_LISTENERS=EXTERNAL://localhost:%d,INTERNAL://%s:9092", ext, f3aName(id)),
		"-e", "KAFKA_LISTENER_SECURITY_PROTOCOL_MAP=EXTERNAL:PLAINTEXT,INTERNAL:PLAINTEXT,CONTROLLER:PLAINTEXT",
		"-e", "KAFKA_INTER_BROKER_LISTENER_NAME=INTERNAL", "-e", "KAFKA_LOG_DIRS=/var/lib/kafka/data",
		"-e", "KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR=3", "-e", "KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR=3", "-e", "KAFKA_TRANSACTION_STATE_LOG_MIN_ISR=2",
		"-e", "KAFKA_GROUP_INITIAL_REBALANCE_DELAY_MS=0", "-e", "KAFKA_AUTO_CREATE_TOPICS_ENABLE=false", "-e", "KAFKA_MIN_INSYNC_REPLICAS=2",
		"-e", "KAFKA_REPLICA_LAG_TIME_MAX_MS=10000", "-e", "KAFKA_HEAP_OPTS=-Xms384m -Xmx384m"}
	if r := f3aRacks[id]; r != "" {
		args = append(args, "-e", "KAFKA_BROKER_RACK="+r)
	}
	if withAgent {
		agents := env("KC_AGENTS", "../banc-consoles/collect/agents")
		conf, _ := filepath.Abs("../banc-consoles/collect")
		jmx := f3aJmx[id]
		args = append(args, "-p", fmt.Sprintf("127.0.0.1:%d:%d", jmx, jmx), "-v", agents+":/opt/agents:ro", "-v", conf+":/opt/conf:ro",
			"-e", fmt.Sprintf("KAFKA_OPTS=-javaagent:/opt/agents/jmx_prometheus_javaagent-1.0.1.jar=0.0.0.0:%d:/opt/conf/jmx-exporter-kafka.yml", jmx))
	}
	args = append(args, image)
	if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
		t.Fatalf("start node %d: %v\n%s", id, err, out)
	}
}

// f3aStop stops a node by name (a clean stop of 30 s at the most).
func f3aStop(id int) { exec.Command("docker", "stop", "-t", "30", f3aName(id)).Run() }

func f3aClients(t *testing.T) (*kgo.Client, *kadm.Client) {
	t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers("localhost:29601", "localhost:29602", "localhost:29603"), kgo.ClientID("recette-f3a"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return cl, kadm.NewClient(cl)
}

// f3aWaitBrokers waits until n brokers answer Metadata.
func f3aWaitBrokers(t *testing.T, adm *kadm.Client, n int) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Minute)
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		bm, err := adm.BrokerMetadata(ctx)
		cancel()
		if err == nil && len(bm.Brokers) == n {
			return
		}
		time.Sleep(3 * time.Second)
	}
	t.Fatalf("the %d brokers are not all there after 4 minutes", n)
}

// f3aFeatures logs, for each broker, what ApiVersions says of the features (supported range, finalized level) and the version
// that the image's own tool prints.
func f3aFeatures(t *testing.T, cl *kgo.Client, ids ...int) {
	t.Helper()
	for _, id := range ids {
		req := kmsg.NewPtrApiVersionsRequest()
		req.ClientSoftwareName, req.ClientSoftwareVersion = "koncierge-banc", "f3a"
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		resp, err := cl.Broker(id).Request(ctx, req)
		cancel()
		if err != nil {
			t.Logf("fact: node %d ApiVersions: %v", id, err)
			continue
		}
		r := resp.(*kmsg.ApiVersionsResponse)
		var sup, fin []string
		for _, f := range r.SupportedFeatures {
			sup = append(sup, fmt.Sprintf("%s %d..%d", f.Name, f.MinVersion, f.MaxVersion))
		}
		for _, f := range r.FinalizedFeatures {
			fin = append(fin, fmt.Sprintf("%s %d..%d", f.Name, f.MinVersionLevel, f.MaxVersionLevel))
		}
		out, _ := exec.Command("docker", "exec", "-e", "KAFKA_OPTS=", f3aName(id), "/opt/kafka/bin/kafka-topics.sh", "--version").CombinedOutput()
		t.Logf("fact: node %d (tool says %s) ApiVersions v%d: supported [%s], finalized [%s], epoch %d, error code %d",
			id, strings.TrimSpace(string(out)), r.Version, strings.Join(sup, "; "), strings.Join(fin, "; "), r.FinalizedFeaturesEpoch, r.ErrorCode)
	}
}

type f3aPart struct {
	topic    string
	p        int32
	leader   int32
	replicas []int32
	isr      []int32
}

func f3aRead(t *testing.T, adm *kadm.Client, topics ...string) []f3aPart {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	md, err := adm.Metadata(ctx, topics...)
	if err != nil {
		t.Fatalf("metadata: %v", err)
	}
	var out []f3aPart
	for name, td := range md.Topics {
		for _, p := range td.Partitions {
			out = append(out, f3aPart{name, p.Partition, p.Leader, append([]int32(nil), p.Replicas...), append([]int32(nil), p.ISR...)})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].topic != out[j].topic {
			return out[i].topic < out[j].topic
		}
		return out[i].p < out[j].p
	})
	return out
}

func f3aIn(s []int32, v int32) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// f3aCounts: leaders per broker, first replicas per broker.
func f3aCounts(ps []f3aPart) (leaders, firsts map[int32]int) {
	leaders, firsts = map[int32]int{}, map[int32]int{}
	for _, p := range ps {
		leaders[p.leader]++
		if len(p.replicas) > 0 {
			firsts[p.replicas[0]]++
		}
	}
	return
}

// f3aDemote builds the plan of a demotion as the plan of the lot describes it: the new first replica is an in-sync replica outside
// the perimeter that is first replica of the fewest partitions (then the smallest id); the others keep their order, the old first
// goes last; a first replica that is already outside the perimeter leaves the order alone (election only).
func f3aDemote(ps []f3aPart, away map[int32]bool) (req kadm.AlterPartitionAssignmentsReq, elect kadm.TopicsSet, reordered, electOnly, left int) {
	_, firsts := f3aCounts(ps)
	elect = kadm.TopicsSet{}
	for _, p := range ps {
		if len(p.replicas) == 0 || (!away[p.replicas[0]] && !away[p.leader]) {
			continue
		}
		add := func() {
			if elect[p.topic] == nil {
				elect[p.topic] = map[int32]struct{}{}
			}
			elect[p.topic][p.p] = struct{}{}
		}
		if !away[p.replicas[0]] {
			electOnly++
			add()
			continue
		}
		best := int32(-1)
		for _, r := range p.replicas {
			if away[r] || !f3aIn(p.isr, r) {
				continue
			}
			if best < 0 || firsts[r] < firsts[best] || (firsts[r] == firsts[best] && r < best) {
				best = r
			}
		}
		if best < 0 {
			left++
			continue
		}
		order := []int32{best}
		for _, r := range p.replicas {
			if r != best && r != p.replicas[0] {
				order = append(order, r)
			}
		}
		order = append(order, p.replicas[0])
		firsts[best]++
		firsts[p.replicas[0]]--
		req.Assign(p.topic, p.p, order)
		reordered++
		add()
	}
	return
}

func f3aErrs(m map[string]map[int32]error) string {
	cnt := map[string]int{}
	for _, ps := range m {
		for _, e := range ps {
			if e == nil {
				cnt["ok"]++
			} else {
				cnt[e.Error()]++
			}
		}
	}
	var keys []string
	for k := range cnt {
		keys = append(keys, fmt.Sprintf("%s x%d", k, cnt[k]))
	}
	sort.Strings(keys)
	return strings.Join(keys, " | ")
}

func f3aAlter(t *testing.T, adm *kadm.Client, req kadm.AlterPartitionAssignmentsReq) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res, err := adm.AlterPartitionAssignments(ctx, req)
	if err != nil {
		return "request error: " + err.Error()
	}
	m := map[string]map[int32]error{}
	for tp, ps := range res {
		m[tp] = map[int32]error{}
		for p, r := range ps {
			m[tp][p] = r.Err
		}
	}
	return f3aErrs(m)
}

func f3aElect(t *testing.T, adm *kadm.Client, s kadm.TopicsSet) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res, err := adm.ElectLeaders(ctx, kadm.ElectPreferredReplica, s)
	if err != nil {
		return "request error: " + err.Error()
	}
	m := map[string]map[int32]error{}
	for tp, ps := range res {
		m[tp] = map[int32]error{}
		for p, r := range ps {
			m[tp][p] = r.Err
		}
	}
	return f3aErrs(m)
}

// f3aSizes: bytes on disk of the replicas of a topic, per broker, and the number of future replicas.
func f3aSizes(t *testing.T, adm *kadm.Client, topic string) (map[int32]int64, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	all, err := adm.DescribeAllLogDirs(ctx, nil)
	if err != nil {
		t.Logf("fact: log dirs: %v", err)
		return nil, -1
	}
	size, future := map[int32]int64{}, 0
	all.Each(func(d kadm.DescribedLogDir) {
		d.Topics.Each(func(p kadm.DescribedLogDirPartition) {
			if p.Topic == topic {
				size[p.Broker] += p.Size
				if p.IsFuture {
					future++
				}
			}
		})
	})
	return size, future
}

func f3aWhole(t *testing.T, adm *kadm.Client, max time.Duration, topics ...string) bool {
	t.Helper()
	start := time.Now()
	for time.Since(start) < max {
		ok := true
		for _, p := range f3aRead(t, adm, topics...) {
			if p.leader < 0 || len(p.isr) < len(p.replicas) {
				ok = false
			}
		}
		if ok {
			return true
		}
		time.Sleep(3 * time.Second)
	}
	return false
}

func f3aKeys(ps []f3aPart) kadm.TopicsSet {
	s := kadm.TopicsSet{}
	for _, p := range ps {
		if s[p.topic] == nil {
			s[p.topic] = map[int32]struct{}{}
		}
		s[p.topic][p.p] = struct{}{}
	}
	return s
}

func TestF3aFactsDemotion(t *testing.T) {
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	f3aSetup(t)
	for id := 1; id <= 3; id++ {
		f3aRun(t, id, image, false)
	}
	cl, adm := f3aClients(t)
	f3aWaitBrokers(t, adm, 3)
	t.Logf("fact: image %s, 3 brokers up", image)
	f3aFeatures(t, cl, 1, 2, 3)

	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Minute)
	defer cancel()
	for _, name := range []string{"f3a-demo", "f3a-control", "f3a-iso", "f3a-txn"} {
		parts := int32(12)
		if name == "f3a-iso" {
			parts = 3
		}
		if name == "f3a-txn" {
			parts = 1
		}
		if _, err := adm.CreateTopic(ctx, parts, 3, map[string]*string{"min.insync.replicas": ptr("2")}, name); err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
	}
	// 24 000 records of 200 bytes in f3a-demo: bytes to see a copy.
	val := []byte(strings.Repeat("x", 200))
	var recs []*kgo.Record
	for i := 0; i < 24000; i++ {
		recs = append(recs, &kgo.Record{Topic: "f3a-demo", Value: val})
	}
	if err := cl.ProduceSync(ctx, recs...).FirstErr(); err != nil {
		t.Fatalf("produce: %v", err)
	}
	if !f3aWhole(t, adm, 2*time.Minute, "f3a-demo", "f3a-control", "f3a-iso", "f3a-txn") {
		t.Fatalf("the topics are not whole")
	}
	// A group (assigned, revoked and lost are counted) and a transaction left open: facts 8.
	var assigned, revoked, lost atomic.Int32
	gcl, err := kgo.NewClient(kgo.SeedBrokers("localhost:29601", "localhost:29602", "localhost:29603"), kgo.ConsumerGroup("f3a-g"),
		kgo.ConsumeTopics("f3a-demo"), kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		kgo.OnPartitionsAssigned(func(_ context.Context, _ *kgo.Client, m map[string][]int32) { assigned.Add(1) }),
		kgo.OnPartitionsRevoked(func(_ context.Context, _ *kgo.Client, m map[string][]int32) { revoked.Add(1) }),
		kgo.OnPartitionsLost(func(_ context.Context, _ *kgo.Client, m map[string][]int32) { lost.Add(1) }))
	if err != nil {
		t.Fatal(err)
	}
	defer gcl.Close()
	pctx, pcancel := context.WithCancel(ctx)
	defer pcancel()
	go func() {
		for pctx.Err() == nil {
			gcl.PollFetches(pctx)
			gcl.CommitUncommittedOffsets(pctx)
		}
	}()
	tcl, err := kgo.NewClient(kgo.SeedBrokers("localhost:29601", "localhost:29602", "localhost:29603"), kgo.TransactionalID("f3a-tx"), kgo.DefaultProduceTopic("f3a-txn"))
	if err != nil {
		t.Fatal(err)
	}
	defer tcl.Close()
	if err := tcl.BeginTransaction(); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := tcl.ProduceSync(ctx, &kgo.Record{Value: []byte("one")}, &kgo.Record{Value: []byte("two")}).FirstErr(); err != nil {
		t.Fatalf("txn produce: %v", err)
	}
	time.Sleep(8 * time.Second)
	t.Logf("fact: group joined: assigned=%d revoked=%d lost=%d", assigned.Load(), revoked.Load(), lost.Load())
	dg, err := adm.DescribeGroups(ctx, "f3a-g")
	if err != nil {
		t.Fatalf("describe group: %v", err)
	}
	gb := dg["f3a-g"].Coordinator.NodeID
	tx := adm.FindTxnCoordinators(ctx, "f3a-tx")["f3a-tx"].NodeID
	t.Logf("fact8: coordinator of the group on broker %d, of the transaction on broker %d", gb, tx)

	// Facts 3 and 4: broker 1 is demoted from f3a-demo (reorder, then election).
	before := f3aRead(t, adm, "f3a-demo")
	l0, f0 := f3aCounts(before)
	sizes0, fut0 := f3aSizes(t, adm, "f3a-demo")
	req, elect, nre, neo, nleft := f3aDemote(before, map[int32]bool{1: true})
	t.Logf("fact3: before: leaders %v, first replicas %v, bytes per broker %v, future replicas %d; plan: %d reordered, %d election only, %d left", l0, f0, sizes0, fut0, nre, neo, nleft)
	t.Logf("fact3: reorder: %s", f3aAlter(t, adm, req))
	// The order is seen changed (a metadata cache may lag): wait for it, then 15 s more, and read the leaders.
	var mid []f3aPart
	seen := time.Duration(-1)
	rs := time.Now()
	for time.Since(rs) < 40*time.Second {
		mid = f3aRead(t, adm, "f3a-demo")
		c := 0
		for i := range mid {
			if fmt.Sprint(mid[i].replicas) != fmt.Sprint(before[i].replicas) {
				c++
			}
		}
		if c > 0 {
			seen = time.Since(rs).Round(100 * time.Millisecond)
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Logf("fact3: the new order is read after %v (-1ns = not within 40 s)", seen)
	time.Sleep(15 * time.Second)
	mid = f3aRead(t, adm, "f3a-demo")
	lm, fm := f3aCounts(mid)
	sameSet, changed := 0, 0
	for i := range mid {
		a, b := append([]int32(nil), mid[i].replicas...), append([]int32(nil), before[i].replicas...)
		sort.Slice(a, func(x, y int) bool { return a[x] < a[y] })
		sort.Slice(b, func(x, y int) bool { return b[x] < b[y] })
		if fmt.Sprint(a) == fmt.Sprint(b) {
			sameSet++
		}
		if fmt.Sprint(mid[i].replicas) != fmt.Sprint(before[i].replicas) {
			changed++
		}
	}
	lctx, lcancel := context.WithTimeout(ctx, 10*time.Second)
	reassigning, _ := adm.ListPartitionReassignments(lctx, nil)
	lcancel()
	nre2 := 0
	for _, ps := range reassigning {
		nre2 += len(ps)
	}
	t.Logf("fact3: 15 s after the order is read changed, before any election: leaders %v (unchanged: %v), first replicas %v, same set %d/%d, order changed %d, reassignments in progress %d",
		lm, fmt.Sprint(lm) == fmt.Sprint(l0), fm, sameSet, len(mid), changed, nre2)
	t.Logf("fact3: the same order again: %s", f3aAlter(t, adm, req))
	t1 := time.Now()
	t.Logf("fact4: election of the preferred replica: %s", f3aElect(t, adm, elect))
	for time.Since(t1) < time.Minute {
		if l, _ := f3aCounts(f3aRead(t, adm, "f3a-demo")); l[1] == 0 {
			break
		}
		time.Sleep(time.Second)
	}
	after := f3aRead(t, adm, "f3a-demo")
	l1, f1 := f3aCounts(after)
	t.Logf("fact4: %v after the election: leaders %v, first replicas %v (leaders left on broker 1: %d)", time.Since(t1).Round(time.Second), l1, f1, l1[1])
	t.Logf("fact4: election again, nothing to do: %s", f3aElect(t, adm, f3aKeys(after)))
	sizes1, fut1 := f3aSizes(t, adm, "f3a-demo")
	t.Logf("fact3: bytes per broker after: %v (before %v), future replicas %d", sizes1, sizes0, fut1)

	// Fact 7: a topic created after the demotion.
	if _, err := adm.CreateTopic(ctx, 12, 3, map[string]*string{"min.insync.replicas": ptr("2")}, "f3a-new"); err != nil {
		t.Fatalf("create f3a-new: %v", err)
	}
	time.Sleep(3 * time.Second)
	nl, nf := f3aCounts(f3aRead(t, adm, "f3a-new"))
	t.Logf("fact7: topic created after the demotion of broker 1: leaders %v, first replicas %v (broker 1 leads %d of 12)", nl, nf, nl[1])

	// Fact 5, control: the replicas of f3a-control are rotated without election, so the leader is not the preferred replica.
	ctl := f3aRead(t, adm, "f3a-control")
	var creq kadm.AlterPartitionAssignmentsReq
	for _, p := range ctl {
		creq.Assign(p.topic, p.p, []int32{p.replicas[1], p.replicas[0], p.replicas[2]})
	}
	t.Logf("fact5: control topic rotated: %s", f3aAlter(t, adm, creq))

	// Fact 8: the brokers that coordinate the group and the transaction are demoted from the internal topics.
	internal := []string{"__consumer_offsets", "__transaction_state", "f3a-txn"}
	ibefore := f3aRead(t, adm, internal...)
	ireq, ielect, inre, ineo, ileft := f3aDemote(ibefore, map[int32]bool{gb: true, tx: true})
	a0, r0, l0n := assigned.Load(), revoked.Load(), lost.Load()
	t.Logf("fact8: plan on the internal topics: %d reordered, %d election only, %d left; group callbacks before: assigned=%d revoked=%d lost=%d", inre, ineo, ileft, a0, r0, l0n)
	t.Logf("fact8: reorder: %s", f3aAlter(t, adm, ireq))
	t.Logf("fact8: election: %s", f3aElect(t, adm, ielect))
	time.Sleep(20 * time.Second)
	il, _ := f3aCounts(f3aRead(t, adm, internal...))
	dg2, _ := adm.DescribeGroups(ctx, "f3a-g")
	t.Logf("fact8: 20 s after: internal leaders %v; group callbacks assigned=%d revoked=%d lost=%d; group state %s, %d members, coordinator %d",
		il, assigned.Load(), revoked.Load(), lost.Load(), dg2["f3a-g"].State, len(dg2["f3a-g"].Members), dg2["f3a-g"].Coordinator.NodeID)
	te := time.Now()
	t.Logf("fact8: the transaction left open before the demotion, committed after: error %v (%v)", tcl.EndTransaction(ctx, kgo.TryCommit), time.Since(te).Round(time.Millisecond))
	err2 := tcl.BeginTransaction()
	if err2 == nil {
		err2 = tcl.ProduceSync(ctx, &kgo.Record{Value: []byte("three")}).FirstErr()
	}
	if err2 == nil {
		err2 = tcl.EndTransaction(ctx, kgo.TryCommit)
	}
	t.Logf("fact8: a new transaction after the demotion: error %v", err2)

	// Fact 5: at least 300 s with the automatic rebalance active (default: enabled, check every 300 s, 10 %).
	t.Logf("fact5: waiting 310 s, auto.leader.rebalance.enable default (true), check every 300 s")
	w0 := time.Now()
	ctlBackAt := time.Duration(-1)
	maxOn1 := 0
	for time.Since(w0) < 310*time.Second {
		time.Sleep(10 * time.Second)
		d := f3aRead(t, adm, "f3a-demo")
		dl, _ := f3aCounts(d)
		if dl[1] > maxOn1 {
			maxOn1 = dl[1]
		}
		c := f3aRead(t, adm, "f3a-control")
		pref := 0
		for _, p := range c {
			if p.leader == p.replicas[0] {
				pref++
			}
		}
		if pref == len(c) && ctlBackAt < 0 {
			ctlBackAt = time.Since(w0).Round(time.Second)
		}
	}
	t.Logf("fact5: after 310 s: leaders of broker 1 in f3a-demo at most %d (0 = never come back); control topic led by its preferred replica from %v (-1s = never)", maxOn1, ctlBackAt)

	// The undo: the order of before, then election; the order must be identical for each partition.
	var ureq kadm.AlterPartitionAssignmentsReq
	for _, p := range append(append([]f3aPart(nil), before...), ibefore...) {
		ureq.Assign(p.topic, p.p, p.replicas)
	}
	t.Logf("fact3: undo: %s", f3aAlter(t, adm, ureq))
	all := append(append([]f3aPart(nil), before...), ibefore...)
	t.Logf("fact4: undo election: %s", f3aElect(t, adm, f3aKeys(all)))
	time.Sleep(10 * time.Second)
	back := f3aRead(t, adm, "f3a-demo", "__consumer_offsets", "__transaction_state", "f3a-txn")
	idem, leadBack := 0, 0
	byKey := map[string]f3aPart{}
	for _, p := range all {
		byKey[fmt.Sprintf("%s/%d", p.topic, p.p)] = p
	}
	for _, p := range back {
		o := byKey[fmt.Sprintf("%s/%d", p.topic, p.p)]
		if fmt.Sprint(p.replicas) == fmt.Sprint(o.replicas) {
			idem++
		}
		if p.leader == o.replicas[0] {
			leadBack++
		}
	}
	t.Logf("fact3: after the undo: order identical for %d of %d partitions, leader = first replica for %d", idem, len(back), leadBack)

	// Fact 4: preferred replica out of the ISR (node 3 stopped).
	f3aStop(3)
	iso := f3aKeys(f3aRead(t, adm, "f3a-iso"))
	for i := 0; i < 40; i++ {
		out := 0
		for _, p := range f3aRead(t, adm, "f3a-iso") {
			if f3aIn(p.isr, 3) {
				out++
			}
		}
		if out == 0 {
			break
		}
		time.Sleep(3 * time.Second)
	}
	var qreq kadm.AlterPartitionAssignmentsReq
	for _, p := range f3aRead(t, adm, "f3a-iso") {
		o := []int32{3}
		for _, r := range p.replicas {
			if r != 3 {
				o = append(o, r)
			}
		}
		qreq.Assign(p.topic, p.p, o)
	}
	t.Logf("fact4: node 3 stopped, 3 put first: %s", f3aAlter(t, adm, qreq))
	t.Logf("fact4: election while the preferred replica is out of the ISR: %s", f3aElect(t, adm, iso))
	exec.Command("docker", "start", f3aName(3)).Run()
	f3aWaitBrokers(t, adm, 3)
	t.Logf("fact4: node 3 back")
}
