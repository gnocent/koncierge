package store

import "context"

// StreamsRestoreKeep is how many lines are kept per application; StreamsRestoreAgeMs how long.
const (
	StreamsRestoreKeep  = 50
	StreamsRestoreAgeMs = 365 * 24 * 3600 * 1000
)

// StreamsRestore is one restoration seen from the positions: one receiving instance, one start.
type StreamsRestore struct {
	Cluster, App, Receiver string
	FromMs, ToMs           int64
	Bytes                  int64
	Partitions             int
	Verdict                string
}

// SaveStreamsRestores writes the lines (a line that exists, same receiver and same start, is replaced: an open
// one is concluded), then keeps the newest StreamsRestoreKeep of the application, and, apart, the newest StreamsRestoreKeep of the lines that say kept (the age purges the older).
func (s *Store) SaveStreamsRestores(ctx context.Context, lines []StreamsRestore) error {
	apps := map[[2]string]bool{}
	for _, l := range lines {
		if _, err := s.Meta.ExecContext(ctx, `INSERT INTO streams_restore(cluster, app, receiver, from_ms, to_ms, bytes, partitions, verdict)
			VALUES (?,?,?,?,?,?,?,?)
			ON CONFLICT(cluster, app, receiver, from_ms) DO UPDATE SET to_ms = excluded.to_ms, bytes = excluded.bytes,
			  partitions = excluded.partitions, verdict = excluded.verdict`,
			l.Cluster, l.App, l.Receiver, l.FromMs, l.ToMs, l.Bytes, l.Partitions, l.Verdict); err != nil {
			return err
		}
		apps[[2]string{l.Cluster, l.App}] = true
	}
	for k := range apps {
		if _, err := s.Meta.ExecContext(ctx, `DELETE FROM streams_restore WHERE cluster = ? AND app = ? AND verdict <> 'kept' AND id NOT IN
			(SELECT id FROM streams_restore WHERE cluster = ? AND app = ? ORDER BY from_ms DESC, id DESC LIMIT ?)`,
			k[0], k[1], k[0], k[1], StreamsRestoreKeep); err != nil {
			return err
		}
		if _, err := s.Meta.ExecContext(ctx, `DELETE FROM streams_restore WHERE cluster = ? AND app = ? AND verdict = 'kept' AND id NOT IN
			(SELECT id FROM streams_restore WHERE cluster = ? AND app = ? AND verdict = 'kept' ORDER BY from_ms DESC, id DESC LIMIT ?)`,
			k[0], k[1], k[0], k[1], StreamsRestoreKeep); err != nil {
			return err
		}
	}
	return nil
}

// StreamsRestores reads the lines of an application, newest start first.
func (s *Store) StreamsRestores(ctx context.Context, cluster, app string) ([]StreamsRestore, error) {
	rows, err := s.Meta.QueryContext(ctx, `SELECT receiver, from_ms, to_ms, bytes, partitions, verdict FROM streams_restore
		WHERE cluster = ? AND app = ? ORDER BY from_ms DESC, id DESC`, cluster, app)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StreamsRestore
	for rows.Next() {
		l := StreamsRestore{Cluster: cluster, App: app}
		if err := rows.Scan(&l.Receiver, &l.FromMs, &l.ToMs, &l.Bytes, &l.Partitions, &l.Verdict); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// PurgeStreamsRestores drops the lines that began more than 365 days before now (ms).
func (s *Store) PurgeStreamsRestores(ctx context.Context, nowMs int64) error {
	_, err := s.Meta.ExecContext(ctx, `DELETE FROM streams_restore WHERE from_ms < ?`, nowMs-StreamsRestoreAgeMs)
	return err
}
