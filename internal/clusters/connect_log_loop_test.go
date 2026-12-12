package clusters

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	connectfake "koncierge/internal/connect/fake"
	"koncierge/internal/store"
)

// startLoop runs the loop of the Connect cluster main on the manual clock, and stops it with the test.
func startLoop(t *testing.T, r *rig) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(r.ctx)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		r.reg.followConnectLog(ctx, r.c, "main")
	}()
	var once sync.Once
	stop = func() { once.Do(func() { cancel(); wg.Wait() }) }
	t.Cleanup(stop)
	return stop
}

// settle waits for the line to reach a state (the loop runs on its own thread).
func (r *rig) settle(t *testing.T, id int64, want string) store.ConnectLog {
	t.Helper()
	var l store.ConnectLog
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		l = r.lineNow(t, id)
		if l.State == want {
			return l
		}
	}
	t.Fatalf("the line stays %q, want %q: %+v", l.State, want, l)
	return l
}

// tick lets the loop go to its next step: it waits for it on the clock, then moves the clock.
func (r *rig) tick(d time.Duration) {
	r.clk.BlockUntil(1)
	r.clk.Advance(d)
}

func TestConnectLogLoopDuePassedDuringAStopIsDoneAtTheStart(t *testing.T) {
	r, spy, line := revertRig(t, connectfake.Demo())
	r.clk.Set(time.UnixMilli(line.DueMs).Add(time.Minute)) // Koncierge was stopped over the date
	startLoop(t, r)
	r.settle(t, line.ID, store.ConnectLogDone)
	if got := logLevelAt(t, r, logRuntime); got != "WARN" || len(spy.written()) != 4 {
		t.Errorf("level %s written %v", got, spy.written())
	}
}

func TestConnectLogLoopWaitsForTheDateThenPutsBack(t *testing.T) {
	r, spy, line := revertRig(t, connectfake.Demo())
	startLoop(t, r)
	r.clk.BlockUntil(1) // the first turn is made
	r.tick(connectEvery)
	r.clk.BlockUntil(1)
	if l := r.lineNow(t, line.ID); l.State != store.ConnectLogRunning || len(spy.written()) != 0 {
		t.Fatalf("before the date: %+v written %v", l, spy.written())
	}
	r.clk.Set(time.UnixMilli(line.DueMs).Add(time.Second))
	r.tick(0)
	r.settle(t, line.ID, store.ConnectLogDone)
}

func TestConnectLogLoopPreparingAtRestartIsPutBack(t *testing.T) {
	r, _, line := revertRig(t, connectfake.Demo())
	line.State = store.ConnectLogPreparing // the process stopped between the line and the answer
	if err := r.server.Store().UpdateConnectLog(r.ctx, line); err != nil {
		t.Fatal(err)
	}
	r.clk.Set(time.UnixMilli(line.DueMs).Add(time.Second))
	startLoop(t, r)
	r.settle(t, line.ID, store.ConnectLogDone)
}

func TestConnectLogLoopMuteConnectThenBack(t *testing.T) {
	r, spy, line := revertRig(t, connectfake.Demo())
	spy.mute.Store(true)
	r.clk.Set(time.UnixMilli(line.DueMs).Add(time.Second))
	startLoop(t, r)
	r.clk.BlockUntil(1) // a turn was made, and left the line
	if l := r.lineNow(t, line.ID); l.State != store.ConnectLogRunning || l.RevertAudit != 0 || len(spy.written()) != 0 {
		t.Fatalf("mute: %+v written %v", l, spy.written())
	}
	spy.mute.Store(false)
	r.tick(connectEvery)
	r.settle(t, line.ID, store.ConnectLogDone)
}

func TestConnectLogLoopGivesUpTwentyFourHoursAfterTheDueDate(t *testing.T) {
	r, spy, line := revertRig(t, connectfake.Demo())
	// The gesture is older than the due date by 15 minutes: the count is from due_ms, not from from_ms.
	if line.DueMs-line.FromMs != 15*60_000 {
		t.Fatalf("from %d due %d", line.FromMs, line.DueMs)
	}
	r.c.Cfg.Actions.Enabled = false
	before := spy.all.Load()
	r.clk.Set(time.UnixMilli(line.DueMs).Add(24*time.Hour - time.Minute)) // 24 h and 14 min after the gesture
	startLoop(t, r)
	r.clk.BlockUntil(1)
	if l := r.lineNow(t, line.ID); l.State != store.ConnectLogRunning {
		t.Fatalf("before the 24 h: %+v", l)
	}
	r.tick(2 * time.Minute)
	l := r.settle(t, line.ID, store.ConnectLogFailed)
	if l.EndedMs == 0 || spy.all.Load() != before {
		t.Errorf("line %+v, %d requests", l, spy.all.Load()-before)
	}
}

func TestConnectLogLoopClosedClusterThenOpened(t *testing.T) {
	r, spy, line := revertRig(t, connectfake.Demo())
	r.c.Cfg.Actions.Enabled = false
	before := spy.all.Load()
	r.clk.Set(time.UnixMilli(line.DueMs).Add(time.Second))
	startLoop(t, r)
	r.clk.BlockUntil(1)
	if l := r.lineNow(t, line.ID); l.State != store.ConnectLogRunning || spy.all.Load() != before {
		t.Fatalf("closed: %+v, %d requests", l, spy.all.Load()-before)
	}
	r.c.Cfg.Actions.Enabled = true
	r.tick(connectEvery)
	r.settle(t, line.ID, store.ConnectLogDone)
}

func TestConnectLogLoopStopsWithItsContext(t *testing.T) {
	r, _, _ := revertRig(t, connectfake.Demo())
	stop := startLoop(t, r)
	r.clk.BlockUntil(1)
	done := make(chan struct{})
	go func() { stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the loop does not stop with its context")
	}
}

// A line is never taken twice: two turns at once (or a turn after a closure) write the logger once.
func TestConnectLogLoopNeverDoublesALine(t *testing.T) {
	r, spy, line := revertRig(t, connectfake.Demo())
	r.clk.Set(time.UnixMilli(line.DueMs).Add(time.Second))
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() { defer wg.Done(); r.reg.connectLogTurn(r.ctx, r.c, "main") }()
	}
	wg.Wait()
	r.reg.connectLogTurn(r.ctx, r.c, "main")
	n := 0
	for _, w := range spy.written() {
		if w == logRuntime {
			n++
		}
	}
	if n != 1 || len(r.returnEntries()) != 1 || r.lineNow(t, line.ID).State != store.ConnectLogDone {
		t.Errorf("logger written %d times, entries %d, written %v", n, len(r.returnEntries()), spy.written())
	}
}

// The state of the collector, real: the cluster changes between two writes of the return, and the next one is not made. (awaiting()
// cannot rise between two writes: AwaitingVerdict ends at the first verdict and never begins again, collector/clusterid.go; the guard
// reads it before each write all the same, and a test of the first one is at the start of the attempt.)
func TestConnectLogLoopClusterChangedBetweenTwoWritesStops(t *testing.T) {
	f := connectfake.Demo()
	r, spy, line := revertRig(t, f)
	id, err := r.c.src.ClusterID(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	src := answeringFor(r.c, id)
	r.run(2) // the history keeps the id it has
	if r.c.awaiting() || r.c.changedNow() != nil {
		t.Fatal("the cluster is not at rest")
	}
	var once sync.Once
	spy.setFate(func(string) string {
		once.Do(func() { // the address now answers for another cluster, during the first write
			src.set("second")
			r.run(2)
		})
		return ""
	})
	r.clk.Set(time.UnixMilli(line.DueMs).Add(time.Second))
	r.reg.connectLogTurn(r.ctx, r.c, "main")
	if r.c.coll.ClusterChange() == nil {
		t.Fatal("the state of the change is not held")
	}
	if got := spy.written(); !slices.Equal(got, []string{logRuntime}) {
		t.Errorf("written %v, want the logger only", got)
	}
	l := r.lineNow(t, line.ID)
	if l.State != store.ConnectLogRunning || l.Tries != 1 || l.RevertAudit == 0 {
		t.Errorf("line %+v", l)
	}
}

func TestConnectLogLoopOrphansAreAbandoned(t *testing.T) {
	r, spy, line := revertRig(t, connectfake.Demo())
	ghost := line
	ghost.ID, ghost.Connect, ghost.Logger = 0, "gone", logRuntime+".Worker"
	id, err := r.server.Store().TakeConnectLog(r.ctx, ghost)
	if err != nil {
		t.Fatal(err)
	}
	other := ghost
	other.Cluster, other.Connect, other.Logger = "retired", "main", logRuntime+".distributed"
	oid, err := r.server.Store().TakeConnectLog(r.ctx, other)
	if err != nil {
		t.Fatal(err)
	}
	r.reg.abandonOrphanLogs(r.ctx)
	for _, i := range []int64{id, oid} {
		if l := r.lineNow(t, i); l.State != store.ConnectLogAbandoned || l.EndedMs == 0 {
			t.Errorf("line %+v", l)
		}
	}
	if l := r.lineNow(t, line.ID); l.State != store.ConnectLogRunning || len(spy.written()) != 0 {
		t.Errorf("the line of a Connect that exists is touched: %+v", l)
	}
}

// A cluster that did not open at this start (or whose Connect did not) keeps its lines: they are judged on the configuration, and are put
// back once the cluster is open again.
func TestConnectLogLoopClusterNotOpenedThenOpenedKeepsItsLine(t *testing.T) {
	r, spy, line := revertRig(t, connectfake.Demo())
	opened, coll := r.c.connects, r.c.coll
	r.c.connects, r.c.coll = nil, nil
	r.reg.abandonOrphanLogs(r.ctx)
	if l := r.lineNow(t, line.ID); l.State != store.ConnectLogRunning {
		t.Fatalf("the line of a cluster that is not open is ended: %+v", l)
	}
	r.c.connects, r.c.coll = opened, coll
	r.clk.Set(time.UnixMilli(line.DueMs).Add(time.Minute))
	startLoop(t, r)
	r.settle(t, line.ID, store.ConnectLogDone)
	if len(spy.written()) == 0 {
		t.Error("nothing was put back")
	}
}

// A Connect cluster that is slow delays neither the other one nor the reading: each has its thread.
func TestConnectLogLoopSlowConnectDelaysNoOther(t *testing.T) {
	slow := make(chan struct{})
	slowSrv := httptest.NewServer(blockedUntil{slow, connectfake.Demo()})
	t.Cleanup(slowSrv.Close)
	t.Cleanup(func() { close(slow) })
	fast := connectfake.Demo()
	fast.SetFileLevel(logRuntime, "WARN")
	fastSrv := httptest.NewServer(fast)
	t.Cleanup(fastSrv.Close)
	r := rigWith(t, fmt.Sprintf("clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    actions: {enabled: true}\n    connect: [{name: slow, urls: ['%s']}, {name: fast, urls: ['%s']}]\n", slowSrv.URL, fastSrv.URL))
	r.run(2)
	st := r.server.Store()
	var ids []int64
	for _, name := range []string{"slow", "fast"} {
		cc := r.c.connectNamed(name)
		id, err := st.TakeConnectLog(r.ctx, store.ConnectLog{Cluster: "demo", Connect: name, Logger: logRuntime, Level: "DEBUG", Before: "WARN",
			Addresses: addressesFingerprint(cc.cfg.URLs), Author: "alice", DueMs: r.clk.Now().UnixMilli() - 1})
		if err != nil {
			t.Fatal(err)
		}
		l, _ := st.ConnectLogByID(r.ctx, id)
		l.State = store.ConnectLogRunning
		if err := st.UpdateConnectLog(r.ctx, l); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := r.c.connectNamed("fast").client.SetLogger(r.ctx, logRuntime, "DEBUG"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	ctx, cancel := context.WithCancel(r.ctx)
	for _, name := range []string{"slow", "fast"} {
		wg.Add(1)
		go func() { defer wg.Done(); r.reg.followConnectLog(ctx, r.c, name) }()
	}
	t.Cleanup(func() { cancel(); wg.Wait() })
	r.settle(t, ids[1], store.ConnectLogDone) // the fast one ends while the slow one waits
	if l := r.lineNow(t, ids[0]); l.State != store.ConnectLogRunning {
		t.Errorf("slow: %+v", l)
	}
}

// blockedUntil holds every request until the channel is closed.
type blockedUntil struct {
	gate <-chan struct{}
	next *connectfake.Connect
}

func (b blockedUntil) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	select {
	case <-b.gate:
	case <-req.Context().Done():
		return
	}
	b.next.ServeHTTP(w, req)
}
