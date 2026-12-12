package store

import (
	"context"
	"database/sql"
	"sort"
)

// TopicLife is one interval of the history of a topic: its identifier between two readings.
type TopicLife struct {
	Name, ID string
	From     int64
	To       int64 // 0 for the interval still open
}

// InternalTopicLives gives the intervals, over [from, to] (ms), of the topics whose name ends as an internal topic of
// Kafka Streams does (-changelog, -repartition), oldest first. An interval that starts at the first capture of the history
// says nothing of when the topic appeared: the caller compares From with FirstCapture.
func (h *History) InternalTopicLives(ctx context.Context, from, to int64) ([]TopicLife, error) {
	weeks, err := h.weeksBetween(ctx, from, to)
	if err != nil {
		return nil, err
	}
	type key struct {
		name string
		from int64
	}
	byKey := map[key]TopicLife{}
	for _, d := range weeks {
		err := queryRows(ctx, d.r, `SELECT name, COALESCE(topic_id, ''), valid_from, valid_to FROM topic_iv
			WHERE (name LIKE '%-changelog' OR name LIKE '%-repartition') AND valid_from < ? AND (valid_to IS NULL OR valid_to > ?)`,
			[]any{to, from}, func(r *sql.Rows) error {
				var l TopicLife
				var end sql.NullInt64
				if err := r.Scan(&l.Name, &l.ID, &l.From, &end); err != nil {
					return err
				}
				// a week repeats the open interval of the one before: the closed copy wins
				if old, seen := byKey[key{l.Name, l.From}]; seen && old.To != 0 && !end.Valid {
					return nil
				}
				l.To = end.Int64
				byKey[key{l.Name, l.From}] = l
				return nil
			})
		if err != nil {
			return nil, err
		}
	}
	out := make([]TopicLife, 0, len(byKey))
	for _, l := range byKey {
		out = append(out, l)
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].From != out[b].From {
			return out[a].From < out[b].From
		}
		return out[a].Name < out[b].Name
	})
	return out, nil
}
