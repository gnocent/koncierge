package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// Kinds of an operation declared on a cluster.
const (
	OperationRollingRestart = "rolling_restart"
	OperationSystemPatches  = "system_patches"
	OperationVersionUpgrade = "version_upgrade"
)

// How an operation ended (Operation.EndedBy).
const (
	OperationEndedByPerson    = "person"
	OperationEndedByDeadline  = "deadline"
	OperationEndedByCancelled = "cancelled"
)

// States of a unit of an operation.
const (
	UnitPending    = "pending"
	UnitDown       = "down"
	UnitCatchingUp = "catching_up"
	UnitChecked    = "checked"
	UnitWorse      = "worse"
	UnitMarked     = "marked"
)

// Operation is a rolling restart, a patch of the systems or an upgrade that a person declared on a cluster: Koncierge follows
// it unit by unit and writes nothing to the cluster for it.
type Operation struct {
	ID       int64           `json:"id"`
	Cluster  string          `json:"cluster"`
	Kind     string          `json:"kind"`
	Scope    json.RawMessage `json:"scope"`
	Unit     string          `json:"unit"`
	Parallel int             `json:"parallel"`
	Start    int64           `json:"start"`
	End      int64           `json:"end"`
	Started  int64           `json:"started,omitempty"` // 0: programmed
	Ended    int64           `json:"ended,omitempty"`
	EndedBy  string          `json:"ended_by,omitempty"`
	Author   string          `json:"author"`
	Closer   string          `json:"closer,omitempty"`
	Note     string          `json:"note,omitempty"`
	Before   json.RawMessage `json:"before,omitempty"`
	Expected json.RawMessage `json:"expected,omitempty"`
	Report   json.RawMessage `json:"report,omitempty"`
	Around   json.RawMessage `json:"-"` // what happened near it, worked out after its end (operations.Around); never served as is
	Created  int64           `json:"created"`
}

// Active says that the operation started and did not end.
func (o Operation) Active() bool { return o.Started > 0 && o.Ended == 0 }

// Programmed says that the operation did not start yet and was not cancelled.
func (o Operation) Programmed() bool { return o.Started == 0 && o.Ended == 0 }

// OperationUnit is the follow-up of one unit (a broker, a machine or a rack) of an operation.
type OperationUnit struct {
	Operation int64           `json:"operation"`
	Unit      string          `json:"unit"`
	State     string          `json:"state"`
	Down      int64           `json:"down,omitempty"`
	Back      int64           `json:"back,omitempty"`
	Synced    int64           `json:"synced,omitempty"`
	Restarts  int             `json:"restarts,omitempty"`
	Deduced   bool            `json:"deduced,omitempty"`
	Overlap   bool            `json:"overlap,omitempty"`
	Early     bool            `json:"early,omitempty"`
	Checks    json.RawMessage `json:"checks,omitempty"`
	MarkedBy  string          `json:"marked_by,omitempty"`
	// MarkedAt is when it was marked done; absent when that date is unknown.
	MarkedAt int64 `json:"marked_at,omitempty"`
}

const operationColumns = `id, cluster, kind, scope, unit, parallel, start_ms, end_ms, started_ms, ended_ms, ended_by, author, closer, note, before, expected, report, around, created_ms`

type rowScanner interface{ Scan(...any) error }

func scanOperation(r rowScanner) (Operation, error) {
	var o Operation
	var scope, before, expected, report, around string
	err := r.Scan(&o.ID, &o.Cluster, &o.Kind, &scope, &o.Unit, &o.Parallel, &o.Start, &o.End, &o.Started, &o.Ended, &o.EndedBy,
		&o.Author, &o.Closer, &o.Note, &before, &expected, &report, &around, &o.Created)
	o.Scope = rawOrNil(scope)
	o.Before, o.Expected, o.Report, o.Around = rawOrNil(before), rawOrNil(expected), rawOrNil(report), rawOrNil(around)
	return o, err
}

func rawOrNil(s string) json.RawMessage {
	if s == "" {
		return nil
	}
	return json.RawMessage(s)
}

// OverlapError is the refusal of a declaration whose window meets that of an operation of the cluster.
type OverlapError struct{ With Operation }

func (e *OverlapError) Error() string {
	return "store: the window meets that of an operation of the cluster"
}

// AddOperation records a declared operation (scope, units) and gives its id. The units start as pending. The overlap with the
// operations of the cluster is judged in the same transaction as the insert (one operation at a time on a cluster): an
// *OverlapError says it is refused.
func (s *Store) AddOperation(ctx context.Context, o Operation, units []string) (int64, error) {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if with, over, err := overlapping(ctx, tx, o.Cluster, o.Start, o.End); err != nil {
		return 0, err
	} else if over {
		return 0, &OverlapError{With: with}
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO operation(cluster, kind, scope, unit, parallel, start_ms, end_ms, author, note, created_ms) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		o.Cluster, o.Kind, string(o.Scope), o.Unit, o.Parallel, o.Start, o.End, o.Author, o.Note, s.clock.Now().UnixMilli())
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	for _, u := range units {
		if _, err := tx.ExecContext(ctx, `INSERT INTO operation_unit(operation, unit, state) VALUES (?,?,?)`, id, u, UnitPending); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit()
}

// Operation gives an operation of a cluster, ErrNotFound when it is not there.
func (s *Store) Operation(ctx context.Context, cluster string, id int64) (Operation, error) {
	o, err := scanOperation(s.rdb.QueryRowContext(ctx, `SELECT `+operationColumns+` FROM operation WHERE cluster = ? AND id = ?`, cluster, id))
	if errors.Is(err, sql.ErrNoRows) {
		return o, ErrNotFound
	}
	return o, err
}

// Operations lists the operations of a cluster that meet the period [from, to) (the planned window, or what happened if it
// ended earlier; a cancelled one that never started counts by its planned window), the earliest first. to <= 0: no upper bound.
func (s *Store) Operations(ctx context.Context, cluster string, from, to int64) ([]Operation, error) {
	if to <= 0 {
		to = 1<<62 - 1
	}
	out := []Operation{}
	err := queryRows(ctx, s.rdb, `SELECT `+operationColumns+` FROM operation WHERE cluster = ? AND start_ms < ? AND
		(CASE WHEN ended_ms > 0 THEN ended_ms ELSE end_ms END) > ? ORDER BY start_ms, id`, []any{cluster, to, from}, func(r *sql.Rows) error {
		o, err := scanOperation(r)
		out = append(out, o)
		return err
	})
	return out, err
}

// OverlappingOperation gives the operation of the cluster whose window meets [from, to), if any: one at a time on a cluster.
// A cancelled operation, and an ended one by what really happened, do not count.
func (s *Store) OverlappingOperation(ctx context.Context, cluster string, from, to int64) (Operation, bool, error) {
	return overlapping(ctx, s.rdb, cluster, from, to)
}

type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func overlapping(ctx context.Context, q rowQuerier, cluster string, from, to int64) (Operation, bool, error) {
	o, err := scanOperation(q.QueryRowContext(ctx, `SELECT `+operationColumns+` FROM operation WHERE cluster = ? AND ended_by <> ? AND
		start_ms < ? AND (CASE WHEN ended_ms > 0 THEN ended_ms ELSE end_ms END) > ? ORDER BY start_ms LIMIT 1`,
		cluster, OperationEndedByCancelled, to, from))
	if errors.Is(err, sql.ErrNoRows) {
		return Operation{}, false, nil
	}
	return o, err == nil, err
}

// OperationUnits gives the units of an operation, in the order of their ids.
func (s *Store) OperationUnits(ctx context.Context, id int64) ([]OperationUnit, error) {
	out := []OperationUnit{}
	err := queryRows(ctx, s.rdb, `SELECT operation, unit, state, down_ms, back_ms, synced_ms, restarts, deduced, overlap, early, checks, marked_by, marked_at
		FROM operation_unit WHERE operation = ? ORDER BY unit`, []any{id}, func(r *sql.Rows) error {
		var u OperationUnit
		var checks string
		if err := r.Scan(&u.Operation, &u.Unit, &u.State, &u.Down, &u.Back, &u.Synced, &u.Restarts, &u.Deduced, &u.Overlap, &u.Early, &checks, &u.MarkedBy, &u.MarkedAt); err != nil {
			return err
		}
		u.Checks = rawOrNil(checks)
		out = append(out, u)
		return nil
	})
	return out, err
}

// SetUnit writes the follow-up of one unit (the whole row, but its operation and unit).
func (s *Store) SetUnit(ctx context.Context, u OperationUnit) error {
	res, err := s.Meta.ExecContext(ctx, `UPDATE operation_unit SET state = ?, down_ms = ?, back_ms = ?, synced_ms = ?, restarts = ?, deduced = ?, overlap = ?, early = ?, checks = ?, marked_by = ?, marked_at = ?
		WHERE operation = ? AND unit = ?`, u.State, u.Down, u.Back, u.Synced, u.Restarts, u.Deduced, u.Overlap, u.Early, string(u.Checks), u.MarkedBy, u.MarkedAt, u.Operation, u.Unit)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

// StartOperation marks a programmed operation as active at the given time and keeps the state of the cluster before it. It is
// idempotent: an operation that already started keeps its start and its state of before. It gives whether this call started it.
func (s *Store) StartOperation(ctx context.Context, id, at int64, before json.RawMessage) (bool, error) {
	res, err := s.Meta.ExecContext(ctx, `UPDATE operation SET started_ms = ?, before = ? WHERE id = ? AND started_ms = 0 AND ended_ms = 0`, at, string(before), id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// SetExpected keeps the alerts the operation expected (JSON), for its report.
func (s *Store) SetExpected(ctx context.Context, id int64, expected json.RawMessage) error {
	_, err := s.Meta.ExecContext(ctx, `UPDATE operation SET expected = ? WHERE id = ?`, string(expected), id)
	return err
}

// EndOperation ends an operation, by a person (closer), by its deadline or by cancellation, and freezes its report. It is
// idempotent: an operation already ended is left as it was, and the call gives false. A cancellation only concerns an operation
// that did not start.
func (s *Store) EndOperation(ctx context.Context, id, at int64, by, closer string, report json.RawMessage) (bool, error) {
	q := `UPDATE operation SET ended_ms = ?, ended_by = ?, closer = ?, report = ? WHERE id = ? AND ended_ms = 0`
	if by == OperationEndedByCancelled {
		q += ` AND started_ms = 0`
	}
	res, err := s.Meta.ExecContext(ctx, q, at, by, closer, string(report), id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// LiveOperations lists the operations of a cluster that did not end (programmed or active), the earliest first.
func (s *Store) LiveOperations(ctx context.Context, cluster string) ([]Operation, error) {
	out := []Operation{}
	err := queryRows(ctx, s.rdb, `SELECT `+operationColumns+` FROM operation WHERE cluster = ? AND ended_ms = 0 ORDER BY start_ms, id`, []any{cluster}, func(r *sql.Rows) error {
		o, err := scanOperation(r)
		out = append(out, o)
		return err
	})
	return out, err
}

// SetBefore keeps the state at the start of an operation that started without a capture to read it from; it does nothing when
// one is already kept.
func (s *Store) SetBefore(ctx context.Context, id int64, before json.RawMessage) error {
	_, err := s.Meta.ExecContext(ctx, `UPDATE operation SET before = ? WHERE id = ? AND before = ''`, string(before), id)
	return err
}

// SetAround keeps what happened near an operation once it is worked out; it does nothing when one is already kept.
func (s *Store) SetAround(ctx context.Context, id int64, around json.RawMessage) error {
	_, err := s.Meta.ExecContext(ctx, `UPDATE operation SET around = ? WHERE id = ? AND around = ''`, string(around), id)
	return err
}

// OperationsWithoutAround lists, over all clusters, the operations that started, ended at or after endedSince and have no
// "around" yet, the earliest end first. One that never started (programmed, or cancelled) is not listed.
func (s *Store) OperationsWithoutAround(ctx context.Context, endedSince int64) ([]Operation, error) {
	out := []Operation{}
	err := queryRows(ctx, s.rdb, `SELECT `+operationColumns+` FROM operation WHERE started_ms > 0 AND ended_ms >= ? AND ended_ms > 0 AND around = '' ORDER BY ended_ms, id`,
		[]any{endedSince}, func(r *sql.Rows) error {
			o, err := scanOperation(r)
			out = append(out, o)
			return err
		})
	return out, err
}
