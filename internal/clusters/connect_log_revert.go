package clusters

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"koncierge/internal/store"
)

// The return of a temporary level of a Connect cluster (one attempt at a line; the loop that makes the attempts is connect_log_loop). It
// writes to Connect with nobody to click: every guard of an action is read again before each write, and the entry of the journal exists
// before the first one.

// Where an attempt stands.
const (
	revertWaits = "wait" // nothing is ended: the loop tries again (the line keeps its state)
	// The other results are the states of the line that the attempt ended: done, changed, failed, abandoned.
)

// Why an attempt waits.
const (
	waitClosed   = "closed"  // the cluster is closed to actions, or not open
	waitMoved    = "moved"   // awaiting the verdict of the collector, or the address answers for another cluster
	waitMute     = "mute"    // Connect did not answer
	waitJournal  = "journal" // the entry that precedes the writing could not be written
	waitPartial  = "partial" // a write was refused or lost: a new attempt
	waitNoDetail = ""
)

// The words of a line that ends for a reason of its own; failureCode (connect_workers.go) knows them by these.
const (
	errTimeOver           = "the time of the automatic return is over (24 h after the due date)"
	errNothingWritten     = ": nothing was written"
	errMayHaveWritten     = ": an earlier attempt may have written levels"
	errClusterGone        = "the Kafka Connect cluster is no longer configured"
	errAddressesGone      = "the Kafka Connect cluster or its addresses are no longer the ones of the level"
	errChildrenUnreadable = "the descendants of the line cannot be read: "
)

// writeGuard is what every write of the return asks first: the cluster is open to actions (the same rule as the resumes of a replay,
// a return writes), and has its verdict of the collector, and does not answer for another cluster.
func (c *Cluster) writeGuard() error {
	switch {
	case c.coll == nil:
		return errors.New("the cluster is not open")
	case !c.Cfg.Actions.Enabled:
		return errors.New("the cluster is closed to actions")
	case c.awaiting():
		return errors.New("the cluster awaits the verdict of its collector")
	}
	return c.changedNow()
}

// writeNames gives the descendants that the line holds, the shortest name first (a parent written after its child would take the level away).
func writeNames(children string) ([]string, map[string]string, error) {
	var kept map[string]string
	if children != "" {
		if err := json.Unmarshal([]byte(children), &kept); err != nil {
			return nil, nil, err
		}
	}
	names := make([]string, 0, len(kept))
	for n := range kept {
		names = append(names, n)
	}
	slices.SortFunc(names, func(a, b string) int { return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b)) })
	return names, kept, nil
}

// revertConnectLog makes one attempt at the return of a line not rendered. It gives the state it ended the line in (done, changed,
// failed, abandoned), or revertWaits and why. final says that the time of the attempts is over: what cannot be done now ends the line
// failed. guard is writeGuard (a test gives its own).
func (c *Cluster) revertConnectLog(ctx context.Context, st *store.Store, line store.ConnectLog, final bool, guard func() error) (string, string, error) {
	// A Connect that does not answer is known before the lock is taken: the lock is the one of the actions of the cluster, and a first
	// read that waits for its time-out would hold them all. Nothing is asked of a cluster that its guards close; the read under the
	// lock, below, is the one that decides.
	if cc := c.connectNamed(line.Connect); !final && cc != nil && cc.client != nil && c.coll != nil && c.Cfg.Actions.Enabled && !c.awaiting() {
		if _, err := cc.client.Loggers(ctx); err != nil {
			return revertWaits, waitMute, err
		}
	}
	unlock := lockActions(c.Cfg.ID)
	defer unlock()

	// The line is read again under the lock: one that another attempt or a closure ended while this one waited is not taken twice, and
	// the entry and the tries are those of the base (a stale copy would begin a second entry of the journal). A line that
	// cannot be read is not written over.
	cur, err := st.ConnectLogByID(ctx, line.ID)
	if err != nil {
		return revertWaits, waitJournal, err
	}
	if cur.State != store.ConnectLogPreparing && cur.State != store.ConnectLogRunning {
		return cur.State, waitNoDetail, nil
	}
	// What an attempt changes is taken from the base; the rest of the line is the one the caller gave.
	line.RevertAudit, line.Tries, line.Error, line.Rendered = cur.RevertAudit, cur.Tries, cur.Error, cur.Rendered

	// end gives the line its last state, and the entry of the return its last action when there is one. The entry is finished first, and
	// outside the bounded context of the turn: a line ended with its entry left "started" would never be told. If the entry cannot be
	// finished, the line is left as it is: the next attempt writes the same levels again and ends it.
	end := func(state, reason string) (string, string, error) {
		line.State, line.EndedMs = state, c.clk.Now().UnixMilli()
		if reason != "" {
			line.Error = reason
		}
		if state == store.ConnectLogDone {
			line.Error = ""
		}
		fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		action := "action." + actConnectorLog
		if state != store.ConnectLogDone {
			action = "action.failed." + actConnectorLog
		}
		// The entry and the line are written together: a line is never left with its entry finished and its state not.
		if err := st.ConnectLogEndRevert(fctx, line, action, map[string]any{"state": state, "error": line.Error}); err != nil {
			return revertWaits, waitJournal, err
		}
		return state, waitNoDetail, nil
	}
	// wait leaves the line as it is: the next turn tries again.
	wait := func(why string, cause error) (string, string, error) {
		return revertWaits, why, cause
	}

	// The time is over (24 h after the due date): nothing is written without a click, whatever the guards say. The refusals
	// that an earlier attempt left are kept in the words of the end, and nothing is said not written when something may have been.
	if final {
		reason := errTimeOver + errNothingWritten
		if line.Error != "" || line.RevertAudit != 0 {
			reason = errTimeOver + errMayHaveWritten
			if line.Error != "" {
				reason += " (" + line.Error + ")"
			}
		}
		return end(store.ConnectLogFailed, reason)
	}

	// The guards, before any contact with Connect.
	if err := guard(); err != nil {
		why := waitClosed
		if c.coll != nil && c.Cfg.Actions.Enabled {
			why = waitMoved
		}
		return wait(why, err)
	}
	cc := c.connectNamed(line.Connect)
	if cc == nil || addressesFingerprint(cc.cfg.URLs) != line.Addresses {
		return end(store.ConnectLogAbandoned, errAddressesGone)
	}
	if cc.client == nil {
		// Its client could not be built (a CA file, a certificate): that is repaired in the configuration, the line is not abandoned.
		cause := cc.err
		if cause == nil {
			cause = errors.New("the client of the Kafka Connect cluster is not built")
		}
		return wait(waitMute, cause)
	}
	names, kept, err := writeNames(line.Children)
	if err != nil {
		return end(store.ConnectLogFailed, errChildrenUnreadable+err.Error())
	}

	// The level is read on one address, and the table says what to do.
	levels, err := cc.client.Loggers(ctx)
	if err != nil {
		return wait(waitMute, err)
	}
	read, _ := effectiveLevel(levels, line.Logger)
	if revertConduct(read, line.Level, line.Before) != revertWrite {
		return end(store.ConnectLogChanged, "the level is now "+read+", somebody else changed it: nothing was written")
	}

	// The entry of the journal comes first, and is kept for the next attempts. Nothing is written if it cannot be.
	if line.RevertAudit == 0 {
		begun, err := st.ConnectLogBeginRevert(ctx, line, line.Author, "action.started."+actConnectorLog, c.Cfg.ID+"/"+line.Connect,
			map[string]any{"auto": true, "revert_of": line.Audit, "state": "started", "after": connectLogView{Connect: line.Connect, Logger: line.Logger, Level: line.Before}})
		if err != nil {
			return wait(waitJournal, err)
		}
		line = begun
	}

	// The logger, then its descendants from the shortest name to the longest; the guards are read again before each write. The names
	// that an earlier attempt put back (line.Rendered) are not written again: an attempt that Connect answers slowly goes on after
	// them, in as many turns as it takes. The logger is the exception: writing it takes the level of its descendants away (a worker
	// that took the level set by Connect puts its descendants at it), so it is written again when it is not in the list, or when its
	// level is no longer the original one; the list is emptied first, in the base, and nothing is written to Connect if that fails.
	done := renderedSet(line.Rendered)
	var failed []string
	// write says whether to stop: a guard that no longer holds, a logger that Connect refused (its descendants would be written under it),
	// or a name that Connect took and the base did not keep (the next attempt writes it again, with no effect).
	write := func(name, level string) (stop bool) {
		if err := guard(); err != nil {
			failed = append(failed, name+": "+err.Error())
			return true
		}
		if err := cc.client.SetLogger(ctx, name, level); err != nil {
			failed = append(failed, name+": "+err.Error())
			return name == line.Logger
		}
		done = append(done, name)
		if err := c.keepRendered(ctx, st, line.ID, done); err != nil {
			failed = append(failed, name+": "+errNotKept+err.Error())
			return true
		}
		return false
	}
	if !slices.Contains(done, line.Logger) || read != line.Before {
		if len(done) > 0 {
			done = nil
			if err := c.keepRendered(ctx, st, line.ID, done); err != nil {
				return wait(waitJournal, err)
			}
		}
		if write(line.Logger, line.Before) {
			names = nil
		}
	}
	for _, n := range names {
		// A name put back by an earlier attempt is skipped only if it still holds its level: a restart of the workers loses it.
		if have, _ := effectiveLevel(levels, n); slices.Contains(done, n) && have == kept[n] {
			continue
		}
		if write(n, kept[n]) {
			break
		}
	}
	if len(failed) == 0 {
		return end(store.ConnectLogDone, "")
	}
	line.Tries++
	line.Error = strings.Join(failed, "; ")
	// The line is written with the same bounded, detached context as its end: a turn that runs out of time loses neither the tries nor the refusals.
	uctx, ucancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer ucancel()
	if err := st.UpdateConnectLog(uctx, line); err != nil {
		return revertWaits, waitPartial, errors.Join(errors.New(line.Error), err)
	}
	return revertWaits, waitPartial, errors.New(line.Error)
}

// errNotKept begins the cause of a name that Connect took and that the base could not keep.
const errNotKept = "put back, but not kept in the base: "

// renderedSet reads the names that a line has put back (a JSON list; what cannot be read is nothing put back).
func renderedSet(rendered string) []string {
	var names []string
	if rendered != "" && json.Unmarshal([]byte(rendered), &names) != nil {
		return nil
	}
	return names
}

// keepRendered writes the names put back, with a context that does not end with the turn: a write that Connect took is never left
// unrecorded because the turn ran out of time.
func (c *Cluster) keepRendered(ctx context.Context, st *store.Store, id int64, names []string) error {
	raw, err := json.Marshal(names)
	if err != nil {
		return err
	}
	if names == nil {
		raw = []byte("[]")
	}
	kctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return st.ConnectLogRendered(kctx, id, string(raw))
}
