package clusters

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	connectfake "koncierge/internal/connect/fake"
)

func logBody(logger, level string, minutes int) actionBody {
	return actionBody{Kind: actConnectorLog, Connect: "main", Logger: logger, LogLevel: level, Minutes: minutes}
}

func TestConnectorLogPreviewReadsTheLevelsAndBlocks(t *testing.T) {
	f := connectfake.Demo()
	f.SetFileLevel("org.apache.kafka.connect.runtime", "WARN")
	f.SetFileLevel("org.apache.kafka.connect.runtime.Worker", "DEBUG")
	r := connectActing(t, f)

	p := r.plan(logBody("org.apache.kafka.connect.runtime", "DEBUG", 15))
	if len(p.Blockers) != 0 || p.Target != "main" || p.Kind != actConnectorLog || p.Fingerprint == "" || !p.warns("log_content") {
		t.Fatalf("plan: %+v %+v", p.Blockers, p.Warnings)
	}
	if !strings.Contains(string(p.Before), `"level":"WARN"`) || !strings.Contains(string(p.Before), "Worker") || !strings.Contains(string(p.After), `"minutes":15`) {
		t.Errorf("before %s after %s", p.Before, p.After)
	}
	for name, c := range map[string]struct {
		b    actionBody
		code string
	}{
		"root":      {logBody("root", "DEBUG", 5), "root_logger"},
		"no change": {logBody("org.apache.kafka.connect.runtime", "WARN", 5), "no_change"},
	} {
		if p := r.plan(c.b); !p.blockedBy(c.code) {
			t.Errorf("%s: %+v", name, p.Blockers)
		}
	}
	for name, b := range map[string]actionBody{
		"no logger":      logBody("", "DEBUG", 5),
		"dot logger":     logBody(".", "DEBUG", 5),
		"dot dot logger": logBody(" .. ", "DEBUG", 5),
		"bad level":      logBody("a.b", "LOUD", 5),
		"bad minutes":    logBody("a.b", "DEBUG", 7),
		"no minutes":     logBody("a.b", "DEBUG", 0),
		"with connector": {Kind: actConnectorLog, Connect: "main", Connector: "x", Logger: "a.b", LogLevel: "DEBUG", Minutes: 5},
	} {
		if status, _ := r.post("/api/v1/clusters/demo/actions/plan", b); status != 400 {
			t.Errorf("%s: %d", name, status)
		}
	}
	if status, _ := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actTopicCreate, Topic: "x", Partitions: 1, Replication: 1, Logger: "a"}); status != 400 {
		t.Errorf("logger on another kind: %d", status)
	}
}

func TestConnectorLogNameIsCleanedBeforeItIsRead(t *testing.T) {
	f := connectfake.Demo()
	f.SetFileLevel(logRuntime, "WARN")
	r := connectActing(t, f)
	if p := r.plan(logBody("ROOT", "DEBUG", 5)); !p.blockedBy("root_logger") {
		t.Errorf("ROOT is the root logger: %+v", p.Blockers)
	}
	p := r.plan(logBody("  "+logRuntime+" ", "DEBUG", 5))
	if !strings.Contains(string(p.Before), `"logger":"`+logRuntime+`"`) || !strings.Contains(string(p.Before), `"level":"WARN"`) {
		t.Errorf("a name with spaces is read as its trimmed form: %s", p.Before)
	}
	if status, out := r.execute(logBody("  "+logRuntime+" ", "DEBUG", 5), p.Fingerprint, ""); status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	if logLevelAt(t, r, logRuntime) != "DEBUG" {
		t.Error("the trimmed logger was not set")
	}
}

func TestConnectorLogUnknownOrOldVersionIsUnsupported(t *testing.T) {
	for _, v := range []string{"3.6.1", ""} {
		f := connectfake.Demo()
		f.SetVersion(v)
		r := connectActing(t, f)
		if p := r.plan(logBody("a.b", "DEBUG", 5)); !p.blockedBy("unsupported") {
			t.Errorf("version %q: %+v", v, p.Blockers)
		}
	}
}

const logRuntime = "org.apache.kafka.connect.runtime"

func logLevelAt(t *testing.T, r *rig, logger string) string {
	t.Helper()
	// A plan reads the levels live: the level it shows is the one at Connect.
	p := r.plan(logBody(logger, "TRACE", 5))
	var v connectLogView
	if err := json.Unmarshal(p.Before, &v); err != nil {
		t.Fatal(err)
	}
	return v.Level
}

func TestConnectorLogSetsTheLevelThenClosesIt(t *testing.T) {
	f := connectfake.Demo()
	f.SetFileLevel(logRuntime, "WARN")
	f.SetFileLevel(logRuntime+".Worker", "DEBUG")
	f.SetFileLevel(logRuntime+".distributed", "ERROR")
	r := connectActing(t, f)
	open := logBody(logRuntime, "TRACE", 30)

	p := r.plan(open)
	status, out := r.execute(open, p.Fingerprint, "")
	if status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	if logLevelAt(t, r, logRuntime) != "TRACE" || logLevelAt(t, r, logRuntime+".Worker") != "TRACE" {
		t.Error("the level was not set on the logger and its descendants")
	}
	lines, err := r.server.Store().ConnectLogsNotRendered(r.ctx, "demo", "main", "")
	if err != nil || len(lines) != 1 {
		t.Fatalf("lines: %+v %v", lines, err)
	}
	l := lines[0]
	if l.State != "running" || l.Before != "WARN" || l.Level != "TRACE" || l.Audit == 0 || l.DueMs != l.FromMs+30*60_000 || l.Author == "" ||
		!strings.Contains(l.Children, "Worker") || strings.Contains(l.Addresses, "http") {
		t.Errorf("line: %+v", l)
	}
	started := 0
	for _, e := range r.audits() {
		if e.Action == "action.connector.log" {
			started++
		}
	}
	if started != 1 {
		t.Errorf("audit: %d entries", started)
	}

	// Another level on the same logger, a descendant or the ancestor: overlap.
	for _, name := range []string{logRuntime, logRuntime + ".Worker", "org.apache.kafka.connect"} {
		if p := r.plan(logBody(name, "ERROR", 5)); !p.blockedBy("overlap") {
			t.Errorf("%s: %+v", name, p.Blockers)
		}
	}
	// minutes does not go with the closure.
	if status, _ := r.post("/api/v1/clusters/demo/actions/plan", logBody(logRuntime, "WARN", 5)); status != 400 {
		t.Errorf("closure with minutes: %d", status)
	}

	// The closure: the original level, no minutes; the descendants come back as they were, the line is done with the entry.
	closing := logBody(logRuntime, "WARN", 0)
	cp := r.plan(closing)
	if len(cp.Blockers) != 0 || !strings.Contains(string(cp.After), `"closes"`) {
		t.Fatalf("closing plan: %+v %s", cp.Blockers, cp.After)
	}
	// The preview gives back what the line holds (the descendants read TRACE now).
	var shown connectLogView
	if err := json.Unmarshal(cp.After, &shown); err != nil || len(shown.Own) != 2 || shown.Own[0].Level != "DEBUG" || shown.Own[1].Level != "ERROR" {
		t.Errorf("closing preview: %+v %v", shown.Own, err)
	}
	if status, out := r.execute(closing, cp.Fingerprint, ""); status != 200 {
		t.Fatalf("close: %d %s", status, out)
	}
	if logLevelAt(t, r, logRuntime) != "WARN" || logLevelAt(t, r, logRuntime+".Worker") != "DEBUG" || logLevelAt(t, r, logRuntime+".distributed") != "ERROR" {
		t.Error("the levels are not back")
	}
	if rest, _ := r.server.Store().ConnectLogsNotRendered(r.ctx, "demo", "main", ""); len(rest) != 0 {
		t.Errorf("not rendered: %+v", rest)
	}
	done, err := r.server.Store().ConnectLogByID(r.ctx, l.ID)
	if err != nil || done.State != "done" || done.RevertAudit == 0 || done.RevertAudit == done.Audit {
		t.Errorf("done: %+v %v", done, err)
	}
}

func TestConnectorLogClosesALineThatFailed(t *testing.T) {
	f := connectfake.Demo()
	f.SetFileLevel(logRuntime, "WARN")
	r := connectActing(t, f)
	open := logBody(logRuntime, "DEBUG", 5)
	r.apply(open)
	lines, _ := r.server.Store().ConnectLogsNotRendered(r.ctx, "demo", "main", "")
	lines[0].State, lines[0].Error = "failed", "Connect did not answer"
	if err := r.server.Store().UpdateConnectLog(r.ctx, lines[0]); err != nil {
		t.Fatal(err)
	}
	closing := logBody(logRuntime, "WARN", 0)
	if p := r.plan(open); !p.blockedBy("overlap") {
		t.Errorf("a failed line is still not rendered: %+v", p.Blockers)
	}
	r.apply(closing)
	if got, _ := r.server.Store().ConnectLogByID(r.ctx, lines[0].ID); got.State != "done" || got.Error != "" {
		t.Errorf("after the closure: %+v", got)
	}
}

// A closure that Connect refuses leaves the line as it was (the loop goes on putting it back): only the tries and the error change.
func TestConnectorLogFailedClosureKeepsTheStateOfTheLine(t *testing.T) {
	f := connectfake.Demo()
	f.SetFileLevel(logRuntime, "WARN")
	var refuse atomic.Bool
	r := connectActing(t, writesBy(f, func(w http.ResponseWriter, req *http.Request) {
		if refuse.Load() {
			http.Error(w, `{"error_code":500,"message":"down"}`, http.StatusInternalServerError)
			return
		}
		f.ServeHTTP(w, req)
	}))
	r.apply(logBody(logRuntime, "DEBUG", 5))
	lines, _ := r.server.Store().ConnectLogsNotRendered(r.ctx, "demo", "main", "")
	if len(lines) != 1 {
		t.Fatalf("lines %+v", lines)
	}
	was := lines[0]
	closing := logBody(logRuntime, "WARN", 0)
	cp := r.plan(closing)
	refuse.Store(true)
	if status, _ := r.execute(closing, cp.Fingerprint, ""); status == 200 {
		t.Fatal("a refused closure was answered as done")
	}
	got, err := r.server.Store().ConnectLogByID(r.ctx, was.ID)
	if err != nil || got.State != was.State || got.EndedMs != 0 || got.Tries != was.Tries+1 || got.Error == "" || got.RevertAudit != was.RevertAudit {
		t.Errorf("was %+v, now %+v %v", was, got, err)
	}
	if rest, _ := r.server.Store().ConnectLogsNotRendered(r.ctx, "demo", "main", ""); len(rest) != 1 {
		t.Errorf("the line must still be followed: %+v", rest)
	}
}

// 11c: the closure finishes the entry of an automatic return that was begun, instead of overwriting its number.
func TestConnectorLogClosureFinishesTheBegunReturnEntry(t *testing.T) {
	f := connectfake.Demo()
	f.SetFileLevel(logRuntime, "WARN")
	r := connectActing(t, f)
	r.apply(logBody(logRuntime, "DEBUG", 5))
	lines, _ := r.server.Store().ConnectLogsNotRendered(r.ctx, "demo", "main", "")
	old, err := r.server.Store().AuditBegin(r.ctx, "anonymous", "action.started.connector.log", "demo/main", map[string]any{"auto": true, "state": "started"})
	if err != nil {
		t.Fatal(err)
	}
	lines[0].RevertAudit = old
	if err := r.server.Store().UpdateConnectLog(r.ctx, lines[0]); err != nil {
		t.Fatal(err)
	}
	r.apply(logBody(logRuntime, "WARN", 0))
	e, err := r.server.Store().AuditByID(r.ctx, old)
	if err != nil || e.Action == "action.started.connector.log" {
		t.Errorf("the begun entry is left started: %+v %v", e, err)
	}
}

// writesBy wraps the fake of Connect: a PUT on the loggers is answered by write, the rest by the fake.
func writesBy(f *connectfake.Connect, write http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodPut && strings.HasPrefix(req.URL.Path, "/admin/loggers/") {
			write(w, req)
			return
		}
		f.ServeHTTP(w, req)
	})
}

func TestConnectorLogRefusedByConnectLeavesNoLineInProgress(t *testing.T) {
	f := connectfake.Demo()
	r := connectActing(t, writesBy(f, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error_code":404,"message":"invalid log level"}`, http.StatusNotFound)
	}))
	body := logBody(logRuntime, "DEBUG", 5)
	p := r.plan(body)
	if status, _ := r.execute(body, p.Fingerprint, ""); status == 200 {
		t.Fatal("a refused write was answered as done")
	}
	if lines, _ := r.server.Store().ConnectLogsNotRendered(r.ctx, "demo", "main", ""); len(lines) != 0 {
		t.Errorf("a line is in progress: %+v", lines)
	}
	// The logger is free again: the same level is previewed without overlap.
	if p := r.plan(body); p.blockedBy("overlap") {
		t.Errorf("overlap after a refusal: %+v", p.Blockers)
	}
}

func TestConnectorLogLostAnswerKeepsTheLine(t *testing.T) {
	f := connectfake.Demo()
	r := connectActing(t, writesBy(f, func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			conn.Close() // the answer never comes
		}
	}))
	body := logBody(logRuntime, "DEBUG", 5)
	p := r.plan(body)
	if status, _ := r.execute(body, p.Fingerprint, ""); status == 200 {
		t.Fatal("a lost answer was answered as done")
	}
	lines, _ := r.server.Store().ConnectLogsNotRendered(r.ctx, "demo", "main", "")
	if len(lines) != 1 || lines[0].State != "preparing" {
		t.Fatalf("the line must stay for the return to look at: %+v", lines)
	}
	if p := r.plan(body); !p.blockedBy("overlap") {
		t.Errorf("a second level on the logger: %+v", p.Blockers)
	}
}

func TestConnectorLogServerErrorIsNotARefusal(t *testing.T) {
	f := connectfake.Demo()
	r := connectActing(t, writesBy(f, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error_code":500,"message":"boom"}`, http.StatusInternalServerError)
	}))
	body := logBody(logRuntime, "DEBUG", 5)
	p := r.plan(body)
	if status, _ := r.execute(body, p.Fingerprint, ""); status == 200 {
		t.Fatal("a 500 was answered as done")
	}
	lines, _ := r.server.Store().ConnectLogsNotRendered(r.ctx, "demo", "main", "")
	if len(lines) != 1 || lines[0].State != "preparing" {
		t.Fatalf("a 500 may have been applied: the line stays preparing: %+v", lines)
	}
}

func TestConnectorLogBrokersMuteStillPlans(t *testing.T) {
	if readsTopology(actConnectorLog) {
		t.Error("connector.log reads the topology: it would refuse with the brokers silent")
	}
	f := connectfake.Demo()
	f.SetFileLevel(logRuntime, "WARN")
	r := connectActing(t, f)
	topo, err := r.c.src.Topology(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range topo.Brokers {
		if err := r.sim.BrokerDown(b.ID); err != nil {
			t.Fatal(err)
		}
	}
	if p := r.plan(logBody(logRuntime, "DEBUG", 5)); len(p.Blockers) != 0 || p.Fingerprint == "" {
		t.Errorf("every broker down, the plan of a level of Connect is not about them: %+v", p.Blockers)
	}
}

// step 13d: the cases of the plan that the first tests did not cover.

func TestConnectorLogMoreThanFiftyOwnLevelsBlocks(t *testing.T) {
	f := connectfake.Demo()
	f.SetFileLevel(logRuntime, "WARN")
	for i := 0; i < 51; i++ {
		f.SetFileLevel(fmt.Sprintf("%s.c%02d", logRuntime, i), "DEBUG")
	}
	r := connectActing(t, f)
	if p := r.plan(logBody(logRuntime, "ERROR", 5)); !p.blockedBy("too_many_levels") {
		t.Errorf("51 descendants: %+v", p.Blockers)
	}
}

func TestConnectorLogRefusedAuditWritesNothing(t *testing.T) {
	f := connectfake.Demo()
	f.SetFileLevel(logRuntime, "WARN")
	r := connectActing(t, f)
	body := logBody(logRuntime, "DEBUG", 5)
	p := r.plan(body)
	if _, err := r.server.Store().Meta.Exec(`CREATE TRIGGER no_audit BEFORE INSERT ON audit BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	if status, _ := r.execute(body, p.Fingerprint, ""); status == 200 {
		t.Fatal("answered as done without an entry of the journal")
	}
	if lines, _ := r.server.Store().ConnectLogsNotRendered(r.ctx, "demo", "main", ""); len(lines) != 0 {
		t.Errorf("a line was written: %+v", lines)
	}
	if got := logLevelAt(t, r, logRuntime); got != "WARN" {
		t.Errorf("Connect was written: %s", got)
	}
}

// An approval that comes late: the deadline counts from the execution, the author of the line is the one who asked.
func TestConnectorLogLateApprovalCountsFromTheExecution(t *testing.T) {
	f := connectfake.Demo()
	f.SetFileLevel(logRuntime, "WARN")
	r := newConnectApprovalRig(t, f)
	r.mustCluster("k").readConnects(t.Context(), true)
	req := r.accepted(r.alice, "k", logBody(logRuntime, "DEBUG", 15), "")
	r.clk.Advance(2 * time.Hour)
	approvedAt := r.clk.Now().UnixMilli()
	if status, out := r.approve(r.carol, "k", req.ID, ""); status != 200 {
		t.Fatalf("approve: %d %s", status, out)
	}
	lines, err := r.st.ConnectLogsNotRendered(t.Context(), "k", "main", "")
	if err != nil || len(lines) != 1 {
		t.Fatalf("lines: %+v %v", lines, err)
	}
	if l := lines[0]; l.Author != "alice" || l.FromMs != approvedAt || l.DueMs != approvedAt+15*60_000 {
		t.Errorf("line: author %q from %d due %d, approved at %d", l.Author, l.FromMs, l.DueMs, approvedAt)
	}
}
