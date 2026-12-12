//go:build bench

package recette

import (
	"bytes"
	"cmp"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// The v18, C4: the backup of a large base, tried (recette/pass-backup.sh), criterion 10 of the frame. The base is the
// history that the load pass wrote (recette/pass-storage.sh: KONCIERGE_PASS_DIR/data, the cluster "large", the preset
// "pessimistic": the same identifier and the same preset, or the check of the identifier of the cluster would raise
// cluster_changed). The test judges what Koncierge does; each verdict is a line "verdict <name>: ok|FAILED|not judged -
// ..." of KONCIERGE_PASS_DIR/backup.out, and a check that could not be made says "not judged" and fails the pass.
//
//  1. A first server starts on the base and collects; three past dates are chosen in the span of the history (near
//     its start, the middle, near its end but before the start of this server) and a set of routes that read the
//     history (the cluster, the brokers, the topics and the groups at a date, three curves, the time band, the
//     events) is read at each: the reference.
//  2. While the server runs, "koncierge backup" copies the base into KONCIERGE_PASS_DIR/backup. The time of the
//     copy, the size of the source and of the copy, and the swelling of the -wal files (the largest total seen by a
//     poll every 100 ms during the copy, against the total before) are the "measure" lines.
//     verdict copy: the command succeeded, said "integrity verified", and wrote files.
//     verdict collecting: the collection went on (a reading newer than the end of the copy, both read well).
//     verdict no_gap: no collection_gap in the journal and no problem collection_gap born from the start of the copy.
//  3. The first server is stopped, a second starts on the copy (the base is replaced by the copy, as the restoration
//     says) and the routes are read again at the same three dates.
//     verdict restart: the second server answers and raises no cluster_changed.
//     verdict date_start, date_middle, date_late: every answer equal to the reference, the JSON exactly (numbers as
//     written, the order of the keys left aside). The only field left out is "collection" of the summary, the health
//     of the collector of the process (the last cycle, its duration, its errors), which says how this process is
//     doing now and not what the history held. If the first server still gives the reference when the copy is done
//     and the copy differs, the retention has pruned meanwhile and the date is "not judged".
//
// It runs only with KONCIERGE_BACKUP set. The second server writes into the copy (its readings, its own start),
// so that the folder is no longer the copy of the instant.

const bkCluster = "large"

// bkPreset is the preset of the simulator the two servers run: the one of the load pass that left the history
// (pessimistic, or pessimistic10 for a pass played at a tenth of the size, KONCIERGE_BACKUP_PRESET).
var bkPreset = cmp.Or(os.Getenv("KONCIERGE_BACKUP_PRESET"), "pessimistic")

// bkVerdicts are the verdicts of the pass, in order: one that is not written says "not judged".
var bkVerdicts = []string{"copy", "collecting", "no_gap", "restart", "date_start", "date_middle", "date_late"}

// bkReport is backup.out: every line goes to the file and to the log of the test.
type bkReport struct {
	t       *testing.T
	f       *os.File
	judged  map[string]bool
	failing int
}

func (r *bkReport) line(format string, args ...any) {
	r.t.Helper()
	s := fmt.Sprintf(format, args...)
	r.t.Log(s)
	fmt.Fprintln(r.f, s)
	r.f.Sync()
}

// verdict writes one verdict: state is "ok", "FAILED" or "not judged".
func (r *bkReport) verdict(name, state, format string, args ...any) {
	r.t.Helper()
	r.judged[name] = true
	if state != "ok" {
		r.failing++
	}
	r.line("verdict %s: %s - %s", name, state, fmt.Sprintf(format, args...))
}

// bkServer is a koncierge serve in a process of its own.
type bkServer struct {
	t    *testing.T
	cmd  *exec.Cmd
	base string
	done chan struct{}
	pid  string
	once sync.Once
}

// bkStart writes the configuration of the cluster on dataDir and starts the server on a free port. It returns once
// the summary of the cluster answers (a large cluster takes a while to give its first reading: wait).
func bkStart(t *testing.T, pass, dataDir, name string, wait time.Duration) *bkServer {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	cfg := filepath.Join(pass, "backup-"+name+".yaml")
	yaml := fmt.Sprintf("server:\n  listen: %s\n  data_dir: %s\nauth:\n  mode: none\nclusters:\n  - {id: %s, name: Large, sim: %s}\n", addr, dataDir, bkCluster, bkPreset)
	if err := os.WriteFile(cfg, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	logf, err := os.Create(filepath.Join(pass, "backup-"+name+".log"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "serve", "-config", cfg)
	cmd.Stdout, cmd.Stderr = logf, logf
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	s := &bkServer{t: t, cmd: cmd, base: "http://" + addr, done: make(chan struct{}), pid: filepath.Join(pass, "backup.pid")}
	os.WriteFile(s.pid, []byte(strconv.Itoa(cmd.Process.Pid)), 0o644) // the script kills it if the test dies
	go func() { cmd.Wait(); logf.Close(); close(s.done) }()
	t.Cleanup(func() { s.stop(3 * time.Minute) })
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		select {
		case <-s.done:
			t.Fatalf("the server %s stopped on its own: see backup-%s.log", name, name)
		default:
		}
		if st, _ := bkGet(s.base, "/api/v1/clusters/"+bkCluster+"/summary"); st == 200 {
			return s
		}
		time.Sleep(time.Second)
	}
	t.Fatalf("the server %s gave no summary within %s: see backup-%s.log", name, wait, name)
	return nil
}

// stop asks for a clean stop (SIGTERM) and kills after the delay. It returns whether the stop was clean.
func (s *bkServer) stop(grace time.Duration) (clean bool) {
	s.once.Do(func() {
		s.cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-s.done:
			clean = s.cmd.ProcessState != nil && s.cmd.ProcessState.Success()
		case <-time.After(grace):
			s.cmd.Process.Kill()
			<-s.done
		}
		os.Remove(s.pid)
	})
	return clean
}

var bkHTTP = &http.Client{Timeout: 10 * time.Minute}

func bkGet(base, path string) (int, []byte) {
	resp, err := bkHTTP.Get(base + path)
	if err != nil {
		return 0, []byte(err.Error())
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

// bkCanon is the JSON of a body with the numbers as written and the keys in order; drop names the fields of the
// first level to leave out.
func bkCanon(raw []byte, drop ...string) string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return string(raw)
	}
	if m, ok := v.(map[string]any); ok {
		for _, k := range drop {
			delete(m, k)
		}
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// bkSizes is the bytes of the databases of a data directory and of their -wal files, with the largest -wal.
func bkSizes(dir string) (db, wal int64, biggestWal string, most int64) {
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		switch {
		case strings.HasSuffix(p, ".db"):
			db += info.Size()
		case strings.HasSuffix(p, ".db-wal"):
			wal += info.Size()
			if info.Size() > most {
				most, biggestWal = info.Size(), strings.TrimPrefix(p, dir+"/")
			}
		}
		return nil
	})
	return
}

func bkTreeSize(dir string) (n int64, files int) {
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				n += info.Size()
				files++
			}
		}
		return nil
	})
	return
}

// bkBucket is a slot of the time band.
type bkBucket struct {
	From      int64 `json:"from"`
	To        int64 `json:"to"`
	Unknown   bool  `json:"unknown"`
	NoHistory bool  `json:"no_history"`
}

// bkDates picks three past dates (ms) in the span of the history: 5 minutes after its first slot, the middle, and
// 10 minutes before the last slot that holds a reading before the start of this server.
func bkDates(base string, now, started time.Time) ([]int64, error) {
	path := fmt.Sprintf("/api/v1/clusters/%s/timeline?from=%d&to=%d&buckets=2000", bkCluster, now.Add(-30*24*time.Hour).UnixMilli(), now.UnixMilli())
	st, b := bkGet(base, path)
	if st != 200 {
		return nil, fmt.Errorf("timeline answered %d: %.200s", st, b)
	}
	var out struct {
		Items []bkBucket `json:"items"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	first, last := int64(0), int64(0)
	for _, it := range out.Items {
		if it.NoHistory || it.To > started.UnixMilli() {
			continue
		}
		if first == 0 {
			first = it.To
		}
		if !it.Unknown {
			last = it.From
		}
	}
	if first == 0 || last == 0 {
		return nil, fmt.Errorf("no slot of the time band holds a reading before the start of the server")
	}
	begin, end := first+5*60_000, last-10*60_000
	if end-begin < 60*60_000 {
		return nil, fmt.Errorf("the history is too short to take three dates: %s to %s", time.UnixMilli(begin).UTC().Format(time.RFC3339), time.UnixMilli(end).UTC().Format(time.RFC3339))
	}
	return []int64{begin, begin + (end-begin)/2, end}, nil
}

// bkKeys are what the curves are asked for: a topic, a group and a broker of the cluster.
type bkKeys struct{ topic, group, broker string }

func bkFindKeys(base string, at int64) (bkKeys, error) {
	var k bkKeys
	p := fmt.Sprintf("/api/v1/clusters/%s/", bkCluster)
	var topics, groups struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	var brokers struct {
		Racks []struct {
			Machines []struct {
				Brokers []struct {
					ID int `json:"id"`
				} `json:"brokers"`
			} `json:"machines"`
		} `json:"racks"`
	}
	for _, c := range []struct {
		path string
		into any
	}{
		{"topics?sort=partitions&desc=true&limit=1&at=%d", &topics},
		{"groups?sort=lag&desc=true&limit=1&at=%d", &groups},
		{"brokers?at=%d", &brokers},
	} {
		st, b := bkGet(base, p+fmt.Sprintf(c.path, at))
		if st != 200 || json.Unmarshal(b, c.into) != nil {
			return k, fmt.Errorf("%s answered %d: %.200s", c.path, st, b)
		}
	}
	if len(topics.Items) == 0 || len(groups.Items) == 0 || len(brokers.Racks) == 0 || len(brokers.Racks[0].Machines) == 0 || len(brokers.Racks[0].Machines[0].Brokers) == 0 {
		return k, fmt.Errorf("the cluster at the middle date holds no topic, group or broker")
	}
	k.topic, k.group, k.broker = topics.Items[0].Name, groups.Items[0].Name, strconv.Itoa(brokers.Racks[0].Machines[0].Brokers[0].ID)
	return k, nil
}

// bkProbe is a route that reads the history, asked at one date.
type bkProbe struct {
	name string
	path string
	drop []string // the fields of the first level left out of the comparison
}

func bkProbes(at int64, k bkKeys) []bkProbe {
	p := fmt.Sprintf("/api/v1/clusters/%s/", bkCluster)
	win := fmt.Sprintf("from=%d&to=%d", at-2*3600_000, at)
	curve := func(kind, key string) string {
		return fmt.Sprintf("%scurve?kind=%s&key=%s&%s&at=%d", p, kind, key, win, at)
	}
	return []bkProbe{
		// "collection" is the health of the collector of this process, not a fact of the history.
		{"summary", fmt.Sprintf("%ssummary?at=%d", p, at), []string{"collection"}},
		{"brokers", fmt.Sprintf("%sbrokers?at=%d", p, at), nil},
		{"topics", fmt.Sprintf("%stopics?at=%d&sort=partitions&desc=true&limit=200", p, at), nil},
		{"groups", fmt.Sprintf("%sgroups?at=%d&sort=lag&desc=true&limit=200", p, at), nil},
		{"curve topic_end", curve("topic_end", k.topic), nil},
		{"curve group_total", curve("group_total", k.group), nil},
		{"curve broker_disk_ratio", curve("broker_disk_ratio", k.broker), nil},
		{"timeline", fmt.Sprintf("%stimeline?from=%d&to=%d&buckets=72", p, at-6*3600_000, at), nil},
		{"events", fmt.Sprintf("%sevents?from=%d&to=%d&limit=500", p, at-6*3600_000, at), nil},
	}
}

// bkAnswers reads every probe of every date: the status and the canonical JSON of each.
type bkAnswer struct {
	status int
	body   string
}

func bkRead(base string, dates []int64, k bkKeys) [][]bkAnswer {
	out := make([][]bkAnswer, len(dates))
	for i, at := range dates {
		for _, pr := range bkProbes(at, k) {
			st, b := bkGet(base, pr.path)
			out[i] = append(out[i], bkAnswer{st, bkCanon(b, pr.drop...)})
		}
	}
	return out
}

// bkDiff says where two bodies part.
func bkDiff(a, b string) string {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	cut := func(s string) string { return s[max(i-40, 0):min(i+80, len(s))] }
	return fmt.Sprintf("at byte %d (%d and %d bytes): %q against %q", i, len(a), len(b), cut(a), cut(b))
}

func bkSame(a, b [][]bkAnswer, i int) bool {
	return slices.Equal(a[i], b[i])
}

func TestBackupLarge(t *testing.T) {
	if os.Getenv("KONCIERGE_BACKUP") == "" {
		t.Skip("KONCIERGE_BACKUP not set (recette/pass-backup.sh)")
	}
	pass := env("KONCIERGE_PASS_DIR", "/tmp/koncierge-pass")
	data, target := filepath.Join(pass, "data"), filepath.Join(pass, "backup")
	wait := 20 * time.Minute
	if d, err := time.ParseDuration(os.Getenv("KONCIERGE_BACKUP_WAIT")); err == nil && d > 0 {
		wait = d
	}
	f, err := os.Create(filepath.Join(pass, "backup.out"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rep := &bkReport{t: t, f: f, judged: map[string]bool{}}
	// A verdict that was not reached is "not judged", never a green by default.
	defer func() {
		for _, name := range bkVerdicts {
			if !rep.judged[name] {
				rep.verdict(name, "not judged", "the test stopped before this check")
			}
		}
		if rep.failing > 0 {
			t.Errorf("%d verdicts are not ok", rep.failing)
		}
	}()
	if entries, err := os.ReadDir(target); err == nil && len(entries) > 0 {
		t.Fatalf("refused: %s holds %d entries, remove it first", target, len(entries))
	}
	if entries, err := os.ReadDir(data); err != nil || len(entries) == 0 {
		t.Fatalf("no base in %s: run the load pass first (%v)", data, err)
	}
	rep.line("pass: dir=%s cluster=%s preset=%s", pass, bkCluster, bkPreset)

	// 1. The first server on the base, the reference at three dates.
	began := time.Now()
	one := bkStart(t, pass, data, "1", wait)
	rep.line("server 1: up on the base %s after %s", data, time.Since(began).Round(time.Second))
	dates, err := bkDates(one.base, time.Now(), began)
	if err != nil {
		t.Fatalf("the dates: %v", err)
	}
	keys, err := bkFindKeys(one.base, dates[1])
	if err != nil {
		t.Fatalf("the keys of the curves: %v", err)
	}
	rep.line("dates: start=%s middle=%s late=%s; topic=%s group=%s broker=%s", time.UnixMilli(dates[0]).UTC().Format(time.RFC3339),
		time.UnixMilli(dates[1]).UTC().Format(time.RFC3339), time.UnixMilli(dates[2]).UTC().Format(time.RFC3339), keys.topic, keys.group, keys.broker)
	reference := bkRead(one.base, dates, keys)
	for i := range dates {
		for j, a := range reference[i] {
			if a.status != 200 {
				t.Fatalf("the reference of %s at date %d answered %d: %.200s", bkProbes(dates[i], keys)[j].name, i+1, a.status, a.body)
			}
		}
	}
	rep.line("reference: %d routes at each of %d dates read", len(reference[0]), len(dates))

	// 2. The copy, while the server collects. The collector is read every 2 s to see its cycles.
	dbBefore, walBefore, _, _ := bkSizes(data)
	var mu sync.Mutex
	var peakWal, bigWal int64
	var bigName string
	cycles := map[int64]bool{}
	stopPoll := make(chan struct{})
	var pollers sync.WaitGroup
	pollers.Add(2)
	go func() {
		defer pollers.Done()
		for {
			_, wal, name, most := bkSizes(data)
			mu.Lock()
			peakWal = max(peakWal, wal)
			if most > bigWal {
				bigWal, bigName = most, name
			}
			mu.Unlock()
			select {
			case <-stopPoll:
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	}()
	go func() {
		defer pollers.Done()
		for {
			if h, ok := bkHealth(one.base); ok {
				mu.Lock()
				cycles[h.LastOffsetsAt] = true
				mu.Unlock()
			}
			select {
			case <-stopPoll:
				return
			case <-time.After(2 * time.Second):
			}
		}
	}()
	copyStart := time.Now()
	cmd := exec.Command(binary, "backup", target, "-config", filepath.Join(pass, "backup-1.yaml"))
	copyOut, copyErr := cmd.CombinedOutput()
	copyEnd := time.Now()
	close(stopPoll)
	pollers.Wait()
	os.WriteFile(filepath.Join(pass, "backup-copy.log"), copyOut, 0o644)
	copyDB, copyFiles := bkTreeSize(target)
	rep.line("measure: copy_seconds=%.1f source_db_bytes=%d source_wal_bytes=%d copy_bytes=%d copy_files=%d wal_before_bytes=%d wal_peak_bytes=%d wal_growth_bytes=%d biggest_wal=%s biggest_wal_bytes=%d",
		copyEnd.Sub(copyStart).Seconds(), dbBefore, walBefore, copyDB, copyFiles, walBefore, peakWal, peakWal-walBefore, bigName, bigWal)
	mu.Lock()
	rep.line("measure: collector_cycles_seen_during_copy=%d (read every 2 s)", len(cycles))
	mu.Unlock()
	switch {
	case copyErr != nil:
		rep.verdict("copy", "FAILED", "koncierge backup: %v, see backup-copy.log", copyErr)
	case !bytes.Contains(copyOut, []byte("integrity verified")) || copyFiles < 2:
		rep.verdict("copy", "FAILED", "no \"integrity verified\" line or fewer than 2 files (%d), see backup-copy.log", copyFiles)
	default:
		rep.verdict("copy", "ok", "%d files, %d bytes in %.1f s, every file checked by the command", copyFiles, copyDB, copyEnd.Sub(copyStart).Seconds())
	}

	// The collection goes on: a reading newer than the end of the copy, from both cycles, read well.
	var h bkHealthOut
	deadline := time.Now().Add(5 * time.Minute)
	for time.Now().Before(deadline) {
		if got, ok := bkHealth(one.base); ok && got.LastOffsetsAt > copyEnd.UnixMilli() && got.LastTopologyAt > copyEnd.UnixMilli() {
			h = got
			break
		}
		time.Sleep(2 * time.Second)
	}
	switch {
	case h.LastOffsetsAt == 0:
		rep.verdict("collecting", "FAILED", "no reading newer than the end of the copy within 5 minutes")
	case !h.LastOffsetsOK || !h.LastTopologyOK || h.StoreError != "":
		rep.verdict("collecting", "FAILED", "after the copy: topology ok=%v, offsets ok=%v, store_error=%q", h.LastTopologyOK, h.LastOffsetsOK, h.StoreError)
	default:
		rep.verdict("collecting", "ok", "a reading %.0f s after the end of the copy, topology and offsets ok", float64(h.LastOffsetsAt-copyEnd.UnixMilli())/1000)
	}

	// No gap born since the start of the copy, in the journal or among the problems.
	p := fmt.Sprintf("/api/v1/clusters/%s/", bkCluster)
	st, b := bkGet(one.base, fmt.Sprintf("%sevents?types=collection_gap&from=%d&to=%d&limit=200", p, began.Add(-time.Hour).UnixMilli(), time.Now().UnixMilli()))
	var gaps struct {
		Items []struct {
			TsLo int64 `json:"ts_lo"`
			TsHi int64 `json:"ts_hi"`
		} `json:"items"`
	}
	var issues struct {
		Items []struct {
			Kind string `json:"kind"`
		} `json:"items"`
	}
	st2, b2 := bkGet(one.base, p+"issues")
	switch {
	case st != 200 || json.Unmarshal(b, &gaps) != nil:
		rep.verdict("no_gap", "not judged", "the journal answered %d: %.200s", st, b)
	case st2 != 200 || json.Unmarshal(b2, &issues) != nil:
		rep.verdict("no_gap", "not judged", "the problems answered %d: %.200s", st2, b2)
	default:
		var born, before int
		for _, g := range gaps.Items {
			if g.TsHi >= copyStart.UnixMilli() {
				born++
			} else {
				before++
			}
		}
		current := 0
		for _, is := range issues.Items {
			if is.Kind == "collection_gap" {
				current++
			}
		}
		rep.line("fact: collection_gap in the journal before the copy (the start of the server): %d", before)
		if born > 0 || current > 0 {
			rep.verdict("no_gap", "FAILED", "%d collection_gap in the journal from the start of the copy, %d among the problems", born, current)
		} else {
			rep.verdict("no_gap", "ok", "no collection_gap in the journal from the start of the copy, none among the problems")
		}
	}

	// The reference once more: the retention may have pruned the first server during the copy.
	again := bkRead(one.base, dates, keys)
	if clean := one.stop(3 * time.Minute); clean {
		rep.line("server 1: stopped clean")
	} else {
		rep.line("fact: server 1 did not stop clean (see backup-1.log)")
	}

	// 3. The second server on the copy: the same routes at the same dates.
	if copyErr != nil || copyFiles < 2 {
		return // the copy is not there: restart and the dates stay "not judged"
	}
	if os.Getenv("KONCIERGE_BACKUP_TAMPER") != "" {
		bkTamper(t, rep, target)
	}
	began2 := time.Now()
	two := bkStart(t, pass, target, "2", wait)
	rep.line("server 2: up on the copy %s after %s", target, time.Since(began2).Round(time.Second))
	if st, b := bkGet(two.base, p+"issues"); st != 200 {
		rep.verdict("restart", "not judged", "the problems of the second server answered %d: %.200s", st, b)
	} else {
		var is struct {
			Items []struct {
				Kind string `json:"kind"`
			} `json:"items"`
		}
		changed := json.Unmarshal(b, &is) != nil
		for _, it := range is.Items {
			changed = changed || it.Kind == "cluster_changed"
		}
		if changed {
			rep.verdict("restart", "FAILED", "the second server raises cluster_changed on the copy (or its problems cannot be read)")
		} else {
			rep.verdict("restart", "ok", "the second server answers on the copy and raises no cluster_changed")
		}
	}
	restored := bkRead(two.base, dates, keys)
	names := []string{"date_start", "date_middle", "date_late"}
	for i, at := range dates {
		label := time.UnixMilli(at).UTC().Format(time.RFC3339)
		if bkSame(reference, restored, i) {
			size := 0
			for _, a := range reference[i] {
				size += len(a.body)
			}
			rep.verdict(names[i], "ok", "%d routes (%d bytes of JSON) equal to the original at %s", len(reference[i]), size, label)
			continue
		}
		var parts []string
		for j, pr := range bkProbes(at, keys) {
			if reference[i][j] != restored[i][j] {
				a, c := reference[i][j], restored[i][j]
				parts = append(parts, fmt.Sprintf("%s (status %d and %d) %s", pr.name, a.status, c.status, bkDiff(a.body, c.body)))
			}
		}
		if !bkSame(reference, again, i) {
			rep.verdict(names[i], "not judged", "the original itself no longer gives its reference at %s (pruned during the copy?); the copy differs on: %s", label, strings.Join(parts, "; "))
		} else {
			rep.verdict(names[i], "FAILED", "the copy differs from the original at %s on: %s", label, strings.Join(parts, "; "))
		}
	}
	if clean := two.stop(3 * time.Minute); !clean {
		rep.line("fact: server 2 did not stop clean (see backup-2.log)")
	}
}

// bkTamper empties the series of the week files of the copy: the proof that a verdict of the dates can fail
// (KONCIERGE_BACKUP_TAMPER=1, to be used on a copy of the work, never on the base of a pass).
func bkTamper(t *testing.T, rep *bkReport, target string) {
	t.Helper()
	weeks, _ := filepath.Glob(filepath.Join(target, "clusters", "*", "20*.db"))
	if len(weeks) == 0 {
		t.Fatalf("KONCIERGE_BACKUP_TAMPER: no week file in %s", target)
	}
	for _, w := range weeks {
		db, err := sql.Open("sqlite", "file:"+w+"?_pragma=busy_timeout(10000)")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("DELETE FROM series_block"); err != nil {
			t.Fatal(err)
		}
		db.Close()
	}
	rep.line("fact: TAMPERED, the series of %d week files of the copy are emptied (KONCIERGE_BACKUP_TAMPER)", len(weeks))
}

type bkHealthOut struct {
	LastTopologyAt int64  `json:"last_topology_at"`
	LastTopologyOK bool   `json:"last_topology_ok"`
	LastOffsetsAt  int64  `json:"last_offsets_at"`
	LastOffsetsOK  bool   `json:"last_offsets_ok"`
	StoreError     string `json:"store_error"`
}

// bkHealth is the health of the collector, as the live summary tells it.
func bkHealth(base string) (bkHealthOut, bool) {
	st, b := bkGet(base, "/api/v1/clusters/"+bkCluster+"/summary")
	var out struct {
		Collection bkHealthOut `json:"collection"`
	}
	if st != 200 || json.Unmarshal(b, &out) != nil {
		return bkHealthOut{}, false
	}
	return out.Collection, true
}
