package clusters

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	connectfake "koncierge/internal/connect/fake"
	"koncierge/internal/store"
)

// connectEvents gives the events of the history of Connect, newest first.
func (r *rig) connectEvents() []store.Event {
	return r.events("connector.failed", "connector.recovered", "connector.created", "connector.deleted", "connector.config_changed", "connector.state_changed", "connect.gap")
}

func (r *rig) readAfter(d time.Duration) {
	r.clk.Advance(d)
	r.run(2) // the captures go on: they date the events
	r.c.readConnects(r.ctx, true)
}

// The first reading of a Connect cluster writes no event: it keeps what it saw, and the date from which the whole
// history is kept.
func TestTheFirstReadingOfAConnectClusterWritesNoEvent(t *testing.T) {
	f := connectfake.Demo()
	r := connectOn(t, f)
	r.c.readConnects(r.ctx, true)
	if evs := r.connectEvents(); len(evs) != 0 {
		t.Fatalf("events at the first reading: %+v", evs)
	}
	rows, read, found, err := r.c.History().ConnectStates(r.ctx, "main")
	if err != nil || !found || len(rows) != 4 || read.SinceMs == 0 || read.SinceMs != read.OkMs {
		t.Fatalf("the marks: %d rows, %+v, found=%v, %v", len(rows), read, found, err)
	}
	for _, row := range rows {
		if !strings.Contains(row.FirstState, `"tasks"`) || row.Created {
			t.Errorf("%s: %+v", row.Name, row)
		}
	}
}

// A Koncierge that restarts between two readings does not forget the state it compared with: the change is written,
// once.
func TestAChangeAcrossARestartOfKoncierge(t *testing.T) {
	f := connectfake.Demo()
	f.Heal("audit-sink")
	r := connectOn(t, f)
	r.c.readConnects(r.ctx, true)
	f.FailTask("audit-sink", 1, connectfake.FailedTrace)
	// Koncierge stops and starts again: a new journal, with nothing in memory.
	r.c.openJournals(r.clk)
	r.readAfter(31 * time.Second)
	if evs := r.events("connector.failed"); len(evs) != 1 {
		t.Fatalf("after the restart: %+v", evs)
	}
	r.readAfter(31 * time.Second)
	if evs := r.events("connector.failed"); len(evs) != 1 {
		t.Fatalf("a failure that goes on is written again: %+v", evs)
	}
	var d map[string]any
	json.Unmarshal(r.events("connector.failed")[0].Details, &d)
	after, _ := d["after"].(map[string]any)
	if tasks, _ := after["tasks"].([]any); len(tasks) != 2 || d["read_hi"] == nil || d["read_lo"] == nil {
		t.Errorf("the event does not hold the whole state: %v", d)
	}
}

// Before the first capture there is no date to give an event: nothing is written, the marks stay as they were, and the
// change is written once a capture stands.
func TestNothingIsWrittenBeforeTheFirstCapture(t *testing.T) {
	f := connectfake.Demo()
	f.Heal("audit-sink")
	r := rigWith(t, connectOnConfig(t, f))
	r.c.readConnects(r.ctx, true) // no capture yet
	f.FailTask("audit-sink", 1, connectfake.FailedTrace)
	r.clk.Advance(31 * time.Second)
	r.c.readConnects(r.ctx, true)
	rows, _, _, _ := r.c.History().ConnectStates(r.ctx, "main")
	for _, row := range rows {
		if row.Name == "audit-sink" && strings.Contains(row.State, `"FAILED"`) {
			t.Fatalf("the marks moved before the event could be written: %s", row.State)
		}
	}
	r.readAfter(31 * time.Second) // the captures come
	if evs := r.events("connector.failed"); len(evs) != 1 {
		t.Fatalf("after the first capture: %+v", evs)
	}
}

func connectOnConfig(t *testing.T, f *connectfake.Connect) string {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return fmt.Sprintf("clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    connect: [{name: main, urls: ['%s']}]\n", srv.URL)
}

// No password of a connector is in its marks, nor in the events of its history.
func TestNoSecretOfAConnectorIsInItsMarksNorItsEvents(t *testing.T) {
	f := connectfake.Demo()
	r := connectOn(t, f)
	r.c.readConnects(r.ctx, true)
	cfg, _ := f.Config("orders-source")
	cfg["batch.size"], cfg["connection.password"] = "500", "another-"+connectfake.Secret
	f.SetConfig("orders-source", cfg)
	f.FailTask("orders-source", 0, "boom (password="+connectfake.Secret+")")
	r.readAfter(31 * time.Second)
	rows, read, _, _ := r.c.History().ConnectStates(r.ctx, "main")
	all := fmt.Sprint(rows, read)
	for _, e := range r.connectEvents() {
		all += string(e.Details)
	}
	if !strings.Contains(all, "connection.password") || !strings.Contains(all, "batch.size") {
		t.Fatalf("the search proves nothing: %.300s", all)
	}
	if strings.Contains(all, connectfake.Secret) || strings.Contains(all, "another-") {
		t.Errorf("a secret is in the marks or the events: %.600s", all)
	}
	var d map[string]any
	for _, e := range r.events("connector.config_changed") {
		json.Unmarshal(e.Details, &d)
	}
	if d == nil || !strings.Contains(fmt.Sprint(d["added"]), "batch.size") || d["by"] != "outside" {
		t.Errorf("the change of configuration: %v", d)
	}
}

// A gesture done through the route (the preview, then the execution) is told by Koncierge, with the person and the
// entry of the audit trail, and never outside, even when a reading falls while it runs or just after.
func TestAGestureThroughTheRouteIsTheWorkOfKoncierge(t *testing.T) {
	f := connectfake.Demo()
	r := connectActing(t, f)
	r.apply(connectBody(actConnectorPause, "orders-source"))
	// The readings that come while the audit entry is not there yet say nothing of this connector.
	r.c.readConnects(r.ctx, true)
	if evs := r.connectEvents(); len(evs) != 0 {
		t.Fatalf("a reading within the settle wrote: %+v", evs)
	}
	rows, _, _, _ := r.c.History().ConnectStates(r.ctx, "main")
	for _, row := range rows {
		if row.Name == "orders-source" && strings.Contains(row.State, "PAUSED") {
			t.Fatalf("the marks followed the gesture: %s", row.State)
		}
	}
	r.readAfter(31 * time.Second)
	evs := r.events("connector.state_changed")
	if len(evs) != 1 {
		t.Fatalf("after the settle: %+v", r.connectEvents())
	}
	var d map[string]any
	json.Unmarshal(evs[0].Details, &d)
	audit := r.lastAudit()
	if d["by"] != "koncierge" || d["actor"] != audit.Actor || d["audit_id"] != float64(audit.ID) || evs[0].Subject != "main/orders-source" {
		t.Errorf("the author: %v (audit %+v)", d, audit)
	}
	// The same gesture, refused by Connect: it changes nothing, and what changes afterwards is not its work.
	f.Rebalance(true)
	p := r.plan(connectBody(actConnectorResume, "orders-source"))
	if status, _ := r.execute(connectBody(actConnectorResume, "orders-source"), p.Fingerprint, ""); status == 200 {
		t.Fatal("Connect refused the resume and the route answered 200")
	}
	f.Rebalance(false)
	f.SetState("orders-source", "RUNNING")
	f.SetTaskState("orders-source", 0, "RUNNING")
	f.SetTaskState("orders-source", 1, "RUNNING")
	r.readAfter(31 * time.Second)
	r.readAfter(31 * time.Second)
	evs = r.events("connector.state_changed")
	if len(evs) != 2 {
		t.Fatalf("after the change made outside: %+v", r.connectEvents())
	}
	json.Unmarshal(evs[0].Details, &d)
	if d["by"] != "outside" {
		t.Errorf("a gesture that failed explained a change: %v", d)
	}
}

// A Connect cluster that is silent for two minutes makes a gap, said when it answers again.
func TestAConnectClusterThatIsSilentMakesAGap(t *testing.T) {
	f := connectfake.Demo()
	var down atomic.Bool // read by the handler of the server, on its own goroutine
	r := connectOn(t, silentWhen(f, &down))
	r.c.readConnects(r.ctx, true)
	down.Store(true)
	for range 4 {
		r.readAfter(31 * time.Second)
	}
	down.Store(false)
	r.readAfter(31 * time.Second)
	evs := r.events("connect.gap")
	if len(evs) != 1 {
		t.Fatalf("%+v", r.connectEvents())
	}
	var d map[string]any
	json.Unmarshal(evs[0].Details, &d)
	if evs[0].Subject != "main" || d["reason"] != "unreachable" || d["duration_ms"].(float64) < 120_000 {
		t.Errorf("%s %v", evs[0].Subject, d)
	}
}

// silentWhen is a Connect that answers nothing while *down is set.
func silentWhen(h http.Handler, down *atomic.Bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			hj, _ := w.(http.Hijacker)
			conn, _, _ := hj.Hijack()
			conn.Close()
			return
		}
		h.ServeHTTP(w, r)
	})
}

// The demo of the failed task: restarted by a person, it runs for 8 seconds and fails again, before the mark of the gesture is lifted.
// It was failed before and is failed after, and the failure that follows the restart is written all the same (once), and the restart
// is told to have relapsed, after the first failure that follows it.
func TestATaskThatFailsAgainWhileTheGestureIsMarkedIsWritten(t *testing.T) {
	f := connectfake.Demo()
	r := connectActing(t, f)
	f.SetClock(r.clk.Now)
	r.apply(taskBody("audit-sink", 1)) // the poison is dated by the clock of the fake from the restart
	r.clk.Advance(9 * time.Second)     // task 1 failed again (8 s), the mark (10 s) is still on: nothing is written
	r.c.readConnects(r.ctx, true)
	if evs := r.events("connector.failed"); len(evs) != 0 {
		t.Fatalf("under the mark: %+v", evs)
	}
	r.readAfter(time.Second) // 30 s later, with the captures that date the events
	evs := r.events("connector.failed")
	if len(evs) != 1 || evs[0].Subject != "main/audit-sink" {
		t.Fatalf("after the mark: %+v", r.connectEvents())
	}
	r.readAfter(31 * time.Second)
	if evs := r.events("connector.failed"); len(evs) != 1 {
		t.Fatalf("a failure that goes on is written again: %+v", evs)
	}
	var out connectHistoryOut
	if status := r.get("/api/v1/clusters/demo/connect/main/audit-sink/history", &out); status != 200 {
		t.Fatalf("history: %d", status)
	}
	var restart *connectHistoryItem
	for i, it := range out.Items {
		if it.Action == "task.restart" {
			restart = &out.Items[i]
		}
	}
	if restart == nil || restart.Result == nil || restart.Result.Kind != resultRelapse || restart.Result.AfterMs > 60_000 {
		t.Errorf("the restart: %+v", restart)
	}
}

// A write whose answer was lost (Connect did it, and the answer did not come) is told, with the author "koncierge_unsure": the audit
// entry says the state is unknown, and the change that the gesture makes is matched with it, never told outside.
func TestAWriteWhoseAnswerWasLostIsMatchedAsAPossibleGesture(t *testing.T) {
	f := connectfake.Demo()
	r := connectActing(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Method == http.MethodPut && strings.HasSuffix(q.URL.Path, "/pause") {
			f.ServeHTTP(httptest.NewRecorder(), q) // done, and the answer is lost
			http.Error(w, "gateway", http.StatusBadGateway)
			return
		}
		f.ServeHTTP(w, q)
	}))
	p := r.plan(connectBody(actConnectorPause, "orders-source"))
	if status, _ := r.execute(connectBody(actConnectorPause, "orders-source"), p.Fingerprint, ""); status == 200 {
		t.Fatal("the answer was lost and the route says 200")
	}
	if a := r.lastAudit(); a.Action != "action.failed.connector.pause" || !strings.Contains(string(a.Details), `"state":"unknown"`) {
		t.Fatalf("the audit entry: %+v", a)
	}
	r.readAfter(31 * time.Second)
	r.readAfter(31 * time.Second)
	evs := r.events("connector.state_changed")
	if len(evs) != 1 {
		t.Fatalf("%+v", r.connectEvents())
	}
	var d map[string]any
	json.Unmarshal(evs[0].Details, &d)
	audit := r.lastAudit()
	if d["by"] != "koncierge_unsure" || d["actor"] != audit.Actor || d["audit_id"] != float64(audit.ID) {
		t.Errorf("the author: %v", d)
	}
}
