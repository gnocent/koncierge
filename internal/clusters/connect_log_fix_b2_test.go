package clusters

import (
	"errors"
	"strings"
	"testing"

	connectfake "koncierge/internal/connect/fake"
	"koncierge/internal/store"
)

// A: a client that could not be built (a CA file) is repaired in the configuration: the line waits, it is not abandoned.
func TestConnectLogRevertClientNotBuiltWaitsAndIsNotAbandoned(t *testing.T) {
	r, spy, line := revertRig(t, connectfake.Demo())
	cc := r.c.connectNamed(line.Connect)
	cc.client, cc.err = nil, errors.New("ca file unreadable")
	state, why, err := r.attempt(line, false)
	if state != revertWaits || why != waitMute || err == nil || len(spy.written()) != 0 {
		t.Errorf("state %q why %q err %v written %v", state, why, err, spy.written())
	}
	if l := r.lineNow(t, line.ID); l.State != store.ConnectLogRunning || l.EndedMs != 0 {
		t.Errorf("line %+v", l)
	}
}

// B: after 24 h, the refusals of an earlier attempt stay in the line and the entry, and nothing is said not written.
func TestConnectLogRevertTimeOverKeepsTheRefusalsOfAPartialWrite(t *testing.T) {
	r, spy, line := revertRig(t, connectfake.Demo())
	spy.setFate(func(n string) string {
		if n == logRuntime+".Worker" {
			return "refuse"
		}
		return ""
	})
	if state, _, _ := r.attempt(line, false); state != revertWaits {
		t.Fatalf("state %q", state)
	}
	partial := r.lineNow(t, line.ID)
	if partial.Error == "" || partial.RevertAudit == 0 {
		t.Fatalf("line %+v", partial)
	}
	state, _, err := r.attempt(partial, true)
	l := r.lineNow(t, line.ID)
	if state != store.ConnectLogFailed || err != nil || !strings.HasPrefix(l.Error, errTimeOver) || !strings.Contains(l.Error, partial.Error) || strings.Contains(l.Error, "nothing was written") {
		t.Errorf("state %q err %v line %+v", state, err, l)
	}
	if got := failureCode(l); got != "time_over" {
		t.Errorf("code %q", got)
	}
	var entry string
	for _, e := range r.returnEntries() {
		entry = string(e.Details)
	}
	if !strings.Contains(entry, "Worker") {
		t.Errorf("the refusals are not in the entry: %s", entry)
	}
}

// E: a line that cannot be read waits, the time over included.
func TestConnectLogRevertUnreadableLineWaitsEvenWhenTheTimeIsOver(t *testing.T) {
	r, _, line := revertRig(t, connectfake.Demo())
	line.ID += 1000
	state, why, err := r.attempt(line, true)
	if state != revertWaits || why != waitJournal || err == nil {
		t.Errorf("state %q why %q err %v", state, why, err)
	}
}

// F: a Connect that does not answer is told before the lock of the actions is taken.
func TestConnectLogRevertMuteConnectWaitsWithoutTheLock(t *testing.T) {
	r, spy, line := revertRig(t, connectfake.Demo())
	spy.mute.Store(true)
	unlock := lockActions(r.c.Cfg.ID) // held by somebody else: a mute Connect must not queue behind it
	defer unlock()
	state, why, err := r.attempt(line, false)
	if state != revertWaits || why != waitMute || err == nil {
		t.Errorf("state %q why %q err %v", state, why, err)
	}
}

// G: an orphan whose entry cannot be finished is left as it is, not ended with its entry "started".
func TestConnectLogLoopOrphanWithAnEntryThatCannotBeFinishedStays(t *testing.T) {
	r, _, line := revertRig(t, connectfake.Demo())
	ghost := line
	ghost.ID, ghost.Connect, ghost.Logger = 0, "gone", logRuntime+".Worker"
	id, err := r.server.Store().TakeConnectLog(r.ctx, ghost)
	if err != nil {
		t.Fatal(err)
	}
	ghost.ID, ghost.RevertAudit = id, 1
	if err := r.server.Store().UpdateConnectLog(r.ctx, ghost); err != nil {
		t.Fatal(err)
	}
	if _, err := r.server.Store().Meta.Exec(`CREATE TRIGGER no_finish BEFORE UPDATE ON audit BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	r.reg.abandonOrphanLogs(r.ctx)
	if l := r.lineNow(t, id); l.State != store.ConnectLogRunning || l.EndedMs != 0 {
		t.Errorf("line %+v", l)
	}
}
