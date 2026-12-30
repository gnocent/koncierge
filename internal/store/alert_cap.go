package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

const hourMS = int64(3600_000)

// HourStart is the start (ms) of the hour of the clock that holds at.
func HourStart(at int64) int64 { return at - at%hourMS }

// DayStart is the start (ms) of the local day y-m-d (d may overflow into the next months, as in time.Date): the first
// instant that carries that date, so 1 h when midnight does not exist that day (what `new Date(y, m, d)` gives in a browser).
func DayStart(loc *time.Location, y int, m time.Month, d int) int64 {
	want := time.Date(y, m, d, 12, 0, 0, 0, loc)
	wy, wm, wd := want.Date()
	same := func(t time.Time) bool {
		ty, tm, td := t.Date()
		return ty == wy && tm == wm && td == wd
	}
	t := time.Date(wy, wm, wd, 0, 0, 0, 0, loc)
	// In a zone whose midnight is skipped, time.Date may land on the day before: walk to the first minute of the day.
	for i := 0; i < 24*60 && !same(t); i++ {
		t = t.Add(time.Minute)
	}
	for i := 0; i < 24*60 && same(t.Add(-time.Minute)); i++ {
		t = t.Add(-time.Minute)
	}
	return t.UnixMilli()
}

// SentInHour is how many messages a channel sent in the hour of the clock that starts at hour (ms).
func (s *Store) SentInHour(ctx context.Context, channel string, hour int64) (int, error) {
	var n int
	err := s.rdb.QueryRowContext(ctx, `SELECT coalesce((SELECT sent FROM alert_channel_hour WHERE channel = ? AND hour_ms = ?), 0)`, channel, hour).Scan(&n)
	return n, err
}

// CountSent counts one message sent by a channel in the hour that starts at hour (ms); the hours before it are forgotten.
func (s *Store) CountSent(ctx context.Context, channel string, hour int64) error {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // no effect after the commit
	if _, err := tx.ExecContext(ctx, `INSERT INTO alert_channel_hour(channel, hour_ms, sent) VALUES (?,?,1)
		ON CONFLICT (channel, hour_ms) DO UPDATE SET sent = sent + 1`, channel, hour); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM alert_channel_hour WHERE channel = ? AND hour_ms < ?`, channel, hour); err != nil {
		return err
	}
	return tx.Commit()
}

// Cap keeps a line of the outbox because of the cap of its channel: it waits, not tried, until the end of the hour (ms).
// alert_delivery is not touched: a message kept by the cap is not a failure.
func (s *Store) Cap(ctx context.Context, id, until int64) error {
	_, err := s.Meta.ExecContext(ctx, `UPDATE alert_outbox SET held = 1, next_at = ? WHERE id = ?`, until, id)
	return err
}

// Capped says how many lines a channel keeps because of its cap, and when the soonest of them is due (0 if none).
func (s *Store) Capped(ctx context.Context, channel string) (n int, until int64, err error) {
	return s.CappedIn(ctx, channel, nil)
}

// CappedIn is Capped for the lines of the clusters named (all when none is): what a caller may see.
func (s *Store) CappedIn(ctx context.Context, channel string, clusters []string) (n int, until int64, err error) {
	q, args := `SELECT count(*), coalesce(min(next_at), 0) FROM alert_outbox WHERE channel = ? AND held = 1`, []any{channel}
	if len(clusters) > 0 {
		q += ` AND json_extract(payload, '$.cluster') IN (?` + strings.Repeat(",?", len(clusters)-1) + `)`
		for _, c := range clusters {
			args = append(args, c)
		}
	}
	err = s.rdb.QueryRowContext(ctx, q, args...).Scan(&n, &until)
	return
}

// sameAlert joins the line s to the line l of the same alert on the same channel.
const sameAlert = `s.channel = l.channel AND json_extract(s.payload, '$.cluster') = json_extract(l.payload, '$.cluster')
	AND json_extract(s.payload, '$.id') = json_extract(l.payload, '$.id') AND s.id > l.id`

// severeStart is the condition on s of a start of the severest level, queued after a line l.
const severeStart = `json_extract(s.payload, '$.phase') = 'start' AND json_extract(s.payload, '$.severity') = 'severe'`

// ReplaceCapped (at now, ms) releases the lines kept by the cap of an alert whose severe start is queued after
// them, when they are of an earlier episode or of none: they go at once, in their order, before it. It removes the starts kept by the cap that a severe start of the same episode replaces (a start
// again is a growth: the severe one tells it all), and the comments they hold back. A severe start must not wait
// behind them, nor the ordinary one go after it.
func (s *Store) ReplaceCapped(ctx context.Context, now int64) error {
	// Nothing is kept by the cap (nearly always): no join, no json_extract on the queue.
	var any int
	if err := s.rdb.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM alert_outbox WHERE held = 1)`).Scan(&any); err == nil && any == 0 {
		return nil
	}
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // no effect after the commit
	if err := replaceCapped(ctx, tx, now); err != nil {
		return err
	}
	return tx.Commit()
}

// replaceCapped is ReplaceCapped in a transaction that the caller commits.
func replaceCapped(ctx context.Context, tx *sql.Tx, now int64) error {
	same := `l.held = 1 AND json_extract(l.payload, '$.phase') = 'start' AND ` + severeStart + `
		AND json_extract(l.payload, '$.episode') IS NOT NULL AND json_extract(l.payload, '$.episode') = json_extract(s.payload, '$.episode')`
	if _, err := tx.ExecContext(ctx, `DELETE FROM alert_outbox WHERE json_extract(payload, '$.phase') = 'comment' AND id IN (
		SELECT c.id FROM alert_outbox l JOIN alert_outbox s ON `+sameAlert+` JOIN alert_outbox c ON c.channel = l.channel
			AND json_extract(c.payload, '$.cluster') = json_extract(l.payload, '$.cluster')
			AND json_extract(c.payload, '$.id') = json_extract(l.payload, '$.id')
			AND c.id > l.id AND c.id < s.id AND json_extract(c.payload, '$.episode') = json_extract(l.payload, '$.episode')
		WHERE `+same+`)`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM alert_outbox WHERE id IN (
		SELECT l.id FROM alert_outbox l JOIN alert_outbox s ON `+sameAlert+` WHERE `+same+`)`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE alert_outbox SET held = 0, next_at = ? WHERE id IN (
		SELECT l.id FROM alert_outbox l JOIN alert_outbox s ON `+sameAlert+` WHERE l.held = 1 AND `+severeStart+`)`, now); err != nil {
		return err
	}
	return nil
}

// SevereBehind says whether a severe start of the same alert is queued after the line id: the line leaves before
// that start, outside the cap.
func (s *Store) SevereBehind(ctx context.Context, id int64) (bool, error) {
	var n int
	err := s.rdb.QueryRowContext(ctx, `SELECT count(*) FROM alert_outbox l JOIN alert_outbox s ON `+sameAlert+` WHERE l.id = ? AND `+severeStart, id).Scan(&n)
	return n > 0, err
}

// TakeCapped makes the digest of what a channel kept for one cluster, in one transaction: the lines kept by the
// cap that are due at now (ms) and every other line of the alerts they are about (what followed a kept start)
// go to build, in the order of the queue, and leave it; the payload that build returns enters the queue, due now.
// build failing, or any write, leaves the queue as it was. It says how many lines it took (0: no digest).
func (s *Store) TakeCapped(ctx context.Context, channel, cluster string, now int64, build func([]Outgoing) ([]byte, error)) (int, error) {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()                                 // no effect after the commit
	if err := replaceCapped(ctx, tx, now); err != nil { // a severe start that entered since the last round does not go in the digest
		return 0, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, payload, tries, held, next_at, coalesce(json_extract(payload, '$.id'), '')
		FROM alert_outbox WHERE channel = ? AND coalesce(json_extract(payload, '$.cluster'), '') = ? ORDER BY id`, channel, cluster)
	if err != nil {
		return 0, err
	}
	type line struct {
		o     Outgoing
		due   bool
		alert string
	}
	var all []line
	kept := map[string]bool{} // the alerts that have a line kept and due
	for rows.Next() {
		var l line
		var payload string
		var held, next int64
		if err := rows.Scan(&l.o.ID, &payload, &l.o.Tries, &held, &next, &l.alert); err != nil {
			rows.Close()
			return 0, err
		}
		l.o.Channel, l.o.Payload, l.o.Held = channel, []byte(payload), held == 1
		if l.o.Held {
			l.o.NextAt = next
		}
		l.due = l.o.Held && next <= now
		if l.due {
			kept[l.alert] = true
		}
		all = append(all, l)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	var taken []Outgoing
	for _, l := range all {
		if l.due || (kept[l.alert] && l.alert != "") {
			taken = append(taken, l.o)
		}
	}
	if len(taken) == 0 {
		return 0, tx.Commit() // what replaced stays replaced
	}
	payload, err := build(taken)
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO alert_outbox(channel, payload, next_at) VALUES (?,?,?)`, channel, string(payload), now); err != nil {
		return 0, err
	}
	for _, o := range taken {
		if _, err := tx.ExecContext(ctx, `DELETE FROM alert_outbox WHERE id = ?`, o.ID); err != nil {
			return 0, err
		}
	}
	return len(taken), tx.Commit()
}

// CappedDue lists the channels and clusters that have lines kept by the cap that are due at now (ms): each is
// the digest of one channel for one cluster.
func (s *Store) CappedDue(ctx context.Context, now int64) (out [][2]string, err error) {
	err = queryRows(ctx, s.rdb, `SELECT DISTINCT channel, coalesce(json_extract(payload, '$.cluster'), '') FROM alert_outbox
		WHERE held = 1 AND next_at <= ? ORDER BY 1, 2`, []any{now}, func(r *sql.Rows) error {
		var p [2]string
		if err := r.Scan(&p[0], &p[1]); err != nil {
			return err
		}
		out = append(out, p)
		return nil
	})
	return
}

// ClosedEpisodes says which of the episodes are over now.
func (s *Store) ClosedEpisodes(ctx context.Context, episodes []int64) (map[int64]bool, error) {
	out := map[int64]bool{}
	if len(episodes) == 0 {
		return out, nil
	}
	ids, err := json.Marshal(episodes)
	if err != nil {
		return nil, err
	}
	err = queryRows(ctx, s.rdb, `SELECT id FROM alert_episode WHERE closed_ms != 0 AND id IN (SELECT value FROM json_each(?))`, []any{string(ids)}, func(r *sql.Rows) error {
		var id int64
		if err := r.Scan(&id); err != nil {
			return err
		}
		out[id] = true
		return nil
	})
	return out, err
}
