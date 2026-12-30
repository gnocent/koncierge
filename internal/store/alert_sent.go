package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

// SentHour is what a channel sent for a cluster in the hour of the clock that starts at Hour (ms). Channel is the name of
// the channel, never its address.
type SentHour struct {
	Channel, Cluster string
	Hour             int64
	Sent             int
}

// RecordSent counts one message that left on a channel for a cluster at the date at (ms).
func (s *Store) RecordSent(ctx context.Context, channel, cluster string, at int64) error {
	_, err := s.Meta.ExecContext(ctx, `INSERT INTO alert_sent_hour(channel, cluster, hour_ms, sent, last_ms) VALUES (?,?,?,1,?)
		ON CONFLICT (channel, cluster, hour_ms) DO UPDATE SET sent = sent + 1, last_ms = max(last_ms, excluded.last_ms)`, channel, cluster, HourStart(at), at)
	return err
}

// SentHours gives the hours that start in [from, to) (ms) of the clusters named, the oldest first. Unlike the reads of
// the episodes, none named reads nothing: what a reader sees is never all by default.
func (s *Store) SentHours(ctx context.Context, clusters []string, from, to int64) ([]SentHour, error) {
	out := []SentHour{}
	if len(clusters) == 0 {
		return out, nil
	}
	args := []any{}
	for _, c := range clusters {
		args = append(args, c)
	}
	args = append(args, from, to)
	err := queryRows(ctx, s.rdb, `SELECT channel, cluster, hour_ms, sent FROM alert_sent_hour
		WHERE cluster IN (?`+strings.Repeat(",?", len(clusters)-1)+`) AND hour_ms >= ? AND hour_ms < ?
		ORDER BY hour_ms, channel, cluster`, args, func(r *sql.Rows) error {
		var h SentHour
		err := r.Scan(&h.Channel, &h.Cluster, &h.Hour, &h.Sent)
		if err == nil {
			out = append(out, h)
		}
		return err
	})
	return out, err
}

// LastSends gives, by channel, the date (ms) of the last send of the clusters named (an alert, or what the counter of the hours kept
// of the others) that falls in [from, to); none named reads nothing. Only the last send of each alert is kept.
func (s *Store) LastSends(ctx context.Context, clusters []string, from, to int64) (map[string]int64, error) {
	out := map[string]int64{}
	if len(clusters) == 0 {
		return out, nil
	}
	args := []any{}
	for _, c := range clusters {
		args = append(args, c)
	}
	args = append(args, from, to)
	in := `(?` + strings.Repeat(",?", len(clusters)-1) + `)`
	scan := func(r *sql.Rows) error {
		var channel string
		var at int64
		err := r.Scan(&channel, &at)
		if err == nil {
			out[channel] = max(out[channel], at)
		}
		return err
	}
	if err := queryRows(ctx, s.rdb, `SELECT d.channel, max(d.last_ms) FROM alert_delivery d JOIN alert_episode e ON e.id = d.episode
		WHERE e.cluster IN `+in+` AND d.last_ms >= ? AND d.last_ms < ? GROUP BY d.channel`, args, scan); err != nil {
		return out, err
	}
	err := queryRows(ctx, s.rdb, `SELECT channel, max(last_ms) FROM alert_sent_hour
		WHERE cluster IN `+in+` AND last_ms > 0 AND last_ms >= ? AND last_ms < ? GROUP BY channel`, args, scan)
	return out, err
}

// SentSince is the date (ms) from which every message that left is counted: before it, the reminders are not.
func (s *Store) SentSince(ctx context.Context) (int64, error) {
	var at int64
	err := s.rdb.QueryRowContext(ctx, `SELECT since_ms FROM alert_sent_since`).Scan(&at)
	return at, err
}

// PruneSentHours forgets the hours before before (ms) and says how many lines went.
func (s *Store) PruneSentHours(ctx context.Context, before int64) (int, error) {
	res, err := s.Meta.ExecContext(ctx, `DELETE FROM alert_sent_hour WHERE hour_ms < ?`, before)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// QueuedLine is a line waiting in the queue: a notification not sent yet.
type QueuedLine struct {
	Channel   string
	Payload   []byte
	Tries     int
	Next      int64
	Held      bool // kept by the cap of the channel
	FailMs    int64
	FailClass string
}

// QueuedLines gives the lines of the queue about the clusters named, the oldest first; none named reads nothing.
func (s *Store) QueuedLines(ctx context.Context, clusters []string) ([]QueuedLine, error) {
	out := []QueuedLine{}
	if len(clusters) == 0 {
		return out, nil
	}
	args := []any{}
	for _, c := range clusters {
		args = append(args, c)
	}
	err := queryRows(ctx, s.rdb, `SELECT channel, payload, tries, next_at, held, fail_ms, fail_class FROM alert_outbox
		WHERE json_extract(payload, '$.cluster') IN (?`+strings.Repeat(",?", len(clusters)-1)+`) ORDER BY id`, args, func(r *sql.Rows) error {
		var l QueuedLine
		var payload string
		err := r.Scan(&l.Channel, &payload, &l.Tries, &l.Next, &l.Held, &l.FailMs, &l.FailClass)
		if err == nil {
			l.Payload = []byte(payload)
			out = append(out, l)
		}
		return err
	})
	return out, err
}

// PeriodDeliveries gives what the channels received of the alerts of the clusters named: the deliveries whose last send
// falls in [from, to), and those that failed before to on an alert going on or closed since from. None named reads nothing.
func (s *Store) PeriodDeliveries(ctx context.Context, clusters []string, from, to int64) ([]Delivery, error) {
	out := []Delivery{}
	if len(clusters) == 0 {
		return out, nil
	}
	args := []any{}
	for _, c := range clusters {
		args = append(args, c)
	}
	args = append(args, from, to, to, from)
	err := queryRows(ctx, s.rdb, `SELECT d.episode, d.channel, d.first_ms, d.last_ms, d.sent, d.error_class, d.error_ms
		FROM alert_delivery d JOIN alert_episode e ON e.id = d.episode
		WHERE e.cluster IN (?`+strings.Repeat(",?", len(clusters)-1)+`) AND (d.last_ms >= ? AND d.last_ms < ?
			OR d.error_class != '' AND d.error_ms < ? AND (e.closed_ms = 0 OR e.closed_ms >= ?))`, args, func(r *sql.Rows) error {
		var d Delivery
		err := r.Scan(&d.Episode, &d.Channel, &d.First, &d.Last, &d.Sent, &d.ErrorClass, &d.ErrorSince)
		if err == nil {
			out = append(out, d)
		}
		return err
	})
	return out, err
}

// EpisodesByID gives the episodes of the list that are of the clusters named; none named reads nothing.
func (s *Store) EpisodesByID(ctx context.Context, clusters []string, ids []int64) ([]Episode, error) {
	if len(clusters) == 0 || len(ids) == 0 {
		return []Episode{}, nil
	}
	// The lists go as JSON: one parameter each, however many alerts were delivered (SQLite bounds the parameters of a statement).
	c, err := json.Marshal(clusters)
	if err != nil {
		return nil, err
	}
	n, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	return s.episodes(ctx, `e.cluster IN (SELECT value FROM json_each(?)) AND e.id IN (SELECT value FROM json_each(?))`, []any{string(c), string(n)}, "")
}
