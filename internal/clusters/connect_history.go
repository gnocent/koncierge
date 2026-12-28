package clusters

import (
	"cmp"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	connecthistory "koncierge/internal/connect/history"
	"koncierge/internal/store"
)

// The history of a connector: what the journal holds of it (its failures, its restarts, the changes of its
// configuration and of its state, who made them), the gestures that Koncierge's audit trail holds on it, and the stretches
// where its Connect cluster did not answer. It is read from the history and the audit trail, never from Connect.

// connectHistoryDefault is the window when none is asked; connectHistoryMax what a window may hold, in days.
const (
	connectHistoryDefault = 7 * 24 * 3600 * 1000
	connectHistoryMax     = 15
	// restartHolds is how long after a restart nothing may fail for it to be said to have held.
	restartHolds = connecthistory.RelapseWindow
)

// Why a restart ended as it did.
const (
	resultHeld          = "held"           // no failure in the 30 minutes that followed
	resultRelapse       = "relapse"        // it failed again, AfterMs later
	resultObserving     = "observing"      // less than 30 minutes ago, nothing failed yet
	resultGestureFailed = "gesture_failed" // Connect refused the gesture
	resultGestureLost   = "gesture_lost"   // the write was sent and its answer was lost: Connect may have applied it
)

// restartResult says how a restart ended.
type restartResult struct {
	Kind    string `json:"kind"`
	AfterMs int64  `json:"after_ms,omitempty"`
}

// connectHistoryItem is one line of the history of a connector.
type connectHistoryItem struct {
	// Kind is event (the journal), or gesture (the audit trail, for a gesture that explains no event: one that Connect refused,
	// or whose change was not seen).
	Kind     string `json:"kind"`
	Type     string `json:"type"` // the type of the event, or the action of the gesture (connector.restart)
	Severity string `json:"severity"`
	// At is the date: the reading that saw the change (ReadHi), or the audit entry.
	At     int64 `json:"at"`
	ReadLo int64 `json:"read_lo,omitempty"`
	ReadHi int64 `json:"read_hi,omitempty"`
	// Task is the task of a task restart.
	Task *int `json:"task,omitempty"`
	// By is who made the change: koncierge, outside, none_seen (a connector that runs again with no gesture of Koncierge) or
	// unknown (the audit trail could not be read). Actor is the person, for koncierge; AuditID the entry, for an operator.
	By      string `json:"by,omitempty"`
	Actor   string `json:"actor,omitempty"`
	AuditID int64  `json:"audit_id,omitempty"`
	// Action is the gesture of Koncierge behind the line, and Result how a restart ended.
	Action string         `json:"action,omitempty"`
	Failed bool           `json:"failed,omitempty"`
	Result *restartResult `json:"result,omitempty"`
	// Details are those of the event, as the journal holds them.
	Details map[string]any `json:"details,omitempty"`
}

// connectGapOut is a stretch where a Connect cluster did not answer, or Koncierge did not read.
type connectGapOut struct {
	From       int64  `json:"from"`
	To         int64  `json:"to"`
	DurationMs int64  `json:"duration_ms"`
	Reason     string `json:"reason"`
}

// connectHistoryOut is the answer of the route.
type connectHistoryOut struct {
	Connect   string `json:"connect"`
	Connector string `json:"connector"`
	From      int64  `json:"from"`
	To        int64  `json:"to"`
	// AuditReadable is false when the audit trail could not be read: the gestures are missing, and a change that nothing explains
	// may be a gesture of Koncierge.
	AuditReadable bool                 `json:"audit_readable"`
	Items         []connectHistoryItem `json:"items"`
	Gaps          []connectGapOut      `json:"gaps"`
	// JournalFrom is the date of the oldest event of the history of this Connect cluster: before it nothing is known. CompleteFrom is
	// the first complete reading: between the two only the failures and their end were written. 0: there is none.
	JournalFrom  int64 `json:"journal_from"`
	CompleteFrom int64 `json:"complete_from"`
	// ObservedSince is the first reading that saw the connector, and CreatedSeen says that its creation was seen (it was not there at
	// the first reading of the Connect cluster).
	ObservedSince int64 `json:"observed_since"`
	CreatedSeen   bool  `json:"created_seen"`
	// Deleted is set when the connector is gone: what the history knew of it.
	Deleted *connectDeleted `json:"deleted,omitempty"`
	// Truncated: the window holds more than 5,000 events, and the oldest are not in the answer (LoadedFrom is the date of the oldest that is).
	Truncated  bool  `json:"truncated"`
	LoadedFrom int64 `json:"loaded_from,omitempty"`
	// Segments are the stretches of the frise, oldest first.
	Segments []connectSegment `json:"segments"`
}

// connectDeleted is a connector that is gone.
type connectDeleted struct {
	At      int64  `json:"at"`
	FirstMs int64  `json:"first_ms,omitempty"`
	Type    string `json:"type,omitempty"`
	Group   string `json:"group,omitempty"`
	// By, Actor and AuditID say who removed it, as the events do (the entry of the audit trail is for an operator). ReadableUntil is
	// when the journal stops holding its history (the retention of the events after the removal).
	By            string `json:"by,omitempty"`
	Actor         string `json:"actor,omitempty"`
	AuditID       int64  `json:"audit_id,omitempty"`
	ReadableUntil int64  `json:"readable_until,omitempty"`
}

func (h *handlers) connectHistory(w http.ResponseWriter, r *http.Request) {
	c, ok := h.connectOf(w, r)
	if !ok {
		return
	}
	cc := c.connectNamed(r.PathValue("connect"))
	if cc == nil {
		h.s.Fail(w, r, api.NotFound("unknown Kafka Connect cluster"))
		return
	}
	from, to, ok := h.window(w, r, connectHistoryDefault)
	if !ok {
		return
	}
	if to-from > connectHistoryMax*24*3600*1000 {
		h.s.Fail(w, r, api.BadRequest("a window of the history of a connector holds "+strconv.Itoa(connectHistoryMax)+" days at most"))
		return
	}
	name := r.PathValue("connector")
	operator := h.s.User(r).RoleOn(c.Cfg.ID) == auth.RoleOperator
	out := connectHistoryOut{Connect: cc.cfg.Name, Connector: name, From: from, To: to, Items: []connectHistoryItem{}, Gaps: []connectGapOut{}}
	// The failures that follow a restart are read up to 30 minutes past the window.
	reach := min(to+restartHolds, c.clk.Now().UnixMilli())
	filter := store.EventFilter{Types: connectorEventTypes, Subject: cc.cfg.Name + "/" + name}
	evs, _, err := c.hist.SearchEvents(r.Context(), from, max(reach, to), filter, historyEventsMax+1, nil)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if len(evs) > historyEventsMax {
		out.Truncated, evs = true, evs[:historyEventsMax] // the newest are kept: each event holds the whole state, the frise starts again from the oldest
	}
	gapEvs, _, err := c.hist.SearchEvents(r.Context(), from, to, store.EventFilter{Types: []string{store.EvConnectGap}, Subject: cc.cfg.Name}, 500, nil)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// The audit trail is read in the window (plus a margin for the gesture that explains a change at its start), on the exact target. A
	// window that holds more entries than are read gives the newest, and says the trail is not wholly read.
	var entries []store.AuditEntry
	out.AuditReadable = false
	if st := h.s.Store(); st != nil {
		var err error
		entries, err = connecthistory.Gestures(r.Context(), st, c.Cfg.ID+"/"+cc.cfg.Name+"/"+name, c.wallMs(from)-connectAuditMargin, c.wallMs(to))
		out.AuditReadable = err == nil
		if err != nil && !errors.Is(err, connecthistory.ErrAuditQuota) {
			entries = nil
		}
	}
	// The audit trail is dated by the clock of the store, the events and the window by the one of the cluster, which is a replay's own
	// for a cluster that replays its past: the entries are brought to it before anything is compared.
	entries = slices.Clone(entries)
	for i := range entries {
		entries[i].Ts = c.clusterMs(entries[i].Ts)
	}
	items := connectItems(evs, entries, to, c.clk.Now().UnixMilli(), from)
	for i := range items {
		if !operator {
			items[i].AuditID = 0
			delete(items[i].Details, "audit_id")
		}
	}
	if items == nil {
		// A connector with no event in the window has an empty list, not null: the screen reads it as a list.
		items = []connectHistoryItem{}
	}
	out.Items = items
	for _, e := range gapEvs {
		out.Gaps = append(out.Gaps, connectGapOf(e))
	}
	slices.SortFunc(out.Gaps, func(a, b connectGapOut) int { return cmp.Compare(b.From, a.From) })
	if err := c.connectFrise(r.Context(), cc, name, filter, evs, &out); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if out.Deleted != nil && !operator {
		out.Deleted.AuditID = 0
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// connectGapOf reads an event of a gap of the readings.
func connectGapOf(e store.Event) connectGapOut {
	var d map[string]any
	json.Unmarshal(e.Details, &d)
	dur, _ := d["duration_ms"].(float64)
	reason, _ := d["reason"].(string)
	lo, _ := d["read_lo"].(float64)
	hi, _ := d["read_hi"].(float64)
	return connectGapOut{From: int64(lo), To: int64(hi), DurationMs: int64(dur), Reason: reason}
}

// connectAuditMargin is how far before the window the audit trail is read: a gesture that explains a change seen at the start of
// the window may be older than it.
const connectAuditMargin = int64(time.Hour / time.Millisecond)

// historyEventsMax bounds the events of the history of a connector that one answer holds.
const historyEventsMax = 5000

// connectorEventTypes are the events of the history of a connector.
var connectorEventTypes = []string{store.EvConnectorFailed, store.EvConnectorRecovered, store.EvConnectorCreated, store.EvConnectorDeleted,
	store.EvConnectorConfigChange, store.EvConnectorStateChanged}

// connectItems makes the lines of the history, newest first, from the events (those of the window and the 30 minutes after it) and
// the gestures of the audit trail: a gesture that an event names (audit_id) is the line of that event, with its result; the
// others are lines of their own. A restart is said to have held, relapsed or be under observation by the failures that follow it.
func connectItems(evs []store.Event, entries []store.AuditEntry, to, now, from int64) []connectHistoryItem {
	byAudit := map[int64]store.AuditEntry{}
	for _, e := range entries {
		byAudit[e.ID] = e
	}
	// The failures, by the tasks that failed (none: the connector itself, or a failure of the first versions, which names none).
	type failure struct {
		at    int64
		tasks []int
	}
	var failures []failure
	type decoded struct {
		ev store.Event
		d  map[string]any
	}
	var all []decoded
	for _, e := range evs {
		var d map[string]any
		json.Unmarshal(e.Details, &d)
		all = append(all, decoded{e, d})
		if e.Type == store.EvConnectorFailed {
			// A reading made after the capture that dates the event: the date of the event is the one of its reading.
			at := e.TsHi
			if v, ok := d["read_hi"].(float64); ok {
				at = int64(v)
			}
			f := failure{at: at}
			list, _ := d["tasks"].([]any)
			for _, x := range list {
				if m, ok := x.(map[string]any); ok {
					if id, ok := m["id"].(float64); ok {
						f.tasks = append(f.tasks, int(id))
					}
				}
			}
			failures = append(failures, f)
		}
	}
	result := func(entry store.AuditEntry) *restartResult {
		if !strings.HasPrefix(entry.Action, "action.failed.") && entry.Action != "action.connector.restart" && entry.Action != "action.task.restart" {
			return nil
		}
		if strings.HasPrefix(entry.Action, "action.failed.") {
			if connecthistory.AnswerLost(entry) {
				return &restartResult{Kind: resultGestureLost}
			}
			return &restartResult{Kind: resultGestureFailed}
		}
		// The first failure that follows the restart within 30 minutes is its relapse (not the last: the failures that follow it
		// are the same trouble going on).
		// A restart of a task is held or relapsed by the failures of that task; a restart of the connector, by any.
		task := taskOfTarget(entry.Target)
		first := int64(-1)
		for _, f := range failures {
			if f.at > entry.Ts && f.at-entry.Ts <= restartHolds && (first < 0 || f.at < first) &&
				(task == nil || len(f.tasks) == 0 || slices.Contains(f.tasks, *task)) {
				first = f.at
			}
		}
		if first >= 0 {
			return &restartResult{Kind: resultRelapse, AfterMs: first - entry.Ts}
		}
		if now-entry.Ts < restartHolds {
			return &restartResult{Kind: resultObserving}
		}
		return &restartResult{Kind: resultHeld}
	}
	var items []connectHistoryItem
	used := map[int64]bool{}
	for _, x := range all {
		it := connectHistoryItem{Kind: "event", Type: x.ev.Type, Severity: x.ev.Severity, At: x.ev.TsHi, Details: x.d}
		if v, ok := x.d["read_lo"].(float64); ok {
			it.ReadLo = int64(v)
		}
		if v, ok := x.d["read_hi"].(float64); ok {
			it.ReadHi, it.At = int64(v), int64(v)
		}
		it.By, _ = x.d["by"].(string)
		it.Actor, _ = x.d["actor"].(string)
		if v, ok := x.d["audit_id"].(float64); ok {
			it.AuditID = int64(v)
			if e, has := byAudit[it.AuditID]; has {
				used[e.ID] = true
				it.Action = strings.TrimPrefix(strings.TrimPrefix(e.Action, "action."), "failed.")
				it.Task = taskOfTarget(e.Target)
				it.Result = result(e)
			}
		}
		if it.At > to {
			continue // a failure past the window, read only for the result of a restart
		}
		items = append(items, it)
	}
	for _, e := range entries {
		if used[e.ID] || e.Ts < from || e.Ts > to {
			continue
		}
		action := strings.TrimPrefix(e.Action, "action.")
		failed := strings.HasPrefix(action, "failed.")
		action = strings.TrimPrefix(action, "failed.")
		lost := failed && connecthistory.AnswerLost(e)
		it := connectHistoryItem{Kind: "gesture", Type: action, Severity: store.SevInfo, At: e.Ts, By: connecthistory.ByKoncierge, Actor: e.Actor, AuditID: e.ID, Action: action,
			Failed: failed && !lost, Task: taskOfTarget(e.Target), Result: result(e)}
		if lost {
			it.By = connecthistory.ByKonciergeUnsure
		}
		if failed && !lost {
			it.Severity = store.SevWarn
		}
		items = append(items, it)
	}
	slices.SortStableFunc(items, func(a, b connectHistoryItem) int { return cmp.Compare(b.At, a.At) })
	return items
}

// taskOfTarget gives the task of a target <cluster>/<connect>/<connector>/<task>, nil for a connector.
func taskOfTarget(target string) *int {
	parts := strings.Split(target, "/")
	if len(parts) < 4 {
		return nil
	}
	n, err := strconv.Atoi(parts[len(parts)-1])
	if err != nil {
		return nil
	}
	return &n
}
