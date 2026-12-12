//go:build bench

package recette

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

// T4.12 of the v21: what Koncierge says of a real job of Flink and of a real job of Spark that read a
// topic. Neither engine joins a consumer group: each assigns the partitions to its own tasks (assign(),
// no group protocol), so for Kafka a group, if it exists, is Empty with no protocol type and no member:
// Koncierge has a verdict for that, "manual" (judged by the commits, see assign_test.go). What differs
// is what the engine commits, and when:
//   - Flink commits the positions of its source into the group of properties.group.id, when a
//     checkpoint completes (and only then: with no checkpoint it commits nothing, with the default settings of the
//     connector: its auto-commit option is not tried here);
//   - Spark Structured Streaming keeps its offsets in its own checkpoint and commits none to Kafka,
//     whatever kafka.group.id says.
//
// The bench is banc-consoles/engines (one broker; Flink 1.20 and Spark 4.0.1 of the images that are
// here, the jars of the Kafka connector from banc-consoles/engines/jars.sh); recette/pass-engines.sh
// plays 3.9.2 and 4.4.0. The oracle is kafka-consumer-groups.sh in the container of the broker (does the
// group exist, its state, its members, its offsets), asked without Koncierge, and the engines' own
// state (the REST API of Flink, what the print sink wrote, the logs of Spark). The topic is written to
// all the time, so that a job that stopped has a lag that grows.
//
// The facts that the run finds out are logged as "fact: ..." lines.

const (
	engComposeFile = "../banc-consoles/engines/compose.yaml"
	engBroker      = "localhost:18160"
	engKafka       = "kc-engines-k"
	engFlinkJM     = "kc-engines-fjm"
	engFlinkTM     = "kc-engines-ftm"
	engSpark       = "kc-engines-spark"
	engREST        = "http://127.0.0.1:18161"
	engTopic       = "eng-t"
	engParts       = 3
	engRate        = 20 // records a second, on the topic, for the whole run
	engBootGroup   = "eng-boot"

	// engCheckpoint is the interval of the checkpoints of the job of Flink that commits.
	engCheckpoint = 30 * time.Second
	// engLagGap is how far apart two readings of a lag may be (Koncierge's capture and the oracle's
	// are a few seconds apart, and the topic grows by engRate records a second).
	engLagGap = 300
)

func engDown() {
	exec.Command("docker", "compose", "-f", engComposeFile, "--profile", "*", "down", "-v", "--remove-orphans").Run()
}

// engBench is the bench and the producer of the test.
type engBench struct {
	t    *testing.T
	prod *kgo.Client
	adm  *kadm.Client
	fed  atomic.Int64
}

// compose runs docker compose on the bench; env adds variables for the file.
func (b *engBench) compose(timeout time.Duration, env []string, args ...string) string {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", append([]string{"compose", "-f", engComposeFile}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		b.t.Fatalf("docker compose %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// engUp checks the jars, starts the broker, makes the topic and starts the producer that writes to it
// until the end of the test. The bench is removed at the end, whatever happens.
func engUp(t *testing.T) *engBench {
	t.Helper()
	if out, err := exec.Command("bash", "../banc-consoles/engines/jars.sh", "--check").CombinedOutput(); err != nil {
		t.Fatalf("the jars of the Kafka connector are not here (the pass never downloads them, banc-consoles/engines/jars.sh does):\n%s", out)
	}
	engDown()
	b := &engBench{t: t}
	t.Cleanup(func() {
		if t.Failed() {
			for _, c := range []string{engKafka, engFlinkJM, engFlinkTM, engSpark} {
				out, _ := exec.Command("docker", "logs", "--tail", "40", c).CombinedOutput()
				if len(out) > 0 {
					t.Logf("docker logs %s:\n%s", c, out)
				}
			}
		}
		engDown()
	})
	b.compose(4*time.Minute, nil, "up", "-d", "--wait", "--pull", "never", "kafka")
	prod, err := kgo.NewClient(kgo.SeedBrokers(engBroker), kgo.ClientID("recette-engines"), kgo.RecordPartitioner(kgo.ManualPartitioner()), kgo.DisableIdempotentWrite())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(prod.Close)
	b.prod, b.adm = prod, kadm.NewClient(prod)
	r, err := b.adm.CreateTopic(context.Background(), engParts, 1, nil, engTopic)
	if err == nil {
		err = r.Err
	}
	if err != nil {
		t.Fatalf("create topic %s: %v", engTopic, err)
	}
	// The internal topic is made by the first commit, and the stream of Koncierge reads it from there: a
	// group of the bench commits once (it is the only group that the Spark case leaves in Kafka).
	waitFor(t, "a first commit to be taken", 30*time.Second, func() bool {
		rs, err := b.adm.CommitOffsets(context.Background(), engBootGroup, kadm.Offsets{engTopic: {0: {Topic: engTopic, Partition: 0, At: 0}}})
		return err == nil && rs.Error() == nil
	})
	// The backlog, then the stream: engRate records a second until the test ends.
	recs := make([]*kgo.Record, 150)
	for i := range recs {
		recs[i] = &kgo.Record{Topic: engTopic, Partition: int32(i % engParts), Value: []byte(fmt.Sprintf("b%d", i))}
	}
	if err := prod.ProduceSync(context.Background(), recs...).FirstErr(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for i := 0; ; {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			for k := 0; k < engRate/10; k++ {
				prod.Produce(ctx, &kgo.Record{Topic: engTopic, Partition: int32(i % engParts), Value: []byte(fmt.Sprintf("m%d", i))}, nil)
				i++
				b.fed.Add(1)
			}
		}
	}()
	t.Cleanup(func() { cancel(); <-done })
	return b
}

// --- the oracle: kafka-consumer-groups.sh -------------------------------------------------

// engSeen is what Kafka says of a group, asked by its own tool.
type engSeen struct {
	listed    bool
	state     string // Empty, Stable...
	members   int
	parts     int   // the partitions of the topic that have a committed offset
	committed int64 // the sum of the offsets committed
	lag       int64 // the sum of the lags that the tool prints
}

func (s engSeen) String() string {
	if !s.listed {
		return "no such group"
	}
	return fmt.Sprintf("state %s, %d member(s), %d partition(s) with an offset, committed %d, lag %d", s.state, s.members, s.parts, s.committed, s.lag)
}

// tool runs a tool of Kafka in the container of the broker.
func (b *engBench) tool(name string, args ...string) string {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := append([]string{"exec", engKafka, "/opt/kafka/bin/" + name, "--bootstrap-server", engKafka + ":9092"}, args...)
	out, err := exec.CommandContext(ctx, "docker", cmd...).CombinedOutput()
	if err != nil {
		b.t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return string(out)
}

// groups is the list of the groups that Kafka knows.
func (b *engBench) groups() []string {
	b.t.Helper()
	return strings.Fields(b.tool("kafka-consumer-groups.sh", "--list"))
}

// oracle asks Kafka for a group: is it listed, and if it is, its state, its members and its offsets.
func (b *engBench) oracle(group string) engSeen {
	b.t.Helper()
	var s engSeen
	for _, g := range b.groups() {
		s.listed = s.listed || g == group
	}
	if !s.listed {
		return s
	}
	for _, line := range strings.Split(b.tool("kafka-consumer-groups.sh", "--describe", "--group", group), "\n") {
		f := strings.Fields(line)
		if len(f) < 6 || f[0] != group || f[1] != engTopic {
			continue
		}
		cur, err1 := strconv.ParseInt(f[3], 10, 64)
		lag, err2 := strconv.ParseInt(f[5], 10, 64)
		if err1 == nil && err2 == nil {
			s.parts++
			s.committed += cur
			s.lag += lag
		}
	}
	for _, line := range strings.Split(b.tool("kafka-consumer-groups.sh", "--describe", "--group", group, "--state"), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || f[0] != group {
			continue
		}
		// GROUP COORDINATOR (ID) ASSIGNMENT-STRATEGY STATE #MEMBERS: the state is the word before the count.
		s.state = f[len(f)-2]
		s.members, _ = strconv.Atoi(f[len(f)-1])
	}
	return s
}

// --- Koncierge's side ---------------------------------------------------------------------------

// engKoncierge starts Koncierge on the bench: main (with the stream of __consumer_offsets) and, when
// two is true, caps (the same broker read by the captures alone).
func engKoncierge(t *testing.T, two bool) *client {
	t.Helper()
	clusters := []string{offsCluster("main", []string{engBroker}, offsFast, "")}
	ids := []string{"main"}
	if two {
		clusters = append(clusters, offsCluster("caps", []string{engBroker}, offsFastNoStream, ""))
		ids = append(ids, "caps")
	}
	c := offsKoncierge(t, clusters...).client()
	for _, id := range ids {
		waitFor(t, "the first reading of "+id, 90*time.Second, func() bool {
			var sum struct{ Counts struct{ Brokers int } }
			return c.get("/api/v1/clusters/"+id+"/summary", &sum) == 200
		})
	}
	offsLive(t, c, "main")
	return c
}

// engIssues says which problems a cluster raises, and on what.
func engIssues(c *client, cluster string) string {
	c.t.Helper()
	var issues issuesOut
	c.get("/api/v1/clusters/"+cluster+"/issues", &issues)
	var out []string
	for _, it := range issues.Items {
		var names []string
		for _, i := range it.Items {
			names = append(names, i.Name)
		}
		out = append(out, fmt.Sprintf("%s on %v", it.Kind, names))
	}
	return "problems: " + strings.Join(out, ", ")
}

// engNear says whether Koncierge's lag for a group is the one of the oracle, within engLagGap.
func engNear(g asgGroup, k engSeen) bool {
	return g.Lag != nil && *g.Lag-k.lag <= engLagGap && k.lag-*g.Lag <= engLagGap
}

// --- Flink ------------------------------------------------------------------------------------------

type engFlinkJob struct {
	ID    string `json:"jid"`
	State string `json:"state"`
}

func engFlinkJobs(t *testing.T) []engFlinkJob {
	t.Helper()
	resp, err := http.Get(engREST + "/jobs/overview")
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	var out struct {
		Jobs []engFlinkJob `json:"jobs"`
	}
	json.NewDecoder(resp.Body).Decode(&out)
	return out.Jobs
}

func engFlinkState(t *testing.T, id string) string {
	for _, j := range engFlinkJobs(t) {
		if j.ID == id {
			return j.State
		}
	}
	return ""
}

// flinkSubmit runs the SQL job of banc-consoles/engines/flink-job.sql in the SQL client of the job
// manager and gives its id once it runs. checkpoints false leaves the job without checkpoint.
func (b *engBench) flinkSubmit(group string, checkpoints bool) string {
	b.t.Helper()
	raw, err := os.ReadFile("../banc-consoles/engines/flink-job.sql")
	if err != nil {
		b.t.Fatal(err)
	}
	checkpoint := ""
	if checkpoints {
		checkpoint = fmt.Sprintf("SET 'execution.checkpointing.interval' = '%ds';", int(engCheckpoint.Seconds()))
	}
	sql := strings.NewReplacer("__GROUP__", group, "__CHECKPOINT__", checkpoint).Replace(string(raw))
	file := filepath.Join(b.t.TempDir(), group+".sql")
	if err := os.WriteFile(file, []byte(sql), 0o600); err != nil {
		b.t.Fatal(err)
	}
	if out, err := exec.Command("docker", "cp", file, engFlinkJM+":/tmp/"+group+".sql").CombinedOutput(); err != nil {
		b.t.Fatalf("docker cp: %v\n%s", err, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, "docker", "exec", engFlinkJM, "/opt/flink/bin/sql-client.sh", "-f", "/tmp/"+group+".sql").CombinedOutput()
	m := regexp.MustCompile(`Job ID: ([0-9a-f]{32})`).FindSubmatch(out)
	if err != nil || m == nil {
		b.t.Fatalf("the SQL client did not submit the job: %v\n%s", err, out)
	}
	id := string(m[1])
	waitFor(b.t, "the job of "+group+" to run", 2*time.Minute, func() bool { return engFlinkState(b.t, id) == "RUNNING" })
	return id
}

// flinkCancel cancels a job and waits for it to be cancelled.
func (b *engBench) flinkCancel(id string) {
	b.t.Helper()
	req, _ := http.NewRequest(http.MethodPatch, engREST+"/jobs/"+id+"?mode=cancel", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	waitFor(b.t, "the job to be cancelled", time.Minute, func() bool { return engFlinkState(b.t, id) == "CANCELED" })
}

// printed is how many records a job of Flink has written to the standard output of the task manager
// (the print sink, named by the group): the proof that it reads.
func (b *engBench) printed(group string) int {
	b.t.Helper()
	out, _ := exec.Command("docker", "logs", engFlinkTM).CombinedOutput()
	return bytes.Count(out, []byte(group+":"))
}

// TestFlinkOnARealKafka: a job of Flink with checkpoints, running and then cancelled, and a job of
// Flink without checkpoint; see the steps.
func TestFlinkOnARealKafka(t *testing.T) {
	const group, bare = "flink-job", "flink-nochk"
	b := engUp(t)
	c := engKoncierge(t, true)
	b.compose(4*time.Minute, nil, "--profile", "flink", "up", "-d", "--wait", "--pull", "never", "flink-jm", "flink-tm")
	job := b.flinkSubmit(group, true)
	var cancelled time.Time
	var kLast engSeen

	// running: the group of the job exists for Kafka after its first checkpoint, Empty with no member, its
	// offsets advance at each checkpoint, and Koncierge says the same: manual, active, the lag of the oracle.
	ok := t.Run("running", func(t *testing.T) {
		waitFor(t, "Kafka to list "+group+" (the first checkpoint)", 3*time.Minute, func() bool { return b.oracle(group).listed })
		k := b.oracle(group)
		t.Logf("fact: Flink, running, after its first checkpoint: Kafka says %s", k)
		if k.state != "Empty" || k.members != 0 || k.parts != engParts {
			t.Errorf("Kafka says %s, want Empty, no member and an offset on the %d partitions", k, engParts)
		}
		for _, cluster := range []string{"main", "caps"} {
			waitDump(t, group+" to be manual and active on "+cluster, 3*time.Minute, func() bool {
				g := asgSummary(c, cluster, group)
				return g.Coordination == "manual" && g.Active == "active"
			}, offsDump(c, cluster, group))
			g := asgSummary(c, cluster, group)
			t.Logf("fact: Flink, running, on %s: %s", cluster, g)
			if g.Members != 0 || g.ProtocolType != "" || g.LastAdvance == 0 {
				t.Errorf("%s on %s: %s, want no member, no protocol type, a last advance", group, cluster, g)
			}
		}
		// The lag of Koncierge is the one of Kafka (the capture and the oracle are a few seconds apart).
		for _, cluster := range []string{"main", "caps"} {
			var g asgGroup
			var k engSeen
			waitFor(t, "the lag of "+group+" on "+cluster+" to be the one of Kafka", 90*time.Second, func() bool {
				k = b.oracle(group)
				g = asgSummary(c, cluster, group)
				return engNear(g, k)
			})
			t.Logf("fact: Flink, running, lag on %s: Koncierge %v, Kafka %d (the checkpoints are every %s, the topic is written at %d a second)", cluster, *g.Lag, k.lag, engCheckpoint, engRate)
		}
		// The offsets advance: another checkpoint moves them.
		before := b.oracle(group).committed
		var after engSeen
		waitFor(t, "the offsets of "+group+" to advance in Kafka", 3*time.Minute, func() bool { after = b.oracle(group); return after.committed > before })
		t.Logf("fact: Flink, running: the committed offsets went from %d to %d", before, after.committed)
		// Never stopped, never inactive while it commits.
		for end := time.Now().Add(40 * time.Second); time.Now().Before(end); time.Sleep(4 * time.Second) {
			for _, cluster := range []string{"main", "caps"} {
				if asgStopped(c, cluster, group) {
					t.Errorf("%s on %s is told stopped with lag while it commits", group, cluster)
				}
				if g := asgSummary(c, cluster, group); g.Active != "active" {
					t.Errorf("%s on %s: %s, want active", group, cluster, g)
				}
			}
		}
		// The list and the readers of the topic say the same.
		for _, cluster := range []string{"main", "caps"} {
			if g, found := asgList(c, cluster, group); !found || g.Coordination != "manual" || g.Active != "active" {
				t.Errorf("list of %s: %s (found %v), want manual and active", cluster, g, found)
			}
			if g, found := asgReader(c, cluster, engTopic, group); !found || g.Coordination != "manual" || g.Active != "active" {
				t.Errorf("readers of %s on %s: %s (found %v), want manual and active", engTopic, cluster, g, found)
			}
		}
	})
	if !ok {
		return
	}

	// cancelled: the job is cancelled (no last checkpoint). Its group stays for Kafka, Empty, with the
	// last offsets committed, and they do not move any more.
	ok = t.Run("cancel", func(t *testing.T) {
		cancelled = time.Now()
		b.flinkCancel(job)
		time.Sleep(6 * time.Second) // the captures and the stream have seen the last commit
		kLast = b.oracle(group)
		t.Logf("fact: Flink, cancelled: Kafka says %s", kLast)
		if !kLast.listed || kLast.state != "Empty" || kLast.members != 0 {
			t.Errorf("Kafka says %s after the cancel, want the group still there, Empty, no member", kLast)
		}
		time.Sleep(10 * time.Second)
		if k := b.oracle(group); k.committed != kLast.committed {
			t.Errorf("the offsets of %s moved after the cancel: %d, then %d", group, kLast.committed, k.committed)
		}
	})
	if !ok {
		return
	}

	// nochk: a job of Flink with no checkpoint reads the topic (its sink prints, and keeps printing) and
	// commits nothing with the default settings of the connector (its auto-commit option is not tried): Kafka has no
	// such group. Koncierge is asked what it shows of it. The job runs
	// while the window of the first one goes by.
	t.Run("nochk", func(t *testing.T) {
		id := b.flinkSubmit(bare, false)
		waitFor(t, bare+" to print records", 2*time.Minute, func() bool { return b.printed(bare) > 0 })
		first := b.printed(bare)
		time.Sleep(75 * time.Second) // more than two intervals of the other job's checkpoints
		second := b.printed(bare)
		k := b.oracle(bare)
		t.Logf("fact: Flink without checkpoint: the job printed %d records, then %d 75 s later; Kafka says %s; the groups of Kafka: %v", first, second, k, b.groups())
		if second <= first {
			t.Errorf("%s does not read any more: %d records printed, then %d", bare, first, second)
		}
		if k.listed {
			t.Errorf("limit T4.12: a job of Flink with no checkpoint commits nothing, but Kafka lists %s: %s", bare, k)
		}
		for _, cluster := range []string{"main", "caps"} {
			g, found := asgList(c, cluster, bare)
			status, _ := c.do("GET", "/api/v1/clusters/"+cluster+"/groups/"+bare, nil)
			t.Logf("fact: Flink without checkpoint, on %s: the list shows the group: %v (%s), the page of the group answers %d; %s", cluster, found, g, status, engIssues(c, cluster))
			if found != k.listed {
				t.Errorf("Koncierge on %s lists %s: %v, Kafka: %v", cluster, bare, found, k.listed)
			}
		}
		// While the other group is in its window, Koncierge still says it active: the window is 5 minutes.
		g := asgSummary(c, "main", group)
		t.Logf("fact: Flink, %s after the cancel: %s", time.Since(cancelled).Round(time.Second), g)
		b.flinkCancel(id)
	})

	// window: five minutes after the last commit (the floor of the window of a manual group) the group of
	// the job that was cancelled is inactive and told stopped with lag, the lag grows with the
	// topic and Kafka's offsets have not moved.
	t.Run("window", func(t *testing.T) {
		last := asgSummary(c, "main", group).LastAdvance
		if last == 0 {
			t.Fatalf("%s on main has no last advance", group)
		}
		lastAt := time.UnixMilli(last)
		t.Logf("fact: Flink: the last commit was seen on main %s before the cancel", cancelled.Sub(lastAt).Round(time.Second))
		if lastAt.After(cancelled.Add(2*time.Second)) || lastAt.Before(cancelled.Add(-engCheckpoint-15*time.Second)) {
			t.Errorf("last advance at %s, the job was cancelled at %s with checkpoints every %s", lastAt.Format("15:04:05"), cancelled.Format("15:04:05"), engCheckpoint)
		}
		for _, cluster := range []string{"main", "caps"} {
			waitDump(t, group+" to be inactive on "+cluster, max(time.Until(lastAt.Add(asgFloor+2*time.Minute)), 30*time.Second),
				func() bool { return asgSummary(c, cluster, group).Active == "inactive" }, offsDump(c, cluster, group))
			since := time.Since(lastAt)
			t.Logf("fact: Flink, %s after its last commit, on %s: %s", since.Round(time.Second), cluster, asgSummary(c, cluster, group))
			if since < asgFloor-3*time.Second {
				t.Errorf("%s inactive on %s %s after its last commit, before the floor of %s", group, cluster, since, asgFloor)
			}
		}
		waitFor(t, "the problem stopped_with_lag on "+group, 30*time.Second, func() bool { return asgStopped(c, "main", group) && asgStopped(c, "caps", group) })
		k := b.oracle(group)
		t.Logf("fact: Flink, stopped: Kafka says %s", k)
		if k.committed != kLast.committed || k.members != 0 || k.lag <= 0 {
			t.Errorf("Kafka says %s, the offsets were %d at the cancel: want them there still, no member and a lag", k, kLast.committed)
		}
		for _, cluster := range []string{"main", "caps"} {
			g := asgSummary(c, cluster, group)
			t.Logf("fact: Flink, stopped, on %s: %s", cluster, g)
			if g.Coordination != "manual" || g.Members != 0 || g.Lag == nil || *g.Lag <= 0 || !engNear(g, k) {
				t.Errorf("%s on %s: %s, Kafka says lag %d: want manual, no member and a lag", group, cluster, g, k.lag)
			}
			if rd, found := asgReader(c, cluster, engTopic, group); !found || rd.Active != "inactive" {
				t.Errorf("readers of %s on %s: %s (found %v), want inactive", engTopic, cluster, rd, found)
			}
		}
	})
}

// --- Spark --------------------------------------------------------------------------------------

// sparkRun starts the query of Spark (spark-submit in the container spark, banc-consoles/engines/spark-job.py)
// with a group and, when it is not empty, a second option of the source (name=value).
func (b *engBench) sparkRun(group, option string) {
	b.t.Helper()
	exec.Command("docker", "volume", "rm", "-f", "kc-engines_spark-checkpoint").Run()
	b.compose(3*time.Minute, []string{"KC_SPARK_GROUP=" + group, "KC_SPARK_OPTION=" + option}, "--profile", "spark", "up", "-d", "--pull", "never", "spark")
}

func (b *engBench) sparkStop() {
	b.compose(2*time.Minute, nil, "--profile", "spark", "rm", "-sfv", "spark")
}

func (b *engBench) sparkLogs() string {
	out, _ := exec.Command("docker", "logs", engSpark).CombinedOutput()
	return string(out)
}

// sparkOffsets is the sum of the offsets that Spark keeps for the topic in its checkpoint (the last line of its
// latest file of offsets, {"topic":{"partition":offset,...}}) and that line; the sum is -1 when there is none yet.
func (b *engBench) sparkOffsets() (sum int64, line string) {
	out, _ := exec.Command("docker", "exec", engSpark, "sh", "-c", "f=$(ls /tmp/spark-checkpoint/offsets | grep -E '^[0-9]+$' | sort -n | tail -1); tail -1 /tmp/spark-checkpoint/offsets/$f").CombinedOutput()
	line = strings.TrimSpace(string(out))
	var parsed map[string]map[string]int64
	if json.Unmarshal([]byte(line), &parsed) != nil || len(parsed[engTopic]) == 0 {
		return -1, line
	}
	for _, off := range parsed[engTopic] {
		sum += off
	}
	return sum, line
}

// sparkRead is the largest number of records that a micro-batch of the query has read (numInputRows of its
// progress reports).
func (b *engBench) sparkRead() int {
	best := 0
	for _, m := range regexp.MustCompile(`"numInputRows" : (\d+)`).FindAllStringSubmatch(b.sparkLogs(), -1) {
		n, _ := strconv.Atoi(m[1])
		best = max(best, n)
	}
	return best
}

// TestSparkOnARealKafka: a query of Structured Streaming that reads the topic with a fixed kafka.group.id.
// Spark commits nothing to Kafka: the verdict of the step is what Kafka and Koncierge say of that.
func TestSparkOnARealKafka(t *testing.T) {
	const group = "spark-job"
	b := engUp(t)
	c := engKoncierge(t, false)
	// The group of the first commit goes: no group of Kafka reads the topic, as on a cluster where Spark is alone.
	b.tool("kafka-consumer-groups.sh", "--delete", "--group", engBootGroup)
	waitFor(t, "Koncierge to forget "+engBootGroup, 90*time.Second, func() bool { _, found := asgList(c, "main", engBootGroup); return !found })

	// plain: the query reads, with the group fixed. Kafka has no such group, and Koncierge shows none.
	t.Run("plain", func(t *testing.T) {
		b.sparkRun(group, "")
		waitFor(t, "the query of Spark to read records", 4*time.Minute, func() bool { return b.sparkRead() > 0 })
		first := b.sparkRead()
		var sum0 int64
		var line0 string
		waitFor(t, "the checkpoint of Spark to hold offsets of "+engTopic, 60*time.Second, func() bool {
			sum0, line0 = b.sparkOffsets()
			return sum0 > 0
		})
		// Several micro-batches (every 10 s), and long enough for a commit of any kind to be seen.
		time.Sleep(90 * time.Second)
		t.Logf("fact: Spark with kafka.group.id=%s: the query read %d records in its largest micro-batch (it was %d at first)", group, b.sparkRead(), first)
		if out, _ := exec.Command("docker", "ps", "-q", "--filter", "name=^"+engSpark+"$").Output(); len(bytes.TrimSpace(out)) == 0 {
			t.Fatalf("the query of Spark ended:\n%.1500s", b.sparkLogs())
		}
		k := b.oracle(group)
		t.Logf("fact: Spark: Kafka says %s; the groups of Kafka: %v", k, b.groups())
		if k.listed {
			t.Errorf("limit T4.12: Spark commits nothing to Kafka, but Kafka lists %s: %s", group, k)
		}
		// What Spark keeps instead: its own offsets, in its checkpoint, which must have moved during the window (the
		// query read all the time, so that "nothing in Kafka" is not "nothing read").
		sum1, line1 := b.sparkOffsets()
		t.Logf("fact: Spark keeps its offsets in its checkpoint, not in Kafka: %s (their sum was %d at first: %s, and is %d after the window)", line1, sum0, line0, sum1)
		if sum1 <= sum0 {
			t.Errorf("Spark did not read during the window: the sum of the offsets of its checkpoint for %s was %d at first (%s) and %d after it (%s)", engTopic, sum0, line0, sum1, line1)
		}
		g, found := asgList(c, "main", group)
		status, _ := c.do("GET", "/api/v1/clusters/main/groups/"+group, nil)
		t.Logf("fact: Spark, on Koncierge: the list shows the group: %v (%s), the page of the group answers %d; %s", found, g, status, engIssues(c, "main"))
		if found != k.listed {
			t.Errorf("Koncierge lists %s: %v, Kafka: %v", group, found, k.listed)
		}
		// limit T4.12: Spark reads the topic and says nothing to Kafka, so for Koncierge nobody reads it: it
		// raises no_reader on a topic that a live query reads. The pass states the behaviour as it is; the day
		// Koncierge finds another way to see the reader, it fails here.
		var issues issuesOut
		c.get("/api/v1/clusters/main/issues", &issues)
		noReader := itemSet(issues.of("no_reader"))[engTopic]
		if !noReader {
			t.Errorf("limit T4.12: Koncierge was to raise no_reader on %s, which only Spark reads (it commits nothing); %s", engTopic, engIssues(c, "main"))
		}
		t.Logf("fact: limit T4.12: Spark has no group in Kafka (it commits nothing, whatever kafka.group.id says) and reads %s all the same, so Koncierge, which sees readers by the groups of Kafka, raises no_reader on it (raised: %v): a topic that a live query of Spark reads looks unread", engTopic, noReader)
		b.sparkStop()
	})

	// option: the only option of the source that would commit is enable.auto.commit, which Spark 4.0.1
	// refuses: the query ends at its start, and Kafka still has no group.
	t.Run("option", func(t *testing.T) {
		b.sparkRun(group, "kafka.enable.auto.commit=true")
		waitFor(t, "the query of Spark to refuse the option", 3*time.Minute, func() bool {
			return strings.Contains(b.sparkLogs(), "Kafka option 'enable.auto.commit' is not supported")
		})
		t.Logf("fact: Spark with kafka.enable.auto.commit=true: refused, \"Kafka option 'enable.auto.commit' is not supported\" (no option of the Kafka source commits the offsets)")
		if k := b.oracle(group); k.listed {
			t.Errorf("Kafka lists %s: %s", group, k)
		}
		b.sparkStop()
	})
}
