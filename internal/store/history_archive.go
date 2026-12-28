package store

import (
	"context"
	"database/sql"
	"strings"
)

// The journal outlives the weeks. A week file is deleted when it is older than retention.topology (15 days by default),
// and takes its events with it: but a topic created, a broker that left, an ACL added are worth being read for
// retention.events (180 days by default). Before a week is deleted, its events other than those told per partition are
// copied to the table event_archive of marks.db (which no week deletes), and the journal reads that table past its
// oldest week (SearchEvents, EventGroups). What the weeks hold per partition stays 15 days: it is by far the most of
// them, and the state to which it points (the topology at a date) is gone with the week.
//
// A copy is made to be played again: the key is (week, id), the insertion ignores what is there, and the week is
// deleted only after the copy was committed and marks.db checkpointed. A stop between the two leaves the events in
// both places, and the reads leave out the archive of a week that still exists.

// perPartitionEvents are the types told for one partition: they are not copied.
var perPartitionEvents = []string{EvLeaderChanged, EvISRShrunk, EvISRExpanded, EvPartitionOffline, EvPartitionOnline,
	EvReplicasChanged, EvReassignStarted, EvReassignFinished}

// keepsEvents says whether the journal is kept longer than the weeks.
func (h *History) keepsEvents() bool { return h.ret.EventsKept() > h.ret.Topology }

// archiveWeek copies the events of a week that goes to the archive, and flushes it to the disk: only then may the week be
// deleted. The week is the file as it is: nothing writes to it any more.
func (h *History) archiveWeek(ctx context.Context, wk Week) error {
	d, err := h.week(ctx, wk, false)
	if err != nil || d == nil {
		return err
	}
	tx, err := h.marks.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // no effect after the commit
	ins, err := tx.PrepareContext(ctx, `INSERT OR IGNORE INTO event_archive(week, id, ts_lo, ts_hi, type, severity, subject, details_json) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer ins.Close()
	skip := `'` + strings.Join(perPartitionEvents, `','`) + `'`
	err = queryRows(ctx, d.r, `SELECT id, ts_lo, ts_hi, type, severity, subject, details_json FROM event WHERE type NOT IN (`+skip+`)`, nil, func(r *sql.Rows) error {
		var id, tsHi int64
		var tsLo sql.NullInt64
		var typ, sev, subject string
		var details sql.NullString
		if err := r.Scan(&id, &tsLo, &tsHi, &typ, &sev, &subject, &details); err != nil {
			return err
		}
		_, err := ins.ExecContext(ctx, wk.Key, id, tsLo, tsHi, typ, sev, subject, details)
		return err
	})
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	// The point of control: the copy is on the disk, in the file of marks.db, before the week goes.
	_, err = h.marks.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
	return err
}

// purgeArchive deletes the events of the archive older than retention.events, at date now (ms).
func (h *History) purgeArchive(ctx context.Context, now int64) error {
	if _, err := h.marks.ExecContext(ctx, `DELETE FROM event_archive WHERE ts_hi < ?`, now-h.ret.EventsKept().Milliseconds()); err != nil {
		return err
	}
	return ReclaimPages(ctx, h.marks)
}

// archiveBefore is what the journal reads from the archive: the events of the weeks that are no longer files. It gives
// the condition that leaves out the weeks that still are (a copy made, the deletion not yet), and its arguments.
func (h *History) archiveBefore() (string, []any) {
	weeks := h.weekList()
	if len(weeks) == 0 {
		return "", nil
	}
	var q strings.Builder
	var args []any
	q.WriteString(` AND week NOT IN (?`)
	q.WriteString(strings.Repeat(",?", len(weeks)-1))
	q.WriteString(`)`)
	for _, wk := range weeks {
		args = append(args, wk.Key)
	}
	return q.String(), args
}

// JournalSince is the date (ms) of the oldest thing the journal holds, in the archive or in a week: 0 when it holds nothing.
func (h *History) JournalSince(ctx context.Context) (int64, error) {
	var archived sql.NullInt64
	if err := h.marks.QueryRowContext(ctx, `SELECT MIN(ts_hi) FROM event_archive`).Scan(&archived); err != nil {
		return 0, err
	}
	first, err := h.FirstCapture(ctx)
	if err != nil || !archived.Valid {
		return first, err
	}
	if first == 0 {
		return archived.Int64, nil
	}
	return min(first, archived.Int64), nil
}

// eventSource is a place the journal is read from: a week file, or the archive.
type eventSource struct {
	db    *sql.DB
	table string
	cond  string // follows an AND, with its arguments
	args  []any
	week  string // the key of the week, or ArchiveWeek
}

// eventSources gives where the events of [from, to] are, the newest first: the weeks that hold them, newest to oldest,
// then the archive, which holds what the weeks that are gone had (all of them older than the oldest week that is
// left, the one of a copy not yet followed by its deletion being left to the file).
func (h *History) eventSources(ctx context.Context, from, to int64) ([]eventSource, error) {
	weeks, err := h.weeksBetween(ctx, from, to)
	if err != nil {
		return nil, err
	}
	out := make([]eventSource, 0, len(weeks)+1)
	for i := len(weeks) - 1; i >= 0; i-- {
		out = append(out, eventSource{db: weeks[i].r, table: "event", week: weeks[i].Key})
	}
	cond, args := h.archiveBefore()
	return append(out, eventSource{db: h.marks, table: "event_archive", cond: cond, args: args, week: ArchiveWeek}), nil
}
