//go:build bench

package recette

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"

	_ "modernc.org/sqlite"
)

// The heavy pass (criterion 8 of the v9, recette/pass-heavy.sh): the bench brought to 100,000
// partitions, and on it what the collection costs and how it behaves.
//
//   - steady: capture and offsets cycles, CPU, memory and database of Koncierge with nothing else.
//   - topicsList: how long the list of the topics takes to answer (the first call after the start, then warm,
//     then while the memos of the series are read again, which they are every 30 minutes).
//   - commits: one group for 50 partitions committing all the time, Koncierge with and without
//     the stream of __consumer_offsets, same load.
//   - mute: a broker that stops answering (docker pause) in the middle of the cycles, the
//     RetryTimeout of 25 s and the step of 15 s against a real Kafka.
//
// Every result is a line "fact: ..." of the output. The end marks have their own test, without a
// Kafka (internal/collector, TestMarksWriteCost).

// heavyDuration and heavyInt read a duration and a count from the environment.
func heavyDuration(name string, def time.Duration) time.Duration {
	if d, err := time.ParseDuration(os.Getenv(name)); err == nil && d > 0 {
		return d
	}
	return def
}

func heavyInt(name string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil && n >= 0 {
		return n
	}
	return def
}

// ---- the host

// memInfo gives the memory of the machine in MiB: the total, and what a program can still take
// (the cache that can be dropped counts as free).
func memInfo() (total, avail int64) {
	b, _ := os.ReadFile("/proc/meminfo")
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		kb, _ := strconv.ParseInt(f[1], 10, 64)
		switch f[0] {
		case "MemTotal:":
			total = kb >> 10
		case "MemAvailable:":
			avail = kb >> 10
		}
	}
	return total, avail
}

// brokerContainers are the twelve brokers of the bench; KONCIERGE_HEAVY_BROKERS names others (a bench
// of three, to try the pass).
func brokerContainers() []string {
	if v := os.Getenv("KONCIERGE_HEAVY_BROKERS"); v != "" {
		return strings.Split(v, ",")
	}
	var names []string
	for _, h := range []string{"a", "b", "c"} {
		for i := 1; i <= 4; i++ {
			names = append(names, fmt.Sprintf("kafka-%s-%d", h, i))
		}
	}
	return names
}

// brokersUp gives the brokers whose container runs.
func brokersUp() (up []string, down []string) {
	out, _ := exec.Command("docker", "ps", "--format", "{{.Names}}").Output()
	running := map[string]bool{}
	for _, n := range strings.Fields(string(out)) {
		running[n] = true
	}
	for _, n := range brokerContainers() {
		if running[n] {
			up = append(up, n)
		} else {
			down = append(down, n)
		}
	}
	return up, down
}

// brokerMaps counts the memory maps of the broker JVM: Linux refuses a process more than
// vm.max_map_count of them, and each replica holds two (its two indexes).
func brokerMaps(container string) int {
	out, err := exec.Command("docker", "exec", container, "sh", "-c",
		`for p in /proc/[0-9]*; do case "$(readlink $p/exe 2>/dev/null)" in *java*) wc -l < $p/maps; break;; esac; done`).Output()
	if err != nil {
		return -1
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return n
}

// tierState is what a tier costs the machine.
type tierState struct {
	topics     int
	used, maps int64 // MiB of the machine in use, memory maps of a broker
}

// brokerStats is docker stats of some brokers, on one line.
func brokerStats(format string, names ...string) string {
	out, _ := exec.Command("docker", append([]string{"stats", "--no-stream", "--format", format}, names...)...).CombinedOutput()
	return strings.ReplaceAll(strings.TrimSpace(string(out)), "\n", "; ")
}

// heavyWatch says what the brokers take at this size, and whether they all live.
func heavyWatch(t *testing.T, topics int) tierState {
	t.Helper()
	total, avail := memInfo()
	up, down := brokersUp()
	all := brokerContainers()
	out := brokerStats("{{.Name}} {{.CPUPerc}} {{.MemUsage}}", all[0], all[len(all)/2], all[len(all)-1])
	st := tierState{topics: topics, used: total - avail, maps: int64(max(brokerMaps(all[0]), brokerMaps(all[len(all)-1])))}
	t.Logf("fact: %d partitions: %d of %d brokers run (down: %v); the machine uses %d MiB of %d (%d MiB can still be taken); memory maps of a broker %d; brokers: %s",
		topics*scalePartitions, len(up), len(all), down, st.used, total, avail, st.maps, out)
	return st
}

// heavyRoom says whether the next tier fits in the machine, from the cost of the last one
// (the cost of a topic is taken as constant): the memory that can still be taken, with a
// reserve, and the maps of a broker against the limit of the kernel.
func heavyRoom(t *testing.T, prev, cur tierState, next int) bool {
	t.Helper()
	if cur.topics <= prev.topics { // no earlier size to draw the cost from
		return true
	}
	_, avail := memInfo()
	perTopic := float64(cur.used-prev.used) / float64(cur.topics-prev.topics)
	need := perTopic * float64(next-cur.topics)
	mapsPerTopic := float64(cur.maps-prev.maps) / float64(cur.topics-prev.topics)
	maps := float64(cur.maps) + mapsPerTopic*float64(next-cur.topics)
	limit := 63_000.0
	if v, err := os.ReadFile("/proc/sys/vm/max_map_count"); err == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(string(v))); err == nil {
			limit = float64(n) - 2_500
		}
	}
	reserve := float64(heavyInt("KONCIERGE_HEAVY_RESERVE_MIB", 3_000))
	ok := need+reserve <= float64(avail) && maps <= limit
	t.Logf("fact: %d partitions would need about %.0f MiB more (%d MiB can still be taken, reserve %.0f) and %.0f memory maps in a broker (limit %.0f): %v",
		next*scalePartitions, need, avail, reserve, maps, limit, ok)
	return ok
}

// ---- Koncierge under measure

const clockTicks = 100 // getconf CLK_TCK

type procUsage struct {
	at  time.Time
	cpu time.Duration // user and system
	rss int64
}

func readProc(pid int) procUsage {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return procUsage{at: time.Now()}
	}
	s := string(b)
	f := strings.Fields(s[strings.LastIndexByte(s, ')')+2:])
	if len(f) < 22 {
		return procUsage{at: time.Now()}
	}
	ut, _ := strconv.ParseUint(f[11], 10, 64)
	st, _ := strconv.ParseUint(f[12], 10, 64)
	pages, _ := strconv.ParseInt(f[21], 10, 64)
	return procUsage{at: time.Now(), cpu: time.Duration(ut+st) * time.Second / clockTicks, rss: pages * int64(os.Getpagesize())}
}

// gcLive reads, in what a Go program traced with GODEBUG=gctrace=1 wrote after the offset from,
// the live heap after each collection (MB): the highest and the last.
var gcLive = regexp.MustCompile(`\d+->\d+->(\d+) MB`)

func heapAfterGC(logPath string, from int64) (peak, last int64, n int) {
	b, err := os.ReadFile(logPath)
	if err != nil || int64(len(b)) < from {
		return 0, 0, 0
	}
	for _, m := range gcLive.FindAllSubmatch(b[from:], -1) {
		v, _ := strconv.ParseInt(string(m[1]), 10, 64)
		peak, last, n = max(peak, v), v, n+1
	}
	return peak, last, n
}

func dirBytes(dir string) int64 {
	var size int64
	filepath.Walk(dir, func(_ string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			size += info.Size()
		}
		return nil
	})
	return size
}

// heavySummary is the part of the summary of a cluster that the pass reads.
type heavySummary struct {
	Counts struct {
		Partitions int `json:"partitions"`
		Topics     int `json:"topics"`
		Groups     int `json:"groups"`
	} `json:"counts"`
	Collection struct {
		LastTopologyAt int64    `json:"last_topology_at"`
		LastTopologyOK bool     `json:"last_topology_ok"`
		TopologyError  string   `json:"topology_error"`
		Topology       int64    `json:"topology_ms"`
		LastOffsetsAt  int64    `json:"last_offsets_at"`
		LastOffsetsOK  bool     `json:"last_offsets_ok"`
		OffsetsError   string   `json:"offsets_error"`
		Offsets        int64    `json:"offsets_ms"`
		PartialErrors  int      `json:"partial_errors"`
		OffsetsErrors  []string `json:"offsets_errors"`
		Persist        int64    `json:"persist_ms"`
		Paced          int64    `json:"paced_ms"`
		Stream         *struct {
			State             string `json:"state"`
			Error             string `json:"error"`
			Lag               int64  `json:"lag"`
			Records           uint64 `json:"records"`
			Commits           uint64 `json:"commits"`
			Groups            int    `json:"groups"`
			Partitions        int    `json:"partitions"`
			DroppedGroups     uint64 `json:"dropped_groups"`
			DroppedPartitions uint64 `json:"dropped_partitions"`
			DroppedRebalances uint64 `json:"dropped_rebalances"`
		} `json:"offset_stream"`
	} `json:"collection"`
}

// heavyRun is a Koncierge on the cluster, with its log in a file and its garbage collector traced.
type heavyRun struct {
	t       *testing.T
	s       *server
	c       *client
	logPath string
	began   time.Time
	pid     int
	stopped bool
}

// startHeavy runs Koncierge on the bench cluster with extra lines of cluster configuration.
func startHeavy(t *testing.T, extra string) *heavyRun {
	t.Helper()
	dir := t.TempDir()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	data := filepath.Join(dir, "data")
	cfg := fmt.Sprintf("server:\n  listen: %s\n  data_dir: %s\nauth:\n  mode: none\nclusters:\n%s%s", addr, filepath.ToSlash(data), benchCluster("banc"), extra)
	path := filepath.Join(dir, "koncierge.yaml")
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(dir, "koncierge.log")
	logFile, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "serve", "-config", path)
	cmd.Env = append(os.Environ(), "GODEBUG=gctrace=1")
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	s := &server{t: t, addr: addr, dataDir: data, path: path, cmd: cmd, log: &bytes.Buffer{}}
	r := &heavyRun{t: t, s: s, c: s.client(), logPath: logPath, began: time.Now(), pid: cmd.Process.Pid}
	t.Cleanup(func() {
		if !r.stopped {
			cmd.Process.Kill()
			cmd.Wait()
		}
		logFile.Close()
	})
	waitFor(t, "the server", time.Minute, func() bool {
		resp, err := http.Get("http://" + addr + "/healthz")
		if err != nil {
			return false
		}
		resp.Body.Close()
		return resp.StatusCode == 200
	})
	return r
}

// summary reads the summary of the cluster, and how long the answer took.
func (r *heavyRun) summary() (heavySummary, time.Duration, int) {
	var sum heavySummary
	b := time.Now()
	status := r.c.get("/api/v1/clusters/banc/summary", &sum)
	return sum, time.Since(b), status
}

// ready waits for the first reading of the cluster, and gives how long it took from the start.
func (r *heavyRun) ready(timeout time.Duration) time.Duration {
	r.t.Helper()
	waitFor(r.t, "the first reading", timeout, func() bool {
		sum, _, status := r.summary()
		return status == 200 && sum.Collection.LastOffsetsAt != 0
	})
	return time.Since(r.began).Round(time.Second)
}

// stop ends the server with SIGTERM, as an operator would: it flushes and writes the marks.
func (r *heavyRun) stop() time.Duration {
	r.t.Helper()
	b := time.Now()
	r.s.cmd.Process.Signal(syscall.SIGTERM)
	done := make(chan struct{})
	go func() { r.s.cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Minute):
		r.s.cmd.Process.Kill()
		<-done
		r.t.Errorf("the server did not stop in 10 minutes")
	}
	r.stopped = true
	return time.Since(b).Round(time.Millisecond)
}

// marksFile gives the size of the end marks, as the row in marks.db and as the files.
func (r *heavyRun) marksFile() (row, files int64) {
	var path string
	filepath.Walk(r.s.dataDir, func(p string, info os.FileInfo, err error) error {
		if err == nil && info.Name() == "marks.db" {
			path = p
		}
		return nil
	})
	if path == "" {
		return 0, 0
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if info, err := os.Stat(path + suffix); err == nil {
			files += info.Size()
		}
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return 0, files
	}
	defer db.Close()
	db.QueryRow(`SELECT length(data) FROM end_marks`).Scan(&row)
	return row, files
}

// cycles collects the cycles of the collection that a window sees, once each.
type cycles struct {
	topology, offsets          []int64 // ms
	topologyAt, offsetsAt      int64
	failedTopology, failedOffs int
	partial                    int   // the highest count of partial errors
	persistMax, pacedMax       int64 // the longest flush of the series, the longest wait added by the pace of the collection (ms)
	errs                       map[string]int
}

func (cy *cycles) see(sum heavySummary) (newTopology, newOffsets bool) {
	col := sum.Collection
	if cy.errs == nil {
		cy.errs = map[string]int{}
	}
	if col.LastTopologyAt != 0 && col.LastTopologyAt != cy.topologyAt {
		cy.topologyAt, newTopology = col.LastTopologyAt, true
		cy.topology = append(cy.topology, col.Topology)
		if !col.LastTopologyOK {
			cy.failedTopology++
		}
		if col.TopologyError != "" {
			cy.errs["topology: "+col.TopologyError]++
		}
	}
	if col.LastOffsetsAt != 0 && col.LastOffsetsAt != cy.offsetsAt {
		cy.offsetsAt, newOffsets = col.LastOffsetsAt, true
		cy.offsets = append(cy.offsets, col.Offsets)
		if !col.LastOffsetsOK {
			cy.failedOffs++
		}
		if col.OffsetsError != "" {
			cy.errs["offsets: "+col.OffsetsError]++
		}
		for _, e := range col.OffsetsErrors {
			cy.errs["offsets: "+e]++
		}
	}
	cy.partial = max(cy.partial, col.PartialErrors)
	cy.persistMax, cy.pacedMax = max(cy.persistMax, col.Persist), max(cy.pacedMax, col.Paced)
	return newTopology, newOffsets
}

func medianMs(v []int64) int64 {
	if len(v) == 0 {
		return -1
	}
	return median(v)
}

func maxMs(v []int64) int64 {
	if len(v) == 0 {
		return -1
	}
	return slices.Max(v)
}

// phase is what a window of measure gives.
type phase struct {
	wall        time.Duration
	cores       float64 // mean CPU of Koncierge, in cores
	rssPeak     int64
	rssLast     int64
	heapPeak    int64 // MB live after a collection
	heapLast    int64
	collections int
	cy          cycles
	apiMax      time.Duration
	disk        int64 // growth of the data directory
	commitsRate float64
	stream      string
	load        string // load average of the machine at the end (1, 5, 15 min)
}

// measure watches the server for d: a sample every 2 s of the summary and of the process.
func (r *heavyRun) measure(d time.Duration) phase {
	r.t.Helper()
	var p phase
	logSize := int64(0)
	if info, err := os.Stat(r.logPath); err == nil {
		logSize = info.Size()
	}
	disk0 := dirBytes(r.s.dataDir)
	u0 := readProc(r.pid)
	var firstCommits, lastCommits uint64
	var firstAt, lastAt time.Time
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		time.Sleep(2 * time.Second)
		sum, took, status := r.summary()
		p.apiMax = max(p.apiMax, took)
		if status == 200 {
			p.cy.see(sum)
			if st := sum.Collection.Stream; st != nil {
				if firstAt.IsZero() {
					firstCommits, firstAt = st.Commits, time.Now()
				}
				lastCommits, lastAt = st.Commits, time.Now()
				p.stream = fmt.Sprintf("%s, %d groups followed, %d offsets held, %d records and %d commits read, lag %d, dropped groups %d offsets %d rebalances %d, error %q",
					st.State, st.Groups, st.Partitions, st.Records, st.Commits, st.Lag, st.DroppedGroups, st.DroppedPartitions, st.DroppedRebalances, st.Error)
			}
		}
		p.rssPeak = max(p.rssPeak, readProc(r.pid).rss)
	}
	u1 := readProc(r.pid)
	p.wall = u1.at.Sub(u0.at)
	p.cores = float64(u1.cpu-u0.cpu) / float64(p.wall)
	p.rssLast = u1.rss
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		p.load = strings.Join(strings.Fields(string(b))[:3], " ")
	}
	p.heapPeak, p.heapLast, p.collections = heapAfterGC(r.logPath, logSize)
	p.disk = dirBytes(r.s.dataDir) - disk0
	if lastAt.After(firstAt) {
		p.commitsRate = float64(lastCommits-firstCommits) / lastAt.Sub(firstAt).Seconds()
	}
	return p
}

func (p phase) log(t *testing.T, name string) {
	t.Helper()
	perHour := float64(p.disk) / p.wall.Hours() / (1 << 20)
	t.Logf("fact: %s, over %s: Koncierge uses %.2f cores; resident memory %d MiB at most (%d at the end); heap live after a collection %d MB at most, %d MB at the end (%d collections); "+
		"topology captures %d, median %d ms, worst %d ms, failed %d; offsets cycles %d, median %d ms, worst %d ms, failed %d; partial errors %d; flush of the series %d ms at most; collection slowed by %d ms at most; the API answered in %s at most; the data directory grew %.1f MiB, %.0f MiB an hour; load average of the machine at the end %s",
		name, p.wall.Round(time.Second), p.cores, p.rssPeak>>20, p.rssLast>>20, p.heapPeak, p.heapLast, p.collections,
		len(p.cy.topology), medianMs(p.cy.topology), maxMs(p.cy.topology), p.cy.failedTopology,
		len(p.cy.offsets), medianMs(p.cy.offsets), maxMs(p.cy.offsets), p.cy.failedOffs, p.cy.partial, p.cy.persistMax, p.cy.pacedMax,
		p.apiMax.Round(time.Millisecond), float64(p.disk)/(1<<20), perHour, p.load)
	for e, n := range p.cy.errs {
		t.Logf("fact: %s: %d times: %.200s", name, n, e)
	}
	if p.stream != "" {
		t.Logf("fact: %s, the stream of __consumer_offsets: %s; %.0f commits a second read", name, p.stream, p.commitsRate)
	}
}

// ---- the loads

// commitLoad makes the groups commit all the time, as a fleet of consumers does: every group, its
// own period, the same fifty partitions each time (offsets of idle partitions, which a Java consumer
// writes again at each auto-commit).
type commitLoad struct {
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	cl       *kgo.Client
	requests atomic.Int64
	failed   atomic.Int64
	records  atomic.Int64
	mu       sync.Mutex
	errs     map[string]int
	once     sync.Once
}

// heavyGroup is the name of the group g (the groups scaleSize made).
func heavyGroup(g int) string { return fmt.Sprintf("scale-g%04d", g) }

// heavyGroupOffsets are the fifty partitions of the group g: twelve topics of four and the two first of one.
func heavyGroupOffsets(g, topics int) kadm.Offsets {
	var o kadm.Offsets
	for i := range 13 {
		n := int32(scalePartitions)
		if i == 12 {
			n = 2
		}
		for p := range n {
			o.Add(kadm.Offset{Topic: scaleTopic((g*7 + i) % topics), Partition: p, At: 0, LeaderEpoch: -1})
		}
	}
	return o
}

func (l *commitLoad) commit(ctx context.Context, adm *kadm.Client, group string, o kadm.Offsets) {
	res, err := adm.CommitOffsets(ctx, group, o)
	if err == nil {
		err = res.Error()
	}
	if ctx.Err() != nil {
		return
	}
	l.requests.Add(1)
	if err != nil {
		l.failed.Add(1)
		l.mu.Lock()
		l.errs[err.Error()]++
		l.mu.Unlock()
		return
	}
	l.records.Add(50)
}

// startCommitLoad primes every group once, then lets it commit every period, from its own moment.
func startCommitLoad(t *testing.T, groups, topics int, every time.Duration) *commitLoad {
	t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(strings.Split(bootstrap, ",")...), kgo.ClientID("kc-heavy-commits"))
	if err != nil {
		t.Fatal(err)
	}
	adm := kadm.NewClient(cl)
	ctx, cancel := context.WithCancel(context.Background())
	l := &commitLoad{cancel: cancel, cl: cl, errs: map[string]int{}}
	offsets := make([]kadm.Offsets, groups)
	for g := range groups {
		offsets[g] = heavyGroupOffsets(g, topics)
	}
	var prime sync.WaitGroup
	gate := make(chan struct{}, 64)
	for g := range groups {
		prime.Add(1)
		go func() {
			defer prime.Done()
			gate <- struct{}{}
			defer func() { <-gate }()
			l.commit(ctx, adm, heavyGroup(g), offsets[g])
		}()
	}
	prime.Wait()
	if f := l.failed.Load(); f > 0 {
		t.Logf("fact: %d of %d first commits refused: %v", f, l.requests.Load(), l.errs)
	}
	for g := range groups {
		l.wg.Add(1)
		go func() {
			defer l.wg.Done()
			select {
			case <-ctx.Done():
				return
			case <-time.After(rand.N(every)):
			}
			tick := time.NewTicker(every)
			defer tick.Stop()
			for {
				l.commit(ctx, adm, heavyGroup(g), offsets[g])
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
				}
			}
		}()
	}
	t.Cleanup(l.stop)
	return l
}

func (l *commitLoad) stop() {
	l.once.Do(func() {
		l.cancel()
		l.wg.Wait()
		l.cl.Close()
	})
}

// produceLoad writes a record to each partition in turn, rate records a second, so that the
// ends of the partitions move: the marks of the delays and the series are those of a cluster that works.
type produceLoad struct {
	cancel context.CancelFunc
	wg     sync.WaitGroup
	cl     *kgo.Client
	sent   atomic.Int64
	failed atomic.Int64
}

func startProduceLoad(t *testing.T, topics, rate int) *produceLoad {
	t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(strings.Split(bootstrap, ",")...), kgo.ClientID("kc-heavy-producer"),
		kgo.RecordPartitioner(kgo.ManualPartitioner()), kgo.RequiredAcks(kgo.LeaderAck()), kgo.DisableIdempotentWrite(),
		kgo.ProducerLinger(500*time.Millisecond), kgo.MaxBufferedRecords(50_000), kgo.RecordDeliveryTimeout(30*time.Second),
		kgo.MetadataMaxAge(10*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &produceLoad{cancel: cancel, cl: cl}
	value := []byte(`{"heavy":true}`)
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		next := 0
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			for range rate {
				i := next % (topics * scalePartitions)
				next++
				cl.TryProduce(ctx, &kgo.Record{Topic: scaleTopic(i / scalePartitions), Partition: int32(i % scalePartitions), Value: value}, func(_ *kgo.Record, err error) {
					if err != nil {
						p.failed.Add(1)
					} else {
						p.sent.Add(1)
					}
				})
			}
		}
	}()
	t.Cleanup(p.stop)
	return p
}

func (p *produceLoad) stop() {
	p.cancel()
	p.wg.Wait()
	p.cl.Close()
}

// ---- the pass

// TestRealHeavy brings the bench to its highest size, tier by tier (the measures of TestRealScale at
// each), then measures what Koncierge costs there. Everything it creates is deleted at the end.
// recette/pass-heavy.sh gives the night run, and the settings of the brokers.
func TestRealHeavy(t *testing.T) {
	if os.Getenv("KONCIERGE_HEAVY") == "" {
		t.Skip("KONCIERGE_HEAVY not set")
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

	var tiers []int
	for _, s := range strings.Split(env("KONCIERGE_HEAVY_TOPICS", "6250,12500,25000"), ",") {
		n, err := strconv.Atoi(s)
		if err != nil {
			t.Fatal(err)
		}
		tiers = append(tiers, n)
	}
	t0 := time.Now()
	empty := heavyWatch(t, 0)
	made, groups, reached := 0, 0, 0
	prev, cur := tierState{}, empty
	for _, topics := range tiers {
		if !heavyRoom(t, prev, cur, topics) {
			t.Logf("fact: the tier of %d partitions is not made: the machine has no room for it, the ceiling of this workstation is %d partitions", topics*scalePartitions, reached*scalePartitions)
			break
		}
		ok := t.Run(fmt.Sprint(topics*scalePartitions), func(t *testing.T) {
			scaleSize(t, ctx, adm, calls, topics, &made, &groups)
		})
		prev, cur = cur, heavyWatch(t, topics)
		if _, down := brokersUp(); len(down) > 0 {
			t.Errorf("fact: brokers are down after %d partitions: %v. The pass stops here", topics*scalePartitions, down)
			return
		}
		if made < topics || groups < topics*scalePartitions/50 {
			t.Logf("fact: the tier of %d partitions holds %d topics and %d groups only (subtest ok: %v)", topics*scalePartitions, made, groups, ok)
		}
		reached = made
	}
	if reached == 0 {
		t.Fatal("no tier reached")
	}
	t.Logf("fact: tiers done in %s, the phases follow at %d partitions and %d groups", time.Since(t0).Round(time.Minute), reached*scalePartitions, groups)
	heavyPhases(t, ctx, adm, reached, groups)
}

// heavyPhases measures Koncierge on a cluster of topics topics (of scalePartitions partitions) and groups groups:
// the cluster settles first, then a record is written to each partition in turn all along.
func heavyPhases(t *testing.T, ctx context.Context, adm *kadm.Client, topics, groups int) {
	heavySettle(t, ctx, adm, heavyDuration("KONCIERGE_HEAVY_SETTLE", 45*time.Minute))
	rate := heavyInt("KONCIERGE_HEAVY_PRODUCE_RATE", 1000)
	if rate > 0 {
		pl := startProduceLoad(t, topics, rate)
		t.Logf("fact: a record is written to each of the %d partitions in turn, %d a second (one every %s on each partition)", topics*scalePartitions, rate, (time.Duration(topics*scalePartitions/rate) * time.Second).Round(time.Second))
		t.Cleanup(func() { t.Logf("fact: producer: %d records written, %d failed", pl.sent.Load(), pl.failed.Load()) })
	}
	warm, window := heavyDuration("KONCIERGE_HEAVY_WARM", 2*time.Minute), heavyDuration("KONCIERGE_HEAVY_MEASURE", 6*time.Minute)

	t.Run("steady", func(t *testing.T) { heavySteady(t, warm, 2*window) })
	t.Run("topicsList", func(t *testing.T) {
		heavyTopicsList(t, warm, heavyDuration("KONCIERGE_HEAVY_TOPICS_WINDOW", 40*time.Minute))
	})
	t.Run("commits", func(t *testing.T) { heavyCommits(t, topics, groups, warm, window) })
	t.Run("mute", func(t *testing.T) { heavyMute(t, warm) })
}

// brokersCPU is what the brokers use together, in percent of a CPU (docker stats).
func brokersCPU() float64 {
	out, _ := exec.Command("docker", append([]string{"stats", "--no-stream", "--format", "{{.CPUPerc}}"}, brokerContainers()...)...).Output()
	var sum float64
	for _, f := range strings.Fields(string(out)) {
		v, _ := strconv.ParseFloat(strings.TrimSuffix(f, "%"), 64)
		sum += v
	}
	return sum
}

// heavyUnderReplicated counts the partitions whose in-sync replicas are fewer than their replicas.
func heavyUnderReplicated(ctx context.Context, adm *kadm.Client) (under, partitions int, err error) {
	md, err := adm.Metadata(ctx)
	if err != nil {
		return 0, 0, err
	}
	for _, td := range md.Topics {
		for _, pd := range td.Partitions {
			partitions++
			if len(pd.ISR) < len(pd.Replicas) {
				under++
			}
		}
	}
	return under, partitions, nil
}

// heavySettle waits for the cluster to be at rest: no partition under-replicated and the brokers hardly
// busy, three times in a row. Right after a creation the brokers work for a long time (20 to 25 minutes
// at 80,000 partitions), and what is measured then is the brokers catching up.
func heavySettle(t *testing.T, ctx context.Context, adm *kadm.Client, limit time.Duration) {
	t.Helper()
	began := time.Now()
	calm := 0
	// The brokers of the bench have one CPU each: past some size they never fall below the limit, KONCIERGE_HEAVY_SETTLE_CPU=0 drops it.
	cpuLimit := float64(heavyInt("KONCIERGE_HEAVY_SETTLE_CPU", 350))
	var under, parts int
	var cpu float64
	for time.Since(began) < limit {
		var err error
		under, parts, err = heavyUnderReplicated(ctx, adm)
		cpu = brokersCPU()
		if err == nil && under == 0 && (cpuLimit == 0 || cpu < cpuLimit) {
			if calm++; calm == 3 {
				t.Logf("fact: the cluster settled %s after the end of the creation: no partition under-replicated of %d, the brokers use %.0f%% of a CPU together", time.Since(began).Round(time.Second), parts, cpu)
				return
			}
		} else {
			calm = 0
		}
		time.Sleep(30 * time.Second)
	}
	t.Logf("fact: the cluster had not settled after %s: %d partitions of %d under-replicated, the brokers use %.0f%% of a CPU together. The measures that follow are those of brokers that are still catching up", limit, under, parts, cpu)
}

// heavyCreate creates topics with the replication factor rf, again after a refusal (scaleCreate in factor 3 only).
func heavyCreate(t *testing.T, ctx context.Context, adm *kadm.Client, rf int, names []string) error {
	var err error
	for range 5 {
		var res kadm.CreateTopicResponses
		if res, err = adm.CreateTopics(ctx, scalePartitions, int16(rf), nil, names...); err == nil {
			for _, r := range res.Sorted() {
				if r.Err != nil && !strings.Contains(r.Err.Error(), "TOPIC_ALREADY_EXISTS") {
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

// TestRealHeavyPhases is the phases of TestRealHeavy alone, on the cluster as it is (topics of
// KONCIERGE_HEAVY_PHASE_TOPICS, groups scale-g0000 and on, left by a pass stopped before them), or, with
// KONCIERGE_HEAVY_RF, on topics it makes in that replication factor: 100,000 partitions in factor 1 fit in
// the memory of a workstation that does not hold them in factor 3.
func TestRealHeavyPhases(t *testing.T) {
	if os.Getenv("KONCIERGE_HEAVY_PHASES") == "" {
		t.Skip("KONCIERGE_HEAVY_PHASES not set")
	}
	ctx := context.Background()
	cl, err := kgo.NewClient(kgo.SeedBrokers(strings.Split(bootstrap, ",")...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	adm := kadm.NewClient(cl)
	topics := heavyInt("KONCIERGE_HEAVY_PHASE_TOPICS", 12500)
	groups := heavyInt("KONCIERGE_HEAVY_PHASE_GROUPS", topics*scalePartitions/50)
	rf := heavyInt("KONCIERGE_HEAVY_RF", 0)
	if rf > 0 {
		scaleClean(t, adm)
		t.Cleanup(func() { scaleClean(t, adm) })
		begin := time.Now()
		names := make([]string, 0, topics)
		for i := range topics {
			names = append(names, scaleTopic(i))
		}
		for part := range slices.Chunk(names, 100) {
			if err := heavyCreate(t, ctx, adm, rf, part); err != nil {
				t.Fatal(err)
			}
		}
		t.Logf("fact: %d topics of %d partitions made in replication factor %d in %s", topics, scalePartitions, rf, time.Since(begin).Round(time.Second))
		made := 0
		var mu sync.Mutex
		var wg sync.WaitGroup
		gate := make(chan struct{}, 8)
		for g := range groups {
			wg.Add(1)
			go func() {
				defer wg.Done()
				gate <- struct{}{}
				defer func() { <-gate }()
				if err := scaleCommits(t, ctx, adm, heavyGroup(g), g*7, topics); err != nil {
					t.Logf("group %d: %v", g, err)
					return
				}
				mu.Lock()
				made++
				mu.Unlock()
			}()
		}
		wg.Wait()
		t.Logf("fact: %d of %d groups made in %s", made, groups, time.Since(begin).Round(time.Second))
		groups = made
	}
	t.Logf("fact: phases on %d partitions (%d topics, replication factor %d), %d groups", topics*scalePartitions, topics, map[bool]int{true: rf, false: 3}[rf > 0], groups)
	heavyWatch(t, topics)
	heavyPhases(t, ctx, adm, topics, groups)
}

// heavySteady is Koncierge by itself on the cluster: what it costs when nothing else asks, and what a clean stop writes.
func heavySteady(t *testing.T, warm, window time.Duration) {
	r := startHeavy(t, "")
	first := r.ready(10 * time.Minute)
	sum, _, _ := r.summary()
	t.Logf("fact: steady: the first reading of %d partitions, %d topics and %d groups came %s after the start", sum.Counts.Partitions, sum.Counts.Topics, sum.Counts.Groups, first)
	time.Sleep(warm)
	p := r.measure(window)
	p.log(t, "steady")
	took := r.stop()
	row, files := r.marksFile()
	t.Logf("fact: steady: the clean stop took %s (it flushes the series and writes the marks); marks.db holds %.1f MiB of marks (%.1f MiB with its journal); the data directory is %.0f MiB",
		took, float64(row)/(1<<20), float64(files)/(1<<20), float64(dirBytes(r.s.dataDir))/(1<<20))
}

// heavyTopicsList times GET /topics (500 rows, as the screen asks) on the cluster at the size reached, the
// producer load on: the first call after the start of Koncierge (the first reading is there, the series that the
// list reads may be still under warming), then warm, then for window more: the memos of the series (purge rates,
// rates of the silent topics) are kept 30 minutes and read again at the first call after, so a window past 30
// minutes holds one rereading. Only a status other than 200 fails: the times are facts. The store is that of a
// Koncierge started for this phase, a few minutes of series, not the 7 days that production holds: the rereading
// of a real week costs more than what is read here (the figures of the register, 7 to 8 s, are those of a test
// on a seeded week).
func heavyTopicsList(t *testing.T, warm, window time.Duration) {
	r := startHeavy(t, "")
	ready := r.ready(10 * time.Minute)
	sum, _, _ := r.summary()
	parts, topics := sum.Counts.Partitions, sum.Counts.Topics
	const path = "/api/v1/clusters/banc/topics?limit=500"
	call := func() (time.Duration, int) {
		var l struct {
			Total int `json:"total"`
		}
		b := time.Now()
		status := r.c.get(path, &l)
		took := time.Since(b)
		if status != 200 {
			t.Errorf("GET %s: status %d after %s", path, status, took)
		}
		return took, l.Total
	}
	first, total := call()
	t.Logf("fact: topicsList: %d topics and %d partitions: the first call after the start (the first reading came %s after it) took %s; the list holds %d topics", topics, parts, ready, first.Round(time.Millisecond), total)

	time.Sleep(warm)
	var hot []time.Duration
	for range 10 {
		d, _ := call()
		hot = append(hot, d)
		time.Sleep(time.Second)
	}
	hotMedian := median(hot)
	t.Logf("fact: topicsList: %d topics and %d partitions: warm, %d calls: median %s, worst %s", topics, parts, len(hot), hotMedian.Round(time.Millisecond), slices.Max(hot).Round(time.Millisecond))

	// The window: a call every 5 s. The memos were made at the first reading, a few minutes before the first call
	// of the window, so the rereading falls about 30 minutes after the start; calls that take over three times the
	// warm median (and 500 ms) are the rereading or a reading of the topology, and are logged with their date.
	begin := time.Now()
	var worst, afterMemo time.Duration
	var slow, calls int
	for time.Since(begin) < window {
		d, _ := call()
		calls++
		at := time.Since(r.began).Round(time.Second)
		worst = max(worst, d)
		if at >= 30*time.Minute {
			afterMemo = max(afterMemo, d)
		}
		if d > 3*hotMedian && d > 500*time.Millisecond {
			slow++
			t.Logf("fact: topicsList: a slow call %s after the start: %s", at, d.Round(time.Millisecond))
		}
		time.Sleep(5 * time.Second)
	}
	t.Logf("fact: topicsList: %d topics and %d partitions: over %s, %d calls: worst %s; %d slow; worst after the 30th minute (the memos of the series read again) %s",
		topics, parts, window.Round(time.Second), calls, worst.Round(time.Millisecond), slow, afterMemo.Round(time.Millisecond))
	r.stop()
}

// heavyCommits gives the groups a commit load and reads the cost of the stream of __consumer_offsets:
// the same load without it, then with it. Two rhythms: a group commits every 30 s (Kafka Streams and
// most applications), every 5 s (the auto-commit of a Java consumer, which is its default).
func heavyCommits(t *testing.T, topics, groups int, warm, window time.Duration) {
	for _, every := range []time.Duration{30 * time.Second, 5 * time.Second} {
		for _, stream := range []bool{false, true} {
			name := fmt.Sprintf("commits every %s, stream %v", every, map[bool]string{false: "off", true: "on"}[stream])
			t.Run(name, func(t *testing.T) {
				load := startCommitLoad(t, groups, topics, every)
				extra := "    collect: {consumer_offsets: false}\n"
				if stream {
					extra = "    collect: {consumer_offsets: true}\n"
				}
				r := startHeavy(t, extra)
				r.ready(10 * time.Minute)
				time.Sleep(warm)
				rec0, at0 := load.records.Load(), time.Now()
				p := r.measure(window)
				sent := float64(load.records.Load()-rec0) / time.Since(at0).Seconds()
				p.log(t, name)
				all := brokerContainers()
				t.Logf("fact: %s: brokers: %s", name, brokerStats("{{.Name}} {{.CPUPerc}}", all[0], all[len(all)/2], all[len(all)-1]))
				r.stop()
				load.stop()
				t.Logf("fact: %s: the groups wrote %.0f commits a second (%d groups of 50 partitions), %d requests, %d refused %v", name, sent, groups, load.requests.Load(), load.failed.Load(), load.errs)
			})
		}
	}
}

// heavyMute makes a broker mute with docker pause (its container stops answering, its connections
// stay open: what a broker in a long pause, or a firewall that drops, looks like) in the middle of
// the cycles of a cluster at its highest size. The session timeout of the bench is long, so that
// Kafka does not remove the broker from the cluster: it stays in the metadata, and every request
// that goes to it waits for an answer that does not come.
func heavyMute(t *testing.T, warm time.Duration) {
	victim := env("KONCIERGE_HEAVY_VICTIM", "kafka-b-3") // the broker 7: no controller, leader of its share of the partitions
	muteFor := heavyDuration("KONCIERGE_HEAVY_MUTE", 12*time.Minute)
	r := startHeavy(t, "")
	r.ready(10 * time.Minute)
	time.Sleep(warm)
	t.Cleanup(func() { exec.Command("docker", "unpause", victim).Run() })

	var cy cycles
	var apiMax time.Duration
	var states = map[string]int{}
	var lagMax int64
	line := func(since time.Time, label string) {
		sum, took, status := r.summary()
		apiMax = max(apiMax, took)
		if status != 200 {
			t.Logf("timeline %s: the summary answers %d", label, status)
			return
		}
		nt, no := cy.see(sum)
		col := sum.Collection
		if st := col.Stream; st != nil {
			states[st.State]++
			lagMax = max(lagMax, st.Lag)
		}
		if nt {
			t.Logf("timeline %s +%s: topology capture %d ms, ok %v, partial errors %d, %.160s", label, time.Since(since).Round(time.Second), col.Topology, col.LastTopologyOK, col.PartialErrors, col.TopologyError)
		}
		if no {
			t.Logf("timeline %s +%s: offsets cycle %d ms, ok %v, paced %d ms, %d errors: %.200v", label, time.Since(since).Round(time.Second), col.Offsets, col.LastOffsetsOK, col.Paced, len(col.OffsetsErrors), col.OffsetsErrors)
		}
	}
	watch := func(d time.Duration, since time.Time, label string) {
		for end := time.Now().Add(d); time.Now().Before(end); {
			line(since, label)
			time.Sleep(time.Second)
		}
	}
	begin := time.Now()
	watch(heavyDuration("KONCIERGE_HEAVY_BEFORE", 3*time.Minute), begin, "before")
	t.Logf("fact: mute: before the pause, topology captures %d, median %d ms, worst %d ms; offsets cycles %d, median %d ms, worst %d ms; the API answered in %s at most",
		len(cy.topology), medianMs(cy.topology), maxMs(cy.topology), len(cy.offsets), medianMs(cy.offsets), maxMs(cy.offsets), apiMax.Round(time.Millisecond))

	before := cy
	cy, apiMax, states, lagMax = cycles{topologyAt: before.topologyAt, offsetsAt: before.offsetsAt}, 0, map[string]int{}, 0
	if out, err := exec.Command("docker", "pause", victim).CombinedOutput(); err != nil {
		t.Fatalf("docker pause: %v\n%s", err, out)
	}
	paused := time.Now()
	watch(muteFor, paused, "mute")
	t.Logf("fact: mute: %s paused for %s: topology captures %d, durations %v ms, failed %d; offsets cycles %d, durations %v ms, failed %d; partial errors at most %d; the API answered in %s at most; the stream: %v, lag at most %d",
		victim, muteFor, len(cy.topology), cy.topology, cy.failedTopology, len(cy.offsets), cy.offsets, cy.failedOffs, cy.partial, apiMax.Round(time.Millisecond), states, lagMax)
	for e, n := range cy.errs {
		t.Logf("fact: mute: %d times: %.220s", n, e)
	}
	under := cy
	if out, err := exec.Command("docker", "unpause", victim).CombinedOutput(); err != nil {
		t.Fatalf("docker unpause: %v\n%s", err, out)
	}
	unpaused := time.Now()
	cy, apiMax, states, lagMax = cycles{topologyAt: under.topologyAt, offsetsAt: under.offsetsAt}, 0, map[string]int{}, 0
	watch(heavyDuration("KONCIERGE_HEAVY_AFTER", 8*time.Minute), unpaused, "after")
	t.Logf("fact: mute: after the pause, topology captures %d, durations %v ms; offsets cycles %d, durations %v ms; the stream: %v", len(cy.topology), cy.topology, len(cy.offsets), cy.offsets, states)
	if len(under.topology) == 0 {
		t.Errorf("no topology capture ended during the pause")
	}
	if len(under.offsets) == 0 {
		t.Errorf("no offsets cycle ended during the pause")
	}
	r.stop()
}
