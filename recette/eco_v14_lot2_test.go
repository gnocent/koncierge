//go:build bench

package recette

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

// Criteria 5 and 6 of the v14 on a real Kafka: the lot 2, a Kafka Streams application and the replay of
// messages from one cluster to another, on two brokers of the mini-bench bench/eco (kafka-eco,
// and kafka-eco2 of compose-v14.yaml, a cluster of its own). Koncierge is driven through its API, as the
// interface does (plan, then execution), by local accounts that have a role of their own on each cluster.
// The oracles are Kafka itself:
//   - criterion 5: WordCountDemo of kafka-streams-examples, run on the libraries of the broker, in the network of its
//     container; the group, its protocol and its assignor as the brokers say them (a client of
//     franz-go), the counts of the words as the demo writes them (kafka-console-consumer.sh); then the
//     application that Koncierge deduces, from /streams and /streams/{app};
//   - criterion 6: 10,000 messages (keys, values and headers of every kind, a null key, a null value, an
//     empty one) produced on the first cluster, replayed on the second, and read back from the two by a
//     client of its own: content, order and partition; the header of the origin; a target that is stopped
//     (three failures, a pause, the target back, the resumption, the same end); a target that submits the
//     replays to approval while the source does not (202, a second operator of both, then the replay).
//
// The facts that the run finds out are logged as "fact: ..." lines.

const (
	v14xBrokerA  = ecoBroker // kafka-eco
	v14xBrokerB  = "localhost:29494"
	v14xCompose2 = "../bench/eco/compose-v14.yaml"

	v14xApp    = "streams-wordcount"
	v14xInput  = "streams-plaintext-input"
	v14xOutput = "streams-wordcount-output"
	v14xDemo   = "org.apache.kafka.streams.examples.wordcount.WordCountDemo"
	// The container that runs the demo.
	v14xDemoName = "streams-demo-eco"

	v14xCount = 10000
	// The source of the replay that is interrupted: big enough for the job to run while the target is killed.
	v14xBigCount = 60000
	v14xParts    = 4
)

// v14xPassword is the password of the local account of a name.
func v14xPassword(name string) string { return name + "-recette-Pw-2026" }

// TestEcosystemStreamsAndCrossReplayOfTheV14 plays the criteria 5 and 6 of the v14: see the file's comment.
func TestEcosystemStreamsAndCrossReplayOfTheV14(t *testing.T) {
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	v14xUp(t)
	a, b := v14xClient(t, v14xBrokerA), v14xClient(t, v14xBrokerB)
	t.Logf("fact: image %s, two clusters: kafka-eco (%s) and kafka-eco2 (%s)", image, v14xBrokerA, v14xBrokerB)

	// Koncierge, without approval: the two operators of both clusters, and one of the first only. Each
	// criterion is a test of its own: one that fails does not hide the others.
	s := v14xStart(t, "{enabled: true, produce: true}")
	t.Run("streams", func(t *testing.T) {
		auteur := v14xPerson(t, s, "auteur")
		v14xWaitClusters(t, auteur)
		v14xStreams(t, image, a, auteur)
	})
	t.Run("replay", func(t *testing.T) {
		auteur := v14xPerson(t, s, "auteur")
		v14xWaitClusters(t, auteur)
		v14xCrossReplay(t, a, b, s, auteur)
	})

	// Koncierge again, the target now submits the messages to approval, the source does not.
	t.Run("approval", func(t *testing.T) {
		v14xApproval(t, a, b, v14xStart(t, "{enabled: true, produce: true, approval: [messages]}"))
	})
}

// --- the bench ----------------------------------------------------------------------------------

// v14xDown removes the two Kafka of the bench, whatever else the project holds.
func v14xDown() {
	exec.Command("docker", "rm", "-f", v14xDemoName).Run()
	exec.Command("docker", "compose", "-f", ecoCompose, "-f", v14xCompose2, "down", "-v", "--remove-orphans").Run()
}

// v14xCompose runs docker compose on the two files of the bench.
func v14xCompose(t *testing.T, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", append([]string{"compose", "-f", ecoCompose, "-f", v14xCompose2}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("docker compose %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// v14xUp starts the two Kafka (a bench left by an earlier run is removed first) and removes them at the end.
func v14xUp(t *testing.T) {
	t.Helper()
	v14xDown()
	t.Cleanup(func() {
		if t.Failed() {
			for _, c := range []string{"kafka-eco", "kafka-eco2"} {
				out, _ := exec.Command("docker", "logs", "--tail", "15", c).CombinedOutput()
				t.Logf("docker logs %s:\n%s", c, out)
			}
		}
		v14xDown()
	})
	v14xCompose(t, "up", "-d", "--wait", "--pull", "never", "kafka-eco", "kafka-eco2")
}

// v14xDocker runs the docker client and gives what it wrote.
func v14xDocker(t *testing.T, stdin string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// v14xKafka is a client of a broker of the bench, which writes to the partition a record names.
type v14xKafka struct {
	t    *testing.T
	addr string
	cl   *kgo.Client
	adm  *kadm.Client
}

func v14xClient(t *testing.T, addr string) *v14xKafka {
	t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(addr), kgo.ClientID("recette-v14-lot2"), kgo.RecordPartitioner(kgo.ManualPartitioner()), kgo.DisableIdempotentWrite())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return &v14xKafka{t: t, addr: addr, cl: cl, adm: kadm.NewClient(cl)}
}

func (k *v14xKafka) topic(name string, partitions int32) {
	k.t.Helper()
	r, err := k.adm.CreateTopic(context.Background(), partitions, 1, nil, name)
	if err == nil {
		err = r.Err
	}
	if err != nil {
		k.t.Fatalf("create topic %s on %s: %v", name, k.addr, err)
	}
}

// total counts the messages that a topic holds, by its end offsets (nothing is deleted on the bench).
func (k *v14xKafka) total(topic string) int64 {
	k.t.Helper()
	ends, err := k.adm.ListEndOffsets(context.Background(), topic)
	if err != nil {
		k.t.Fatal(err)
	}
	var n int64
	ends.Each(func(o kadm.ListedOffset) { n += o.Offset })
	return n
}

// fetch reads a partition from its start to its end, with a client of its own.
func (k *v14xKafka) fetch(topic string, partition int32) []*kgo.Record {
	k.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	ends, err := k.adm.ListEndOffsets(ctx, topic)
	if err != nil {
		k.t.Fatal(err)
	}
	end, ok := ends.Lookup(topic, partition)
	if !ok || end.Err != nil {
		k.t.Fatalf("end of %s/%d on %s: %+v", topic, partition, k.addr, end)
	}
	if end.Offset == 0 {
		return nil
	}
	cl, err := kgo.NewClient(kgo.SeedBrokers(k.addr), kgo.ClientID("recette-v14-lot2-read"),
		kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{topic: {partition: kgo.NewOffset().AtStart()}}))
	if err != nil {
		k.t.Fatal(err)
	}
	defer cl.Close()
	var out []*kgo.Record
	for ctx.Err() == nil {
		fetches := cl.PollFetches(ctx)
		if err := fetches.Err0(); err != nil && ctx.Err() == nil {
			k.t.Fatalf("read %s/%d: %v", topic, partition, err)
		}
		done := false
		fetches.EachRecord(func(r *kgo.Record) {
			out = append(out, r)
			done = done || r.Offset+1 >= end.Offset
		})
		if done {
			return out
		}
	}
	k.t.Fatalf("read %s/%d: only %d of %d messages", topic, partition, len(out), end.Offset)
	return nil
}

// --- Koncierge -------------------------------------------------------------------------------------

// v14xStart runs Koncierge on the two clusters, with local accounts: auteur and approbateur operate
// both, solo operates the first only. eco2Actions is the `actions` of the second cluster: a replay from the first is messages
// written there, which `produce` opens.
func v14xStart(t *testing.T, eco2Actions string) *server {
	t.Helper()
	dir := t.TempDir()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	cluster := func(id, bootstrap, actions string) string {
		return fmt.Sprintf(`  - id: %s
    name: %s
    bootstrap: [%s]
    collect: {topology_interval: 2s, offsets_interval: 2s, config_interval: 2s}
    actions: %s
`, id, id, bootstrap, actions)
	}
	data := filepath.Join(dir, "data")
	cfg := fmt.Sprintf("server:\n  listen: %s\n  data_dir: %s\nauth:\n  mode: local\nclusters:\n%s%s",
		addr, filepath.ToSlash(data), cluster("eco", v14xBrokerA, "{enabled: true}"), cluster("eco2", v14xBrokerB, eco2Actions))
	path := filepath.Join(dir, "koncierge.yaml")
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, roles := range map[string]string{"auteur": "eco=operator,eco2=operator", "approbateur": "eco=operator,eco2=operator", "solo": "eco=operator"} {
		cmd := exec.Command(binary, "user", "add", name, "-role", "none", "-cluster", roles, "-config", path)
		cmd.Env = append(os.Environ(), "KONCIERGE_PASSWORD="+v14xPassword(name))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("user add %s: %v\n%s", name, err, out)
		}
	}
	return launch(t, path, addr, data)
}

// v14xPerson signs an account in. The run is on the cluster eco, the one of the source of the replays.
func v14xPerson(t *testing.T, s *server, name string) *ecoRun {
	t.Helper()
	c := s.client()
	c.http.Timeout = 2 * time.Minute
	if status, _ := c.login(name, v14xPassword(name)); status != 200 {
		t.Fatalf("%s signs in: %d", name, status)
	}
	return &ecoRun{t: t, s: s, c: c}
}

// v14xWaitClusters waits for the first reading of the two clusters.
func v14xWaitClusters(t *testing.T, r *ecoRun) {
	t.Helper()
	for _, id := range []string{"eco", "eco2"} {
		var sum summary
		waitFor(t, "the first reading of "+id, 60*time.Second, func() bool {
			return r.c.get("/api/v1/clusters/"+id+"/summary", &sum) == 200
		})
	}
}

// v14xKnows waits for Koncierge to know a topic of a cluster.
func v14xKnows(t *testing.T, r *ecoRun, cluster string, topics ...string) {
	t.Helper()
	for _, n := range topics {
		waitFor(t, "Koncierge to know the topic "+n+" of "+cluster, 60*time.Second, func() bool {
			return r.c.get("/api/v1/clusters/"+cluster+"/topics/"+n, nil) == 200
		})
	}
}

// --- criterion 5: a Kafka Streams application -----------------------------------------------------

type v14xStreamItem struct {
	Name          string   `json:"name"`
	Confidence    string   `json:"confidence"`
	Basis         string   `json:"basis"`
	State         string   `json:"state"`
	Subtopologies int      `json:"subtopologies"`
	Stores        int      `json:"stores"`
	Sources       []string `json:"sources"`
}

type v14xStreamApp struct {
	Name          string `json:"name"`
	Confidence    string `json:"confidence"`
	Basis         string `json:"basis"`
	State         string `json:"state"`
	Members       int    `json:"members"`
	Subtopologies []struct {
		Index  int      `json:"index"`
		Reads  string   `json:"reads"`
		Stores []string `json:"stores"`
	} `json:"subtopologies"`
	Repartitions []struct {
		Topic   string `json:"topic"`
		From    int    `json:"from"`
		To      int    `json:"to"`
		Certain bool   `json:"certain"`
	} `json:"repartitions"`
	Stores []struct {
		Name        string `json:"name"`
		Changelog   string `json:"changelog"`
		Subtopology int    `json:"subtopology"`
		Approx      bool   `json:"approx"`
	} `json:"stores"`
	Sources []struct {
		Topic string `json:"topic"`
		Lag   int64  `json:"lag"`
	} `json:"sources"`
	Written   []string `json:"written"`
	Lag       int64    `json:"lag"`
	LagKnown  bool     `json:"lag_known"`
	Anomalies []any    `json:"anomalies"`
	Blind     []string `json:"blind"`
}

func v14xStreams(t *testing.T, image string, a *v14xKafka, r *ecoRun) {
	t.Helper()
	t.Logf("--- criterion 5: a Kafka Streams application")
	if out := strings.TrimSpace(v14xDocker(t, "", "exec", "kafka-eco", "sh", "-c", "ls /opt/kafka/libs | grep -c kafka-streams-examples || true")); out == "0" {
		t.Logf("fact: %s has no kafka-streams-examples jar in /opt/kafka/libs: the criterion 5 is skipped on this image", image)
		return
	}
	a.topic(v14xInput, 2)
	a.topic(v14xOutput, 2)
	lines := "all streams lead to kafka\nhello kafka streams\njoin kafka summit\n"
	v14xDocker(t, lines, "exec", "-i", "kafka-eco", "/opt/kafka/bin/kafka-console-producer.sh", "--bootstrap-server", "kafka-eco:9092", "--topic", v14xInput)
	if n := a.total(v14xInput); n != 3 {
		t.Fatalf("%d messages in %s, wanted 3", n, v14xInput)
	}

	// The demo. Its bootstrap.servers is localhost:9092, the listener that the tools of the bench use, so it
	// runs in the network of the broker (--network container:kafka-eco). The Kafka image is Alpine, whose
	// libstdc++ is missing: the RocksDB of the store of the application does not load there
	// (UnsatisfiedLinkError, seen on 4.4.0). So the JVM is the one of the registry image of the bench
	// (glibc), on the libraries of Kafka of the broker (docker cp), the same Kafka. It runs until it is stopped.
	libs := filepath.Join(t.TempDir(), "libs")
	v14xDocker(t, "", "cp", "kafka-eco:/opt/kafka/libs", libs)
	var out bytes.Buffer
	cmd := exec.Command("docker", "run", "--rm", "--name", v14xDemoName, "--network", "container:kafka-eco", "-v", libs+":/libs:ro",
		"--entrypoint", "java", env("KC_REGISTRY_IMAGE", "confluentinc/cp-schema-registry:7.9.1"), "-Xms64m", "-Xmx256m", "-cp", "/libs/*", v14xDemo)
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var exited atomic.Bool
	done := make(chan struct{})
	go func() { cmd.Wait(); exited.Store(true); close(done) }()
	stopped := false
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		exec.Command("docker", "stop", "-t", "30", v14xDemoName).Run() // SIGTERM: the shutdown hook of the demo closes it
		select {
		case <-done:
		case <-time.After(60 * time.Second):
			cmd.Process.Kill()
		}
	}
	t.Cleanup(func() {
		stop()
		if t.Failed() {
			text := out.String()
			t.Logf("WordCountDemo, the end of what it wrote:\n%s", text[max(0, len(text)-3000):])
		}
	})
	alive := func() {
		t.Helper()
		if exited.Load() {
			t.Fatalf("WordCountDemo ended by itself:\n%.1500s", out.String())
		}
	}

	// The group joins the classic protocol (protocol type consumer) with the assignor of Streams (stream).
	var g kadm.DescribedGroup
	waitFor(t, "the group "+v14xApp+" to be Stable", 3*time.Minute, func() bool {
		alive()
		gs, err := a.adm.DescribeGroups(context.Background(), v14xApp)
		if err != nil {
			return false
		}
		g = gs[v14xApp]
		return g.Err == nil && g.State == "Stable" && len(g.Members) > 0
	})
	if g.ProtocolType != "consumer" || g.Protocol != "stream" {
		t.Errorf("the group %s: protocol type %q, assignor %q; wanted consumer and stream", v14xApp, g.ProtocolType, g.Protocol)
	}
	t.Logf("fact: the group %s is %s with %d member(s), protocol type %q, assignor %q (the classic protocol)", v14xApp, g.State, len(g.Members), g.ProtocolType, g.Protocol)

	// It has committed the three messages (the commit interval of Streams is 30 s by default).
	waitFor(t, "the group to commit the three messages", 3*time.Minute, func() bool {
		alive()
		offs, err := a.adm.FetchOffsets(context.Background(), v14xApp)
		if err != nil {
			return false
		}
		var n int64
		offs.Each(func(o kadm.OffsetResponse) {
			if o.Topic == v14xInput {
				n += o.At
			}
		})
		return n == 3
	})

	// What the demo wrote, as the console consumer reads it (the values are longs).
	counts := map[string]int{}
	waitFor(t, "the counts in "+v14xOutput, 2*time.Minute, func() bool {
		alive()
		o, _ := exec.Command("docker", "exec", "kafka-eco", "/opt/kafka/bin/kafka-console-consumer.sh", "--bootstrap-server", "kafka-eco:9092", "--topic", v14xOutput,
			"--from-beginning", "--timeout-ms", "15000", "--property", "print.key=true", "--property", "key.separator=|",
			"--property", "value.deserializer=org.apache.kafka.common.serialization.LongDeserializer").Output()
		for _, line := range strings.Split(string(o), "\n") {
			if k, v, ok := strings.Cut(strings.TrimSpace(line), "|"); ok {
				if n, err := strconv.Atoi(v); err == nil && n > counts[k] {
					counts[k] = n
				}
			}
		}
		return counts["kafka"] == 3
	})
	if counts["kafka"] != 3 || counts["streams"] != 2 || counts["hello"] != 1 {
		t.Errorf("the counts of the demo: %v, wanted kafka 3, streams 2, hello 1", counts)
	}
	t.Logf("fact: WordCountDemo counted the words that were produced (kafka %d, streams %d, hello %d) in %s", counts["kafka"], counts["streams"], counts["hello"], v14xOutput)

	// Koncierge: the list, then the application.
	var list struct {
		Live  bool             `json:"live"`
		Items []v14xStreamItem `json:"items"`
	}
	var found *v14xStreamItem
	waitFor(t, "Koncierge to list the application "+v14xApp, 60*time.Second, func() bool {
		if r.c.get("/api/v1/clusters/eco/streams", &list) != 200 {
			return false
		}
		for _, it := range list.Items {
			if it.Name == v14xApp {
				found = &it
				return it.Subtopologies >= 2 && it.Stores >= 1
			}
		}
		return false
	})
	if found == nil {
		t.Fatalf("/streams: %d applications, none is %s", len(list.Items), v14xApp)
	}
	if !list.Live || found.Confidence != "certain" || found.Basis != "assignor" || !slices.Contains(found.Sources, v14xInput) {
		t.Errorf("/streams: %+v (live %v)", *found, list.Live)
	}
	t.Logf("fact: GET /streams lists %s: confidence %s (basis %s), group %s, at least %d sub-topologies, %d store(s), sources %v", found.Name, found.Confidence, found.Basis, found.State, found.Subtopologies, found.Stores, found.Sources)

	var app v14xStreamApp
	if status := r.c.get("/api/v1/clusters/eco/streams/"+v14xApp, &app); status != 200 {
		t.Fatalf("GET /streams/%s: %d", v14xApp, status)
	}
	if app.Confidence != "certain" || app.Basis != "assignor" || len(app.Subtopologies) < 2 || len(app.Repartitions) < 1 {
		t.Errorf("the application: %+v", app)
	}
	// The demo names no store (its count() has no Materialized.as): Kafka Streams calls it
	// KSTREAM-AGGREGATE-STATE-STORE-0000000003, and its changelog is <application>-<store>-changelog.
	const store = "KSTREAM-AGGREGATE-STATE-STORE-0000000003"
	if len(app.Stores) != 1 || app.Stores[0].Name != store || app.Stores[0].Changelog != v14xApp+"-"+store+"-changelog" || app.Stores[0].Approx {
		t.Errorf("the stores of the application: %+v, wanted %s with its changelog, not approximate", app.Stores, store)
	} else if st := app.Stores[0]; len(app.Subtopologies) <= st.Subtopology || !slices.Contains(app.Subtopologies[st.Subtopology].Stores, store) ||
		len(app.Repartitions) != 1 || app.Repartitions[0].To != st.Subtopology || !app.Repartitions[0].Certain {
		t.Errorf("%s is attached to the sub-topology %d, which is not the one that reads the repartition: %+v %+v", store, st.Subtopology, app.Subtopologies, app.Repartitions)
	}
	if len(app.Sources) != 1 || app.Sources[0].Topic != v14xInput {
		t.Errorf("the sources of the application: %+v, wanted %s", app.Sources, v14xInput)
	}
	if len(app.Anomalies) != 0 {
		t.Errorf("anomalies on the application: %v", app.Anomalies)
	}
	repart := make([]string, 0, len(app.Repartitions))
	for _, rp := range app.Repartitions {
		repart = append(repart, fmt.Sprintf("%s (sub-topology %d to %d, certain %v)", rp.Topic, rp.From, rp.To, rp.Certain))
	}
	approx := false
	for _, st := range app.Stores {
		approx = approx || st.Approx
	}
	t.Logf("fact: GET /streams/%s: %d sub-topologies chained by %v, the store of the count (%s) in the sub-topology %d (approximate: %v), source %s, written seen %v, lag %d (known: %v), what is not seen: %v",
		v14xApp, len(app.Subtopologies), repart, store, app.Stores[0].Subtopology, approx, v14xInput, len(app.Written) > 0, app.Lag, app.LagKnown, app.Blind)

	stop()
	t.Logf("fact: the demo is stopped (SIGTERM to the JVM of the container)")
}

// --- criterion 6: the replay from one cluster to another ----------------------------------------------

// v14xRecord is the message i of the series: its key, value and headers vary on purpose.
func v14xRecord(topic string, i int) *kgo.Record {
	rec := &kgo.Record{Topic: topic, Partition: int32(i % v14xParts)}
	if i%13 != 0 { // a null key now and then
		rec.Key = fmt.Appendf(nil, "key-%d-%s", i%97, strings.Repeat("k", i%7))
	}
	switch {
	case i%997 == 0:
		// a null value
	case i%101 == 0:
		rec.Value = []byte{} // an empty one, which is not a null
	case i%5 == 1: // binary
		rec.Value = make([]byte, 1+i%200)
		for j := range rec.Value {
			rec.Value[j] = byte(i + j*7)
		}
	case i%5 == 2: // text with a line break, an accent and a quote
		rec.Value = fmt.Appendf(nil, "ligne %d\nsuite \"é\" %s", i, strings.Repeat("x", i%300))
	default:
		rec.Value = fmt.Appendf(nil, `{"i":%d,"even":%v,"pad":"%s"}`, i, i%2 == 0, strings.Repeat("p", i%40))
	}
	switch i % 4 {
	case 1:
		rec.Headers = []kgo.RecordHeader{{Key: "trace", Value: fmt.Appendf(nil, "t-%d", i)}}
	case 2: // the same key twice
		rec.Headers = []kgo.RecordHeader{{Key: "tag", Value: []byte("a")}, {Key: "tag", Value: []byte("b")}}
	case 3: // an empty value and a binary one
		rec.Headers = []kgo.RecordHeader{{Key: "empty", Value: []byte{}}, {Key: "raw", Value: []byte{0xff, 0x00, byte(i)}}}
	}
	return rec
}

// produce writes the series to a topic of the cluster, in the order of its numbers.
func (k *v14xKafka) produce(topic string, n int) {
	k.t.Helper()
	var failure atomic.Value
	for i := range n {
		k.cl.Produce(context.Background(), v14xRecord(topic, i), func(_ *kgo.Record, err error) {
			if err != nil {
				failure.Store(err)
			}
		})
	}
	if err := k.cl.Flush(context.Background()); err != nil {
		k.t.Fatalf("produce %s: %v", topic, err)
	}
	if err := failure.Load(); err != nil {
		k.t.Fatalf("produce %s: %v", topic, err)
	}
}

// v14xJob is a replay as the API says it.
type v14xJob struct {
	ID             int64  `json:"id"`
	Cluster        string `json:"cluster"`
	Source         string `json:"source"`
	Target         string `json:"target"`
	TargetCluster  string `json:"target_cluster"`
	State          string `json:"state"`
	Reason         string `json:"reason"`
	Messages       int64  `json:"messages"`
	DoneMessages   int64  `json:"done_messages"`
	PartitionsDone int    `json:"partitions_done"`
}

func (r *ecoRun) jobOf(id int64) v14xJob {
	r.t.Helper()
	var out struct {
		Job v14xJob `json:"job"`
	}
	r.getJSON(r.path(fmt.Sprintf("/replays/%d", id)), &out)
	return out.Job
}

// replayEnd waits for a replay to be done, and requires that it is (it is not in pause).
func (r *ecoRun) replayEnd(id int64) v14xJob {
	r.t.Helper()
	var j v14xJob
	waitFor(r.t, fmt.Sprintf("the replay %d to end", id), 5*time.Minute, func() bool {
		j = r.jobOf(id)
		return j.State != "running"
	})
	if j.State != "done" {
		r.t.Fatalf("the replay %d is %s (%s), done %d of %d", id, j.State, j.Reason, j.DoneMessages, j.Messages)
	}
	return j
}

// crossReplay is the action to replay the series of the first cluster on a topic of the second.
func crossReplay(source, target string) action {
	return action{"kind": "topic.replay", "topic": source, "target": target, "target_cluster": "eco2"}
}

// replayStarted runs a replay that nothing stops (200) and gives its number and its plan.
func (r *ecoRun) replayStarted(a action) (int64, actionPlan) {
	r.t.Helper()
	p, raw := r.apply(a)
	return r.replayOf(raw), p
}

func (r *ecoRun) replayOf(raw []byte) int64 {
	r.t.Helper()
	var res struct {
		Result struct {
			Replay int64 `json:"replay"`
		} `json:"result"`
	}
	if json.Unmarshal(raw, &res) != nil || res.Result.Replay == 0 {
		r.t.Fatalf("no replay in %s", raw)
	}
	return res.Result.Replay
}

// v14xOrigin is the header that a replay adds to each message.
type v14xOrigin struct {
	Cluster   string `json:"cluster"`
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	Offset    int64  `json:"offset"`
	Timestamp int64  `json:"timestamp"`
}

// v14xIdentical requires that every partition of the target is the one of the source, message for message: key,
// value (a null stays null), headers, and after them the header of the origin, which says the cluster. With
// dupes, a message whose origin is not after the one before it (the lot that was in flight when the target
// stopped, produced again at the resumption: the documented case) is counted there and not compared; it gives
// the messages that the target holds once those are left out.
func v14xIdentical(t *testing.T, what string, src *v14xKafka, srcTopic string, dst *v14xKafka, dstTopic string, partitions int32, cluster string, dupes *int) int {
	t.Helper()
	total := 0
	for p := range partitions {
		want, got := src.fetch(srcTopic, p), dst.fetch(dstTopic, p)
		if dupes != nil {
			last, kept := int64(-1), got[:0:0]
			for _, g := range got {
				var o v14xOrigin
				if h := g.Headers; len(h) > 0 && h[len(h)-1].Key == "koncierge-replay" && json.Unmarshal(h[len(h)-1].Value, &o) == nil && o.Offset <= last {
					*dupes++
					continue
				}
				kept, last = append(kept, g), o.Offset
			}
			got = kept
		}
		total += len(got)
		if len(got) != len(want) {
			t.Errorf("%s: partition %d holds %d messages, the source %d", what, p, len(got), len(want))
			continue
		}
		bad := 0
		complain := func(i int, format string, args ...any) {
			if bad++; bad <= 5 {
				t.Errorf("%s: partition %d, message %d: %s", what, p, i, fmt.Sprintf(format, args...))
			}
		}
		for i, w := range want {
			g := got[i]
			if g.Partition != p || !bytes.Equal(g.Key, w.Key) || (g.Key == nil) != (w.Key == nil) {
				complain(i, "key %q (null %v), was %q (null %v)", g.Key, g.Key == nil, w.Key, w.Key == nil)
			}
			if !bytes.Equal(g.Value, w.Value) || (g.Value == nil) != (w.Value == nil) {
				complain(i, "value %.60q (null %v), was %.60q (null %v)", g.Value, g.Value == nil, w.Value, w.Value == nil)
			}
			if len(g.Headers) != len(w.Headers)+1 {
				complain(i, "%d headers, was %d (+1)", len(g.Headers), len(w.Headers))
				continue
			}
			for j, h := range w.Headers {
				if g.Headers[j].Key != h.Key || !bytes.Equal(g.Headers[j].Value, h.Value) {
					complain(i, "header %d is %q=%x, was %q=%x", j, g.Headers[j].Key, g.Headers[j].Value, h.Key, h.Value)
				}
			}
			last := g.Headers[len(g.Headers)-1]
			var o v14xOrigin
			if last.Key != "koncierge-replay" || json.Unmarshal(last.Value, &o) != nil {
				complain(i, "the last header is %q=%s, wanted koncierge-replay", last.Key, last.Value)
				continue
			}
			if want := (v14xOrigin{Cluster: cluster, Topic: srcTopic, Partition: w.Partition, Offset: w.Offset, Timestamp: w.Timestamp.UnixMilli()}); o != want {
				complain(i, "header of the origin %+v, wanted %+v", o, want)
			}
			if !strings.HasPrefix(string(last.Value), `{"cluster":"`+cluster+`",`) {
				complain(i, "the header of the origin does not start with the cluster: %s", last.Value)
			}
			if g.Timestamp.Before(w.Timestamp) {
				complain(i, "written at %v, before the original (%v)", g.Timestamp, w.Timestamp)
			}
		}
	}
	return total
}

func v14xCrossReplay(t *testing.T, a, b *v14xKafka, s *server, auteur *ecoRun) {
	t.Helper()
	t.Logf("--- criterion 6: the replay of %d messages from one cluster to another", v14xCount)
	src := "v14x-src"
	a.topic(src, v14xParts)
	b.topic("v14x-dst", v14xParts)
	begin := time.Now()
	a.produce(src, v14xCount)
	if n := a.total(src); n != v14xCount {
		t.Fatalf("%d messages produced in %s, wanted %d", n, src, v14xCount)
	}
	t.Logf("fact: %d messages produced in %s of kafka-eco (%d partitions; null keys, a null value, an empty one, binary and text values, 0 to 2 headers) in %v", v14xCount, src, v14xParts, time.Since(begin).Round(time.Second))
	v14xKnows(t, auteur, "eco", src)
	v14xKnows(t, auteur, "eco2", "v14x-dst")

	// An operator of the first cluster only does not even know that the second is there.
	solo := v14xPerson(t, s, "solo")
	if status, _ := solo.plan("eco", crossReplay(src, "v14x-dst")); status != 404 {
		t.Errorf("the plan of a replay onto eco2 by an operator of eco only: %d, wanted 404", status)
	}
	t.Logf("fact: an operator of the first cluster only, asking to replay onto the second, is answered 404 as for a cluster that does not exist")

	// --- the replay, the target up.
	begin = time.Now()
	id, p := auteur.replayStarted(crossReplay(src, "v14x-dst"))
	var view struct {
		TargetCluster string `json:"target_cluster"`
		Keep          bool   `json:"keep_partitions"`
		Messages      int64  `json:"messages"`
	}
	if err := json.Unmarshal(p.After, &view); err != nil || view.TargetCluster != "eco2" || !view.Keep || view.Messages != v14xCount {
		t.Errorf("the preview: %v %s", err, p.After)
	}
	var codes []string
	for _, w := range p.Warnings {
		codes = append(codes, w.Code)
	}
	j := auteur.replayEnd(id)
	if j.TargetCluster != "eco2" || j.Cluster != "eco" || j.DoneMessages != v14xCount || j.Messages != v14xCount || j.PartitionsDone != v14xParts {
		t.Errorf("the replay: %+v", j)
	}
	if n := v14xIdentical(t, "replay", a, src, b, "v14x-dst", v14xParts, "eco", nil); n != v14xCount {
		t.Errorf("%d messages in the target, wanted %d", n, v14xCount)
	}
	t.Logf("fact: the replay of %d messages of eco/%s onto eco2/v14x-dst (job under eco, target_cluster eco2, warnings %v) ended in %v: each partition of the target holds the messages of the same partition of the source, in the same order, key, value (null and empty kept) and headers byte for byte, then the header koncierge-replay with the cluster eco first, the topic, partition, offset and timestamp of the original", v14xCount, src, codes, time.Since(begin).Round(time.Second))

	// --- the target is stopped while the replay runs: the failures, the pause, the target back, the resumption.
	// A preview reads the topic of the target live (a target that is down is a 502 cluster_unreachable, there is no
	// replay to start), so the target is killed as soon as the job has acknowledged a first lot. The source is a
	// larger one, so that the job is still running by then.
	big := "v14x-big"
	a.topic(big, v14xParts)
	b.topic("v14x-dst2", v14xParts)
	a.produce(big, v14xBigCount)
	v14xKnows(t, auteur, "eco", big)
	v14xKnows(t, auteur, "eco2", "v14x-dst2")
	id, _ = auteur.replayStarted(crossReplay(big, "v14x-dst2"))
	for j = auteur.jobOf(id); j.State == "running" && j.DoneMessages == 0; j = auteur.jobOf(id) {
		time.Sleep(20 * time.Millisecond)
	}
	v14xDocker(t, "", "kill", "kafka-eco2")
	if j.State != "running" || j.DoneMessages >= v14xBigCount {
		t.Fatalf("the replay %d of %d messages was %s (%d done) when the target was killed: too fast to be interrupted", id, v14xBigCount, j.State, j.DoneMessages)
	}
	begin = time.Now()
	var last string
	waitFor(t, "the replay with a target that is stopped to be paused", 8*time.Minute, func() bool {
		j = auteur.jobOf(id)
		if j.Reason != last {
			last = j.Reason
			t.Logf("replay %d: %s %q (%d of %d done)", id, j.State, j.Reason, j.DoneMessages, j.Messages)
		}
		return j.State != "running"
	})
	if j.State != "paused" || !strings.HasPrefix(j.Reason, "error:") || j.DoneMessages == 0 || j.DoneMessages >= v14xBigCount {
		t.Fatalf("the replay with the target stopped: %+v, wanted paused with an error, a first lot acknowledged and not the end", j)
	}
	t.Logf("fact: with kafka-eco2 killed after the first lot the replay is paused %v later, reason %q, %d of %d messages acknowledged (the lot fails three times in a row)", time.Since(begin).Round(time.Second), j.Reason, j.DoneMessages, j.Messages)
	paused := j.DoneMessages
	v14xCompose(t, "up", "-d", "--wait", "--pull", "never", "kafka-eco2")
	if status, raw := auteur.c.do("POST", auteur.path(fmt.Sprintf("/replays/%d/resume", id)), nil); status != 204 {
		t.Fatalf("resume once the target is back: %d %s", status, raw)
	}
	j = auteur.replayEnd(id)
	if j.DoneMessages < paused || j.PartitionsDone != v14xParts {
		t.Errorf("the replay after its resumption: %+v (%d acknowledged when it paused)", j, paused)
	}
	dupes := 0
	if n := v14xIdentical(t, "resumed replay", a, big, b, "v14x-dst2", v14xParts, "eco", &dupes); n != v14xBigCount {
		t.Errorf("%d messages in the target after the resumption, wanted %d", n, v14xBigCount)
	}
	t.Logf("fact: once kafka-eco2 is back, resume (204) ends the replay (%d messages): the target equals the source in content, order and partition, plus %d message(s) of the lot in flight at the stop, written twice (documented)", j.DoneMessages, dupes)
}

// --- criterion 6: the approval, asked by the target only -------------------------------------------

type v14xApprovalView struct {
	ID         int64  `json:"id"`
	Kind       string `json:"kind"`
	State      string `json:"state"`
	Author     string `json:"author"`
	CanDecide  bool   `json:"can_decide"`
	DecidedBy  string `json:"decided_by"`
	CanApprove bool   `json:"can_approve"`
	PreviewNow *struct {
		Fingerprint string `json:"fingerprint"`
		Confirm     string `json:"confirm"`
	} `json:"preview_now"`
}

func v14xApproval(t *testing.T, a, b *v14xKafka, s *server) {
	t.Helper()
	t.Logf("--- criterion 6: the approval that only the target asks for")
	src := "v14x-src"
	b.topic("v14x-dst3", v14xParts)
	a.topic("v14x-same", v14xParts)
	auteur, approbateur, solo := v14xPerson(t, s, "auteur"), v14xPerson(t, s, "approbateur"), v14xPerson(t, s, "solo")
	v14xWaitClusters(t, auteur)
	v14xKnows(t, auteur, "eco", src, "v14x-same")
	v14xKnows(t, auteur, "eco2", "v14x-dst3")

	// A replay on the same cluster is of the family of the source, which asks for nothing: it runs.
	id, _ := auteur.replayStarted(action{"kind": "topic.replay", "topic": src, "target": "v14x-same", "only": []int32{0}})
	if j := auteur.replayEnd(id); j.TargetCluster != "" || j.DoneMessages != v14xCount/v14xParts {
		t.Errorf("the replay on the same cluster: %+v", j)
	}
	t.Logf("fact: a replay onto the same cluster, which submits nothing, runs at once (200, %d messages of the partition 0)", v14xCount/v14xParts)

	// The same replay onto the second cluster, whose family messages is submitted.
	a1 := crossReplay(src, "v14x-dst3")
	status, p := auteur.plan("eco", a1)
	if status != 200 || len(p.Blockers) != 0 {
		_, body := auteur.c.do("POST", "/api/v1/clusters/eco/actions/plan", a1)
		t.Fatalf("plan of the replay onto eco2: %d %+v %s", status, p.Blockers, body)
	}
	// The reason of the request is given at the execution only.
	a2 := crossReplay(src, "v14x-dst3")
	a2["reason"] = "recette v14: rejeu vers eco2"
	status, raw := auteur.execute("eco", a2, p)
	var asked struct {
		Approval v14xApprovalView `json:"approval"`
	}
	if status != 202 || json.Unmarshal(raw, &asked) != nil || asked.Approval.State != "pending" || asked.Approval.Author != "auteur" || asked.Approval.Kind != "topic.replay" {
		t.Fatalf("the execution of the replay onto eco2: %d %s, wanted 202 and a pending request of auteur", status, raw)
	}
	t.Logf("fact: the replay onto eco2 by auteur answers 202: request %d pending, listed under the source cluster", asked.Approval.ID)
	time.Sleep(3 * time.Second)
	if n := b.total("v14x-dst3"); n != 0 {
		t.Fatalf("the target holds %d messages before the approval", n)
	}
	var running struct {
		Items []struct {
			ID int64 `json:"id"`
		} `json:"items"`
	}
	auteur.getJSON(auteur.path("/replays"), &running)
	for _, it := range running.Items {
		if j := auteur.jobOf(it.ID); j.Target == "v14x-dst3" {
			t.Errorf("a replay %+v exists before the approval", j)
		}
	}

	// Who may decide: not its author, not an operator of the first cluster only, an operator of both.
	detail := func(who *ecoRun) v14xApprovalView {
		t.Helper()
		var d v14xApprovalView
		who.getJSON(who.path(fmt.Sprintf("/approvals/%d", asked.Approval.ID)), &d)
		return d
	}
	if d := detail(auteur); d.CanDecide || d.CanApprove {
		t.Errorf("the author can decide its own request: %+v", d)
	}
	if d := detail(solo); d.CanDecide || d.CanApprove {
		t.Errorf("an operator of eco only can decide the replay onto eco2: %+v", d)
	}
	d := detail(approbateur)
	if !d.CanDecide || !d.CanApprove || d.PreviewNow == nil || d.PreviewNow.Fingerprint == "" {
		t.Fatalf("approbateur reads the request: %+v", d)
	}
	approve := func(who *ecoRun) (int, []byte) {
		return who.c.do("POST", who.path(fmt.Sprintf("/approvals/%d/approve", asked.Approval.ID)), map[string]any{"fingerprint": d.PreviewNow.Fingerprint, "confirm": d.PreviewNow.Confirm})
	}
	if status, raw := approve(auteur); status != 403 || !strings.Contains(string(raw), "approval_own") {
		t.Errorf("the author approves its own request: %d %s, wanted 403 approval_own", status, raw)
	}
	if status, raw := approve(solo); status != 403 {
		t.Errorf("an operator of eco only approves: %d %s, wanted 403", status, raw)
	}
	status, raw = approve(approbateur)
	if status != 200 {
		t.Fatalf("approbateur approves: %d %s", status, raw)
	}
	id = auteur.replayOf(raw)
	j := auteur.replayEnd(id)
	if j.TargetCluster != "eco2" || j.DoneMessages != v14xCount {
		t.Errorf("the replay after the approval: %+v", j)
	}
	if n := v14xIdentical(t, "approved replay", a, src, b, "v14x-dst3", v14xParts, "eco", nil); n != v14xCount {
		t.Errorf("%d messages in the target after the approval, wanted %d", n, v14xCount)
	}
	if after := detail(approbateur); after.State != "executed" || after.DecidedBy != "approbateur" {
		t.Errorf("the request after the approval: %+v", after)
	}
	t.Logf("fact: the author cannot approve (403 approval_own), an operator of eco only cannot (403); approbateur, operator of both, approves with the fingerprint of the preview of now: the request is executed and the replay of %d messages ends identical", v14xCount)
}
