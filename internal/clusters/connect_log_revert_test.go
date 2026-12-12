package clusters

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	connectfake "koncierge/internal/connect/fake"
	"koncierge/internal/store"
)

// logSpy sees what reaches Connect: every request, and the loggers written (in order). fate answers a write: "" lets it through,
// "refuse" answers 404, "lost" cuts the answer (the write went through to the fake).
type logSpy struct {
	f      *connectfake.Connect
	mu     sync.Mutex
	puts   []string
	all    atomic.Int32
	fate   func(logger string) string
	closed atomic.Bool
	mute   atomic.Bool // Connect does not answer (502)
}

func (s *logSpy) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	s.all.Add(1)
	if s.mute.Load() {
		http.Error(w, "down", http.StatusBadGateway)
		return
	}
	if req.Method == http.MethodPut && strings.HasPrefix(req.URL.Path, "/admin/loggers/") {
		name := strings.TrimPrefix(req.URL.Path, "/admin/loggers/")
		fate := ""
		s.mu.Lock()
		if s.fate != nil {
			fate = s.fate(name)
		}
		s.puts = append(s.puts, name)
		s.mu.Unlock()
		switch fate {
		case "refuse":
			http.Error(w, `{"error_code":404,"message":"no"}`, http.StatusNotFound)
			return
		case "lost":
			s.f.ServeHTTP(httptestDiscard{}, req)
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				conn.Close()
			}
			return
		}
	}
	s.f.ServeHTTP(w, req)
}

type httptestDiscard struct{}

func (httptestDiscard) Header() http.Header         { return http.Header{} }
func (httptestDiscard) Write(b []byte) (int, error) { return len(b), nil }
func (httptestDiscard) WriteHeader(int)             {}

func (s *logSpy) written() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.puts)
}

func (s *logSpy) setFate(f func(string) string) {
	s.mu.Lock()
	s.fate = f
	s.mu.Unlock()
}

func (s *logSpy) forget() {
	s.mu.Lock()
	s.puts = nil
	s.mu.Unlock()
}

// revertRig opens a temporary level (DEBUG on logRuntime, whose descendants have their own) and gives the line.
func revertRig(t *testing.T, f *connectfake.Connect) (*rig, *logSpy, store.ConnectLog) {
	t.Helper()
	f.SetFileLevel(logRuntime, "WARN")
	f.SetFileLevel(logRuntime+".Worker", "ERROR")
	f.SetFileLevel(logRuntime+".distributed", "INFO")
	f.SetFileLevel(logRuntime+".distributed.Herder", "TRACE")
	spy := &logSpy{f: f}
	r := connectActing(t, spy)
	r.apply(logBody(logRuntime, "DEBUG", 15))
	lines, err := r.server.Store().ConnectLogsNotRendered(r.ctx, "demo", "main", "")
	if err != nil || len(lines) != 1 || lines[0].State != store.ConnectLogRunning {
		t.Fatalf("line: %+v %v", lines, err)
	}
	spy.forget()
	return r, spy, lines[0]
}

func (r *rig) attempt(line store.ConnectLog, final bool) (state, why string, err error) {
	return r.c.revertConnectLog(r.ctx, r.server.Store(), line, final, r.c.writeGuard)
}

func (r *rig) returnEntries() []store.AuditEntry {
	var out []store.AuditEntry
	for _, e := range r.audits() {
		if strings.Contains(string(e.Details), `"auto":true`) {
			out = append(out, e)
		}
	}
	return out
}

func (r *rig) lineNow(t *testing.T, id int64) store.ConnectLog {
	t.Helper()
	l, err := r.server.Store().ConnectLogByID(r.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestConnectLogRevertPutsTheLevelsBackShortestFirst(t *testing.T) {
	r, spy, line := revertRig(t, connectfake.Demo())
	state, why, err := r.attempt(line, false)
	if state != store.ConnectLogDone || err != nil {
		t.Fatalf("attempt: %q %q %v", state, why, err)
	}
	want := []string{logRuntime, logRuntime + ".Worker", logRuntime + ".distributed", logRuntime + ".distributed.Herder"}
	if got := spy.written(); !slices.Equal(got, want) {
		t.Errorf("written %v, want %v", got, want)
	}
	for name, level := range map[string]string{logRuntime: "WARN", logRuntime + ".Worker": "ERROR", logRuntime + ".distributed": "INFO", logRuntime + ".distributed.Herder": "TRACE"} {
		if got := logLevelAt(t, r, name); got != level {
			t.Errorf("%s: %s, want %s", name, got, level)
		}
	}
	l := r.lineNow(t, line.ID)
	es := r.returnEntries()
	if l.State != store.ConnectLogDone || l.RevertAudit == 0 || len(es) != 1 || es[0].Action != "action.connector.log" || es[0].Actor != line.Author || es[0].ID != l.RevertAudit {
		t.Errorf("line %+v entries %+v", l, es)
	}
}

func TestConnectLogRevertWorkerRestartedIsWrittenAgainOnBoth(t *testing.T) {
	f := connectfake.Demo()
	f.RestartWorker("second:8083") // a second worker, known before the level is set
	r, spy, line := revertRig(t, f)
	host := strings.TrimPrefix(r.c.connectNamed("main").cfg.URLs[0], "http://")
	f.RestartWorker(host) // the one that answers restarts: it is back to its file, the other is still at DEBUG
	if got, _ := f.Level("second:8083", logRuntime); got != "DEBUG" {
		t.Fatalf("second worker: %s", got)
	}
	if state, _, err := r.attempt(line, false); state != store.ConnectLogDone || err != nil {
		t.Fatalf("attempt: %q %v", state, err)
	}
	for _, h := range []string{host, "second:8083"} {
		if got, _ := f.Level(h, logRuntime); got != "WARN" {
			t.Errorf("%s: %s", h, got)
		}
	}
	if len(spy.written()) == 0 {
		t.Error("nothing written")
	}
}

func TestConnectLogRevertThirdPartyLevelIsLeftAlone(t *testing.T) {
	r, spy, line := revertRig(t, connectfake.Demo())
	if err := r.c.connectNamed("main").client.SetLogger(r.ctx, logRuntime, "ERROR"); err != nil {
		t.Fatal(err)
	}
	spy.forget()
	state, _, err := r.attempt(line, false)
	if state != store.ConnectLogChanged || err != nil || len(spy.written()) != 0 {
		t.Errorf("state %q err %v written %v", state, err, spy.written())
	}
	if l := r.lineNow(t, line.ID); l.State != store.ConnectLogChanged || l.EndedMs == 0 || l.RevertAudit != 0 {
		t.Errorf("line %+v", l)
	}
	if es := r.returnEntries(); len(es) != 0 {
		t.Errorf("entries %+v", es)
	}
}

func TestConnectLogRevertClosedClusterTouchesNothing(t *testing.T) {
	r, spy, line := revertRig(t, connectfake.Demo())
	r.c.Cfg.Actions.Enabled = false
	before := spy.all.Load()
	state, why, err := r.attempt(line, false)
	if state != revertWaits || why != waitClosed || err == nil || spy.all.Load() != before {
		t.Errorf("state %q why %q err %v requests %d", state, why, err, spy.all.Load()-before)
	}
	if l := r.lineNow(t, line.ID); l.State != store.ConnectLogRunning {
		t.Errorf("line %+v", l)
	}
	// The time is over: it ends failed, still without a request.
	if state, _, _ := r.attempt(line, true); state != store.ConnectLogFailed || spy.all.Load() != before || len(r.returnEntries()) != 0 {
		t.Errorf("final: %q requests %d", state, spy.all.Load()-before)
	}
}

func TestConnectLogRevertGuardLiftedBetweenTwoWrites(t *testing.T) {
	r, spy, line := revertRig(t, connectfake.Demo())
	calls := 0
	guard := func() error {
		calls++
		if calls == 3 { // the first, before the reading; the second, before the logger; the third, before its first descendant
			return errors.New("the cluster is closed to actions")
		}
		return nil
	}
	state, why, err := r.c.revertConnectLog(r.ctx, r.server.Store(), line, false, guard)
	if state != revertWaits || why != waitPartial || err == nil {
		t.Fatalf("attempt: %q %q %v", state, why, err)
	}
	if got := spy.written(); !slices.Equal(got, []string{logRuntime}) {
		t.Errorf("written %v", got)
	}
	l := r.lineNow(t, line.ID)
	if l.State != store.ConnectLogRunning || l.Tries != 1 || l.RevertAudit == 0 {
		t.Errorf("line %+v", l)
	}
	// The next attempt reads the table again (the logger is back at its original level), finishes, and the entry is the same.
	if state, _, err := r.attempt(l, false); state != store.ConnectLogDone || err != nil {
		t.Fatalf("second attempt: %q %v", state, err)
	}
	if es := r.returnEntries(); len(es) != 1 || es[0].ID != l.RevertAudit || es[0].Action != "action.connector.log" {
		t.Errorf("entries %+v", es)
	}
}

func TestConnectLogRevertWritesNothingWhenTheJournalRefuses(t *testing.T) {
	r, spy, line := revertRig(t, connectfake.Demo())
	if _, err := r.server.Store().Meta.Exec(`CREATE TRIGGER no_audit BEFORE INSERT ON audit BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	state, why, err := r.attempt(line, false)
	if state != revertWaits || why != waitJournal || err == nil || len(spy.written()) != 0 {
		t.Errorf("state %q why %q err %v written %v", state, why, err, spy.written())
	}
	if l := r.lineNow(t, line.ID); l.State != store.ConnectLogRunning || l.RevertAudit != 0 {
		t.Errorf("line %+v", l)
	}
}

// Past due_ms + 24 h the return writes nothing, even with every guard green: it fails before any contact with Connect (the rule is a button).
func TestConnectLogRevertTimeOverFailsBeforeAnyContact(t *testing.T) {
	r, spy, line := revertRig(t, connectfake.Demo())
	before := spy.all.Load()
	state, _, err := r.attempt(line, true)
	l := r.lineNow(t, line.ID)
	if state != store.ConnectLogFailed || err != nil || spy.all.Load() != before || len(spy.written()) != 0 || l.State != store.ConnectLogFailed || l.EndedMs == 0 || l.Error == "" {
		t.Errorf("state %q err %v requests %d written %v line %+v", state, err, spy.all.Load()-before, spy.written(), l)
	}
}

// 11a: the line worked on is the one of the base: a stale copy (no entry yet) does not begin a second entry of the journal.
func TestConnectLogRevertWorksOnTheLineOfTheBase(t *testing.T) {
	r, spy, line := revertRig(t, connectfake.Demo())
	spy.setFate(func(name string) string {
		if name == logRuntime+".distributed" {
			return "refuse"
		}
		return ""
	})
	if state, _, _ := r.attempt(line, false); state != revertWaits {
		t.Fatalf("first attempt: %q", state)
	}
	spy.setFate(nil)
	if state, _, err := r.attempt(line, false); state != store.ConnectLogDone || err != nil {
		t.Fatalf("second attempt with the stale line: %q %v", state, err)
	}
	if es := r.returnEntries(); len(es) != 1 {
		t.Errorf("one entry for the whole return, got %+v", es)
	}
}

// 11b: the entry is finished before the line is: when it cannot be, the line is left running, not done with an entry "started" for ever.
func TestConnectLogRevertEntryNotFinishedLeavesTheLine(t *testing.T) {
	r, _, line := revertRig(t, connectfake.Demo())
	if _, err := r.server.Store().Meta.Exec(`CREATE TRIGGER no_finish BEFORE UPDATE ON audit BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	state, _, err := r.attempt(line, false)
	if state != revertWaits || err == nil {
		t.Errorf("state %q err %v", state, err)
	}
	if l := r.lineNow(t, line.ID); l.State != store.ConnectLogRunning || l.EndedMs != 0 {
		t.Errorf("line %+v", l)
	}
}

func TestConnectLogRevertRefusedDescendantAndLostAnswer(t *testing.T) {
	r, spy, line := revertRig(t, connectfake.Demo())
	spy.setFate(func(name string) string {
		if name == logRuntime+".distributed" {
			return "refuse"
		}
		return ""
	})
	state, why, err := r.attempt(line, false)
	if state != revertWaits || why != waitPartial || err == nil || !strings.Contains(err.Error(), ".distributed:") {
		t.Fatalf("attempt: %q %q %v", state, why, err)
	}
	// The others went on: the refused one is the only one left, and the line is not said finished.
	if got := spy.written(); len(got) != 4 {
		t.Errorf("written %v", got)
	}
	l := r.lineNow(t, line.ID)
	if l.State != store.ConnectLogRunning || l.Tries != 1 || !strings.Contains(l.Error, ".distributed:") {
		t.Errorf("line %+v", l)
	}
	// The second attempt goes on after what the first put back (the logger and two descendants are not written again): only the refused
	// one is. Its answer is lost: it went through, the attempt does not say so; the one after finishes without a write.
	spy.forget()
	spy.setFate(func(name string) string {
		if name == logRuntime+".distributed" {
			return "lost"
		}
		return ""
	})
	if state, _, _ := r.attempt(r.lineNow(t, line.ID), false); state != revertWaits {
		t.Fatalf("lost answer: %q", state)
	}
	if got := spy.written(); !slices.Equal(got, []string{logRuntime + ".distributed"}) {
		t.Errorf("second attempt wrote %v", got)
	}
	spy.setFate(nil)
	l = r.lineNow(t, line.ID)
	if state, _, err := r.attempt(l, false); state != store.ConnectLogDone || err != nil {
		t.Fatalf("last attempt: %q %v", state, err)
	}
	if es := r.returnEntries(); len(es) != 1 {
		t.Errorf("one entry for the whole return, got %+v", es)
	}
}

func TestConnectLogRevertAddressesChangedAbandons(t *testing.T) {
	r, spy, line := revertRig(t, connectfake.Demo())
	line.Addresses = "0000000000000000"
	state, _, err := r.attempt(line, false)
	if state != store.ConnectLogAbandoned || err != nil || len(spy.written()) != 0 {
		t.Errorf("state %q err %v written %v", state, err, spy.written())
	}
	if l := r.lineNow(t, line.ID); l.State != store.ConnectLogAbandoned {
		t.Errorf("line %+v", l)
	}
}

// The route connect-health says the levels not rendered from the store: three calls, zero request more to Connect, and a line that is
// due says what holds it.
func TestConnectLogRouteSaysTheLevelsInProgress(t *testing.T) {
	f := connectfake.Demo()
	h := newPathCounter(f)
	r := connectActing(t, h)
	r.apply(logBody(logRuntime, "DEBUG", 15))
	r.c.ReadConnectNow(r.ctx)
	total := func() int { return h.count("/connectors") + h.count("/admin/loggers") + h.count("/health") }
	before := total()
	var out connectHealthOut
	for i := 0; i < 3; i++ {
		if st := r.get("/api/v1/clusters/demo/connect-health", &out); st != 200 {
			t.Fatalf("status %d", st)
		}
	}
	if n := total(); n != before {
		t.Errorf("the route asked Connect %d times", n-before)
	}
	lv := out.Clusters[0].Levels
	if len(lv) != 1 || lv[0].Logger != logRuntime || lv[0].Level != "DEBUG" || lv[0].Before == "" || lv[0].State != store.ConnectLogRunning || lv[0].Wait != "" || lv[0].Author == "" {
		t.Fatalf("levels: %+v", lv)
	}
	r.clk.Set(time.UnixMilli(lv[0].DueMs).Add(time.Minute))
	r.get("/api/v1/clusters/demo/connect-health", &out)
	if w := out.Clusters[0].Levels[0].Wait; w != "" {
		// Past its due date, Connect answering and the cluster open: nothing holds the line, the loop puts it back at its next turn.
		t.Errorf("wait: %q", w)
	}
}

// A line abandoned in the last day is still said (its level may be there), one older is not; a store that cannot be read is "not read",
// not an empty list; a due line says the journal refused it or that a write failed.
func TestConnectLogRouteSaysAbandonedUnreadAndTheWaits(t *testing.T) {
	r, _, line := revertRig(t, connectfake.Demo())
	st := r.server.Store()
	get := func() connectHealthCluster {
		var out connectHealthOut
		if s := r.get("/api/v1/clusters/demo/connect-health", &out); s != 200 {
			t.Fatalf("status %d", s)
		}
		return out.Clusters[0]
	}
	r.clk.Set(time.UnixMilli(line.DueMs).Add(time.Minute))
	// The journal refuses: the loop says it.
	trig := `CREATE TRIGGER no_audit BEFORE INSERT ON audit BEGIN SELECT RAISE(ABORT, 'disk full'); END`
	if _, err := st.Meta.Exec(trig); err != nil {
		t.Fatal(err)
	}
	r.reg.connectLogTurn(r.ctx, r.c, "main")
	if c := get(); !c.LevelsRead || len(c.Levels) != 1 || c.Levels[0].Wait != waitJournal {
		t.Errorf("journal: %+v", c)
	}
	if _, err := st.Meta.Exec(`DROP TRIGGER no_audit`); err != nil {
		t.Fatal(err)
	}
	// A write that failed: tries and error, the line stays.
	l := r.lineNow(t, line.ID)
	l.Tries, l.Error = 1, "a.b: refused"
	if err := st.UpdateConnectLog(r.ctx, l); err != nil {
		t.Fatal(err)
	}
	r.c.logWaits.Delete(line.ID)
	if c := get(); len(c.Levels) != 1 || c.Levels[0].Wait != waitPartial {
		t.Errorf("partial: %+v", c.Levels)
	}
	// Abandoned: said for a day, then gone.
	now := r.clk.Now().UnixMilli()
	l.State, l.EndedMs = store.ConnectLogAbandoned, now
	if err := st.UpdateConnectLog(r.ctx, l); err != nil {
		t.Fatal(err)
	}
	if c := get(); len(c.Levels) != 1 || c.Levels[0].State != store.ConnectLogAbandoned || c.Levels[0].Wait != "" {
		t.Errorf("abandoned: %+v", c.Levels)
	}
	r.clk.Set(time.UnixMilli(now).Add(25 * time.Hour))
	if c := get(); len(c.Levels) != 0 || !c.LevelsRead {
		t.Errorf("abandoned a day ago: %+v", c)
	}
	// The store cannot be read: not read, never "none".
	if _, err := st.Meta.Exec(`ALTER TABLE connect_log RENAME TO connect_log_off`); err != nil {
		t.Fatal(err)
	}
	if c := get(); c.LevelsRead || len(c.Levels) != 0 {
		t.Errorf("store unreadable: %+v", c)
	}
}
