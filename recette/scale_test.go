//go:build bench

package recette

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/sim"
)

const scalePartitions = 4

func scaleTopic(i int) string { return fmt.Sprintf("scale-%05d", i) }

// scaleCommits gives a group committed offsets on three topics, the ratio of
// groups being that of the large simulated cluster: one per 50 partitions. A
// coordinator may not know yet a topic just created: it refuses partition by
// partition, the call itself succeeds, and no group exists until a commit passes.
func scaleCommits(t *testing.T, ctx context.Context, adm *kadm.Client, group string, first, topics int) error {
	var offsets kadm.Offsets
	for i := range 3 {
		for p := range int32(scalePartitions) {
			offsets.Add(kadm.Offset{Topic: scaleTopic((first + i) % topics), Partition: p, At: 0, LeaderEpoch: -1})
		}
	}
	var err error
	for range 30 {
		var res kadm.OffsetResponses
		if res, err = adm.CommitOffsets(ctx, group, offsets); err == nil {
			if err = res.Error(); err == nil {
				return nil
			}
		}
		t.Logf("commit of %s refused: %v", group, err)
		time.Sleep(time.Second)
	}
	return err
}

// scaleCreate creates topics, and again after a refusal: a controller at its
// limit may answer late, one lost call must not end a night. What the last try
// created is then already there.
func scaleCreate(t *testing.T, ctx context.Context, adm *kadm.Client, names []string) error {
	var err error
	for range 5 {
		var res kadm.CreateTopicResponses
		if res, err = adm.CreateTopics(ctx, scalePartitions, 3, nil, names...); err == nil {
			for _, r := range res.Sorted() {
				if r.Err != nil && !errors.Is(r.Err, kerr.TopicAlreadyExists) {
					err = r.Err
				}
			}
			if err == nil {
				return nil
			}
		}
		t.Logf("creation refused: %v", err)
		time.Sleep(10 * time.Second)
	}
	return err
}

// scaleClean deletes what the test created, and what a stopped run left.
func scaleClean(t *testing.T, adm *kadm.Client) {
	t.Helper()
	ctx := context.Background()
	if groups, err := adm.ListGroups(ctx); err == nil {
		var names []string
		for _, g := range groups {
			if strings.HasPrefix(g.Group, "scale-") {
				names = append(names, g.Group)
			}
		}
		if len(names) > 0 {
			if _, err := adm.DeleteGroups(ctx, names...); err != nil {
				t.Logf("clean groups: %v", err)
			}
		}
	}
	listed, err := adm.ListTopics(ctx)
	if err != nil {
		t.Logf("clean topics: %v", err)
		return
	}
	var names []string
	for _, name := range listed.Names() {
		if strings.HasPrefix(name, "scale-") {
			names = append(names, name)
		}
	}
	for part := range slices.Chunk(names, 200) {
		if _, err := adm.DeleteTopics(ctx, part...); err != nil {
			t.Logf("clean topics: %v", err)
		}
	}
}

func median[T int64 | time.Duration](ds []T) T {
	s := slices.Clone(ds)
	slices.Sort(s)
	return s[len(s)/2]
}

// timed runs f several times and gives the median and the worst run.
func timed(n int, f func()) (time.Duration, time.Duration) {
	var ds []time.Duration
	for range n {
		b := time.Now()
		f()
		ds = append(ds, time.Since(b))
	}
	return median(ds).Round(time.Millisecond), slices.Max(ds).Round(time.Millisecond)
}

// scaleCalls times each call of a collection, to see what grows.
func scaleCalls(t *testing.T, ctx context.Context, cl *kafkaclient.Client) {
	t.Helper()
	var parts []string
	timed := func(name string, f func() error) {
		b := time.Now()
		if err := f(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		parts = append(parts, fmt.Sprintf("%s %s", name, time.Since(b).Round(time.Millisecond)))
	}
	var topics, groups []string
	timed("metadata", func() error {
		md, err := cl.Metadata(ctx)
		for name := range md.Topics {
			topics = append(topics, name)
		}
		return err
	})
	timed("topic configs", func() error {
		_, errs, err := cl.TopicConfigs(ctx, topics)
		if len(errs) > 0 {
			parts = append(parts, fmt.Sprintf("(%d configs refused)", len(errs)))
		}
		return err
	})
	timed("list groups", func() error {
		listed, _, err := cl.ListGroups(ctx)
		for name := range listed {
			groups = append(groups, name)
		}
		return err
	})
	timed("describe groups", func() error { _, _, err := cl.Members(ctx, groups); return err })
	timed("log dirs", func() error { _, err := cl.LogDirs(ctx); return err })
	timed("end offsets", func() error { _, _, err := cl.EndOffsets(ctx, topics); return err })
	timed("start offsets", func() error { _, _, err := cl.StartOffsets(ctx, topics); return err })
	timed("commits", func() error { _, _, err := cl.Commits(ctx, groups); return err })
	t.Logf("calls: %s", strings.Join(parts, ", "))
}

// TestRealScale measures a real Kafka with many partitions, what the simulator
// cannot do: the network, the Admin API under load, the cost of a preview. The
// topics and groups it creates are deleted at the end. The times are printed
// at each size of KONCIERGE_SCALE_TOPICS, in topics of 4 partitions, to read
// how they grow. The light brokers of the bench do not hold 10,000 partitions,
// a heap of 256 MiB ends in an OutOfMemoryError; other resources recreate the
// containers, so the bench starts empty and is seeded again by the next make
// banc-up:
//
//	KC_BROKER_HEAP=1g KC_BROKER_MEM=1600m KC_BROKER_CPUS=1 KC_BROKER_JVM="-XX:+UseSerialGC -XX:+ExitOnOutOfMemoryError" make banc-up
//	KONCIERGE_SCALE=1 go test -tags bench -run TestRealScale -v -timeout 40m ./recette/
//
// KONCIERGE_SCALE_SCREENS adds the screens in a browser at each size, and
// recette/pass-kafka.sh gives the night run.
func TestRealScale(t *testing.T) {
	if os.Getenv("KONCIERGE_SCALE") == "" {
		t.Skip("KONCIERGE_SCALE not set")
	}
	ctx := context.Background()
	cl, err := kgo.NewClient(kgo.SeedBrokers(strings.Split(bootstrap, ",")...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	adm := kadm.NewClient(cl)
	scaleClean(t, adm)
	t.Cleanup(func() { scaleClean(t, adm) })
	calls, err := kafkaclient.New(config.Cluster{ID: "scale", Bootstrap: strings.Split(bootstrap, ",")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(calls.Close)

	tiers := []int{625, 2500}
	if v := os.Getenv("KONCIERGE_SCALE_TOPICS"); v != "" {
		tiers = nil
		for _, s := range strings.Split(v, ",") {
			n, err := strconv.Atoi(s)
			if err != nil {
				t.Fatal(err)
			}
			tiers = append(tiers, n)
		}
	}
	made, groups := 0, 0
	for _, topics := range tiers {
		// In its own test: the server of a size stops before the next one.
		t.Run(fmt.Sprint(topics*scalePartitions), func(t *testing.T) {
			scaleSize(t, ctx, adm, calls, topics, &made, &groups)
		})
		scaleScreens(t)
	}
}

// scaleScreens opens every screen in a browser against the real cluster.
func scaleScreens(t *testing.T) {
	if os.Getenv("KONCIERGE_SCALE_SCREENS") == "" {
		return
	}
	cmd := exec.Command("npx", "playwright", "test", "scale")
	cmd.Dir = "../web"
	cmd.Env = append(os.Environ(), "KONCIERGE_E2E_BOOTSTRAP="+bootstrap, "KONCIERGE_SCALE_FAMILY="+scaleTopic(0))
	out, err := cmd.CombinedOutput()
	t.Logf("screens:\n%s", out)
	if err != nil {
		t.Errorf("screens: %v", err)
	}
}

// scaleSize brings the cluster to that many topics, then measures it.
func scaleSize(t *testing.T, ctx context.Context, adm *kadm.Client, calls *kafkaclient.Client, topics int, made, groups *int) {
	begin := time.Now()
	names := make([]string, 0, topics-*made)
	for i := *made; i < topics; i++ {
		names = append(names, scaleTopic(i))
	}
	for part := range slices.Chunk(names, 100) {
		if err := scaleCreate(t, ctx, adm, part); err != nil {
			t.Fatal(err)
		}
	}
	*made = topics
	for ; *groups < topics*scalePartitions/50; *groups++ {
		if err := scaleCommits(t, ctx, adm, fmt.Sprintf("scale-g%04d", *groups), *groups*7, topics); err != nil {
			// Brokers at their limit: the size is measured with the groups it has.
			t.Errorf("%d groups only: %v", *groups, err)
			break
		}
	}
	t.Logf("%d partitions, %d groups added in %s", topics*scalePartitions, *groups, time.Since(begin).Round(time.Second))
	scaleCalls(t, ctx, calls) // new topics are still being set up on the brokers
	time.Sleep(45 * time.Second)
	scaleCalls(t, ctx, calls)

	s := start(t, "auth:\n  mode: none\n", benchCluster("banc")+"    actions: {enabled: true}\n", "GODEBUG=gctrace=1")
	c := s.client()
	var sum struct {
		Counts struct {
			Partitions int `json:"partitions"`
			Topics     int `json:"topics"`
			Groups     int `json:"groups"`
		} `json:"counts"`
		Collection struct {
			Topology int64 `json:"topology_ms"`
			Offsets  int64 `json:"offsets_ms"`
		} `json:"collection"`
	}
	waitFor(t, "the first reading", 5*time.Minute, func() bool { return c.get("/api/v1/clusters/banc/summary", &sum) == 200 })
	first := sum.Collection.Topology
	// Log dirs come back every 2 minutes: long enough to see one.
	var topology, offsets []int64
	deadline := time.Now().Add(150 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(5 * time.Second)
		if c.get("/api/v1/clusters/banc/summary", &sum) == 200 {
			topology = append(topology, sum.Collection.Topology)
			offsets = append(offsets, sum.Collection.Offsets)
		}
	}
	// Before the actions: an action refused must not cost these figures.
	t.Logf("%d partitions, %d topics, %d groups: first capture %d ms, then median %d ms, worst %d ms; offsets median %d ms, worst %d ms",
		sum.Counts.Partitions, sum.Counts.Topics, sum.Counts.Groups, first, median(topology), slices.Max(topology), median(offsets), slices.Max(offsets))
	t.Logf("offsets cycles as sampled: %v", offsets[:min(len(offsets), 8)])
	topic, group := scaleTopic(0), "scale-g0000"
	preview, previewMax := timed(5, func() {
		c.plan(action{"kind": "topic.config", "topic": topic, "config": map[string]any{"retention.ms": "3600000"}})
	})
	reset, resetMax := timed(5, func() { c.plan(action{"kind": "offsets.reset", "group": group, "to": "latest"}) })
	run, runMax := timed(2, func() {
		c.apply(action{"kind": "topic.config", "topic": topic, "config": map[string]any{"retention.ms": fmt.Sprint(3_600_000 + time.Now().UnixMilli()%1000)}})
	})
	t.Logf("preview of a configuration %s (worst %s), of a reset %s (worst %s), execution %s (worst %s)", preview, previewMax, reset, resetMax, run, runMax)
	out, _ := exec.Command("docker", "stats", "--no-stream", "--format", "{{.Name}} {{.CPUPerc}} {{.MemUsage}}", "kafka-a-1", "kafka-b-1", "kafka-c-1").CombinedOutput()
	t.Logf("brokers: %s", strings.ReplaceAll(strings.TrimSpace(string(out)), "\n", "; "))
	// Last: it stops the server to read its trace.
	defer serverMemory(t, c, s, fmt.Sprintf("real Kafka, %d partitions", sum.Counts.Partitions))
	if sum.Counts.Groups < *groups {
		listed, err := adm.ListGroups(ctx)
		t.Errorf("%d groups read, %d created, %d listed now (%v)", sum.Counts.Groups, *groups, len(listed), err)
	}
	if first > 30_000 || slices.Max(topology) > 30_000 || slices.Max(offsets) > 15_000 {
		t.Errorf("past the limits of criterion 7")
	}
}

// serverMemory logs what a server weighs: the resident memory now and at its peak (what the
// system sees, SQLite and the slack of the runtime included), the heap in use and what the
// runtime holds from the system (/metrics), and the live heap after its last collection, read
// in the trace of the collector (GODEBUG=gctrace=1). The server is stopped to read that trace.
func serverMemory(t *testing.T, c *client, s *server, label string) {
	t.Helper()
	now, peak := rss(s.cmd.Process.Pid)
	_, body := c.do("GET", "/metrics", nil)
	metric := func(name string) float64 {
		m := regexp.MustCompile(`(?m)^` + name + ` (\S+)$`).FindSubmatch(body)
		if m == nil {
			return -1
		}
		v, _ := strconv.ParseFloat(string(m[1]), 64)
		return v / (1 << 20)
	}
	s.cmd.Process.Signal(os.Interrupt)
	s.cmd.Wait()
	live := "?"
	if all := regexp.MustCompile(`(\d+)->(\d+)->(\d+) MB`).FindAllStringSubmatch(s.log.String(), -1); len(all) > 0 {
		live = all[len(all)-1][3]
	}
	t.Logf("memory, %s: resident %.0f MiB (peak %.0f), heap in use %.0f MiB, from the system %.0f MiB, live heap after the last GC %s MiB",
		label, now, peak, metric("koncierge_heap_bytes"), metric("koncierge_memory_bytes"), live)
}

// TestSimScale reads the memory of a server on the simulated cluster "scale-N" (sim.scaleSpec),
// at the sizes and with the readings of TestRealScale, to be set beside its figures: the same
// number of partitions of the same shape, without the network. It also gives what the simulated
// cluster alone holds in the heap, built in this process.
//
//	KONCIERGE_SCALE_SIM=1 KONCIERGE_SCALE_TOPICS=1000,1500 go test -tags bench -run TestSimScale -v -timeout 40m ./recette/
func TestSimScale(t *testing.T) {
	if os.Getenv("KONCIERGE_SCALE_SIM") == "" {
		t.Skip("KONCIERGE_SCALE_SIM not set")
	}
	for _, v := range strings.Split(os.Getenv("KONCIERGE_SCALE_TOPICS"), ",") {
		// A number of topics, or the name of a preset (large, pessimistic).
		topics, err := strconv.Atoi(v)
		preset, name := "scale-"+v, fmt.Sprint(topics*scalePartitions)
		if err != nil {
			topics, preset, name = 0, v, v
		}
		t.Run(name, func(t *testing.T) {
			heap := func() float64 {
				runtime.GC()
				var m runtime.MemStats
				runtime.ReadMemStats(&m)
				return float64(m.HeapAlloc) / (1 << 20)
			}
			before := heap()
			spec, err := sim.Preset(preset)
			if err != nil {
				t.Fatal(err)
			}
			cluster := sim.NewSpec(spec, clock.Real{})
			t.Logf("the simulated cluster alone holds %.0f MiB of heap", heap()-before)
			runtime.KeepAlive(cluster)

			s := start(t, "auth:\n  mode: none\n", fmt.Sprintf("  - id: sim\n    name: Sim\n    sim: %s\n", preset), "GODEBUG=gctrace=1")
			c := s.client()
			var sum struct {
				Counts struct {
					Partitions int `json:"partitions"`
				} `json:"counts"`
			}
			waitFor(t, "the first reading", 5*time.Minute, func() bool { return c.get("/api/v1/clusters/sim/summary", &sum) == 200 })
			time.Sleep(150 * time.Second)
			c.get("/api/v1/clusters/sim/summary", &sum)
			serverMemory(t, c, s, fmt.Sprintf("simulator, %d partitions", sum.Counts.Partitions))
		})
	}
}
