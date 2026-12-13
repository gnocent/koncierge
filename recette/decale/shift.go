package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"koncierge/internal/series"
	"koncierge/internal/store"
)

// tableSpec says, for one table of the week files or of marks.db, which columns are dates and which are not. The
// test of the tool reads the schema that the store really creates and fails on a column that is in neither list:
// a migration that adds a date must be told here, or its dates would not be shifted.
type tableSpec struct {
	dates  []string // ms, except series_block.start (seconds)
	others []string
	custom bool // shifted and cut by hand below, not by the generic lines
}

var weekTables = map[string]tableSpec{
	"meta":    {custom: true, others: []string{"key", "value"}}, // last_ts, last_seen_ts, moves_at, compacted are dates
	"capture": {dates: []string{"ts"}, others: []string{"id", "kind", "status", "duration_ms", "brokers", "topics", "partitions", "replicas", "offline", "under_replicated", "under_min_isr", "groups", "error"}},
	"broker_iv": {dates: []string{"valid_from", "valid_to"},
		others: []string{"id", "host", "port", "rack", "config_json"}},
	"quorum_iv": {dates: []string{"valid_from", "valid_to"},
		others: []string{"leader", "leader_epoch", "voters", "observers"}},
	"topic_iv": {dates: []string{"valid_from", "valid_to"},
		others: []string{"name", "topic_id", "internal", "partitions", "min_isr", "config_json"}},
	"partition_iv": {dates: []string{"valid_from", "valid_to"},
		others: []string{"topic", "partition", "leader", "leader_epoch", "replicas", "isr", "offline", "adding", "removing"}},
	"group_iv": {dates: []string{"valid_from", "valid_to"},
		others: []string{"name", "state", "type", "protocol_type", "protocol", "coordinator", "members_json"}},
	"broker_stale_iv": {dates: []string{"since", "values_at", "valid_from", "valid_to"}, others: []string{"broker"}},
	// The intervals of the problems (v35): closed_ms NULL is still open, and stays NULL. Their markers are in meta (issues_since, issues_gap:<from> = <to>).
	"issue_iv":      {dates: []string{"opened_ms", "closed_ms"}, others: []string{"key", "kind", "level"}},
	"logdir_metric": {custom: true, dates: []string{"ts"}, others: []string{"broker", "dir", "total", "usable", "used"}}, // ts is in the key
	"replica_size":  {dates: []string{"ts"}, others: []string{"topic", "partition", "broker", "size"}},
	"event":         {dates: []string{"ts_lo", "ts_hi"}, others: []string{"id", "type", "severity", "subject", "details_json"}}, // details_json: see lastFetch
	"series_key":    {others: []string{"id", "kind", "key"}},
	"series_block":  {custom: true, dates: []string{"start", "seg"}, others: []string{"step", "kid", "data"}}, // data: a header with the start, and the values of capture_at
}

var marksTables = map[string]tableSpec{
	"end_marks":          {custom: true, others: []string{"id", "data"}}, // dates in the blob: deleted, not shifted
	"group_active":       {custom: true, dates: []string{"at"}, others: []string{"name"}},
	"group_active_saved": {custom: true, dates: []string{"at"}, others: []string{"id"}},
	"last_activity":      {custom: true, dates: []string{"at"}, others: []string{"kind", "name", "what"}},
	"event_archive":      {custom: true, dates: []string{"ts_lo", "ts_hi"}, others: []string{"week", "id", "type", "severity", "subject", "details_json"}}, // week is a key, not a date
	// The dated history of Connect and of the registry (v30): 0 is "unknown" or "never", and stays 0.
	"connector_state": {custom: true, dates: []string{"first_ms", "at_ms", "wall_ms", "recovered_ms"},
		others: []string{"connect", "name", "created", "first_state", "state", "config", "trace_day", "traces"}}, // trace_day: a day, emptied (its count starts again)
	"connect_read":         {custom: true, dates: []string{"since_ms", "ok_ms", "down_ms"}, others: []string{"connect"}},
	"schema_change":        {custom: true, dates: []string{"at_ms", "lo_ms"}, others: []string{"id", "subject", "kind", "version", "life", "schema_id", "value", "source", "actor", "approver", "approval_id", "summary"}},
	"schema_subject_state": {custom: true, dates: []string{"first_ms", "read_ms"}, others: []string{"subject", "state"}},
	"schema_follow": {custom: true, dates: []string{"since_ms", "updated_ms"},
		others: []string{"id", "global_level", "mode", "topic", "host_cluster", "next_offset", "foreign_n", "proven", "pending"}},
	"newest_stamp": {custom: true, dates: []string{"at", "read_at"}, others: []string{"topic", "partition", "offset", "end"}}, // at -1: no message, stays -1
	// The clients seen (B3c): 0 is "never" (new_ms, gone_ms, evicted_ms) or "unknown", and stays 0; the row "saved" is the cut.
	"client_seen": {custom: true, dates: []string{"first_ms", "last_ms", "judged_ms", "new_ms", "gone_ms", "evicted_ms"},
		others: []string{"kind", "grp", "name", "days", "gap_max_ms", "grps"}},
}

// intervalTables are the tables whose rows are valid from a date to another (NULL: still open).
var intervalTables = []string{"broker_iv", "quorum_iv", "topic_iv", "partition_iv", "group_iv", "broker_stale_iv"}

// lastFetch is the one date that a table keeps inside a JSON column: the event broker_left says when the broker last
// fetched from the quorum (ms).
const lastFetch = `json_extract(details_json, '$.last_fetch')`

// openWeek opens a week file for writing, with a reader beside it, after checking it is in the format this tool knows.
func openWeek(path string) (w, r *sql.DB, err error) {
	w, err = store.OpenDB(path, true)
	if err != nil {
		return nil, nil, err
	}
	r, err = store.OpenDB(path, false)
	if err != nil {
		w.Close()
		return nil, nil, err
	}
	if err := checkFormat(w); err != nil {
		w.Close()
		r.Close()
		return nil, nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return w, r, nil
}

// checkFormat says the file is in the format of the blocks this tool reads: series_block of the key (step, start,
// kid, seg), which is the one the store converts to. The conversion happens at the opening through the store.
func checkFormat(db *sql.DB) error {
	rows, err := db.Query(`SELECT name FROM pragma_table_info('series_block') WHERE pk > 0 ORDER BY pk`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var key []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return err
		}
		key = append(key, n)
	}
	if fmt.Sprint(key) != "[step start kid seg]" {
		return fmt.Errorf("series_block has the key %v: the file was not converted by the store, or its format changed", key)
	}
	return rows.Err()
}

func closeBoth(w, r *sql.DB) error {
	var errs []error
	if _, err := w.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(append(errs, r.Close(), w.Close())...)
}

// shiftCluster renames each week file to the week it moves to and shifts every date in it by d ms (a whole number
// of weeks).
func shiftCluster(ctx context.Context, dir string, d int64) error {
	if d == 0 {
		return nil
	}
	if d%(7*86400*1000) != 0 {
		return fmt.Errorf("a shift of %d ms is not a whole number of weeks", d)
	}
	files, err := listWeeks(dir)
	if err != nil {
		return err
	}
	// Newest first: a file never takes the name of one that is still there.
	for i := len(files) - 1; i >= 0; i-- {
		f := files[i]
		newName := store.WeekOf(f.wk.FromMs+d).Key + ".db"
		if err := os.Rename(filepath.Join(dir, f.name), filepath.Join(dir, newName)); err != nil {
			return err
		}
		if err := shiftWeek(ctx, filepath.Join(dir, newName), d); err != nil {
			return fmt.Errorf("%s: %w", f.name, err)
		}
	}
	return nil
}

func shiftWeek(ctx context.Context, path string, d int64) error {
	w, r, err := openWeek(path)
	if err != nil {
		return err
	}
	if err := shiftTables(ctx, w, d); err != nil {
		closeBoth(w, r)
		return err
	}
	if err := shiftBlocks(ctx, w, r, d); err != nil {
		closeBoth(w, r)
		return err
	}
	return closeBoth(w, r)
}

func shiftTables(ctx context.Context, db *sql.DB, d int64) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// The markers of the file. moves_at is 0 when no reading of the moves ever succeeded: that stays 0.
	if _, err := tx.ExecContext(ctx, `UPDATE meta SET value = CAST(CAST(value AS INTEGER) + ? AS TEXT)
		WHERE key IN ('last_ts', 'last_seen_ts', 'compacted', 'issues_since') OR (key = 'moves_at' AND value <> '0')`, d); err != nil {
		return err
	}
	// The gaps of the tracking of the problems: the start is in the key, the end in the value. Renamed in two steps, so that a
	// shifted key never meets one not yet shifted.
	for _, q := range []string{
		`UPDATE meta SET key = 'issues_shift:' || (CAST(substr(key, 12) AS INTEGER) + ?1), value = CAST(CAST(value AS INTEGER) + ?1 AS TEXT) WHERE key LIKE 'issues_gap:%'`,
		`UPDATE meta SET key = 'issues_gap:' || substr(key, 14) WHERE key LIKE 'issues_shift:%'`,
	} {
		if _, err := tx.ExecContext(ctx, q, d); err != nil {
			return err
		}
	}
	names := make([]string, 0, len(weekTables))
	for name := range weekTables {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		spec := weekTables[name]
		if spec.custom || len(spec.dates) == 0 {
			continue
		}
		set := ""
		for i, c := range spec.dates {
			if i > 0 {
				set += ", "
			}
			set += c + " = " + c + " + ?" // NULL stays NULL: a valid_to still open
		}
		args := make([]any, len(spec.dates))
		for i := range args {
			args[i] = d
		}
		if _, err := tx.ExecContext(ctx, "UPDATE "+name+" SET "+set, args...); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE event SET details_json = json_set(details_json, '$.last_fetch', `+lastFetch+` + ?)
		WHERE `+lastFetch+` IS NOT NULL`, d); err != nil {
		return err
	}
	// ts is in the key of logdir_metric, and a keyframe copies rows of the week before: the shifted dates of the
	// old ones could be those of the new ones, and an update of the key stops at the first double. Through the
	// negative dates, no row meets another.
	if _, err := tx.ExecContext(ctx, `UPDATE logdir_metric SET ts = -ts`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE logdir_metric SET ts = ? - ts`, d); err != nil {
		return err
	}
	return tx.Commit()
}

// shiftBlocks shifts the blocks of series: the start and the segment of the key, and the start in the header of the
// block. The values of capture_at are Unix seconds, shifted too. A week file holds the blocks that start in its
// week, so a shift by a week or more never puts a key on another that is still there.
func shiftBlocks(ctx context.Context, w, r *sql.DB, d int64) error {
	ds := d / 1000
	dates, err := captureAtKeys(ctx, r)
	if err != nil {
		return err
	}
	rows, err := r.QueryContext(ctx, `SELECT step, start, kid, seg, data FROM series_block ORDER BY step, start, kid, seg`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var tx *sql.Tx
	var st *sql.Stmt
	var vals []int64
	n := 0
	commit := func() error {
		if tx == nil {
			return nil
		}
		st.Close()
		err := tx.Commit()
		tx, st = nil, nil
		return err
	}
	defer func() {
		if tx != nil {
			tx.Rollback()
		}
	}()
	for rows.Next() {
		var step, start, kid, seg int64
		var data []byte
		if err := rows.Scan(&step, &start, &kid, &seg, &data); err != nil {
			return err
		}
		b, err := series.DecodeInto(data, vals)
		if err != nil {
			return fmt.Errorf("block of step %d, start %d, series %d: %w", step, start, kid, err)
		}
		vals = b.Vals[:0]
		if dates[kid] {
			for i, v := range b.Vals {
				if v != series.Missing {
					b.Vals[i] = v + ds
				}
			}
		}
		if tx == nil {
			if tx, err = w.BeginTx(ctx, nil); err != nil {
				return err
			}
			if st, err = tx.PrepareContext(ctx, `UPDATE series_block SET start = ?, seg = ?, data = ? WHERE step = ? AND start = ? AND kid = ? AND seg = ?`); err != nil {
				return err
			}
		}
		if _, err := st.ExecContext(ctx, start+ds, seg+d, series.Encode(b.Start+ds, b.Step, b.Vals), step, start, kid, seg); err != nil {
			return err
		}
		if n++; n%50000 == 0 {
			if err := commit(); err != nil {
				return err
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return commit()
}

// captureAtKeys is the set of the series ids of the kind capture_at, whose values are dates.
func captureAtKeys(ctx context.Context, db *sql.DB) (map[int64]bool, error) {
	rows, err := db.QueryContext(ctx, `SELECT id FROM series_key WHERE kind = 'capture_at'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// cutCluster takes off what falls after cut (ms): the files that begin after it, and in the week that holds it, every
// row, interval and block. result gets the first and the last capture kept and the week files.
func cutCluster(ctx context.Context, dir string, cut int64, res *result) error {
	d := res.Shift
	files, err := listWeeks(dir)
	if err != nil {
		return err
	}
	for _, f := range files {
		path := filepath.Join(dir, f.name)
		if f.wk.FromMs > cut {
			if err := removeWeek(dir, f.name); err != nil {
				return err
			}
			continue
		}
		w, r, err := openWeek(path)
		if err != nil {
			return err
		}
		first, last, err := cutWeek(ctx, w, r, cut, f.wk.ToMs > cut)
		if err := errors.Join(err, closeBoth(w, r)); err != nil {
			return fmt.Errorf("%s: %w", f.name, err)
		}
		if last == 0 { // no capture of the week is left
			if err := removeWeek(dir, f.name); err != nil {
				return err
			}
			continue
		}
		if res.First == 0 {
			res.First = first
		}
		res.End = last
		res.WeekFiles = append(res.WeekFiles, f.wk.Key)
	}
	if res.End == 0 {
		return errors.New("nothing is left of the history after the cut")
	}
	return cutMarks(ctx, dir, d, cut)
}

// cutWeek cuts one week file at cut when it holds it (open: the week has not ended at cut), and caps its markers. It
// gives the first and the last capture (ms), 0 when none is left.
func cutWeek(ctx context.Context, w, r *sql.DB, cut int64, holds bool) (first, last int64, err error) {
	tx, err := w.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()
	if holds {
		stmts := []string{
			`DELETE FROM capture WHERE ts > ?1`,
			`DELETE FROM event WHERE ts_hi > ?1`,
			`DELETE FROM logdir_metric WHERE ts > ?1`,
			`UPDATE replica_size SET ts = ?1 WHERE ts > ?1`,
			`DELETE FROM issue_iv WHERE opened_ms > ?1`,
			`UPDATE issue_iv SET closed_ms = NULL WHERE closed_ms > ?1`,
			`DELETE FROM meta WHERE key LIKE 'issues_gap:%' AND CAST(substr(key, 12) AS INTEGER) > ?1`,
			`UPDATE meta SET value = CAST(?1 AS TEXT) WHERE key LIKE 'issues_gap:%' AND CAST(value AS INTEGER) > ?1`,
		}
		for _, name := range intervalTables {
			stmts = append(stmts, `DELETE FROM `+name+` WHERE valid_from > ?1`, `UPDATE `+name+` SET valid_to = NULL WHERE valid_to > ?1`)
		}
		for _, s := range stmts {
			if _, err := tx.ExecContext(ctx, s, cut); err != nil {
				return 0, 0, fmt.Errorf("%s: %w", s, err)
			}
		}
	}
	var lo, hi, seen sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT MIN(ts), MAX(ts), MAX(CASE WHEN status <> 'failed' THEN ts END) FROM capture`).Scan(&lo, &hi, &seen); err != nil {
		return 0, 0, err
	}
	if !hi.Valid {
		return 0, 0, tx.Commit()
	}
	// The markers: the last capture, and the dates that no capture of this history could have set.
	if _, err := tx.ExecContext(ctx, `UPDATE meta SET value = CAST(MIN(CAST(value AS INTEGER), ?1) AS TEXT) WHERE key IN ('compacted')`, cut); err != nil {
		return 0, 0, err
	}
	if holds {
		if _, err := tx.ExecContext(ctx, `UPDATE meta SET value = CAST(? AS TEXT) WHERE key = 'last_ts'`, hi.Int64); err != nil {
			return 0, 0, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE meta SET value = CAST(MIN(CAST(value AS INTEGER), ?1) AS TEXT) WHERE key = 'last_seen_ts'`, cmpOr(seen, hi)); err != nil {
			return 0, 0, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE meta SET value = CAST(MIN(CAST(value AS INTEGER), ?1) AS TEXT) WHERE key = 'moves_at' AND value <> '0'`, hi.Int64); err != nil {
			return 0, 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	if holds {
		if err := cutBlocks(ctx, w, r, cut/1000); err != nil {
			return 0, 0, err
		}
	}
	return lo.Int64, hi.Int64, nil
}

func cmpOr(a, b sql.NullInt64) int64 {
	if a.Valid {
		return a.Int64
	}
	return b.Int64
}

// A slice of a series lasts a day at most (the store reads a day before a window, history: seriesLookback).
const maxSlice = 86400

// cutBlocks deletes the blocks that start after ts (seconds) and, in those that are still running at ts, makes
// the slots after it missing. The values of capture_at, which are the seconds of captures, stop at ts.
func cutBlocks(ctx context.Context, w, r *sql.DB, ts int64) error {
	dates, err := captureAtKeys(ctx, r)
	if err != nil {
		return err
	}
	var steps []int64
	rows, err := w.QueryContext(ctx, `WITH RECURSIVE s(step) AS (
		SELECT MIN(step) FROM series_block
		UNION ALL
		SELECT (SELECT MIN(step) FROM series_block WHERE step > s.step) FROM s WHERE s.step IS NOT NULL
	) SELECT step FROM s WHERE step IS NOT NULL`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var s int64
		if err := rows.Scan(&s); err != nil {
			rows.Close()
			return err
		}
		steps = append(steps, s)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	type change struct {
		step, start, kid, seg int64
		data                  []byte
	}
	var changed []change
	for _, step := range steps {
		rows, err := w.QueryContext(ctx, `SELECT start, kid, seg, data FROM series_block WHERE step = ? AND start > ? AND start <= ?`, step, ts-maxSlice, ts)
		if err != nil {
			return err
		}
		for rows.Next() {
			var c change
			c.step = step
			var data []byte
			if err := rows.Scan(&c.start, &c.kid, &c.seg, &data); err != nil {
				rows.Close()
				return err
			}
			b, err := series.Decode(data)
			if err != nil {
				rows.Close()
				return fmt.Errorf("block of step %d, start %d, series %d: %w", step, c.start, c.kid, err)
			}
			cutOne := false
			for i, v := range b.Vals {
				switch {
				case v == series.Missing:
				case b.Start+int64(i)*int64(b.Step) > ts:
					b.Vals[i], cutOne = series.Missing, true
				case dates[c.kid] && v > ts:
					b.Vals[i], cutOne = ts, true
				}
			}
			if cutOne {
				c.data = series.Encode(b.Start, b.Step, b.Vals)
				changed = append(changed, c)
			}
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
	}
	tx, err := w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, step := range steps {
		if _, err := tx.ExecContext(ctx, `DELETE FROM series_block WHERE step = ? AND start > ?`, step, ts); err != nil {
			return err
		}
	}
	for _, c := range changed {
		if _, err := tx.ExecContext(ctx, `UPDATE series_block SET data = ? WHERE step = ? AND start = ? AND kid = ? AND seg = ?`, c.data, c.step, c.start, c.kid, c.seg); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// cutMarks shifts and cuts what marks.db keeps of the dates. The marks of the ends are deleted: their dates are those
// of messages, in a blob, and the collector starts without marks, which it knows how to. The activity of the groups and of the objects
// is shifted and stops at the cut, the archived events too, and the instant of its write is the cut (GroupActive moves the dates by the time
// since that write).
func cutMarks(ctx context.Context, dir string, d, cut int64) error {
	db, err := store.OpenDB(filepath.Join(dir, "marks.db"), true)
	if err != nil {
		return err
	}
	tables := map[string]bool{}
	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		db.Close()
		return err
	}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			db.Close()
			return err
		}
		tables[n] = true
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		db.Close()
		return err
	}
	var stmts []string
	var args [][]any
	add := func(s string, a ...any) { stmts, args = append(stmts, s), append(args, a) }
	if tables["end_marks"] {
		add(`DELETE FROM end_marks`)
	}
	if tables["group_active"] {
		add(`UPDATE group_active SET at = MIN(at + ?, ?)`, d, cut)
	}
	if tables["group_active_saved"] {
		add(`INSERT INTO group_active_saved(id, at) VALUES (1, ?) ON CONFLICT (id) DO UPDATE SET at = excluded.at`, cut)
	}
	if tables["last_activity"] {
		add(`UPDATE last_activity SET at = MIN(at + ?, ?)`, d, cut)
	}
	if tables["newest_stamp"] {
		add(`UPDATE newest_stamp SET at = CASE WHEN at < 0 THEN at ELSE MIN(at + ?, ?) END, read_at = MIN(read_at + ?, ?)`, d, cut, d, cut)
	}
	if tables["event_archive"] {
		add(`UPDATE event_archive SET ts_lo = ts_lo + ?, ts_hi = ts_hi + ?`, d, d) // NULL stays NULL
		add(`DELETE FROM event_archive WHERE ts_hi > ?`, cut)
	}
	// The dated history of Connect and of the registry: the facts after the cut go, the states keep their dates up to it.
	if tables["schema_change"] {
		add(`DELETE FROM schema_change WHERE at_ms + ? > ? AND at_ms <> 0`, d, cut)
	}
	for _, t := range []string{"connector_state", "connect_read", "schema_change", "schema_subject_state", "schema_follow", "client_seen"} {
		if !tables[t] {
			continue
		}
		set, a := "", []any{}
		for i, c := range marksTables[t].dates {
			if i > 0 {
				set += ", "
			}
			set += c + " = CASE WHEN " + c + " = 0 THEN 0 ELSE MIN(" + c + " + ?, ?) END"
			a = append(a, d, cut)
		}
		if t == "connector_state" {
			set += ", trace_day = '', traces = 0"
		}
		add(`UPDATE `+t+` SET `+set, a...)
		if t == "client_seen" {
			add(`UPDATE client_seen SET last_ms = ? WHERE kind = 'saved'`, cut) // the instant of the write: the cut, as group_active_saved
		}
	}
	var errs []error
	for i, s := range stmts {
		if _, err := db.ExecContext(ctx, s, args[i]...); err != nil {
			errs = append(errs, fmt.Errorf("marks.db: %s: %w", s, err))
			break
		}
	}
	if len(errs) == 0 {
		_, err := db.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
		errs = append(errs, err)
	}
	return errors.Join(append(errs, db.Close())...)
}
