package clusters

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	connectfake "koncierge/internal/connect/fake"
	"koncierge/internal/store"
)

// closureRig opens a line with 50 descendants, puts it in the given state and closes it by hand with a Connect that takes n writes.
func closureRig(t *testing.T, state string, n int) (*rig, *logSpy, store.ConnectLog, *acceptedAfter) {
	t.Helper()
	f := connectfake.Demo()
	for i := 0; i < 47; i++ {
		f.SetFileLevel(fmt.Sprintf("%s.d%02d", logRuntime, i), "ERROR")
	}
	r, spy, line := revertRig(t, f)
	line.State = state
	if err := r.server.Store().UpdateConnectLog(r.ctx, line); err != nil {
		t.Fatal(err)
	}
	cut := &acceptedAfter{}
	cut.newAttempt(n)
	spy.setFate(cut.fate)
	return r, spy, r.lineNow(t, line.ID), cut
}

// A closure that the budget of Connect cuts leaves the state as it is, in each of the four states of a line not rendered; the names
// put back are kept; the loop writes for the first two only, and none writes a name twice.
func TestConnectLogClosureCutLeavesTheStateAndTheLoopDecides(t *testing.T) {
	for _, state := range []string{store.ConnectLogPreparing, store.ConnectLogRunning, store.ConnectLogChanged, store.ConnectLogFailed} {
		t.Run(state, func(t *testing.T) {
			r, spy, line, cut := closureRig(t, state, 20)
			closing := logBody(logRuntime, "WARN", 0)
			cp := r.plan(closing)
			if status, _ := r.execute(closing, cp.Fingerprint, ""); status == 200 {
				t.Fatal("a cut closure was answered as done")
			}
			got := r.lineNow(t, line.ID)
			if got.State != state || got.EndedMs != 0 || got.Tries != line.Tries+1 || got.Error == "" || len(renderedSet(got.Rendered)) != 20 {
				t.Errorf("line %+v", got)
			}
			// The loop: for a line that goes on, the rest; for one that waits for a person, nothing.
			spy.forget()
			cut.newAttempt(100)
			r.clk.Advance(time.Hour)
			r.reg.connectLogTurn(r.ctx, r.c, "main")
			again := r.lineNow(t, line.ID)
			if state == store.ConnectLogChanged || state == store.ConnectLogFailed {
				if len(spy.written()) != 0 || again.State != state {
					t.Errorf("the loop wrote for %s: %v, now %+v", state, spy.written(), again)
				}
				return
			}
			if again.State != store.ConnectLogDone || len(spy.written()) != 31 {
				t.Errorf("the loop: %d writes, line %+v", len(spy.written()), again)
			}
			seen := map[string]int{}
			for _, nme := range cut.accepted {
				seen[nme]++
			}
			for nme, k := range seen {
				if k != 1 {
					t.Errorf("%s written %d times", nme, k)
				}
			}
		})
	}
}

// A closure by hand goes on after what the loop put back, and ends done.
func TestConnectLogClosureResumesAfterWhatIsPutBack(t *testing.T) {
	r, spy, line, cut := closureRig(t, store.ConnectLogRunning, 100)
	names := []string{logRuntime, logRuntime + ".Worker"}
	if err := r.server.Store().ConnectLogRendered(r.ctx, line.ID, `["`+names[0]+`","`+names[1]+`"]`); err != nil {
		t.Fatal(err)
	}
	// What the loop put back is at its original level in Connect.
	u, err := url.Parse(r.c.connectNamed("main").cfg.URLs[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		put := httptest.NewRequest(http.MethodPut, "/admin/loggers/"+n, strings.NewReader(`{"level":"`+map[string]string{names[0]: "WARN", names[1]: "ERROR"}[n]+`"}`))
		put.Host = u.Host
		spy.f.ServeHTTP(httptest.NewRecorder(), put)
	}
	spy.forget()
	closing := logBody(logRuntime, "WARN", 0)
	cp := r.plan(closing)
	if status, out := r.execute(closing, cp.Fingerprint, ""); status != 200 {
		t.Fatalf("close: %d %s", status, out)
	}
	for _, w := range spy.written() {
		if w == names[1] {
			t.Errorf("%s was written again: %v", w, spy.written())
		}
	}
	if got := r.lineNow(t, line.ID); got.State != store.ConnectLogDone || len(cut.accepted) == 0 {
		t.Errorf("line %+v", got)
	}
}

// The request is cut in the middle of the closure (its time runs out, the person closes the page): the tries, the error and the names
// put back are kept all the same. The cut is a signal, not a delay: the caller cancels its request at the second write, which waits
// for the test to see the line.
func TestConnectLogClosureWhoseTimeIsOverKeepsItsTriesAndError(t *testing.T) {
	r, spy, line, _ := closureRig(t, store.ConnectLogRunning, 100)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	release := make(chan struct{})
	var once sync.Once
	free := func() { once.Do(func() { close(release) }) }
	defer free()
	taken := 0
	spy.setFate(func(string) string {
		taken++
		if taken == 2 {
			cancel() // the request is cut here
			<-release
		}
		return ""
	})
	closing := logBody(logRuntime, "WARN", 0)
	cp := r.plan(closing)
	b, _ := json.Marshal(executeBody{actionBody: closing, Fingerprint: cp.Fingerprint, ExecutionToken: r.tokens[cp.Fingerprint]})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.http.URL+"/api/v1/clusters/demo/actions/execute", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if resp, err := http.DefaultClient.Do(req); err == nil {
		resp.Body.Close()
		t.Fatal("a closure that was cut was answered")
	}
	// The line is written once the closure has seen its request gone: wait for that state, then let the second write end.
	var got store.ConnectLog
	for i := 0; i < 5000; i++ {
		if got = r.lineNow(t, line.ID); got.Tries == line.Tries+1 {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	free()
	if got.State != store.ConnectLogRunning || got.Tries != line.Tries+1 || got.Error == "" || len(renderedSet(got.Rendered)) != 1 {
		t.Errorf("line %+v", got)
	}
}

// The route says how many levels are put back, of how many: the panel words a line cut by what was done.
func TestConnectLogLevelsSayHowManyArePutBack(t *testing.T) {
	r, _, line, _ := closureRig(t, store.ConnectLogRunning, 100)
	if err := r.server.Store().ConnectLogRendered(r.ctx, line.ID, `["a","b","c"]`); err != nil {
		t.Fatal(err)
	}
	h := &handlers{s: r.server}
	out, ok := h.logLevels(r.ctx, r.c, &connectHealthCluster{Name: "main"}, true)
	if !ok || len(out) != 1 || out[0].Rendered != 3 || out[0].Total != 51 {
		t.Errorf("%v %+v", ok, out)
	}
}
