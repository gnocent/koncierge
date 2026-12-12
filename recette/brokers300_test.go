//go:build bench

package recette

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/moves"
	"koncierge/internal/placement"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The assessment of a cluster of 300 brokers: the preset large, 25,000 topics,
// 100,000 partitions RF 3 and 2,000 groups, on 3 racks of 25 machines of 4
// brokers instead of 3 racks of 3 machines. Each figure is also taken at 36
// brokers, the preset large as it is, to read what grows with the brokers.
//
//	KONCIERGE_300=1 go test -tags bench -run 'TestBrokers300' -v -timeout 90m ./recette/
//
// KONCIERGE_300_PRESETS narrows the server run to b36 or b300.

// spec300 is the preset large on that many machines a rack.
func spec300(machines int) sim.Spec {
	return sim.Spec{Seed: 2, MachinesPerRack: machines,
		Generate: &sim.Generator{TopicCount: 25_000, GroupCount: 2_000, RateMsgsPerSec: 40_000}}
}

func skip300(t *testing.T) {
	if os.Getenv("KONCIERGE_300") == "" {
		t.Skip("KONCIERGE_300 not set")
	}
}

// heapMiB is the live heap after a collection.
func heapMiB() float64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return float64(m.HeapAlloc) / (1 << 20)
}

// allocMiB runs f and gives its time and what it allocated.
func allocMiB(f func()) (time.Duration, float64) {
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	begin := time.Now()
	f()
	d := time.Since(begin)
	runtime.ReadMemStats(&b)
	return d.Round(time.Millisecond), float64(b.TotalAlloc-a.TotalAlloc) / (1 << 20)
}

// placementOfTopo is clusters.placementOf without the history: no broker lost.
func placementOfTopo(topo *source.Topology) placement.Cluster {
	disks := map[int32]source.LogDir{}
	for _, d := range topo.LogDirs {
		disks[d.Broker] = d
	}
	pc := placement.Cluster{}
	for _, b := range topo.Brokers {
		d := disks[b.ID]
		pc.Brokers = append(pc.Brokers, placement.Broker{ID: b.ID, Rack: b.Rack, Machine: b.Host, DiskTotal: d.Total, DiskUsable: d.Usable})
	}
	sizes := map[source.PartitionRef]int64{}
	for _, s := range topo.ReplicaSizes {
		ref := source.PartitionRef{Topic: s.Topic, Partition: s.Partition}
		sizes[ref] = max(sizes[ref], s.Size)
	}
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		for _, p := range tp.Partitions {
			pc.Partitions = append(pc.Partitions, placement.Partition{Topic: tp.Name, ID: p.ID, Replicas: p.Replicas, Leader: p.Leader,
				Size: sizes[source.PartitionRef{Topic: tp.Name, Partition: p.ID}]})
		}
	}
	return pc
}

// rackSplit gives the brokers of a rack on its first half of machines, those
// on the other half, and the brokers of the other racks.
func rackSplit(topo *source.Topology, rack string) (first, second, others []int32) {
	var machines []string
	for _, b := range topo.Brokers {
		if b.Rack == rack && !slices.Contains(machines, b.Host) {
			machines = append(machines, b.Host)
		}
	}
	slices.Sort(machines)
	half := machines[:len(machines)/2]
	for _, b := range topo.Brokers {
		switch {
		case b.Rack != rack:
			others = append(others, b.ID)
		case slices.Contains(half, b.Host):
			first = append(first, b.ID)
		default:
			second = append(second, b.ID)
		}
	}
	return first, second, others
}

// TestBrokers300Placement times the plans of the engine, called directly.
func TestBrokers300Placement(t *testing.T) {
	skip300(t)
	ctx := context.Background()
	for _, machines := range []int{3, 25} {
		clk := clock.NewManual(time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC))
		before := heapMiB()
		begin := time.Now()
		c := sim.NewSpec(spec300(machines), clk)
		built := time.Since(begin).Round(time.Millisecond)
		clk.Advance(15 * time.Second)
		var topo *source.Topology
		topoTime, topoAlloc := allocMiB(func() { topo, _ = c.Topology(ctx) })
		offTime, offAlloc := allocMiB(func() { c.Offsets(ctx, topo.TopicNames(), topo.GroupNames()) })
		n := len(topo.Brokers)
		t.Logf("[%d brokers] sim built %s, heap %.0f MiB; Topology %s (%.0f MiB allocated), Offsets %s (%.0f MiB)",
			n, built, heapMiB()-before, topoTime, topoAlloc, offTime, offAlloc)

		pc := placementOfTopo(topo)
		first, second, others := rackSplit(topo, "dc-c")
		all := func(placement.Partition) bool { return true }
		var list []placement.Move
		var refused []placement.Refusal
		report := func(what string, f func()) {
			d, mib := allocMiB(f)
			var bytes int64
			for _, m := range list {
				bytes += m.Bytes
			}
			t.Logf("[%d brokers] %s: %s, %.0f MiB allocated, %d moves (%.1f GiB), %d refused", n, what, d, mib, len(list), float64(bytes)/(1<<30), len(refused))
		}
		report("rebalance (default criteria)", func() { list, refused = placement.Rebalance(pc) })
		spreadTime, _ := allocMiB(func() { placement.Spreads(pc, list, placement.DefaultCriteria) })
		balTime, _ := allocMiB(func() { placement.Balance(pc, list) })
		t.Logf("[%d brokers] spreads of the rebalance %s, balance %s (%d brokers listed)", n, spreadTime, balTime, len(placement.Balance(pc, list)))
		report(fmt.Sprintf("drain of broker %d", first[0]), func() { list, refused = placement.Drain(pc, first[0]) })
		report(fmt.Sprintf("relocation of half a rack (%d brokers to %d)", len(first), len(second)), func() {
			list, refused = placement.Relocate(pc, all, first, second)
		})
		report(fmt.Sprintf("relocation of a whole rack (%d brokers to the %d of the other racks)", len(first)+len(second), len(others)), func() {
			list, refused = placement.Relocate(pc, all, slices.Concat(first, second), others)
		})
		report("leaders of the cluster", func() { list, refused = placement.Leaders(pc, all), nil })
	}
}

// recorder keeps what the moves engine asks of the source.
type recorder struct {
	source.Source
	mu             sync.Mutex
	brokerCalls    [][]int32
	topicCalls     int
	topicsPerCall  []int
	longestValue   int
	longestTopic   string
	lots           []int
	throttledTopic map[string]bool
}

func (r *recorder) ThrottleBrokers(ctx context.Context, brokers []int32, rate int64) error {
	r.mu.Lock()
	r.brokerCalls = append(r.brokerCalls, slices.Clone(brokers))
	r.mu.Unlock()
	return r.Source.ThrottleBrokers(ctx, brokers, rate)
}

func (r *recorder) ThrottleTopics(ctx context.Context, topics map[string]source.TopicThrottle) error {
	r.mu.Lock()
	r.topicCalls++
	r.topicsPerCall = append(r.topicsPerCall, len(topics))
	for name, v := range topics {
		for _, s := range []string{v.Leader, v.Follower} {
			if len(s) > r.longestValue {
				r.longestValue, r.longestTopic = len(s), name
			}
		}
	}
	r.mu.Unlock()
	return r.Source.ThrottleTopics(ctx, topics)
}

func (r *recorder) ReplicasMove(ctx context.Context, list []source.Move) (map[source.PartitionRef]error, error) {
	r.mu.Lock()
	r.lots = append(r.lots, len(list))
	r.mu.Unlock()
	return r.Source.ReplicasMove(ctx, list)
}

// TestBrokers300Moves runs the moves engine on a relocation of half a rack: the
// throttle of the brokers, the lots, the values of the throttles of the topics,
// and what a step costs with tens of thousands of moves pending.
func TestBrokers300Moves(t *testing.T) {
	skip300(t)
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, machines := range []int{3, 25} {
		clk := clock.NewManual(time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC))
		c := sim.NewSpec(spec300(machines), clk)
		clk.Advance(15 * time.Second)
		topo, err := c.Topology(ctx)
		if err != nil {
			t.Fatal(err)
		}
		n := len(topo.Brokers)
		pc := placementOfTopo(topo)
		first, second, _ := rackSplit(topo, "dc-c")
		list, refused := placement.Relocate(pc, func(placement.Partition) bool { return true }, first, second)
		items := make([]store.MoveItem, len(list))
		for i, m := range list {
			items[i] = store.MoveItem{Topic: m.Topic, Partition: m.Partition, Before: m.From, After: m.To, Bytes: m.Bytes}
		}
		st, err := store.Open(ctx, t.TempDir(), clk)
		if err != nil {
			t.Fatal(err)
		}
		rec := &recorder{Source: c}
		latest := topo
		r := moves.New("bench", rec, st, func() *source.Topology { return latest }, clk, log)
		startTime, _ := allocMiB(func() {
			_, err = r.Start(ctx, store.MoveJob{Kind: "placement.move", Target: "bench", Actor: "bench", Rate: 50 << 20}, items, topo)
		})
		if err != nil {
			t.Fatal(err)
		}
		var steps []time.Duration
		for range 40 {
			clk.Advance(30 * time.Second)
			if latest, err = c.Topology(ctx); err != nil {
				t.Fatal(err)
			}
			b := time.Now()
			if err := r.Step(ctx); err != nil {
				t.Errorf("step: %v", err)
			}
			steps = append(steps, time.Since(b))
		}
		job, err := st.ActiveMoveJob(ctx, "bench")
		if err != nil || job == nil {
			t.Fatalf("job: %v %v", job, err)
		}
		var called []int
		for _, b := range rec.brokerCalls {
			called = append(called, len(b))
		}
		t.Logf("[%d brokers] relocation of %d brokers to %d: %d moves, %d refused; start %s, ThrottleBrokers calls (brokers each) %v",
			n, len(first), len(second), len(items), len(refused), startTime, called)
		t.Logf("[%d brokers] 40 steps: median %s, worst %s; lots %v; ThrottleTopics %d calls, topics per call max %d, longest value %d bytes (%s); job %+v",
			n, median(steps).Round(time.Millisecond), slices.Max(steps).Round(time.Millisecond), rec.lots[:min(len(rec.lots), 12)],
			rec.topicCalls, slices.Max(append(rec.topicsPerCall, 0)), rec.longestValue, rec.longestTopic, job.Counts)
		if rec.longestValue > 32_767 {
			t.Errorf("a throttle value of %d bytes, past what Kafka takes", rec.longestValue)
		}
		st.Close()
	}
}

// b300Overlay adds the presets b36 and b300 to the simulator, built only for
// this test by go build -overlay: spec300 with a script that loses rack dc-c
// and brings it back.
const b300Overlay = `package sim

import "time"

func bench300Spec(machines int) Spec {
	return Spec{Seed: 2, MachinesPerRack: machines,
		Generate: &Generator{TopicCount: 25_000, GroupCount: 2_000, RateMsgsPerSec: 40_000},
		Script: Script{
			{%d * time.Second, func(c *Cluster) { c.RackDown("dc-c") }},
			{%d * time.Second, func(c *Cluster) { c.RackUp("dc-c") }},
		},
	}
}
`

// overlayBinary builds koncierge with the presets b36 and b300; the files of
// the repository are left as they are.
func overlayBinary(t *testing.T, down, up time.Duration) string {
	t.Helper()
	dir := t.TempDir()
	presets, err := filepath.Abs("../internal/sim/presets.go")
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(presets)
	if err != nil {
		t.Fatal(err)
	}
	const anchor = "\tcase \"wide\":\n"
	if !bytes.Contains(src, []byte(anchor)) {
		t.Fatal("presets.go: no case \"wide\" to add the presets before")
	}
	src = bytes.Replace(src, []byte(anchor), []byte("\tcase \"b36\":\n\t\treturn bench300Spec(3), nil\n\tcase \"b300\":\n\t\treturn bench300Spec(25), nil\n"+anchor), 1)
	added := filepath.Join(filepath.Dir(presets), "zz_bench300.go")
	files := map[string]string{presets: filepath.Join(dir, "presets.go"), added: filepath.Join(dir, "zz_bench300.go")}
	os.WriteFile(files[presets], src, 0o600)
	os.WriteFile(files[added], []byte(fmt.Sprintf(b300Overlay, int(down.Seconds()), int(up.Seconds()))), 0o600)
	ov, _ := json.Marshal(map[string]any{"Replace": files})
	ovPath := filepath.Join(dir, "overlay.json")
	os.WriteFile(ovPath, ov, 0o600)
	bin := filepath.Join(dir, "koncierge300")
	build := exec.Command("go", "build", "-overlay", ovPath, "-o", bin, "../cmd/koncierge")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	return bin
}

// launch300 runs bin on a configuration, waiting longer than launch: the
// simulator of 300 brokers is built before the server answers.
func launch300(t *testing.T, bin, yaml string) (*server, time.Time) {
	t.Helper()
	dir := t.TempDir()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	path := filepath.Join(dir, "koncierge.yaml")
	cfg := fmt.Sprintf("server:\n  listen: %s\n  data_dir: %s\n%s", addr, filepath.Join(dir, "data"), yaml)
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, bin, "serve", "-config", path)
	logBuf := &bytes.Buffer{}
	cmd.Stdout, cmd.Stderr = logBuf, logBuf
	started := time.Now()
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	s := &server{t: t, addr: addr, dataDir: filepath.Join(dir, "data"), path: path, cmd: cmd, log: logBuf}
	t.Cleanup(func() {
		cancel()
		cmd.Wait()
		if t.Failed() {
			t.Logf("server log:\n%s", logBuf.String())
		}
	})
	waitFor(t, "the server", 3*time.Minute, func() bool {
		resp, err := http.Get("http://" + addr + "/healthz")
		if err != nil {
			return false
		}
		resp.Body.Close()
		return resp.StatusCode == 200
	})
	return s, started
}

// rss reads the resident memory of a process, now and at its peak, in MiB.
func rss(pid int) (now, peak float64) {
	b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		kb, _ := strconv.ParseFloat(f[1], 64)
		switch f[0] {
		case "VmRSS:":
			now = kb / 1024
		case "VmHWM:":
			peak = kb / 1024
		}
	}
	return now, peak
}

// timedGet asks path three times: median and worst time, size of the answer.
func timedGet(c *client, path string) (time.Duration, time.Duration, int, int) {
	var ds []time.Duration
	var size, status int
	for range 3 {
		b := time.Now()
		st, body := c.do("GET", path, nil)
		ds = append(ds, time.Since(b))
		size, status = len(body), st
	}
	return median(ds).Round(time.Millisecond), slices.Max(ds).Round(time.Millisecond), size, status
}

// mcpCall calls a tool of the MCP server: its text, whether it is an error.
func mcpCall(t *testing.T, addr, tool string, args map[string]any) (string, bool, time.Duration) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
	req, _ := http.NewRequest("POST", "http://"+addr+"/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	b := time.Now()
	resp, err := (&http.Client{Timeout: 5 * time.Minute}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	d := time.Since(b).Round(time.Millisecond)
	var a struct {
		Result struct {
			Content []struct{ Text string }
			IsError bool `json:"isError"`
		}
		Error *struct{ Message string }
	}
	if err := json.Unmarshal(raw, &a); err != nil || a.Error != nil || len(a.Result.Content) == 0 {
		return string(raw), true, d
	}
	return a.Result.Content[0].Text, a.Result.IsError, d
}

// mcpReport says of an answer its size and what it says of a cut.
func mcpReport(text string) string {
	var ans map[string]any
	_ = json.Unmarshal([]byte(text), &ans)
	var parts []string
	parts = append(parts, fmt.Sprintf("%d bytes", len(text)))
	for _, key := range []string{"total", "matched", "problems_total"} {
		if v, ok := ans[key]; ok {
			parts = append(parts, fmt.Sprintf("%s=%v", key, v))
		}
	}
	for _, key := range []string{"brokers", "problems"} {
		if v, ok := ans[key].([]any); ok {
			parts = append(parts, fmt.Sprintf("%s listed=%d", key, len(v)))
		}
	}
	for _, key := range []string{"note", "cut"} {
		if v, ok := ans[key]; ok {
			parts = append(parts, fmt.Sprintf("%s=%q", key, v))
		}
	}
	if ans == nil {
		parts = append(parts, "text="+text[:min(len(text), 200)])
	}
	return strings.Join(parts, ", ")
}

// TestBrokers300Server runs the server on the simulator at 36 and 300 brokers:
// its cycles, its memory, the hot routes live and at a past date, the previews
// of moves, the tools of the assistant, then the loss of rack dc-c: problems,
// alerts, and the replicas out of the ISR when it comes back.
func TestBrokers300Server(t *testing.T) {
	skip300(t)
	down, up := 420*time.Second, 600*time.Second
	bin := overlayBinary(t, down, up)
	presets := []string{"b36", "b300"}
	if v := os.Getenv("KONCIERGE_300_PRESETS"); v != "" {
		presets = strings.Split(v, ",")
	}
	for _, preset := range presets {
		t.Run(preset, func(t *testing.T) { serve300(t, bin, preset, down, up) })
	}
}

func serve300(t *testing.T, bin, preset string, down, up time.Duration) {
	type hook struct {
		kind, phase string
		size, total int
	}
	var mu sync.Mutex
	var hooks []hook
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var n struct {
			Kind, Phase string
			Total       int
		}
		json.Unmarshal(b, &n)
		mu.Lock()
		hooks = append(hooks, hook{n.Kind, n.Phase, len(b), n.Total})
		mu.Unlock()
	}))
	t.Cleanup(hookSrv.Close)
	yaml := fmt.Sprintf("auth:\n  mode: none\nalerts:\n  min_duration: 1s\n  webhook: {url: %s}\nassistant:\n  mcp: true\nclusters:\n  - id: big\n    name: Big\n    sim: %s\n    actions: {enabled: true}\n", hookSrv.URL, preset)
	s, started := launch300(t, bin, yaml)
	pid := s.cmd.Process.Pid
	c := s.client()
	c.http.Timeout = 10 * time.Minute
	base := "/api/v1/clusters/big"
	type summary struct {
		At     int64 `json:"at"`
		Counts struct {
			Brokers, Partitions, Topics, Groups, Offline int
		} `json:"counts"`
		Collection struct {
			Topology int64 `json:"topology_ms"`
			Offsets  int64 `json:"offsets_ms"`
		} `json:"collection"`
	}
	var sum summary
	waitFor(t, "the first reading", 5*time.Minute, func() bool { return c.get(base+"/summary", &sum) == 200 })
	t.Logf("[%s] first reading %s after the start: %+v", preset, time.Since(started).Round(time.Second), sum.Counts)
	n := sum.Counts.Brokers
	tag := fmt.Sprintf("[%d brokers]", n)
	simAt := func() time.Duration { return time.Since(started) }
	// Rates need two readings of offsets.
	time.Sleep(40 * time.Second)
	c.get(base+"/summary", &sum)
	past := sum.At
	now, peak := rss(pid)
	t.Logf("%s RSS after the first readings %.0f MiB (peak %.0f)", tag, now, peak)

	var m struct {
		Racks []struct {
			Name     string
			Machines []struct {
				Name    string
				Brokers []struct{ ID int32 }
			}
		}
	}
	c.get(base+"/map", &m)
	machine := m.Racks[0].Machines[0].Name
	broker := m.Racks[0].Machines[0].Brokers[0].ID
	routes := []struct{ name, path string }{
		{"map", "/map"}, {"brokers", "/brokers"}, {"summary", "/summary"}, {"issues", "/issues"},
		{"flow logical", "/flow?view=logical"}, {"flow physical", "/flow?view=physical"},
		{"exposure rack", "/exposure?scope=rack&name=" + m.Racks[0].Name},
		{"exposure machine", "/exposure?scope=machine&name=" + machine},
		{"exposure broker", fmt.Sprintf("/exposure?scope=broker&name=%d", broker)},
		{"broker detail", fmt.Sprintf("/brokers/%d", broker)},
		{"topics", "/topics"}, {"groups", "/groups"},
	}
	measure := func(when, suffix string) {
		for _, r := range routes {
			path := base + r.path
			if suffix != "" {
				sep := "?"
				if strings.Contains(path, "?") {
					sep = "&"
				}
				path += sep + suffix
			}
			med, worst, size, status := timedGet(c, path)
			t.Logf("%s %s %-16s %3d median %6s worst %6s  %8.1f KiB", tag, when, r.name, status, med, worst, float64(size)/1024)
		}
	}
	measure("live", "")
	measure("past", fmt.Sprintf("at=%d", past))

	// Previews of moves through the API, as the screen asks them.
	var bs struct {
		Brokers []struct {
			ID   int32  `json:"id"`
			Rack string `json:"rack"`
			Host string `json:"host"`
		} `json:"brokers"`
	}
	c.get(base+"/brokers", &bs)
	var hosts []string
	for _, b := range bs.Brokers {
		if b.Rack == "dc-c" && !slices.Contains(hosts, b.Host) {
			hosts = append(hosts, b.Host)
		}
	}
	slices.Sort(hosts)
	var first, second, others []int32
	for _, b := range bs.Brokers {
		switch {
		case b.Rack != "dc-c":
			others = append(others, b.ID)
		case slices.Contains(hosts[:len(hosts)/2], b.Host):
			first = append(first, b.ID)
		default:
			second = append(second, b.ID)
		}
	}
	plans := []struct {
		name string
		body action
	}{
		{"rebalance", action{"kind": "placement.rebalance"}},
		{"drain", action{"kind": "placement.drain", "broker": first[0]}},
		{"half rack", action{"kind": "placement.move", "from": first, "brokers": second}},
		{"whole rack", action{"kind": "placement.move", "from": slices.Concat(first, second), "brokers": others}},
		{"leaders", action{"kind": "placement.leaders"}},
	}
	for _, p := range plans {
		b := time.Now()
		status, body := c.do("POST", base+"/actions/plan", p.body)
		d := time.Since(b).Round(time.Millisecond)
		var plan struct {
			Blockers []actionNote `json:"blockers"`
			After    struct {
				Partitions int               `json:"partitions"`
				Seconds    int64             `json:"seconds"`
				Brokers    []json.RawMessage `json:"brokers"`
				Criteria   []struct {
					Name                     string
					Tolerance, Before, After float64
				} `json:"criteria"`
			} `json:"after"`
		}
		json.Unmarshal(body, &plan)
		t.Logf("%s plan %-10s %d in %s, %.1f KiB: %d partitions, %d brokers listed, %d s, criteria %+v, blockers %v",
			tag, p.name, status, d, float64(len(body))/1024, plan.After.Partitions, len(plan.After.Brokers), plan.After.Seconds, plan.After.Criteria, plan.Blockers)
	}
	now, peak = rss(pid)
	t.Logf("%s RSS after the previews %.0f MiB (peak %.0f)", tag, now, peak)

	tools := func(when string) {
		for _, call := range []struct {
			tool string
			args map[string]any
		}{
			{"list_brokers", map[string]any{}},
			{"list_brokers", map[string]any{"limit": 300}},
			{"list_brokers", map[string]any{"rack": "dc-c"}},
			{"cluster_status", map[string]any{}},
			{"broker_detail", map[string]any{"broker": first[0]}},
			{"what_if_lost", map[string]any{"scope": "rack", "name": "dc-a"}},
			{"what_if_lost", map[string]any{"scope": "machine", "name": machine}},
			{"what_if_lost", map[string]any{"scope": "broker", "name": fmt.Sprint(broker)}},
		} {
			text, isErr, d := mcpCall(t, s.addr, call.tool, call.args)
			t.Logf("%s %s mcp %s %v: error=%v in %s; %s", tag, when, call.tool, call.args, isErr, d, mcpReport(text))
		}
	}
	tools("healthy")

	// The cycles, sampled until the rack goes down.
	var topology, offsets []int64
	for simAt() < down-15*time.Second {
		time.Sleep(5 * time.Second)
		if c.get(base+"/summary", &sum) == 200 {
			topology = append(topology, sum.Collection.Topology)
			offsets = append(offsets, sum.Collection.Offsets)
		}
	}
	if len(topology) > 0 {
		t.Logf("%s cycles over %d samples: topology median %d ms worst %d ms; offsets median %d ms worst %d ms",
			tag, len(topology), median(topology), slices.Max(topology), median(offsets), slices.Max(offsets))
	} else {
		t.Logf("%s no time left to sample the cycles before the incident (at %s)", tag, simAt().Round(time.Second))
	}
	now, peak = rss(pid)
	t.Logf("%s RSS before the incident %.0f MiB (peak %.0f)", tag, now, peak)

	// Rack dc-c lost.
	type issues struct {
		Items []struct {
			ID, Kind string
			Total    int
			Focus    struct{ Brokers []int32 }
		}
	}
	for simAt() < down+75*time.Second {
		time.Sleep(time.Second)
	}
	readIssues := func(when string) {
		var is issues
		b := time.Now()
		status, body := c.do("GET", base+"/issues", nil)
		d := time.Since(b).Round(time.Millisecond)
		json.Unmarshal(body, &is)
		kinds := map[string]int{}
		focus := 0
		for _, it := range is.Items {
			kinds[it.Kind]++
			focus = max(focus, len(it.Focus.Brokers))
		}
		t.Logf("%s %s issues %d in %s, %.1f KiB: %d issues %v, widest focus %d brokers", tag, when, status, d, float64(len(body))/1024, len(is.Items), kinds, focus)
	}
	readIssues("rack lost")
	for _, r := range []string{"/map", "/summary", "/flow?view=physical"} {
		med, worst, size, status := timedGet(c, base+r)
		t.Logf("%s rack lost %-16s %3d median %6s worst %6s  %8.1f KiB", tag, r, status, med, worst, float64(size)/1024)
	}
	tools("rack lost")
	for simAt() < up-5*time.Second {
		time.Sleep(time.Second)
	}
	mu.Lock()
	t.Logf("%s alerts while the rack is lost: %+v", tag, hooks)
	mu.Unlock()

	// Back: the replicas catch up, out of the ISR a while.
	worst := 0
	for simAt() < up+90*time.Second {
		var is issues
		if c.get(base+"/issues", &is) == 200 {
			k := 0
			for _, it := range is.Items {
				if it.Kind == "replicas_out_of_isr" {
					k++
				}
			}
			if k > worst {
				worst = k
				readIssues("rack back")
			}
		}
		time.Sleep(3 * time.Second)
	}
	time.Sleep(40 * time.Second)
	mu.Lock()
	sizes := 0
	for _, h := range hooks {
		sizes = max(sizes, h.size)
	}
	t.Logf("%s alerts in all: %d, largest %d bytes: %+v", tag, len(hooks), sizes, hooks)
	mu.Unlock()
	now, peak = rss(pid)
	t.Logf("%s RSS at the end %.0f MiB (peak %.0f)", tag, now, peak)
}
