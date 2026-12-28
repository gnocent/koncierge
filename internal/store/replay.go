package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

// States of a replay.
const (
	ReplayRunning   = "running"
	ReplayPaused    = "paused"
	ReplayDone      = "done"
	ReplayCancelled = "cancelled"
)

// ErrReplayRunning refuses a second replay on a cluster.
var ErrReplayRunning = errors.New("a replay is already running on this cluster")

// ReplaySpec is what a replay does to each message, fixed when it starts.
type ReplaySpec struct {
	// Key and Value are the filters of the plan, in lower case: a message goes
	// through when the text of its key and of its value hold them.
	Key   string `json:"key,omitempty"`
	Value string `json:"value,omitempty"`
	// Keep says that a message goes to the partition it came from, the target
	// having as many partitions as the source; otherwise its key decides.
	Keep bool `json:"keep_partitions"`
	// Masked says that the filters are judged on the masked key and value, because the
	// account that started the job does not read the masked fields in the clear and the
	// topic has rules: the runner applies the rules of the configuration it runs with. What
	// is copied stays what Kafka holds.
	Masked bool `json:"masked,omitempty"`
	// Limit is the most messages the job may produce (actions.guardrails.max_replay_messages
	// when it started): the plan counted below it, and the job checks it again on what it
	// writes. 0 (jobs of an earlier version) checks nothing.
	Limit int `json:"limit,omitempty"`
	// Rate is the most messages per second the job produces (0: no brake, as the jobs of an
	// earlier version): the runner waits between lots so that the average does not pass it.
	Rate int `json:"rate,omitempty"`
	// Since and Until (Unix ms) are the bounds of the range that were given as dates.
	Since int64 `json:"since,omitempty"`
	Until int64 `json:"until,omitempty"`
}

// ReplayJob is a range of messages of a topic produced again on a topic.
type ReplayJob struct {
	ID      int64  `json:"id"`
	Cluster string `json:"cluster"`
	Actor   string `json:"actor"`
	Source  string `json:"source"`
	Target  string `json:"target"`
	// TargetCluster is the cluster that the target topic is on, when it is not Cluster, the one the
	// source is on (and which the job is listed under); empty: the same cluster.
	TargetCluster string     `json:"target_cluster,omitempty"`
	Spec          ReplaySpec `json:"spec"`
	State         string     `json:"state"`
	// Reason says why it is in pause, or the last error.
	Reason  string `json:"reason,omitempty"`
	Created int64  `json:"created"`
	Updated int64  `json:"updated"`
	Ended   int64  `json:"ended,omitempty"`
	// The partitions to replay and those finished; the messages and the bytes
	// that the plan counted, and those produced and acknowledged.
	Partitions     int   `json:"partitions"`
	PartitionsDone int   `json:"partitions_done"`
	Messages       int64 `json:"messages"`
	Bytes          int64 `json:"bytes"`
	DoneMessages   int64 `json:"done_messages"`
	DoneBytes      int64 `json:"done_bytes"`
	// Lost adds up what the retention of the topic took while the job waited: offsets of
	// the source below the start of its log, which were not replayed.
	Lost int64 `json:"lost"`
	// Filtered says that the key or the value filters, which is told to who may not read the filters themselves.
	Filtered bool `json:"filtered"`
	// LeftMessages counts what the partitions still to finish have not produced: one that is finished may not reach its
	// count, the retention having taken offsets.
	LeftMessages int64 `json:"left_messages"`
	// KeptUntil is until when (Unix ms) the retention keeps the messages still to replay, -1 with no limit; 0 when
	// not known. Not stored: said from the last reading of the cluster.
	KeptUntil int64 `json:"kept_until,omitempty"`
	// RateNow (messages per second) and EndsAt (Unix ms) are not kept: the API gives them for a job that runs, when
	// its speed is known.
	RateNow float64 `json:"rate_now,omitempty"`
	EndsAt  int64   `json:"ends_at,omitempty"`
}

// Active says that a replay still has something to do.
func (j ReplayJob) Active() bool { return j.State == ReplayRunning || j.State == ReplayPaused }

// ReplayItem is one partition of the source in a replay: the range it reads, up
// to Until, which the plan fixed, and how far Kafka acknowledged it.
type ReplayItem struct {
	Partition int32 `json:"partition"`
	From      int64 `json:"from"`
	Until     int64 `json:"until"`
	// Next is the first offset of the source not yet acknowledged: the replay
	// reads from it, and a lot is produced twice at worst.
	Next         int64 `json:"next"`
	Messages     int64 `json:"messages"`
	Bytes        int64 `json:"bytes"`
	DoneMessages int64 `json:"done_messages"`
	DoneBytes    int64 `json:"done_bytes"`
	// Lost is how many offsets of the range the retention of the topic took before the
	// job read them: the position was below the start of the log.
	Lost int64 `json:"lost,omitempty"`
}

// Finished says that the whole range was read.
func (it ReplayItem) Finished() bool { return it.Next >= it.Until }

// CreateReplayJob records a replay and its partitions; a cluster has one at a
// time, running or in pause.
func (s *Store) CreateReplayJob(ctx context.Context, j ReplayJob, items []ReplayItem) (int64, error) {
	spec, err := json.Marshal(j.Spec)
	if err != nil {
		return 0, err
	}
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var busy int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM replay_job WHERE cluster = ? AND state IN (?,?)`, j.Cluster, ReplayRunning, ReplayPaused).Scan(&busy); err != nil {
		return 0, err
	}
	if busy > 0 {
		return 0, ErrReplayRunning
	}
	now := s.clock.Now().UnixMilli()
	r, err := tx.ExecContext(ctx, `INSERT INTO replay_job(cluster, actor, source, target, target_cluster, spec, state, created, updated) VALUES (?,?,?,?,?,?,?,?,?)`,
		j.Cluster, j.Actor, j.Source, j.Target, j.TargetCluster, string(spec), ReplayRunning, now, now)
	if err != nil {
		return 0, err
	}
	id, err := r.LastInsertId()
	if err != nil {
		return 0, err
	}
	insert, err := tx.PrepareContext(ctx, `INSERT INTO replay_item(job, partition, from_offset, until_offset, next_offset, messages, bytes) VALUES (?,?,?,?,?,?,?)`)
	if err != nil {
		return 0, err
	}
	defer insert.Close()
	for _, it := range items {
		if _, err := insert.ExecContext(ctx, id, it.Partition, it.From, it.Until, it.From, it.Messages, it.Bytes); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit()
}

const replayColumns = `id, cluster, actor, source, target, target_cluster, spec, state, reason, created, updated, ended`

func scanReplayJob(row interface{ Scan(...any) error }) (ReplayJob, error) {
	var j ReplayJob
	var spec string
	if err := row.Scan(&j.ID, &j.Cluster, &j.Actor, &j.Source, &j.Target, &j.TargetCluster, &spec, &j.State, &j.Reason, &j.Created, &j.Updated, &j.Ended); err != nil {
		return j, err
	}
	err := json.Unmarshal([]byte(spec), &j.Spec)
	j.Filtered = j.Spec.Key != "" || j.Spec.Value != ""
	return j, err
}

// replayTotals fills what a job has done, from its partitions.
func (s *Store) replayTotals(ctx context.Context, j *ReplayJob) error {
	return s.rdb.QueryRowContext(ctx, `SELECT count(*), coalesce(sum(next_offset >= until_offset), 0), coalesce(sum(messages), 0), coalesce(sum(bytes), 0),
		coalesce(sum(done_messages), 0), coalesce(sum(done_bytes), 0), coalesce(sum(lost), 0),
		coalesce(sum(CASE WHEN next_offset < until_offset THEN max(messages - done_messages, 0) ELSE 0 END), 0) FROM replay_item WHERE job = ?`, j.ID).
		Scan(&j.Partitions, &j.PartitionsDone, &j.Messages, &j.Bytes, &j.DoneMessages, &j.DoneBytes, &j.Lost, &j.LeftMessages)
}

// ReplayJobs lists the replays of a cluster, the latest first.
func (s *Store) ReplayJobs(ctx context.Context, cluster string, limit int) ([]ReplayJob, error) {
	rows, err := s.rdb.QueryContext(ctx, `SELECT `+replayColumns+` FROM replay_job WHERE cluster = ? ORDER BY id DESC LIMIT ?`, cluster, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ReplayJob{}
	for rows.Next() {
		j, err := scanReplayJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if err := s.replayTotals(ctx, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ReplayJobByID gives a replay of a cluster.
func (s *Store) ReplayJobByID(ctx context.Context, cluster string, id int64) (ReplayJob, error) {
	j, err := scanReplayJob(s.rdb.QueryRowContext(ctx, `SELECT `+replayColumns+` FROM replay_job WHERE cluster = ? AND id = ?`, cluster, id))
	if errors.Is(err, sql.ErrNoRows) {
		return j, ErrNotFound
	}
	if err != nil {
		return j, err
	}
	return j, s.replayTotals(ctx, &j)
}

// ActiveReplayJob gives the replay a cluster is running or holds in pause, if any.
func (s *Store) ActiveReplayJob(ctx context.Context, cluster string) (*ReplayJob, error) {
	j, err := scanReplayJob(s.rdb.QueryRowContext(ctx, `SELECT `+replayColumns+` FROM replay_job WHERE cluster = ? AND state IN (?,?) ORDER BY id DESC LIMIT 1`, cluster, ReplayRunning, ReplayPaused))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &j, s.replayTotals(ctx, &j)
}

// ReplaysHolding lists the replays, running or in pause, that read from a cluster or write to it: without
// their totals.
func (s *Store) ReplaysHolding(ctx context.Context, cluster string) ([]ReplayJob, error) {
	out := []ReplayJob{}
	err := queryRows(ctx, s.rdb, `SELECT `+replayColumns+` FROM replay_job WHERE (cluster = ? OR target_cluster = ?) AND state IN (?,?) ORDER BY id`,
		[]any{cluster, cluster, ReplayRunning, ReplayPaused}, func(r *sql.Rows) error {
			j, err := scanReplayJob(r)
			out = append(out, j)
			return err
		})
	return out, err
}

// ReplayItems lists the partitions of a replay, by partition.
func (s *Store) ReplayItems(ctx context.Context, job int64, limit, offset int) ([]ReplayItem, error) {
	rows, err := s.rdb.QueryContext(ctx, `SELECT partition, from_offset, until_offset, next_offset, messages, bytes, done_messages, done_bytes, lost
		FROM replay_item WHERE job = ? ORDER BY partition LIMIT ? OFFSET ?`, job, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ReplayItem{}
	for rows.Next() {
		var it ReplayItem
		if err := rows.Scan(&it.Partition, &it.From, &it.Until, &it.Next, &it.Messages, &it.Bytes, &it.DoneMessages, &it.DoneBytes, &it.Lost); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// SetReplayProgress records a lot that Kafka acknowledged: the replay of the
// partition goes on from next, with the messages and the bytes of the lot added.
func (s *Store) SetReplayProgress(ctx context.Context, job int64, partition int32, next, messages, bytes int64) error {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE replay_item SET next_offset = ?, done_messages = done_messages + ?, done_bytes = done_bytes + ? WHERE job = ? AND partition = ?`,
		next, messages, bytes, job, partition); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE replay_job SET updated = ? WHERE id = ?`, s.clock.Now().UnixMilli(), job); err != nil {
		return err
	}
	return tx.Commit()
}

// SetReplayState changes the state of a replay, and what it says about it. An
// end state dates its end.
func (s *Store) SetReplayState(ctx context.Context, job int64, state, reason string) error {
	now := s.clock.Now().UnixMilli()
	ended := int64(0)
	if slices.Contains([]string{ReplayDone, ReplayCancelled}, state) {
		ended = now
	}
	_, err := s.Meta.ExecContext(ctx, `UPDATE replay_job SET state = ?, reason = ?, updated = ?, ended = ? WHERE id = ?`, state, reason, now, ended, job)
	return err
}

// SetReplayLost records that the retention took the start of the log of a partition
// from under a replay: the position moves up to next, the first offset still to read,
// and lost offsets are counted as not replayed.
func (s *Store) SetReplayLost(ctx context.Context, job int64, partition int32, next, lost int64) error {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE replay_item SET next_offset = ?, lost = lost + ? WHERE job = ? AND partition = ?`, next, lost, job, partition); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE replay_job SET updated = ? WHERE id = ?`, s.clock.Now().UnixMilli(), job); err != nil {
		return err
	}
	return tx.Commit()
}
