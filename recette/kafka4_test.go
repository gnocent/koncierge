//go:build bench

package recette

import (
	"context"
	byteorder "encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
)

// The v17, piste B (item B9): what Koncierge says of a Kafka 4.x cluster, on real brokers 3.9.2 and 4.4.0.
//
//   - TestKafka4ClusterOnARealKafka, on the bench banc-consoles/elr (one dedicated controller, three
//     brokers), in three subtests of one bench: "features" (the features of the summary of the cluster and
//     the line features of koncierge check are what kafka-features.sh describe says), "elr" (the three
//     replicas of a topic stopped one after the other, then the return of a broker out of the ELR, then
//     of one of the ELR: the partitions of the API, and the broker_lost problem of the home, say what
//     kafka-topics.sh --describe says) and "isolated" (a broker cut from the network of the controller but
//     reached by its clients is broker_fenced, not lost; a stopped one is lost; a restarted one is never
//     fenced);
//   - TestKafka4DedicatedControllerOnARealKafka, on banc-consoles/meta/compose.dedicated3.yaml (three
//     dedicated controllers): a controller stopped is controller_lost (warn, 2 voters out of 3 answer), two
//     stopped are severe with the quorum unread, no broker_lost nor broker_mute all along, and the problem
//     falls when they are back.
//
// The oracles are Kafka's own tools, run in the containers. The image is KC_KAFKA_IMAGE
// (recette/pass-kafka4.sh plays 3.9.2 and 4.4.0). The facts found out (delays, what Koncierge shows when
// it cannot read) are logged as "fact: ..." lines. Whatever happens, the bench is removed.

const (
	k4ELRCompose = "../banc-consoles/elr/compose.yaml"
	k4Topic      = "kc-elr-t"
	k4MinISR     = 2
)

var k4ELRPlain = []string{"127.0.0.1:18171", "127.0.0.1:18172", "127.0.0.1:18173"}

func k4Down(compose string) {
	exec.Command("docker", "compose", "-f", compose, "down", "-v", "--remove-orphans").Run()
}

// k4Up starts a bench (always removed at the end of the test, whatever happens).
func k4Up(t *testing.T, compose, image string) {
	t.Helper()
	k4Down(compose)
	t.Cleanup(func() { k4Down(compose) })
	up := exec.Command("docker", "compose", "-f", compose, "up", "-d", "--wait", "--pull", "never")
	up.Env = append(up.Environ(), "KC_KAFKA_IMAGE="+image)
	if out, err := up.CombinedOutput(); err != nil {
		t.Fatalf("up: %v\n%s", err, out)
	}
}

// k4Exec runs a command in a container, with a bound.
func k4Exec(container string, timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	// The heap of a tool is small: the container holds a broker already.
	full := append([]string{"exec", "-e", "KAFKA_HEAP_OPTS=-Xms64m -Xmx128m", container}, args...)
	out, err := exec.CommandContext(ctx, "docker", full...).CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("docker exec %s %s: %w: %s", container, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

func k4Sorted(ids []int32) []int32 {
	out := slices.Clone(ids)
	slices.Sort(out)
	if out == nil {
		out = []int32{}
	}
	return out
}

func k4IDs(s string) []int32 {
	out := []int32{}
	for _, f := range strings.Split(strings.TrimSpace(s), ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(f)); err == nil {
			out = append(out, int32(n))
		}
	}
	return out
}

// --- what kafka-topics.sh --describe says -------------------------------------------------------

type k4Part struct {
	Topic                     string
	ID, Leader                int32
	Replicas, ISR, ELR, LKELR []int32
}

// degraded: without a leader or under its min ISR, the partitions whose ELR Koncierge reads.
func (p k4Part) degraded() bool { return p.Leader < 0 || len(p.ISR) < k4MinISR }

// k4Parse reads the partition lines of kafka-topics.sh --describe:
// "\tTopic: t\tPartition: 0\tLeader: 1\tReplicas: 1,2,3\tIsr: 1,2,3\tElr: \tLastKnownElr: ".
func k4Parse(out string) []k4Part {
	var parts []k4Part
	for _, line := range strings.Split(out, "\n") {
		if !strings.Contains(line, "\tPartition: ") {
			continue
		}
		kv := map[string]string{}
		for _, tok := range strings.Split(line, "\t") {
			if k, v, ok := strings.Cut(tok, ":"); ok {
				kv[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		}
		p := k4Part{Topic: kv["Topic"], Leader: -1, Replicas: k4IDs(kv["Replicas"]), ISR: k4Sorted(k4IDs(kv["Isr"])), ELR: k4Sorted(k4IDs(kv["Elr"])), LKELR: k4Sorted(k4IDs(kv["LastKnownElr"]))}
		if n, err := strconv.Atoi(kv["Partition"]); err == nil {
			p.ID = int32(n)
		}
		if n, err := strconv.Atoi(kv["Leader"]); err == nil {
			p.Leader = int32(n)
		}
		parts = append(parts, p)
	}
	return parts
}

// --- what Koncierge says --------------------------------------------------------------------------

type k4ELR struct {
	Resumable int     `json:"resumable"`
	Brokers   []int32 `json:"brokers"`
	Emptied   int     `json:"emptied"`
}

type k4Issue struct {
	Kind     string `json:"kind"`
	Severity string `json:"severity"`
	Subject  string `json:"subject"`
	Counts   struct {
		Partitions int `json:"partitions"`
		Offline    int `json:"offline"`
	} `json:"counts"`
	ELR    *k4ELR `json:"elr"`
	Quorum *struct {
		Responding int  `json:"responding"`
		Voters     int  `json:"voters"`
		Unread     bool `json:"unread"`
	} `json:"quorum"`
	Items []struct {
		Name string `json:"name"`
	} `json:"items"`
}

type k4APIPart struct {
	ID           int32    `json:"id"`
	Leader       int32    `json:"leader"`
	Replicas     []int32  `json:"replicas"`
	ISR          []int32  `json:"isr"`
	ELR          *[]int32 `json:"elr"`
	LastKnownELR *[]int32 `json:"last_known_elr"`
}

// k4Bench is a bench with a Koncierge on it.
type k4Bench struct {
	t       *testing.T
	ver     string // the tag of the image: 3.9.2, 4.4.0
	has4    bool   // Kafka 4.x: the ELR is finalized
	cluster string
	c       *client
	srv     *server
	alive   []string // the containers of the brokers that run
	fact    func(format string, args ...any)
}

func newK4Bench(t *testing.T, image, cluster string, seeds []string, brokers []string) *k4Bench {
	t.Helper()
	ver := metaVersion(image)
	b := &k4Bench{t: t, ver: ver, has4: strings.HasPrefix(ver, "4."), cluster: cluster, alive: slices.Clone(brokers)}
	b.fact = func(format string, args ...any) { t.Logf("fact: %s %s", ver, fmt.Sprintf(format, args...)) }
	b.srv = offsKoncierge(t, offsCluster(cluster, seeds, offsFast, ""))
	b.c = b.srv.client()
	return b
}

func (b *k4Bench) path(suffix string) string { return "/api/v1/clusters/" + b.cluster + suffix }

func (b *k4Bench) issues() []k4Issue {
	var out struct {
		Items []k4Issue `json:"items"`
	}
	b.c.get(b.path("/issues"), &out)
	return out.Items
}

// poll runs f (a diff, empty when the state is the wanted one) every second until it is empty or the
// timeout passes; it gives the time it took and the last difference ("" when the state was reached).
func (b *k4Bench) poll(timeout time.Duration, f func() string) (time.Duration, string) {
	start := time.Now()
	var last string
	for time.Since(start) < timeout {
		if last = f(); last == "" {
			return time.Since(start), ""
		}
		time.Sleep(time.Second)
	}
	return time.Since(start), last
}

// until is poll, and fails the test on the timeout; it gives the time it took.
func (b *k4Bench) until(what string, timeout time.Duration, f func() string) time.Duration {
	b.t.Helper()
	d, last := b.poll(timeout, f)
	if last != "" {
		b.t.Fatalf("timeout (%s) waiting for %s; last difference: %s", timeout, what, last)
	}
	return d
}

// describe is kafka-topics.sh --describe (every topic) on a broker that runs.
func (b *k4Bench) describe() ([]k4Part, error) {
	var last error
	for _, name := range b.alive {
		out, err := k4Exec(name, 60*time.Second, "/opt/kafka/bin/kafka-topics.sh", "--bootstrap-server", "localhost:9092", "--describe")
		if err == nil {
			return k4Parse(out), nil
		}
		last = err
	}
	return nil, fmt.Errorf("no broker answers the tool: %v", last)
}

// stop and start a container, with the clean stop of a broker.
func (b *k4Bench) stop(name string) {
	b.t.Helper()
	if out, err := exec.Command("docker", "stop", "-t", "30", name).CombinedOutput(); err != nil {
		b.t.Fatalf("docker stop %s: %v\n%s", name, err, out)
	}
	b.alive = slices.DeleteFunc(b.alive, func(n string) bool { return n == name })
}

func (b *k4Bench) start(name string) {
	b.t.Helper()
	if out, err := exec.Command("docker", "start", name).CombinedOutput(); err != nil {
		b.t.Fatalf("docker start %s: %v\n%s", name, err, out)
	}
	b.alive = append(b.alive, name)
}

// wantELR says, for each lost broker, what its broker_lost problem must tell of the ELR: the
// partitions that no live replica leads or that are under their min ISR are charged to the first of
// their replicas that is lost, and Koncierge tells their ELR (nil when none is charged).
func k4WantELR(parts []k4Part, lost map[int32]bool) map[int32]*k4ELR {
	want := map[int32]*k4ELR{}
	brokers := map[int32]map[int32]bool{}
	for _, p := range parts {
		var owner int32 = -1
		for _, r := range p.Replicas {
			if lost[r] {
				owner = r
				break
			}
		}
		if owner < 0 || !p.degraded() {
			continue
		}
		w := want[owner]
		if w == nil {
			w = &k4ELR{Brokers: []int32{}}
			want[owner] = w
			brokers[owner] = map[int32]bool{}
		}
		switch {
		case len(p.ELR) > 0:
			w.Resumable++
			for _, e := range p.ELR {
				brokers[owner][e] = true
			}
		case len(p.LKELR) > 0:
			w.Emptied++
		}
	}
	for id, w := range want {
		for e := range brokers[id] {
			w.Brokers = append(w.Brokers, e)
		}
		slices.Sort(w.Brokers)
	}
	return want
}

// diff compares what Koncierge says with what Kafka says, for the topics and the broker_lost
// problems; empty when they agree. lost is the set of brokers that are stopped.
func (b *k4Bench) diff(lost map[int32]bool) string {
	parts, err := b.describe()
	if err != nil {
		return "oracle: " + err.Error()
	}
	var diffs []string
	seen := map[string]bool{}
	for _, p := range parts {
		if !seen[p.Topic] {
			seen[p.Topic] = true
			var out struct {
				Partitions []k4APIPart `json:"partitions"`
			}
			if st := b.c.get(b.path("/topics/"+p.Topic), &out); st != 200 {
				diffs = append(diffs, fmt.Sprintf("topic %s: status %d", p.Topic, st))
				continue
			}
			byID := map[int32]k4APIPart{}
			for _, ap := range out.Partitions {
				byID[ap.ID] = ap
			}
			for _, kp := range parts {
				if kp.Topic == p.Topic {
					diffs = append(diffs, k4DiffPartition(kp, byID[kp.ID], b.has4)...)
				}
			}
		}
	}
	// The broker_lost problems: exactly the stopped brokers, each with the ELR Kafka tells.
	want := k4WantELR(parts, lost)
	got := map[int32]k4Issue{}
	for _, is := range b.issues() {
		if is.Kind == "broker_lost" {
			id, _ := strconv.Atoi(is.Subject)
			got[int32(id)] = is
		} else if is.Kind == "partitions_offline" || is.Kind == "under_min_isr" {
			diffs = append(diffs, "problem "+is.Kind+" (the partitions are those of lost brokers)")
		}
	}
	for id := range lost {
		is, ok := got[id]
		if !ok {
			diffs = append(diffs, fmt.Sprintf("no broker_lost for %d", id))
			continue
		}
		w := want[id]
		switch {
		case !b.has4 && is.ELR != nil:
			diffs = append(diffs, fmt.Sprintf("broker_lost %d has an elr on 3.9: %+v", id, *is.ELR))
		case !b.has4:
		case w == nil && is.ELR != nil:
			diffs = append(diffs, fmt.Sprintf("broker_lost %d: elr %+v, wanted none", id, *is.ELR))
		case w != nil && is.ELR == nil:
			diffs = append(diffs, fmt.Sprintf("broker_lost %d: no elr, wanted %+v", id, *w))
		case w != nil && (w.Resumable != is.ELR.Resumable || w.Emptied != is.ELR.Emptied || !slices.Equal(w.Brokers, k4Sorted(is.ELR.Brokers))):
			diffs = append(diffs, fmt.Sprintf("broker_lost %d: elr %+v, wanted %+v", id, *is.ELR, *w))
		}
	}
	for id := range got {
		if !lost[id] {
			diffs = append(diffs, fmt.Sprintf("broker_lost for %d, which runs", id))
		}
	}
	return strings.Join(diffs, "; ")
}

func k4DiffPartition(want k4Part, got k4APIPart, has4 bool) []string {
	var d []string
	id := fmt.Sprintf("%s-%d", want.Topic, want.ID)
	if got.Leader != want.Leader {
		d = append(d, fmt.Sprintf("%s: leader %d, Kafka %d", id, got.Leader, want.Leader))
	}
	if !slices.Equal(k4Sorted(got.ISR), want.ISR) {
		d = append(d, fmt.Sprintf("%s: isr %v, Kafka %v", id, got.ISR, want.ISR))
	}
	if !slices.Equal(got.Replicas, want.Replicas) {
		d = append(d, fmt.Sprintf("%s: replicas %v, Kafka %v", id, got.Replicas, want.Replicas))
	}
	deref := func(p *[]int32) []int32 {
		if p == nil {
			return []int32{}
		}
		return k4Sorted(*p)
	}
	if !has4 {
		if got.ELR != nil || got.LastKnownELR != nil {
			d = append(d, id+": elr or last_known_elr present on 3.9")
		}
		return d
	}
	if want.degraded() && (got.ELR == nil || got.LastKnownELR == nil) {
		d = append(d, id+": degraded and its ELR is not read")
	}
	if !slices.Equal(deref(got.ELR), want.ELR) {
		d = append(d, fmt.Sprintf("%s: elr %v, Kafka %v", id, deref(got.ELR), want.ELR))
	}
	if !slices.Equal(deref(got.LastKnownELR), want.LKELR) {
		d = append(d, fmt.Sprintf("%s: last_known_elr %v, Kafka %v", id, deref(got.LastKnownELR), want.LKELR))
	}
	return d
}

// --- the bench elr ------------------------------------------------------------------------------

func TestKafka4ClusterOnARealKafka(t *testing.T) {
	const cluster = "elr"
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	k4Up(t, k4ELRCompose, image)

	cl, err := kgo.NewClient(kgo.SeedBrokers(k4ELRPlain...), kgo.ClientID("recette-kafka4"),
		kgo.RequiredAcks(kgo.AllISRAcks()), kgo.RecordDeliveryTimeout(10*time.Second), kgo.ProduceRequestTimeout(5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	adm := kadm.NewClient(cl)
	waitFor(t, "the three brokers to be registered and a topic of three replicas to be made", 3*time.Minute, func() bool {
		r, err := adm.CreateTopic(t.Context(), 1, 3, map[string]*string{"min.insync.replicas": ptr("2")}, k4Topic)
		return err == nil && (r.Err == nil || errors.Is(r.Err, kerr.TopicAlreadyExists))
	})
	b := newK4Bench(t, image, cluster, k4ELRPlain, []string{"kc-elr-n1", "kc-elr-n2", "kc-elr-n3"})
	waitFor(t, "the first capture", 2*time.Minute, func() bool { return captureAt(b.c, cluster) > 0 })

	t.Run("features", func(t *testing.T) { k4Features(t, b, image) })
	t.Run("elr", func(t *testing.T) { k4ELRStops(t, b, cl, adm) })
	t.Run("isolated", func(t *testing.T) { k4Isolated(t, b, adm) })
}

func ptr[T any](v T) *T { return &v }

// k4Features: the features of the summary and the line of check are what kafka-features.sh describe says.
func k4Features(t *testing.T, b *k4Bench, image string) {
	// The oracle: the features that the tool says are finalized (level above 0).
	out, err := k4Exec("kc-elr-n1", 60*time.Second, "/opt/kafka/bin/kafka-features.sh", "--bootstrap-server", "localhost:9092", "describe")
	if err != nil {
		t.Fatal(err)
	}
	levels := map[string]int{} // by name; metadata.version is resolved below
	var mdName string
	for _, line := range strings.Split(out, "\n") {
		if !strings.HasPrefix(line, "Feature: ") {
			continue
		}
		m := regexp.MustCompile(`^Feature:\s+(\S+)\s.*FinalizedVersionLevel:\s*(\S+)`).FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("a line of kafka-features.sh describe without level: %q", line)
		}
		name := m[1]
		if name == "metadata.version" {
			mdName = m[2]
			continue
		}
		if n, err := strconv.Atoi(m[2]); err == nil && n > 0 {
			levels[name] = n
		}
	}
	if mdName == "" {
		t.Fatalf("kafka-features.sh describe says no metadata.version:\n%s", out)
	}
	// The number of the level of metadata.version: Kafka 4.4's tool maps its names to numbers (3.9's has no such command).
	mapOut, err := exec.Command("docker", "run", "--rm", "--entrypoint", "/opt/kafka/bin/kafka-features.sh", "apache/kafka:4.4.0", "version-mapping", "--release-version", mdName).CombinedOutput()
	if err != nil {
		t.Fatalf("version-mapping %s: %v\n%s", mdName, err, mapOut)
	}
	mm := regexp.MustCompile(`(?m)^metadata\.version=(\d+) \(` + regexp.QuoteMeta(mdName) + `\)`).FindStringSubmatch(string(mapOut))
	if mm == nil {
		t.Fatalf("version-mapping does not map %s:\n%s", mdName, mapOut)
	}
	mdLevel, _ := strconv.Atoi(mm[1])
	b.fact("kafka-features.sh describe: metadata.version %d (%s), finalized features %v", mdLevel, mdName, levels)
	if b.has4 && levels["eligible.leader.replicas.version"] < 1 {
		t.Fatalf("4.x without the ELR finalized: the bench cannot play the ELR (%v)", levels)
	}

	// The summary of the cluster.
	type feat struct {
		Name      string `json:"name"`
		Level     int    `json:"level"`
		LevelName string `json:"level_name"`
	}
	var sum struct {
		Features *[]feat `json:"features"`
	}
	b.until("the features in the summary", time.Minute, func() string {
		sum.Features = nil
		if st := b.c.get(b.path("/summary"), &sum); st != 200 || sum.Features == nil {
			return fmt.Sprintf("status %d, features %v", st, sum.Features)
		}
		return ""
	})
	got := map[string]feat{}
	for _, f := range *sum.Features {
		got[f.Name] = f
	}
	if g, ok := got["metadata.version"]; !ok || g.Level != mdLevel || g.LevelName != mdName {
		t.Errorf("summary: metadata.version %+v, kafka-features.sh: %d (%s)", g, mdLevel, mdName)
	}
	for name, lvl := range levels {
		if g, ok := got[name]; !ok || g.Level != lvl {
			t.Errorf("summary: %s %+v, kafka-features.sh: %d", name, g, lvl)
		}
	}
	for name := range got {
		if _, ok := levels[name]; !ok && name != "metadata.version" {
			t.Errorf("summary lists %s, which kafka-features.sh does not say finalized", name)
		}
	}
	b.fact("summary.features: %d features, equal to kafka-features.sh describe", len(got))

	// The line features of koncierge check: metadata.version first, then the others by name.
	names := make([]string, 0, len(levels))
	for n := range levels {
		names = append(names, n)
	}
	slices.Sort(names)
	wantLine := fmt.Sprintf("metadata.version %d (%s)", mdLevel, mdName)
	for _, n := range names {
		wantLine += fmt.Sprintf(", %s %d", n, levels[n])
	}
	chk, code := offsCheck(t, offsCluster(b.cluster, k4ELRPlain, "", ""))
	m := regexp.MustCompile(`(?m)^\s*\S+\s+features\s+(.*?)\s*$`).FindStringSubmatch(chk)
	if m == nil {
		t.Fatalf("check has no line features (exit %d):\n%s", code, chk)
	}
	// The line ends with the duration of the step, "(3ms)".
	line := regexp.MustCompile(`\s+\(\d+(\.\d+)?(µs|ms|s)\)$`).ReplaceAllString(m[1], "")
	if line != wantLine {
		t.Errorf("check line features:\n  got  %q\n  want %q", line, wantLine)
	}
	if !regexp.MustCompile(`(?m)^\s*ok\s+features\s`).MatchString(chk) {
		t.Errorf("the line features of check is not ok:\n%s", chk)
	}
	b.fact("check: the line features is %q", line)
	_ = image
}

// k4ELRStops stops the three replicas of a topic one after the other and brings brokers back.
func k4ELRStops(t *testing.T, b *k4Bench, cl *kgo.Client, adm *kadm.Client) {
	ctx := t.Context()
	var noELR *k4Watcher
	if !b.has4 {
		noELR = b.watch(time.Second, b.noELRCheck)
		defer noELR.Stop()
	}
	// Fifty messages, acks=all, before any stop: what a clean election must keep.
	for i := range 50 {
		if res := cl.ProduceSync(ctx, &kgo.Record{Topic: k4Topic, Value: []byte(fmt.Sprintf("m%d", i))}); res.FirstErr() != nil {
			t.Fatalf("produce %d: %v", i, res.FirstErr())
		}
	}

	// At rest: Koncierge and Kafka agree, nothing lost.
	b.until("the state at rest", time.Minute, func() string { return b.diff(map[int32]bool{}) })
	parts, _ := b.describe()
	var leader int32 = -1
	for _, p := range parts {
		if p.Topic == k4Topic {
			leader = p.Leader
		}
	}
	if leader < 1 {
		t.Fatalf("no leader for %s: %+v", k4Topic, parts)
	}
	var others []int32
	for _, id := range []int32{1, 2, 3} {
		if id != leader {
			others = append(others, id)
		}
	}
	a, bb, last := others[0], others[1], leader // stopped in this order: the leader last
	name := func(id int32) string { return fmt.Sprintf("kc-elr-n%d", id) }
	b.fact("the leader of %s is %d: stopped last; the others stop in the order %d, %d", k4Topic, leader, a, bb)
	lost := map[int32]bool{}
	var stopAt time.Time

	// Stage 1: one replica stopped. ISR of two = the min ISR: nothing degraded, no ELR.
	b.stop(name(a))
	stopAt, lost[a] = time.Now(), true
	d := b.until("the stage 1 (broker "+strconv.Itoa(int(a))+" stopped)", 2*time.Minute, func() string { return b.diff(lost) })
	b.fact("stage 1, broker %d stopped: broker_lost %d seen %.0f s after the stop returned (%.0f s of waiting), ISR still of two, no ELR", a, a, time.Since(stopAt).Seconds(), d.Seconds())

	// Stage 2: two replicas stopped. ISR of one, under the min ISR: the ELR holds the stopped replica of the ISR.
	b.stop(name(bb))
	stopAt, lost[bb] = time.Now(), true
	if b.has4 {
		// What Kafka says must not be empty, or the test would prove nothing.
		d = b.until("the ELR of Kafka at the stage 2", 2*time.Minute, func() string {
			ps, err := b.describe()
			if err != nil {
				return err.Error()
			}
			for _, p := range ps {
				if p.Topic == k4Topic && !slices.Equal(p.ELR, []int32{bb}) {
					return fmt.Sprintf("Kafka: leader %d isr %v elr %v, wanted elr [%d]", p.Leader, p.ISR, p.ELR, bb)
				}
			}
			return ""
		})
		b.fact("stage 2, broker %d stopped: Kafka puts [%d] in the ELR %.0f s after the stop returned", bb, bb, time.Since(stopAt).Seconds())
	}
	d = b.until("the stage 2 (brokers "+fmt.Sprint(a, bb)+" stopped)", 2*time.Minute, func() string { return b.diff(lost) })
	if b.has4 {
		b.fact("stage 2: the API and the broker_lost problems say the ELR of Kafka %.0f s after the stop returned (%.0f s of polling)", time.Since(stopAt).Seconds(), d.Seconds())
	} else {
		b.fact("stage 2: the API and the problems agree with Kafka, no elr field anywhere, %.0f s after the stop returned", time.Since(stopAt).Seconds())
	}
	// Production with acks=all is blocked: the ISR is under the min ISR.
	if res := cl.ProduceSync(ctx, &kgo.Record{Topic: k4Topic, Value: []byte("blocked")}); res.FirstErr() == nil {
		t.Errorf("a produce with acks=all succeeded with the ISR under the min ISR")
	} else {
		b.fact("stage 2: produce acks=all refused: %v", res.FirstErr())
	}

	// Stage 3: the last replica stops: no broker left, nothing to read. What Koncierge says is a fact.
	b.stop(name(last))
	stopAt = time.Now()
	time.Sleep(15 * time.Second)
	var sum struct {
		Live   bool     `json:"live"`
		Errors []string `json:"errors"`
	}
	st := b.c.get(b.path("/summary"), &sum)
	b.fact("stage 3, the three brokers stopped (15 s): summary status %d, live %v, errors %v; issues %s", st, sum.Live, sum.Errors, k4Kinds(b.issues()))

	// Stage 4: a broker OUT of the ELR is back (the first stopped). It changes nothing: still offline, the same
	// brokers awaited. Koncierge reads the cluster again by itself, with no restart.
	b.start(name(a))
	delete(lost, a)
	lost[last] = true
	startAt := time.Now()
	var before []k4Part
	// Kafka alone first: the state it reaches with this broker back.
	b.until("Kafka to settle at the stage 4", 5*time.Minute, func() string {
		if _, err := b.describe(); err != nil {
			return err.Error()
		}
		return ""
	})
	d = b.until("Koncierge to read the cluster again and agree with Kafka at the stage 4", 3*time.Minute, func() string {
		ps, err := b.describe()
		if err != nil {
			return "oracle: " + err.Error()
		}
		for _, p := range ps {
			if p.Topic == k4Topic && p.Leader >= 0 {
				return fmt.Sprintf("Kafka: leader %d, the partition is not offline", p.Leader)
			}
			if p.Topic == k4Topic && b.has4 && !slices.Equal(p.ELR, k4Sorted([]int32{bb, last})) {
				return fmt.Sprintf("Kafka: elr %v, wanted %v", p.ELR, []int32{bb, last})
			}
		}
		before = ps
		return b.diff(lost)
	})
	b.fact("stage 4, broker %d back (out of the ELR): offline, and Koncierge agrees with Kafka %.0f s after its start", a, time.Since(startAt).Seconds())
	if b.has4 {
		for _, is := range b.issues() {
			if is.Kind == "broker_lost" && is.ELR != nil && (!slices.Equal(k4Sorted(is.ELR.Brokers), k4Sorted([]int32{bb, last})) || is.ELR.Resumable != 1) {
				t.Errorf("stage 4: broker_lost %s: elr %+v, wanted resumable 1, brokers %v", is.Subject, *is.ELR, []int32{bb, last})
			}
		}
	}
	// It stays so: three more captures and 20 s later, Kafka and Koncierge still say the same.
	offsCaptures(t, b.c, b.cluster, 3, 2*time.Minute)
	time.Sleep(20 * time.Second)
	after, err := b.describe()
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(before) != fmt.Sprint(after) {
		t.Errorf("stage 4: Kafka changed while only the broker out of the ELR was back:\n before %+v\n after  %+v", before, after)
	}
	if df := b.diff(lost); df != "" {
		t.Errorf("stage 4, later: %s", df)
	}
	b.fact("stage 4: 3 captures and 20 s later nothing changed: still offline, the same brokers awaited")

	// Stage 5: a broker of the ELR is back, and the partition opens. On 3.9 (no ELR) only the last leader reopens it.
	back := bb
	if !b.has4 {
		back = last
	}
	b.start(name(back))
	delete(lost, back)
	startAt = time.Now()
	b.until("the partition to reopen after the return of broker "+strconv.Itoa(int(back)), 5*time.Minute, func() string {
		ps, err := b.describe()
		if err != nil {
			return "oracle: " + err.Error()
		}
		for _, p := range ps {
			if p.Topic == k4Topic {
				if p.Leader < 0 {
					return "Kafka: still offline"
				}
			}
		}
		return ""
	})
	b.fact("stage 5, broker %d back: Kafka elects a leader %.0f s after its start", back, time.Since(startAt).Seconds())
	d = b.until("Koncierge to agree after the reopening", 2*time.Minute, func() string { return b.diff(lost) })
	b.fact("stage 5: Koncierge says the same as Kafka %.0f s after the start", time.Since(startAt).Seconds())
	// No loss: the 50 messages are all there.
	ends, err := adm.ListEndOffsets(ctx, k4Topic)
	if err != nil {
		t.Errorf("end offsets: %v", err)
	} else if e, ok := ends.Lookup(k4Topic, 0); !ok || e.Err != nil || e.Offset != 50 {
		t.Errorf("end offset of the partition after the reopening: %+v (ok %v), wanted 50 (a clean election loses nothing)", e, ok)
	} else {
		b.fact("stage 5: the end offset is 50, no message lost")
	}

	if !b.has4 {
		// Kafka 3.9, over the whole test (the watcher polled once a second since before the first stop): no ELR
		// field anywhere, and no collection error that the ELR request would cause.
		if v := noELR.Stop(); len(v) > 0 {
			t.Errorf("Kafka 3.9: %d readings with an ELR field or a collection error about its request, the first: %s", len(v), v[0])
		}
		raw := strings.ToLower(b.srv.log.String())
		for _, bad := range []string{"eligible", "describetopicpartitions", "describe topic partitions"} {
			if strings.Contains(raw, bad) {
				t.Errorf("the log of Koncierge mentions %q on Kafka 3.9", bad)
			}
		}
		b.fact("3.9: for the whole test (%d readings of the topic, the problems and the summary) no elr field, no mention of the ELR request in the collection errors or the log", noELR.Readings())
	}
}

// k4Collection says how the collection of a cluster stands (status, topology error), for a fact.
func k4Collection(b *k4Bench) string {
	var sum struct {
		Live       bool     `json:"live"`
		Errors     []string `json:"errors"`
		Collection struct {
			TopologyOK    bool   `json:"last_topology_ok"`
			TopologyError string `json:"topology_error"`
		} `json:"collection"`
	}
	st := b.c.get(b.path("/summary"), &sum)
	return fmt.Sprintf("status %d, live %v, last_topology_ok %v, %q, errors %q", st, sum.Live, sum.Collection.TopologyOK, sum.Collection.TopologyError, sum.Errors)
}

// k4Verdict words the result of a command for a fact.
func k4Verdict(err error) string {
	if err == nil {
		return "answers"
	}
	return "does not answer (" + strings.Split(err.Error(), "\n")[0] + ")"
}

func k4Kinds(items []k4Issue) string {
	var out []string
	for _, i := range items {
		out = append(out, i.Kind+":"+i.Subject)
	}
	return "[" + strings.Join(out, " ") + "]"
}

// --- a watcher of the API, off the goroutine of the test ----------------------------------------------

// k4Watcher polls the problems of a cluster (and whatever its check reads) on its own goroutine, and
// remembers each problem it saw, so that a test can say "never" over a whole phase and not only at the
// moments it looks.
type k4Watcher struct {
	mu       sync.Mutex
	first    map[string]time.Time // "kind" and "kind:subject": the first reading that had the problem
	last     map[string]time.Time // the last
	bad      []string
	readings int
	stop     chan struct{}
	done     chan struct{}
	once     sync.Once
}

// watch starts a watcher on the cluster of the bench; check (optional) gets the body of a path of the cluster
// (nil when the answer is not a 200) and gives what is wrong.
func (b *k4Bench) watch(every time.Duration, check func(get func(suffix string) []byte) []string) *k4Watcher {
	w := &k4Watcher{first: map[string]time.Time{}, last: map[string]time.Time{}, stop: make(chan struct{}), done: make(chan struct{})}
	addr, base := b.srv.addr, b.path("")
	hc := &http.Client{Timeout: 10 * time.Second}
	get := func(suffix string) []byte {
		resp, err := hc.Get("http://" + addr + base + suffix)
		if err != nil {
			return nil
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 {
			return nil
		}
		return body
	}
	go func() {
		defer close(w.done)
		for {
			now := time.Now()
			var is struct {
				Items []struct {
					Kind    string `json:"kind"`
					Subject string `json:"subject"`
				} `json:"items"`
			}
			if body := get("/issues"); body != nil && json.Unmarshal(body, &is) == nil {
				w.mu.Lock()
				w.readings++
				for _, it := range is.Items {
					for _, key := range []string{it.Kind, it.Kind + ":" + it.Subject} {
						if _, ok := w.first[key]; !ok {
							w.first[key] = now
						}
						w.last[key] = now
					}
				}
				w.mu.Unlock()
			}
			if check != nil {
				if v := check(get); len(v) > 0 {
					w.mu.Lock()
					w.bad = append(w.bad, v...)
					w.mu.Unlock()
				}
			}
			select {
			case <-w.stop:
				return
			case <-time.After(every):
			}
		}
	}()
	return w
}

// Stop ends the watch (more than once is fine) and gives what its check found wrong.
func (w *k4Watcher) Stop() []string {
	w.once.Do(func() { close(w.stop) })
	<-w.done
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.bad)
}

// Seen says when a problem ("kind" or "kind:subject") was first read, if it ever was.
func (w *k4Watcher) Seen(key string) (time.Time, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	t, ok := w.first[key]
	return t, ok
}

// Last says when a problem was last read.
func (w *k4Watcher) Last(key string) time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.last[key]
}

// Readings is how many times the problems were read.
func (w *k4Watcher) Readings() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.readings
}

// noELRCheck is the check of a watcher on Kafka 3.9: no ELR field in the topic, the problems or the summary, and
// no collection error about the request of the ELR.
func (b *k4Bench) noELRCheck(get func(suffix string) []byte) []string {
	var bad []string
	for _, suffix := range []string{"/topics/" + k4Topic, "/issues", "/summary"} {
		body := strings.ToLower(string(get(suffix)))
		for _, token := range []string{`"elr":`, `"last_known_elr":`, "eligible", "describetopicpartitions", "describe topic partitions"} {
			if strings.Contains(body, token) {
				bad = append(bad, fmt.Sprintf("%s: %s in %s", time.Now().Format("15:04:05"), token, suffix))
			}
		}
	}
	return bad
}

// --- the broker cut from its controller ---------------------------------------------------------

// k4Answers asks a broker ApiVersions (v0) on a listener, and says whether it answers. It is the probe of
// the bench: Koncierge's own is not used to prove what Koncierge says.
func k4Answers(addr string) error {
	conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	const client = "recette"
	req := make([]byte, 0, 32)
	req = byteorder.BigEndian.AppendUint16(req, 18) // ApiVersions
	req = byteorder.BigEndian.AppendUint16(req, 0)  // v0
	req = byteorder.BigEndian.AppendUint32(req, 7)  // correlation id
	req = byteorder.BigEndian.AppendUint16(req, uint16(len(client)))
	req = append(req, client...)
	frame := byteorder.BigEndian.AppendUint32(nil, uint32(len(req)))
	if _, err := conn.Write(append(frame, req...)); err != nil {
		return err
	}
	head := make([]byte, 8) // size, correlation id
	if _, err := io.ReadFull(conn, head); err != nil {
		return err
	}
	if byteorder.BigEndian.Uint32(head[4:8]) != 7 {
		return fmt.Errorf("a response of another request")
	}
	return nil
}

// docker runs the docker CLI and fails the test when it fails.
func (b *k4Bench) docker(args ...string) {
	b.t.Helper()
	if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
		b.t.Fatalf("docker %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// drop takes a broker out of the oracle's list (it is cut, stopped or restarting).
func (b *k4Bench) drop(name string) {
	b.alive = slices.DeleteFunc(b.alive, func(n string) bool { return n == name })
}

// restoreAll starts the brokers that are stopped and waits for Koncierge and Kafka to be at rest.
func (b *k4Bench) restoreAll(names []string) {
	b.t.Helper()
	for _, n := range names {
		if !slices.Contains(b.alive, n) {
			b.start(n)
		}
	}
	b.until("every broker back, the topics whole and Koncierge at rest", 5*time.Minute, func() string { return b.diff(map[int32]bool{}) })
}

// restart is docker restart of a broker, with its clean stop; the oracle skips it while it restarts.
func (b *k4Bench) restart(name string) {
	b.t.Helper()
	b.drop(name)
	b.docker("restart", "-t", "30", name)
	b.alive = append(b.alive, name)
}

// mapBrokers reads the brokers of the map of the cluster: id -> {lost, fenced}.
func (b *k4Bench) mapBrokers() map[int32][2]bool {
	var m struct {
		Racks []struct {
			Machines []struct {
				Brokers []struct {
					ID     int32 `json:"id"`
					Lost   bool  `json:"lost"`
					Fenced bool  `json:"fenced"`
				} `json:"brokers"`
			} `json:"machines"`
		} `json:"racks"`
	}
	out := map[int32][2]bool{}
	if st := b.c.get(b.path("/map"), &m); st != 200 {
		return out
	}
	for _, r := range m.Racks {
		for _, mc := range r.Machines {
			for _, br := range mc.Brokers {
				out[br.ID] = [2]bool{br.Lost, br.Fenced}
			}
		}
	}
	return out
}

// problem is the problem of a kind and a subject, if it is there now.
func (b *k4Bench) problem(kind, subject string) *k4Issue {
	for _, is := range b.issues() {
		if is.Kind == kind && is.Subject == subject {
			is := is
			return &is
		}
	}
	return nil
}

// k4Cut is the broker n (1 to 3) cut from its controller (a network disconnect), on the bench elr: the broker
// keeps its listener of the clients, leaves the metadata, and Koncierge calls it lost during the confirmation
// delay (30 s since the first reading that does not list it, one cycle more at most) and then isolated
// (broker_fenced), never lost again; reconnected, the problem falls. Broker 1 is the broker that Koncierge asks
// first (the lowest id): the view that an isolated broker answers is stale, and must not stand for the cluster.
func k4Cut(t *testing.T, b *k4Bench, adm *kadm.Client, n int) {
	const (
		ctlNet   = "kc-elr_control"
		isoTopic = "kc-iso-t"
	)
	var (
		iso     = int32(n)
		isoName = fmt.Sprintf("kc-elr-n%d", n)
		isoAddr = fmt.Sprintf("127.0.0.1:1817%d", n)
		isoIP   = fmt.Sprintf("172.31.96.1%d", n)
		isoKey  = fmt.Sprintf("broker_fenced:%d", n)
		lostKey = fmt.Sprintf("broker_lost:%d", n)
	)
	all := []string{"kc-elr-n1", "kc-elr-n2", "kc-elr-n3"}
	b.restoreAll(all)
	waitFor(t, "the topic of the isolated broker", 2*time.Minute, func() bool {
		// kadm gives the refusal of an existing topic as the error of the call: the second cut finds it there.
		r, err := adm.CreateTopic(t.Context(), 6, 3, map[string]*string{"min.insync.replicas": ptr("2")}, isoTopic)
		return errors.Is(err, kerr.TopicAlreadyExists) || (err == nil && (r.Err == nil || errors.Is(r.Err, kerr.TopicAlreadyExists)))
	})
	b.until("Koncierge at rest with the topic", 2*time.Minute, func() string { return b.diff(map[int32]bool{}) })

	// The bench: the inter-broker listener is on the network of the controller, and the listener of the clients
	// survives the disconnect of that network (the network of the clients is the gateway network of the container).
	nets, err := exec.Command("docker", "inspect", "-f", "{{range $k, $v := .NetworkSettings.Networks}}{{$k}} {{end}}", isoName).CombinedOutput()
	if err != nil {
		t.Fatalf("inspect: %v\n%s", err, nets)
	}
	adv, err := k4Exec(isoName, 30*time.Second, "printenv", "KAFKA_ADVERTISED_LISTENERS")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(nets), ctlNet) || !strings.Contains(adv, "PLAINTEXT://"+isoIP+":9092") {
		t.Fatalf("the bench is not the one expected: networks %q, advertised %q", nets, adv)
	}
	if err := k4Answers(isoAddr); err != nil {
		t.Fatalf("broker %d does not answer on %s before the cut: %v", iso, isoAddr, err)
	}
	b.fact("the bench: %s is on the networks %s with the advertised listeners %s", isoName, strings.TrimSpace(string(nets)), strings.TrimSpace(adv))

	// The partitions that name the broker (Kafka's own description, from a broker that stays).
	b.drop(isoName)
	parts, err := b.describe()
	if err != nil {
		t.Fatal(err)
	}
	b.alive = append(b.alive, isoName)
	wantParts := 0
	for _, p := range parts {
		if slices.Contains(p.Replicas, iso) {
			wantParts++
		}
	}

	// 1. Cut from the controller: isolated, not lost.
	w := b.watch(100*time.Millisecond, nil)
	defer w.Stop()
	b.drop(isoName)
	b.docker("network", "disconnect", ctlNet, isoName)
	cutAt := time.Now()
	b.until(fmt.Sprintf("broker_fenced for broker %d", n), 3*time.Minute, func() string {
		if b.problem("broker_fenced", strconv.Itoa(n)) == nil {
			return "no " + isoKey + "; problems " + k4Kinds(b.issues())
		}
		return ""
	})
	// The watcher reads on its own, every 100 ms: the reading above may be ahead of it, so its own reading is awaited
	// (without it "seen" is the zero time, and the three checks below fail on a date that was never read).
	seen, sawIso := w.Seen(isoKey)
	for wait := time.Now().Add(10 * time.Second); !sawIso && time.Now().Before(wait); seen, sawIso = w.Seen(isoKey) {
		time.Sleep(50 * time.Millisecond)
	}
	if !sawIso {
		t.Fatalf("the watcher never read %s in the 10 s after the API gave it", isoKey)
	}
	lostAt, wasLost := w.Seen(lostKey)
	lostFor := "never read lost"
	if wasLost {
		lostFor = fmt.Sprintf("broker_lost read from %.1f s to %.1f s", lostAt.Sub(cutAt).Seconds(), w.Last(lostKey).Sub(cutAt).Seconds())
	}
	b.fact("broker %d cut from the controller: broker_fenced read %.1f s after the disconnect (%s)", iso, seen.Sub(cutAt).Seconds(), lostFor)
	// The confirmation is a matter of time: lost until the broker has answered for 30 s since the first reading
	// that did not list it (read 8 to 10 s after the cut, the cycle of the bench being 2 s), isolated after, and
	// no broker_lost once it is isolated.
	if d := seen.Sub(cutAt); d < 30*time.Second || d > 60*time.Second {
		t.Errorf("broker_fenced was read %.1f s after the disconnect: wanted the 30 s of confirmation and a cycle or two more (30 to 60 s)", d.Seconds())
	}
	if wasLost && w.Last(lostKey).After(seen) {
		t.Errorf("%s was read %.1f s after the disconnect, after %s (first read at %.1f s): an isolated broker is never lost again", lostKey, w.Last(lostKey).Sub(cutAt).Seconds(), isoKey, seen.Sub(cutAt).Seconds())
	}
	if wasLost && seen.Sub(lostAt) > 45*time.Second {
		t.Errorf("%s was read %.1f s before %s: the confirmation lasts 30 s and a cycle", lostKey, seen.Sub(lostAt).Seconds(), isoKey)
	}
	if err := k4Answers(isoAddr); err != nil {
		t.Errorf("the isolated broker does not answer on its listener of the clients: %v", err)
	}
	fenced := b.problem("broker_fenced", strconv.Itoa(n))
	if fenced.Severity != "warn" {
		t.Errorf("broker_fenced severity %q, wanted warn", fenced.Severity)
	}
	if fenced.Counts.Partitions != wantParts {
		t.Errorf("broker_fenced counts %d partitions, Kafka says %d name broker %d", fenced.Counts.Partitions, wantParts, iso)
	}
	b.fact("broker_fenced: counts %+v, severity %s; Kafka: %d partitions name broker %d", fenced.Counts, fenced.Severity, wantParts, iso)
	mp := b.mapBrokers()
	if !mp[iso][1] || !mp[iso][0] {
		t.Errorf("the map: broker %d {lost, fenced} %v; wanted lost and fenced", n, mp[iso])
	}
	for id := int32(1); id <= 3; id++ {
		if id != iso && (mp[id][0] || mp[id][1]) {
			t.Errorf("the map: broker %d {lost, fenced} %v; wanted neither", id, mp[id])
		}
	}
	// It holds: 30 s later still isolated, never lost, nothing doubled, and Koncierge says what Kafka says.
	time.Sleep(30 * time.Second)
	if b.problem("broker_fenced", strconv.Itoa(n)) == nil {
		t.Errorf("30 s later the problem %s is gone; problems %s", isoKey, k4Kinds(b.issues()))
	}
	if df := b.diff(map[int32]bool{}); df != "" {
		t.Errorf("isolated for 30 s: %s", df)
	}
	if err := k4Answers(isoAddr); err != nil {
		t.Errorf("30 s later the isolated broker does not answer: %v", err)
	}
	w.Stop()
	for _, key := range []string{"partitions_offline", "under_min_isr", "broker_mute"} {
		if at, ok := w.Seen(key); ok {
			t.Errorf("isolated broker: %s read %.1f s after the disconnect", key, at.Sub(cutAt).Seconds())
		}
	}
	if w.Last(lostKey).After(seen) {
		t.Errorf("%s was read again after %s, in the 30 s that it held", lostKey, isoKey)
	}

	// 2. Back on the network of the controller: the problem falls when the broker is back in the metadata.
	w = b.watch(100*time.Millisecond, nil)
	defer w.Stop()
	b.docker("network", "connect", "--ip", isoIP, ctlNet, isoName)
	backAt := time.Now()
	b.until("the problem "+isoKey+" to fall", 3*time.Minute, func() string {
		if b.problem("broker_fenced", strconv.Itoa(n)) != nil {
			return isoKey + " still there"
		}
		return ""
	})
	fall := time.Since(backAt)
	b.alive = append(b.alive, isoName)
	b.until("the topics whole and Koncierge at rest", 5*time.Minute, func() string { return b.diff(map[int32]bool{}) })
	b.fact("broker %d reconnected: broker_fenced gone %.1f s after the connect, at rest (ISR whole) %.1f s", iso, fall.Seconds(), time.Since(backAt).Seconds())
	w.Stop()
	for _, key := range []string{lostKey, "partitions_offline", "under_min_isr", "broker_mute"} {
		if at, ok := w.Seen(key); ok {
			t.Errorf("reconnected broker: %s read %.1f s after the connect", key, at.Sub(backAt).Seconds())
		}
	}
}

// k4Isolated plays the broker 3 cut from its controller, then the stops and the restarts, and then the cut of
// the broker of the lowest id.
func k4Isolated(t *testing.T, b *k4Bench, adm *kadm.Client) {
	t.Run("broker 3", func(t *testing.T) {
		k4Cut(t, b, adm, 3)
		k4StopsAndRestarts(t, b)
	})
	t.Run("lowest id", func(t *testing.T) { k4Cut(t, b, adm, 1) })
}

// k4StopsAndRestarts: a stopped broker is lost, never isolated, even in the seconds in which it finishes its
// controlled stop and answers; a broker that restarts is never isolated, even for a reading.
func k4StopsAndRestarts(t *testing.T, b *k4Bench) {
	const (
		iso     = int32(3)
		isoName = "kc-elr-n3"
		lostKey = "broker_lost:3"
	)
	// 3. Stopped: lost, never isolated.
	w := b.watch(100*time.Millisecond, nil)
	defer w.Stop()
	stopBegin := time.Now()
	b.stop(isoName)
	stopAt := time.Now()
	b.until("broker_lost for the stopped broker 3", 3*time.Minute, func() string {
		if b.problem("broker_lost", "3") == nil {
			return "no broker_lost:3; problems " + k4Kinds(b.issues())
		}
		return ""
	})
	b.fact("broker %d stopped (docker stop -t 30): broker_lost read %.1f s after the stop returned", iso, time.Since(stopAt).Seconds())
	time.Sleep(20 * time.Second)
	if b.problem("broker_lost", "3") == nil {
		t.Errorf("20 s later broker_lost:3 is gone; problems %s", k4Kinds(b.issues()))
	}
	w.Stop()
	if at, ok := w.Seen("broker_fenced"); ok {
		lostAt, _ := w.Seen(lostKey)
		t.Errorf("a stopped broker was read as isolated: broker_fenced:3 read from %.1f s to %.1f s after the start of docker stop (it returned at %.1f s; broker_lost:3 first read at %.1f s)",
			at.Sub(stopBegin).Seconds(), w.Last("broker_fenced").Sub(stopBegin).Seconds(), stopAt.Sub(stopBegin).Seconds(), lostAt.Sub(stopBegin).Seconds())
	}
	b.start(isoName)
	b.until("the stopped broker back and Koncierge at rest", 5*time.Minute, func() string { return b.diff(map[int32]bool{}) })

	// 4. Restarts: never isolated, not even for a reading.
	for _, name := range []string{"kc-elr-n3", "kc-elr-n2", "kc-elr-n1"} {
		w = b.watch(50*time.Millisecond, nil)
		defer w.Stop()
		begin := time.Now()
		b.restart(name)
		b.until("the restarted "+name+" back and Koncierge at rest", 5*time.Minute, func() string { return b.diff(map[int32]bool{}) })
		w.Stop()
		if _, ok := w.Seen("broker_fenced"); ok {
			t.Errorf("%s restarted: broker_fenced was read", name)
		}
		lost := "broker_lost not read at all"
		if at, ok := w.Seen("broker_lost:" + strings.TrimPrefix(name, "kc-elr-n")); ok {
			lost = fmt.Sprintf("broker_lost read %.0f s after the start of the restart", at.Sub(begin).Seconds())
		}
		b.fact("%s restarted (docker restart -t 30, back and at rest %.0f s): never broker_fenced in %d readings, one each 50 ms; %s", name, time.Since(begin).Seconds(), w.Readings(), lost)
	}
}

// --- three dedicated controllers --------------------------------------------------------------

func TestKafka4DedicatedControllerOnARealKafka(t *testing.T) {
	const cluster = "metad3k4"
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	k4Up(t, metad3Compose, image)
	cl, err := kgo.NewClient(kgo.SeedBrokers(metad3Plain...), kgo.ClientID("recette-kafka4-metad3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	adm := kadm.NewClient(cl)
	waitFor(t, "the three brokers to be registered and a topic of three replicas to be made", 3*time.Minute, func() bool {
		r, err := adm.CreateTopic(t.Context(), 3, 3, nil, metadTopic)
		return err == nil && (r.Err == nil || errors.Is(r.Err, kerr.TopicAlreadyExists))
	})
	b := newK4Bench(t, image, cluster, metad3Plain, []string{"kc-metad3-n1", "kc-metad3-n2", "kc-metad3-n3"})
	waitFor(t, "the first capture", 2*time.Minute, func() bool { return captureAt(b.c, cluster) > 0 })
	offsCaptures(t, b.c, cluster, 4, 2*time.Minute)

	problems := func() (ctl *k4Issue, lost []string) {
		for _, is := range b.issues() {
			switch is.Kind {
			case "controller_lost":
				is := is
				ctl = &is
			case "broker_lost":
				lost = append(lost, is.Subject)
			}
		}
		return ctl, lost
	}
	if ctl, lost := problems(); ctl != nil || len(lost) > 0 {
		t.Fatalf("at rest: controller_lost %+v, broker_lost %v", ctl, lost)
	}
	b.fact("at rest after 4 captures: neither controller_lost nor broker_lost")

	// The leader of the quorum (kafka-metadata-quorum.sh): the two followers are the ones that stop.
	out, err := k4Exec("kc-metad3-n1", 60*time.Second, "/opt/kafka/bin/kafka-metadata-quorum.sh", "--bootstrap-server", "localhost:9092", "describe", "--status")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`LeaderId:\s+(\d+)`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("the quorum has no leader:\n%s", out)
	}
	leader, _ := strconv.Atoi(m[1])
	var followers []int
	for _, id := range []int{3000, 3001, 3002} {
		if id != leader {
			followers = append(followers, id)
		}
	}
	container := func(id int) string { return fmt.Sprintf("kc-metad3-c%d", id-2999) }
	b.fact("the leader of the quorum is %d; the followers %v stop", leader, followers)

	// From the first stop to the return of the controllers, the brokers answer: no broker_lost and no
	// broker_mute may be read, at any moment (the quorum that does not answer is not a broker that does not).
	// And once the first controller is silent, controller_lost is read at every reading until the controllers
	// are back: when the quorum is no longer readable the last state known stays, and the loss takes its place.
	var armed atomic.Bool
	w := b.watch(500*time.Millisecond, func(get func(string) []byte) []string {
		if !armed.Load() {
			return nil
		}
		var is struct {
			Items []struct {
				Kind string `json:"kind"`
			} `json:"items"`
		}
		body := get("/issues")
		if body == nil || json.Unmarshal(body, &is) != nil {
			return nil
		}
		for _, it := range is.Items {
			if it.Kind == "controller_lost" {
				return nil
			}
		}
		return []string{time.Now().Format("15:04:05.000") + ": no controller_lost"}
	})
	defer w.Stop()

	// One controller stopped: warn, 2 of 3, and no broker_lost.
	first := followers[0]
	b.stop(container(first))
	stopAt := time.Now()
	d := b.until("controller_lost, warn, 2 of 3", 3*time.Minute, func() string {
		ctl, lost := problems()
		switch {
		case len(lost) > 0:
			return fmt.Sprintf("broker_lost %v", lost)
		case ctl == nil:
			return "no controller_lost"
		case ctl.Severity != "warn" || ctl.Quorum == nil || ctl.Quorum.Responding != 2 || ctl.Quorum.Voters != 3 || ctl.Quorum.Unread:
			return fmt.Sprintf("controller_lost %+v quorum %+v", *ctl, ctl.Quorum)
		case len(ctl.Items) != 1 || ctl.Items[0].Name != strconv.Itoa(first):
			return fmt.Sprintf("controller_lost items %+v, wanted [%d]", ctl.Items, first)
		}
		return ""
	})
	b.fact("controller %d stopped: controller_lost warn, 2 of 3 respond, %.0f s after the stop returned (%.0f s of polling), no broker_lost", first, time.Since(stopAt).Seconds(), d.Seconds())
	offsCaptures(t, b.c, cluster, 2, 2*time.Minute)
	armed.Store(true)

	// Two stopped: the quorum has lost its majority and no longer answers. The alert stays (the state that was
	// known), then it is severe, the quorum unread, within 150 s of the stop.
	second := followers[1]
	b.stop(container(second))
	stopAt = time.Now()
	var shown, prev string
	d = b.until("controller_lost severe with the quorum unread", 5*time.Minute, func() string {
		ctl, _ := problems()
		state := "no controller_lost; issues " + k4Kinds(b.issues()) + "; " + k4Collection(b)
		if ctl != nil && ctl.Quorum != nil {
			state = fmt.Sprintf("controller_lost %s, quorum %+v", ctl.Severity, *ctl.Quorum)
		}
		if state != prev {
			b.fact("%.0f s after the second stop returned: %s", time.Since(stopAt).Seconds(), state)
			prev = state
		}
		if ctl == nil {
			return "no controller_lost at all"
		}
		if ctl.Quorum == nil {
			return "controller_lost without quorum"
		}
		shown = fmt.Sprintf("%s, quorum %+v, items %+v", ctl.Severity, *ctl.Quorum, ctl.Items)
		if ctl.Severity != "severe" || !ctl.Quorum.Unread || ctl.Quorum.Voters != 3 || ctl.Quorum.Responding != 0 {
			return "controller_lost " + shown
		}
		return ""
	})
	b.fact("controllers %d and %d stopped: controller_lost %s, %.0f s after the stop returned", first, second, shown, time.Since(stopAt).Seconds())
	if time.Since(stopAt) > 150*time.Second {
		t.Errorf("the severe controller_lost came %.0f s after the stop, more than 150 s", time.Since(stopAt).Seconds())
	}
	if ctl, _ := problems(); ctl != nil {
		named := false
		for _, it := range ctl.Items {
			named = named || it.Name == strconv.Itoa(first)
		}
		if !named {
			t.Errorf("the severe controller_lost does not name the controller %d that was already silent: %+v", first, ctl.Items)
		}
	}
	// It stays so (a cycle of the collection is long while the quorum does not answer: no wait for captures).
	time.Sleep(10 * time.Second)
	if ctl, lost := problems(); ctl == nil || ctl.Severity != "severe" || len(lost) > 0 {
		t.Errorf("two controllers stopped, 10 s after the severe problem: controller_lost %+v, broker_lost %v", ctl, lost)
	}
	b.fact("two controllers stopped, with the severe problem: %s", k4Collection(b))

	// They are back: the problem falls.
	armed.Store(false)
	b.start(container(first))
	b.start(container(second))
	startAt := time.Now()
	d = b.until("the controllers back, read again, and the problem fallen", 5*time.Minute, func() string {
		// The problem must fall because the quorum is read again with its three voters, not because Koncierge cannot read.
		var sum struct {
			Collection struct {
				TopologyOK bool `json:"last_topology_ok"`
			} `json:"collection"`
			Quorum *struct {
				Voters []int32 `json:"voters"`
			} `json:"quorum"`
		}
		if st := b.c.get(b.path("/summary"), &sum); st != 200 || !sum.Collection.TopologyOK || sum.Quorum == nil || len(sum.Quorum.Voters) != 3 {
			return "Koncierge does not read the quorum yet: " + k4Collection(b)
		}
		ctl, lost := problems()
		if ctl != nil || len(lost) > 0 {
			return fmt.Sprintf("controller_lost %+v, broker_lost %v", ctl, lost)
		}
		return ""
	})
	b.fact("controllers back: no controller_lost %.0f s after the start", time.Since(startAt).Seconds())
	for _, gap := range w.Stop() {
		t.Errorf("a gap in the problem controller_lost, while the controllers were down and the quorum was read: %s", gap)
	}
	for _, key := range []string{"broker_lost", "broker_mute"} {
		if at, ok := w.Seen(key); ok {
			t.Errorf("%s was read %.0f s after the second controller stopped, while the brokers answered all along", key, at.Sub(stopAt).Seconds())
		}
	}
	b.fact("from the first stop to the return of the controllers, %d readings of the problems (one each 500 ms): broker_lost %v, broker_mute %v", w.Readings(), seenAny(w, "broker_lost"), seenAny(w, "broker_mute"))
}

func seenAny(w *k4Watcher, key string) bool { _, ok := w.Seen(key); return ok }
