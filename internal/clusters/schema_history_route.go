package clusters

import (
	"encoding/json"
	"net/http"
	"slices"
	"sort"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/schemalog"
	"koncierge/internal/selfwatch"
	"koncierge/internal/store"
)

func registerSchemaHistory(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/schemas/{subject}/history", api.Reader, h.schemaHistory)
}

// How a date is known.
const (
	precisionExact   = "exact"   // the topic of the registry, or a gesture of Koncierge: the second
	precisionBounded = "bounded" // between two readings of Koncierge, or before a date
	precisionUnknown = "unknown" // there before the following began
)

// historyChange is one fact about the subject, with how well its date is known and who did it.
type historyChange struct {
	Kind     string `json:"kind"` // registered, soft_deleted, hard_deleted, level, mode
	Version  int    `json:"version,omitempty"`
	SchemaID int    `json:"schema_id,omitempty"`
	// Value is the level or the mode set; for a level, empty means that the subject follows the global one.
	Value string `json:"value,omitempty"`
	// AtMs is the date, or its high bound when LoMs is set or Precision is bounded; 0 when unknown.
	AtMs      int64  `json:"at_ms,omitempty"`
	LoMs      int64  `json:"lo_ms,omitempty"`
	Precision string `json:"precision"`
	// Source says where the date comes from: topic, gesture, registry, seen, before.
	Source     string `json:"source"`
	Actor      string `json:"actor,omitempty"`
	Approver   string `json:"approver,omitempty"`
	ApprovalID int64  `json:"approval_id,omitempty"`
	// Journal is the target to look for in the journal of the gestures, given to an operator only: a reader sees who did it, not the entry.
	Journal string `json:"journal,omitempty"`
	// Summary is what changed in the content of a version against the one before it (fields added, removed, changed).
	Summary any `json:"summary,omitempty"`
}

// levelSegment is a stretch of time with the level that applied to the subject; Known is false before the following began.
type levelSegment struct {
	FromMs int64  `json:"from_ms"`
	ToMs   int64  `json:"to_ms,omitempty"` // 0: still
	Level  string `json:"level,omitempty"`
	// Own says that the level is the one set on the subject, not the global one.
	Own   bool `json:"own,omitempty"`
	Known bool `json:"known"`
}

// historyTopicOut is where the reading of the topic of the registry stands.
type historyTopicOut struct {
	// State is off (no topic is read), starting, reading, live, denied, absent (the cluster says the topic does not exist) or failing.
	State string `json:"state"`
	Topic string `json:"topic,omitempty"`
	// Host is the cluster that holds the topic.
	Host string `json:"host,omitempty"`
	// ReadTo is the date of the last record read: the changes of the topic are known up to there (ms).
	ReadTo int64  `json:"read_to,omitempty"`
	Next   int64  `json:"next"`
	End    int64  `json:"end"`
	Start  int64  `json:"start"`
	Error  string `json:"error,omitempty"`
	// DeniedSince is when the refusal began (ms); Copy the lines of kafka-acls that grant the rights it asks (Describe and Read on the topic),
	// since Kafka answers the same refusal whether the topic exists or not.
	DeniedSince int64 `json:"denied_since,omitempty"`
	// FailingSince is when the cluster that holds the topic stopped answering (ms), for a reading that is failing.
	FailingSince int64    `json:"failing_since,omitempty"`
	Copy         []string `json:"copy,omitempty"`
	// Foreign counts the records of the topic that match no version of this registry, which are left; Skipped the records that tell no change, by kind.
	Foreign int            `json:"foreign"`
	Skipped map[string]int `json:"skipped,omitempty"`
	// Waiting counts the records that wait for the registry to be read about their subject.
	Waiting int `json:"waiting"`
}

// historyOut is the history of a subject.
type historyOut struct {
	Subject string `json:"subject"`
	collected
	// SinceMs is when Koncierge began to follow the registry: what happened before is dated by the topic, or not at all.
	SinceMs int64           `json:"since_ms,omitempty"`
	Changes []historyChange `json:"changes"`
	Levels  []levelSegment  `json:"levels"`
	// Global are the changes of the level and the mode of the registry.
	Global []historyChange `json:"global"`
	Topic  historyTopicOut `json:"topic"`
}

func precisionOf(c store.SchemaChange) string {
	switch {
	case c.Source == store.SchemaSourceTopic || c.Source == store.SchemaSourceGesture || c.Source == store.SchemaSourceRegistry:
		return precisionExact
	case c.AtMs == 0:
		return precisionUnknown
	}
	return precisionBounded
}

func (h *handlers) schemaHistory(w http.ResponseWriter, r *http.Request) {
	c, ok := h.schemaCluster(w, r)
	if !ok {
		return
	}
	subject := r.PathValue("subject")
	if c.hist == nil {
		h.s.Fail(w, r, api.Error(http.StatusServiceUnavailable, "history_unavailable", "the history of this cluster is not open"))
		return
	}
	operator := h.s.User(r).RoleOn(c.Cfg.ID) == auth.RoleOperator
	rows, err := c.hist.SchemaChanges(r.Context(), subject)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	snap := c.schemaSnapshot()
	if _, listed := slices.BinarySearch(snap.names.names, subject); !listed && len(rows) == 0 {
		if err := snap.unavailable(); err != nil {
			h.s.Fail(w, r, err)
			return
		}
		if !snap.Reading() {
			h.s.Fail(w, r, api.NotFound("Subject '"+subject+"' not found."))
			return
		}
	}
	global, err := c.hist.SchemaChanges(r.Context(), "")
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	out := historyOut{Subject: subject, collected: snap.collected(snap.ListedMs), Changes: []historyChange{}, Levels: []levelSegment{}, Global: []historyChange{}}
	if f, _ := c.hist.SchemaFollow(r.Context()); f != nil {
		out.SinceMs = f.SinceMs
	}
	view := func(row store.SchemaChange) historyChange {
		ch := historyChange{Kind: row.Kind, Version: row.Version, SchemaID: row.SchemaID, Value: row.Value, AtMs: row.AtMs, LoMs: row.LoMs,
			Precision: precisionOf(row), Source: row.Source, Actor: row.Actor, Approver: row.Approver, ApprovalID: row.ApprovalID}
		if operator && (row.Source == store.SchemaSourceGesture || row.Actor != "") { // a gesture dated afterwards by the topic keeps its author
			ch.Journal = c.Cfg.ID + "/" + subject
		}
		if row.Summary != "" {
			ch.Summary = rawJSON(row.Summary)
		}
		return ch
	}
	for _, row := range rows {
		if row.Source == store.SchemaSourceStart {
			continue // the origin of the band of the level, not an event
		}
		out.Changes = append(out.Changes, view(row))
	}
	for _, row := range global {
		if row.Source != store.SchemaSourceStart {
			out.Global = append(out.Global, view(row))
		}
	}
	out.Levels = levelSegments(rows, global)
	out.Topic = c.schemaTopicOut()
	api.WriteJSON(w, http.StatusOK, out)
}

// levelSegments lays out the level of a subject in time from its rows and the global ones: the level in force is the one set on the
// subject, else the global one. Before the first date that is known there is one stretch that is not.
func levelSegments(own, global []store.SchemaChange) []levelSegment {
	type point struct {
		at     int64
		global bool
		value  string
	}
	var pts []point
	for _, r := range own {
		if r.Kind == store.SchemaLevel && r.AtMs > 0 {
			pts = append(pts, point{r.AtMs, false, r.Value})
		}
	}
	for _, r := range global {
		if r.Kind == store.SchemaLevel && r.AtMs > 0 {
			pts = append(pts, point{r.AtMs, true, r.Value})
		}
	}
	sort.SliceStable(pts, func(i, j int) bool { return pts[i].at < pts[j].at })
	out := []levelSegment{}
	var ownLevel, globalLevel string
	last := -1
	for i, p := range pts {
		if p.global {
			globalLevel = p.value
		} else {
			ownLevel = p.value
		}
		level, isOwn := globalLevel, false
		if ownLevel != "" {
			level, isOwn = ownLevel, true
		}
		if i == 0 {
			out = append(out, levelSegment{ToMs: p.at}) // before the first date that is known
		}
		if last >= 0 && out[last].Level == level && out[last].Own == isOwn {
			continue
		}
		if last >= 0 {
			out[last].ToMs = p.at
		} else if level == "" {
			continue // a date that says nothing of the level yet
		}
		out = append(out, levelSegment{FromMs: p.at, Level: level, Own: isOwn, Known: level != ""})
		last = len(out) - 1
	}
	return out
}

func rawJSON(s string) json.RawMessage {
	if !json.Valid([]byte(s)) {
		return nil
	}
	return json.RawMessage(s)
}

// schemaTopicOut says where the reading of the topic of the registry stands.
func (c *Cluster) schemaTopicOut() historyTopicOut {
	h := &c.schemaHist
	h.mu.Lock()
	rd, topic, host, problem, foreign, waiting := h.reader, h.topic, h.host, h.problem, h.foreign, len(h.pending)
	h.mu.Unlock()
	out := historyTopicOut{State: string(schemalog.Starting), Topic: c.schemaHistoryTopic(), Host: host, Foreign: foreign, Waiting: waiting}
	switch {
	case out.Topic == "":
		out.State = string(schemalog.Off)
	case rd == nil && problem != "":
		out.State, out.Error = string(schemalog.Failing), problem
	case rd != nil:
		st := rd.Status()
		out.State, out.Topic = string(st.State), topic
		out.ReadTo, out.Next, out.End, out.Start, out.Error, out.Skipped = st.ReadMs, st.Next, st.End, st.Start, st.Error, st.Skipped
		if st.State == schemalog.Failing && !st.FailedAt.IsZero() {
			out.FailingSince = st.FailedAt.UnixMilli()
		}
		if st.State == schemalog.Denied {
			out.DeniedSince = st.DeniedAt.UnixMilli()
			out.Copy = selfwatch.ACLLines([]selfwatch.Need{
				{Operation: "Describe", Resource: "Topic", Name: topic}, {Operation: "Read", Resource: "Topic", Name: topic}})
		}
	}
	return out
}
