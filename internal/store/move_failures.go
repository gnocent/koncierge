package store

import "context"

// MoveFailure counts the partitions of a job that failed with one error.
type MoveFailure struct {
	Error string `json:"error"`
	N     int    `json:"n"`
}

// MostMoveFailures bounds the errors told apart in a job: the others are left out of the list.
const MostMoveFailures = 50

// MoveFailures groups the failed partitions of a job by their error, the most frequent first.
func (s *Store) MoveFailures(ctx context.Context, job int64) ([]MoveFailure, error) {
	return s.moveFailures(ctx, job, "")
}

// MoveFailuresOfBroker is MoveFailures on the partitions which have the broker before or after.
func (s *Store) MoveFailuresOfBroker(ctx context.Context, job int64, broker int32) ([]MoveFailure, error) {
	return s.moveFailures(ctx, job, ofBroker, broker, broker)
}

func (s *Store) moveFailures(ctx context.Context, job int64, where string, more ...any) ([]MoveFailure, error) {
	args := append([]any{job}, more...)
	rows, err := s.rdb.QueryContext(ctx, `SELECT error, COUNT(*) FROM move_item WHERE job = ? AND state = 'failed'`+where+` GROUP BY error ORDER BY COUNT(*) DESC, error LIMIT ?`, append(args, MostMoveFailures)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MoveFailure{}
	for rows.Next() {
		var f MoveFailure
		if err := rows.Scan(&f.Error, &f.N); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
