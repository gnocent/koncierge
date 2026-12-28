//go:build bench

package recette

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
)

// The v18, B6 (criterion 7): another Kafka cluster answers at the address of the one Koncierge follows, on real
// brokers (recette/pass-clusterid.sh plays 3.9.2 then 4.4.0). Two containers of one broker each (KRaft), A then B,
// published on the same host port one after the other, with two cluster ids that the test chooses:
//
//  1. Koncierge follows A (actions on, approval of the offsets family, two local accounts); a topic of three
//     partitions with messages, a group with commits; after a few captures the answers of the API at a past date
//     (summary, topics, groups, map, brokers, issues) are noted;
//  2. a preview of topic.create is prepared (its fingerprint kept), and a reset of the offsets of the group is
//     asked by one operator and left pending, with the preview of the other operator noted;
//  3. A is stopped, B starts at the same address (another id, a topic of the same name, the same group with
//     other commits, a topic of its own);
//  4. the problem cluster_changed is read under two cycles of topology, with the two ids; the execution of the
//     prepared plan, a new preview, a new execution of the reset and the approval of the pending request answer 409
//     cluster_changed; what B holds (topics, offsets of the group, end offsets) read on B, by the tools of its container
//     and by a client, is what it was; the answers at the past date are those of step 1; the live screens do not show B (the group page, read all along from B's first answer, holds A's commits and ends
//     and never B's, which B holds from its first answer);
//     no capture is dated after the first reading of B, no point of the series either;
//  5. B is stopped, A starts again at the same address: the problem falls, the collection starts again, one
//     collection_gap covers the interval, still no capture nor point of the series in it, the answers at the past
//     date are still those of step 1, and the pending request is still pending.
//
// The v18, B8d adds to this the proof of the single guard (criterion 7, point 5 of the frame): B carries a marker in
// all that is its own, A and B make two round trips A -> B -> A in the same pass, and each return of A shows that
// nothing of B was kept:
//
//   - B holds a topic, a group with commits and a configuration of the topic of A's name (retention.ms) that carry the
//     marker (cidMark, cidRetentionB); the broker of the bench has no authorizer, so no ACL;
//   - after the return and two cycles of topology: no file of the history of the cluster (every sqlite file, every
//     table, every column, text or blob, and the raw bytes of every file and of its -wal) holds the marker; nor the
//     answers of the API (summary, topics, groups, configuration of the topic, security, search, and the past dates of
//     the interval); the topic of A's name shows A's configuration; the journal holds no event dated from B's first
//     answer to two cycles after the return, but one collection_gap, and no change of configuration at all;
//   - a capture is stored and dated after the return of A (the open point of B8c);
//   - while B answers, the broker of B logs the requests (kafka.request.logger at TRACE, mounted as a log4j
//     configuration): from the problem on, Koncierge asks it its id and nothing else.
//
// The second test measures the delay of the detection and of the fall of the problem at the defaults of the
// collection (30 s of topology), three round trips.

const (
	cidCluster = "cid"
	cidPort    = 18260
	cidNameA   = "kc-cid-a"
	cidNameB   = "kc-cid-b"
	cidIDA     = "XOaVrRHy0SQ1rIA795_g1A"
	cidIDB     = "plHg9MEjvJVIBRgYho3xiw"
	cidTopic   = "cid-t"
	cidGroup   = "cid-grp"
	cidNew     = "cid-new"
	// What B holds of its own carries a marker that nothing else says by chance: a run of letters and hexadecimal digits
	// in the name of its topic and of its group, a retention.ms that no default is (A's is not the default either).
	cidMark       = "kcmark-9f3c1e7a52d84b60"
	cidOnlyB      = "cid-b-only-" + cidMark
	cidGroupB     = "cid-grp-b-" + cidMark
	cidRetentionA = "86400000"
	cidRetentionB = "48611773"
	cidMarkPrefix = "kcmark"
	cidBrokerLogs = "/opt/kafka/logs/kafka-request.log"
	// cidMargin is how long after the API shows the problem a request of Koncierge to the broker of B is still not
	// judged. The model is that a cycle in flight reads B and is then refused; the problem is read by the test up to
	// 0.2 s after it is raised, and the broker logs a request when it completes, which for a client reconnecting to a
	// replaced broker is up to some seconds after it was queued (the longest seen in the passes: 2.9 s). 5 s covers
	// that and no more: what comes later is the collector with the problem standing, and is judged.
	cidMargin   = 5 * time.Second
	cidClientID = "koncierge" // the client id of Koncierge on the brokers (the default of the configuration)
	cidCycle    = 2 * time.Second
	// cidDefaultCycle is the cycle of topology of a Koncierge that is not set short (collect.topology_interval).
	cidDefaultCycle = 30 * time.Second
)

var cidAddr = fmt.Sprintf("127.0.0.1:%d", cidPort)

// cidProps is the server.properties of a broker of the bench (one node in KRaft); the tools of the container use
// INTERNAL, Koncierge and the test EXTERNAL, published on the host.
func cidProps(t *testing.T, image string) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "kc-cid-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	props := fmt.Sprintf(`node.id=1
process.roles=broker,controller
controller.quorum.voters=1@localhost:9094
controller.listener.names=CONTROLLER
listeners=EXTERNAL://:%[1]d,INTERNAL://:9092,CONTROLLER://:9094
advertised.listeners=EXTERNAL://localhost:%[1]d,INTERNAL://localhost:9092
listener.security.protocol.map=EXTERNAL:PLAINTEXT,INTERNAL:PLAINTEXT,CONTROLLER:PLAINTEXT
inter.broker.listener.name=INTERNAL
offsets.topic.replication.factor=1
transaction.state.log.replication.factor=1
transaction.state.log.min.isr=1
group.initial.rebalance.delay.ms=0
auto.create.topics.enable=false
log.dirs=/tmp/kraft-logs
`, cidPort)
	path := filepath.Join(dir, "server.properties")
	if err := os.WriteFile(path, []byte(props), 0o644); err != nil {
		t.Fatal(err)
	}
	cidLogConfig(t, image, dir)
	return path
}

// cidLogConfig writes, next to the server.properties, the log configuration of the image with the request logger at
// TRACE (log4j 1 properties up to 3.x, log4j 2 yaml from 4.x): the broker then writes every request it answers, with
// its client id and its body, in kafka-request.log. The container mounts it where its wrapper reads the configurations.
func cidLogConfig(t *testing.T, image, dir string) {
	t.Helper()
	for _, f := range []struct{ src, name, from, to string }{
		{"/etc/kafka/docker/log4j2.yaml", "log4j2.yaml", "level: WARN", "level: TRACE"},
		{"/etc/kafka/docker/log4j.properties", "log4j.properties", "log4j.logger.kafka.request.logger=WARN", "log4j.logger.kafka.request.logger=TRACE"},
	} {
		out, err := exec.Command("docker", "run", "--rm", "--pull", "never", "--entrypoint", "cat", image, f.src).Output()
		if err != nil {
			continue
		}
		text := string(out)
		if f.name == "log4j2.yaml" {
			// The first "level: WARN" after the name of the request logger.
			i := strings.Index(text, "name: kafka.request.logger")
			j := strings.Index(text[max(i, 0):], f.from)
			if i < 0 || j < 0 {
				t.Fatalf("%s of %s: no request logger at WARN", f.src, image)
			}
			text = text[:i+j] + f.to + text[i+j+len(f.from):]
		} else {
			if !strings.Contains(text, f.from) {
				t.Fatalf("%s of %s: no request logger at WARN", f.src, image)
			}
			text = strings.Replace(text, f.from, f.to, 1)
		}
		if err := os.WriteFile(filepath.Join(dir, f.name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Fatalf("%s holds no log configuration to read", image)
}

func cidRemove() {
	exec.Command("docker", "rm", "-f", "-v", cidNameA, cidNameB).Run()
}

// cidRun creates and starts a broker container (the image is never pulled).
func cidRun(t *testing.T, name, image, props, id string) {
	t.Helper()
	args := []string{"run", "-d", "--pull", "never", "--name", name,
		"-p", fmt.Sprintf("127.0.0.1:%d:%d", cidPort, cidPort),
		"-v", props + ":/mnt/shared/config/server.properties:ro"}
	for _, f := range []string{"log4j2.yaml", "log4j.properties"} {
		if _, err := os.Stat(filepath.Join(filepath.Dir(props), f)); err == nil {
			args = append(args, "-v", filepath.Join(filepath.Dir(props), f)+":/mnt/shared/config/"+f+":ro")
		}
	}
	args = append(args, "-e", "CLUSTER_ID="+id, "-e", "KAFKA_HEAP_OPTS=-Xms256m -Xmx256m", image)
	out, err := exec.Command("docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker run %s: %v\n%s", name, err, out)
	}
}

func cidDocker(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
		t.Fatalf("docker %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// cidAdmin gives a client of the broker at the address, closed with the test.
func cidAdmin(t *testing.T) (*kgo.Client, *kadm.Client) {
	t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(cidAddr), kgo.RecordPartitioner(kgo.ManualPartitioner()), kgo.RequestRetries(1))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return cl, kadm.NewClient(cl)
}

// cidAnswers waits for the broker at the address to answer a metadata request with the cluster id wanted, and gives
// the date of the first answer.
func cidAnswers(t *testing.T, id string, timeout time.Duration) time.Time {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var last string
	for time.Now().Before(deadline) {
		cl, err := kgo.NewClient(kgo.SeedBrokers(cidAddr), kgo.RequestRetries(0))
		if err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			md, err := kadm.NewClient(cl).Metadata(ctx)
			cancel()
			cl.Close()
			if err == nil && md.Cluster == id {
				return time.Now()
			}
			if err != nil {
				last = err.Error()
			} else {
				last = "cluster " + md.Cluster
			}
		}
		time.Sleep(400 * time.Millisecond)
	}
	t.Fatalf("no broker answers at %s for the cluster %s within %s (last: %s)", cidAddr, id, timeout, last)
	return time.Time{}
}

// cidFill creates the topic (and the extra one), writes perPart messages to each partition and commits `commit` for
// the group on each partition of the topic. retention is the retention.ms of the topic. The extra topic, when there
// is one, is read by a second group (ownGroup, one commit on its only partition).
func cidFill(t *testing.T, parts int32, perPart int, commit int64, extra, retention, ownGroup string) {
	t.Helper()
	cl, adm := cidAdmin(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	topics := []struct {
		name  string
		parts int32
	}{{cidTopic, parts}}
	if extra != "" {
		topics = append(topics, struct {
			name  string
			parts int32
		}{extra, 1})
	}
	for _, tp := range topics {
		configs := map[string]*string{}
		if tp.name == cidTopic {
			configs["retention.ms"] = &retention
		}
		waitFor(t, "the creation of "+tp.name, time.Minute, func() bool {
			_, err := adm.CreateTopic(ctx, tp.parts, 1, configs, tp.name)
			return err == nil || errors.Is(err, kerr.TopicAlreadyExists)
		})
	}
	for _, tp := range topics {
		for p := int32(0); p < tp.parts; p++ {
			for i := 0; i < perPart; i++ {
				rec := &kgo.Record{Topic: tp.name, Partition: p, Value: []byte(fmt.Sprintf("%s-%d-%d", tp.name, p, i))}
				waitFor(t, "a message on "+tp.name, time.Minute, func() bool { return cl.ProduceSync(ctx, rec).FirstErr() == nil })
			}
		}
	}
	offs := kadm.Offsets{}
	for p := int32(0); p < parts; p++ {
		offs.Add(kadm.Offset{Topic: cidTopic, Partition: p, At: commit, LeaderEpoch: -1})
	}
	waitFor(t, "the commits of the group", time.Minute, func() bool {
		res, err := adm.CommitOffsets(ctx, cidGroup, offs)
		return err == nil && res.Error() == nil
	})
	if ownGroup != "" {
		own := kadm.Offsets{}
		own.Add(kadm.Offset{Topic: extra, Partition: 0, At: 1, LeaderEpoch: -1})
		waitFor(t, "the commits of the group of its own", time.Minute, func() bool {
			res, err := adm.CommitOffsets(ctx, ownGroup, own)
			return err == nil && res.Error() == nil
		})
	}
}

// cidShot is what a broker holds, read by the tools of its container and by a client: the topics, the group, the
// end offsets of every topic and the offsets committed by the group.
func cidShot(t *testing.T, container string) string {
	t.Helper()
	var b strings.Builder
	list, err := k4Exec(container, 90*time.Second, "/opt/kafka/bin/kafka-topics.sh", "--bootstrap-server", "localhost:9092", "--list")
	if err != nil {
		t.Fatal(err)
	}
	names := strings.Fields(list)
	sort.Strings(names)
	fmt.Fprintf(&b, "topics (kafka-topics.sh --list): %s\n", strings.Join(names, " "))
	group, err := k4Exec(container, 90*time.Second, "/opt/kafka/bin/kafka-consumer-groups.sh", "--bootstrap-server", "localhost:9092", "--describe", "--group", cidGroup)
	if err != nil {
		t.Fatal(err)
	}
	// The tool says that the group has no member on its error output, which may fall in the middle of the header line.
	var rows []string
	for _, l := range strings.Split(group, "\n") {
		if strings.HasPrefix(l, cidGroup+" ") {
			rows = append(rows, strings.Join(strings.Fields(l), " "))
		}
	}
	sort.Strings(rows)
	fmt.Fprintf(&b, "group (kafka-consumer-groups.sh --describe), no active member %v:\n%s\n", strings.Contains(group, "has no active members"), strings.Join(rows, "\n"))
	_, adm := cidAdmin(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	ends, err := adm.ListEndOffsets(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	ends.Each(func(o kadm.ListedOffset) {
		if !strings.HasPrefix(o.Topic, "__") {
			lines = append(lines, fmt.Sprintf("end %s/%d = %d", o.Topic, o.Partition, o.Offset))
		}
	})
	got, err := adm.FetchOffsets(ctx, cidGroup)
	if err != nil {
		t.Fatal(err)
	}
	got.Each(func(r kadm.OffsetResponse) {
		lines = append(lines, fmt.Sprintf("committed %s/%d = %d", r.Topic, r.Partition, r.At))
	})
	sort.Strings(lines)
	b.WriteString(strings.Join(lines, "\n"))
	return b.String()
}

// cidKoncierge runs Koncierge on the cluster, with two local accounts that operate it; collect is how the cluster is
// collected (offsFast, or offsDefaults for the pace of a Koncierge that is not set short).
func cidKoncierge(t *testing.T, collect string) *server {
	t.Helper()
	dir := t.TempDir()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	data := filepath.Join(dir, "data")
	cluster := offsCluster(cidCluster, []string{cidAddr}, collect, "    actions: {enabled: true, approval: [offsets]}\n")
	cfg := fmt.Sprintf("server:\n  listen: %s\n  data_dir: %s\nauth:\n  mode: local\nclusters:\n%s", addr, filepath.ToSlash(data), cluster)
	path := filepath.Join(dir, "koncierge.yaml")
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"auteur", "approbateur"} {
		cmd := exec.Command(binary, "user", "add", name, "-role", "none", "-cluster", cidCluster+"=operator", "-config", path)
		cmd.Env = append(os.Environ(), "KONCIERGE_PASSWORD="+v14xPassword(name))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("user add %s: %v\n%s", name, err, out)
		}
	}
	return launch(t, path, addr, data)
}

func cidPerson(t *testing.T, s *server, name string) *client {
	t.Helper()
	c := s.client()
	if status, _ := c.login(name, v14xPassword(name)); status != 200 {
		t.Fatalf("%s signs in: %d", name, status)
	}
	return c
}

func cidPath(rest string) string { return "/api/v1/clusters/" + cidCluster + rest }

// cidIssue is a problem of the home, as far as the test reads it.
type cidIssue struct {
	Kind          string `json:"kind"`
	Severity      string `json:"severity"`
	Since         int64  `json:"since"`
	ClusterChange *struct {
		Expected string `json:"expected"`
		Received string `json:"received"`
	} `json:"cluster_change"`
}

func cidIssues(c *client) []cidIssue {
	var out struct {
		Items []cidIssue `json:"items"`
	}
	c.get(cidPath("/issues"), &out)
	return out.Items
}

func cidFind(items []cidIssue, kind string) *cidIssue {
	for i := range items {
		if items[i].Kind == kind {
			return &items[i]
		}
	}
	return nil
}

func cidKinds(items []cidIssue) string {
	var k []string
	for _, it := range items {
		k = append(k, it.Kind)
	}
	return strings.Join(k, ",")
}

// cidRefused requires the answer 409 cluster_changed.
func cidRefused(t *testing.T, what string, status int, body []byte) {
	t.Helper()
	var e struct {
		Code string `json:"code"`
	}
	json.Unmarshal(body, &e)
	if status != 409 || e.Code != "cluster_changed" {
		t.Errorf("%s: %d %s, want 409 cluster_changed", what, status, body)
		return
	}
	t.Logf("fact: %s answers 409 cluster_changed: %s", what, strings.TrimSpace(string(body)))
}

type cidDetail struct {
	govApproval
	PreviewNow *struct {
		Fingerprint string `json:"fingerprint"`
		Confirm     string `json:"confirm"`
		Error       *struct {
			Code string `json:"code"`
		} `json:"error"`
	} `json:"preview_now"`
}

func cidApproval(t *testing.T, c *client, id int64) cidDetail {
	t.Helper()
	var d cidDetail
	if status := c.get(cidPath(fmt.Sprintf("/approvals/%d", id)), &d); status != 200 {
		t.Fatalf("the request %d: %d", id, status)
	}
	return d
}

// cidPast is what is read at a past date.
var cidPast = []struct {
	path   string
	ignore []string // the top-level fields that depend on the instant of the request
}{
	{"/summary", []string{"collection"}},
	{"/topics", nil},
	{"/topics/" + cidTopic, nil},
	{"/groups", nil},
	{"/groups/" + cidGroup, nil},
	{"/map", nil},
	{"/brokers", nil},
	{"/issues", nil},
}

func cidReadPast(t *testing.T, c *client, at int64) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	for _, p := range cidPast {
		status, b := c.do("GET", cidPath(fmt.Sprintf("%s?at=%d", p.path, at)), nil)
		if status != 200 {
			t.Fatalf("GET %s at %d: %d %s", p.path, at, status, b)
		}
		out[p.path] = b
	}
	return out
}

// cidLiveA is what the live page of the group holds while A answers, by partition: the commit and the end of the
// topic (cidFill: 10 messages a partition, a commit at 6). B holds 2 and 4.
const cidLiveA = "6/10 6/10 6/10"

// cidLiveGroup reads the live page of the group and gives the commit and the end of each partition of the topic, as
// "commit/end" (nothing as "-"), and whether they are A's.
func cidLiveGroup(c *client) (string, bool) {
	var g struct {
		Positions []struct {
			Topic     string `json:"topic"`
			Partition int32  `json:"partition"`
			Commit    *int64 `json:"commit"`
			End       *int64 `json:"end"`
		} `json:"positions"`
	}
	if st := c.get(cidPath("/groups/"+cidGroup), &g); st != 200 {
		return fmt.Sprintf("status %d", st), false
	}
	byPart := map[int32]string{}
	for _, p := range g.Positions {
		if p.Topic != cidTopic {
			continue
		}
		v := func(n *int64) string {
			if n == nil {
				return "-"
			}
			return fmt.Sprint(*n)
		}
		byPart[p.Partition] = v(p.Commit) + "/" + v(p.End)
	}
	got := fmt.Sprintf("%s %s %s", orDash(byPart[0]), orDash(byPart[1]), orDash(byPart[2]))
	return got, got == cidLiveA
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// cidSame compares two readings of the past, field by field outside the ignored fields; it tells how many are
// identical byte for byte.
func cidSame(t *testing.T, when string, want, got map[string][]byte) {
	t.Helper()
	identical := 0
	for _, p := range cidPast {
		a, b := want[p.path], got[p.path]
		if string(a) == string(b) {
			identical++
			continue
		}
		var x, y map[string]any
		if err := json.Unmarshal(a, &x); err != nil {
			t.Fatalf("%s: %v", p.path, err)
		}
		if err := json.Unmarshal(b, &y); err != nil {
			t.Fatalf("%s: %v", p.path, err)
		}
		for _, k := range p.ignore {
			delete(x, k)
			delete(y, k)
		}
		if reflect.DeepEqual(x, y) {
			identical++ // equal field by field
			continue
		}
		var diff []string
		for k := range x {
			if !reflect.DeepEqual(x[k], y[k]) {
				xa, _ := json.Marshal(x[k])
				ya, _ := json.Marshal(y[k])
				diff = append(diff, fmt.Sprintf("%s: %.200s then %.200s", k, xa, ya))
			}
		}
		for k := range y {
			if _, ok := x[k]; !ok {
				diff = append(diff, k+": absent then present")
			}
		}
		sort.Strings(diff)
		t.Errorf("%s: GET %s at the past date is not what it was: %s", when, p.path, strings.Join(diff, " | "))
	}
	t.Logf("fact: %s: %d of the %d answers at the past date are the ones of before (byte for byte, or field by field outside %v)", when, identical, len(cidPast), "summary.collection")
}

// cidCapture is a row of the table capture of a week file.
type cidCapture struct {
	TS     int64
	Status string
	Kind   string
}

// cidCaptures reads, read only, the captures of the week files of the history of the cluster.
func cidCaptures(t *testing.T, dataDir string) []cidCapture {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(dataDir, "clusters", cidCluster, "*-W*.db"))
	var out []cidCapture
	for _, f := range files {
		db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: f}).EscapedPath()+"?mode=ro&_pragma=busy_timeout(5000)")
		if err != nil {
			t.Fatal(err)
		}
		rows, err := db.Query(`SELECT ts, status, kind FROM capture ORDER BY ts`)
		if err != nil {
			db.Close()
			t.Fatalf("%s: %v", f, err)
		}
		for rows.Next() {
			var c cidCapture
			if err := rows.Scan(&c.TS, &c.Status, &c.Kind); err != nil {
				t.Fatal(err)
			}
			out = append(out, c)
		}
		rows.Close()
		db.Close()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TS < out[j].TS })
	return out
}

// cidCurve reads the curve of the end offsets of a partition of the topic (the fine series) over [from, to] ms.
func cidCurve(t *testing.T, c *client, partition int, from, to int64) []int64 {
	t.Helper()
	var out struct {
		Points []struct {
			T int64 `json:"t"`
		} `json:"points"`
	}
	path := cidPath(fmt.Sprintf("/curve?kind=end&key=%s&from=%d&to=%d", url.QueryEscape(fmt.Sprintf("%s/%d", cidTopic, partition)), from, to))
	if status := c.get(path, &out); status != 200 {
		t.Fatalf("GET %s: %d", path, status)
	}
	var ts []int64
	for _, p := range out.Points {
		ts = append(ts, p.T)
	}
	return ts
}

func TestClusterIDChangeOnARealKafka(t *testing.T) {
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	ver := metaVersion(image)
	fact := func(format string, args ...any) { t.Logf("fact: %s %s", ver, fmt.Sprintf(format, args...)) }
	cidRemove()
	t.Cleanup(cidRemove)
	props := cidProps(t, image)

	// --- step 1: Koncierge follows A ---
	cidRun(t, cidNameA, image, props, cidIDA)
	cidAnswers(t, cidIDA, 3*time.Minute)
	cidFill(t, 3, 10, 6, "", cidRetentionA, "")
	s := cidKoncierge(t, offsFast)
	auteur, approbateur := cidPerson(t, s, "auteur"), cidPerson(t, s, "approbateur")
	var sum struct {
		At        int64  `json:"at"`
		ClusterID string `json:"cluster_id"`
	}
	waitFor(t, "the first reading of A", 90*time.Second, func() bool { return auteur.get(cidPath("/summary"), &sum) == 200 })
	waitFor(t, "the topic and the group in the live reading", 90*time.Second, func() bool {
		return auteur.get(cidPath("/topics/"+cidTopic), nil) == 200 && auteur.get(cidPath("/groups/"+cidGroup), nil) == 200
	})
	if sum.ClusterID != cidIDA {
		t.Fatalf("the summary says the cluster %q, A is %q", sum.ClusterID, cidIDA)
	}
	offsCaptures(t, auteur, cidCluster, 5, time.Minute)
	at := captureAt(auteur, cidCluster) - 5000
	if kinds := cidKinds(cidIssues(auteur)); strings.Contains(kinds, "cluster_changed") {
		t.Fatalf("cluster_changed before anything: %s", kinds)
	}
	fact("Koncierge follows A (%s) at %s; the past date noted is %s", cidIDA, cidAddr, stamp(at))

	// A curve of the end offsets is a rate: it needs two samples of the offsets, which the five captures do not say (the
	// offsets are read at their own pace). Before A stops, every partition has a point, or the series proof has nothing to
	// stand on.
	waitFor(t, "a point of the end offsets of each partition", 2*time.Minute, func() bool {
		for p := 0; p < 3; p++ {
			if len(cidCurve(t, auteur, p, at-120_000, time.Now().UnixMilli())) == 0 {
				return false
			}
		}
		return true
	})
	// What a date says is settled once its slice of five minutes is over: the age of a message older than the first reading is the one
	// kept for that slice, and until then the one of the slice before. The past is read from there on, and has to stay the same.
	over := time.UnixMilli(at - at%300_000 + 300_000)
	time.Sleep(time.Until(over.Add(3 * time.Second)))
	before := cidReadPast(t, auteur, at)

	// --- step 2: the plan and the request ---
	create := action{"kind": "topic.create", "topic": cidNew, "partitions": 1, "replication": 1}
	planned := cidPlan(t, auteur, create)
	if len(planned.Blockers) != 0 || planned.Fingerprint == "" {
		t.Fatalf("the preview of topic.create: %+v", planned)
	}
	reset := action{"kind": "offsets.reset", "group": cidGroup, "to": "earliest", "force": true, "topics": []string{cidTopic}}
	resetPlan := cidPlan(t, auteur, reset)
	if len(resetPlan.Blockers) != 0 || resetPlan.Fingerprint == "" {
		t.Fatalf("the preview of offsets.reset: %+v", resetPlan)
	}
	status, body := cidExecute(auteur, reset, resetPlan, "recette: the cluster is replaced")
	var asked govSubmitted
	if status != 202 || json.Unmarshal(body, &asked) != nil || asked.Approval.State != "pending" {
		t.Fatalf("offsets.reset by auteur: %d %s", status, body)
	}
	seen := cidApproval(t, approbateur, asked.Approval.ID)
	if seen.PreviewNow == nil || seen.PreviewNow.Fingerprint == "" || seen.PreviewNow.Error != nil {
		t.Fatalf("the preview of now of the request: %+v", seen.PreviewNow)
	}
	fact("preview of topic.create %.12s kept; request %d (offsets.reset of %s) pending, preview of now %.12s", planned.Fingerprint, asked.Approval.ID, cidGroup, seen.PreviewNow.Fingerprint)

	// --- step 3: A stops, B starts at the same address ---
	cidDocker(t, "stop", "-t", "30", cidNameA)
	waitFor(t, "Koncierge to see A gone", 60*time.Second, func() bool {
		var s struct {
			Collection struct {
				OK bool `json:"last_topology_ok"`
			} `json:"collection"`
		}
		return auteur.get(cidPath("/summary"), &s) == 200 && !s.Collection.OK
	})
	cidRun(t, cidNameB, image, props, cidIDB)
	tFirstB := cidAnswers(t, cidIDB, 3*time.Minute)

	// --- step 4: B answers ---
	// B is filled at once (the topic of the same name with its own end offsets, the same group with its own commits, a
	// topic of its own): the client of Koncierge takes some thirty seconds to reconnect, and a cycle of offsets that falls
	// before the topology that sees the id of B would take B's offsets for the cluster's. The live page of the group is read
	// all along: its positions are A's (cidLiveGroup), never B's.
	cidFill(t, 3, 4, 2, cidOnlyB, cidRetentionB, cidGroupB)
	liveBad := map[string]bool{}
	liveReads := 0
	watchLive := func() {
		got, ok := cidLiveGroup(auteur)
		liveReads++
		if !ok && !liveBad[got] {
			liveBad[got] = true
			t.Errorf("the live page of the group %s shows %s, %s after B answered: not A's positions (%s)", cidGroup, got, time.Since(tFirstB).Round(100*time.Millisecond), cidLiveA)
		}
	}
	var changed *cidIssue
	var seenAt time.Time
	for time.Since(tFirstB) < 90*time.Second && changed == nil {
		watchLive()
		if changed = cidFind(cidIssues(auteur), "cluster_changed"); changed == nil {
			time.Sleep(200 * time.Millisecond)
		}
	}
	seenAt = time.Now()
	if changed == nil {
		t.Fatalf("no cluster_changed %s after B answered; problems: %s", seenAt.Sub(tFirstB).Round(100*time.Millisecond), cidKinds(cidIssues(auteur)))
	}
	delay := seenAt.Sub(tFirstB)
	fact("cluster_changed read %s after B answered (a cycle of topology is %s), severity %s, since %s (B answered at %s)", delay.Round(100*time.Millisecond), cidCycle, changed.Severity, stamp(changed.Since), tFirstB.Format("15:04:05.000"))
	// The frame says "under two cycles" of the collection, which are 30 s by default, so 60 s. The cycle of this bench
	// is 2 s, but the delay is not made of cycles: the client of Kafka takes tens of seconds to reconnect to an
	// address whose broker was replaced (34 s measured on 3.9.2); until it has, the topology cycle reads nothing
	// that tells the second cluster, and an action tried meanwhile is refused by the comparison in direct. The bound is the one of the frame, not a multiple of the
	// short cycle of the bench.
	if limit := 2 * cidDefaultCycle; delay > limit {
		t.Errorf("cluster_changed read %s after B answered: more than two cycles of the collection (%s)", delay, limit)
	}
	if changed.Severity != "severe" || changed.ClusterChange == nil || changed.ClusterChange.Expected != cidIDA || changed.ClusterChange.Received != cidIDB {
		t.Errorf("the problem: %+v (want severe, expected %s, received %s)", changed, cidIDA, cidIDB)
	}
	if changed.Since < tFirstB.UnixMilli()-1500 || changed.Since > seenAt.UnixMilli() {
		t.Errorf("the problem says since %s; B answered at %s and the problem was read at %s", stamp(changed.Since), stamp(tFirstB.UnixMilli()), stamp(seenAt.UnixMilli()))
	}
	if is := cidFind(cidIssues(auteur), "collection_failed"); is != nil {
		t.Errorf("a collection_failed beside cluster_changed")
	}
	since := changed.Since

	// B lives its own life while the state lasts: it was filled when it answered.
	shotB := cidShot(t, cidNameB)
	fact("B holds: %s", strings.ReplaceAll(strings.SplitN(shotB, "\n", 2)[0], "topics (kafka-topics.sh --list): ", "topics "))

	status, body = cidExecute(auteur, create, planned, "")
	cidRefused(t, "the execution of topic.create prepared before", status, body)
	status, body = auteur.do("POST", cidPath("/actions/plan"), create)
	cidRefused(t, "a new preview of topic.create", status, body)
	status, body = cidExecute(auteur, reset, resetPlan, "once more")
	cidRefused(t, "a new execution of offsets.reset", status, body)
	appr := action{"fingerprint": seen.PreviewNow.Fingerprint}
	if seen.PreviewNow.Confirm != "" {
		appr["confirm"] = seen.PreviewNow.Confirm
	}
	status, body = approbateur.do("POST", cidPath(fmt.Sprintf("/approvals/%d/approve", asked.Approval.ID)), appr)
	cidRefused(t, "the approval of the pending request", status, body)
	if d := cidApproval(t, approbateur, asked.Approval.ID); d.State != "pending" {
		t.Errorf("the request after the refused approval: %s", d.State)
	} else if d.PreviewNow == nil || d.PreviewNow.Error == nil || d.PreviewNow.Error.Code != "cluster_changed" {
		t.Errorf("the preview of now of the request does not say cluster_changed: %+v", d.PreviewNow)
	}
	var list struct {
		Items  []govApproval  `json:"items"`
		Counts map[string]int `json:"counts"`
	}
	if st := approbateur.get(cidPath("/approvals"), &list); st != 200 || len(list.Items) != 1 || list.Counts["pending"] != 1 {
		t.Errorf("the requests after the refusals: %d %+v", st, list)
	}
	// What the live screens serve is still A: nothing of B.
	for _, name := range []string{cidOnlyB, cidNew} {
		if st := auteur.get(cidPath("/topics/"+name), nil); st != 404 {
			t.Errorf("the live topic %s answers %d while B answers at the address", name, st)
		}
	}
	var live struct {
		ClusterID  string `json:"cluster_id"`
		Collection struct {
			OK      bool `json:"last_topology_ok"`
			Changed *struct {
				Expected string `json:"expected"`
				Received string `json:"received"`
				Since    int64  `json:"since"`
			} `json:"cluster_changed"`
		} `json:"collection"`
	}
	if auteur.get(cidPath("/summary"), &live) != 200 || live.ClusterID != cidIDA || live.Collection.OK || live.Collection.Changed == nil ||
		live.Collection.Changed.Expected != cidIDA || live.Collection.Changed.Received != cidIDB || live.Collection.Changed.Since != since {
		t.Errorf("the summary during the change: %+v", live)
	}
	// From here the test asks Koncierge nothing that reads a broker (the live page of the group is a cached reading): what
	// B receives from the client id of Koncierge until the end of the window is what the guard asks of an address
	// that is not the cluster.
	quietFrom, quietTo := cidQuiet(t, cidNameB, cidMargin, 12*time.Second, watchLive) // five more cycles of the collector, at least
	fact("the live page of the group was read %d times from B's first answer to 12 s after the state: always A's positions (%s)", liveReads, cidLiveA)
	if got := cidShot(t, cidNameB); got != shotB {
		t.Errorf("what B holds changed:\n%s\nthen\n%s", shotB, got)
	} else {
		fact("B holds the same after the refusals and %s of the change: topics, end offsets, the group (kafka-consumer-groups.sh --describe) and its commits", time.Since(tFirstB).Round(time.Second))
	}
	cidSame(t, "while B answers", before, cidReadPast(t, auteur, at))
	cidCheckAsked(t, cidNameB, 1, tFirstB, seenAt, quietFrom, quietTo)
	// The cached readings of the live screens, read while B answers, hold nothing of B (the ones that ask the cluster at
	// the moment of the request are left out: they answer for the address as it answers).
	if ok, hits, other := cidProbe(t, auteur, cidLiveRoutes, []string{cidMarkPrefix, cidRetentionB}); len(hits) > 0 {
		t.Errorf("the live screens while B answers: %v", hits)
	} else {
		t.Logf("fact: %d cached routes of the API read while B answers (%d answered 200, the others: %v): no marker in any", len(cidLiveRoutes), ok, other)
	}
	{
		got, status := cidTopicRetention(auteur)
		t.Logf("fact: GET the configuration of the topic %s, which asks the address as it answers, says while B answers: retention.ms %q (%d); B's is %s, A's %s", cidTopic, got, status, cidRetentionB, cidRetentionA)
	}
	// The search finds what there is to find: the answer of this live read is B's, and the function that searches the
	// answers of the API finds B's value in it (nothing is changed in the product for that).
	if _, found, _ := cidProbe(t, auteur, []string{"/topics/" + cidTopic + "/config"}, []string{cidMarkPrefix, cidRetentionB}); len(found) == 0 {
		t.Errorf("the search of the answers of the API does not find B's retention.ms in the live configuration of the topic, which says it: the silence of the search proves nothing")
	} else {
		t.Logf("fact: the search of the answers of the API finds what B holds when it is there: %v", found)
	}
	caps := cidCaptures(t, s.dataDir)
	var late []string
	for _, c := range caps {
		if c.TS > since {
			late = append(late, fmt.Sprintf("%s %s", stamp(c.TS), c.Status))
		}
	}
	if len(late) > 0 {
		t.Errorf("%d captures dated after the first reading of B (%s): %v", len(late), stamp(since), late)
	}
	fact("the history holds %d captures, none after the first reading of B (%s) while B answers", len(caps), stamp(since))
	cidSeries(t, auteur, "while B answers", at-120_000, since, 0)

	// --- step 5: B stops, A starts again ---
	// B is stopped, not removed: the second round trip starts it again.
	cidDocker(t, "stop", "-t", "30", cidNameB)
	tGoneB := time.Now()
	cidDocker(t, "start", cidNameA)
	tBackA := cidAnswers(t, cidIDA, 3*time.Minute)
	watched := cidWatchA(t)
	tFell := cidProblemFalls(t, auteur, 90*time.Second)
	fact("the problem fell %s after B stopped and %s after A answered again (the collection of this bench is every %s); problems now: [%s]", tFell.Sub(tGoneB).Round(100*time.Millisecond), tFell.Sub(tBackA).Round(100*time.Millisecond), cidCycle, cidKinds(cidIssues(auteur)))
	waitFor(t, "the collection to start again", 90*time.Second, func() bool {
		var s struct {
			Collection struct {
				OK bool `json:"last_topology_ok"`
			} `json:"collection"`
		}
		return auteur.get(cidPath("/summary"), &s) == 200 && s.Collection.OK
	})
	offsCaptures(t, auteur, cidCluster, 3, 90*time.Second)
	var gaps []offsEvent
	waitFor(t, "a collection_gap in the journal", 60*time.Second, func() bool {
		gaps = offsEvents(auteur, cidCluster, "", "collection_gap")
		return len(gaps) > 0
	})
	caps = cidCaptures(t, s.dataDir)
	var lo, hi int64
	var failed int
	late = nil
	for _, c := range caps {
		switch {
		case c.TS <= since && c.Status != "failed":
			lo = c.TS
		case c.TS > since && c.TS <= tGoneB.UnixMilli():
			late = append(late, fmt.Sprintf("%s %s", stamp(c.TS), c.Status))
		case c.TS > tGoneB.UnixMilli() && c.Status == "failed":
			failed++
		case c.TS > tGoneB.UnixMilli() && hi == 0:
			hi = c.TS
		}
	}
	if len(late) > 0 {
		t.Errorf("%d captures dated between the first reading of B (%s) and its stop (%s): %v", len(late), stamp(since), tGoneB.Format("15:04:05.000"), late)
	}
	if lo == 0 || hi == 0 {
		t.Fatalf("no capture before (%d) or after (%d) the interval", lo, hi)
	}
	fact("%d captures; the last good one before the change %s, the first good one after the return %s: %s between, none dated in it between the first reading of B and its stop; %d failed ones after B stopped and before A came back", len(caps), stamp(lo), stamp(hi), time.Duration(hi-lo)*time.Millisecond, failed)
	if len(gaps) != 1 {
		t.Errorf("%d collection_gap events, want 1: %v", len(gaps), gaps)
	}
	for _, g := range gaps {
		fact("collection_gap: ts_lo %s, ts_hi %s, %v ms", stamp(g.TsLo), stamp(g.TsHi), g.Details["duration_ms"])
		if g.TsLo > since || g.TsHi < tGoneB.UnixMilli() || g.TsHi > hi {
			t.Errorf("the collection_gap (ts_lo %s, ts_hi %s) does not cover the change (%s to %s) up to the first capture after the return (%s)", stamp(g.TsLo), stamp(g.TsHi), stamp(since), tGoneB.Format("15:04:05.000"), stamp(hi))
		}
	}
	cidSeries(t, auteur, "after the return", at-120_000, since, hi)
	cidSame(t, "after the return", before, cidReadPast(t, auteur, at))
	if d := cidApproval(t, approbateur, asked.Approval.ID); d.State != "pending" || d.PreviewNow == nil || d.PreviewNow.Error != nil {
		t.Errorf("the pending request once A is back: %s %+v", d.State, d.PreviewNow)
	} else {
		fact("the request %d is still pending, with a preview of now again", asked.Approval.ID)
	}
	if status, body := auteur.do("POST", cidPath("/actions/plan"), create); status != 200 {
		t.Errorf("a preview of topic.create once A is back: %d %s", status, body)
	}
	cidAfterReturn(t, s, auteur, 1, tFirstB, tBackA, since, 1, watched)

	// --- the second round trip: B again (the container kept, with what it holds), then A ---
	cidRoundTwo(t, s, auteur, fact, before, at)
}

// cidProblemFalls waits for the problem cluster_changed to be gone, and gives the date at which it was read gone.
func cidProblemFalls(t *testing.T, c *client, timeout time.Duration) time.Time {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cidFind(cidIssues(c), "cluster_changed") == nil {
			return time.Now()
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("the problem cluster_changed stands %s after A answers again", timeout)
	return time.Time{}
}

// cidRoundTwo plays A -> B -> A once more on the same Koncierge, the same history: what the first return left must
// not have changed anything of the second, and the second return must leave what the first left.
func cidRoundTwo(t *testing.T, s *server, auteur *client, fact func(string, ...any), before map[string][]byte, at int64) {
	t.Helper()
	cidDocker(t, "stop", "-t", "30", cidNameA)
	waitFor(t, "Koncierge to see A gone (second round trip)", 60*time.Second, func() bool {
		var s struct {
			Collection struct {
				OK bool `json:"last_topology_ok"`
			} `json:"collection"`
		}
		return auteur.get(cidPath("/summary"), &s) == 200 && !s.Collection.OK
	})
	cidDocker(t, "start", cidNameB)
	tFirstB := cidAnswers(t, cidIDB, 3*time.Minute)
	liveBad := map[string]bool{}
	watchLive := func() {
		if got, ok := cidLiveGroup(auteur); !ok && !liveBad[got] {
			liveBad[got] = true
			t.Errorf("second round trip: the live page of the group %s shows %s, %s after B answered: not A's positions (%s)", cidGroup, got, time.Since(tFirstB).Round(100*time.Millisecond), cidLiveA)
		}
	}
	var changed *cidIssue
	for time.Since(tFirstB) < 90*time.Second && changed == nil {
		watchLive()
		if changed = cidFind(cidIssues(auteur), "cluster_changed"); changed == nil {
			time.Sleep(200 * time.Millisecond)
		}
	}
	seenAt := time.Now()
	if changed == nil {
		t.Fatalf("second round trip: no cluster_changed %s after B answered; problems: %s", seenAt.Sub(tFirstB).Round(100*time.Millisecond), cidKinds(cidIssues(auteur)))
	}
	fact("second round trip: cluster_changed read %s after B answered (a cycle of topology is %s), since %s", seenAt.Sub(tFirstB).Round(100*time.Millisecond), cidCycle, stamp(changed.Since))
	if limit := 2 * cidDefaultCycle; seenAt.Sub(tFirstB) > limit {
		t.Errorf("second round trip: cluster_changed read %s after B answered: more than two cycles of the collection (%s)", seenAt.Sub(tFirstB), limit)
	}
	if changed.Severity != "severe" || changed.ClusterChange == nil || changed.ClusterChange.Expected != cidIDA || changed.ClusterChange.Received != cidIDB {
		t.Errorf("second round trip: the problem: %+v (want severe, expected %s, received %s)", changed, cidIDA, cidIDB)
	}
	since := changed.Since
	for _, name := range []string{cidOnlyB, cidNew} {
		if st := auteur.get(cidPath("/topics/"+name), nil); st != 404 {
			t.Errorf("second round trip: the live topic %s answers %d while B answers at the address", name, st)
		}
	}
	quietFrom, quietTo := cidQuiet(t, cidNameB, cidMargin, 12*time.Second, watchLive)
	cidCheckAsked(t, cidNameB, 2, tFirstB, seenAt, quietFrom, quietTo)
	if _, hits, _ := cidProbe(t, auteur, cidLiveRoutes, []string{cidMarkPrefix, cidRetentionB}); len(hits) > 0 {
		t.Errorf("second round trip: the live screens while B answers: %v", hits)
	}
	cidSame(t, "second round trip, while B answers", before, cidReadPast(t, auteur, at))
	var late []string
	for _, c := range cidCaptures(t, s.dataDir) {
		if c.TS > since && c.TS <= time.Now().UnixMilli() {
			late = append(late, fmt.Sprintf("%s %s", stamp(c.TS), c.Status))
		}
	}
	if len(late) > 0 {
		t.Errorf("second round trip: %d captures dated after the first reading of B (%s) while B answers: %v", len(late), stamp(since), late)
	}
	cidSeries(t, auteur, "second round trip, while B answers", at-120_000, since, 0)

	cidDocker(t, "stop", "-t", "30", cidNameB)
	tGoneB := time.Now()
	cidDocker(t, "start", cidNameA)
	tBackA := cidAnswers(t, cidIDA, 3*time.Minute)
	watched := cidWatchA(t)
	tFell := cidProblemFalls(t, auteur, 90*time.Second)
	fact("second round trip: the problem fell %s after B stopped and %s after A answered again", tFell.Sub(tGoneB).Round(100*time.Millisecond), tFell.Sub(tBackA).Round(100*time.Millisecond))
	waitFor(t, "the collection to start again (second round trip)", 90*time.Second, func() bool {
		var s struct {
			Collection struct {
				OK bool `json:"last_topology_ok"`
			} `json:"collection"`
		}
		return auteur.get(cidPath("/summary"), &s) == 200 && s.Collection.OK
	})
	offsCaptures(t, auteur, cidCluster, 3, 90*time.Second)
	var firstAfter time.Duration
	for _, c := range cidCaptures(t, s.dataDir) {
		if c.TS > tBackA.UnixMilli() && c.Status != "failed" {
			firstAfter = time.UnixMilli(c.TS).Sub(tBackA)
			break
		}
	}
	gapDeadline := time.Now().Add(90 * time.Second)
	var inFiles time.Duration
	for time.Now().Before(gapDeadline) {
		if inFiles == 0 && len(cidGapRows(t, s.dataDir)) >= 2 {
			inFiles = time.Since(tBackA)
		}
		if len(offsEvents(auteur, cidCluster, "", "collection_gap")) >= 2 {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if n := len(offsEvents(auteur, cidCluster, "", "collection_gap")); n >= 2 {
		fact("second round trip: the second collection_gap is in the week file %s and in the journal of the API %s after A answered again (the first capture after the return is %s after it); the rows of the file: %v",
			inFiles.Round(100*time.Millisecond), time.Since(tBackA).Round(100*time.Millisecond), firstAfter.Round(100*time.Millisecond), cidGapRows(t, s.dataDir))
	} else {
		// The open point of B8c: what the history holds, the journal and the log of Koncierge at that point.
		var ev []string
		for _, e := range cidAllEvents(t, auteur) {
			ev = append(ev, e.String())
		}
		var around []cidCapture
		for _, c := range cidCaptures(t, s.dataDir) {
			if c.TS >= tFirstB.UnixMilli()-30_000 && c.TS <= tBackA.UnixMilli()+60_000 {
				around = append(around, c)
			}
		}
		t.Errorf("second round trip: %d collection_gap in the journal 90 s after the return of A (%s, B had answered at %s); the journal: %v; the captures from 30 s before B answered to 60 s after A's return (kind/status): %v; the summary says the last capture at %s",
			n, tBackA.Format("15:04:05.000"), tFirstB.Format("15:04:05.000"), ev, cidTail(around, len(around)), stamp(captureAt(auteur, cidCluster)))
		t.Logf("the rows collection_gap of the week files: %v", cidGapRows(t, s.dataDir))
		t.Logf("the log of Koncierge, the last lines:\n%s", cidLogTail(s, 60))
	}
	var hi int64
	for _, c := range cidCaptures(t, s.dataDir) {
		if c.TS > tBackA.UnixMilli() && c.Status != "failed" {
			hi = c.TS
			break
		}
	}
	if hi == 0 {
		t.Fatalf("second round trip: no capture after the return of A")
	}
	cidSeries(t, auteur, "second round trip, after the return", at-120_000, since, hi)
	cidSame(t, "second round trip, after the return", before, cidReadPast(t, auteur, at))
	cidAfterReturn(t, s, auteur, 2, tFirstB, tBackA, since, 2, watched)
}

func cidPlan(t *testing.T, c *client, a action) actionPlan {
	t.Helper()
	status, b := c.do("POST", cidPath("/actions/plan"), a)
	if status != 200 {
		t.Fatalf("plan %v: %d %s", a["kind"], status, b)
	}
	var p actionPlan
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// cidExecute runs what a plan showed, like the interface does.
func cidExecute(c *client, a action, p actionPlan, reason string) (int, []byte) {
	body := action{"fingerprint": p.Fingerprint}
	if p.ExecutionToken != "" { // a message.produce runs once: the token of its preview
		body["execution_token"] = p.ExecutionToken
	}
	if p.Confirm != "" {
		body["confirm"] = p.Confirm
	}
	if reason != "" {
		body["reason"] = reason
	}
	for k, v := range a {
		body[k] = v
	}
	return c.do("POST", cidPath("/actions/execute"), body)
}

// cidSeries reads the fine series of the end offsets of each partition: points before the change (the proof reads
// something), none dated after the first reading of B (sinceMs) and, once A is back (hiMs, the first capture after),
// none before the slice of that capture.
func cidSeries(t *testing.T, c *client, when string, fromMs, sinceMs, hiMs int64) {
	t.Helper()
	sinceS, hiS := sinceMs/1000, hiMs/1000
	var before, after int
	var shown string
	waitFor(t, "the series "+when, 2*time.Minute, func() bool {
		before, after = 0, 0
		var seen []string
		for p := 0; p < 3; p++ {
			points := cidCurve(t, c, p, fromMs, time.Now().UnixMilli())
			seen = append(seen, fmt.Sprint(len(points)))
			for _, ts := range points {
				switch {
				case ts <= sinceS:
					before++
				case hiMs == 0 || ts >= hiS-int64(15):
					after++
				}
			}
		}
		if now := strings.Join(seen, "/"); now != shown {
			shown = now
			t.Logf("the points of the curves of the 3 partitions (%s), %d up to %s, %d after the interval", when, before, stamp(sinceMs), after)
		}
		return before > 0 && (hiMs == 0 || after > 0)
	})
	var bad []string
	for p := 0; p < 3; p++ {
		for _, ts := range cidCurve(t, c, p, fromMs, time.Now().UnixMilli()) {
			if ts > sinceS && (hiMs == 0 || ts < hiS-int64(15)) {
				bad = append(bad, fmt.Sprintf("%d/%d at %s", p, ts, time.Unix(ts, 0).Format("15:04:05")))
			}
		}
	}
	if len(bad) > 0 {
		t.Errorf("%s: %d points of the series dated in the interval after %s: %v", when, len(bad), stamp(sinceMs), bad)
		return
	}
	t.Logf("fact: %s: the series of the end offsets of the 3 partitions have %d points up to the first reading of B and %d after the interval, none inside", when, before, after)
}

// --- the broker of B: what Koncierge asks it --------------------------------------------------------------

// cidReq is a request that Koncierge sent to a broker, as the request logger of the broker wrote it.
type cidReq struct {
	At     time.Time
	API    string
	Topics int // METADATA: the topics asked, 0 for none (the id alone), -1 for all of them
}

// cidRequests reads the request log of a broker and keeps the requests of the client id of Koncierge.
func cidRequests(t *testing.T, container string) []cidReq {
	t.Helper()
	out, err := exec.Command("docker", "exec", container, "cat", cidBrokerLogs).Output()
	if err != nil {
		t.Fatalf("the request log of %s: %v", container, err)
	}
	const tag = "Completed request:"
	var reqs []cidReq
	for _, line := range strings.Split(string(out), "\n") {
		i := strings.Index(line, tag)
		if i < 0 || len(line) < 25 || line[0] != '[' {
			continue
		}
		at, err := time.ParseInLocation("2006-01-02 15:04:05,000", line[1:24], time.UTC)
		if err != nil {
			continue
		}
		var r struct {
			Header struct {
				ClientID string `json:"clientId"`
				API      string `json:"requestApiKeyName"`
			} `json:"requestHeader"`
			Request map[string]json.RawMessage `json:"request"`
		}
		if json.NewDecoder(strings.NewReader(line[i+len(tag):])).Decode(&r) != nil || r.Header.ClientID != cidClientID {
			continue
		}
		q := cidReq{At: at, API: r.Header.API, Topics: -1}
		if raw, ok := r.Request["topics"]; ok && string(raw) != "null" {
			var list []json.RawMessage
			if json.Unmarshal(raw, &list) == nil {
				q.Topics = len(list)
			}
		}
		reqs = append(reqs, q)
	}
	return reqs
}

func (q cidReq) name() string {
	if q.API != "METADATA" {
		return q.API
	}
	switch q.Topics {
	case 0:
		return "METADATA (no topic)"
	case -1:
		return "METADATA (all topics)"
	}
	return fmt.Sprintf("METADATA (%d topics)", q.Topics)
}

// cidIsIDRequest tells whether a request is what Koncierge may ask an address that is not the cluster: its id (a
// metadata request without topic) and the handshake of a connection.
func cidIsIDRequest(q cidReq) bool {
	return q.API == "API_VERSIONS" || (q.API == "METADATA" && q.Topics == 0)
}

// cidWindow counts the requests dated in [from, to] by kind, and gives the ones that are not a question of the id.
func cidWindow(reqs []cidReq, from, to time.Time) (counts string, other []cidReq, total int) {
	by := map[string]int{}
	for _, q := range reqs {
		if q.At.Before(from) || q.At.After(to) {
			continue
		}
		total++
		by[q.name()]++
		if !cidIsIDRequest(q) {
			other = append(other, q)
		}
	}
	var parts []string
	for k, n := range by {
		parts = append(parts, fmt.Sprintf("%s x%d", k, n))
	}
	sort.Strings(parts)
	if len(parts) == 0 {
		return "nothing", other, total
	}
	return strings.Join(parts, ", "), other, total
}

// cidCheckAsked requires that Koncierge asked the broker of B its id and nothing else in [quietFrom, quietTo] (the
// state of the change lasts, the test asks nothing of Koncierge that reads the broker), and says what it asked from
// B's first answer to the start of that window, with the requests other than the id that came after the problem was read.
func cidCheckAsked(t *testing.T, container string, round int, tFirstB, seenAt, quietFrom, quietTo time.Time) {
	t.Helper()
	reqs := cidRequests(t, container)
	before, _, nb := cidWindow(reqs, tFirstB, quietFrom)
	t.Logf("fact: round %d: B received %d requests of client id %q from its first answer to the judged window, which began %s later (cycles in flight, read then refused, not judged): %s", round, nb, cidClientID, quietFrom.Sub(tFirstB).Round(100*time.Millisecond), before)
	if _, early, _ := cidWindow(reqs, seenAt, quietFrom); len(early) > 0 {
		var kinds []string
		for _, q := range early {
			kinds = append(kinds, fmt.Sprintf("+%s %s", q.At.Sub(seenAt).Round(100*time.Millisecond), q.name()))
		}
		t.Logf("fact: round %d: in the %s after the API showed the problem, B still received %d requests other than the id, offsets from the reading of the problem: %s", round, quietFrom.Sub(seenAt).Round(100*time.Millisecond), len(early), strings.Join(kinds, ", "))
	}
	// The live reads that a page asked before the switch and that were still in flight are not the collector: the
	// producers of a topic (a DESCRIBE_PRODUCERS, asked by the pages of the flow and of a topic, and the METADATA of that
	// one topic, less than a second before it). They are counted, and nothing else is set aside.
	judged, pages := cidWithoutPageReads(reqs)
	if _, set, _ := cidWindow(pages, quietFrom, quietTo); len(set) > 0 {
		var kinds []string
		for _, q := range set {
			kinds = append(kinds, fmt.Sprintf("%s %s", q.At.Format("15:04:05.000"), q.name()))
		}
		t.Logf("fact: round %d: %d requests of live reads of a page (DESCRIBE_PRODUCERS and the METADATA of its one topic) are set aside in the judged window, not judged: %s", round, len(set), strings.Join(kinds, ", "))
	}
	quiet, other, nq := cidWindow(judged, quietFrom, quietTo)
	var metadata int
	for _, q := range judged {
		if !q.At.Before(quietFrom) && !q.At.After(quietTo) && q.API == "METADATA" {
			metadata++
		}
	}
	t.Logf("fact: round %d: B received %d requests of client id %q in the %s of the judged window, which began %s after the API showed the problem: %s", round, nq, cidClientID, quietTo.Sub(quietFrom).Round(100*time.Millisecond), quietFrom.Sub(seenAt).Round(100*time.Millisecond), quiet)
	if len(other) > 0 {
		var kinds []string
		for _, q := range other {
			kinds = append(kinds, q.At.Format("15:04:05.000")+" "+q.name())
		}
		var probed []string
		for _, at := range cidProbed {
			probed = append(probed, at.Format("15:04:05.000"))
		}
		t.Errorf("round %d: Koncierge asked B more than its id while the problem stood: %v (the window is %s to %s; the test read series of routes of the API at %v)", round, kinds, quietFrom.UTC().Format("15:04:05.000"), quietTo.UTC().Format("15:04:05.000"), probed)
	}
	if metadata < 3 {
		t.Errorf("round %d: only %d metadata requests of Koncierge in the judged window of %s: the log of B does not show the questions of the cycles", round, metadata, quietTo.Sub(quietFrom))
	}
}

// --- what the return of A leaves ------------------------------------------------------------------------------

// cidSearched is what a search of the files of the history found.
type cidSearched struct {
	Files, DBs, Tables, Columns int
	Hits                        []string       // where a needle was found
	ControlFiles                int            // the files whose bytes hold the control (a name of A)
	ControlTables               map[string]int // the tables whose rows hold it, with the number of rows
}

// cidSearchHistory looks for the needles in every file of the history of the cluster (the week files, marks.db, the
// -wal and -shm that go with them): their raw bytes, and in every sqlite file every column of every table (text or blob
// or number, as bytes). The control is a name of A, which must be found: a search that finds nothing of A proves
// nothing of B.
func cidSearchHistory(t *testing.T, dataDir string, needles []string, control string) cidSearched {
	t.Helper()
	dir := filepath.Join(dataDir, "clusters", cidCluster)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	res := cidSearched{ControlTables: map[string]int{}}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		res.Files++
		path := filepath.Join(dir, e.Name())
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range needles {
			if strings.Contains(string(raw), n) {
				res.Hits = append(res.Hits, fmt.Sprintf("%s: the bytes of the file hold %q", e.Name(), n))
			}
		}
		if strings.Contains(string(raw), control) {
			res.ControlFiles++
		}
		if !strings.HasSuffix(e.Name(), ".db") {
			continue
		}
		res.DBs++
		db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: path}).EscapedPath()+"?mode=ro&_pragma=busy_timeout(5000)")
		if err != nil {
			t.Fatal(err)
		}
		var tables []string
		rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
		if err != nil {
			db.Close()
			t.Fatalf("%s: %v", e.Name(), err)
		}
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				t.Fatal(err)
			}
			tables = append(tables, name)
		}
		rows.Close()
		for _, table := range tables {
			res.Tables++
			var cols []string
			crows, err := db.Query(fmt.Sprintf(`PRAGMA table_info("%s")`, table))
			if err != nil {
				db.Close()
				t.Fatalf("%s %s: %v", e.Name(), table, err)
			}
			for crows.Next() {
				var cid, notnull, pk int
				var name, typ string
				var dflt any
				if err := crows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
					t.Fatal(err)
				}
				cols = append(cols, name)
			}
			crows.Close()
			for _, col := range cols {
				res.Columns++
				count := func(needle string) int {
					var n int
					q := fmt.Sprintf(`SELECT count(*) FROM "%s" WHERE instr(CAST("%s" AS BLOB), CAST(? AS BLOB)) > 0`, table, col)
					if err := db.QueryRow(q, needle).Scan(&n); err != nil {
						t.Fatalf("%s %s.%s: %v", e.Name(), table, col, err)
					}
					return n
				}
				for _, needle := range needles {
					if n := count(needle); n > 0 {
						res.Hits = append(res.Hits, fmt.Sprintf("%s: %d rows of %s.%s hold %q", e.Name(), n, table, col, needle))
					}
				}
				if n := count(control); n > 0 {
					res.ControlTables[table] += n
				}
			}
		}
		db.Close()
	}
	return res
}

// cidSearchTree looks for the needles in the raw bytes of every file under the data directory (the history, the
// store of the users, the audit trail, the approvals...).
func cidSearchTree(t *testing.T, dataDir string, needles []string) (files int, hits []string) {
	t.Helper()
	err := filepath.WalkDir(dataDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files++
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, n := range needles {
			if strings.Contains(string(raw), n) {
				rel, _ := filepath.Rel(dataDir, path)
				hits = append(hits, fmt.Sprintf("%s holds %q", rel, n))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files, hits
}

// cidTopicConfigs reads the configurations that the history holds for the topic of both clusters, by value, with
// the number of intervals that carry each.
func cidTopicConfigs(t *testing.T, dataDir string) map[string]int {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(dataDir, "clusters", cidCluster, "*-W*.db"))
	out := map[string]int{}
	for _, f := range files {
		db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: f}).EscapedPath()+"?mode=ro&_pragma=busy_timeout(5000)")
		if err != nil {
			t.Fatal(err)
		}
		rows, err := db.Query(`SELECT COALESCE(config_json, ''), count(*) FROM topic_iv WHERE name = ? GROUP BY config_json`, cidTopic)
		if err != nil {
			db.Close()
			t.Fatalf("%s: %v", f, err)
		}
		for rows.Next() {
			var cfg string
			var n int
			if err := rows.Scan(&cfg, &n); err != nil {
				t.Fatal(err)
			}
			out[cfg] += n
		}
		rows.Close()
		db.Close()
	}
	return out
}

// cidProbe reads routes of the API (the ones the interface and the tools read) and gives the ones where a needle
// is found, the number that answered 200 and what the others answered.
func cidProbe(t *testing.T, c *client, paths []string, needles []string) (ok int, hits, others []string) {
	t.Helper()
	cidProbed = append(cidProbed, time.Now())
	for _, p := range paths {
		status, b := c.do("GET", cidPath(p), nil)
		if status == 200 {
			ok++
		} else {
			others = append(others, fmt.Sprintf("%s %d", p, status))
		}
		for _, n := range needles {
			if strings.Contains(string(b), n) {
				hits = append(hits, fmt.Sprintf("GET %s (%d) holds %q", p, status, n))
			}
		}
	}
	return ok, hits, others
}

// cidProbed are the dates at which the test read the routes of the API in a series (the topic page and the flow ask
// the producers of the address): the test says them when a broker receives more than the id.
var cidProbed []time.Time

// cidLiveRoutes are what the live screens read, with and without the ones that ask the cluster at the moment of the
// request (the configuration of a topic, the security): those answer for the address as it answers.
var cidLiveRoutes = []string{"/summary", "/topics", "/topics/" + cidTopic, "/topics/" + cidTopic + "/groups", "/groups", "/groups/" + cidGroup,
	"/map", "/brokers", "/brokers/1", "/issues", "/activity", "/flow", "/agents", "/saturation", "/exposure", "/families", "/load", "/catalog", "/timeline", "/rules"}

var cidAskingRoutes = []string{"/topics/" + cidTopic + "/config", "/brokers/1/config", "/security", "/security/acls", "/security/users", "/security/quotas"}

// cidAllEvents reads the whole journal of the cluster (the tests of the bench write a few dozen events at most).
func cidAllEvents(t *testing.T, c *client) []offsEvent {
	t.Helper()
	var out struct {
		Items []offsEvent `json:"items"`
	}
	if status := c.get(cidPath("/events?limit=1000"), &out); status != 200 {
		t.Fatalf("the journal: %d", status)
	}
	sort.SliceStable(out.Items, func(i, j int) bool {
		a, b := out.Items[i], out.Items[j]
		return a.TsHi < b.TsHi || a.TsHi == b.TsHi && a.ID < b.ID
	})
	return out.Items
}

// cidTopicRetention is the retention.ms that the live configuration of the topic says.
func cidTopicRetention(c *client) (string, int) {
	var cfg struct {
		Items []struct {
			Key    string `json:"key"`
			Value  string `json:"value"`
			Source string `json:"source"`
		} `json:"items"`
	}
	status := c.get(cidPath("/topics/"+cidTopic+"/config"), &cfg)
	for _, it := range cfg.Items {
		if it.Key == "retention.ms" {
			return it.Value + " (" + it.Source + ")", status
		}
	}
	return "", status
}

// cidAfterReturn is what a return of A must leave, once two cycles of topology at least have run after it (round: 1
// or 2, the number of round trips done; tFirstB the first answer of B of this round trip, tBackA the first answer of
// A, since the date of the first reading of B by Koncierge, wantGaps the number of collection_gap that the journal
// holds in all).
func cidAfterReturn(t *testing.T, s *server, c *client, round int, tFirstB, tBackA time.Time, since int64, wantGaps int, watched func() (bool, time.Duration)) {
	t.Helper()
	needles := []string{cidMarkPrefix, cidRetentionB}

	// A capture is stored and dated after the return (the open point of B8c), and one collection_gap says the interval.
	caps := cidCaptures(t, s.dataDir)
	var after []cidCapture
	for _, cp := range caps {
		if cp.TS > tBackA.UnixMilli() && cp.Status != "failed" {
			after = append(after, cp)
		}
	}
	if len(after) == 0 {
		t.Errorf("round %d: no capture stored and dated after the return of A (%s): the history holds %d captures, the last ones %v", round, tBackA.Format("15:04:05.000"), len(caps), cidTail(caps, 6))
	} else {
		t.Logf("fact: round %d: %d captures stored and dated after the return of A (%s), the first %s (%s) %s after it", round, len(after), tBackA.Format("15:04:05.000"), stamp(after[0].TS), after[0].Status, time.UnixMilli(after[0].TS).Sub(tBackA).Round(100*time.Millisecond))
	}
	// Two cycles of topology after the return, and after the first capture that follows it (the client of Koncierge may
	// take tens of seconds to reconnect: the first capture is not two cycles after the first answer of A).
	end := tBackA.Add(2 * cidCycle)
	if len(after) > 0 {
		if e := time.UnixMilli(after[0].TS).Add(2 * cidCycle); e.After(end) {
			end = e
		}
	}
	if wait := time.Until(end.Add(time.Second)); wait > 0 {
		time.Sleep(wait)
	}
	// A restarted: its own state may differ from the one before, and the journal then says so, legitimately. The group of
	// A, polled on A itself from its first answer, says whether the events of that group are A's own doing (a broker that
	// restarts lists a group without members again only once its coordinator has loaded it). Nothing else is excused.
	aMissedGroup, aGroupBack := watched()
	t.Logf("fact: round %d: A, asked directly from its first answer, did not list the group %s at first: %v; it lists it %s after its first answer", round, cidGroup, aMissedGroup, aGroupBack.Round(100*time.Millisecond))
	events := cidAllEvents(t, c)
	to := end.UnixMilli()
	var gaps, inWindow, others, byType, ownDoing []string
	counts := map[string]int{}
	for _, e := range events {
		counts[e.Type]++
		if e.Type == "collection_gap" {
			gaps = append(gaps, e.String())
		}
		if e.TsHi >= tFirstB.UnixMilli() && e.TsHi <= to {
			switch {
			case e.Type == "collection_gap":
				inWindow = append(inWindow, e.String())
			case e.Subject == cidGroup && aMissedGroup && (e.Type == "group_deleted" || e.Type == "group_created"):
				ownDoing = append(ownDoing, e.String())
			default:
				others = append(others, e.String())
			}
		}
		if e.Type == "topic_config_changed" || e.Type == "broker_config_changed" {
			byType = append(byType, e.String())
		}
	}
	if len(gaps) != wantGaps || len(inWindow) != 1 {
		t.Errorf("round %d: the journal holds %d collection_gap, %d dated from B's first answer (want %d, 1): %v", round, len(gaps), len(inWindow), wantGaps, gaps)
	}
	if len(others) > 0 {
		t.Errorf("round %d: %d events dated from B's first answer (%s) to %s, other than the collection_gap: %v", round, len(others), tFirstB.Format("15:04:05.000"), time.UnixMilli(to).Format("15:04:05.000"), others)
	}
	if len(ownDoing) > 0 {
		t.Logf("fact: round %d: %d events of the group of A in the window are A's own doing, not B's (A itself did not list the group after its restart): %v", round, len(ownDoing), ownDoing)
	}
	if len(byType) > 0 {
		t.Errorf("round %d: events of change of configuration in the journal: %v", round, byType)
	}
	var kinds []string
	for k, n := range counts {
		kinds = append(kinds, fmt.Sprintf("%s x%d", k, n))
	}
	sort.Strings(kinds)
	t.Logf("fact: round %d: the journal holds %d events (%s); from B's first answer to %s after the return of A: %d collection_gap and %d other events; no change of configuration", round, len(events), strings.Join(kinds, ", "), end.Sub(tBackA).Round(time.Second), len(inWindow), len(others))

	if round == 1 {
		cidSearchSelfTest(t, s.dataDir, needles)
	}
	// The files of the history: none holds the marker, and the search reads A's names.
	found := cidSearchHistory(t, s.dataDir, needles, cidTopic)
	if len(found.Hits) > 0 {
		t.Errorf("round %d: the history of the cluster holds what B has of its own: %v", round, found.Hits)
	}
	if found.ControlFiles == 0 || len(found.ControlTables) < 2 {
		t.Errorf("round %d: the search of the history does not find the name of A's topic (%d files, tables %v): its silence on B proves nothing", round, found.ControlFiles, found.ControlTables)
	}
	treeFiles, treeHits := cidSearchTree(t, s.dataDir, needles)
	if len(treeHits) > 0 {
		t.Errorf("round %d: files of the data directory hold what B has of its own: %v", round, treeHits)
	}
	t.Logf("fact: round %d: search of %q and %q: %d files of the history (%d sqlite files, %d tables, %d columns, with their -wal and -shm), %d hits; the control %q is in the bytes of %d files and in the rows of %d tables; the whole data directory, %d files by their bytes, %d hits",
		round, needles[0], needles[1], found.Files, found.DBs, found.Tables, found.Columns, len(found.Hits), cidTopic, found.ControlFiles, len(found.ControlTables), treeFiles, len(treeHits))
	configs := cidTopicConfigs(t, s.dataDir)
	if len(configs) != 1 {
		t.Errorf("round %d: the history holds %d configurations of the topic %s, want one: %v", round, len(configs), cidTopic, configs)
	}
	for cfg := range configs {
		if !strings.Contains(cfg, cidRetentionA) || strings.Contains(cfg, cidRetentionB) {
			t.Errorf("round %d: the configuration of %s in the history is not A's (retention.ms %s): %s", round, cidTopic, cidRetentionA, cfg)
		}
	}
	t.Logf("fact: round %d: the history holds %d configuration of the topic %s: %v", round, len(configs), cidTopic, configs)

	// The live answers: the cached readings, the ones that ask the cluster, the search, and the past dates of the interval.
	ok, hits, other := cidProbe(t, c, append(append([]string{}, cidLiveRoutes...), cidAskingRoutes...), needles)
	var past []string
	mid := (since + tBackA.UnixMilli()) / 2
	for _, p := range cidPast {
		past = append(past, fmt.Sprintf("%s?at=%d", p.path, mid))
	}
	okPast, hitsPast, otherPast := cidProbe(t, c, past, needles)
	var searched struct {
		Items []any `json:"items"`
	}
	if st := c.get("/api/v1/search?q="+cidMarkPrefix+"&cluster="+cidCluster, &searched); st != 200 || len(searched.Items) != 0 {
		t.Errorf("round %d: the search for %q: %d, %d results", round, cidMarkPrefix, st, len(searched.Items))
	}
	if searchedA := (func() int {
		var r struct {
			Items []any `json:"items"`
		}
		c.get("/api/v1/search?q="+cidTopic+"&cluster="+cidCluster, &r)
		return len(r.Items)
	})(); searchedA == 0 {
		t.Errorf("round %d: the search for A's topic %q finds nothing", round, cidTopic)
	}
	for _, h := range append(hits, hitsPast...) {
		t.Errorf("round %d: %s", round, h)
	}
	if got, status := cidTopicRetention(c); status != 200 || !strings.HasPrefix(got, cidRetentionA+" ") {
		t.Errorf("round %d: the configuration of %s shown after the return: retention.ms %q (%d), want A's %s", round, cidTopic, got, status, cidRetentionA)
	} else {
		t.Logf("fact: round %d: the configuration of the topic %s shown after the return is A's: retention.ms %s (B's is %s)", round, cidTopic, got, cidRetentionB)
	}
	t.Logf("fact: round %d: %d routes of the API read after the return (%d answered 200, the others: %v), %d at a date inside the interval (%s, %d answered 200, the others: %v), the search for %q: none; no marker in any", round,
		len(cidLiveRoutes)+len(cidAskingRoutes), ok, other, len(past), stamp(mid), okPast, otherPast, cidMarkPrefix)
}

func cidTail(caps []cidCapture, n int) []string {
	var out []string
	for i := max(0, len(caps)-n); i < len(caps); i++ {
		out = append(out, fmt.Sprintf("%s %s/%s", stamp(caps[i].TS), caps[i].Kind, caps[i].Status))
	}
	return out
}

// --- the delays, at the defaults of the collection --------------------------------------------------------

// The frame says that the problem is read "under two cycles" of the collection, which are 30 s of topology by default:
// the first test plays a collection every 2 s and cannot say it. This one leaves the defaults of the collection
// (topology 30 s, offsets 15 s), plays A -> B -> A three times (B is created on the first, started again on the next
// two) and logs, for each, the delay from the first answer of B to the problem and the delay from the first answer of
// A, back, to its fall. It asserts no bound on them (the frame is recast from what is measured): only that both come
// within five minutes.
func TestClusterIDDelaysAtTheDefaults(t *testing.T) {
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	ver := metaVersion(image)
	fact := func(format string, args ...any) { t.Logf("fact: %s %s", ver, fmt.Sprintf(format, args...)) }
	cidRemove()
	t.Cleanup(cidRemove)
	props := cidProps(t, image)
	cidRun(t, cidNameA, image, props, cidIDA)
	cidAnswers(t, cidIDA, 3*time.Minute)
	cidFill(t, 3, 10, 6, "", cidRetentionA, "")
	s := cidKoncierge(t, offsDefaults)
	auteur := cidPerson(t, s, "auteur")
	waitFor(t, "the first reading of A", 3*time.Minute, func() bool {
		var sum struct {
			ClusterID string `json:"cluster_id"`
		}
		return auteur.get(cidPath("/summary"), &sum) == 200 && sum.ClusterID == cidIDA
	})
	offsCaptures(t, auteur, cidCluster, 2, 4*time.Minute)
	fact("Koncierge follows A (%s) at %s with the defaults of the collection (no collect: block); two captures read", cidIDA, cidAddr)
	var toB, toA []time.Duration
	for round := 1; round <= 3; round++ {
		cidDocker(t, "stop", "-t", "30", cidNameA)
		waitFor(t, "Koncierge to see A gone", 3*time.Minute, func() bool {
			var sum struct {
				Collection struct {
					OK bool `json:"last_topology_ok"`
				} `json:"collection"`
			}
			return auteur.get(cidPath("/summary"), &sum) == 200 && !sum.Collection.OK
		})
		if round == 1 {
			cidRun(t, cidNameB, image, props, cidIDB)
		} else {
			cidDocker(t, "start", cidNameB)
		}
		tFirstB := cidAnswers(t, cidIDB, 3*time.Minute)
		if round == 1 {
			cidFill(t, 3, 4, 2, cidOnlyB, cidRetentionB, cidGroupB)
		}
		var changed *cidIssue
		for time.Since(tFirstB) < 5*time.Minute && changed == nil {
			if changed = cidFind(cidIssues(auteur), "cluster_changed"); changed == nil {
				time.Sleep(200 * time.Millisecond)
			}
		}
		seenAt := time.Now()
		if changed == nil {
			t.Fatalf("round %d: no cluster_changed %s after B answered", round, seenAt.Sub(tFirstB).Round(time.Second))
		}
		if changed.ClusterChange == nil || changed.ClusterChange.Expected != cidIDA || changed.ClusterChange.Received != cidIDB {
			t.Errorf("round %d: the problem: %+v", round, changed)
		}
		d := seenAt.Sub(tFirstB)
		toB = append(toB, d)
		fact("round %d: cluster_changed read %s after B answered (%s, since %s, B answered at %s; two cycles of the collection are %s)", round, d.Round(100*time.Millisecond), seenAt.Format("15:04:05.000"), stamp(changed.Since), tFirstB.Format("15:04:05.000"), 2*cidDefaultCycle)
		time.Sleep(5 * time.Second)
		cidDocker(t, "stop", "-t", "30", cidNameB)
		cidDocker(t, "start", cidNameA)
		tBackA := cidAnswers(t, cidIDA, 3*time.Minute)
		tFell := cidProblemFalls(t, auteur, 5*time.Minute)
		d = tFell.Sub(tBackA)
		toA = append(toA, d)
		fact("round %d: cluster_changed read gone %s after A answered again (%s, A answered at %s)", round, d.Round(100*time.Millisecond), tFell.Format("15:04:05.000"), tBackA.Format("15:04:05.000"))
		waitFor(t, "the collection to start again", 3*time.Minute, func() bool {
			var sum struct {
				Collection struct {
					OK bool `json:"last_topology_ok"`
				} `json:"collection"`
			}
			return auteur.get(cidPath("/summary"), &sum) == 200 && sum.Collection.OK
		})
		offsCaptures(t, auteur, cidCluster, 1, 3*time.Minute)
		fact("round %d: the journal holds %d collection_gap after the return (one a round trip is %d)", round, len(offsEvents(auteur, cidCluster, "", "collection_gap")), round)
	}
	span := func(ds []time.Duration) string {
		c := append([]time.Duration{}, ds...)
		sort.Slice(c, func(i, j int) bool { return c[i] < c[j] })
		return fmt.Sprintf("min %s, median %s, max %s", c[0].Round(100*time.Millisecond), c[len(c)/2].Round(100*time.Millisecond), c[len(c)-1].Round(100*time.Millisecond))
	}
	fact("delay from the first answer of B to the problem, over %d round trips: %s", len(toB), span(toB))
	fact("delay from the first answer of A, back, to the fall of the problem, over %d round trips: %s", len(toA), span(toA))
	if gaps := offsEvents(auteur, cidCluster, "", "collection_gap"); len(gaps) != 3 {
		t.Errorf("%d collection_gap events after three round trips, want 3: %v", len(gaps), gaps)
	} else {
		fact("the journal holds %d collection_gap, one per round trip", len(gaps))
	}
}

// cidQuiet watches the live page for at least minimum, and then until B's log shows three metadata requests of
// Koncierge (its collection slows down after failures: a cycle can be some twenty seconds away), within a minute and a
// half. It gives the window, in which the test asked Koncierge nothing that reads a broker.
func cidQuiet(t *testing.T, container string, margin, minimum time.Duration, watch func()) (from, to time.Time) {
	t.Helper()
	// The margin after the problem was read: a request already queued when the state began (the client of Koncierge
	// reconnecting to an address whose broker was replaced sends it when the connection is made, some seconds later) is
	// logged by the broker after the state began. cidCheckAsked says what came in the margin and judges what came after.
	for end := time.Now().Add(margin); time.Now().Before(end); time.Sleep(500 * time.Millisecond) {
		watch()
	}
	from = time.Now()
	for end := from.Add(minimum); time.Now().Before(end); time.Sleep(500 * time.Millisecond) {
		watch()
	}
	for time.Since(from) < 90*time.Second {
		n := 0
		judged, _ := cidWithoutPageReads(cidRequests(t, container)) // what the judge counts: the live reads of a page set aside
		for _, q := range judged {
			if q.API == "METADATA" && q.At.After(from) {
				n++
			}
		}
		if n >= 3 {
			break
		}
		watch()
		time.Sleep(time.Second)
	}
	return from, time.Now()
}

// cidLogTail is the last n lines of the log of Koncierge.
func cidLogTail(s *server, n int) string {
	lines := strings.Split(strings.TrimSpace(s.log.String()), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// cidWatchA polls the groups that A lists from the moment it is called (A has just answered): the group of the bench
// commits without members, and a broker that restarts lists it again only once its coordinator has loaded it. The
// function returned waits for the group to be listed (a minute at most) and says whether A missed it at first, and
// for how long.
func cidWatchA(t *testing.T) func() (missed bool, back time.Duration) {
	t.Helper()
	start := time.Now()
	type result struct {
		missed bool
		back   time.Duration
	}
	done := make(chan result, 1)
	go func() {
		cl, err := kgo.NewClient(kgo.SeedBrokers(cidAddr), kgo.RequestRetries(1))
		if err != nil {
			done <- result{}
			return
		}
		defer cl.Close()
		adm := kadm.NewClient(cl)
		var r result
		for time.Since(start) < time.Minute {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			groups, err := adm.ListGroups(ctx)
			cancel()
			if err == nil {
				if _, ok := groups[cidGroup]; ok {
					r.back = time.Since(start)
					break
				}
				r.missed = true
			}
			time.Sleep(200 * time.Millisecond)
		}
		done <- r
	}()
	return func() (bool, time.Duration) {
		r := <-done
		return r.missed, r.back
	}
}

// cidGapRows reads, read only, the collection_gap rows of the week files of the history (what is stored, whatever
// the journal of the API says), as "ts_lo..ts_hi".
func cidGapRows(t *testing.T, dataDir string) []string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(dataDir, "clusters", cidCluster, "*-W*.db"))
	var out []string
	for _, f := range files {
		db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: f}).EscapedPath()+"?mode=ro&_pragma=busy_timeout(5000)")
		if err != nil {
			t.Fatal(err)
		}
		rows, err := db.Query(`SELECT COALESCE(ts_lo, 0), ts_hi FROM event WHERE type = 'collection_gap' ORDER BY ts_hi`)
		if err != nil {
			db.Close()
			t.Fatalf("%s: %v", f, err)
		}
		for rows.Next() {
			var lo, hi int64
			if err := rows.Scan(&lo, &hi); err != nil {
				t.Fatal(err)
			}
			out = append(out, stamp(lo)+".."+stamp(hi))
		}
		rows.Close()
		db.Close()
	}
	return out
}

// cidWithoutPageReads separates the requests that a live read of a page asks (DESCRIBE_PRODUCERS, and the METADATA of
// one topic that comes within a second before it) from the others.
func cidWithoutPageReads(reqs []cidReq) (rest, pages []cidReq) {
	set := map[int]bool{}
	for i, q := range reqs {
		if q.API != "DESCRIBE_PRODUCERS" {
			continue
		}
		set[i] = true
		for j := i - 1; j >= 0; j-- {
			if q.At.Sub(reqs[j].At) > time.Second {
				break
			}
			if reqs[j].API == "METADATA" && reqs[j].Topics == 1 {
				set[j] = true
				break
			}
		}
	}
	for i, q := range reqs {
		if set[i] {
			pages = append(pages, q)
		} else {
			rest = append(rest, q)
		}
	}
	return rest, pages
}

// cidSearchSelfTest applies the search of the files to a throwaway copy of the history (outside the data directory)
// where the marker is written in the name of a topic: it must find it, by the row and by the bytes of the file.
func cidSearchSelfTest(t *testing.T, dataDir string, needles []string) {
	t.Helper()
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "clusters", cidCluster)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(dataDir, "clusters", cidCluster, "*-W*.db"))
	if len(files) == 0 {
		t.Fatal("no week file to copy")
	}
	for i, f := range files {
		src, err := sql.Open("sqlite", "file:"+(&url.URL{Path: f}).EscapedPath()+"?mode=ro&_pragma=busy_timeout(5000)")
		if err != nil {
			t.Fatal(err)
		}
		dst := filepath.Join(dir, filepath.Base(f))
		if _, err := src.Exec("VACUUM INTO ?", dst); err != nil {
			src.Close()
			t.Fatalf("copy of %s: %v", f, err)
		}
		src.Close()
		if i > 0 {
			continue
		}
		cp, err := sql.Open("sqlite", "file:"+(&url.URL{Path: dst}).EscapedPath()+"?_pragma=busy_timeout(5000)")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := cp.Exec(`INSERT INTO topic_iv(name, partitions, valid_from) VALUES (?, 1, 0)`, cidOnlyB); err != nil {
			cp.Close()
			t.Fatal(err)
		}
		cp.Close()
	}
	found := cidSearchHistory(t, tmp, needles, cidTopic)
	var rows, raw bool
	for _, h := range found.Hits {
		rows = rows || strings.Contains(h, "rows of topic_iv.name")
		raw = raw || strings.Contains(h, "the bytes of the file")
	}
	treeFiles, treeHits := cidSearchTree(t, tmp, needles)
	if !rows || !raw || len(treeHits) == 0 {
		t.Errorf("the search of the files does not find the marker written in a copy of the history: hits %v, tree hits %v", found.Hits, treeHits)
		return
	}
	t.Logf("fact: the search of the files finds what is there to find: on a throwaway copy of the history (outside the data directory) where the marker is written in topic_iv.name, %d hits in %d files / %d tables (%v), %d in the bytes of the %d files of the tree", len(found.Hits), found.Files, found.Tables, found.Hits, len(treeHits), treeFiles)
}
