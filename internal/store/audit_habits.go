package store

import "context"

// AuditHour is one hour in which an account wrote something in the journal, on a cluster ("": on none).
type AuditHour struct {
	Actor, Cluster string
	At             int64 // start of the hour (ms, UTC)
}

// AuditHours gives the hours in which each account wrote something from from (ms, included) to to (excluded), in no order:
// what usual hours are drawn from. It knows no reader: whoever serves it keeps the clusters that the reader sees.
func (s *Store) AuditHours(ctx context.Context, from, to int64) ([]AuditHour, error) {
	// The logins that did not go through bear a name that was typed, and a hidden composed message must not be guessed from an hour.
	rows, err := s.rdb.QueryContext(ctx, `SELECT actor, coalesce(`+auditClusterSQL+`, ''), ts / 3600000 * 3600000 FROM audit INDEXED BY audit_ts
		WHERE ts >= ? AND ts < ? AND action NOT IN ('login.failure', 'login.ldap_unavailable') AND action NOT IN `+composedActions, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	// Made distinct here: GROUP BY takes almost twice as long on a quarter of a million lines.
	seen := map[AuditHour]bool{}
	var out []AuditHour
	for rows.Next() {
		var h AuditHour
		if err := rows.Scan(&h.Actor, &h.Cluster, &h.At); err != nil {
			return nil, err
		}
		if !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	return out, rows.Err()
}
