//go:build bench

package recette

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/sasl/plain"

	"koncierge/internal/collector"
)

// Criteria 6 and 7 of the v9 on a real Kafka: Koncierge reads __consumer_offsets (the rebalances and
// the commits of the groups as they are written) and dates a broker that left by the controllers
// (DescribeQuorum). The bench is banc-consoles/offsets: four brokers in KRaft, three of them
// controllers (the voters), the fourth a broker only (an observer), ACLs on, and a SASL listener for
// the account "limited". The image is KC_KAFKA_IMAGE (recette/pass-offsets.sh plays 3.9.2 and
// 4.4.0). The oracles are Kafka itself:
//   - DescribeGroups, polled every 250 ms (the state, the members), and the generation that the
//     clients of franz-go hold (DescribeGroups does not give it);
//   - OffsetFetch, for the offsets committed;
//   - the commits and the clock of the test itself, for their number and their time;
//   - DescribeQuorum, asked without Koncierge, and the time of the docker command that stops a broker;
//   - /proc, for the CPU of the process of Koncierge.
//
// The facts that the run finds out are logged as "fact: ..." lines.

const offsCompose = "../banc-consoles/offsets/compose.yaml"

var (
	offsPlain = []string{"localhost:18111", "localhost:18112", "localhost:18113", "localhost:18114"}
	offsSASL  = []string{"localhost:18121", "localhost:18122", "localhost:18123", "localhost:18124"}
)

// --- the bench ------------------------------------------------------------------------

// offsBench is the bench and a client of its super user (the principal of the plaintext listeners).
type offsBench struct {
	t     *testing.T
	image string
	prod  *kgo.Client // writes to the partition a record names
	adm   *kadm.Client
}

func offsDown() {
	// The containers the tests made by themselves (kc-offsets-c...) hold the network of the bench.
	if out, _ := exec.Command("docker", "ps", "-aq", "--filter", "name=^kc-offsets-c").Output(); len(bytes.TrimSpace(out)) > 0 {
		exec.Command("docker", append([]string{"rm", "-f"}, strings.Fields(string(out))...)...).Run()
	}
	exec.Command("docker", "compose", "-f", offsCompose, "down", "-v").Run()
}

// offsUp starts the bench (one left by an earlier run is removed first) and removes it at the end
// of the test, whatever happens.
func offsUp(t *testing.T) *offsBench {
	t.Helper()
	offsDown()
	t.Cleanup(func() {
		if t.Failed() {
			for _, c := range []string{"kc-offsets-n1", "kc-offsets-n2", "kc-offsets-n3", "kc-offsets-n4"} {
				out, _ := exec.Command("docker", "logs", "--tail", "60", c).CombinedOutput()
				t.Logf("docker logs %s:\n%s", c, out)
			}
		}
		offsDown()
	})
	if out, err := exec.Command("bash", "../banc-consoles/offsets/up.sh").CombinedOutput(); err != nil {
		t.Fatalf("up: %v\n%s", err, out)
	}
	prod, err := kgo.NewClient(kgo.SeedBrokers(offsPlain...), kgo.ClientID("recette-offsets"), kgo.RecordPartitioner(kgo.ManualPartitioner()), kgo.DisableIdempotentWrite())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(prod.Close)
	return &offsBench{t: t, image: env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0"), prod: prod, adm: kadm.NewClient(prod)}
}

// tool runs a tool of Kafka in the first container, through the plaintext listener (a super user).
func (b *offsBench) tool(name string, args ...string) string {
	b.t.Helper()
	cmd := append([]string{"exec", "kc-offsets-n1", "/opt/kafka/bin/" + name, "--bootstrap-server", "kc-offsets-n1:9092"}, args...)
	out, err := exec.Command("docker", cmd...).CombinedOutput()
	if err != nil {
		b.t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return string(out)
}

// limitedACLs gives the account "limited" what Koncierge needs to describe the cluster, and no Read.
func (b *offsBench) limitedACLs() {
	b.t.Helper()
	b.tool("kafka-acls.sh", "--add", "--allow-principal", "User:limited", "--operation", "Describe", "--operation", "DescribeConfigs", "--cluster")
	b.tool("kafka-acls.sh", "--add", "--allow-principal", "User:limited", "--operation", "Describe", "--operation", "DescribeConfigs", "--topic", "*")
	b.tool("kafka-acls.sh", "--add", "--allow-principal", "User:limited", "--operation", "Describe", "--group", "*")
}

// limitedReads says, asking Kafka itself, whether the account "limited" can fetch from the internal
// topic: it gives the first error of a fetch, nil when it reads.
func (b *offsBench) limitedReads() error {
	// A partition that holds records: the one with the most.
	ends, err := b.adm.ListEndOffsets(context.Background(), "__consumer_offsets")
	if err != nil {
		return err
	}
	part, most := int32(0), int64(0)
	ends.Each(func(o kadm.ListedOffset) {
		if o.Offset > most {
			part, most = o.Partition, o.Offset
		}
	})
	cl, err := kgo.NewClient(kgo.SeedBrokers(offsSASL...), kgo.ClientID("recette-limited"), kgo.SASL(plain.Auth{User: "limited", Pass: "limited-banc"}.AsMechanism()),
		kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{"__consumer_offsets": {part: kgo.NewOffset().AtStart()}}))
	if err != nil {
		return err
	}
	defer cl.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for ctx.Err() == nil {
		f := cl.PollFetches(ctx)
		if ctx.Err() != nil {
			break
		}
		if err := f.Err0(); err != nil {
			return err
		}
		if f.NumRecords() > 0 {
			return nil
		}
	}
	return ctx.Err()
}

func (b *offsBench) topic(name string, partitions int32) {
	b.t.Helper()
	r, err := b.adm.CreateTopic(context.Background(), partitions, 3, nil, name)
	if err == nil {
		err = r.Err
	}
	if err != nil {
		b.t.Fatalf("create topic %s: %v", name, err)
	}
}

// produce writes n records, one partition after the other.
func (b *offsBench) produce(topic string, n int, partitions int) {
	b.t.Helper()
	recs := make([]*kgo.Record, n)
	for i := range recs {
		recs[i] = &kgo.Record{Topic: topic, Partition: int32(i % partitions), Value: []byte(fmt.Sprintf("%s-%d", topic, i))}
	}
	if err := b.prod.ProduceSync(context.Background(), recs...).FirstErr(); err != nil {
		b.t.Fatalf("produce on %s: %v", topic, err)
	}
}

// commitAdmin commits the offset at on every partition of a topic for a group that has no member
// (what a tool does): one record in __consumer_offsets by partition.
func (b *offsBench) commitAdmin(group, topic string, partitions int, at int64) error {
	os := kadm.Offsets{topic: map[int32]kadm.Offset{}}
	for p := 0; p < partitions; p++ {
		os[topic][int32(p)] = kadm.Offset{Topic: topic, Partition: int32(p), At: at}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	// A coordinator of 3.9 refuses a topic made a moment ago that it has not heard of yet.
	for {
		rs, err := b.adm.CommitOffsets(ctx, group, os)
		if err != nil {
			return err
		}
		var first error
		rs.EachError(func(o kadm.OffsetResponse) {
			if first == nil {
				first = fmt.Errorf("%s/%d: %w", o.Topic, o.Partition, o.Err)
			}
		})
		if first == nil || !errors.Is(first, kerr.UnknownTopicOrPartition) || ctx.Err() != nil {
			return first
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// committed is what Kafka holds for the group (OffsetFetch), by partition.
func (b *offsBench) committed(group string) map[string]map[int32]int64 {
	b.t.Helper()
	rs, err := b.adm.FetchOffsets(context.Background(), group)
	if err != nil {
		b.t.Fatalf("OffsetFetch %s: %v", group, err)
	}
	out := map[string]map[int32]int64{}
	rs.Each(func(o kadm.OffsetResponse) {
		if o.Err != nil {
			b.t.Fatalf("OffsetFetch %s %s/%d: %v", group, o.Topic, o.Partition, o.Err)
		}
		if out[o.Topic] == nil {
			out[o.Topic] = map[int32]int64{}
		}
		out[o.Topic][o.Partition] = o.At
	})
	return out
}

// --- DescribeQuorum, asked without Koncierge -------------------------------------------

// offsQuorum is the quorum of the controllers as they say it: the leader, and for each voter and
// each observer the last time it fetched the metadata from the leader (ms, 0 when not told).
type offsQuorum struct {
	Leader    int32
	Epoch     int32 // the leader epoch: it moves at every election, the new leader knows nothing of the fetches the old one saw
	Voters    map[int32]int64
	Observers map[int32]int64
}

func (b *offsBench) quorum() (offsQuorum, error) {
	req := kmsg.NewPtrDescribeQuorumRequest()
	t := kmsg.NewDescribeQuorumRequestTopic()
	t.Topic = "__cluster_metadata"
	t.Partitions = append(t.Partitions, kmsg.NewDescribeQuorumRequestTopicPartition())
	req.Topics = append(req.Topics, t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := req.RequestWith(ctx, b.prod)
	if err != nil {
		return offsQuorum{}, err
	}
	q := offsQuorum{Voters: map[int32]int64{}, Observers: map[int32]int64{}}
	for _, rt := range resp.Topics {
		for _, rp := range rt.Partitions {
			q.Leader, q.Epoch = rp.LeaderID, rp.LeaderEpoch
			for _, v := range rp.CurrentVoters {
				q.Voters[v.ReplicaID] = max(v.LastFetchTimestamp, 0)
			}
			for _, o := range rp.Observers {
				q.Observers[o.ReplicaID] = max(o.LastFetchTimestamp, 0)
			}
			return q, nil
		}
	}
	return q, fmt.Errorf("DescribeQuorum: empty answer")
}

// --- the group, watched by Kafka itself ------------------------------------------------

type offsSample struct {
	at      time.Time
	state   string
	members []string // member ids, sorted
}

// offsWatch polls DescribeGroups for a group every 250 ms: what Kafka says of the group, when.
type offsWatch struct {
	mu      sync.Mutex
	samples []offsSample
	cancel  context.CancelFunc
}

func (b *offsBench) watch(group string) *offsWatch {
	ctx, cancel := context.WithCancel(context.Background())
	w := &offsWatch{cancel: cancel}
	b.t.Cleanup(cancel)
	go func() {
		tick := time.NewTicker(250 * time.Millisecond)
		defer tick.Stop()
		for {
			began := time.Now()
			c, cc := context.WithTimeout(ctx, 5*time.Second)
			gs, err := b.adm.DescribeGroups(c, group)
			cc()
			if g, ok := gs[group]; err == nil && ok && g.Err == nil {
				s := offsSample{at: began.Add(time.Since(began) / 2), state: g.State}
				for _, m := range g.Members {
					s.members = append(s.members, m.MemberID)
				}
				sort.Strings(s.members)
				w.mu.Lock()
				w.samples = append(w.samples, s)
				w.mu.Unlock()
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	return w
}

// stableWith is the first sample after since where the group is Stable with n members.
func (w *offsWatch) stableWith(since time.Time, n int) (offsSample, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, s := range w.samples {
		if s.at.After(since) && s.state == "Stable" && len(s.members) == n {
			return s, true
		}
	}
	return offsSample{}, false
}

// rebalancing is the first sample after since where the group is between two generations, and the
// first Stable one that follows.
func (w *offsWatch) rebalancing(since time.Time) (from, to time.Time, ok bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, s := range w.samples {
		if !s.at.After(since) {
			continue
		}
		switch {
		case from.IsZero() && (s.state == "PreparingRebalance" || s.state == "CompletingRebalance"):
			from = s.at
		case !from.IsZero() && s.state == "Stable":
			return from, s.at, true
		}
	}
	return from, to, false
}

// --- consumers of the test --------------------------------------------------------------

// offsMember is a consumer of a classic group (the eager protocol, so that the group stays in
// PreparingRebalance for as long as a member takes to give its partitions up).
type offsMember struct {
	cl    *kgo.Client
	stop  context.CancelFunc
	delay atomic.Int64 // ns that the member takes to revoke its partitions
}

func (b *offsBench) member(group, topic, client string) *offsMember {
	b.t.Helper()
	m := &offsMember{}
	cl, err := kgo.NewClient(kgo.SeedBrokers(offsPlain...), kgo.ClientID(client), kgo.ConsumerGroup(group), kgo.ConsumeTopics(topic),
		kgo.Balancers(kgo.RangeBalancer()), kgo.DisableAutoCommit(), kgo.HeartbeatInterval(time.Second),
		kgo.OnPartitionsRevoked(func(ctx context.Context, _ *kgo.Client, revoked map[string][]int32) {
			if d := time.Duration(m.delay.Load()); d > 0 && len(revoked) > 0 {
				select {
				case <-time.After(d):
				case <-ctx.Done():
				}
			}
		}))
	if err != nil {
		b.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cl, m.stop = cl, cancel
	go func() {
		for ctx.Err() == nil {
			if cl.PollFetches(ctx).IsClientClosed() {
				return
			}
		}
	}()
	b.t.Cleanup(m.close)
	return m
}

// close leaves the group.
func (m *offsMember) close() {
	m.delay.Store(0)
	m.stop()
	m.cl.Close()
}

// meta is the member id and the generation that the client holds.
func (m *offsMember) meta() (string, int32) { return m.cl.GroupMetadata() }

// --- Koncierge --------------------------------------------------------------------------

// How a cluster of the bench is collected: every 2 s, or at the pace of the defaults (30 s for the
// topology, 15 s for the offsets), or every 2 s without the stream of __consumer_offsets.
const (
	offsFast         = "topology_interval: 2s, offsets_interval: 2s, config_interval: 2s"
	offsDefaults     = ""
	offsFastNoStream = offsFast + ", consumer_offsets: false"
)

// offsCluster is the YAML of a cluster of the bench.
func offsCluster(id string, bootstrap []string, collect, extra string) string {
	if collect != "" {
		collect = "    collect: {" + collect + "}\n"
	}
	return fmt.Sprintf("  - id: %s\n    name: %s\n    bootstrap: [%s]\n%s    messages: {enabled: false}\n%s", id, id, strings.Join(bootstrap, ", "), collect, extra)
}

const offsLimitedSASL = "    sasl: {mechanism: PLAIN, username: limited, password: limited-banc}\n"

func offsKoncierge(t *testing.T, clusters ...string) *server {
	t.Helper()
	return start(t, "auth:\n  mode: none\n", strings.Join(clusters, ""))
}

// check runs `koncierge check` on clusters, and gives its output and its exit code.
func offsCheck(t *testing.T, clusters ...string) (string, int) {
	t.Helper()
	cfg := filepath.Join(t.TempDir(), "check.yaml")
	if err := os.WriteFile(cfg, []byte("clusters:\n"+strings.Join(clusters, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "check", "-config", cfg)
	out, _ := cmd.CombinedOutput()
	return string(out), cmd.ProcessState.ExitCode()
}

// offsEvent is an entry of the journal.
type offsEvent struct {
	ID      int64          `json:"id"`
	TsLo    int64          `json:"ts_lo"`
	TsHi    int64          `json:"ts_hi"`
	Type    string         `json:"type"`
	Subject string         `json:"subject"`
	Details map[string]any `json:"details"`
}

func (e offsEvent) num(key string) int64 {
	f, _ := e.Details[key].(float64)
	return int64(f)
}

func (e offsEvent) strs(key string) []string {
	var out []string
	list, _ := e.Details[key].([]any)
	for _, v := range list {
		out = append(out, fmt.Sprint(v))
	}
	return out
}

func (e offsEvent) String() string {
	d, _ := json.Marshal(e.Details)
	return fmt.Sprintf("%s %s ts_lo=%d ts_hi=%d %s", e.Type, e.Subject, e.TsLo, e.TsHi, d)
}

// events reads the journal of a cluster, oldest first.
func offsEvents(c *client, cluster, subject string, types ...string) []offsEvent {
	c.t.Helper()
	var out struct {
		Items []offsEvent `json:"items"`
	}
	q := url.Values{"limit": {"1000"}, "types": {strings.Join(types, ",")}}
	if subject != "" {
		q.Set("subject", subject)
	}
	if status := c.get("/api/v1/clusters/"+cluster+"/events?"+q.Encode(), &out); status != 200 {
		c.t.Fatalf("events of %s: %d", cluster, status)
	}
	sort.SliceStable(out.Items, func(i, j int) bool {
		a, b := out.Items[i], out.Items[j]
		return a.TsHi < b.TsHi || a.TsHi == b.TsHi && a.ID < b.ID
	})
	return out.Items
}

// offsStream is the state of the stream of __consumer_offsets of a cluster, as the summary says it
// (State is empty before the first reading and when the cluster reads none).
func offsStream(c *client, cluster string) collector.StreamHealth {
	c.t.Helper()
	var s struct {
		Collection struct {
			OffsetStream *collector.StreamHealth `json:"offset_stream"`
		} `json:"collection"`
	}
	if c.get("/api/v1/clusters/"+cluster+"/summary", &s) == 200 && s.Collection.OffsetStream != nil {
		return *s.Collection.OffsetStream
	}
	return collector.StreamHealth{}
}

// offsGroupView is the group as GET /groups/{name} says it.
type offsGroupView struct {
	Group struct {
		Type    string `json:"type"`
		State   string `json:"state"`
		Members []struct {
			ID string `json:"id"`
		} `json:"members"`
	} `json:"group"`
}

func offsGroup(c *client, cluster, name string) (offsGroupView, int) {
	c.t.Helper()
	var g offsGroupView
	status := c.get("/api/v1/clusters/"+cluster+"/groups/"+name, &g)
	return g, status
}

func offsCommits(c *client, cluster, group string, limit int) (collector.GroupCommits, int) {
	c.t.Helper()
	var gc collector.GroupCommits
	status := c.get(fmt.Sprintf("/api/v1/clusters/%s/groups/%s/commits?limit=%d", cluster, group, limit), &gc)
	return gc, status
}

// waitDump is waitFor that says what it saw when it gives up.
func waitDump(t *testing.T, what string, timeout time.Duration, cond func() bool, dump func()) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	dump()
	t.Fatalf("timeout waiting for %s", what)
}

// offsDump writes down the state of the stream of a cluster and its journal for a subject (a
// group), for the reader of a failure.
func offsDump(c *client, cluster, subject string) func() {
	return func() {
		c.t.Helper()
		st, _ := json.Marshal(offsStream(c, cluster))
		c.t.Logf("dump: the stream of %s: %s", cluster, st)
		if subject == "" {
			return
		}
		for _, e := range offsEvents(c, cluster, subject, "group_created", "group_state_changed", "group_members_changed", "group_rebalanced", "group_deleted") {
			c.t.Logf("dump: journal of %s on %s: %s", subject, cluster, e)
		}
		status, raw := c.do("GET", "/api/v1/clusters/"+cluster+"/groups/"+subject, nil)
		c.t.Logf("dump: the group %s on %s: %d %s", subject, cluster, status, raw)
	}
}

// offsLive waits for the streams of the clusters to be live.
func offsLive(t *testing.T, c *client, clusters ...string) {
	t.Helper()
	for _, id := range clusters {
		waitFor(t, "the stream of "+id+" to be live", 90*time.Second, func() bool { return offsStream(c, id).State == "live" })
	}
}

// --- the process of Koncierge, in /proc ---------------------------------------------------

// procCPU is the CPU time that a process has used, user and system.
func procCPU(pid int) (time.Duration, error) {
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0, err
	}
	s := string(raw)
	f := strings.Fields(s[strings.LastIndexByte(s, ')')+1:])
	if len(f) < 13 {
		return 0, fmt.Errorf("/proc/%d/stat: %d fields", pid, len(f))
	}
	user, err1 := strconv.ParseInt(f[11], 10, 64)
	system, err2 := strconv.ParseInt(f[12], 10, 64)
	if err1 != nil || err2 != nil {
		return 0, fmt.Errorf("/proc/%d/stat: %q %q", pid, f[11], f[12])
	}
	return time.Duration(user+system) * 10 * time.Millisecond, nil // 100 ticks a second
}

// procMemory gives the resident set of a process and its peak, in MiB.
func procMemory(pid int) (rss, peak int64) {
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0, 0
	}
	for _, line := range strings.Split(string(raw), "\n") {
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		kb, _ := strconv.ParseInt(strings.TrimSuffix(strings.TrimSpace(val), " kB"), 10, 64)
		switch key {
		case "VmRSS":
			rss = kb / 1024
		case "VmHWM":
			peak = kb / 1024
		}
	}
	return rss, peak
}

// offsRun is what the scenarios share.
type offsRun struct {
	t *testing.T
	b *offsBench
	s *server // the Koncierge of the first scenarios
	c *client

	// grant is when Read on __consumer_offsets was given to the account "limited"; deniedCommitsAt
	// when the group den-g last committed before.
	grant           time.Time
	deniedCommitsAt time.Time
}

// TestConsumerOffsetsOnARealKafka plays the scenarios, one after the other, on one bench. A
// scenario that fails does not hide the next ones; `-run 'TestConsumerOffsetsOnARealKafka/rebalance'`
// plays one.
func TestConsumerOffsetsOnARealKafka(t *testing.T) {
	b := offsUp(t)
	b.limitedACLs()
	// The bench is new: no group has ever existed, so the internal topic is not there yet. The first
	// scenario makes it, as the first group of a new cluster does.
	t.Run("fresh", (&offsRun{t: t, b: b}).fresh)
	// main: captured every 2 s; dflt: at the pace of the defaults; limited: an account that may
	// describe and not read the internal topic.
	s := offsKoncierge(t, offsCluster("main", offsPlain, offsFast, ""), offsCluster("dflt", offsPlain, offsDefaults, ""),
		offsCluster("limited", offsSASL, offsFast, offsLimitedSASL))
	r := &offsRun{t: t, b: b, s: s, c: s.client()}
	for _, id := range []string{"main", "dflt", "limited"} {
		waitFor(t, "the first reading of "+id, 90*time.Second, func() bool {
			var sum struct{ Counts struct{ Brokers int } }
			return r.c.get("/api/v1/clusters/"+id+"/summary", &sum) == 200
		})
	}
	offsLive(t, r.c, "main", "dflt")

	t.Run("denied", r.denied)
	t.Run("rebalance", r.rebalance)
	t.Run("commits", r.commits)
	t.Run("kip848", r.kip848)
	t.Run("live", r.live)
	// The next scenarios start a Koncierge of their own: this one is stopped, so that its CPU is not
	// taken from theirs.
	s.cmd.Process.Kill()
	s.cmd.Wait()
	t.Run("restart", r.restart)
	t.Run("cpu", r.cpu)
	t.Run("controller", r.controller)
}
