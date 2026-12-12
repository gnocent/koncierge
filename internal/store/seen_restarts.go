package store

import (
	"context"
	"database/sql"
	"encoding/json"
)

// seenRestartKeep is how long a restart that no operation declared is kept (365 days).
const seenRestartKeep = 365 * 24 * 3600 * 1000

// SeenRestart is a restart of a broker that no operation declared, seen by Koncierge, with its check.
type SeenRestart struct {
	Cluster string          `json:"cluster"`
	Broker  int32           `json:"broker"`
	Down    int64           `json:"down"`
	Back    int64           `json:"back,omitempty"` // 0: not back yet
	Synced  int64           `json:"synced,omitempty"`
	Deduced bool            `json:"deduced,omitempty"`
	State   string          `json:"state"`
	Checks  json.RawMessage `json:"checks,omitempty"`
}

// PutSeenRestart writes a seen restart (a new one, or the new state of one already there) and purges those older than a year.
func (s *Store) PutSeenRestart(ctx context.Context, r SeenRestart) error {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM seen_restart WHERE down_ms < ?`, s.clock.Now().UnixMilli()-seenRestartKeep); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO seen_restart(cluster, broker, down_ms, back_ms, synced_ms, deduced, state, checks) VALUES (?,?,?,?,?,?,?,?)
		ON CONFLICT(cluster, broker, down_ms) DO UPDATE SET back_ms = excluded.back_ms, synced_ms = excluded.synced_ms, deduced = excluded.deduced,
		state = excluded.state, checks = excluded.checks`,
		r.Cluster, r.Broker, r.Down, r.Back, r.Synced, r.Deduced, r.State, string(r.Checks)); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteSeenRestart removes a seen restart; one that is not there is not an error.
func (s *Store) DeleteSeenRestart(ctx context.Context, cluster string, broker int32, down int64) error {
	_, err := s.Meta.ExecContext(ctx, `DELETE FROM seen_restart WHERE cluster = ? AND broker = ? AND down_ms = ?`, cluster, broker, down)
	return err
}

// SeenRestarts lists the seen restarts of a cluster that meet [from, to): from their departure to their return (to now while
// not back), the earliest departure first. to <= 0: no upper bound.
func (s *Store) SeenRestarts(ctx context.Context, cluster string, from, to int64) ([]SeenRestart, error) {
	if to <= 0 {
		to = 1<<62 - 1
	}
	out := []SeenRestart{}
	err := queryRows(ctx, s.rdb, `SELECT cluster, broker, down_ms, back_ms, synced_ms, deduced, state, checks FROM seen_restart
		WHERE cluster = ? AND down_ms < ? AND (back_ms = 0 OR back_ms >= ?) ORDER BY down_ms, broker`, []any{cluster, to, from}, func(r *sql.Rows) error {
		var x SeenRestart
		var checks string
		if err := r.Scan(&x.Cluster, &x.Broker, &x.Down, &x.Back, &x.Synced, &x.Deduced, &x.State, &checks); err != nil {
			return err
		}
		x.Checks = rawOrNil(checks)
		out = append(out, x)
		return nil
	})
	return out, err
}
