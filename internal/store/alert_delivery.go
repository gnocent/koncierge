package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

// Delivery is what a channel received of an episode, and how its last sends went.
type Delivery struct {
	Episode    int64  `json:"episode"`
	Channel    string `json:"channel"`
	First      int64  `json:"first"`       // first successful send; 0: never received
	Last       int64  `json:"last"`        // last successful send, a reminder included
	Sent       int    `json:"sent"`        // successful sends, every phase
	Reminders  int    `json:"reminders"`   // successful reminders that named the episode
	ErrorClass string `json:"error"`       // classed reason of the last failure, empty after a success
	ErrorSince int64  `json:"error_since"` // start of the run of failures in progress
}

// Deliveries lists what the channels received of the episodes of the list, by episode.
func (s *Store) Deliveries(ctx context.Context, episodes []int64) (map[int64][]Delivery, error) {
	out := map[int64][]Delivery{}
	if len(episodes) == 0 {
		return out, nil
	}
	args := make([]any, len(episodes))
	for i, id := range episodes {
		args[i] = id
	}
	q := `SELECT episode, channel, first_ms, last_ms, sent, reminders, error_class, error_ms FROM alert_delivery WHERE episode IN (?` +
		strings.Repeat(",?", len(episodes)-1) + `) ORDER BY episode, channel`
	err := queryRows(ctx, s.rdb, q, args, func(r *sql.Rows) error {
		var d Delivery
		if err := r.Scan(&d.Episode, &d.Channel, &d.First, &d.Last, &d.Sent, &d.Reminders, &d.ErrorClass, &d.ErrorSince); err != nil {
			return err
		}
		out[d.Episode] = append(out[d.Episode], d)
		return nil
	})
	return out, err
}

// Try is the next try of a notification that a channel did not take: when, and how many were made.
type Try struct {
	NextAt int64 `json:"next_at"`
	Tries  int   `json:"tries"`
}

// PendingTries says, by channel, when the notifications of an alert that failed are tried again: the
// soonest of them, and the most tries made. A channel with nothing waiting for a new try is absent.
func (s *Store) PendingTries(ctx context.Context, cluster, alert string) (map[string]Try, error) {
	out := map[string]Try{}
	err := queryRows(ctx, s.rdb, `SELECT channel, min(next_at), max(tries) FROM alert_outbox
		WHERE tries > 0 AND json_extract(payload, '$.cluster') = ? AND json_extract(payload, '$.id') = ? GROUP BY channel`,
		[]any{cluster, alert}, func(r *sql.Rows) error {
			var ch string
			var t Try
			if err := r.Scan(&ch, &t.NextAt, &t.Tries); err != nil {
				return err
			}
			out[ch] = t
			return nil
		})
	return out, err
}

// RecordDelivery notes how a send of a message of an episode to a channel went, at a date (ms): a success
// (class empty) counts it, dates the first one and clears the reason of the failures; a failure keeps the
// reason, and the start of the run of failures. A message of an episode that is gone is not recorded.
func (s *Store) RecordDelivery(ctx context.Context, episode int64, channel string, at int64, class string) error {
	if class == "" {
		_, err := s.Meta.ExecContext(ctx, `INSERT INTO alert_delivery(episode, channel, first_ms, last_ms, sent)
			SELECT id, ?, ?, ?, 1 FROM alert_episode WHERE id = ?
			ON CONFLICT (episode, channel) DO UPDATE SET first_ms = CASE WHEN first_ms = 0 THEN excluded.first_ms ELSE first_ms END,
				last_ms = excluded.last_ms, sent = sent + 1, error_class = '', error_ms = 0`, channel, at, at, episode)
		return err
	}
	_, err := s.Meta.ExecContext(ctx, `INSERT INTO alert_delivery(episode, channel, error_class, error_ms)
		SELECT id, ?, ?, ? FROM alert_episode WHERE id = ?
		ON CONFLICT (episode, channel) DO UPDATE SET error_class = excluded.error_class,
			error_ms = CASE WHEN error_class = '' THEN excluded.error_ms ELSE error_ms END`, channel, class, at, episode)
	return err
}

// ClearDeliveryErrors forgets the failure marked on what a channel received of the episodes of the list: a
// message that will not be sent (a reminder given up) leaves no failure behind. A failure that another
// message still waiting for a new try on the channel carries for the same alert stays.
func (s *Store) ClearDeliveryErrors(ctx context.Context, channel string, episodes []int64) error {
	if len(episodes) == 0 {
		return nil
	}
	args := []any{channel}
	for _, id := range episodes {
		args = append(args, id)
	}
	_, err := s.Meta.ExecContext(ctx, `UPDATE alert_delivery SET error_class = '', error_ms = 0
		WHERE channel = ? AND error_class != '' AND episode IN (?`+strings.Repeat(",?", len(episodes)-1)+`)
		AND NOT EXISTS (SELECT 1 FROM alert_outbox o JOIN alert_episode e ON e.id = alert_delivery.episode
			WHERE o.channel = alert_delivery.channel AND o.tries > 0
			AND json_extract(o.payload, '$.cluster') = e.cluster AND json_extract(o.payload, '$.id') = e.alert)`, args...)
	return err
}

// ChannelState is how a channel stands for the alerts going on: since when its sends fail, why, and how
// many alerts did not reach it at all.
type ChannelState struct {
	Channel string `json:"channel"`
	// FailingSince is the start of the oldest run of failures, ms; 0 when the channel does not fail.
	FailingSince int64 `json:"failing_since"`
	// Reason is the class of the latest failure.
	Reason string `json:"reason"`
	// NotReached counts the alerts going on that the channel never received.
	NotReached int `json:"not_reached"`
}

// ChannelStates gives the state of the channels that fail for an alert going on in the clusters (all when
// none is named), by channel: the alerts of other clusters are not counted.
func (s *Store) ChannelStates(ctx context.Context, clusters []string) (map[string]ChannelState, error) {
	f, args := clusterFilter(clusters)
	out := map[string]ChannelState{}
	latest := map[string]int64{}
	counted := map[[2]any]bool{}
	err := queryRows(ctx, s.rdb, `SELECT d.channel, d.error_class, d.error_ms, d.first_ms, d.episode FROM alert_delivery d
		JOIN alert_episode e ON e.id = d.episode WHERE e.closed_ms = 0 AND d.error_class != '' AND `+f, args, func(r *sql.Rows) error {
		var ch, class string
		var since, first, episode int64
		if err := r.Scan(&ch, &class, &since, &first, &episode); err != nil {
			return err
		}
		st := out[ch]
		st.Channel = ch
		if st.FailingSince == 0 || since < st.FailingSince {
			st.FailingSince = since
		}
		if since >= latest[ch] {
			latest[ch], st.Reason = since, class
		}
		if first == 0 {
			st.NotReached++
			counted[[2]any{ch, episode}] = true
		}
		out[ch] = st
		return nil
	})
	if err != nil {
		return nil, err
	}
	// A digest waiting for a new try: the channel fails for the alerts it names, though none is noted yet. Those
	// counted are the episodes of its list that are open, that the channel never received and that are not
	// counted above (an episode named by two digests counts once).
	q, qargs := `SELECT o.channel, o.fail_ms, o.fail_class, coalesce(je.episode, 0),
			coalesce(e.closed_ms = 0, 0), EXISTS (SELECT 1 FROM alert_delivery d WHERE d.episode = je.episode AND d.channel = o.channel AND d.first_ms != 0)
		FROM alert_outbox o LEFT JOIN (SELECT o2.id AS oid, json_extract(j.value, '$.episode') AS episode FROM alert_outbox o2, json_each(o2.payload, '$.digest.list') j) je ON je.oid = o.id
		LEFT JOIN alert_episode e ON e.id = je.episode
		WHERE o.tries > 0 AND o.fail_class != '' AND json_extract(o.payload, '$.phase') = 'digest'`, []any(nil)
	if len(clusters) > 0 {
		q += ` AND json_extract(o.payload, '$.cluster') IN (?` + strings.Repeat(",?", len(clusters)-1) + `)`
		for _, c := range clusters {
			qargs = append(qargs, c)
		}
	}
	err = queryRows(ctx, s.rdb, q, qargs, func(r *sql.Rows) error {
		var ch, class string
		var since, episode int64
		var open, received bool
		if err := r.Scan(&ch, &since, &class, &episode, &open, &received); err != nil {
			return err
		}
		st := out[ch]
		st.Channel = ch
		if st.FailingSince == 0 || since < st.FailingSince {
			st.FailingSince = since
		}
		if since >= latest[ch] {
			latest[ch], st.Reason = since, class
		}
		key := [2]any{ch, episode}
		if episode != 0 && open && !received && !counted[key] {
			counted[key] = true
			st.NotReached++
		}
		out[ch] = st
		return nil
	})
	return out, err
}

// ClosedFailure counts the closed alerts whose last send on a channel failed: since when (the oldest run of
// failures, ms) and why (the class of the latest).
type ClosedFailure struct {
	N      int    `json:"n"`
	Since  int64  `json:"since"`
	Reason string `json:"reason"`
}

// ClosedFailures gives, by channel, the failures of the episodes of the clusters (all when none is named) closed
// after since: ChannelStates reads those going on only.
func (s *Store) ClosedFailures(ctx context.Context, clusters []string, since int64) (map[string]ClosedFailure, error) {
	f, args := clusterFilter(clusters)
	out := map[string]ClosedFailure{}
	err := queryRows(ctx, s.rdb, `SELECT d.channel, d.error_class, d.error_ms FROM alert_delivery d
		JOIN alert_episode e ON e.id = d.episode WHERE e.closed_ms > ? AND d.error_class != '' AND `+f+` ORDER BY d.error_ms`,
		append([]any{since}, args...), func(r *sql.Rows) error {
			var ch, class string
			var at int64
			if err := r.Scan(&ch, &class, &at); err != nil {
				return err
			}
			c := out[ch]
			if c.N == 0 {
				c.Since = at
			}
			c.N, c.Reason = c.N+1, class
			out[ch] = c
			return nil
		})
	return out, err
}

// FailedTry notes why a line of the queue failed (a digest): the first failure keeps its date.
func (s *Store) FailedTry(ctx context.Context, id, at int64, class string) error {
	_, err := s.Meta.ExecContext(ctx, `UPDATE alert_outbox SET fail_class = ?, fail_ms = CASE WHEN fail_ms = 0 THEN ? ELSE fail_ms END WHERE id = ?`, class, at, id)
	return err
}

// ReminderCandidate is an alert going on that a channel received, that nobody has taken and that is still
// observed: what a reminder lists.
type ReminderCandidate struct {
	Episode   int64
	Alert     Alert // the live row: cluster, id, kind, severity, subject, objects, count, and the diagnosis of a threshold
	Opened    int64
	Last      int64 // the last successful send on the channel, a reminder included
	Reminders int   // the reminders already sent on the channel that named it
}

const candidateColumns = `e.id, e.opened_ms, d.last_ms, d.reminders, a.cluster, a.id, a.kind, a.severity, a.subject, coalesce(a.items, ''), a.total, a.since,
	CASE WHEN a.kind = 'rule_crossed' THEN coalesce(a.diagnosis, '') ELSE '' END
	FROM alert_episode e JOIN alert a ON a.cluster = e.cluster AND a.id = e.alert
	JOIN alert_delivery d ON d.episode = e.id AND d.channel = ?
	WHERE e.closed_ms = 0 AND e.notified_ms != 0 AND e.taken_by = '' AND a.gone = 0 AND d.first_ms != 0`

func scanCandidate(r *sql.Rows) (ReminderCandidate, error) {
	var c ReminderCandidate
	var items, diagnosis string
	if err := r.Scan(&c.Episode, &c.Opened, &c.Last, &c.Reminders, &c.Alert.Cluster, &c.Alert.ID, &c.Alert.Kind, &c.Alert.Severity,
		&c.Alert.Subject, &items, &c.Alert.Total, &c.Alert.Since, &diagnosis); err != nil {
		return c, err
	}
	if items != "" {
		if err := json.Unmarshal([]byte(items), &c.Alert.Items); err != nil {
			return c, err
		}
	}
	if diagnosis != "" {
		if err := json.Unmarshal([]byte(diagnosis), &c.Alert.Diagnosis); err != nil {
			return c, err
		}
	}
	return c, nil
}

// ReminderClusters lists the clusters that have an alert going on.
func (s *Store) ReminderClusters(ctx context.Context) ([]string, error) {
	var out []string
	err := queryRows(ctx, s.rdb, `SELECT DISTINCT cluster FROM alert_episode WHERE closed_ms = 0 AND notified_ms != 0 ORDER BY cluster`, nil, func(r *sql.Rows) error {
		var c string
		if err := r.Scan(&c); err != nil {
			return err
		}
		out = append(out, c)
		return nil
	})
	return out, err
}

// QueueReminder puts one reminder in the outbox of a channel for a cluster, when one is due, in one
// transaction that reads the state it acts on: the alerts going on that the channel received, that nobody
// took and that are still observed, those that skip does not cover (a silence). One of them whose last send
// on the channel is older than every makes the reminder due; it lists all of them (build gives its
// payload). None is queued while the channel still has a reminder waiting for this cluster, so that a
// channel that is down gets one message when it is back, not a pile. It says whether one was queued.
func (s *Store) QueueReminder(ctx context.Context, cluster, channel string, every time.Duration, now int64,
	skip func(Alert) bool, build func([]ReminderCandidate) ([]byte, error)) (bool, error) {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT `+candidateColumns+` AND e.cluster = ? ORDER BY e.opened_ms, e.id`, channel, cluster)
	if err != nil {
		return false, err
	}
	var list []ReminderCandidate
	due, severe := false, false
	for rows.Next() {
		c, err := scanCandidate(rows)
		if err != nil {
			rows.Close()
			return false, err
		}
		if skip != nil && skip(c.Alert) {
			continue
		}
		list = append(list, c)
		severe = severe || c.Alert.Severity == "severe"
		due = due || c.Last <= now-every.Milliseconds()
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return false, err
	}
	rows.Close()
	if !due {
		return false, nil
	}
	var waiting int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM alert_outbox WHERE channel = ? AND json_extract(payload, '$.phase') = 'reminder'
		AND json_extract(payload, '$.cluster') = ?`, channel, cluster).Scan(&waiting); err != nil {
		return false, err
	}
	if waiting > 0 {
		// A reminder kept by the cap does not hold back one that tells of a severe alert: it is replaced.
		if !severe {
			return false, nil
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM alert_outbox WHERE channel = ? AND held = 1 AND json_extract(payload, '$.phase') = 'reminder'
			AND json_extract(payload, '$.cluster') = ?`, channel, cluster)
		if err != nil {
			return false, err
		}
		if n, _ := res.RowsAffected(); int(n) < waiting {
			return false, nil
		}
	}
	payload, err := build(list)
	if err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO alert_outbox(channel, payload, next_at) VALUES (?,?,?)`, channel, string(payload), now); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// StillReminded gives, among the episodes of the list, those that a reminder to the channel may still name:
// going on, received by the channel, not taken, still observed. Read when the reminder is sent, so that
// an alert taken, closed or gone since it was queued does not come in it.
func (s *Store) StillReminded(ctx context.Context, channel string, episodes []int64) ([]ReminderCandidate, error) {
	if len(episodes) == 0 {
		return nil, nil
	}
	args := []any{channel}
	for _, id := range episodes {
		args = append(args, id)
	}
	var out []ReminderCandidate
	err := queryRows(ctx, s.rdb, `SELECT `+candidateColumns+` AND e.id IN (?`+strings.Repeat(",?", len(episodes)-1)+`) ORDER BY e.opened_ms, e.id`, args, func(r *sql.Rows) error {
		c, err := scanCandidate(r)
		if err == nil {
			out = append(out, c)
		}
		return err
	})
	return out, err
}

// RecordReminders notes that a reminder that named the episodes reached the channel, at a date (ms): each
// of them counts one more reminder, and its last send is now, which is where its next reminder is counted from.
func (s *Store) RecordReminders(ctx context.Context, channel string, episodes []int64, at int64) error {
	for _, id := range episodes {
		if _, err := s.Meta.ExecContext(ctx, `UPDATE alert_delivery SET reminders = reminders + 1, sent = sent + 1, last_ms = ?, error_class = '', error_ms = 0
			WHERE episode = ? AND channel = ?`, at, id, channel); err != nil {
			return err
		}
	}
	return nil
}
