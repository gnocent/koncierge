package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// ErrNotTakeable says that an episode asked to be taken is gone, closed, or on another cluster than the one
// the right was checked on: nothing was taken.
var ErrNotTakeable = errors.New("an alert is not open on this cluster")

// Seen is a person who opened the detail of an episode, and the first time they did.
type Seen struct {
	User string `json:"user"`
	At   int64  `json:"at"`
}

// MarkSeen notes that a person opened the detail of an episode. Only the first time counts: it gives
// false when they had already. ErrNotFound when the episode does not exist.
func (s *Store) MarkSeen(ctx context.Context, episode int64, user string, at int64) (bool, error) {
	res, err := s.Meta.ExecContext(ctx, `INSERT OR IGNORE INTO alert_seen(episode, user_name, at_ms)
		SELECT id, ?, ? FROM alert_episode WHERE id = ?`, user, at, episode)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if n > 0 {
		return true, nil
	}
	var one int
	err = s.Meta.QueryRowContext(ctx, `SELECT 1 FROM alert_episode WHERE id = ?`, episode).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	return false, err
}

// SeenBy lists, for each episode of the list, who opened it and when, the first to do so first.
func (s *Store) SeenBy(ctx context.Context, episodes []int64) (map[int64][]Seen, error) {
	out := map[int64][]Seen{}
	if len(episodes) == 0 {
		return out, nil
	}
	args := make([]any, len(episodes))
	for i, id := range episodes {
		args[i] = id
	}
	q := `SELECT episode, user_name, at_ms FROM alert_seen WHERE episode IN (?` + strings.Repeat(",?", len(episodes)-1) + `) ORDER BY at_ms, user_name`
	err := queryRows(ctx, s.rdb, q, args, func(r *sql.Rows) error {
		var id int64
		var v Seen
		if err := r.Scan(&id, &v.User, &v.At); err != nil {
			return err
		}
		out[id] = append(out[id], v)
		return nil
	})
	return out, err
}

// TakeEpisodes marks the episodes as taken by a person, with a word. Only episodes going on, and of this
// cluster, can be taken: one that is another's or closed refuses all, and nothing is written. Taking
// an episode that someone else took replaces them. It gives how many were taken.
func (s *Store) TakeEpisodes(ctx context.Context, cluster string, ids []int64, who, note string, at int64) (int, error) {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	done := map[int64]bool{}
	for _, id := range ids {
		if done[id] {
			continue
		}
		done[id] = true
		res, err := tx.ExecContext(ctx, `UPDATE alert_episode SET taken_by = ?, taken_ms = ?, taken_note = ? WHERE id = ? AND cluster = ? AND closed_ms = 0`, who, at, note, id, cluster)
		if err != nil {
			return 0, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return 0, ErrNotTakeable
		}
	}
	return len(done), tx.Commit()
}

// EpisodeCluster says which cluster an episode is on, ErrNotFound when it is gone: the cluster whose role
// the route checks.
func (s *Store) EpisodeCluster(ctx context.Context, id int64) (string, error) {
	var cluster string
	err := s.rdb.QueryRowContext(ctx, `SELECT cluster FROM alert_episode WHERE id = ?`, id).Scan(&cluster)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return cluster, err
}

// MarkAllSeen notes that a person opened every alert going on of a cluster, as MarkSeen does for one:
// the ones they had already opened keep their first time. It gives how many were newly seen.
func (s *Store) MarkAllSeen(ctx context.Context, cluster, user string, at int64) (int, error) {
	res, err := s.Meta.ExecContext(ctx, `INSERT OR IGNORE INTO alert_seen(episode, user_name, at_ms)
		SELECT id, ?, ? FROM alert_episode WHERE cluster = ? AND closed_ms = 0`, user, at, cluster)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}
