package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
)

// What the collector knows of the history of a schema registry lives in marks.db (see marksSchema): the registry is
// per cluster, and what happened to a subject outlasts any week of the history.

// Where a date of a schema change comes from.
const (
	SchemaSourceTopic    = "topic"    // the topic of the registry: exact
	SchemaSourceGesture  = "gesture"  // a gesture of Koncierge: exact, with its author
	SchemaSourceRegistry = "registry" // the date the API gave (ts)
	SchemaSourceSeen     = "seen"     // between two readings of Koncierge
	SchemaSourceStart    = "start"    // the state found at the start of the following
	SchemaSourceBefore   = "before"   // there before the following began
)

// What a schema change is.
const (
	SchemaRegistered  = "registered"
	SchemaSoftDeleted = "soft_deleted"
	SchemaHardDeleted = "hard_deleted"
	SchemaLevel       = "level"
	SchemaMode        = "mode"
)

// SchemaChange is one fact about a subject (Subject "": the global level or mode). AtMs is the date, or its high bound
// when LoMs is set; 0: unknown.
type SchemaChange struct {
	ID      int64  `json:"id"`
	Subject string `json:"subject"`
	Kind    string `json:"kind"`
	Version int    `json:"version"`
	// Life numbers the lives of a subject: it goes up each time the subject is deleted for good and made again, so that
	// what happened to a past life is kept apart from the new one. The reads give the last life only.
	Life       int    `json:"life"`
	SchemaID   int    `json:"schema_id"`
	Value      string `json:"value"` // the level or mode set; "": removed
	AtMs       int64  `json:"at_ms"`
	LoMs       int64  `json:"lo_ms"`
	Source     string `json:"source"`
	Actor      string `json:"actor"`
	Approver   string `json:"approver"`
	ApprovalID int64  `json:"approval_id"`
	Summary    string `json:"summary"` // JSON, "" when none
}

// SchemaSubjectState is the last detail read of a subject, as an opaque JSON document.
type SchemaSubjectState struct {
	Subject string
	FirstMs int64
	ReadMs  int64 // 0: listed, never detailed
	State   string
}

// SchemaFollow is the following of the registry of this cluster.
type SchemaFollow struct {
	SinceMs     int64
	GlobalLevel string
	Mode        string
	Topic       string
	HostCluster string
	NextOffset  int64
	ForeignN    int
	// Proven says that a record of the topic matched a version of this registry; Pending, an opaque JSON, the records that
	// wait for the registry to be read about their subject: both outlast a restart.
	Proven    bool
	Pending   string
	UpdatedMs int64
}

// schemaRank orders the sources of a version: the exact dates replace the API's, which replaces the observed.
func schemaRank(source string) int {
	switch source {
	case SchemaSourceTopic, SchemaSourceGesture:
		return 4
	case SchemaSourceRegistry:
		return 3
	case SchemaSourceSeen:
		return 2
	case SchemaSourceBefore:
		return 1
	}
	return 0
}

type schemaExec interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

const schemaChangeCols = `id, subject, kind, version, life, schema_id, value, at_ms, lo_ms, source, actor, approver, approval_id, COALESCE(summary, '')`

func scanSchemaChange(r interface{ Scan(...any) error }) (SchemaChange, error) {
	var c SchemaChange
	err := r.Scan(&c.ID, &c.Subject, &c.Kind, &c.Version, &c.Life, &c.SchemaID, &c.Value, &c.AtMs, &c.LoMs, &c.Source, &c.Actor, &c.Approver, &c.ApprovalID, &c.Summary)
	return c, err
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// schemaSlackMs is how far two dates of the same fact may be apart and still be that one fact: the clock of the registry and
// the one of Koncierge are not the same, and a gesture is dated after the reading that saw its effect.
const schemaSlackMs = 60_000

// schemaLifeOf is the number of the last life of a subject.
func schemaLifeOf(ctx context.Context, q schemaExec, subject string) (int, error) {
	var life int
	err := q.QueryRowContext(ctx, `SELECT COALESCE(MAX(life), 0) FROM schema_change WHERE subject = ?`, subject).Scan(&life)
	return life, err
}

// upsertSchemaChange writes one change and says whether the rows changed. A version (subject, kind, version) is one
// row of its life: the gesture and the topic (exact) replace the registry's date, which replaces the observed one, which
// replaces "before"; a source of the same rank or lower leaves the row alone, except that a gesture and the topic complete
// each other (the date of the topic, the author of the gesture). A version that comes again after it was deleted for good
// opens a new life of the subject, whose rows are kept apart from the old ones. A level or a mode is a row of its own at
// each date; the topic's and the gesture's, exact, replace the observed one of the same value that is within a minute of them.
func upsertSchemaChange(ctx context.Context, q schemaExec, c SchemaChange) (bool, error) {
	life, err := schemaLifeOf(ctx, q, c.Subject)
	if err != nil {
		return false, err
	}
	if c.Kind == SchemaLevel || c.Kind == SchemaMode {
		return upsertSchemaSetting(ctx, q, c, life)
	}
	if c.Kind == SchemaRegistered && c.Source != SchemaSourceBefore && c.Source != SchemaSourceStart && c.AtMs > 0 {
		// Dated after the deletion for good of that version in the last life (or within the window that dates it): the subject
		// was made again. Dated before the deletion of an earlier life: a record of that life, read again.
		ended := func(life int) (pivot int64, ok bool, err error) {
			var hiMs, loMs int64
			err = q.QueryRowContext(ctx, `SELECT at_ms, lo_ms FROM schema_change WHERE subject = ? AND kind = ? AND version = ? AND life = ?`,
				c.Subject, SchemaHardDeleted, c.Version, life).Scan(&hiMs, &loMs)
			if errors.Is(err, sql.ErrNoRows) {
				return 0, false, nil
			}
			if pivot = hiMs + 1; loMs > 0 {
				pivot = loMs
			}
			return pivot, err == nil, err
		}
		if pivot, ok, err := ended(life); err != nil {
			return false, err
		} else if ok && c.AtMs >= pivot {
			life++
		}
		for life > 0 {
			pivot, ok, err := ended(life - 1)
			if err != nil {
				return false, err
			}
			if !ok || c.AtMs >= pivot {
				break
			}
			life--
		}
	}
	old, err := scanSchemaChange(q.QueryRowContext(ctx, `SELECT `+schemaChangeCols+` FROM schema_change WHERE subject = ? AND kind = ? AND version = ? AND life = ?`, c.Subject, c.Kind, c.Version, life))
	if errors.Is(err, sql.ErrNoRows) {
		_, err := q.ExecContext(ctx, `INSERT INTO schema_change(subject, kind, version, life, schema_id, value, at_ms, lo_ms, source, actor, approver, approval_id, summary) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			c.Subject, c.Kind, c.Version, life, c.SchemaID, c.Value, c.AtMs, c.LoMs, c.Source, c.Actor, c.Approver, c.ApprovalID, nullable(c.Summary))
		return err == nil, err
	}
	if err != nil {
		return false, err
	}
	ro, rn := schemaRank(old.Source), schemaRank(c.Source)
	next := old
	switch {
	case rn > ro:
		next.AtMs, next.LoMs, next.Source = c.AtMs, c.LoMs, c.Source
	case rn == 1 && ro == 1 && old.AtMs == 0 && c.AtMs != 0:
		// "before", with the high bound that a soft deletion read in the topic gives: it says more than "before" alone
		next.AtMs, next.LoMs = c.AtMs, c.LoMs
	case rn == ro && rn == 4 && old.Source != c.Source:
		if c.Source == SchemaSourceTopic { // the exact date of the topic, kept with the author of the gesture
			next.AtMs, next.LoMs, next.Source = c.AtMs, c.LoMs, c.Source
		}
	}
	if c.Actor != "" && next.Actor == "" {
		next.Actor, next.Approver, next.ApprovalID = c.Actor, c.Approver, c.ApprovalID
	}
	if c.SchemaID != 0 && next.SchemaID == 0 {
		next.SchemaID = c.SchemaID
	}
	if c.Summary != "" && next.Summary == "" {
		next.Summary = c.Summary
	}
	if next == old {
		return false, nil
	}
	_, err = q.ExecContext(ctx, `UPDATE schema_change SET schema_id = ?, at_ms = ?, lo_ms = ?, source = ?, actor = ?, approver = ?, approval_id = ?, summary = ? WHERE id = ?`,
		next.SchemaID, next.AtMs, next.LoMs, next.Source, next.Actor, next.Approver, next.ApprovalID, nullable(next.Summary), old.ID)
	return err == nil, err
}

// upsertSchemaSetting writes a level or a mode (a row at each date). The same fact comes from several sides: the reading that
// saw it (seen, with the window between two readings), the topic (exact) and the gesture that made it (exact, with its author).
// They are one row: the exact date and the author are kept, whatever the order they come in.
func upsertSchemaSetting(ctx context.Context, q schemaExec, c SchemaChange, life int) (bool, error) {
	same := `subject = ? AND kind = ? AND value = ? AND life = ?`
	args := []any{c.Subject, c.Kind, c.Value, life}
	// within a minute of this one: the date of a row, or the window of a sighting
	within := `at_ms >= ? AND CASE WHEN lo_ms > 0 THEN lo_ms ELSE at_ms END <= ?`
	drop := func() error {
		_, err := q.ExecContext(ctx, `DELETE FROM schema_change WHERE `+same+` AND source = 'seen' AND `+within,
			append(slices.Clone(args), c.AtMs-schemaSlackMs, c.AtMs+schemaSlackMs)...)
		return err
	}
	if c.Source == SchemaSourceTopic || c.Source == SchemaSourceGesture {
		other := SchemaSourceGesture
		if c.Source == SchemaSourceGesture {
			other = SchemaSourceTopic
		}
		row, err := scanSchemaChange(q.QueryRowContext(ctx, `SELECT `+schemaChangeCols+` FROM schema_change WHERE `+same+` AND source = ? AND `+within+` ORDER BY ABS(at_ms - ?) LIMIT 1`,
			append(slices.Clone(args), other, c.AtMs-schemaSlackMs, c.AtMs+schemaSlackMs, c.AtMs)...))
		switch {
		case err == nil:
			// the other exact side of the same fact: one row, with the date of the topic and the author of the gesture
			next := row
			if c.Source == SchemaSourceTopic {
				next.AtMs, next.LoMs, next.Source = c.AtMs, c.LoMs, SchemaSourceTopic
			}
			if c.Actor != "" && next.Actor == "" {
				next.Actor, next.Approver, next.ApprovalID = c.Actor, c.Approver, c.ApprovalID
			}
			if err := drop(); err != nil {
				return false, err
			}
			if next == row {
				return false, nil
			}
			_, err := q.ExecContext(ctx, `UPDATE schema_change SET at_ms = ?, lo_ms = ?, source = ?, actor = ?, approver = ?, approval_id = ? WHERE id = ?`,
				next.AtMs, next.LoMs, next.Source, next.Actor, next.Approver, next.ApprovalID, row.ID)
			return err == nil, err
		case !errors.Is(err, sql.ErrNoRows):
			return false, err
		}
		if err := drop(); err != nil {
			return false, err
		}
	}
	if c.Source == SchemaSourceSeen {
		// what the topic or a gesture already says exactly is not sighted a second time
		from := c.LoMs
		if from == 0 {
			from = c.AtMs
		}
		var n int
		if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_change WHERE `+same+` AND source IN ('topic', 'gesture') AND at_ms BETWEEN ? AND ?`,
			append(slices.Clone(args), from-schemaSlackMs, c.AtMs+schemaSlackMs)...).Scan(&n); err != nil {
			return false, err
		}
		if n > 0 {
			return false, nil
		}
	}
	// the same fact twice (a record read again) is one row
	var n int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_change WHERE `+same+` AND source = ? AND at_ms = ? AND lo_ms = ?`,
		append(slices.Clone(args), c.Source, c.AtMs, c.LoMs)...).Scan(&n); err != nil {
		return false, err
	}
	if n > 0 {
		return false, nil
	}
	_, err := q.ExecContext(ctx, `INSERT INTO schema_change(subject, kind, version, life, schema_id, value, at_ms, lo_ms, source, actor, approver, approval_id, summary) VALUES (?, ?, 0, ?, 0, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.Subject, c.Kind, life, c.Value, c.AtMs, c.LoMs, c.Source, c.Actor, c.Approver, c.ApprovalID, nullable(c.Summary))
	return err == nil, err
}

// UpsertSchemaChange writes one change (see upsertSchemaChange) and says whether anything changed.
func (h *History) UpsertSchemaChange(ctx context.Context, c SchemaChange) (bool, error) {
	done, err := h.writing()
	if err != nil {
		return false, err
	}
	defer done()
	return upsertSchemaChange(ctx, h.marks, c)
}

func (h *History) schemaChanges(ctx context.Context, where string, args ...any) ([]SchemaChange, error) {
	var out []SchemaChange
	err := queryRows(ctx, h.marks, `SELECT `+schemaChangeCols+` FROM schema_change `+where, args, func(r *sql.Rows) error {
		c, err := scanSchemaChange(r)
		out = append(out, c)
		return err
	})
	return out, err
}

// SchemaChanges gives what happened to one subject in its last life ("": the global level and mode), the oldest first; the
// changes of unknown date come before the rest, as they happened before what is known.
func (h *History) SchemaChanges(ctx context.Context, subject string) ([]SchemaChange, error) {
	return h.schemaChanges(ctx, `WHERE subject = ? AND life = (SELECT COALESCE(MAX(life), 0) FROM schema_change WHERE subject = ?) ORDER BY CASE WHEN at_ms = 0 THEN 0 ELSE 1 END, at_ms, id`, subject, subject)
}

// SchemaLastChange is what the last life of a subject says of its latest change: LastMs its date (0: unknown), Kind what
// it was, Version the version it touched (0 for a level or a mode), VersionMs the date of its latest registered version (0: unknown, as before the following), Unsigned
// that it has no author (observed, not a gesture of Koncierge), Versions how many versions were registered from sinceMs
// on (a version of unknown date is never counted).
type SchemaLastChange struct {
	Kind      string
	Version   int
	VersionMs int64
	LastMs    int64
	Unsigned  bool
	Versions  int
}

// SchemaLastChanges gives, for every subject that has a change in its last life, its SchemaLastChange, in one query. The
// global level and mode (subject "") are not a subject. The state found when the following started is not a change.
func (h *History) SchemaLastChanges(ctx context.Context, sinceMs int64) (map[string]SchemaLastChange, error) {
	out := map[string]SchemaLastChange{}
	live := map[string]map[int]int64{} // by subject, when each version that is not deleted was registered
	err := queryRows(ctx, h.marks, `SELECT c.subject, c.kind, c.version, c.at_ms, c.actor FROM schema_change c
		WHERE c.subject <> '' AND c.source <> ? AND c.life = (SELECT MAX(life) FROM schema_change WHERE subject = c.subject)
		ORDER BY c.subject, CASE WHEN c.at_ms = 0 THEN 0 ELSE 1 END, c.at_ms, c.id`, []any{SchemaSourceStart}, func(r *sql.Rows) error {
		var subject, kind, actor string
		var version int
		var at int64
		if err := r.Scan(&subject, &kind, &version, &at, &actor); err != nil {
			return err
		}
		l := out[subject]
		touched := version
		if kind == l.Kind && at == l.LastMs {
			touched = max(version, l.Version) // several versions at once: the latest of them
		}
		l.Kind, l.Version, l.LastMs, l.Unsigned = kind, touched, at, actor == "" // the rows come oldest first: the last one read is the latest change
		switch kind {
		case SchemaRegistered:
			if live[subject] == nil {
				live[subject] = map[int]int64{}
			}
			live[subject][version] = at
			l.VersionMs = at // kept for a subject that has no live version left
		case SchemaSoftDeleted, SchemaHardDeleted:
			delete(live[subject], version)
		}
		if kind == SchemaRegistered && at > 0 && at >= sinceMs {
			l.Versions++
		}
		out[subject] = l
		return nil
	})
	for subject, versions := range live {
		if len(versions) == 0 {
			continue
		}
		last := 0
		for v := range versions {
			last = max(last, v)
		}
		l := out[subject]
		l.VersionMs = versions[last]
		out[subject] = l
	}
	return out, err
}

// SchemaSubjectStates gives the last detail read of every subject, empty before the first write.
func (h *History) SchemaSubjectStates(ctx context.Context) ([]SchemaSubjectState, error) {
	var out []SchemaSubjectState
	err := queryRows(ctx, h.marks, `SELECT subject, first_ms, read_ms, state FROM schema_subject_state ORDER BY subject`, nil, func(r *sql.Rows) error {
		var s SchemaSubjectState
		err := r.Scan(&s.Subject, &s.FirstMs, &s.ReadMs, &s.State)
		out = append(out, s)
		return err
	})
	return out, err
}

// PutSchemaSubjectStates replaces the state of the given subjects, writes the given changes and forgets the states of
// the subjects in gone (their changes stay: what happened to them is history), all or nothing.
func (h *History) PutSchemaSubjectStates(ctx context.Context, states []SchemaSubjectState, changes []SchemaChange, gone []string) error {
	done, err := h.writing()
	if err != nil {
		return err
	}
	defer done()
	tx, err := h.marks.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // no effect after the commit
	for _, s := range states {
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_subject_state(subject, first_ms, read_ms, state) VALUES (?, ?, ?, ?)
			ON CONFLICT (subject) DO UPDATE SET read_ms = excluded.read_ms, state = excluded.state`, s.Subject, s.FirstMs, s.ReadMs, s.State); err != nil {
			return err
		}
	}
	for _, name := range gone {
		if _, err := tx.ExecContext(ctx, `DELETE FROM schema_subject_state WHERE subject = ?`, name); err != nil {
			return err
		}
	}
	for _, c := range changes {
		if _, err := upsertSchemaChange(ctx, tx, c); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SchemaFollow gives the following of the registry, nil before its first reading.
func (h *History) SchemaFollow(ctx context.Context) (*SchemaFollow, error) {
	var f SchemaFollow
	err := h.marks.QueryRowContext(ctx, `SELECT since_ms, global_level, mode, topic, host_cluster, next_offset, foreign_n, proven, pending, updated_ms FROM schema_follow`).
		Scan(&f.SinceMs, &f.GlobalLevel, &f.Mode, &f.Topic, &f.HostCluster, &f.NextOffset, &f.ForeignN, &f.Proven, &f.Pending, &f.UpdatedMs)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &f, nil
}

// PutSchemaFollow replaces the following of the registry.
func (h *History) PutSchemaFollow(ctx context.Context, f SchemaFollow) error {
	done, err := h.writing()
	if err != nil {
		return err
	}
	defer done()
	_, err = h.marks.ExecContext(ctx, `INSERT INTO schema_follow(id, since_ms, global_level, mode, topic, host_cluster, next_offset, foreign_n, proven, pending, updated_ms) VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET since_ms = excluded.since_ms, global_level = excluded.global_level, mode = excluded.mode, topic = excluded.topic,
		host_cluster = excluded.host_cluster, next_offset = excluded.next_offset, foreign_n = excluded.foreign_n, proven = excluded.proven, pending = excluded.pending, updated_ms = excluded.updated_ms`,
		f.SinceMs, f.GlobalLevel, f.Mode, f.Topic, f.HostCluster, f.NextOffset, f.ForeignN, f.Proven, f.Pending, f.UpdatedMs)
	return err
}
