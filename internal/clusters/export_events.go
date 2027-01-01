package clusters

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/alerts"
	connecthistory "koncierge/internal/connect/history"
	"koncierge/internal/export"
	"koncierge/internal/store"
)

// The streams of events the export reads. The history of each cluster is one
// stream by itself, ordered by (date, id); the audit trail and the phases of
// the alerts are two more, ordered by id.
const (
	streamHistory = "history/" // followed by the ID of the cluster
	streamAudit   = "audit"
	streamAlert   = "alert"
)

// EventFeed gives the export the events of the clusters, of the audit trail and
// of the alerts, and keeps the place each target has reached in them.
type EventFeed struct {
	reg *Registry
	st  *store.Store
}

// EventFeed reads the events from the histories of the clusters and from the
// store, which holds the audit trail, the phases of the alerts and the places of
// the targets.
func (r *Registry) EventFeed(st *store.Store) *EventFeed { return &EventFeed{reg: r, st: st} }

// Streams names the streams: the history of each cluster that opened, then the
// audit trail and the alerts.
func (f *EventFeed) Streams() []string {
	var out []string
	for _, c := range f.reg.list {
		if c.hist != nil {
			out = append(out, streamHistory+c.Cfg.ID)
		}
	}
	return append(out, streamAudit, streamAlert)
}

// Start gives the cursor after which the events dated within back before now
// stand. A history counts by the clock of its cluster, a replay's own.
func (f *EventFeed) Start(ctx context.Context, stream string, back time.Duration) (export.Cursor, error) {
	if id, ok := strings.CutPrefix(stream, streamHistory); ok {
		c, ok := f.reg.byID[id]
		if !ok || c.hist == nil {
			return export.Cursor{}, fmt.Errorf("no history for the cluster %q", id)
		}
		return export.Cursor{TS: c.clk.Now().Add(-back).UnixMilli()}, nil
	}
	since := f.reg.clk.Now().Add(-back).UnixMilli()
	var id int64
	var err error
	switch stream {
	case streamAudit:
		id, err = f.st.AuditBefore(ctx, since)
	case streamAlert:
		id, err = f.st.AlertEventBefore(ctx, since)
	default:
		err = fmt.Errorf("unknown stream %q", stream)
	}
	return export.Cursor{ID: id}, err
}

// Read gives up to limit events after the cursor.
func (f *EventFeed) Read(ctx context.Context, stream string, after export.Cursor, limit int) (export.Page, error) {
	if id, ok := strings.CutPrefix(stream, streamHistory); ok {
		return f.readHistory(ctx, id, after, limit)
	}
	switch stream {
	case streamAudit:
		return f.readAudit(ctx, after, limit)
	case streamAlert:
		return f.readAlerts(ctx, after, limit)
	}
	return export.Page{}, fmt.Errorf("unknown stream %q", stream)
}

func (f *EventFeed) readHistory(ctx context.Context, id string, after export.Cursor, limit int) (export.Page, error) {
	c, ok := f.reg.byID[id]
	if !ok || c.hist == nil {
		return export.Page{}, fmt.Errorf("no history for the cluster %q", id)
	}
	fw, err := c.hist.EventsAfter(ctx, store.EventCursor{TS: after.TS, ID: after.ID}, limit)
	if err != nil {
		return export.Page{}, err
	}
	page := export.Page{Next: after}
	for _, e := range fw.Events {
		page.Events = append(page.Events, historyEvent(id, e))
	}
	if n := len(fw.Events); n > 0 {
		page.Next = export.Cursor{TS: fw.Events[n-1].TsHi, ID: fw.Events[n-1].ID}
	}
	if fw.Gap {
		page.Skipped = 1 // retention took a week, and with it the count of what it held
	}
	// Read to the end, the cursor crosses an idle stretch to a later week, so that
	// the week it stands in can go without it being taken for a loss. It stops
	// at the start of the date: a reading written at that very date still follows.
	if len(fw.Events) < limit && fw.Settled > 0 && store.WeekOf(fw.Settled).FromMs > store.WeekOf(page.Next.TS).FromMs {
		page.Next = export.Cursor{TS: fw.Settled}
	}
	return page, nil
}

func (f *EventFeed) readAudit(ctx context.Context, after export.Cursor, limit int) (export.Page, error) {
	rows, err := f.st.AuditsAfter(ctx, after.ID, limit)
	if err != nil || len(rows) == 0 {
		return export.Page{Next: after}, err
	}
	page := export.Page{Next: export.Cursor{ID: rows[len(rows)-1].ID}, Skipped: gap(after.ID, rows[0].ID)}
	for _, a := range rows {
		page.Events = append(page.Events, f.auditEvent(a))
	}
	return page, nil
}

func (f *EventFeed) readAlerts(ctx context.Context, after export.Cursor, limit int) (export.Page, error) {
	rows, err := f.st.AlertEventsAfter(ctx, after.ID, limit)
	if err != nil || len(rows) == 0 {
		return export.Page{Next: after}, err
	}
	page := export.Page{Next: export.Cursor{ID: rows[len(rows)-1].ID}, Skipped: gap(after.ID, rows[0].ID)}
	for _, e := range rows {
		page.Events = append(page.Events, alertEvent(e))
	}
	return page, nil
}

// gap counts the ids that stand between a cursor and the first row read: the rows
// that retention removed.
func gap(after, first int64) int {
	return int(max(first-after-1, 0))
}

// LoadCursor gives the place of a target in a stream, false when it has none.
func (f *EventFeed) LoadCursor(ctx context.Context, target, stream string) (export.Cursor, bool, error) {
	ts, id, ok, err := f.st.ExportCursor(ctx, target, stream)
	return export.Cursor{TS: ts, ID: id}, ok, err
}

// SaveCursor keeps the place of a target in a stream.
func (f *EventFeed) SaveCursor(ctx context.Context, target, stream string, c export.Cursor) error {
	return f.st.SaveExportCursor(ctx, target, stream, c.TS, c.ID)
}

// The screens an event leads to are those of the web interface, as the router
// of the pages knows them.
func clusterPath(cluster string) string { return "/c/" + url.PathEscape(cluster) }

// historyEvent is a change that the captures saw. Its ID names the week file,
// where the ids of the events start again.
func historyEvent(cluster string, e store.Event) export.Event {
	fields := export.Flatten(connecthistory.Public(e.Type, e.Details))
	if e.TsLo > 0 {
		if fields == nil {
			fields = map[string]string{}
		}
		fields["ts_lo"] = time.UnixMilli(e.TsLo).UTC().Format(time.RFC3339Nano)
	}
	return export.Event{
		Cluster:  cluster,
		ID:       fmt.Sprintf("h:%s:%s:%d", cluster, store.WeekOf(e.TsHi).Key, e.ID),
		At:       time.UnixMilli(e.TsHi).UTC(),
		Source:   export.SourceHistory,
		Type:     e.Type,
		Severity: e.Severity,
		Subject:  e.Subject,
		Message:  historyMessage(e),
		Link:     clusterPath(cluster) + "/events?at=" + strconv.FormatInt(e.TsHi, 10),
		Fields:   fields,
	}
}

// historyMessage words an event in one line: what happened, to what, and the
// figures that say how.
func historyMessage(e store.Event) string {
	var d map[string]any
	json.Unmarshal(e.Details, &d) // a detail that does not read leaves the line shorter
	text := strings.ReplaceAll(e.Type, "_", " ") + " " + e.Subject
	list := func(k string) string {
		l, _ := d[k].([]any)
		parts := make([]string, len(l))
		for i, x := range l {
			parts[i] = fmt.Sprint(x)
		}
		return strings.Join(parts, ",")
	}
	switch e.Type {
	case store.EvLeaderChanged, store.EvQuorumLeaderChanged, store.EvPartitionsAdded, store.EvGroupStateChanged:
		text += fmt.Sprintf(": %v -> %v", d["from"], d["to"])
	case store.EvReplicasChanged, store.EvQuorumVotersChanged:
		text += fmt.Sprintf(": %s -> %s", list("from"), list("to"))
	case store.EvISRShrunk:
		text += fmt.Sprintf(": removed %s, in sync %s", list("removed"), list("isr"))
	case store.EvISRExpanded:
		text += fmt.Sprintf(": added %s, in sync %s", list("added"), list("isr"))
	case store.EvBrokerJoined:
		text += fmt.Sprintf(": %v:%v", d["host"], d["port"])
	case store.EvBrokerLeft:
		text += joinParts(addr(d), part("left: ", d["how"]))
	case store.EvBrokerRestarted:
		var away string
		if ms, ok := d["down_ms"]; ok && ms != nil {
			away = fmt.Sprintf("away %v ms", ms)
		}
		text += joinParts(away, part("left: ", d["how"]))
	case store.EvBrokerLogDirsChanged:
		text += fmt.Sprintf(": %v -> %v log directories", d["before"], d["now"])
	case store.EvGroupRebalanced:
		text += fmt.Sprintf(": generation %v, %d joined, %d left", d["generation"], len(listOf(d, "joined")), len(listOf(d, "left")))
	case store.EvOffsetsRewound:
		text += fmt.Sprintf(": %v partitions, %v messages to read again, by %v", d["partitions_total"], d["messages"], d["by"])
	case store.EvOffsetsRemoved:
		text += fmt.Sprintf(": %v topics, %v partitions, cause %v", d["topics_total"], d["partitions_total"], d["cause"])
	case store.EvGroupClientsChanged:
		text += fmt.Sprintf(": %v new, %v gone", d["new_total"], d["gone_total"])
	case store.EvOffsetBeyondEnd:
		text += fmt.Sprintf(": %v partitions, %v offsets past the end", d["partitions_total"], d["beyond"])
	case store.EvCaptureFailed:
		text += fmt.Sprintf(": %v", d["error"])
	case store.EvMetadataLogGap:
		if from, _ := d["from_offset"].(float64); from < 0 {
			text += ": records let go (buffer full or list cut)"
		} else {
			text += fmt.Sprintf(": offsets %v to %v lost", d["from_offset"], d["to_offset"])
		}
	case store.EvCollectionGap:
		text += fmt.Sprintf(": nothing read for %v ms", d["duration_ms"])
	case store.EvConnectorFailed:
		text += fmt.Sprintf(": %v", d["trace"])
	case store.EvConnectorRecovered:
		text += fmt.Sprintf(": %v", d["state"])
	case store.EvConnectorConfigChange:
		keys := make([]string, 0, len(listOf(d, "changed")))
		for _, x := range listOf(d, "changed") {
			c, _ := x.(map[string]any)
			keys = append(keys, fmt.Sprint(c["key"]))
		}
		text += ": " + strings.Join(keys, ", ")
	case store.EvConnectorStateChanged, store.EvConnectorCreated, store.EvConnectorDeleted:
		text += fmt.Sprintf(" by %v", d["by"])
	case store.EvConnectGap:
		text += fmt.Sprintf(": nothing read for %v ms", d["duration_ms"])
	case store.EvSchemaRegistered:
		text += fmt.Sprintf(": version %v, id %v", d["version"], d["id"])
		if sum, ok := d["summary"].(map[string]any); ok {
			text += fmt.Sprintf(", +%v -%v fields, %v changed", sum["added"], sum["removed"], sum["changed"])
		}
	case store.EvSchemaDeleted:
		how := "softly"
		if d["permanent"] == true {
			how = "for good"
		}
		text += fmt.Sprintf(": version %v, %s", d["version"], how)
	case store.EvSchemaLevelChanged:
		text += fmt.Sprintf(": %v -> %v (%v)", d["from"], d["to"], d["scope"])
	case store.EvSchemaModeChanged:
		text += fmt.Sprintf(": %v -> %v", d["from"], d["to"])
	}
	return strings.TrimSpace(text)
}

// part words one figure of a line, empty when the detail is absent.
func part(label string, v any) string {
	if v == nil {
		return ""
	}
	return label + fmt.Sprint(v)
}

// addr is host:port of a decoded event, whichever of the two it has.
func addr(d map[string]any) string {
	switch h, p := part("", d["host"]), part("", d["port"]); {
	case h != "" && p != "":
		return h + ":" + p
	default:
		return h + p
	}
}

// joinParts is ": a, b" with the empty parts left out, nothing when all are.
func joinParts(parts ...string) string {
	var kept []string
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	if len(kept) == 0 {
		return ""
	}
	return ": " + strings.Join(kept, ", ")
}

// listOf reads a list of a decoded event, empty when it is not one.
func listOf(d map[string]any, key string) []any {
	l, _ := d[key].([]any)
	return l
}

// auditEvent is an entry of the audit trail. What an operator did to a cluster
// (an action, the job of a move) is an action; the rest is the audit.
func (f *EventFeed) auditEvent(a store.AuditEntry) export.Event {
	e := export.Event{
		ID:       "a:" + strconv.FormatInt(a.ID, 10),
		At:       time.UnixMilli(a.Ts).UTC(),
		Source:   export.SourceAudit,
		Type:     a.Action,
		Severity: store.SevInfo,
		Subject:  a.Target,
		Message:  strings.TrimSpace(fmt.Sprintf("%s: %s %s", a.Actor, a.Action, a.Target)),
	}
	if strings.HasPrefix(a.Action, "action.") || strings.HasPrefix(a.Action, "move.") {
		e.Source = export.SourceAction
	}
	switch {
	case strings.HasPrefix(a.Action, "action.failed."), a.Action == "move.paused", a.Action == "alert.failed", a.Action == "alert.dropped",
		a.Action == "login.failure", a.Action == "login.ldap_unavailable":
		e.Severity = store.SevWarn
	}
	// The target of what touches a cluster starts with its ID.
	if id, rest, ok := strings.Cut(a.Target, "/"); ok {
		if _, known := f.reg.byID[id]; known {
			e.Cluster, e.Subject = id, rest
			e.Link = clusterPath(id) + "/journal"
			if strings.HasPrefix(a.Action, "move.") {
				e.Link = clusterPath(id) + "/moves?job=" + url.QueryEscape(rest)
			}
		}
	}
	// What was typed to filter the messages of a topic is not sent out.
	var skip []string
	if strings.HasPrefix(a.Action, "messages.") {
		skip = []string{"key", "value"}
	}
	// The address of a login stays in the journal of audit (a refused or rescue one has it as its target).
	if a.Action == "login" {
		skip = []string{"ip"}
	}
	e.Fields = export.Flatten(a.Details, skip...)
	if e.Fields == nil {
		e.Fields = map[string]string{}
	}
	e.Fields["actor"] = a.Actor
	return e
}

// alertEvent is a phase of an alert, as it was journaled when it was due.
func alertEvent(j store.AlertEvent) export.Event {
	var n alerts.Notification
	json.Unmarshal(j.Payload, &n) // a payload that does not read leaves the event bare
	at := time.UnixMilli(cmp.Or(n.At, j.Ts)).UTC()
	e := export.Event{
		Cluster:  cmp.Or(n.Cluster, j.Cluster),
		ID:       "n:" + strconv.FormatInt(j.ID, 10),
		At:       at,
		Source:   export.SourceAlert,
		Type:     "alert." + n.Phase,
		Severity: n.Severity,
		Subject:  cmp.Or(n.Subject, n.Kind),
		Message:  n.Text(),
	}
	facts := map[string]any{"alert": n.ID, "kind": n.Kind, "total": n.Total, "items": n.Items}
	if n.Since > 0 {
		facts["since"] = time.UnixMilli(n.Since).UTC().Format(time.RFC3339Nano)
	}
	if n.Phase == alerts.PhaseEvent {
		// A notification of events: the rule, what it saw (the types, the first objects are in items), and
		// when the first and the last of them happened (since is the first).
		facts["rule"] = n.Rule
		facts["event_types"] = n.EventTypes
		facts["last"] = time.UnixMilli(n.Last).UTC().Format(time.RFC3339Nano)
		if n.By != "" {
			facts["by"] = n.By
		}
	}
	if d := n.Diagnosis; d != nil {
		diagnosis := map[string]any{"summary": d.Summary}
		figures := map[string]string{}
		for _, f := range d.Facts {
			figures[factKey(f.Label)] = f.Value
		}
		diagnosis["facts"] = figures
		facts["diagnosis"] = diagnosis
	}
	if c := n.Comment; c != nil {
		facts["comment"] = map[string]any{"text": c.Text, "model": c.Model}
	}
	raw, _ := json.Marshal(facts)
	e.Fields = export.Flatten(raw)
	if n.Phase == alerts.PhaseEnd || n.Phase == alerts.PhaseComment {
		e.Severity = store.SevInfo // it is over, or it is a remark on what was said
	}
	e.Link = clusterPath(e.Cluster) + "/alerts"
	return e
}

// factKey makes a name of field of the label of a figure: "Trend (6 h)" is
// trend_6_h.
func factKey(label string) string {
	var b strings.Builder
	underscore := false
	for _, r := range strings.ToLower(label) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			if underscore && b.Len() > 0 {
				b.WriteByte('_')
			}
			underscore = false
			b.WriteRune(r)
		} else {
			underscore = true
		}
	}
	return b.String()
}
