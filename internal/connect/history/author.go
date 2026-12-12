package history

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/connect"
	"koncierge/internal/store"
)

// Who made a change.
const (
	// ByKoncierge: a person, through an action of Koncierge that the audit trail holds (Actor, AuditID).
	ByKoncierge = "koncierge"
	// ByOutside: nothing of Koncierge explains it: someone changed it through Connect itself, or Connect did.
	ByOutside = "outside"
	// ByNoneSeen: a connector that runs again with no gesture of Koncierge behind it. Nobody is named: Connect does not
	// restart a task that failed by itself, but a worker that restarts has its tasks start again.
	ByNoneSeen = "none_seen"
	// ByUnknown: the audit trail could not be read, so nothing can be said.
	ByUnknown = "unknown"
	// ByKonciergeUnsure: a write of Koncierge whose answer was lost (the audit trail says "unknown": Connect may have applied
	// it) matches the change. It is a possible gesture, never "outside".
	ByKonciergeUnsure = "koncierge_unsure"
)

// Audits is where the gestures of Koncierge are found: the audit trail. A *store.Store is one.
type Audits interface {
	// AuditsOnTarget gives the entries dated from..to (ms, clock of the store) on exactly target or on one of its tasks
	// (target/<n>), newest first, limit at most.
	AuditsOnTarget(ctx context.Context, target string, from, to int64, limit int) ([]store.AuditEntry, error)
}

// auditScanned bounds the entries read for one connector in a window: the newest. A window that holds more is said so
// (ErrAuditQuota): the gestures it does not hold may be the ones that explain a change.
const auditScanned = 200

// ErrAuditQuota says that the audit trail holds more entries on a connector, in the window asked, than are read.
var ErrAuditQuota = errors.New("the audit trail holds more entries on this connector than are read")

// The window in which an entry may explain a change: from this long before the reading before (the audit is written
// when the gesture ends, and the reading that follows it may have been taken as it began) to the reading that sees it.
const authorSlack = int64(60_000)

// Author is who made a change, as the journal says it.
type Author struct {
	By      string
	Actor   string
	AuditID int64
}

// Put writes the author into the details of an event.
func (a Author) Put(details map[string]any) {
	details["by"] = a.By
	if a.By == ByKoncierge || a.By == ByKonciergeUnsure {
		details["actor"] = a.Actor
		details["audit_id"] = a.AuditID
	}
}

// Gestures reads the gestures of Koncierge about a connector in a window (from..to, ms of the clock of the store), newest first:
// the entries of the audit trail on its target and on its tasks. The target is <cluster>/<connect>/<connector>, matched exactly
// (a prefix would take orders-sink-v2 for orders-sink and spend its quota). When the window holds more than auditScanned entries
// the newest are given with ErrAuditQuota.
func Gestures(ctx context.Context, a Audits, target string, from, to int64) ([]store.AuditEntry, error) {
	list, err := a.AuditsOnTarget(ctx, target, from, to, auditScanned+1)
	if err != nil {
		return nil, err
	}
	if len(list) > auditScanned {
		return list[:auditScanned], ErrAuditQuota
	}
	return list, nil
}

// Attribute says who made a change: the gesture of Koncierge that the table explains it by, in the window that goes
// from the reading before (loWall, the clock of the store) less a minute to the reading that sees it (hiWall), the
// closest to the reading when there are several; failing that, outside (none_seen for a connector that runs again).
// entries are those of Gestures, readErr what Gestures answered: with an error nothing can be said.
//
// A gesture of state (a pause, a resume, a restart) wins over a change of configuration for the change of state that follows
// it (Connect restarts the tasks of a connector whose configuration changed): the person who paused it is not the one who
// changed its configuration five seconds later. A write whose answer was lost explains as the gesture it was, after the
// gestures that are known to have been made, and says so.
func Attribute(ch Change, target string, entries []store.AuditEntry, readErr error, loWall, hiWall int64) Author {
	if readErr != nil {
		return Author{By: ByUnknown}
	}
	var best *store.AuditEntry
	bestRank := 0
	for i, e := range entries {
		if e.Ts < loWall-authorSlack || e.Ts > hiWall {
			continue
		}
		rank, ok := explains(e, target, ch)
		if !ok {
			continue
		}
		if best == nil || rank < bestRank || rank == bestRank && e.Ts > best.Ts {
			best, bestRank = &entries[i], rank
		}
	}
	switch {
	case best != nil && bestRank >= rankUnsure:
		return Author{By: ByKonciergeUnsure, Actor: best.Actor, AuditID: best.ID}
	case best != nil:
		return Author{By: ByKoncierge, Actor: best.Actor, AuditID: best.ID}
	case ch.Type == store.EvConnectorRecovered:
		return Author{By: ByNoneSeen}
	}
	return Author{By: ByOutside}
}

// The ranks of an explanation, the best first.
const (
	rankState  = 0 // the gesture is the very one that makes the change
	rankConfig = 1 // a change of configuration, which Connect follows with its own restarts of tasks
	// rankUnsure is added to the rank of a write whose answer was lost.
	rankUnsure = 2
)

// AnswerLost says whether an entry of the audit trail is a write of which the answer was lost (its state is "unknown"): Connect may
// have applied it.
func AnswerLost(e store.AuditEntry) bool {
	var d struct {
		State string `json:"state"`
	}
	return len(e.Details) > 0 && json.Unmarshal(e.Details, &d) == nil && d.State == "unknown"
}

// explains is the table of the gestures: which entry of the audit trail explains which change, and how well. A gesture that
// failed (action.failed.*) explains nothing, but for a write whose answer was lost, which explains as the gesture it was.
func explains(e store.AuditEntry, target string, ch Change) (int, bool) {
	action := e.Action
	extra := 0
	if rest, failed := strings.CutPrefix(action, "action.failed."); failed {
		if !AnswerLost(e) {
			return 0, false
		}
		action, extra = "action."+rest, rankUnsure
	}
	kind, ok := strings.CutPrefix(action, "action.")
	if !ok {
		return 0, false
	}
	task := -1
	if rest, isTask := strings.CutPrefix(e.Target, target+"/"); isTask {
		n, err := strconv.Atoi(rest)
		if err != nil {
			return 0, false
		}
		task = n
	}
	moved := func(ok func(m Move) bool) bool {
		for _, m := range ch.Moves {
			if ok(m) {
				return true
			}
		}
		return false
	}
	var rank int
	var yes bool
	switch kind {
	case "connector.create":
		rank, yes = rankState, ch.Type == store.EvConnectorCreated
	case "connector.delete":
		rank, yes = rankState, ch.Type == store.EvConnectorDeleted
	case "connector.config":
		// Connect restarts the tasks of a connector whose configuration changed: what follows is the work of the gesture,
		// unless a gesture of state is there.
		switch ch.Type {
		case store.EvConnectorConfigChange:
			rank, yes = rankState, true
		case store.EvConnectorStateChanged, store.EvConnectorRecovered:
			rank, yes = rankConfig, true
		}
	case "connector.pause":
		rank, yes = rankState, task < 0 && ch.Type == store.EvConnectorStateChanged && moved(func(m Move) bool { return m.To == connect.Paused })
	case "connector.stop":
		rank, yes = rankState, task < 0 && ch.Type == store.EvConnectorStateChanged && moved(func(m Move) bool { return m.To == connect.Stopped })
	case "connector.resume":
		rank, yes = rankState, task < 0 && ch.Type == store.EvConnectorStateChanged &&
			moved(func(m Move) bool {
				return (m.From == connect.Paused || m.From == connect.Stopped) && m.To == connect.Running
			})
	case "connector.restart":
		rank, yes = rankState, task < 0 && (ch.Type == store.EvConnectorRecovered ||
			ch.Type == store.EvConnectorStateChanged && moved(func(m Move) bool { return m.To == "RESTARTING" || m.From == "RESTARTING" }))
	case "task.restart":
		if task < 0 {
			return 0, false
		}
		rank, yes = rankState, ch.Type == store.EvConnectorRecovered && slices.Contains(ch.Units, task) ||
			ch.Type == store.EvConnectorStateChanged && moved(func(m Move) bool { return m.Task != nil && *m.Task == task })
	}
	return rank + extra, yes
}

// restartedBy gives the items, among units (SelfUnit or a task number), that an entry of the audit trail restarted: the task of a
// task restart, the connector and the tasks that a restart of the connector names in what it did (its "after"; all when the entry
// does not say). A restart whose answer was lost may have been applied: it counts. One that failed does not.
func restartedBy(e store.AuditEntry, target string, units []int) []int {
	action := e.Action
	if rest, failed := strings.CutPrefix(action, "action.failed."); failed {
		if !AnswerLost(e) {
			return nil
		}
		action = "action." + rest
	}
	var out []int
	switch action {
	case "action.task.restart":
		if n, err := strconv.Atoi(strings.TrimPrefix(e.Target, target+"/")); err == nil && e.Target != target && slices.Contains(units, n) {
			out = append(out, n)
		}
	case "action.connector.restart":
		if e.Target != target {
			return nil
		}
		var d struct {
			After struct {
				Tasks *[]struct {
					ID int `json:"id"`
				} `json:"tasks"`
			} `json:"after"`
		}
		// An entry that does not say which tasks it restarted is taken to have restarted them all.
		known := len(e.Details) > 0 && json.Unmarshal(e.Details, &d) == nil && d.After.Tasks != nil
		for _, u := range units {
			if u == SelfUnit {
				out = append(out, u)
				continue
			}
			if !known || slices.ContainsFunc(*d.After.Tasks, func(t struct {
				ID int `json:"id"`
			}) bool {
				return t.ID == u
			}) {
				out = append(out, u)
			}
		}
	}
	return out
}
