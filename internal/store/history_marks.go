package store

import (
	"context"
	"database/sql"
	"errors"
)

// marksSchema is marks.db, next to the week files: what the collector remembers
// of the ends outlasts any week, and one row replaced costs no week a copy.
var marksSchema = []string{`
CREATE TABLE end_marks (
  id   INTEGER PRIMARY KEY CHECK (id = 1),
  data BLOB NOT NULL                          -- encoded by the collector, opaque here
);
`, `
CREATE TABLE group_active (
  name TEXT PRIMARY KEY,
  at   INTEGER NOT NULL                       -- ms: the later of the first sight of the group and its last advance
) WITHOUT ROWID;
`, `
CREATE TABLE group_active_saved (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  at INTEGER NOT NULL                         -- ms: when PutGroupActive last wrote, on the clock of the history
);
`, `
-- The last sign of activity of each object, kept as long as the object exists: no series holds it past its retention.
CREATE TABLE last_activity (
  kind TEXT NOT NULL,                         -- topic, group, cluster
  name TEXT NOT NULL,                         -- the topic or the group; empty for the cluster
  what TEXT NOT NULL,                         -- write, commit, member, since
  at   INTEGER NOT NULL,                      -- ms, as Koncierge observed it
  PRIMARY KEY (kind, name, what)
) WITHOUT ROWID;
`, `
-- The events of the journal that a week file took with it: copied here before the week is deleted, and kept for
-- retention.events (180 days by default). The key is the week and the identifier the event had in it, so that a copy
-- played twice, or cut short and played again, writes each event once. The same columns as event, so that one filter
-- reads both.
CREATE TABLE event_archive (
  week         TEXT NOT NULL,                 -- the key of the week file: 2026-W44
  id           INTEGER NOT NULL,              -- the id of the event in that file
  ts_lo        INTEGER,
  ts_hi        INTEGER NOT NULL,
  type         TEXT NOT NULL,
  severity     TEXT NOT NULL,
  subject      TEXT NOT NULL,
  details_json TEXT,
  PRIMARY KEY (week, id)
) WITHOUT ROWID;
CREATE INDEX event_archive_ts ON event_archive (ts_hi);
CREATE INDEX event_archive_type ON event_archive (type, ts_hi);
`, `
-- The last reading of each connector of Kafka Connect, kept across restarts: what the next reading is compared with,
-- and where its history starts. A row goes with its connector (connector.deleted).
CREATE TABLE connector_state (
  connect      TEXT NOT NULL,                -- the Connect cluster, by its name in the configuration
  name         TEXT NOT NULL,
  first_ms     INTEGER NOT NULL,             -- the first reading that saw it (clock of the cluster)
  created      INTEGER NOT NULL DEFAULT 0,   -- 1: its creation was seen; 0: there at the first reading
  first_state  TEXT NOT NULL,                -- JSON: the "after" at first_ms, never rewritten
  at_ms        INTEGER NOT NULL,             -- the last reading that saw it (clock of the cluster)
  wall_ms      INTEGER NOT NULL,             -- the same reading, clock of the store: matched with the audit
  state        TEXT NOT NULL,                -- JSON: the "after" at at_ms, and what the next reading compares with
  config       TEXT NOT NULL,                -- JSON, masked; kept as it was when the types of the class were unknown
  trace_day    TEXT NOT NULL DEFAULT '',     -- day (zone of the cluster) of the full traces counted
  traces       INTEGER NOT NULL DEFAULT 0,   -- full traces kept that day (bound 48)
  recovered_ms INTEGER NOT NULL DEFAULT 0,   -- last return to running after a failure: base of a relapse
  PRIMARY KEY (connect, name)
) WITHOUT ROWID;
-- Per Connect cluster: since when the whole history is kept, and its last readings.
CREATE TABLE connect_read (
  connect  TEXT PRIMARY KEY,
  since_ms INTEGER NOT NULL,                 -- complete_from: the first reading kept by v30
  ok_ms    INTEGER NOT NULL,                 -- last successful reading (clock of the cluster)
  down_ms  INTEGER NOT NULL DEFAULT 0        -- since when it does not answer; 0: it answers
) WITHOUT ROWID;
`, `
-- What happened to a subject of the registry of this cluster: a version registered or deleted, a level or a mode set.
-- subject '': the global level or mode. One row per fact; no purge.
CREATE TABLE schema_change (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  subject     TEXT NOT NULL,
  kind        TEXT NOT NULL CHECK (kind IN ('registered', 'soft_deleted', 'hard_deleted', 'level', 'mode')),
  version     INTEGER NOT NULL DEFAULT 0,     -- 0 for level and mode
  life        INTEGER NOT NULL DEFAULT 0,     -- the number of the life of the subject: one more each time it is deleted for good and made again
  schema_id   INTEGER NOT NULL DEFAULT 0,
  value       TEXT NOT NULL DEFAULT '',       -- the level or mode set; '': removed (follows the global one)
  at_ms       INTEGER NOT NULL DEFAULT 0,     -- exact date, or high bound; 0: unknown
  lo_ms       INTEGER NOT NULL DEFAULT 0,     -- low bound of a bounded date
  source      TEXT NOT NULL CHECK (source IN ('topic', 'registry', 'seen', 'gesture', 'start', 'before')),
  actor       TEXT NOT NULL DEFAULT '',       -- a gesture: who asked
  approver    TEXT NOT NULL DEFAULT '',       -- a gesture approved: who approved
  approval_id INTEGER NOT NULL DEFAULT 0,
  summary     TEXT                            -- JSON: fields, added, removed, changed (5 names at most each)
);
CREATE UNIQUE INDEX schema_change_version ON schema_change (subject, kind, version, life) WHERE kind IN ('registered', 'soft_deleted', 'hard_deleted');
CREATE INDEX schema_change_subject ON schema_change (subject, at_ms);
-- The last detail read of each subject: what the next reading is compared with, and what the list shows after a restart.
CREATE TABLE schema_subject_state (
  subject    TEXT PRIMARY KEY,
  first_ms   INTEGER NOT NULL,                -- the first reading that saw it
  read_ms    INTEGER NOT NULL,                -- the last detail read; 0: listed, never detailed
  state      TEXT NOT NULL DEFAULT ''         -- JSON {type, versions, deleted_versions, latest:{version,id}, refs, own_level, mode}
) WITHOUT ROWID;
-- The following of the registry of this cluster: since when, where the reading of its topic stands, what it met.
CREATE TABLE schema_follow (
  id           INTEGER PRIMARY KEY CHECK (id = 1),
  since_ms     INTEGER NOT NULL,              -- the first successful reading of the registry
  global_level TEXT NOT NULL DEFAULT '',
  mode         TEXT NOT NULL DEFAULT '',
  topic        TEXT NOT NULL DEFAULT '',      -- the topic read ('': none)
  host_cluster TEXT NOT NULL DEFAULT '',
  next_offset  INTEGER NOT NULL DEFAULT 0,    -- where the reading resumes; back to 0 when topic or cluster change
  foreign_n    INTEGER NOT NULL DEFAULT 0,    -- records of the topic that match no version of this registry
  proven       INTEGER NOT NULL DEFAULT 0,    -- 1: a record matched a version of this registry (the topic is its own)
  pending      TEXT NOT NULL DEFAULT '',      -- JSON: the records that wait for the registry to be read about their subject
  updated_ms   INTEGER NOT NULL
);
`, `
-- The largest timestamp of each partition and the position of its message (ListOffsets at -3), read in the background:
-- what the topics show of their newest message without asking the cluster, and what the next round compares with.
CREATE TABLE newest_stamp (
  topic     TEXT NOT NULL,
  "partition" INTEGER NOT NULL,
  at        INTEGER NOT NULL,                 -- ms, the largest timestamp; -1: no message
  "offset"  INTEGER NOT NULL,                 -- the position of that message; -1: none
  "end"     INTEGER NOT NULL,                 -- the end offset when it was read: what tells whether to ask again
  read_at   INTEGER NOT NULL,                 -- ms, the clock of the cluster
  PRIMARY KEY (topic, "partition")
) WITHOUT ROWID;
`, `
-- The clients of the groups and the machines of the cluster, as the readings saw them: who arrived, who left, since when
-- they are followed. kind: client (a client name in a group), host (an address, grp ''), since (the start of the follow
-- of a group; grp '' for the addresses of the cluster), saved (the instant of the last write, one row).
CREATE TABLE client_seen (
  kind       TEXT NOT NULL,                 -- client, host, since, saved
  grp        TEXT NOT NULL,                 -- the group; '' for host, saved and the since of the cluster
  name       TEXT NOT NULL,                 -- the client name or the address; '' for since and saved
  first_ms   INTEGER NOT NULL DEFAULT 0,    -- the first sight
  last_ms    INTEGER NOT NULL DEFAULT 0,    -- the true last sight (since: the last reading of the group; saved: the instant of the write)
  judged_ms  INTEGER NOT NULL DEFAULT 0,    -- the same, moved on by the time not observed (since: the start of the follow, moved on)
  days       INTEGER NOT NULL DEFAULT 0,    -- distinct days seen
  gap_max_ms INTEGER NOT NULL DEFAULT 0,    -- the longest absence so far
  new_ms     INTEGER NOT NULL DEFAULT 0,    -- when it was said new; 0: never
  gone_ms    INTEGER NOT NULL DEFAULT 0,    -- when it was said gone; 0: never, or back since
  grps       TEXT NOT NULL DEFAULT '',      -- host: its last groups, JSON
  evicted_ms INTEGER NOT NULL DEFAULT 0,    -- since: the last time a full table dropped a row
  PRIMARY KEY (kind, grp, name)
) WITHOUT ROWID;
`}

// archiveSubjectIndex lets the chronicle of an object read the archive by subject, as the weeks do with event_subject. It is
// made at each opening, not in marksSchema: an older marks.db gets it, and the tests that rewind the last migrations of the list stay what they are.
const archiveSubjectIndex = `CREATE INDEX IF NOT EXISTS event_archive_subject ON event_archive (subject, ts_hi)`

// PutMarks replaces what the collector remembers of the ends.
func (h *History) PutMarks(ctx context.Context, data []byte) error {
	done, err := h.writing()
	if err != nil {
		return err
	}
	defer done()
	_, err = h.marks.ExecContext(ctx, `INSERT INTO end_marks(id, data) VALUES (1, ?) ON CONFLICT (id) DO UPDATE SET data = excluded.data`, data)
	return err
}

// Probe is the smallest write the history can make: one row of two numbers, in marks.db, replaced at each call. It
// says whether the disk takes a write again, at the cost of one page, before a flush of the whole series is tried.
func (h *History) Probe(ctx context.Context) error {
	done, err := h.writing()
	if err != nil {
		return err
	}
	defer done()
	if _, err := h.marks.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS probe (id INTEGER PRIMARY KEY CHECK (id = 1), n INTEGER NOT NULL)`); err != nil {
		return err
	}
	_, err = h.marks.ExecContext(ctx, `INSERT INTO probe(id, n) VALUES (1, 1) ON CONFLICT (id) DO UPDATE SET n = n + 1`)
	return err
}

// Marks gives what PutMarks wrote last, nil before the first time.
func (h *History) Marks(ctx context.Context) ([]byte, error) {
	var data []byte
	err := h.marks.QueryRowContext(ctx, `SELECT data FROM end_marks`).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return data, err
}

// PutGroupActive replaces, for each group, the date (ms) of the later of its first sight and its last advance: what
// lets "stopped for N days" outlast a restart of Koncierge. It keeps the instant of the write with them (GroupActive).
func (h *History) PutGroupActive(ctx context.Context, at map[string]int64) error {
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
	if _, err := tx.ExecContext(ctx, `DELETE FROM group_active`); err != nil {
		return err
	}
	st, err := tx.PrepareContext(ctx, `INSERT INTO group_active(name, at) VALUES (?, ?)`)
	if err != nil {
		return err
	}
	defer st.Close()
	for name, ms := range at {
		if _, err := st.ExecContext(ctx, name, ms); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO group_active_saved(id, at) VALUES (1, ?) ON CONFLICT (id) DO UPDATE SET at = excluded.at`, h.clock.Now().UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}

// GroupActive gives what PutGroupActive wrote last, empty before the first time. Only the days that Koncierge observed
// count: each date is moved forward by the time elapsed since that write (the stop of Koncierge, and what came after
// the last write), so that no group becomes older than it was for the sole reason of a stop. Without the instant of
// the write (a file of a former version) the dates are given as written.
func (h *History) GroupActive(ctx context.Context) (map[string]int64, error) {
	out := map[string]int64{}
	var saved int64
	switch err := h.marks.QueryRowContext(ctx, `SELECT at FROM group_active_saved`).Scan(&saved); {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return out, err
	}
	var shift int64
	if saved > 0 {
		shift = max(0, h.clock.Now().UnixMilli()-saved)
	}
	err := queryRows(ctx, h.marks, `SELECT name, at FROM group_active`, nil, func(r *sql.Rows) error {
		var name string
		var ms int64
		if err := r.Scan(&name, &ms); err != nil {
			return err
		}
		out[name] = ms + shift
		return nil
	})
	return out, err
}

// Activity is the date of one sign of activity of an object (ms): see PutLastActivity.
type Activity struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	What string `json:"what"`
	At   int64  `json:"at"`
}

// PutLastActivity writes the given rows and no other: the date of a row replaces the one kept.
func (h *History) PutLastActivity(ctx context.Context, rows []Activity) error {
	if len(rows) == 0 {
		return nil
	}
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
	st, err := tx.PrepareContext(ctx, `INSERT INTO last_activity(kind, name, what, at) VALUES (?, ?, ?, ?) ON CONFLICT (kind, name, what) DO UPDATE SET at = excluded.at`)
	if err != nil {
		return err
	}
	defer st.Close()
	for _, r := range rows {
		if _, err := st.ExecContext(ctx, r.Kind, r.Name, r.What, r.At); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// LastActivity gives every row kept, empty before the first write.
func (h *History) LastActivity(ctx context.Context) ([]Activity, error) {
	var out []Activity
	err := queryRows(ctx, h.marks, `SELECT kind, name, what, at FROM last_activity ORDER BY kind, name, what`, nil, func(r *sql.Rows) error {
		var a Activity
		if err := r.Scan(&a.Kind, &a.Name, &a.What, &a.At); err != nil {
			return err
		}
		out = append(out, a)
		return nil
	})
	return out, err
}

// DeleteLastActivity removes the rows of the given objects (their At is not read): the objects that are gone.
func (h *History) DeleteLastActivity(ctx context.Context, rows []Activity) error {
	if len(rows) == 0 {
		return nil
	}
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
	st, err := tx.PrepareContext(ctx, `DELETE FROM last_activity WHERE kind = ? AND name = ? AND what = ?`)
	if err != nil {
		return err
	}
	defer st.Close()
	for _, r := range rows {
		if _, err := st.ExecContext(ctx, r.Kind, r.Name, r.What); err != nil {
			return err
		}
	}
	return tx.Commit()
}
