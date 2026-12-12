//go:build bench

package recette

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// The share groups and the streams groups of Kafka 4.2 and later (v15, item 5), on a real Kafka 4.4: a
// share consumer (kafka-console-share-consumer.sh) on a topic of three partitions that is fed all the time,
// and a Kafka Streams application (WordCountDemo, group.protocol=streams: the group of KIP-1071) on a topic
// that is fed all the time too, so that its lag is not nil (it commits every 30 s). The bench is
// banc-consoles/groups4, one broker. Koncierge used to say of them: no member (DescribeGroups answers
// GROUP_ID_NOT_FOUND to a group that is not classic), a topic that nobody reads (the share group) and a group
// stopped with a lag (the streams group). The oracles are Kafka's own tools (kafka-share-groups.sh,
// kafka-streams-groups.sh, kafka-groups.sh) and ListGroups. The facts found out are logged as "fact:" lines.

const (
	g4Broker  = "localhost:18150"
	g4Name    = "kc-g4rec-k"
	g4Compose = "../banc-consoles/groups4/compose.yaml"
	g4Demo    = "kc-g4rec-streams"

	g4Share      = "s-grp"
	g4ShareTopic = "share-in"
	g4App        = "streams-wordcount"
	g4Input      = "streams-plaintext-input"
	g4Output     = "streams-wordcount-output"
)

func g4Down() {
	exec.Command("docker", "rm", "-f", g4Demo).Run()
	exec.Command("docker", "compose", "-f", g4Compose, "down", "-v", "--remove-orphans").Run()
}

func g4Docker(t *testing.T, stdin string, args ...string) string {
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

// g4Tool runs a tool of Kafka in the container of the broker.
func g4Tool(t *testing.T, tool string, args ...string) string {
	t.Helper()
	return g4Docker(t, "", append([]string{"exec", g4Name, "/opt/kafka/bin/" + tool, "--bootstrap-server", g4Name + ":9092"}, args...)...)
}

// TestShareAndStreamsGroupsOn4 plays the criterion of the item 5 of the v15: see the file's comment.
func TestShareAndStreamsGroupsOn4(t *testing.T) {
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
	g4Up := exec.CommandContext(ctx, "docker", "compose", "-f", g4Compose, "up", "-d", "--wait", "--pull", "never")
	if out, err := g4Up.CombinedOutput(); err != nil {
		cancel()
		t.Fatalf("docker compose up: %v\n%s", err, out)
	}
	cancel()
	t.Logf("fact: image %s, one broker (%s)", image, g4Broker)

	cl, err := kgo.NewClient(kgo.SeedBrokers(g4Broker), kgo.ClientID("recette-groups4"), kgo.RecordPartitioner(kgo.RoundRobinPartitioner()), kgo.DisableIdempotentWrite())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	adm := kadm.NewClient(cl)
	for topic, parts := range map[string]int32{g4ShareTopic: 3, g4Input: 2, g4Output: 2} {
		r, err := adm.CreateTopic(context.Background(), parts, 1, nil, topic)
		if err == nil {
			err = r.Err
		}
		if err != nil {
			t.Fatalf("create topic %s: %v", topic, err)
		}
	}

	// The feed: a message every 100 ms on each of the two topics, until the end of the test.
	feedCtx, stopFeed := context.WithCancel(context.Background())
	var fed atomic.Int64
	done := make(chan struct{})
	go func() {
		defer close(done)
		words := []string{"all streams lead to kafka", "hello kafka streams", "join kafka summit"}
		for i := 0; feedCtx.Err() == nil; i++ {
			cl.Produce(feedCtx, &kgo.Record{Topic: g4ShareTopic, Value: []byte(fmt.Sprintf("m%d", i))}, nil)
			cl.Produce(feedCtx, &kgo.Record{Topic: g4Input, Value: []byte(words[i%len(words)])}, nil)
			fed.Add(1)
			select {
			case <-feedCtx.Done():
			case <-time.After(100 * time.Millisecond):
			}
		}
	}()
	t.Cleanup(func() { stopFeed(); <-done })

	// The share consumer, in the container of the broker (docker rm -f of the bench stops it).
	var shareOut bytes.Buffer
	share := exec.Command("docker", "exec", g4Name, "/opt/kafka/bin/kafka-console-share-consumer.sh", "--bootstrap-server", g4Name+":9092", "--topic", g4ShareTopic, "--group", g4Share)
	share.Stdout, share.Stderr = &shareOut, &shareOut
	if err := share.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		share.Process.Kill()
		share.Wait()
		if t.Failed() {
			text := shareOut.String()
			t.Logf("the share consumer, the end of what it wrote:\n%s", text[max(0, len(text)-1500):])
		}
	})

	// WordCountDemo with the group protocol of Streams, in a file of properties. The Kafka image is Alpine,
	// whose libstdc++ is missing: the RocksDB of the store does not load there. So the JVM is the one of the
	// registry image (glibc), on the libraries of Kafka of the broker (docker cp), in the network of the
	// broker (the demo reads localhost:9092, the listener that the tools of the bench use).
	dir := t.TempDir()
	libs := filepath.Join(dir, "libs")
	g4Docker(t, "", "cp", g4Name+":/opt/kafka/libs", libs)
	props := filepath.Join(dir, "streams.properties")
	if err := os.WriteFile(props, []byte("application.id="+g4App+"\ngroup.protocol=streams\nbootstrap.servers=localhost:9092\n"), 0o600); err != nil {
		t.Fatal(err)
	}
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

	// What Kafka says: the type of each group (ListGroups) and its members (the tools of the broker).
	waitFor(t, "Kafka to list the two groups with their type", 3*time.Minute, func() bool {
		if exited.Load() {
			t.Fatalf("WordCountDemo ended by itself:\n%.1500s", demoOut.String())
		}
		resp, err := cl.Request(context.Background(), kmsg.NewPtrListGroupsRequest())
		if err != nil {
			return false
		}
		types := map[string]string{}
		for _, g := range resp.(*kmsg.ListGroupsResponse).Groups {
			types[g.Group] = g.GroupType
		}
		return types[g4Share] == "share" && types[g4App] == "streams"
	})
	var shareWant, streamsWant int
	waitFor(t, "the tools of Kafka to see members", 2*time.Minute, func() bool {
		shareWant = g4Members(g4Tool(t, "kafka-share-groups.sh", "--describe", "--group", g4Share, "--members"), g4Share)
		streamsWant = g4Members(g4Tool(t, "kafka-streams-groups.sh", "--describe", "--group", g4App, "--members"), g4App)
		return shareWant > 0 && streamsWant > 0
	})
	t.Logf("fact: Kafka says %d member(s) of the share group %s and %d of the streams group %s", shareWant, g4Share, streamsWant, g4App)

	// Koncierge.
	cluster := fmt.Sprintf(`  - id: g4
    name: g4
    bootstrap: [%s]
    collect: {topology_interval: 2s, offsets_interval: 2s, config_interval: 2s}
    actions: {enabled: true}
`, g4Broker)
	s := start(t, "auth:\n  mode: none\n", cluster)
	c := s.client()
	type groupOut struct {
		Summary struct {
			Type    string   `json:"type"`
			State   string   `json:"state"`
			Members int      `json:"members"`
			Topics  []string `json:"topics"`
		} `json:"summary"`
		Group struct {
			Members []struct {
				ClientID string `json:"client_id"`
			} `json:"members"`
		} `json:"group"`
	}
	read := func(name string) (g groupOut, ok bool) {
		return g, c.get("/api/v1/clusters/g4/groups/"+name, &g) == 200
	}

	var sg, ag groupOut
	waitFor(t, "Koncierge to see the members of the two groups", 90*time.Second, func() bool {
		var ok1, ok2 bool
		sg, ok1 = read(g4Share)
		ag, ok2 = read(g4App)
		// Exactly what is asserted below: a Streams group has members before its assignment, and its topics come with it.
		return ok1 && ok2 &&
			sg.Summary.Type == "share" && sg.Summary.Members == shareWant && len(sg.Group.Members) == shareWant &&
			slices.Contains(sg.Summary.Topics, g4ShareTopic) &&
			ag.Summary.Type == "streams" && ag.Summary.Members == streamsWant && len(ag.Group.Members) == streamsWant &&
			slices.Contains(ag.Summary.Topics, g4Input)
	})
	if sg.Summary.Type != "share" || sg.Summary.Members != shareWant || len(sg.Group.Members) != shareWant {
		t.Errorf("share group: %+v, Kafka says %d member(s)", sg, shareWant)
	}
	if !slices.Contains(sg.Summary.Topics, g4ShareTopic) {
		t.Errorf("share group %s: topics %v, it reads %s", g4Share, sg.Summary.Topics, g4ShareTopic)
	}
	if ag.Summary.Type != "streams" || ag.Summary.Members != streamsWant || len(ag.Group.Members) != streamsWant {
		t.Errorf("streams group: %+v, Kafka says %d member(s)", ag, streamsWant)
	}
	if !slices.Contains(ag.Summary.Topics, g4Input) {
		t.Errorf("streams group %s: topics %v, it reads %s", g4App, ag.Summary.Topics, g4Input)
	}
	t.Logf("fact: Koncierge sees %d member(s) of the share group (topics %v) and %d of the streams group (topics %v), fed %d messages", sg.Summary.Members, sg.Summary.Topics, ag.Summary.Members, ag.Summary.Topics, fed.Load())

	// The problems, over several readings and long enough for a commit of Streams (30 s) to have been
	// made and the lag of the group to be seen: none is no_reader on a topic that a group reads, none is
	// stopped_with_lag. (The output topic and the changelog of the demo have no reader: that is true.)
	var seenLag bool
	deadline := time.Now().Add(75 * time.Second)
	for time.Now().Before(deadline) {
		var issues issuesOut
		if c.get("/api/v1/clusters/g4/issues", &issues) != 200 {
			t.Fatal("issues")
		}
		if iss := issues.of("stopped_with_lag"); iss != nil {
			t.Fatalf("stopped_with_lag raised: %+v", iss)
		}
		if iss := issues.of("no_reader"); iss != nil {
			for _, it := range iss.Items {
				if it.Name == g4ShareTopic || it.Name == g4Input || strings.HasSuffix(it.Name, "-repartition") {
					t.Fatalf("no_reader on %s, which a group reads: %+v", it.Name, iss)
				}
			}
		}
		if a, ok := read(g4App); ok && len(ag.Group.Members) > 0 && a.Summary.Members == 0 {
			t.Fatalf("the streams group lost its members: %+v", a)
		}
		var list struct {
			Items []struct {
				Name string `json:"name"`
				Lag  *int64 `json:"lag"`
			} `json:"items"`
		}
		if c.get("/api/v1/clusters/g4/groups", &list) == 200 {
			for _, g := range list.Items {
				if g.Name == g4App && g.Lag != nil && *g.Lag > 0 {
					seenLag = true
				}
			}
		}
		time.Sleep(3 * time.Second)
	}
	if !seenLag {
		t.Errorf("the lag of the streams group was never above 0: the check of stopped_with_lag proves nothing")
	}
	t.Logf("fact: no stopped_with_lag and no no_reader on a topic read, over 75 s; the lag of the streams group was seen above 0: %v", seenLag)

	// The gestures on a group refuse these two groups (lot B2b of the v30).
	g4Refusals(t, c)
}

// g4Members counts the members that a tool of Kafka lists for a group: the lines that begin with its name
// (the first line of the table is its header).
func g4Members(out, group string) int {
	n := 0
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) > 1 && f[0] == group {
			n++
		}
	}
	return n
}
