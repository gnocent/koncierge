//go:build bench

package recette

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// The v18, C5: the full disk, tried (recette/pass-fulldisk.sh). An experiment: the test judges what Koncierge does
// and its failures are the entry of the step I2, nothing is corrected here.
//
// Koncierge runs in a container of alpine:3.21 (the image of the Dockerfile is a scratch image that has no shell:
// the binary, built statically outside the repository, is mounted read-only) on a simulated cluster (sim: small,
// no Kafka) whose collection cycles are 3 s. Its data_dir is a named volume of the local driver, of type tmpfs and
// bounded at 48 MiB (mounted nocopy: docker would give the volume the owner of the mount point): a second container (the filler) mounts the same volume, fills it with dd, and frees it. The
// verdicts of criterion 11 of the frame (v18), one line each ("verdict N: ..."):
//
//	1. the process stays alive during at least ten cycles with the disk full (the container does not stop, no
//	   panic in its log, /healthz answers);
//	2. the problem storage_failed is served within two cycles of the filling (2b: and says since when);
//	3. the live screens (summary, topics, groups, map) answer 200 with data that moves;
//	4. what becomes of the writes of meta.db: a login, an audited action: an answer is received (and what the
//	   user sees); an action that answers a success keeps its entry of the audit trail;
//	5. once freed: the collection resumes within one cycle, storage_failed falls, one collection_gap covers the
//	   stretch without history, its bounds being those of the filling and of the release;
//	6. after the clean stop of the container, PRAGMA integrity_check of every file of the base (copied out of the
//	   volume) says ok;
//	7. the compaction (VACUUM of a closed week) on a disk with no room for it (TestFullDiskCompaction);
//	8. koncierge backup towards a volume smaller than the base: refused, exit code not 0, no .partial left.
//
// The facts found out are logged as "fact:" lines.

const (
	fdImage    = "alpine:3.21"
	fdCycle    = 3 * time.Second
	fdSize     = "48m"
	fdPassword = "admin-banc-password-1"
	fdKoncier  = "kcfd-koncierge"
	fdFiller   = "kcfd-filler"
	fdData     = "kcfd-data"
	fdBkSmall  = "kcfd-bk-small"
	fdBkBig    = "kcfd-bk-big"
)

// fdConfig is the configuration of the container (a local account, the tokens of the assistant: an audited action
// that anyone can do); extra is added to the cluster block.
func fdConfig(extra string) string {
	return fdYAML("auth:\n  mode: local\nassistant:\n  mcp: true\n", extra)
}

func fdYAML(top, extra string) string {
	return `server:
  listen: 0.0.0.0:8090
  data_dir: /var/lib/koncierge
` + top + `clusters:
  - id: small
    name: Small
    sim: small
    collect: {topology_interval: 3s, offsets_interval: 3s}
` + extra
}

func fdDocker(args ...string) (string, error) {
	out, err := exec.Command("docker", args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// fdClean removes what a previous run (or this one) left.
func fdClean() {
	fdDocker("rm", "-f", fdKoncier, fdFiller)
	fdDocker("volume", "rm", "-f", fdData, fdBkSmall, fdBkBig)
}

func fdVolume(t *testing.T, name, size string) {
	t.Helper()
	if out, err := fdDocker("volume", "create", "--driver", "local", "--opt", "type=tmpfs", "--opt", "device=tmpfs",
		"--opt", "o=size="+size+",uid=65532,gid=65532,mode=0755", name); err != nil {
		t.Fatalf("volume %s: %v: %s", name, err, out)
	}
}

// fdBinary builds the binary statically, out of the repository (the one of TestMain is built with the cgo
// of the machine).
func fdBinary(t *testing.T, dir string) string {
	t.Helper()
	bin := filepath.Join(dir, "koncierge")
	build := exec.Command("go", "build", "-trimpath", "-o", bin, "../cmd/koncierge")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	return bin
}

// fdBox is the container of Koncierge, its filler and its API.
type fdBox struct {
	t       *testing.T
	dir     string
	bin     string
	cfgPath string
	port    int
	base    string
	started string   // the StartedAt of the container, as docker says it
	soft    bool     // a start that fails is a fact to log, not the end of the test
	env     []string // more environment variables of the container (NAME=value)
}

func newFdBox(t *testing.T, dir, bin string) *fdBox {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return &fdBox{t: t, dir: dir, bin: bin, port: port, base: fmt.Sprintf("http://127.0.0.1:%d", port)}
}

// run starts the filler (it holds the data volume, root) and Koncierge on its configuration.
func (b *fdBox) run(cfg string, withFiller bool) {
	t := b.t
	t.Helper()
	b.cfgPath = filepath.Join(b.dir, "koncierge.yaml")
	if err := os.WriteFile(b.cfgPath, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if withFiller {
		if out, err := fdDocker("run", "-d", "--name", fdFiller, "-v", fdData+":/data:nocopy", fdImage, "sleep", "86400"); err != nil {
			t.Fatalf("filler: %v: %s", err, out)
		}
	}
	args := []string{"run", "-d", "--name", fdKoncier, "--restart=no", "--user", "65532:65532",
		"-v", b.bin + ":/koncierge:ro", "-v", b.cfgPath + ":/etc/koncierge/koncierge.yaml:ro",
		"-v", fdData + ":/var/lib/koncierge:nocopy", "-v", fdBkSmall + ":/bk-small:nocopy", "-v", fdBkBig + ":/bk-big:nocopy",
		"-e", "KONCIERGE_BOOTSTRAP_PASSWORD=" + fdPassword,
	}
	for _, e := range b.env {
		args = append(args, "-e", e)
	}
	args = append(args, "-p", fmt.Sprintf("127.0.0.1:%d:8090", b.port), "--workdir", "/var/lib/koncierge", fdImage,
		"/koncierge", "serve", "-config", "/etc/koncierge/koncierge.yaml")
	if out, err := fdDocker(args...); err != nil {
		t.Fatalf("koncierge: %v: %s", err, out)
	}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if st, _, _, err := fdDo(http.DefaultClient, b.base, "GET", "/healthz", nil); err == nil && st == 200 {
			b.started, _ = fdDocker("inspect", "-f", "{{.State.StartedAt}}", fdKoncier)
			return
		}
		if b.soft {
			if running, _, _, _, _ := b.state(); !running {
				break
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	logs, _ := fdDocker("logs", fdKoncier)
	if b.soft {
		b.started, _ = fdDocker("inspect", "-f", "{{.State.StartedAt}}", fdKoncier)
		t.Logf("fact: Koncierge did not come up (container %s):\n%s", orText(fdStatus(), "?"), logs)
		return
	}
	t.Fatalf("koncierge did not come up:\n%s", logs)
}

// state is what docker says of the container: running, started at, restarts, exit code, killed by the memory.
func (b *fdBox) state() (running bool, started string, restarts int, exit int, oom bool) {
	out, err := fdDocker("inspect", "-f", "{{.State.Running}}|{{.State.StartedAt}}|{{.RestartCount}}|{{.State.ExitCode}}|{{.State.OOMKilled}}", fdKoncier)
	if err != nil {
		return false, "", -1, -1, false
	}
	p := strings.Split(out, "|")
	if len(p) != 5 {
		return false, out, -1, -1, false
	}
	restarts, _ = strconv.Atoi(p[2])
	exit, _ = strconv.Atoi(p[3])
	return p[0] == "true", p[1], restarts, exit, p[4] == "true"
}

// fdDo sends one request and returns the status, the body, how long it took, and the transport error.
func fdDo(h *http.Client, base, method, path string, body any, headers ...string) (int, []byte, time.Duration, error) {
	var rd io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, base+path, rd)
	if err != nil {
		return 0, nil, 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	} else if method != http.MethodGet {
		req.Header.Set("X-Requested-With", "koncierge")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	began := time.Now()
	resp, err := h.Do(req)
	if err != nil {
		return 0, nil, time.Since(began), err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b, time.Since(began), nil
}

// fdSession is a client with its cookie and its CSRF token.
type fdSession struct {
	h    *http.Client
	base string
	csrf string
}

func newFdSession(base string) *fdSession {
	jar, _ := cookiejar.New(nil)
	return &fdSession{h: &http.Client{Jar: jar, Timeout: 20 * time.Second}, base: base}
}

func (s *fdSession) login() (int, []byte, time.Duration, error) {
	st, b, d, err := fdDo(s.h, s.base, "POST", "/api/v1/login", map[string]string{"name": "admin", "password": fdPassword})
	if err == nil && st == 200 {
		var info struct {
			CSRF string `json:"csrf"`
		}
		json.Unmarshal(b, &info)
		s.csrf = info.CSRF
	}
	return st, b, d, err
}

func (s *fdSession) do(method, path string, body any) (int, []byte, time.Duration, error) {
	var hdr []string
	if s.csrf != "" {
		hdr = []string{"X-CSRF-Token", s.csrf}
	}
	return fdDo(s.h, s.base, method, path, body, hdr...)
}

type fdSummary struct {
	At         int64 `json:"at"`
	Collection struct {
		LastTopologyAt int64  `json:"last_topology_at"`
		TopologyOK     bool   `json:"last_topology_ok"`
		LastOffsetsAt  int64  `json:"last_offsets_at"`
		OffsetsOK      bool   `json:"last_offsets_ok"`
		StoreError     string `json:"store_error"`
		Panics         int64  `json:"panics"`
	} `json:"collection"`
}

type fdIssue struct {
	Kind     string `json:"kind"`
	Severity string `json:"severity"`
	Subject  string `json:"subject"`
	Since    int64  `json:"since"`
}

// issue reads the problems and returns storage_failed (nil when it is not there) and its raw JSON.
func (s *fdSession) storageIssue() (*fdIssue, string, int, error) {
	st, b, _, err := s.do("GET", "/api/v1/clusters/small/issues", nil)
	if err != nil || st != 200 {
		return nil, "", st, err
	}
	var out struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, "", st, err
	}
	for _, raw := range out.Items {
		var is fdIssue
		if json.Unmarshal(raw, &is) == nil && is.Kind == "storage_failed" {
			return &is, string(raw), st, nil
		}
	}
	return nil, "", st, nil
}

func (s *fdSession) summary() (fdSummary, int, error) {
	var sm fdSummary
	st, b, _, err := s.do("GET", "/api/v1/clusters/small/summary", nil)
	if err == nil && st == 200 {
		err = json.Unmarshal(b, &sm)
	}
	return sm, st, err
}

// clickEnd is the end offset of the topic clickstream, which the simulator keeps writing.
func (s *fdSession) clickEnd() (int64, int, error) {
	st, b, _, err := s.do("GET", "/api/v1/clusters/small/topics?limit=50", nil)
	if err != nil || st != 200 {
		return 0, st, err
	}
	var out struct {
		Items []struct {
			Name string `json:"name"`
			End  int64  `json:"end"`
		} `json:"items"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return 0, st, err
	}
	for _, it := range out.Items {
		if it.Name == "clickstream" {
			return it.End, st, nil
		}
	}
	return 0, st, fmt.Errorf("no topic clickstream")
}

type fdEvent struct {
	ID      int64          `json:"id"`
	TsLo    int64          `json:"ts_lo"`
	TsHi    int64          `json:"ts_hi"`
	Type    string         `json:"type"`
	Subject string         `json:"subject"`
	Details map[string]any `json:"details"`
}

func (s *fdSession) events(types string) ([]fdEvent, error) {
	st, b, _, err := s.do("GET", "/api/v1/clusters/small/events?limit=100&types="+types, nil)
	if err != nil {
		return nil, err
	}
	if st != 200 {
		return nil, fmt.Errorf("events: %d %s", st, b)
	}
	var out struct {
		Items []fdEvent `json:"items"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func msTime(ms int64) string {
	if ms == 0 {
		return "-"
	}
	return time.UnixMilli(ms).UTC().Format("15:04:05.000")
}

func tm(t time.Time) string { return t.UTC().Format("15:04:05.000") }

func short(b []byte) string {
	s := strings.Join(strings.Fields(string(b)), " ")
	if len(s) > 300 {
		s = s[:300] + "..."
	}
	return s
}

// fill fills the volume (dd to the last page) and keeps it full: what is freed by Koncierge is taken again every
// second, as another writer of a shared disk would. It returns the moment the disk was full.
func (b *fdBox) fill() time.Time {
	t := b.t
	t.Helper()
	out, _ := fdDocker("exec", fdFiller, "sh", "-c", "rm -f /data/stop; dd if=/dev/zero of=/data/fill bs=256k 2>&1; sync")
	full := time.Now()
	if !strings.Contains(out, "No space left") {
		t.Fatalf("the filling did not end on a full disk: %s", out)
	}
	if out, err := fdDocker("exec", "-d", fdFiller, "sh", "-c",
		"while [ ! -e /data/stop ]; do dd if=/dev/zero bs=64k >> /data/fill 2>/dev/null; sleep 1; done"); err != nil {
		t.Fatalf("refill loop: %v: %s", err, out)
	}
	return full
}

// free ends the loop and removes the file; it returns the moment the space was given back.
func (b *fdBox) free() time.Time {
	t := b.t
	t.Helper()
	fdDocker("exec", fdFiller, "sh", "-c", "touch /data/stop")
	time.Sleep(1600 * time.Millisecond) // the loop sees it after its last dd and its sleep
	if out, err := fdDocker("exec", fdFiller, "sh", "-c", "rm -f /data/fill"); err != nil {
		t.Fatalf("free: %v: %s", err, out)
	}
	return time.Now()
}

func (b *fdBox) df() string {
	out, _ := fdDocker("exec", fdFiller, "sh", "-c", "df -k /data | tail -1")
	return strings.Join(strings.Fields(out), " ")
}

var fdLogLevel = regexp.MustCompile(`level=(ERROR|WARN)`)

// logSummary returns the lines ERROR and WARN of the log, the same message counted once with its first date,
// and whether a panic or a goroutine dump is in it.
func fdLogSummary() (lines []string, panics bool, all string) {
	all, _ = fdDocker("logs", fdKoncier)
	panics = regexp.MustCompile(`(?i)panic|goroutine \d+ \[|fatal error`).MatchString(all)
	count := map[string]int{}
	var order []string
	first := map[string]string{}
	for _, l := range strings.Split(all, "\n") {
		if !fdLogLevel.MatchString(l) {
			continue
		}
		key := regexp.MustCompile(`^time=\S+ `).ReplaceAllString(l, "")
		key = regexp.MustCompile(`ms=\d+|took=\S+`).ReplaceAllString(key, "")
		if count[key] == 0 {
			order = append(order, key)
			first[key] = l
		}
		count[key]++
	}
	for _, k := range order {
		line := first[k]
		if len(line) > 330 {
			line = line[:330] + "..."
		}
		lines = append(lines, fmt.Sprintf("%dx %s", count[k], line))
	}
	return lines, panics, all
}

// integrity opens each *.db of a folder and runs PRAGMA integrity_check.
func fdIntegrity(dir string) (map[string]string, error) {
	res := map[string]string{}
	err := filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(p, ".db") {
			return err
		}
		db, err := sql.Open("sqlite", "file:"+p+"?_pragma=busy_timeout(5000)")
		if err != nil {
			return err
		}
		defer db.Close()
		rows, err := db.Query("PRAGMA integrity_check")
		if err != nil {
			res[p] = "error: " + err.Error()
			return nil
		}
		defer rows.Close()
		var parts []string
		for rows.Next() {
			var s string
			rows.Scan(&s)
			parts = append(parts, s)
		}
		res[p] = strings.Join(parts, "; ")
		return nil
	})
	return res, err
}

// verdict logs the verdict of a point; a wrong point fails the test, which goes on to the end.
func fdVerdict(t *testing.T, point string, ok bool, format string, args ...any) {
	t.Helper()
	text := fmt.Sprintf(format, args...)
	if ok {
		t.Logf("verdict %s: OK - %s", point, text)
	} else {
		t.Errorf("verdict %s: FAIL - %s", point, text)
	}
}

func TestFullDisk(t *testing.T) {
	if _, err := fdDocker("image", "inspect", fdImage); err != nil {
		t.Skipf("%s is not here, and images are never pulled", fdImage)
	}
	dir, err := os.MkdirTemp("", "kc-fulldisk-")
	if err != nil {
		t.Fatal(err)
	}
	fdClean()
	t.Cleanup(func() {
		fdClean()
		os.RemoveAll(dir)
	})
	bin := fdBinary(t, dir)
	fdVolume(t, fdData, fdSize)
	fdVolume(t, fdBkSmall, "256k")
	fdVolume(t, fdBkBig, "64m")
	b := newFdBox(t, dir, bin)
	b.run(fdConfig(""), true)
	t.Cleanup(func() {
		if t.Failed() {
			logs, _ := fdDocker("logs", "--tail", "60", fdKoncier)
			t.Logf("log of Koncierge (last lines):\n%s", logs)
		}
	})
	admin := newFdSession(b.base)
	if st, body, _, err := admin.login(); err != nil || st != 200 {
		t.Fatalf("login: %d %v %s", st, err, body)
	}

	// The first reading, then a baseline of four cycles without trouble.
	waitFor(t, "the first reading", 30*time.Second, func() bool {
		_, st, err := admin.summary()
		return err == nil && st == 200
	})
	time.Sleep(4 * fdCycle)
	if is, _, _, _ := admin.storageIssue(); is != nil {
		t.Fatalf("storage_failed before the filling: %+v", is)
	}
	base0, _, _ := admin.summary()
	click0, _, _ := admin.clickEnd()
	t.Logf("fact: volume %s tmpfs, cycles of %s; before the filling: %s, summary at %s, clickstream end %d", fdSize, fdCycle, b.df(), msTime(base0.At), click0)

	// ---- the filling ----
	tFill := b.fill()
	t.Logf("fact: disk full at %s (%s)", tm(tFill), b.df())

	var (
		seenAt        time.Time
		issueRaw      string
		sumAt0        = int64(-1)
		sumAtN        int64
		topoAtN       int64
		offAtN        int64
		clickN        int64
		polls         int
		failedPolls   []string
		healthFails   int
		stateProblems []string
		storeErrSeen  string
		panicsInSum   int64
		writesDone    bool
		writeFacts    []string
		tokenStatus   int
		tokenID       int64
		loginStatus   = -1
		prefsStatus   = -1
	)
	hold := 30 * fdCycle // ninety seconds: past the minute after which a session is touched (and written) again
	tick := 0
	for time.Since(tFill) < hold {
		time.Sleep(250 * time.Millisecond)
		tick++
		if seenAt.IsZero() {
			if is, raw, _, _ := admin.storageIssue(); is != nil {
				seenAt, issueRaw = time.Now(), raw
				t.Logf("fact: storage_failed seen %s after the filling: %s", time.Since(tFill).Round(time.Millisecond), raw)
			}
		}
		if tick%4 != 0 {
			continue
		}
		polls++
		if st, _, _, err := fdDo(http.DefaultClient, b.base, "GET", "/healthz", nil); err != nil || st != 200 {
			healthFails++
		}
		sm, st, err := admin.summary()
		if err != nil || st != 200 {
			failedPolls = append(failedPolls, fdAt(tFill)+fmt.Sprintf("summary %d %v", st, err))
		} else {
			if sumAt0 < 0 {
				sumAt0 = sm.At
			}
			sumAtN, topoAtN, offAtN = sm.At, sm.Collection.LastTopologyAt, sm.Collection.LastOffsetsAt
			panicsInSum = sm.Collection.Panics
			if sm.Collection.StoreError != "" && storeErrSeen == "" {
				storeErrSeen = sm.Collection.StoreError
			}
		}
		if end, st, err := admin.clickEnd(); err != nil || st != 200 {
			failedPolls = append(failedPolls, fdAt(tFill)+fmt.Sprintf("topics %d %v", st, err))
		} else {
			clickN = end
		}
		for _, p := range []string{"groups?limit=50", "map", "brokers"} {
			if st, _, _, err := admin.do("GET", "/api/v1/clusters/small/"+p, nil); err != nil || st != 200 {
				failedPolls = append(failedPolls, fdAt(tFill)+fmt.Sprintf("%s %d %v", p, st, err))
			}
		}
		if tick%20 == 0 {
			if running, started, restarts, exit, oom := b.state(); !running || started != b.started || restarts != 0 || oom {
				stateProblems = append(stateProblems, fmt.Sprintf("running=%v started=%s restarts=%d exit=%d oom=%v", running, started, restarts, exit, oom))
			}
		}
		// The writes of meta.db, once, in the middle of the stay.
		if !writesDone && time.Since(tFill) > 5*fdCycle {
			writesDone = true
			fresh := newFdSession(b.base)
			st, body, d, err := fresh.login()
			loginStatus = st
			writeFacts = append(writeFacts, fmt.Sprintf("login (new session): status %d in %s err=%v body=%s", st, d.Round(time.Millisecond), err, short(body)))
			if err != nil {
				loginStatus = -2
			}
			tkSt, tkBody, d, err := admin.do("POST", "/api/v1/me/tokens", map[string]string{"name": "full-disk"})
			tokenStatus = tkSt
			if err != nil {
				tokenStatus = -2
			}
			writeFacts = append(writeFacts, fmt.Sprintf("audited action POST /me/tokens (token.create): status %d in %s err=%v body=%s", tkSt, d.Round(time.Millisecond), err, short(tkBody)))
			if tkSt == 201 {
				var tk struct {
					ID int64 `json:"id"`
				}
				json.Unmarshal(tkBody, &tk)
				tokenID = tk.ID
			}
			pfSt, pfBody, d, err := admin.do("PUT", "/api/v1/me/prefs", map[string]string{"lang": "en", "theme": "dark"})
			prefsStatus = pfSt
			if err != nil {
				prefsStatus = -2
			}
			writeFacts = append(writeFacts, fmt.Sprintf("PUT /me/prefs (write of meta.db, no audit): status %d in %s err=%v body=%s", pfSt, d.Round(time.Millisecond), err, short(pfBody)))
			st2, body2, d, err := admin.do("GET", "/api/v1/clusters", nil)
			writeFacts = append(writeFacts, fmt.Sprintf("read with the session already open: status %d in %s err=%v %s", st2, d.Round(time.Millisecond), err, short(body2)))
		}
	}
	tEnd := time.Now()
	logLines, panicked, _ := fdLogSummary()
	running, started, restarts, exit, oom := b.state()
	cycles := float64(topoAtN-base0.Collection.LastTopologyAt) / float64(fdCycle.Milliseconds())
	// The cycles of the topology that went on with the disk full, as the log counts them (one failed ingest each):
	// the API can no longer say it once the session is refused.
	loggedCycles := 0
	for _, l := range logLines {
		if m := regexp.MustCompile(`^(\d+)x .*msg=ingest `).FindStringSubmatch(l); m != nil {
			loggedCycles, _ = strconv.Atoi(m[1])
		}
	}
	lastSt, lastBody, _, _ := admin.do("GET", "/api/v1/clusters/small/summary", nil)
	t.Logf("fact: the session of the operator after the stay: GET summary answers %d %s", lastSt, short(lastBody))
	t.Logf("fact: stay with the disk full: %s, %d polls, the topology reading moved from %s to %s (%.1f cycles), df %s", tEnd.Sub(tFill).Round(time.Second), polls, msTime(base0.Collection.LastTopologyAt), msTime(topoAtN), cycles, b.df())
	for _, f := range writeFacts {
		t.Logf("fact: [writes] %s", f)
	}
	for _, l := range logLines {
		t.Logf("fact: [log, disk full] %s", l)
	}

	// 1.
	alive := running && started == b.started && restarts == 0 && !oom && len(stateProblems) == 0
	fdVerdict(t, "1 (process alive)", alive && !panicked && healthFails == 0 && panicsInSum == 0 && loggedCycles >= 10,
		"container running=%v restarts=%d oom=%v exit=%d same start=%v, state problems %v; panic or goroutine dump in the log: %v; /healthz failures %d/%d; topology cycles that went on with the disk full (failed ingests in the log) %d (at least 10 expected; by the readings of the API before it refused the session: %.1f); summary.collection.panics %d",
		running, restarts, oom, exit, started == b.started, stateProblems, panicked, healthFails, polls, loggedCycles, cycles, panicsInSum)

	// 2.
	delay := seenAt.Sub(tFill)
	fdVerdict(t, "2 (storage_failed within two cycles)", !seenAt.IsZero() && delay <= 2*fdCycle+500*time.Millisecond,
		"seen %s after the filling (two cycles = %s, plus 500 ms of polling)", delayText(seenAt, tFill), 2*fdCycle)
	var is fdIssue
	json.Unmarshal([]byte(issueRaw), &is)
	// I2b: the instant of the first failed write, which lies between the filling (a second of slack: the filler
	// and the test do not share a clock reading) and the moment the problem was first served.
	fdVerdict(t, "2b (storage_failed says since when)", is.Since >= tFill.UnixMilli()-1000 && is.Since <= seenAt.UnixMilli(),
		"expected the start of the first failure (since) between the filling (%s) and the first sight of the problem (%s), observed since=%d (%s) in %s; summary.collection.store_error=%q",
		msTime(tFill.UnixMilli()), msTime(seenAt.UnixMilli()), is.Since, msTime(is.Since), issueRaw, storeErrSeen)

	// 3.
	moved := sumAtN > sumAt0 && clickN > click0
	fdVerdict(t, "3 (live screens served)", len(failedPolls) == 0 && moved,
		"expected summary, topics, groups, map and brokers to answer 200 on every poll (%d polls of a session opened a few seconds before the filling): observed %d failures, the first ones %v; summary.at %s -> %s, clickstream end %d -> %d (last readings that were served), last offsets reading %s",
		polls, len(failedPolls), firstOf(failedPolls, 6), msTime(sumAt0), msTime(sumAtN), click0, clickN, msTime(offAtN))

	// 4. what the writes became; the verdict waits for the audit trail after the release.
	// ---- the release ----
	tFree := b.free()
	t.Logf("fact: space given back at %s (%s)", tm(tFree), b.df())
	var (
		goneAt, resumeAt time.Time
		stillIssue       string
		gap              []fdEvent
	)
	resumeLimit := tFree.Add(40 * time.Second)
	for time.Now().Before(resumeLimit) {
		time.Sleep(250 * time.Millisecond)
		sm, st, err := admin.summary()
		if err == nil && st == 200 && resumeAt.IsZero() && sm.Collection.LastTopologyAt > tFree.UnixMilli() && sm.Collection.LastOffsetsAt > tFree.UnixMilli() {
			resumeAt = time.Now()
			t.Logf("fact: first readings after the release at %s (topology) and %s (offsets); store_error %q", msTime(sm.Collection.LastTopologyAt), msTime(sm.Collection.LastOffsetsAt), sm.Collection.StoreError)
		}
		is, raw, _, _ := admin.storageIssue()
		if is == nil && goneAt.IsZero() && st == 200 {
			goneAt = time.Now()
		}
		if is != nil {
			stillIssue = raw
			goneAt = time.Time{}
		}
		if !goneAt.IsZero() && !resumeAt.IsZero() && time.Since(goneAt) > 3*fdCycle {
			break
		}
	}
	// The stretch is told by the first capture stored after the release.
	time.Sleep(2 * fdCycle)
	gap, gerr := admin.events("collection_gap")
	if gerr != nil {
		t.Logf("fact: events: %v", gerr)
	}
	for _, e := range gap {
		t.Logf("fact: event %s id %d: ts_lo %s ts_hi %s subject %q details %v", e.Type, e.ID, msTime(e.TsLo), msTime(e.TsHi), e.Subject, e.Details)
	}
	logLines, _, _ = fdLogSummary()
	for _, l := range logLines {
		t.Logf("fact: [log, end of the release] %s", l)
	}

	// 5.
	resumeIn := resumeAt.Sub(tFree)
	goneIn := goneAt.Sub(tFree)
	fdVerdict(t, "5a (collection resumes within one cycle)", !resumeAt.IsZero() && resumeIn <= fdCycle+500*time.Millisecond,
		"first topology and offsets readings after the release %s later (one cycle = %s, plus 500 ms of polling)", delayText(resumeAt, tFree), fdCycle)
	fdVerdict(t, "5b (storage_failed falls)", !goneAt.IsZero() && goneIn <= fdCycle+500*time.Millisecond,
		"storage_failed gone %s after the release; last sight of it: %s", delayText(goneAt, tFree), stillIssue)
	var covering *fdEvent
	for i := range gap {
		if gap[i].TsHi >= tFill.UnixMilli() {
			covering = &gap[i]
		}
	}
	if covering == nil {
		fdVerdict(t, "5c (collection_gap covers the stretch)", false, "no collection_gap event after the filling (%d events of the type in all)", len(gap))
	} else {
		loOK := covering.TsLo >= tFill.Add(-2*fdCycle).UnixMilli() && covering.TsLo <= tFill.Add(fdCycle).UnixMilli()
		hiOK := covering.TsHi >= tFree.UnixMilli() && covering.TsHi <= tFree.Add(2*fdCycle).UnixMilli()
		fdVerdict(t, "5c (collection_gap covers the stretch)", loOK && hiOK,
			"ts_lo %s (filling at %s: %+d ms), ts_hi %s (release at %s: %+d ms); expected ts_lo within two cycles before to one cycle after the filling, ts_hi within two cycles after the release",
			msTime(covering.TsLo), tm(tFill), covering.TsLo-tFill.UnixMilli(), msTime(covering.TsHi), tm(tFree), covering.TsHi-tFree.UnixMilli())
	}

	// 4, with the audit trail.
	auditSt, auditBody, _, _ := admin.do("GET", "/api/v1/audit?limit=100", nil)
	var audit struct {
		Items []struct {
			ID     int64  `json:"id"`
			Action string `json:"action"`
			Target string `json:"target"`
		} `json:"items"`
	}
	json.Unmarshal(auditBody, &audit)
	var actions []string
	tokenEntries := 0
	for _, e := range audit.Items {
		actions = append(actions, e.Action)
		if e.Action == "token.create" {
			tokenEntries++
		}
	}
	tkListSt, tkListBody, _, _ := admin.do("GET", "/api/v1/me/tokens", nil)
	t.Logf("fact: [writes] after the release: audit trail %d (%d entries: %v), token list %d %s", auditSt, len(audit.Items), actions, tkListSt, short(tkListBody))
	postSt, _, _, _ := admin.do("GET", "/api/v1/clusters", nil)
	reLogin := newFdSession(b.base)
	reSt, _, _, _ := reLogin.login()
	t.Logf("fact: [writes] after the release: the session of before still answers %d; a new login answers %d", postSt, reSt)
	answered := loginStatus != -2 && tokenStatus != -2 && prefsStatus != -2 && loginStatus >= 0
	consistent := true
	why := ""
	if tokenStatus == 201 && tokenEntries == 0 {
		consistent, why = false, "the action answered 201 (success) and its entry token.create is not in the audit trail"
	}
	if tokenStatus >= 500 && strings.Contains(string(tkListBody), "full-disk") {
		consistent, why = false, "the action answered an error and the token exists all the same"
	}
	_ = tokenID
	fdVerdict(t, "4 (writes of meta.db with the disk full)", answered && consistent,
		"every request got an answer (login %d, token.create %d, prefs %d); %s; audit entries token.create after the release: %d",
		loginStatus, tokenStatus, prefsStatus, orText(why, "answers and audit trail consistent"), tokenEntries)

	// ---- 8, the backup towards a volume smaller than the base, and a control towards a big one ----
	size, _ := fdDocker("exec", fdKoncier, "sh", "-c", "cat $(find /var/lib/koncierge -name '*.db' -o -name '*.db-wal') | wc -c")
	bkOut, bkErr := fdDocker("exec", fdKoncier, "/koncierge", "backup", "-config", "/etc/koncierge/koncierge.yaml", "/bk-small/out")
	bkExit := exitCode(bkErr)
	left, _ := fdDocker("exec", fdKoncier, "sh", "-c", "ls -la /bk-small; find /bk-small -name '*.partial'")
	partials, _ := fdDocker("exec", fdKoncier, "sh", "-c", "find /bk-small -name '*.partial' | wc -l")
	t.Logf("fact: [backup] base (db and wal files) %s bytes; towards /bk-small (256 KiB): exit %d, output: %s; content of the volume afterwards: %s", strings.TrimSpace(size), bkExit, short([]byte(bkOut)), short([]byte(left)))
	// The mounted volume itself as the target (an empty directory that cannot be removed or renamed, whose
	// parent is the root of the container): refused too, and the volume is left empty.
	mountOut, mountErr := fdDocker("exec", fdKoncier, "/koncierge", "backup", "-config", "/etc/koncierge/koncierge.yaml", "/bk-small")
	mountExit := exitCode(mountErr)
	mountLeft, _ := fdDocker("exec", fdKoncier, "sh", "-c", "ls -A /bk-small | wc -l")
	t.Logf("fact: [backup] towards the volume /bk-small itself: exit %d, output: %s; entries left in the volume: %s", mountExit, short([]byte(mountOut)), strings.TrimSpace(mountLeft))
	// The control towards the mounted volume itself (empty, big enough): it works.
	mountOkOut, mountOkErr := fdDocker("exec", fdKoncier, "/koncierge", "backup", "-config", "/etc/koncierge/koncierge.yaml", "/bk-big")
	t.Logf("fact: [backup] control towards the volume /bk-big itself: exit %d, output: %s", exitCode(mountOkErr), short([]byte(mountOkOut)))
	fdDocker("exec", fdKoncier, "sh", "-c", "rm -rf /bk-big/* /bk-big/.partial") // empty again for the control below
	okOut, okErr := fdDocker("exec", fdKoncier, "/koncierge", "backup", "-config", "/etc/koncierge/koncierge.yaml", "/bk-big/out")
	t.Logf("fact: [backup] control towards /bk-big (64 MiB): exit %d, output: %s", exitCode(okErr), short([]byte(okOut)))
	fdVerdict(t, "8 (backup towards a disk too small)", bkExit != 0 && bkExit != -1 && strings.TrimSpace(partials) == "0" && exitCode(okErr) == 0 &&
		mountExit != 0 && mountExit != -1 && strings.TrimSpace(mountLeft) == "0" && exitCode(mountOkErr) == 0,
		"exit code %d (not 0 expected), %s .partial left (0 expected), the control towards a big volume exits %d (0 expected); towards the small volume itself exit %d (not 0 expected), %s entries left in it (0 expected); towards the big volume itself exit %d (0 expected)",
		bkExit, strings.TrimSpace(partials), exitCode(okErr), mountExit, strings.TrimSpace(mountLeft), exitCode(mountOkErr))

	// ---- 6, the clean stop and the integrity of the files ----
	stopBegan := time.Now()
	stopOut, _ := fdDocker("stop", "-t", "30", fdKoncier)
	_, _, _, exitStop, _ := b.state()
	stopTook := time.Since(stopBegan)
	finalLog, finalPanic, _ := fdLogSummary()
	t.Logf("fact: [stop] docker stop answered %q after %s, exit code %d, panic in the log %v", stopOut, stopTook.Round(10*time.Millisecond), exitStop, finalPanic)
	for _, l := range finalLog {
		t.Logf("fact: [log, whole run] %s", l)
	}
	copyDir := filepath.Join(dir, "copy")
	os.MkdirAll(copyDir, 0o755)
	if out, err := fdDocker("cp", fdFiller+":/data/.", copyDir); err != nil {
		t.Fatalf("copy out of the volume: %v: %s", err, out)
	}
	res, err := fdIntegrity(copyDir)
	if err != nil {
		t.Fatalf("integrity: %v", err)
	}
	var names []string
	for p := range res {
		names = append(names, p)
	}
	sort.Strings(names)
	bad := 0
	for _, p := range names {
		rel, _ := filepath.Rel(copyDir, p)
		t.Logf("fact: [integrity] %s: %s", rel, res[p])
		if res[p] != "ok" {
			bad++
		}
	}
	fdVerdict(t, "6 (integrity_check after the clean stop)", exitStop == 0 && bad == 0 && len(names) >= 3,
		"%d files checked, %d not ok; exit code of the container after docker stop: %d (0 expected)", len(names), bad, exitStop)
}

func fdStatus() string {
	out, _ := fdDocker("inspect", "-f", "{{.State.Status}} exit {{.State.ExitCode}}", fdKoncier)
	return out
}

// fdAt prefixes a failure with the time since the filling.
func fdAt(from time.Time) string { return fmt.Sprintf("+%ds ", int(time.Since(from).Seconds())) }

func firstOf(l []string, n int) []string {
	if len(l) > n {
		return l[:n]
	}
	return l
}

func delayText(at, from time.Time) string {
	if at.IsZero() {
		return "never"
	}
	return at.Sub(from).Round(time.Millisecond).String()
}

func orText(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode()
	}
	return -1
}

// ---- 7, the compaction on a disk with no room for it ----

// fdWeekFiles lists the files of the weeks and their sizes, as the filler sees them.
func (b *fdBox) files() string {
	out, _ := fdDocker("exec", fdFiller, "sh", "-c", "ls -l /data/clusters/small /data | grep -v shm | awk '{print $5, $9}' | tr '\\n' ';'")
	return out
}

func (b *fdBox) stopKoncierge() {
	b.t.Helper()
	fdDocker("stop", "-t", "30", fdKoncier)
}

// copyOut copies the data out of the volume (by the filler) into a new folder and returns it.
func (b *fdBox) copyOut(name string) string {
	b.t.Helper()
	d := filepath.Join(b.dir, name)
	os.MkdirAll(d, 0o755)
	if out, err := fdDocker("cp", fdFiller+":/data/.", d); err != nil {
		b.t.Fatalf("copy out: %v: %s", err, out)
	}
	return d
}

// compacted reads the marker of the compaction of a week file (copied out), and the size of its main file.
func fdCompacted(dir, week string) (string, int64) {
	p := filepath.Join(dir, "clusters", "small", week+".db")
	info, err := os.Stat(p)
	if err != nil {
		return "no file", 0
	}
	db, err := sql.Open("sqlite", "file:"+p)
	if err != nil {
		return "open: " + err.Error(), info.Size()
	}
	defer db.Close()
	var v string
	if err := db.QueryRow(`SELECT value FROM meta WHERE key = 'compacted'`).Scan(&v); err != nil {
		return "none", info.Size()
	}
	return v, info.Size()
}

// flushWait is how long the first pruning of a start takes to come (flushInterval of the collector, 5 min), with a margin.
const flushWait = 6*time.Minute + 30*time.Second

func TestFullDiskCompaction(t *testing.T) {
	if _, err := fdDocker("image", "inspect", fdImage); err != nil {
		t.Skipf("%s is not here, and images are never pulled", fdImage)
	}
	dir, err := os.MkdirTemp("", "kc-fulldisk-")
	if err != nil {
		t.Fatal(err)
	}
	fdClean()
	t.Cleanup(func() {
		fdClean()
		os.RemoveAll(dir)
	})
	bin := fdBinary(t, dir)
	fdVolume(t, fdData, fdSize)
	fdVolume(t, fdBkSmall, "256k")
	fdVolume(t, fdBkBig, "64m")
	b := newFdBox(t, dir, bin)

	// 1. Thirty hours of history played in a minute: the week 46 (closed since this morning) holds the first
	// part, the week 47 the end. The filler keeps the volume mounted between the runs.
	b.run(fdYAML("auth:\n  mode: none\n", "    sim_replay: 30h\n    sim_speed: 3000\n"), true)
	plain := &http.Client{Timeout: 10 * time.Second}
	waitFor(t, "the replay to catch up", 3*time.Minute, func() bool {
		st, body, _, err := fdDo(plain, b.base, "GET", "/api/v1/clusters/small/summary", nil)
		if err != nil || st != 200 {
			return false
		}
		var sm fdSummary
		json.Unmarshal(body, &sm)
		return time.Since(time.UnixMilli(sm.At)) < 2*time.Minute
	})
	time.Sleep(2 * fdCycle)
	b.stopKoncierge()
	fdDocker("rm", fdKoncier)
	before := b.copyOut("before")
	mark0, size0 := fdCompacted(before, "2026-W46")
	t.Logf("fact: [compaction] history played: %s; week 46 before: marker %q, main file %d bytes", b.files(), mark0, size0)

	// 2. The disk filled, the retention cut to an hour (the detail of the week 46 is due to go, a closed week is
	// rewritten once its detail is gone), Koncierge started: its first pruning compacts. First with 64 KiB of
	// room, then, if it does not even start, with 1 MiB (the week is 1.1 MB).
	out, _ := fdDocker("exec", fdFiller, "sh", "-c", "dd if=/dev/zero of=/data/fill bs=256k 2>&1; sz=$(stat -c %s /data/fill); truncate -s $((sz - 65536)) /data/fill; sync")
	if !strings.Contains(out, "No space left") {
		t.Fatalf("the filling did not end on a full disk: %s", out)
	}
	t.Logf("fact: [compaction] disk nearly full: %s", b.df())
	retention := fdYAML("auth:\n  mode: none\n", "    retention: {fine: 1h, coarse: 1h, aggregates: 1h, topology: 360h}\n")
	b.soft = true
	b.run(retention, false)
	// I2b: Koncierge still does not start on so little room (serving without a history is a limit of the
	// version), but it says why: the disk of data_dir is full, how much is left, and that room must be freed.
	up64, _, _, exit64, _ := b.state()
	_, _, startLog := fdLogSummary()
	fdVerdict(t, "7c (on a disk with 64 KiB of room Koncierge does not start, and says that the disk is full)",
		!up64 && exit64 == 1 && strings.Contains(startLog, "is full") && strings.Contains(startLog, "KiB left") && strings.Contains(startLog, "free some space"),
		"expected exit code 1 and a fatal line that says the disk of data_dir is full, the room left and that space must be freed, observed the container %s and the log %q", fdStatus(), orText(strings.TrimSpace(startLog), "(empty)"))
	if !up64 {
		fdDocker("rm", "-f", fdKoncier)
		fdDocker("exec", fdFiller, "sh", "-c", "sz=$(stat -c %s /data/fill); truncate -s $((sz - 1048576 + 65536)) /data/fill; sync")
		t.Logf("fact: [compaction] 1 MiB of room: %s", b.df())
		b.run(retention, false)
	}
	b.soft = false
	// The pruning, hence the compaction, comes after flushInterval (5 min) of a start, then every hour.
	var errLines []string
	deadline := time.Now().Add(flushWait)
	for time.Now().Before(deadline) {
		time.Sleep(10 * time.Second)
		lines, _, _ := fdLogSummary()
		errLines = lines
		for _, l := range lines {
			if strings.Contains(l, "compact") || strings.Contains(l, "retention") || strings.Contains(l, "prune") {
				deadline = time.Now() // seen: stop waiting
			}
		}
	}
	time.Sleep(2 * fdCycle)
	lines, panicked, _ := fdLogSummary()
	errLines = lines
	st, _, _, herr := fdDo(plain, b.base, "GET", "/healthz", nil)
	running, started, restarts, exit, oom := b.state()
	for _, l := range errLines {
		t.Logf("fact: [compaction, log] %s", l)
	}
	t.Logf("fact: [compaction] after the first pruning on the nearly full disk: %s; df %s", b.files(), b.df())
	b.stopKoncierge()
	fdDocker("rm", fdKoncier)
	mid := b.copyOut("mid")
	mark1, size1 := fdCompacted(mid, "2026-W46")
	res, ierr := fdIntegrity(mid)
	badMid := 0
	for p, r := range res {
		rel, _ := filepath.Rel(mid, p)
		t.Logf("fact: [compaction, integrity] %s: %s", rel, r)
		if r != "ok" {
			badMid++
		}
	}
	tried := false
	for _, l := range errLines {
		if strings.Contains(l, "compact") {
			tried = true
		}
	}
	t.Logf("fact: [compaction] week 46 after: marker %q, main file %d bytes; the VACUUM was %s", mark1, size1, map[bool]string{true: "tried and reported by the log", false: "not reported by the log (the marker says whether it ran)"}[tried])
	fdVerdict(t, "7a (VACUUM of a closed week with no room: the process and the base hold)",
		running && restarts == 0 && !oom && !panicked && st == 200 && herr == nil && ierr == nil && badMid == 0 && started != "",
		"container running=%v (exit %d), healthz %d, panic %v, %d files not ok at integrity_check; marker of the compaction %q, main file %d -> %d bytes",
		running, exit, st, panicked, badMid, mark1, size0, size1)

	// 3. The room given back and Koncierge started again: the compaction is done, and the week shrinks.
	fdDocker("exec", fdFiller, "rm", "-f", "/data/fill")
	b.run(retention, false)
	var mark2 string
	var size2 int64
	deadline = time.Now().Add(flushWait)
	for time.Now().Before(deadline) {
		time.Sleep(15 * time.Second)
		d := b.copyOut(fmt.Sprintf("after-%d", time.Now().Unix()))
		mark2, size2 = fdCompacted(d, "2026-W46")
		if _, err := strconv.ParseInt(mark2, 10, 64); err == nil {
			break
		}
	}
	lines, _, _ = fdLogSummary()
	for _, l := range lines {
		t.Logf("fact: [compaction, log after the release] %s", l)
	}
	t.Logf("fact: [compaction] after the release: marker %q, main file of the week 46 %d bytes (%d before the compaction); %s", mark2, size2, size1, b.files())
	_, perr := strconv.ParseInt(mark2, 10, 64)
	fdVerdict(t, "7b (the compaction is done once the room is back)", perr == nil && size2 <= size1,
		"marker of the compaction %q, main file %d bytes (was %d)", mark2, size2, size1)
	b.stopKoncierge()
}

// ---- the full disk across a flush of the series ----

// TestFullDiskLong keeps the disk full across the first flush of the series (5 min after the start: the series
// live in memory until then) and across the next one, which comes after the release: what the failure of a
// flush does to the problem storage_failed and to the points that only the memory held.
func TestFullDiskLong(t *testing.T) {
	if _, err := fdDocker("image", "inspect", fdImage); err != nil {
		t.Skipf("%s is not here, and images are never pulled", fdImage)
	}
	dir, err := os.MkdirTemp("", "kc-fulldisk-")
	if err != nil {
		t.Fatal(err)
	}
	fdClean()
	t.Cleanup(func() {
		fdClean()
		os.RemoveAll(dir)
	})
	bin := fdBinary(t, dir)
	fdVolume(t, fdData, fdSize)
	fdVolume(t, fdBkSmall, "256k")
	fdVolume(t, fdBkBig, "64m")
	b := newFdBox(t, dir, bin)
	b.run(fdYAML("auth:\n  mode: none\n", ""), true) // no session: the problem is read whatever the base does
	t0 := time.Now()                                 // the collector started a few hundred ms before: its flush loop beats at t0 + 5 min
	admin := newFdSession(b.base)
	time.Sleep(2*time.Minute - time.Since(t0))
	tFill := b.fill()
	t.Logf("fact: [long] disk full at %s, %s after the start (the first flush of the series is due at 5 min)", tm(tFill), tFill.Sub(t0).Round(time.Second))

	// The stay: until a minute after the first flush; storage_failed is sampled every second.
	var (
		firstSeen    time.Time
		absentAfter  int
		samples      int
		healthFails  int
		storeErrs    = map[string]int{}
		liveFailures []string
		flushLogAt   string
	)
	stayEnd := t0.Add(5*time.Minute + 50*time.Second)
	for time.Now().Before(stayEnd) {
		time.Sleep(time.Second)
		samples++
		is, _, st, err := admin.storageIssue()
		switch {
		case err != nil || st != 200:
			liveFailures = append(liveFailures, fmt.Sprintf("issues %d %v", st, err))
		case is != nil:
			if firstSeen.IsZero() {
				firstSeen = time.Now()
			}
			storeErrs[is.Subject]++
		case !firstSeen.IsZero():
			absentAfter++
		}
		if samples%5 == 0 {
			if st, _, _, err := fdDo(http.DefaultClient, b.base, "GET", "/healthz", nil); err != nil || st != 200 {
				healthFails++
			}
			if _, st, err := admin.summary(); err != nil || st != 200 {
				liveFailures = append(liveFailures, fmt.Sprintf("summary %d %v", st, err))
			}
		}
		if flushLogAt == "" && time.Since(t0) > 5*time.Minute+10*time.Second {
			lines, _, _ := fdLogSummary()
			for _, l := range lines {
				if !strings.Contains(l, "msg=ingest") && !strings.Contains(l, "passwords") {
					flushLogAt = l
				}
			}
		}
	}
	lines, panicked, _ := fdLogSummary()
	for _, l := range lines {
		t.Logf("fact: [long, log of the stay] %s", l)
	}
	running, started, restarts, exit, oom := b.state()
	t.Logf("fact: [long] stay %s with the disk full, %d samples; storage_failed first seen %s after the filling, absent after that %d times; subjects seen %v", stayEnd.Sub(tFill).Round(time.Second), samples, delayText(firstSeen, tFill), absentAfter, storeErrs)

	// The release, then the problem is watched until a minute after the second flush (10 min after the start).
	tFree := b.free()
	t.Logf("fact: [long] space given back at %s, %s after the start", tm(tFree), tFree.Sub(t0).Round(time.Second))
	var goneAt time.Time
	var lastSeen time.Time
	watchEnd := t0.Add(10*time.Minute + 50*time.Second)
	for time.Now().Before(watchEnd) {
		time.Sleep(time.Second)
		is, _, st, err := admin.storageIssue()
		if err != nil || st != 200 {
			continue
		}
		if is != nil {
			lastSeen = time.Now()
			goneAt = time.Time{}
		} else if goneAt.IsZero() {
			goneAt = time.Now()
		}
	}
	lines, _, _ = fdLogSummary()
	for _, l := range lines {
		t.Logf("fact: [long, log at the end] %s", l)
	}
	// The points of the series: before the filling (held by the memory when the first flush failed), during.
	end := fmt.Sprint(time.Now().UnixMilli())
	st, body, _, _ := admin.do("GET", "/api/v1/clusters/small/series?kind=end&key=clickstream/0&step=15&from="+fmt.Sprint(t0.Add(-time.Minute).UnixMilli())+"&to="+end, nil)
	var ser struct {
		Points []struct {
			T int64 `json:"t"`
			V int64 `json:"v"`
		} `json:"points"`
	}
	json.Unmarshal(body, &ser)
	var before, during, after int
	for _, p := range ser.Points {
		switch ts := time.Unix(p.T, 0); {
		case ts.Before(tFill):
			before++
		case ts.Before(tFree):
			during++
		default:
			after++
		}
	}
	t.Logf("fact: [long] series end of clickstream/0 (step 15 s) read at the end: status %d, %d points: %d before the filling (%s of them expected), %d during the stay (%s expected), %d after the release",
		st, len(ser.Points), before, tFill.Sub(t0).Round(time.Second), during, tFree.Sub(tFill).Round(time.Second), after)

	_, _, _, _ = started, restarts, exit, oom
	fdVerdict(t, "L1 (alive across a flush)", running && !panicked && healthFails == 0 && len(liveFailures) == 0 && restarts == 0 && !oom,
		"running=%v restarts=%d oom=%v exit=%d, panic %v, /healthz failures %d, failed live reads %v", running, restarts, oom, exit, panicked, healthFails, liveFailures)
	fdVerdict(t, "L2 (storage_failed stays up for the whole stay)", !firstSeen.IsZero() && absentAfter == 0,
		"first seen %s after the filling, absent %d times of %d samples after that", delayText(firstSeen, tFill), absentAfter, samples)
	// I2b: after a failed flush of the series the write is tried again at each offsets cycle, so the problem falls
	// one cycle after the release (the stay went through a flush: before, it fell at the next flush, up to 5 min
	// later). The wait is one cycle, the retry itself and the second between two samples of the problem.
	fdVerdict(t, "L3 (storage_failed falls within one cycle of the release, after a flush that failed)", !goneAt.IsZero() && goneAt.Sub(tFree) <= fdCycle+1500*time.Millisecond,
		"gone %s after the release (one cycle = %s, plus 1.5 s for the retry and the sampling), last seen %s after it", delayText(goneAt, tFree), fdCycle, delayText(lastSeen, tFree))
	fdVerdict(t, "L4 (the points of before the filling are kept)", before >= int(tFill.Sub(t0)/(15*time.Second))/2,
		"%d points of clickstream/0 before the filling in the stored series (the memory held them when the first flush failed), %d during the stay, %d after", before, during, after)
}

// TestFullDiskIdle (I2e): a night without an operator, the disk full. The connections that nothing uses are closed
// after their idle time (10 minutes; here 5 s, KONCIERGE_TEST_CONN_IDLE); a database cannot be opened again on a
// full disk (its -wal and -shm files cannot be created: "disk I/O error (4874)") once another writer has taken the
// room that their deletion gave back. The connections of meta.db stay open, so that the first request after the
// silence still reads its session: it is served (before I2e: 503 auth_unavailable). About two minutes.
func TestFullDiskIdle(t *testing.T) {
	if _, err := fdDocker("image", "inspect", fdImage); err != nil {
		t.Skipf("%s is not here, and images are never pulled", fdImage)
	}
	dir, err := os.MkdirTemp("", "kc-fulldisk-")
	if err != nil {
		t.Fatal(err)
	}
	fdClean()
	t.Cleanup(func() {
		fdClean()
		os.RemoveAll(dir)
	})
	bin := fdBinary(t, dir)
	fdVolume(t, fdData, fdSize)
	fdVolume(t, fdBkSmall, "256k")
	fdVolume(t, fdBkBig, "64m")
	b := newFdBox(t, dir, bin)
	b.env = []string{"KONCIERGE_TEST_CONN_IDLE=5s"}
	b.run(fdConfig(""), true)
	admin := newFdSession(b.base)
	if st, body, _, err := admin.login(); err != nil || st != 200 {
		t.Fatalf("login: %d %v %s", st, err, body)
	}
	waitFor(t, "the first reading", 30*time.Second, func() bool {
		_, st, err := admin.summary()
		return err == nil && st == 200
	})
	time.Sleep(4 * fdCycle)
	tFill := b.fill()
	t.Logf("fact: [idle] disk full at %s (%s)", tm(tFill), b.df())
	// No request at all: the connections of the reading pool and of the collector's databases that nothing uses
	// are closed (5 s idle, the cleaner of database/sql runs every second); the collector goes on failing.
	time.Sleep(45 * time.Second)

	var failures []string
	for _, p := range []string{"clusters/small/summary", "clusters/small/issues", "clusters/small/map", "clusters/small/brokers", "clusters"} {
		st, body, d, err := admin.do("GET", "/api/v1/"+p, nil)
		t.Logf("fact: [idle] %s after the silence: %d in %s err=%v %s", p, st, d.Round(time.Millisecond), err, short(body))
		if err != nil || st != 200 {
			failures = append(failures, fmt.Sprintf("%s %d %s", p, st, short(body)))
		}
	}
	lines, panicked, _ := fdLogSummary()
	for _, l := range lines {
		t.Logf("fact: [idle, log] %s", l)
	}
	fdVerdict(t, "I1 (the session is read after a silence longer than the idle time of the connections)", len(failures) == 0 && !panicked,
		"expected 200 for the live screens and the list of clusters 45 s after the filling without any request, the connections having closed after 5 s of idleness: observed %d failures %v, panic in the log: %v", len(failures), failures, panicked)
}
