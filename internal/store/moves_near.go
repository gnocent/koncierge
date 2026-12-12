package store

import (
	"context"
	"strings"

	"koncierge/internal/source"
)

// nearJobsMost bounds the jobs that a window of the journal reads: a window that long on a cluster that busy is a window of weeks.
const nearJobsMost = 200

// NearJobsMost is that bound for the readers: a reading that reaches it may have left some out.
const NearJobsMost = nearJobsMost

// MoveJobsNear lists the jobs of a cluster alive at some moment of [from, to] (ms): started by `to`, and not ended before `from`
// (a job that still has something to do has no end). The latest first. The counts of the partitions are not filled: the journal
// needs the dates, the kind, the target and the actor.
func (s *Store) MoveJobsNear(ctx context.Context, cluster string, from, to int64) ([]MoveJob, error) {
	rows, err := s.rdb.QueryContext(ctx, `SELECT `+moveColumns+` FROM move_job
		WHERE cluster = ? AND created <= ? AND (ended = 0 OR ended >= ?) ORDER BY id DESC LIMIT ?`, cluster, to, from, nearJobsMost)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MoveJob
	for rows.Next() {
		j, err := scanMoveJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// movedInChunk bounds the partitions asked in one query (two variables each).
const movedInChunk = 400

// MovedIn says which of some partitions a job sent to Kafka (it went as far as the move being sent: not the ones it only
// meant to move, nor those it stopped before). Read by the primary key of the partitions of the job, a chunk at a time.
func (s *Store) MovedIn(ctx context.Context, job int64, refs []source.PartitionRef) (map[source.PartitionRef]bool, error) {
	out := map[source.PartitionRef]bool{}
	for i := 0; i < len(refs); i += movedInChunk {
		chunk := refs[i:min(len(refs), i+movedInChunk)]
		args := []any{job, ReachSent}
		for _, r := range chunk {
			args = append(args, r.Topic, r.Partition)
		}
		rows, err := s.rdb.QueryContext(ctx, `SELECT topic, partition FROM move_item WHERE job = ? AND reached >= ? AND (topic, partition) IN (VALUES `+
			strings.TrimSuffix(strings.Repeat("(?,?),", len(chunk)), ",")+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var r source.PartitionRef
			if err := rows.Scan(&r.Topic, &r.Partition); err != nil {
				rows.Close()
				return nil, err
			}
			out[r] = true
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return out, nil
}
