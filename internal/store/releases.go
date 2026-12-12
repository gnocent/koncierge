package store

import (
	"context"
)

// Where the version of a broker was read (BrokerRelease.Source).
const (
	ReleaseFromFeatures    = "features"
	ReleaseFromAPIVersions = "api_versions"
	ReleaseFromAgent       = "agent"
)

// BrokerRelease is the version of a broker from From (UTC ms) until the next row of the broker. Line is "3.9" and Patch "3.9.1";
// either is empty when it is not known.
type BrokerRelease struct {
	Cluster string `json:"cluster"`
	Broker  int32  `json:"broker"`
	From    int64  `json:"from"`
	Line    string `json:"line"`
	Patch   string `json:"patch,omitempty"`
	Source  string `json:"source"`
}

// AddRelease writes the row of a new span. A row of the same broker and date is replaced (a second reading of the same moment).
func (s *Store) AddRelease(ctx context.Context, r BrokerRelease) error {
	_, err := s.Meta.ExecContext(ctx, `INSERT OR REPLACE INTO broker_release(cluster, broker, from_ms, line, patch, source) VALUES (?,?,?,?,?,?)`,
		r.Cluster, r.Broker, r.From, r.Line, r.Patch, r.Source)
	return err
}

// CompleteRelease gives the line, the patch and the source to the last row of the broker, without a new span: a first reading that
// learns a patch, an agent that is gone. It does nothing when the broker has no row.
func (s *Store) CompleteRelease(ctx context.Context, cluster string, broker int32, line, patch, source string) error {
	_, err := s.Meta.ExecContext(ctx, `UPDATE broker_release SET line = ?, patch = ?, source = ?
		WHERE cluster = ? AND broker = ? AND from_ms = (SELECT MAX(from_ms) FROM broker_release WHERE cluster = ? AND broker = ?)`,
		line, patch, source, cluster, broker, cluster, broker)
	return err
}

// LastReleases gives the last row of each broker of the cluster, by broker.
func (s *Store) LastReleases(ctx context.Context, cluster string) (map[int32]BrokerRelease, error) {
	rows, err := s.rdb.QueryContext(ctx, `SELECT broker, from_ms, line, patch, source FROM broker_release r
		WHERE cluster = ? AND from_ms = (SELECT MAX(from_ms) FROM broker_release WHERE cluster = r.cluster AND broker = r.broker)`, cluster)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int32]BrokerRelease{}
	for rows.Next() {
		r := BrokerRelease{Cluster: cluster}
		if err := rows.Scan(&r.Broker, &r.From, &r.Line, &r.Patch, &r.Source); err != nil {
			return nil, err
		}
		out[r.Broker] = r
	}
	return out, rows.Err()
}

// Releases gives the rows of the cluster that are in force at some moment of [from, to] (UTC ms), by broker then date: the row
// that began before from and still holds at from is included. to <= 0 means no upper bound.
func (s *Store) Releases(ctx context.Context, cluster string, from, to int64) ([]BrokerRelease, error) {
	if to <= 0 {
		to = 1<<62 - 1
	}
	rows, err := s.rdb.QueryContext(ctx, `SELECT broker, from_ms, line, patch, source FROM broker_release r
		WHERE cluster = ? AND from_ms <= ?
		  AND COALESCE((SELECT MIN(n.from_ms) FROM broker_release n WHERE n.cluster = r.cluster AND n.broker = r.broker AND n.from_ms > r.from_ms), 9223372036854775807) > ?
		ORDER BY broker, from_ms`, cluster, to, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BrokerRelease
	for rows.Next() {
		r := BrokerRelease{Cluster: cluster}
		if err := rows.Scan(&r.Broker, &r.From, &r.Line, &r.Patch, &r.Source); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// PurgeReleases drops the spans of the cluster that ended before the date; the last row of a broker stays whatever its age.
func (s *Store) PurgeReleases(ctx context.Context, cluster string, before int64) (int64, error) {
	res, err := s.Meta.ExecContext(ctx, `DELETE FROM broker_release WHERE cluster = ? AND (
		SELECT MIN(n.from_ms) FROM broker_release n WHERE n.cluster = broker_release.cluster AND n.broker = broker_release.broker AND n.from_ms > broker_release.from_ms) < ?`,
		cluster, before)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
