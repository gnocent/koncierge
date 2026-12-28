package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// States of a job of moves.
const (
	MoveRunning    = "running"
	MovePaused     = "paused"
	MoveCancelling = "cancelling"
	MoveFinishing  = "finishing" // nothing left to move, the throttle comes off
	MoveDone       = "done"
	MoveCancelled  = "cancelled"
)

// States of a partition of a job.
const (
	ItemPending   = "pending"
	ItemMoving    = "moving"
	ItemDone      = "done"
	ItemFailed    = "failed"
	ItemCancelled = "cancelled"
)

// MoveJob is a set of partitions moved in lots.
type MoveJob struct {
	ID      int64  `json:"id"`
	Cluster string `json:"cluster"`
	Kind    string `json:"kind"`
	Target  string `json:"target"`
	Actor   string `json:"actor"`
	State   string `json:"state"`
	Reason  string `json:"reason,omitempty"`
	Rate    int64  `json:"rate"`
	// PerBroker is how many moves a broker takes at once, in each direction (5 by default).
	PerBroker int `json:"per_broker"`
	// PauseDetail is what caused the pause in force, as JSON; nil when the reason says it all.
	PauseDetail json.RawMessage `json:"pause_detail,omitempty"`

	Brokers []int32  `json:"brokers"`
	LowISR  []string `json:"-"` // the partitions under their minimum, accepted
	Created int64    `json:"created"`
	Updated int64    `json:"updated"`
	Ended   int64    `json:"ended,omitempty"`
	// Request is what a rebalance asked (scope, criteria, ceilings, avoided brokers, throttle), as JSON, to prepare the next plan
	// and to measure the end against; nil for the other kinds.
	Request json.RawMessage `json:"request,omitempty"`
	// Partial says that the plan stopped at the ceiling of partitions of a plan: more is left to do.
	Partial bool `json:"partial,omitempty"`
	// EstimateLow and EstimateHigh are the duration the preview estimated, in seconds (0: none said).
	EstimateLow  int64 `json:"estimate_low_s,omitempty"`
	EstimateHigh int64 `json:"estimate_high_s,omitempty"`
	// Counts holds the partitions by state, Bytes the bytes to copy by state.
	Counts map[string]int `json:"counts"`
	// Elections holds the elections alone (the order kept, only the lead given) by state, apart: Counts holds, of them, the failed
	// ones only (a partition the job could not do), so that done + failed of Counts is not a share of the work; read the shares
	// here (done and failed over the sum).
	Elections map[string]int   `json:"elections,omitempty"`
	Bytes     map[string]int64 `json:"bytes"`
}

// Active says that a job still has something to do.
func (j MoveJob) Active() bool { return j.State != MoveDone && j.State != MoveCancelled }

// How far a job went with a partition (MoveItem.Reached). Each is written before
// the request it stands for, so that a request that dies half way is counted as
// made: it is a "perhaps".
const (
	ReachNone      = 0 // the job did nothing about it
	ReachThrottled = 1 // the throttle of its topic was written
	ReachSent      = 2 // its move was sent to Kafka
)

// MoveItem is one partition of a job.
type MoveItem struct {
	Topic     string  `json:"topic"`
	Partition int32   `json:"partition"`
	Before    []int32 `json:"before"`
	After     []int32 `json:"after"`
	Bytes     int64   `json:"bytes"`
	State     string  `json:"state"`
	Error     string  `json:"error,omitempty"`
	// Reached is the job's own: what it undoes at its end depends on it.
	Reached int `json:"-"`
}

// Election says that the item moves nothing: the order before and after is the same, only the leader is to be given to the first
// replica (a demotion whose first replica is already elsewhere). It is never sent as a reassignment, and it is no move for the
// views and the counts.
func (it MoveItem) Election() bool { return len(it.Before) > 0 && slices.Equal(it.Before, it.After) }

// ErrJobRunning refuses a second job on a cluster.
var ErrJobRunning = errors.New("a job of moves is already running on this cluster")

// CreateMoveJob records a job and its partitions, all pending; a cluster has
// one job at a time.
func (s *Store) CreateMoveJob(ctx context.Context, j MoveJob, items []MoveItem) (int64, error) {
	brokers, err := json.Marshal(j.Brokers)
	if err != nil {
		return 0, err
	}
	low, err := json.Marshal(j.LowISR)
	if err != nil {
		return 0, err
	}
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var busy int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM move_job WHERE cluster = ? AND state NOT IN (?,?)`, j.Cluster, MoveDone, MoveCancelled).Scan(&busy); err != nil {
		return 0, err
	}
	if busy > 0 {
		return 0, ErrJobRunning
	}
	now := s.clock.Now().UnixMilli()
	r, err := tx.ExecContext(ctx, `INSERT INTO move_job(cluster, kind, target, actor, state, rate, brokers, low_isr, created, updated, request, partial, estimate_low_s, estimate_high_s) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		j.Cluster, j.Kind, j.Target, j.Actor, MoveRunning, j.Rate, string(brokers), string(low), now, now, string(j.Request), j.Partial, j.EstimateLow, j.EstimateHigh)
	if err != nil {
		return 0, err
	}
	id, err := r.LastInsertId()
	if err != nil {
		return 0, err
	}
	insert, err := tx.PrepareContext(ctx, `INSERT INTO move_item(job, topic, partition, before, after, bytes, state) VALUES (?,?,?,?,?,?,?)`)
	if err != nil {
		return 0, err
	}
	defer insert.Close()
	for _, it := range items {
		before, _ := json.Marshal(it.Before)
		after, _ := json.Marshal(it.After)
		if _, err := insert.ExecContext(ctx, id, it.Topic, it.Partition, string(before), string(after), it.Bytes, ItemPending); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit()
}

const moveColumns = `id, cluster, kind, target, actor, state, reason, rate, brokers, low_isr, created, updated, ended, request, partial, estimate_low_s, estimate_high_s, per_broker, pause_detail`

func scanMoveJob(row interface{ Scan(...any) error }) (MoveJob, error) {
	var j MoveJob
	var brokers, low, request, detail string
	if err := row.Scan(&j.ID, &j.Cluster, &j.Kind, &j.Target, &j.Actor, &j.State, &j.Reason, &j.Rate, &brokers, &low, &j.Created, &j.Updated, &j.Ended, &request, &j.Partial, &j.EstimateLow, &j.EstimateHigh, &j.PerBroker, &detail); err != nil {
		return j, err
	}
	if detail != "" {
		j.PauseDetail = json.RawMessage(detail)
	}
	if request != "" {
		j.Request = json.RawMessage(request)
	}
	return j, errors.Join(json.Unmarshal([]byte(brokers), &j.Brokers), json.Unmarshal([]byte(low), &j.LowISR))
}

// counted fills the counts of a job.
func (s *Store) counted(ctx context.Context, j *MoveJob) error {
	return s.countedWhere(ctx, j, "")
}

// CountMoveJobOfBroker replaces the counts of a job by those of the partitions which have the broker before or after.
func (s *Store) CountMoveJobOfBroker(ctx context.Context, j *MoveJob, broker int32) error {
	j.Elections = nil
	return s.countedWhere(ctx, j, ofBroker, broker, broker)
}

func (s *Store) countedWhere(ctx context.Context, j *MoveJob, where string, more ...any) error {
	args := append([]any{j.ID}, more...)
	rows, err := s.rdb.QueryContext(ctx, `SELECT state, count(*), sum(bytes) FROM move_item WHERE job = ? AND (before <> after OR state = 'failed')`+where+` GROUP BY state`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	j.Counts, j.Bytes = map[string]int{}, map[string]int64{}
	for rows.Next() {
		var state string
		var n int
		var bytes int64
		if err := rows.Scan(&state, &n, &bytes); err != nil {
			return err
		}
		j.Counts[state], j.Bytes[state] = n, bytes
	}
	if err := rows.Err(); err != nil {
		return err
	}
	// The elections alone, done or failed, apart.
	er, err := s.rdb.QueryContext(ctx, `SELECT state, count(*) FROM move_item WHERE job = ? AND before = after`+where+` GROUP BY state`, args...)
	if err != nil {
		return err
	}
	defer er.Close()
	for er.Next() {
		var state string
		var n int
		if err := er.Scan(&state, &n); err != nil {
			return err
		}
		if j.Elections == nil {
			j.Elections = map[string]int{}
		}
		j.Elections[state] = n
	}
	return er.Err()
}

// MoveJobs lists the jobs of a cluster, the latest first.
func (s *Store) MoveJobs(ctx context.Context, cluster string, limit int) ([]MoveJob, error) {
	rows, err := s.rdb.QueryContext(ctx, `SELECT `+moveColumns+` FROM move_job WHERE cluster = ? ORDER BY id DESC LIMIT ?`, cluster, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MoveJob{}
	for rows.Next() {
		j, err := scanMoveJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if err := s.counted(ctx, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// MoveJobsOfKind lists the jobs of one kind of a cluster, the latest first: those created since a date, and those still active
// whatever their date. The kind and the date are asked of the database, not of the latest jobs of every kind.
func (s *Store) MoveJobsOfKind(ctx context.Context, cluster, kind string, since int64, limit int) ([]MoveJob, error) {
	rows, err := s.rdb.QueryContext(ctx, `SELECT `+moveColumns+` FROM move_job WHERE cluster = ? AND kind = ? AND (created >= ? OR state NOT IN (?,?)) ORDER BY id DESC LIMIT ?`, cluster, kind, since, MoveDone, MoveCancelled, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MoveJob{}
	for rows.Next() {
		j, err := scanMoveJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if err := s.counted(ctx, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// MoveJobByID gives a job of a cluster.
func (s *Store) MoveJobByID(ctx context.Context, cluster string, id int64) (MoveJob, error) {
	j, err := scanMoveJob(s.rdb.QueryRowContext(ctx, `SELECT `+moveColumns+` FROM move_job WHERE cluster = ? AND id = ?`, cluster, id))
	if errors.Is(err, sql.ErrNoRows) {
		return j, ErrNotFound
	}
	if err != nil {
		return j, err
	}
	return j, s.counted(ctx, &j)
}

// MoveJobAfter says whether the cluster has a job started after the one given.
func (s *Store) MoveJobAfter(ctx context.Context, cluster string, id int64) (bool, error) {
	var one int
	err := s.rdb.QueryRowContext(ctx, `SELECT 1 FROM move_job WHERE cluster = ? AND id > ? LIMIT 1`, cluster, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// ActiveMoveJob gives the job a cluster is running, if any.
func (s *Store) ActiveMoveJob(ctx context.Context, cluster string) (*MoveJob, error) {
	j, err := scanMoveJob(s.rdb.QueryRowContext(ctx, `SELECT `+moveColumns+` FROM move_job WHERE cluster = ? AND state NOT IN (?,?) ORDER BY id DESC LIMIT 1`, cluster, MoveDone, MoveCancelled))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &j, s.counted(ctx, &j)
}

// MoveItems lists the partitions of a job, of one state when given, the elections alone (see Election) included: it is what
// the runner follows.
func (s *Store) MoveItems(ctx context.Context, job int64, state string, limit, offset int) ([]MoveItem, error) {
	return s.moveItems(ctx, job, state, "", nil, limit, offset, true)
}

// MoveItemsFailing is MoveItems that keeps the partitions of one error (empty: all), without the elections alone: the moves
// that the views show.
func (s *Store) MoveItemsFailing(ctx context.Context, job int64, state, failure string, limit, offset int) ([]MoveItem, error) {
	return s.moveItems(ctx, job, state, failure, nil, limit, offset, false)
}

// MoveItemsOfBroker is MoveItemsFailing that keeps the partitions which have the broker before or after.
func (s *Store) MoveItemsOfBroker(ctx context.Context, job int64, state, failure string, broker int32, limit, offset int) ([]MoveItem, error) {
	return s.moveItems(ctx, job, state, failure, &broker, limit, offset, false)
}

const ofBroker = ` AND (EXISTS (SELECT 1 FROM json_each(before) WHERE value = ?) OR EXISTS (SELECT 1 FROM json_each(after) WHERE value = ?))`

func (s *Store) moveItems(ctx context.Context, job int64, state, failure string, broker *int32, limit, offset int, elections bool) ([]MoveItem, error) {
	q := `SELECT topic, partition, before, after, bytes, state, error, reached FROM move_item WHERE job = ?`
	if !elections {
		// An election alone that failed is shown (and counted): it is a partition the job could not do.
		q += ` AND (before <> after OR state = 'failed')`
	}
	args := []any{job}
	if state != "" {
		q += ` AND state = ?`
		args = append(args, state)
	}
	if failure != "" {
		q += ` AND error = ?`
		args = append(args, failure)
	}
	if broker != nil {
		q += ofBroker
		args = append(args, *broker, *broker)
	}
	rows, err := s.rdb.QueryContext(ctx, q+` ORDER BY topic, partition LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MoveItem{}
	for rows.Next() {
		var it MoveItem
		var before, after string
		if err := rows.Scan(&it.Topic, &it.Partition, &before, &after, &it.Bytes, &it.State, &it.Error, &it.Reached); err != nil {
			return nil, err
		}
		if err := errors.Join(json.Unmarshal([]byte(before), &it.Before), json.Unmarshal([]byte(after), &it.After)); err != nil {
			return nil, fmt.Errorf("job %d: %w", job, err)
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// SetMoveItems moves partitions of a job to a state; every one with an error
// gets its own line.
func (s *Store) SetMoveItems(ctx context.Context, job int64, items []MoveItem, state string) error {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	st, err := tx.PrepareContext(ctx, `UPDATE move_item SET state = ?, error = ? WHERE job = ? AND topic = ? AND partition = ?`)
	if err != nil {
		return err
	}
	defer st.Close()
	for _, it := range items {
		if _, err := st.ExecContext(ctx, state, it.Error, job, it.Topic, it.Partition); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// MarkMoveItems records how far a job went with some of its partitions (Reach...).
func (s *Store) MarkMoveItems(ctx context.Context, job int64, items []MoveItem, reached int) error {
	if len(items) == 0 {
		return nil
	}
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	st, err := tx.PrepareContext(ctx, `UPDATE move_item SET reached = ? WHERE job = ? AND topic = ? AND partition = ?`)
	if err != nil {
		return err
	}
	defer st.Close()
	for _, it := range items {
		if _, err := st.ExecContext(ctx, reached, job, it.Topic, it.Partition); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SetMoveState changes the state of a job, and what it says about it. An end
// state dates its end.
func (s *Store) SetMoveState(ctx context.Context, job int64, state, reason string) error {
	return s.SetMovePause(ctx, job, state, reason, nil)
}

// SetMovePause is SetMoveState with what caused the pause (nil: the reason says it all). A change of state or reason
// without detail erases the detail of before.
func (s *Store) SetMovePause(ctx context.Context, job int64, state, reason string, detail json.RawMessage) error {
	now := s.clock.Now().UnixMilli()
	ended := int64(0)
	if slices.Contains([]string{MoveDone, MoveCancelled}, state) {
		ended = now
	}
	_, err := s.Meta.ExecContext(ctx, `UPDATE move_job SET state = ?, reason = ?, pause_detail = ?, updated = ?, ended = ? WHERE id = ?`, state, reason, string(detail), now, ended, job)
	return err
}

// SetMoveRate changes the throttle of a job.
func (s *Store) SetMoveRate(ctx context.Context, job, rate int64) error {
	_, err := s.Meta.ExecContext(ctx, `UPDATE move_job SET rate = ?, updated = ? WHERE id = ?`, rate, s.clock.Now().UnixMilli(), job)
	return err
}

// SetMovePerBroker changes how many moves a broker takes at once.
func (s *Store) SetMovePerBroker(ctx context.Context, job int64, per int) error {
	_, err := s.Meta.ExecContext(ctx, `UPDATE move_job SET per_broker = ?, updated = ? WHERE id = ?`, per, s.clock.Now().UnixMilli(), job)
	return err
}

// SetMoveHealth records what a job takes as normal: on resuming, the operator
// accepts the cluster as it stands.
func (s *Store) SetMoveHealth(ctx context.Context, job int64, brokers []int32, lowISR []string) error {
	b, err := json.Marshal(brokers)
	if err != nil {
		return err
	}
	low, err := json.Marshal(lowISR)
	if err != nil {
		return err
	}
	_, err = s.Meta.ExecContext(ctx, `UPDATE move_job SET brokers = ?, low_isr = ? WHERE id = ?`, string(b), string(low), job)
	return err
}
