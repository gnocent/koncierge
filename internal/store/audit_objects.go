package store

import (
	"context"
	"encoding/json"
	"slices"
)

// AuditObjectsMax is how many entries one read of the gestures of some objects gives; the newest.
const AuditObjectsMax = 500

// auditEndedOrUnsure keeps the entries that ended well, and those failed or taken in part of which Kafka gave no answer (state
// "unknown": the gesture may have been made). The state is read under json_valid in a CASE: SQLite does not keep the order of an AND.
const auditEndedOrUnsure = `(substr(action, 1, 14) <> 'action.failed.' AND substr(action, 1, 15) <> 'action.partial.')
		OR CASE WHEN json_valid(details) THEN coalesce(json_extract(details, '$.state') = 'unknown', 0) ELSE 0 END`

// auditObjectsSQL reads the gestures of Koncierge that went through (not begun, failed or taken in part) on some subjects of a
// cluster between two dates, newest first, without their details (read when the entry is opened, by the route of the journal, under
// its own right). The cluster and the subject are the generated columns of the journal: audit_cluster serves, and audit_ts when
// the window is short.
func auditObjectsSQL(subjects int) string {
	return `SELECT id, ts, actor, action, coalesce(target, ''),
		CASE WHEN json_valid(details) THEN coalesce(json_array_length(details, '$.away'), 0) ELSE 0 END,
		CASE WHEN json_valid(details) THEN coalesce(json_extract(details, '$.state') = 'unknown', 0) ELSE 0 END FROM audit
		WHERE cluster = ? AND subject IN (` + placeholders(subjects) + `) AND ts >= ? AND ts <= ?
		AND substr(action, 1, 7) = 'action.' AND substr(action, 1, 15) <> 'action.started.'
		AND (` + auditEndedOrUnsure + `)
		ORDER BY ts DESC, id DESC LIMIT ` + "500"
}

// AuditObjects gives them for at most 200 subjects (the caller cuts by slices); false says that more than AuditObjectsMax matched.
func (s *Store) AuditObjects(ctx context.Context, cluster string, subjects []string, from, to int64) ([]AuditEntry, bool, error) {
	if len(subjects) == 0 || to < from {
		return nil, false, nil
	}
	args := []any{cluster}
	for _, sub := range subjects {
		args = append(args, sub)
	}
	args = append(args, from, to)
	rows, err := s.rdb.QueryContext(ctx, auditObjectsSQL(len(subjects)), args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	var out []AuditEntry
	for rows.Next() {
		var a AuditEntry
		var away, unsure int
		if err := rows.Scan(&a.ID, &a.Ts, &a.Actor, &a.Action, &a.Target, &away, &unsure); err != nil {
			return nil, false, err
		}
		// Only that the brokers were named (a removal of leaders) and that Kafka did not answer, never what else the entry holds.
		switch {
		case away > 0 && unsure > 0:
			a.Details = json.RawMessage(`{"away":true,"unsure":true}`)
		case away > 0:
			a.Details = json.RawMessage(`{"away":true}`)
		case unsure > 0:
			a.Details = json.RawMessage(`{"unsure":true}`)
		}
		out = append(out, a)
	}
	return slices.Clone(out), len(out) >= AuditObjectsMax, rows.Err()
}
