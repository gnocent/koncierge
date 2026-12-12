//go:build bench

package recette

import (
	"bufio"
	"context"
	"encoding/base64"
	be "encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"

	"koncierge/internal/offsetstream"
)

// The v15, C2: the stream of __consumer_offsets on every version of Kafka that Koncierge claims
// (recette/pass-versions.sh plays 3.7.2, 3.8.1, 4.0.2, 4.1.2, 4.2.2 and 4.3.2; 3.9.2 and 4.4.0 are
// those of pass-offsets.sh). One broker (KRaft, combined) of the image KC_KAFKA_IMAGE; the stream is
// started on it before the scenario, from the end of the topic, and must go through the scenario of
// internal/offsetstream/testdata/record (classic groups, a static member, a group deleted, and a group of
// the consumer protocol from Kafka 4) with:
//   - the state Live at the end, no error, no gap;
//   - no record lost: the records it read are the records the topic gained since it started;
//   - no unknown version of a key, of a commit or of a group;
//   - the commits it counts are those of the recording (the records of the topic, read again).
//
// On the versions that have them, a share group and a streams group (KIP-1071) are added to the scenario
// (KC_VERSIONS_EXTRAS, set by the script). The recording (the lines of the topic) is kept in
// internal/offsetstream/testdata/kafka-<version>.jsonl when KC_VERSIONS_KEEP=1, so that the tests of
// the package read it again without a broker.

func TestOffsetStreamOnARealVersion(t *testing.T) {
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	ver := metaVersion(image)
	major := strings.HasPrefix(ver, "4.")
	name := "kc-versions-" + strings.ReplaceAll(ver, ".", "-")
	port := env("KC_VERSIONS_PORT", "29670")
	fact := func(format string, args ...any) { t.Logf("fact: %s %s", ver, fmt.Sprintf(format, args...)) }

	exec.Command("docker", "rm", "-f", name).Run()
	t.Cleanup(func() {
		if t.Failed() {
			out, _ := exec.Command("docker", "logs", "--tail", "15", name).CombinedOutput()
			t.Logf("docker logs %s:\n%s", name, out)
		}
		exec.Command("docker", "rm", "-f", name).Run()
	})
	args := []string{"run", "-d", "--pull", "never", "--name", name, "--cpus", "1", "--memory", "1500m", "-p", "127.0.0.1:" + port + ":" + port,
		"-e", "KAFKA_NODE_ID=1", "-e", "KAFKA_PROCESS_ROLES=broker,controller",
		"-e", "KAFKA_LISTENERS=PLAINTEXT://:9092,CONTROLLER://:9093,EXTERNAL://:" + port,
		"-e", "KAFKA_ADVERTISED_LISTENERS=PLAINTEXT://localhost:9092,EXTERNAL://127.0.0.1:" + port,
		"-e", "KAFKA_LISTENER_SECURITY_PROTOCOL_MAP=CONTROLLER:PLAINTEXT,PLAINTEXT:PLAINTEXT,EXTERNAL:PLAINTEXT",
		"-e", "KAFKA_CONTROLLER_LISTENER_NAMES=CONTROLLER", "-e", "KAFKA_INTER_BROKER_LISTENER_NAME=PLAINTEXT",
		"-e", "KAFKA_CONTROLLER_QUORUM_VOTERS=1@localhost:9093",
		"-e", "KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR=1", "-e", "KAFKA_OFFSETS_TOPIC_NUM_PARTITIONS=5",
		"-e", "KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR=1", "-e", "KAFKA_TRANSACTION_STATE_LOG_MIN_ISR=1",
		"-e", "KAFKA_GROUP_INITIAL_REBALANCE_DELAY_MS=0", "-e", "KAFKA_AUTO_CREATE_TOPICS_ENABLE=true",
		"-e", "KAFKA_HEAP_OPTS=-Xms256m -Xmx768m"}
	if major {
		args = append(args, "-e", "KAFKA_SHARE_COORDINATOR_STATE_TOPIC_REPLICATION_FACTOR=1", "-e", "KAFKA_SHARE_COORDINATOR_STATE_TOPIC_MIN_ISR=1")
	}
	if out, err := exec.Command("docker", append(args, image)...).CombinedOutput(); err != nil {
		t.Fatalf("docker run: %v\n%s", err, out)
	}
	kafkaTool := func(tool string, a ...string) (string, error) {
		out, err := exec.Command("docker", append([]string{"exec", name, "/opt/kafka/bin/" + tool, "--bootstrap-server", "localhost:9092"}, a...)...).CombinedOutput()
		return string(out), err
	}
	waitFor(t, "the broker", 2*time.Minute, func() bool { _, err := kafkaTool("kafka-topics.sh", "--list"); return err == nil })
	bootstrapAddr := "127.0.0.1:" + port

	adm, err := kgo.NewClient(kgo.SeedBrokers(bootstrapAddr), kgo.ClientID("recette-versions"), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(adm.Close)
	ka := kadm.NewClient(adm)

	// The topic __consumer_offsets exists once a group has committed: one commit before the stream starts.
	ctx := context.Background()
	if _, err := ka.CreateTopic(ctx, 1, 1, nil, "kc-versions-pre"); err != nil {
		t.Fatal(err)
	}
	offs := kadm.Offsets{}
	offs.Add(kadm.Offset{Topic: "kc-versions-pre", Partition: 0, At: 0})
	waitFor(t, "a first commit", time.Minute, func() bool {
		r, err := ka.CommitOffsets(ctx, "kc-versions-pre", offs)
		return err == nil && r.Error() == nil
	})
	ends := func() int64 {
		e, err := ka.ListEndOffsets(ctx, offsetstream.Topic)
		if err != nil {
			return -1
		}
		var n int64
		e.Each(func(o kadm.ListedOffset) { n += o.Offset })
		return n
	}
	before := ends()
	if before <= 0 {
		t.Fatalf("__consumer_offsets holds %d records after a commit", before)
	}

	s, err := offsetstream.Start(ctx, []kgo.Opt{kgo.SeedBrokers(bootstrapAddr), kgo.ClientID("koncierge-versions")}, offsetstream.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	waitFor(t, "the stream to be live", time.Minute, func() bool { return s.Status().State == offsetstream.Live })

	work := t.TempDir()
	rec := filepath.Join(work, "record")
	if out, err := exec.Command("go", "build", "-o", rec, "../internal/offsetstream/testdata/record").CombinedOutput(); err != nil {
		t.Fatalf("go build record: %v\n%s", err, out)
	}
	dump, expected := filepath.Join(work, "kafka-"+ver+".jsonl"), filepath.Join(work, "kafka-"+ver+".expected.json")
	if os.Getenv("KC_VERSIONS_EXTRAS") != "" {
		versionsExtras(t, name, bootstrapAddr, work, fact)
	}
	run := []string{"-bootstrap", bootstrapAddr, "-out", dump, "-expected", expected}
	if major {
		run = append(run, "-kip848")
	}
	if out, err := exec.Command(rec, run...).CombinedOutput(); err != nil {
		t.Fatalf("record: %v\n%s", err, out)
	}

	// No record lost: what the topic gained since the stream started is what the stream read.
	var gained int64
	waitFor(t, "the stream to read all that the topic gained", time.Minute, func() bool {
		gained = ends() - before
		return gained > 0 && s.Status().Records == uint64(gained) && s.Status().Lag == 0
	})
	st := s.Status()
	if st.State != offsetstream.Live || st.Errors != 0 || st.Gaps != 0 || st.Error != "" {
		t.Errorf("the stream is %s, %d errors, %d gaps, error %q", st.State, st.Errors, st.Gaps, st.Error)
	}
	if len(st.UnknownKeys)+len(st.UnknownCommitValues)+len(st.UnknownGroupValues) != 0 {
		t.Errorf("unknown versions: keys %v, commit values %v, group values %v", st.UnknownKeys, st.UnknownCommitValues, st.UnknownGroupValues)
	}
	lines, commits, keys := versionsCount(t, dump)
	if int64(lines) > gained || st.Records < uint64(lines) {
		t.Errorf("the recording has %d records, the topic gained %d, the stream read %d", lines, gained, st.Records)
	}
	// The recording is taken before the last records of the groups that leave: its commits are those the stream counts, or fewer.
	if st.Commits < uint64(commits) {
		t.Errorf("the stream counts %d commits, the recording has %d", st.Commits, commits)
	}
	fact("the stream read %d records (the topic gained %d), %d commits, live, no error, no gap, no unknown version; key versions in the topic: %v", st.Records, gained, st.Commits, keys)

	if os.Getenv("KC_VERSIONS_KEEP") == "1" {
		dir := "../internal/offsetstream/testdata"
		for _, f := range []string{dump, expected} {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, filepath.Base(f)), b, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		fact("the recording is kept in internal/offsetstream/testdata/kafka-%s.jsonl", ver)
	}
}

// versionsCount reads a recording: its lines, its commits (key version 0 or 1 with a value) and the count of each key
// version, those of the group of the first commit (kc-versions-pre, made before the stream started) left out.
func versionsCount(t *testing.T, path string) (lines, commits int, keys map[int16]int) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	keys = map[int16]int{}
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<24)
	for sc.Scan() {
		var l struct {
			K string  `json:"k"`
			V *string `json:"v"`
		}
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			t.Fatal(err)
		}
		k, _ := base64.StdEncoding.DecodeString(l.K)
		if len(k) > 4 && string(k[4:4+int(be.BigEndian.Uint16(k[2:]))]) == "kc-versions-pre" {
			continue
		}
		lines++
		kv := int16(be.BigEndian.Uint16(k))
		keys[kv]++
		if kv <= 1 && l.V != nil {
			commits++
		}
	}
	return lines, commits, keys
}

// versionsExtras adds a share group and a streams group (WordCountDemo with group.protocol=streams, in the
// glibc JVM of the registry image, as recette/eco_v14_lot2_test.go) to the scenario, on the versions that have them.
func versionsExtras(t *testing.T, name, addr, work string, fact func(string, ...any)) {
	t.Helper()
	tool := func(in string, tool string, a ...string) (string, error) {
		cmd := exec.Command("docker", append([]string{"exec", "-i", name, "/opt/kafka/bin/" + tool, "--bootstrap-server", "localhost:9092"}, a...)...)
		cmd.Stdin = strings.NewReader(in)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	for _, topic := range []string{"kc-share-t", "streams-plaintext-input", "streams-wordcount-output"} {
		if out, err := tool("", "kafka-topics.sh", "--create", "--topic", topic, "--partitions", "2", "--replication-factor", "1"); err != nil {
			t.Fatalf("create %s: %v\n%s", topic, err, out)
		}
	}
	var msgs strings.Builder
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&msgs, "share-message-%d\n", i)
	}
	tool(msgs.String(), "kafka-console-producer.sh", "--topic", "kc-share-t")
	// a new share group starts from the end of the topic unless told otherwise
	if out, err := tool("", "kafka-configs.sh", "--alter", "--entity-type", "groups", "--entity-name", "kc-share-g", "--add-config", "share.auto.offset.reset=earliest"); err != nil {
		fact("share group config: %v: %.200s", err, out)
	}
	out, _ := exec.Command("docker", "exec", name, "timeout", "40", "/opt/kafka/bin/kafka-console-share-consumer.sh", "--bootstrap-server", "localhost:9092",
		"--topic", "kc-share-t", "--group", "kc-share-g", "--timeout-ms", "20000").CombinedOutput()
	fact("share consumer: %d messages read", strings.Count(string(out), "share-message"))
	tool("all streams lead to kafka\nhello kafka streams\njoin kafka summit\n", "kafka-console-producer.sh", "--topic", "streams-plaintext-input")
	libs := filepath.Join(work, "libs")
	if out, err := exec.Command("docker", "cp", name+":/opt/kafka/libs", libs).CombinedOutput(); err != nil {
		t.Fatalf("docker cp: %v\n%s", err, out)
	}
	props := filepath.Join(work, "streams.properties")
	os.WriteFile(props, []byte("group.protocol=streams\n"), 0o644)
	demo := name + "-demo"
	exec.Command("docker", "rm", "-f", demo).Run()
	t.Cleanup(func() { exec.Command("docker", "rm", "-f", demo).Run() })
	if out, err := exec.Command("docker", "run", "-d", "--pull", "never", "--name", demo, "--network", "container:"+name, "-v", libs+":/libs:ro", "-v", props+":/streams.properties:ro",
		"--entrypoint", "java", env("KC_REGISTRY_IMAGE", "confluentinc/cp-schema-registry:7.9.1"), "-Xms64m", "-Xmx256m", "-cp", "/libs/*",
		"org.apache.kafka.streams.examples.wordcount.WordCountDemo", "/streams.properties").CombinedOutput(); err != nil {
		t.Fatalf("docker run demo: %v\n%s", err, out)
	}
	waitFor(t, "the streams application to write its counts", 3*time.Minute, func() bool {
		o, _ := tool("", "kafka-console-consumer.sh", "--topic", "streams-wordcount-output", "--from-beginning", "--timeout-ms", "5000")
		return strings.Count(o, "\n") >= 3
	})
	time.Sleep(35 * time.Second) // the commit interval of Streams is 30 s
	fact("streams application: counts written, offsets committed")
}
