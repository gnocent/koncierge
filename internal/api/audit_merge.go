package api

import (
	"context"
	"encoding/json"

	"koncierge/internal/store"
)

// AuditChange is a change that the collection saw on a cluster, as the page of the journal takes it from the clusters (the
// package clusters reads the histories and fills it; this package does not import it).
type AuditChange struct {
	ID      string // <cluster>/<week>/<id>: the id of an event is only unique in the file of its week
	Cluster string
	Event   store.Event
	// Gesture is the entry of the journal of the gesture of Koncierge that explains the change (0: none).
	Gesture int64
	// Job is the job of moves of Koncierge that moved the partition, when the change is a change of replicas that one explains (0:
	// none: nothing says who moved it); JobKind, JobTarget and JobActor say what it was. A correlation, not a proof.
	Job       int64
	JobKind   string
	JobTarget string
	JobActor  string
	JobAway   []int32
	// Cursor is its place in the list, the value that cbefore takes to go on after it.
	Cursor string
}

// AuditChangePage is what the clusters give for one page of changes. Stopped says that a text search used its budget before the
// page was full: Cursor and StopTS (the date of the stop) say where.
type AuditChangePage struct {
	Changes []AuditChange
	Stopped bool
	Cursor  string
	StopTS  int64
	// Missing lists the clusters whose changes could not be read.
	Missing []string
}

// AuditChangeRequest is what a page asks of the changes: the clusters to read (the ones the caller may read), the filters and the
// cursor.
type AuditChangeRequest struct {
	Clusters []string
	Families []string
	Object   string
	Text     string
	From, To int64
	Limit    int
	After    string
	// Operates says whether the caller is an operator of a cluster: only those are read, whatever Clusters says.
	Operates func(id string) bool
}

// AuditChangeReader reads the changes of some clusters. The clusters register theirs with SetAuditChanges; a server without
// one serves no change.
type AuditChangeReader func(ctx context.Context, req AuditChangeRequest) (AuditChangePage, error)

// AuditItem is one line of the page of the journal: a gesture (an entry of the journal) or a change that the collection saw. A
// change has id 0, a change_id (<cluster>/<week>/<id>), a cursor (the place that cbefore takes) and, when Koncierge made it, the
// gesture that explains it.
type AuditItem struct {
	store.AuditEntry
	// Habits is "computing" when off was asked and the usual hours are not ready: its absence says nothing of the entry.
	Habits   string `json:"habits,omitempty"`
	ChangeID string `json:"change_id,omitempty"`
	Cursor   string `json:"cursor,omitempty"`
	Gesture  int64  `json:"gesture,omitempty"`
	// Job, JobKind, JobTarget and JobActor: the job of moves that moved the partition, for a change of replicas that one explains.
	Job       int64  `json:"job,omitempty"`
	JobKind   string `json:"job_kind,omitempty"`
	JobTarget string `json:"job_target,omitempty"`
	JobActor  string `json:"job_actor,omitempty"`
	// JobAway: for a removal of leaders, the brokers it takes them from (the job is not an election of the preferred leaders).
	JobAway []int32 `json:"job_away,omitempty"`
}

// ScanStopped is the action of the element that says a search stopped on its budget. It is never written in the base.
const ScanStopped = "scan.stopped"

// ChangesMissing is the action of the element that names the clusters whose changes could not be read (a history that does not open
// or does not read). It is never written in the base, and only a page that asked for the changes holds it.
const ChangesMissing = "scan.missing"

// MergeInput is what the two streams gave for one page.
type MergeInput struct {
	Gestures store.AuditPage
	Changes  AuditChangePage
	// Before and CBefore are the cursors that were asked: kept when a stream gives nothing.
	Before  int64
	CBefore string
	Limit   int
}

// MergedPage is the page: at most Limit items, newest first. When a search stopped on its budget before the page was full, the
// last item is the element "scan.stopped", whose details give the cursors to go on from. Each stream advances only by what the
// page took of it.
type MergedPage struct {
	Items []AuditItem
}

// MergeAudit merges the gestures (newest first by number) and the changes (newest first by date) by date, and keeps Limit. At the
// same millisecond a gesture comes before a change. A stream that stopped on its budget is complete only down to its stop: what is
// older than the later of the stops is left to the next call, and the page then ends with the element that says so.
func MergeAudit(in MergeInput) MergedPage {
	limit := in.Limit
	if limit <= 0 {
		limit = 100
	}
	gs, cs := in.Gestures.Entries, in.Changes.Changes
	// The date down to which the streams are complete: the stop of the one that stopped (the newest of them if both did).
	var floor int64 = -1
	if in.Gestures.Stopped {
		floor = in.Gestures.ScannedTo
	}
	if in.Changes.Stopped {
		floor = max(floor, in.Changes.StopTS)
	}
	var items []AuditItem
	lastG, lastC := in.Before, in.CBefore
	i, j := 0, 0
	for len(items) < limit && (i < len(gs) || j < len(cs)) {
		takeGesture := j >= len(cs) || (i < len(gs) && gs[i].Ts >= cs[j].Event.TsHi)
		ts := int64(0)
		if takeGesture {
			ts = gs[i].Ts
		} else {
			ts = cs[j].Event.TsHi
		}
		if ts < floor {
			break // older than where a search stopped: the next call reads it
		}
		if takeGesture {
			items = append(items, AuditItem{AuditEntry: gs[i]})
			lastG = gs[i].ID
			i++
			continue
		}
		items = append(items, changeItem(cs[j]))
		lastC = cs[j].Cursor
		j++
	}
	full := len(items) >= limit
	stopped := (in.Gestures.Stopped || in.Changes.Stopped) && !full
	if stopped {
		// A stream that stopped goes on from where it stopped only when the page took all it had: what it held and the page left
		// (older than the later stop, or past the page) is read again from the last item taken, never skipped. The dates of the
		// journal may go back (a clock set back), so what is left is told by the place in the stream, not by a date.
		g, c := lastG, lastC
		if in.Gestures.Stopped && i == len(gs) {
			g = in.Gestures.Cursor
		}
		if in.Changes.Stopped && j == len(cs) {
			c = in.Changes.Cursor
		}
		d := map[string]any{"before": g, "scanned_to": floor}
		if c != "" {
			d["cbefore"] = c
		}
		raw, _ := json.Marshal(d)
		items = append(items, AuditItem{AuditEntry: store.AuditEntry{Ts: floor, Action: ScanStopped, Details: raw}})
	}
	if len(in.Changes.Missing) > 0 {
		raw, _ := json.Marshal(map[string]any{"clusters": in.Changes.Missing})
		items = append(items, AuditItem{AuditEntry: store.AuditEntry{Action: ChangesMissing, Details: raw}})
	}
	return MergedPage{Items: items}
}

// changeItem is the line of a change.
func changeItem(c AuditChange) AuditItem {
	return AuditItem{
		AuditEntry: store.AuditEntry{
			Ts: c.Event.TsHi, Action: "change." + c.Event.Type, Target: c.Cluster + "/" + c.Event.Subject, Details: c.Event.Details,
			Nature: store.NatureChange, Family: store.ChangeFamily(c.Event.Type),
		},
		ChangeID: c.ID, Cursor: c.Cursor, Gesture: c.Gesture,
		Job: c.Job, JobKind: c.JobKind, JobTarget: c.JobTarget, JobActor: c.JobActor, JobAway: c.JobAway,
	}
}
