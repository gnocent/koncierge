//go:build bench

package recette

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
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

// The probe of the lot B1 of the v30 (step 0 of its plan): the facts of Kafka that the states of the groups, the nature of a group
// and the retention deadline stand on, found out on a real Kafka and logged as "fact:" lines.
//
//   - TestGroupStatesProbeOn4: the states that Kafka 4.4 gives a group of the consumer protocol (Assigning, Reconciling), a group of
//     Streams (NotReady) and a share group, read as Koncierge reads them (ListGroups, the raw string of the state), with the enumeration
//     of the classes of the client. The bench is banc-consoles/groups4 (one broker); the Streams application is the one of
//     groups4_test.go (WordCountDemo, group.protocol=streams), started before its input topic exists.
//   - TestConnectProbe: the protocol type of the group of the workers of Connect, the group of a sink and the override of its
//     group id. The bench is banc-consoles/eco (KC_KAFKA_IMAGE: 3.9.2 or 4.4.0).
//   - TestActiveSegmentProbe: what the retention by time does of the active segment, and of the older messages of a segment. The bench is banc-consoles/groups4 (one
//     broker, KC_KAFKA_IMAGE: 3.9.2 or 4.4.0), started with a cleaner that wakes every 2 s.
//
// Play them one at a time, the bench of the test only, then stop it (the test removes it):
//
//	go test -tags bench -count=1 -timeout 25m -run TestGroupStatesProbeOn4 ./recette/
//	KC_KAFKA_IMAGE=apache/kafka:3.9.2 go test -tags bench -count=1 -timeout 25m -run 'TestConnectProbe|TestActiveSegmentProbe' ./recette/

const (
	probeConsumerTopic = "sonde-consumers"
	probeConsumerGroup = "sonde-cg"
	probeStreamsApp    = "sonde-streams"
)

// seenStates is what a sampler saw of the groups: each (type, state, API) once, with when it was first seen and how many times.
type seenStates struct {
	mu    sync.Mutex
	start time.Time
	first map[string]time.Duration
	count map[string]int
}

func newSeenStates() *seenStates {
	return &seenStates{start: time.Now(), first: map[string]time.Duration{}, count: map[string]int{}}
}

func (s *seenStates) add(group, typ, api, state string) {
	key := fmt.Sprintf("%s | type %q | %s | state %q", group, typ, api, state)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.first[key]; !ok {
		s.first[key] = time.Since(s.start).Round(10 * time.Millisecond)
	}
	s.count[key]++
}

func (s *seenStates) lines() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for k, at := range s.first {
		out = append(out, fmt.Sprintf("%s (first at +%v, %d samples)", k, at, s.count[k]))
	}
	sort.Strings(out)
	return out
}

// states says which states (raw strings) a group was seen in, by any API.
func (s *seenStates) states(group string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	set := map[string]bool{}
	re := regexp.MustCompile(`state "([^"]*)"`)
	for k := range s.first {
		if strings.HasPrefix(k, group+" |") {
			if m := re.FindStringSubmatch(k); m != nil {
				set[m[1]] = true
			}
		}
	}
	out := make([]string, 0, len(set))
	for st := range set {
		out = append(out, st)
	}
	sort.Strings(out)
	return out
}

// sample reads the groups every 20 ms, as Koncierge does (ListGroups, the raw string of the state) and, for the groups of the consumer
// protocol and of Streams, with the API that describes them (ConsumerGroupDescribe, StreamsGroupDescribe), until ctx ends.
func sampleGroups(ctx context.Context, cl *kgo.Client, seen *seenStates, done chan<- struct{}) {
	defer close(done)
	for ctx.Err() == nil {
		resp, err := cl.Request(ctx, kmsg.NewPtrListGroupsRequest())
		if err == nil {
			var consumers, streams []string
			for _, g := range resp.(*kmsg.ListGroupsResponse).Groups {
				seen.add(g.Group, g.GroupType, "ListGroups", g.GroupState)
				switch g.GroupType {
				case "consumer":
					consumers = append(consumers, g.Group)
				case "streams":
					streams = append(streams, g.Group)
				}
			}
			if len(consumers) > 0 {
				req := kmsg.NewPtrConsumerGroupDescribeRequest()
				req.Groups = consumers
				if r, err := cl.Request(ctx, req); err == nil {
					for _, g := range r.(*kmsg.ConsumerGroupDescribeResponse).Groups {
						seen.add(g.Group, "consumer", "ConsumerGroupDescribe", g.State)
					}
				}
			}
			if len(streams) > 0 {
				req := kmsg.NewPtrStreamsGroupDescribeRequest()
				req.Groups = streams
				if r, err := cl.Request(ctx, req); err == nil {
					for _, g := range r.(*kmsg.StreamsGroupDescribeResponse).Groups {
						seen.add(g.Group, "streams", "StreamsGroupDescribe", g.State)
					}
				}
			}
			// What the classic API says of the same groups: Koncierge describes the groups with it first.
			names := make([]string, 0, 8)
			for _, g := range resp.(*kmsg.ListGroupsResponse).Groups {
				names = append(names, g.Group)
			}
			if len(names) > 0 {
				req := kmsg.NewPtrDescribeGroupsRequest()
				req.Groups = names
				if r, err := cl.Request(ctx, req); err == nil {
					for _, g := range r.(*kmsg.DescribeGroupsResponse).Groups {
						if g.ErrorCode == 0 {
							seen.add(g.Group, g.ProtocolType, "DescribeGroups", g.State)
						} else {
							seen.add(g.Group, "", "DescribeGroups", fmt.Sprintf("error %d", g.ErrorCode))
						}
					}
				}
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// enumNames lists the names of the states in a class of the client (GroupState, ConsumerGroupState, StreamsGroupState, ShareGroupState):
// the strings of its constant pool that look like a state, so that the probe names what the client of the broker's version says.
func enumNames(t *testing.T, jar, class string) []string {
	t.Helper()
	zr, err := zip.OpenReader(jar)
	if err != nil {
		t.Logf("fact: %s: the jar could not be opened: %v", class, err)
		return nil
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name != class {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil
		}
		raw, _ := io.ReadAll(rc)
		rc.Close()
		var out []string
		for _, m := range regexp.MustCompile(`[A-Za-z_]{3,32}`).FindAllString(string(raw), -1) {
			switch m {
			case "NotReady", "Assigning", "Reconciling", "Stable", "Empty", "Dead", "Unknown", "PreparingRebalance", "CompletingRebalance",
				"NOT_READY", "ASSIGNING", "RECONCILING", "STABLE", "EMPTY", "DEAD", "UNKNOWN", "PREPARING_REBALANCE", "COMPLETING_REBALANCE":
				if !slices.Contains(out, m) {
					out = append(out, m)
				}
			}
		}
		return out
	}
	return nil
}

func TestGroupStatesProbeOn4(t *testing.T) {
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	g4Down()
	t.Cleanup(func() {
		if t.Failed() {
			out, _ := exec.Command("docker", "logs", "--tail", "15", g4Name).CombinedOutput()
			t.Logf("docker logs %s:\n%s", g4Name, out)
		}
		g4Down()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	up := exec.CommandContext(ctx, "docker", "compose", "-f", g4Compose, "up", "-d", "--wait", "--pull", "never")
	if out, err := up.CombinedOutput(); err != nil {
		cancel()
		t.Fatalf("docker compose up: %v\n%s", err, out)
	}
	cancel()
	t.Logf("fact: image %s, one broker (%s)", image, g4Broker)

	cl, err := kgo.NewClient(kgo.SeedBrokers(g4Broker), kgo.ClientID("recette-sonde-etats"), kgo.RecordPartitioner(kgo.RoundRobinPartitioner()), kgo.DisableIdempotentWrite())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	adm := kadm.NewClient(cl)
	mk := func(topic string, parts int32) {
		r, err := adm.CreateTopic(context.Background(), parts, 1, nil, topic)
		if err == nil {
			err = r.Err
		}
		if err != nil {
			t.Fatalf("create topic %s: %v", topic, err)
		}
	}

	// The classes of the client of this version: what Kafka says it can give.
	dir := t.TempDir()
	libs := filepath.Join(dir, "libs")
	g4Docker(t, "", "cp", g4Name+":/opt/kafka/libs", libs)
	jars, _ := filepath.Glob(filepath.Join(libs, "kafka-clients-*.jar"))
	for _, jar := range jars {
		for _, class := range []string{"org/apache/kafka/common/GroupState.class", "org/apache/kafka/common/ConsumerGroupState.class", "org/apache/kafka/common/ShareGroupState.class", "org/apache/kafka/common/StreamsGroupState.class"} {
			if names := enumNames(t, jar, class); names != nil {
				t.Logf("fact: %s of %s says %v", filepath.Base(class), filepath.Base(jar), names)
			} else {
				t.Logf("fact: %s of %s: no such class, or no state in it", filepath.Base(class), filepath.Base(jar))
			}
		}
	}
	if len(jars) == 0 {
		t.Logf("fact: no kafka-clients jar in the container (%s)", libs)
	}

	seen := newSeenStates()
	sctx, stopSampling := context.WithCancel(context.Background())
	sampled := make(chan struct{})
	go sampleGroups(sctx, cl, seen, sampled)
	t.Cleanup(func() { stopSampling(); <-sampled })

	// --- A group of the consumer protocol (KIP-848): consumers that join one after another, then leave one after another, on
	// a topic of 12 partitions: the assignment is computed and then reconciled by each member at each change.
	mk(probeConsumerTopic, 12)
	feedCtx, stopFeed := context.WithCancel(context.Background())
	var fed atomic.Int64
	fedDone := make(chan struct{})
	go func() {
		defer close(fedDone)
		for i := 0; feedCtx.Err() == nil; i++ {
			cl.Produce(feedCtx, &kgo.Record{Topic: probeConsumerTopic, Value: []byte(fmt.Sprintf("m%d", i))}, nil)
			fed.Add(1)
			select {
			case <-feedCtx.Done():
			case <-time.After(50 * time.Millisecond):
			}
		}
	}()
	t.Cleanup(func() { stopFeed(); <-fedDone })
	startConsumer := func(n int, secs int) {
		// timeout of busybox ends it; --consumer-property group.protocol=consumer is the KIP-848 protocol.
		cmd := exec.Command("docker", "exec", "-d", g4Name, "timeout", fmt.Sprint(secs), "/opt/kafka/bin/kafka-console-consumer.sh",
			"--bootstrap-server", g4Name+":9092", "--topic", probeConsumerTopic, "--group", probeConsumerGroup,
			"--consumer-property", "group.protocol=consumer", "--consumer-property", "client.id=sonde-c"+fmt.Sprint(n))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("consumer %d: %v\n%s", n, err, out)
		}
	}
	// Three consumers join 6 s apart and leave at 40, 50 and 60 s after the first: the last leaves at the end of the group.
	startConsumer(1, 60)
	time.Sleep(6 * time.Second)
	startConsumer(2, 50)
	time.Sleep(6 * time.Second)
	startConsumer(3, 40)
	waitFor(t, "the consumer group to be seen by ListGroups", time.Minute, func() bool { return len(seen.states(probeConsumerGroup)) > 0 })

	// --- A group of Streams (KIP-1071) whose input topic does not exist yet: a topology that cannot run says it.
	mk(g4Output, 2)
	props := filepath.Join(dir, "streams.properties")
	if err := os.WriteFile(props, []byte("application.id="+probeStreamsApp+"\ngroup.protocol=streams\nbootstrap.servers=localhost:9092\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// WordCountDemo of groups4_test.go reads streams-plaintext-input and writes streams-wordcount-output: the probe names no other topic
	// to it, so that the topics are the demo's, and the group is told apart by its application.id.
	var demoOut bytes.Buffer
	demo := exec.Command("docker", "run", "--rm", "--name", g4Demo, "--network", "container:"+g4Name, "-v", libs+":/libs:ro", "-v", props+":/streams.properties:ro",
		"--entrypoint", "java", env("KC_REGISTRY_IMAGE", "confluentinc/cp-schema-registry:7.9.1"), "-Xms64m", "-Xmx256m", "-cp", "/libs/*",
		"org.apache.kafka.streams.examples.wordcount.WordCountDemo", "/streams.properties")
	demo.Stdout, demo.Stderr = &demoOut, &demoOut
	if err := demo.Start(); err != nil {
		t.Fatal(err)
	}
	var exited atomic.Bool
	go func() { demo.Wait(); exited.Store(true) }()
	t.Cleanup(func() {
		exec.Command("docker", "rm", "-f", g4Demo).Run()
		if t.Failed() {
			text := demoOut.String()
			t.Logf("WordCountDemo, the end of what it wrote:\n%s", text[max(0, len(text)-2000):])
		}
	})
	// Missing source topic: 25 s with the input topic absent (the application may stop by itself: it is said, not a failure).
	time.Sleep(25 * time.Second)
	t.Logf("fact: WordCountDemo with its input topic absent, after 25 s: ended by itself %v; the states of its group %s: %v", exited.Load(), probeStreamsApp, seen.states(probeStreamsApp))
	// The topic appears: the group goes on, if the application is still there.
	for topic, parts := range map[string]int32{g4Input: 2} {
		mk(topic, parts)
	}
	if exited.Load() {
		t.Logf("fact: the application had stopped: it is started again with its topic")
		demoOut.Reset()
		exec.Command("docker", "rm", "-f", g4Demo).Run()
		demo = exec.Command("docker", "run", "--rm", "--name", g4Demo, "--network", "container:"+g4Name, "-v", libs+":/libs:ro", "-v", props+":/streams.properties:ro",
			"--entrypoint", "java", env("KC_REGISTRY_IMAGE", "confluentinc/cp-schema-registry:7.9.1"), "-Xms64m", "-Xmx256m", "-cp", "/libs/*",
			"org.apache.kafka.streams.examples.wordcount.WordCountDemo", "/streams.properties")
		demo.Stdout, demo.Stderr = &demoOut, &demoOut
		if err := demo.Start(); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 25; i++ {
		cl.Produce(context.Background(), &kgo.Record{Topic: g4Input, Value: []byte("all streams lead to kafka")}, nil)
		time.Sleep(time.Second)
	}

	// --- A share group, for the record: its states are those of ShareGroupState.
	mk(g4ShareTopic, 3)
	var shareOut bytes.Buffer
	share := exec.Command("docker", "exec", g4Name, "timeout", "20", "/opt/kafka/bin/kafka-console-share-consumer.sh", "--bootstrap-server", g4Name+":9092", "--topic", g4ShareTopic, "--group", g4Share)
	share.Stdout, share.Stderr = &shareOut, &shareOut
	if err := share.Start(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		cl.Produce(context.Background(), &kgo.Record{Topic: g4ShareTopic, Value: []byte(fmt.Sprintf("s%d", i))}, nil)
		time.Sleep(500 * time.Millisecond)
	}
	share.Wait()
	time.Sleep(3 * time.Second)

	stopSampling()
	<-sampled
	for _, l := range seen.lines() {
		t.Logf("fact: seen %s", l)
	}
	for _, g := range []string{probeConsumerGroup, probeStreamsApp, g4Share} {
		t.Logf("fact: states seen for %s: %v", g, seen.states(g))
	}
	known := []string{"Stable", "PreparingRebalance", "CompletingRebalance", "Empty", "Dead", "Assigning", "Reconciling", "NotReady", "Unknown"}
	for _, g := range []string{probeConsumerGroup, probeStreamsApp, g4Share} {
		for _, st := range seen.states(g) {
			if !slices.Contains(known, st) && !strings.HasPrefix(st, "error ") {
				t.Errorf("a state that Koncierge does not list: %q on %s", st, g)
			}
		}
	}
	if len(seen.states(probeConsumerGroup)) == 0 {
		t.Errorf("the group of the consumer protocol was never seen")
	}
}

// --- Connect, the override of the group of a sink, and the active segment ------------------------------------------------

// groupsOf reads the groups of the cluster as Koncierge does (ListGroups and DescribeGroups): name, type, state, protocol type, protocol.
type probeGroup struct{ typ, state, protocolType, protocol string }

func probeGroups(t *testing.T, cl *kgo.Client) map[string]probeGroup {
	t.Helper()
	out := map[string]probeGroup{}
	resp, err := cl.Request(context.Background(), kmsg.NewPtrListGroupsRequest())
	if err != nil {
		t.Fatalf("ListGroups: %v", err)
	}
	var names []string
	for _, g := range resp.(*kmsg.ListGroupsResponse).Groups {
		out[g.Group] = probeGroup{typ: g.GroupType, state: g.GroupState, protocolType: g.ProtocolType}
		names = append(names, g.Group)
	}
	if len(names) == 0 {
		return out
	}
	req := kmsg.NewPtrDescribeGroupsRequest()
	req.Groups = names
	r, err := cl.Request(context.Background(), req)
	if err != nil {
		t.Fatalf("DescribeGroups: %v", err)
	}
	for _, g := range r.(*kmsg.DescribeGroupsResponse).Groups {
		if g.ErrorCode == 0 {
			pg := out[g.Group]
			pg.state, pg.protocolType, pg.protocol = g.State, g.ProtocolType, g.Protocol
			out[g.Group] = pg
		}
	}
	return out
}

func TestConnectProbe(t *testing.T) {
	b := ecoUp(t)
	t.Logf("fact: image %s, one broker, one worker of Connect (%s)", b.image, ecoConnect)
	cl := b.prod
	const topic, group1, group2 = "sonde-lines", "sonde-sink", "sonde-sink-override"

	// The worker of Connect and its version.
	status, raw := ecoHTTP(t, "GET", ecoConnect+"/", "", nil)
	t.Logf("fact: Connect answers %d %s", status, strings.TrimSpace(string(raw)))
	b.topic(topic, 2)
	for i := 0; i < 20; i++ {
		b.prod.Produce(context.Background(), &kgo.Record{Topic: topic, Partition: int32(i % 2), Value: []byte(fmt.Sprintf("line %d", i))}, nil)
	}
	if err := b.prod.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}

	// A sink, with the group id that Connect gives it: connect-<name>.
	cfg := func(file string) map[string]string {
		c := ecoSinkConfig(file)
		c["topics"] = topic
		return c
	}
	b.createConnector(group1, cfg("/tmp/eco-sink/sonde-1.txt"))
	// A sink whose consumer is given another group id (KIP-458: consumer.override.group.id), under the policy of the worker (its default).
	over := cfg("/tmp/eco-sink/sonde-2.txt")
	over["consumer.override.group.id"] = group2
	status, raw = ecoHTTP(t, "POST", ecoConnect+"/connectors", "application/json", map[string]any{"name": "sonde-sink2", "config": over})
	t.Logf("fact: creating a sink with consumer.override.group.id=%s under the default connector.client.config.override.policy: HTTP %d %.300s", group2, status, strings.TrimSpace(string(raw)))

	var groups map[string]probeGroup
	waitFor(t, "the groups of the workers and of the sinks", 2*time.Minute, func() bool {
		groups = probeGroups(t, cl)
		_, a := groups["connect-"+group1]
		_, c := groups["connect-eco"]
		return a && c
	})
	for name, g := range groups {
		if strings.HasPrefix(name, "connect") || name == group1 || name == group2 || strings.HasPrefix(name, "sonde") {
			t.Logf("fact: group %s: type %q, state %q, protocol type %q, protocol %q", name, g.typ, g.state, g.protocolType, g.protocol)
		}
	}
	if w := groups["connect-eco"]; w.protocolType != "connect" {
		t.Errorf("the group of the workers of Connect has protocol type %q, Koncierge reads it as connect", w.protocolType)
	}
	t.Logf("fact: the group of the workers (group.id of the worker, connect-eco) has protocol type %q", groups["connect-eco"].protocolType)
	t.Logf("fact: the group of the sink %s is %s: protocol type %q (the name connect-<name>: %v)", group1, "connect-"+group1, groups["connect-"+group1].protocolType, groups["connect-"+group1] != probeGroup{})
	_, hasDefault2 := groups["connect-sonde-sink2"]
	_, hasOverride := groups[group2]
	t.Logf("fact: the sink with the override: group %s exists %v; connect-sonde-sink2 exists %v", group2, hasOverride, hasDefault2)
}

// TestActiveSegmentProbe: does the retention by time spare the active segment of a log (the one being written to)? The plan of the lot
// said so, from memory; the probe says what Kafka does. A topic of retention.ms 8 s, a broker
// whose cleaner wakes every 2 s (log.retention.check.interval.ms is not dynamic: the broker is started with it), on the bench of groups4
// (one broker, KC_KAFKA_IMAGE: 3.9.2 or 4.4.0).
func TestActiveSegmentProbe(t *testing.T) {
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	g4Down()
	override := filepath.Join(t.TempDir(), "override.yaml")
	if err := os.WriteFile(override, []byte("services:\n  kafka:\n    environment:\n      KAFKA_LOG_RETENTION_CHECK_INTERVAL_MS: \"2000\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if t.Failed() {
			out, _ := exec.Command("docker", "logs", "--tail", "15", g4Name).CombinedOutput()
			t.Logf("docker logs %s:\n%s", g4Name, out)
		}
		exec.Command("docker", "compose", "-f", g4Compose, "-f", override, "down", "-v", "--remove-orphans").Run()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	up := exec.CommandContext(ctx, "docker", "compose", "-f", g4Compose, "-f", override, "up", "-d", "--wait", "--pull", "never")
	if out, err := up.CombinedOutput(); err != nil {
		cancel()
		t.Fatalf("docker compose up: %v\n%s", err, out)
	}
	cancel()
	t.Logf("fact: image %s, one broker, log.retention.check.interval.ms asked as 2000 by the environment", image)
	desc := g4Tool(t, "kafka-configs.sh", "--describe", "--entity-type", "brokers", "--entity-name", "1", "--all")
	for _, line := range strings.Split(desc, "\n") {
		if strings.Contains(line, "log.retention.check.interval.ms") {
			t.Logf("fact: the broker says: %s", strings.TrimSpace(line))
		}
	}
	cl, err := kgo.NewClient(kgo.SeedBrokers(g4Broker), kgo.ClientID("recette-sonde-segment"), kgo.RecordPartitioner(kgo.ManualPartitioner()), kgo.DisableIdempotentWrite())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	adm := kadm.NewClient(cl)
	const seg = "sonde-segment"
	r, err := adm.CreateTopic(context.Background(), 1, 1, map[string]*string{"retention.ms": ptr("8000")}, seg)
	if err == nil {
		err = r.Err
	}
	if err != nil {
		t.Fatalf("create %s: %v", seg, err)
	}
	produce := func(from, n int) {
		for i := from; i < from+n; i++ {
			cl.Produce(context.Background(), &kgo.Record{Topic: seg, Partition: 0, Value: []byte(fmt.Sprintf("seg %d", i))}, nil)
		}
		if err := cl.Flush(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	offsets := func() (int64, int64) {
		so, err := adm.ListStartOffsets(context.Background(), seg)
		if err != nil {
			t.Fatal(err)
		}
		eo, err := adm.ListEndOffsets(context.Background(), seg)
		if err != nil {
			t.Fatal(err)
		}
		s, _ := so.Lookup(seg, 0)
		e, _ := eo.Lookup(seg, 0)
		return s.Offset, e.Offset
	}
	// One segment only (the active one): 10 messages at 0 s, 10 more at 6 s, the retention is 8 s.
	t0 := time.Now()
	produce(0, 10)
	time.Sleep(6 * time.Second)
	produce(10, 10)
	time.Sleep(time.Until(t0.Add(11 * time.Second)))
	s1, e1 := offsets()
	t.Logf("fact: retention.ms=8000, 10 messages at 0 s and 10 at 6 s in the one active segment; at 11 s the first 10 are 11 s old (older than the retention), the newest of the segment is 5 s old: start offset %d, end offset %d (the oldest messages stay while the newest of their segment is younger than the retention)", s1, e1)
	if s1 != 0 {
		t.Errorf("a message of the active segment went before the newest of the segment was older than the retention: start %d", s1)
	}
	// At 16 s the newest is 10 s old: the whole segment is older than the retention.
	waitFor(t, "the segment to be deleted", 40*time.Second, func() bool { s, _ := offsets(); return s == 20 })
	s2, e2 := offsets()
	t.Logf("fact: %.0f s after the first message, the whole log (the active segment included) is older than the retention: start offset %d, end offset %d: the active segment is deleted when every message in it is older (the log rolls to delete it)", time.Since(t0).Seconds(), s2, e2)
	// A new message after it: it is in a new segment, and it stays while it is younger than the retention.
	produce(20, 3)
	time.Sleep(4 * time.Second)
	s3, e3 := offsets()
	t.Logf("fact: 3 messages after that, 4 s later: start offset %d, end offset %d", s3, e3)
	if s3 != 20 || e3 != 23 {
		t.Errorf("new messages younger than the retention went: start %d, end %d", s3, e3)
	}
}
