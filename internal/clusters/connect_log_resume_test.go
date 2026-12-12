package clusters

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	connectfake "koncierge/internal/connect/fake"
	"koncierge/internal/store"
)

// acceptedAfter makes a Connect that takes the first n writes of an attempt and refuses the others; it remembers what it took.
type acceptedAfter struct {
	mu       sync.Mutex
	n, taken int
	accepted []string
}

func (a *acceptedAfter) newAttempt(n int) {
	a.mu.Lock()
	a.n, a.taken = n, 0
	a.mu.Unlock()
}

func (a *acceptedAfter) fate(name string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.taken >= a.n {
		return "refuse"
	}
	a.taken++
	a.accepted = append(a.accepted, name)
	return ""
}

// 50 descendants and a Connect that takes 20 writes by attempt: the return ends in three attempts, and none writes again what an
// earlier one put back, the logger included (writing it would take the level of the descendants away).
func TestConnectLogRevertResumesAfterWhatIsPutBack(t *testing.T) {
	f := connectfake.Demo()
	for i := 0; i < 47; i++ {
		f.SetFileLevel(fmt.Sprintf("%s.d%02d", logRuntime, i), "ERROR")
	}
	r, spy, line := revertRig(t, f)
	cut := &acceptedAfter{}
	spy.setFate(cut.fate)
	for i, last := range []bool{false, false, false} {
		cut.newAttempt(20)
		l := r.lineNow(t, line.ID)
		state, _, _ := r.attempt(l, last)
		if i < 2 && state != revertWaits {
			t.Fatalf("attempt %d: %q", i, state)
		}
		if i == 2 && state != store.ConnectLogDone {
			t.Fatalf("attempt %d: %q", i, state)
		}
	}
	seen := map[string]int{}
	for _, n := range cut.accepted {
		seen[n]++
	}
	for n, k := range seen {
		if k != 1 {
			t.Errorf("%s was written %d times", n, k)
		}
	}
	if len(seen) != 51 || cut.accepted[0] != logRuntime {
		t.Errorf("%d names, first %q", len(seen), cut.accepted[0])
	}
	if l := r.lineNow(t, line.ID); l.State != store.ConnectLogDone || l.Tries != 2 {
		t.Errorf("line %+v", l)
	}
}

// The logger is written again, and the list emptied first, when it is not in the list, or no longer at its original level.
func TestConnectLogRevertWritesTheLoggerAgainWhenItMoved(t *testing.T) {
	r, spy, line := revertRig(t, connectfake.Demo())
	spy.setFate(func(name string) string {
		if name == logRuntime+".distributed" {
			return "refuse"
		}
		return ""
	})
	if state, _, _ := r.attempt(line, false); state != revertWaits {
		t.Fatalf("first: %q", state)
	}
	l := r.lineNow(t, line.ID)
	if got := renderedSet(l.Rendered); !slices.Contains(got, logRuntime) || slices.Contains(got, logRuntime+".distributed") {
		t.Fatalf("rendered %v", got)
	}
	// Another party puts the logger back at the posed level (a restart of the worker would too): it is written again, then the others.
	if err := r.server.Store().ConnectLogRendered(r.ctx, line.ID, `["`+logRuntime+`"]`); err != nil {
		t.Fatal(err)
	}
	put := httptest.NewRequest(http.MethodPut, "/admin/loggers/"+logRuntime, strings.NewReader(`{"level":"DEBUG"}`))
	u, err := url.Parse(r.c.connectNamed("main").cfg.URLs[0])
	if err != nil {
		t.Fatal(err)
	}
	put.Host = u.Host
	spy.f.ServeHTTP(httptest.NewRecorder(), put)
	spy.setFate(nil)
	spy.forget()
	if state, _, err := r.attempt(r.lineNow(t, line.ID), false); state != store.ConnectLogDone || err != nil {
		t.Fatalf("second: %q %v", state, err)
	}
	if got := spy.written(); len(got) != 4 || got[0] != logRuntime {
		t.Errorf("written %v", got)
	}
}

// A list that cannot be emptied in the base: nothing reaches Connect. A name that Connect took and the base did not keep stops the attempt.
func TestConnectLogRevertWritesNothingWhenTheListIsNotKept(t *testing.T) {
	r, spy, line := revertRig(t, connectfake.Demo())
	if err := r.server.Store().ConnectLogRendered(r.ctx, line.ID, `["x"]`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.server.Store().Meta.Exec(`CREATE TRIGGER no_rendered BEFORE UPDATE OF rendered ON connect_log BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	state, why, err := r.attempt(r.lineNow(t, line.ID), false)
	if state != revertWaits || why != waitJournal || err == nil || len(spy.written()) != 0 {
		t.Errorf("emptying: %q %q %v written %v", state, why, err, spy.written())
	}
	// Nothing to empty: the logger is written, Connect takes it, the base does not keep it: the attempt stops there.
	if _, err := r.server.Store().Meta.Exec(`DROP TRIGGER no_rendered`); err != nil {
		t.Fatal(err)
	}
	if err := r.server.Store().ConnectLogRendered(r.ctx, line.ID, `[]`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.server.Store().Meta.Exec(`CREATE TRIGGER no_rendered BEFORE UPDATE OF rendered ON connect_log BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	spy.forget()
	state, why, err = r.attempt(r.lineNow(t, line.ID), false)
	if state != revertWaits || why != waitPartial || err == nil || len(spy.written()) != 1 {
		t.Errorf("keeping: %q %q %v written %v", state, why, err, spy.written())
	}
}

// An earlier attempt put back the logger and a descendant; the workers restart, the descendant has lost its level and the logger is
// at its original level again: the descendant is written again, it is not skipped for being in the list.
func TestConnectLogRevertWritesAgainADescendantThatLostItsLevel(t *testing.T) {
	r, spy, line := revertRig(t, connectfake.Demo())
	spy.setFate(func(name string) string {
		if name == logRuntime+".distributed" {
			return "refuse"
		}
		return ""
	})
	if state, _, _ := r.attempt(line, false); state != revertWaits {
		t.Fatalf("first: %q", state)
	}
	if got := renderedSet(r.lineNow(t, line.ID).Rendered); !slices.Contains(got, logRuntime+".Worker") {
		t.Fatalf("rendered %v", got)
	}
	u, err := url.Parse(r.c.connectNamed("main").cfg.URLs[0])
	if err != nil {
		t.Fatal(err)
	}
	for name, level := range map[string]string{logRuntime + ".Worker": "DEBUG", logRuntime: "WARN"} {
		put := httptest.NewRequest(http.MethodPut, "/admin/loggers/"+name, strings.NewReader(`{"level":"`+level+`"}`))
		put.Host = u.Host
		spy.f.ServeHTTP(httptest.NewRecorder(), put)
	}
	spy.setFate(nil)
	spy.forget()
	if state, _, err := r.attempt(r.lineNow(t, line.ID), false); state != store.ConnectLogDone || err != nil {
		t.Fatalf("second: %q %v", state, err)
	}
	if got := spy.written(); !slices.Contains(got, logRuntime+".Worker") {
		t.Errorf("written %v", got)
	}
}
