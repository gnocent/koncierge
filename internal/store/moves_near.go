package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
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

// MoveJobsNearCounted is MoveJobsNear with the counts of the partitions filled, as MoveJobs gives them; never nil.
func (s *Store) MoveJobsNearCounted(ctx context.Context, cluster string, from, to int64) ([]MoveJob, error) {
	jobs, err := s.MoveJobsNear(ctx, cluster, from, to)
	if err != nil {
		return nil, err
	}
	for i := range jobs {
		if err := s.counted(ctx, &jobs[i]); err != nil {
			return nil, err
		}
	}
	return append([]MoveJob{}, jobs...), nil
}

// jobBrokersKept bounds the jobs whose brokers are kept (see ThrottledBrokers).
const jobBrokersKept = 1024

// jobKey names a job for what is kept of it: the id of a purged job may be given again.
type jobKey struct{ id, created int64 }

// ThrottledBrokers lists the brokers that a job reads from or writes to, which have its rate from its start. A change of order
// alone copies nothing and is not throttled. The partitions of a job and their replicas are written once, when it is created: the
// answer is read once and kept.
func (s *Store) ThrottledBrokers(ctx context.Context, job MoveJob) ([]int32, error) {
	key := jobKey{job.ID, job.Created}
	s.jobBrokersMu.Lock()
	kept, ok := s.jobBrokers[key]
	s.jobBrokersMu.Unlock()
	if ok {
		return kept, nil
	}
	rows, err := s.rdb.QueryContext(ctx, `SELECT DISTINCT before, after FROM move_item WHERE job = ?`, job.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int32
	for rows.Next() {
		var before, after string
		if err := rows.Scan(&before, &after); err != nil {
			return nil, err
		}
		b, a, copies, err := replicasOfItem(before, after)
		if err != nil {
			return nil, err
		}
		if copies {
			out = append(append(out, b...), a...)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	slices.Sort(out)
	out = slices.Compact(out)
	s.jobBrokersMu.Lock()
	defer s.jobBrokersMu.Unlock()
	if s.jobBrokers == nil || len(s.jobBrokers) >= jobBrokersKept {
		s.jobBrokers = map[jobKey][]int32{}
	}
	s.jobBrokers[key] = out
	return out, nil
}

// replicasOfItem reads the replicas of a partition of a job; copies says that the brokers change, not their order alone.
func replicasOfItem(before, after string) (b, a []int32, copies bool, err error) {
	err = errors.Join(json.Unmarshal([]byte(before), &b), json.Unmarshal([]byte(after), &a))
	return b, a, !slices.Equal(slices.Sorted(slices.Values(b)), slices.Sorted(slices.Values(a))), err
}

// ThrottledTopics says on which of some topics a job wrote a throttle. Read by the primary key of the partitions of the job, one
// topic at a time, up to its first partition that copies.
func (s *Store) ThrottledTopics(ctx context.Context, job int64, topics []string) ([]string, error) {
	var out []string
	for _, topic := range topics {
		err := func() error {
			rows, err := s.rdb.QueryContext(ctx, `SELECT before, after FROM move_item WHERE job = ? AND topic = ? AND reached >= ?`, job, topic, ReachThrottled)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var before, after string
				if err := rows.Scan(&before, &after); err != nil {
					return err
				}
				_, _, copies, err := replicasOfItem(before, after)
				if err != nil {
					return err
				}
				if copies {
					out = append(out, topic)
					break
				}
			}
			return rows.Err()
		}()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ThrottleNames says that a job may have written these replicas in one list of the throttle of a topic: for each partition
// named, one that the job copies and reached, the brokers are exactly those it names, all those before in the list of the
// leaders, those it adds in the list of the followers.
func (s *Store) ThrottleNames(ctx context.Context, job int64, topic string, follower bool, replicas []TopicReplica) (bool, error) {
	left := map[int32][]int32{} // the brokers named, by partition
	for _, r := range replicas {
		left[r.Partition] = append(left[r.Partition], r.Broker)
	}
	partitions := slices.Collect(maps.Keys(left))
	for chunk := range slices.Chunk(partitions, movedInChunk) {
		args := []any{job, topic, ReachThrottled}
		for _, p := range chunk {
			args = append(args, p)
		}
		err := func() error {
			rows, err := s.rdb.QueryContext(ctx, `SELECT partition, before, after FROM move_item WHERE job = ? AND topic = ? AND reached >= ? AND partition IN (`+
				strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")+`)`, args...)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var p int32
				var before, after string
				if err := rows.Scan(&p, &before, &after); err != nil {
					return err
				}
				b, a, copies, err := replicasOfItem(before, after)
				if err != nil {
					return err
				}
				want := b
				if follower {
					want = slices.DeleteFunc(a, func(id int32) bool { return slices.Contains(b, id) })
				}
				slices.Sort(want)
				slices.Sort(left[p])
				if copies && slices.Equal(slices.Compact(left[p]), slices.Compact(want)) {
					delete(left, p)
				}
			}
			return rows.Err()
		}()
		if err != nil {
			return false, err
		}
	}
	return len(left) == 0, nil
}

// MoveRates lists the rates that a job has had: the one it has, and those that the journal says it was changed from and to while
// it lived.
func (s *Store) MoveRates(ctx context.Context, job MoveJob) ([]int64, error) {
	rows, err := s.rdb.QueryContext(ctx, `SELECT coalesce(details, '') FROM audit WHERE cluster = ? AND ts >= ? AND (? = 0 OR ts <= ?)
		AND target = ? AND action = 'move.rate'`, job.Cluster, job.Created, job.Ended, job.Ended, fmt.Sprintf("%s/%d", job.Cluster, job.ID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int64{job.Rate}
	for rows.Next() {
		var details string
		if err := rows.Scan(&details); err != nil {
			return nil, err
		}
		var d struct {
			From int64 `json:"from"`
			To   int64 `json:"to"`
		}
		if err := json.Unmarshal([]byte(details), &d); err != nil {
			return nil, err
		}
		out = append(out, d.From, d.To)
	}
	return out, rows.Err()
}

// TopicReplica is one entry of the replicas that the throttle of a topic names.
type TopicReplica struct{ Partition, Broker int32 }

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
