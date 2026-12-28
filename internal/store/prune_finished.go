package store

import (
	"context"
	"fmt"
)

// keptMoveDone is how many finished moves of each (cluster, kind) are always kept, with their samples.
const keptMoveDone = 5

// Kept whatever their age: the last versions of the settings, the last that a start accepted.
const (
	keptSettingVersions  = 50
	keptSettingConfirmed = 10
)

// pruneStep is one deletion; root marks the parent rows, the only ones counted.
type pruneStep struct {
	q    string
	root bool
}

// PruneFinished removes what finished before beforeMs: the moves, the replays, the operations and the
// Connect level changes (children in the same transaction), the approval requests that left "pending" and
// "running", the silences that ended, and the old versions of the settings. It keeps every job that has not
// ended, the last five moves done of each (cluster, kind) with their samples, and, for the settings, the last
// 50 versions, the last 10 confirmed and the parent of the current one. schema_change is not a journal (it
// is the state of the versions of a subject): it is never purged. One transaction per table, children
// included, so that the first purge of a large base does not hold meta.db from start to end: a failure
// keeps what the earlier tables removed (the next purge takes the rest). It returns how many rows it removed.
func (s *Store) PruneFinished(ctx context.Context, beforeMs int64) (int64, error) {
	// The moves to purge: ended before the limit, except the last five done of their (cluster, kind).
	moves := fmt.Sprintf(`SELECT id FROM move_job WHERE ended > 0 AND ended < ?1 AND id NOT IN (
		SELECT id FROM (SELECT id, row_number() OVER (PARTITION BY cluster, kind ORDER BY id DESC) AS rn
			FROM move_job WHERE state = '%s') WHERE rn <= %d)`, MoveDone, keptMoveDone)
	groups := [][]pruneStep{
		{{`DELETE FROM move_item WHERE job IN (` + moves + `)`, false},
			{`DELETE FROM move_sample WHERE job IN (` + moves + `)`, false},
			{`DELETE FROM move_sample_broker WHERE job IN (` + moves + `)`, false},
			{`DELETE FROM move_job WHERE id IN (` + moves + `)`, true}},
		{{`DELETE FROM replay_item WHERE job IN (SELECT id FROM replay_job WHERE ended > 0 AND ended < ?1)`, false},
			{`DELETE FROM replay_job WHERE ended > 0 AND ended < ?1`, true}},
		{{`DELETE FROM operation_unit WHERE operation IN (SELECT id FROM operation WHERE ended_ms > 0 AND ended_ms < ?1)`, false},
			{`DELETE FROM operation WHERE ended_ms > 0 AND ended_ms < ?1`, true}},
		{{`DELETE FROM connect_log WHERE ended_ms > 0 AND ended_ms < ?1`, true}},
		{{`DELETE FROM approval_request WHERE state NOT IN ('pending', 'running')
			AND (CASE WHEN decided_ms > 0 THEN decided_ms ELSE expires_ms END) < ?1`, true}},
		{{`DELETE FROM alert_silence WHERE until < ?1`, true}},
		{{fmt.Sprintf(`DELETE FROM setting_version WHERE ts < ?1
			AND id NOT IN (SELECT id FROM setting_version ORDER BY id DESC LIMIT %d)
			AND id NOT IN (SELECT id FROM setting_version WHERE confirmed = 1 ORDER BY id DESC LIMIT %d)
			AND id NOT IN (SELECT parent FROM setting_version WHERE id = (SELECT max(id) FROM setting_version) AND parent IS NOT NULL)`,
			keptSettingVersions, keptSettingConfirmed), true}},
	}
	var total int64
	for _, g := range groups {
		n, err := s.pruneGroup(ctx, g, beforeMs)
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

// pruneGroup runs the deletions of one table and its children in one transaction.
func (s *Store) pruneGroup(ctx context.Context, g []pruneStep, beforeMs int64) (int64, error) {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var total int64
	for _, st := range g {
		res, err := tx.ExecContext(ctx, st.q, beforeMs)
		if err != nil {
			return 0, err
		}
		if st.root {
			n, err := res.RowsAffected()
			if err != nil {
				return 0, err
			}
			total += n
		}
	}
	return total, tx.Commit()
}
