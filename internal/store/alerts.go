package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// Alert is a problem being followed. It lives in the meta database, so that a
// restart neither forgets nor repeats what was sent.
type Alert struct {
	Cluster  string    `json:"cluster"`
	ID       string    `json:"id"`
	Kind     string    `json:"kind"`
	Severity string    `json:"severity"`
	Subject  string    `json:"subject,omitempty"`
	Items    []string  `json:"items,omitempty"`
	Total    int       `json:"total"`
	Since    int64     `json:"since"`
	Notified int64     `json:"notified,omitempty"` // when its last start was sent
	Gone     int64     `json:"gone,omitempty"`     // first seen absent
	Told     Told      `json:"-"`                  // what the notifications said
	Worse    int64     `json:"-"`                  // since when it shows more than that
	Link     AlertLink `json:"-"`                  // what ties it to a root alert, or what a root keeps
	// Diagnosis is joined when the alert is confirmed, Comment follows it when the
	// assistant is configured. Each is nil until it exists.
	Diagnosis *Diagnosis `json:"diagnosis,omitempty"`
	Comment   *Comment   `json:"comment,omitempty"`
}

// AlertLink is what the engine keeps of the correlation of an alert, written with it (alert.link).
type AlertLink struct {
	Brokers  []int32  `json:"brokers,omitempty"`   // of a root, kept when it leaves the reading (succession)
	Channels []string `json:"channels,omitempty"`  // of a root: the channels its start was queued on
	Opened   int64    `json:"opened,omitempty"`    // of a root: the opening of the first one of its succession
	Root     string   `json:"root,omitempty"`      // of a linked alert: the id of its root
	Episode  int64    `json:"episode,omitempty"`   // the episode of that root
	Touch    int      `json:"touch,omitempty"`     // objects that touch the root
	Of       int      `json:"of,omitempty"`        // objects of the alert
	At       int64    `json:"at,omitempty"`        // when it was linked
	Held     []string `json:"held,omitempty"`      // channels that received no start of it
	HeldMore []string `json:"held_more,omitempty"` // channels whose growth alone is held
	Heard    *Told    `json:"heard,omitempty"`     // what the channels of HeldMore were told, at the earliest
	Seen     int64    `json:"seen,omitempty"`      // the last pass that saw the problem
	Stop     int64    `json:"stop,omitempty"`      // a stop of Koncierge hid its end: the pass it is closed at, as an end not known
	Mute     int      `json:"mute,omitempty"`      // objects of the alert that are no longer measured, at the last pass
	MuteAll  bool     `json:"mute_all,omitempty"`  // none of them is measured
	MuteAt   int64    `json:"mute_at,omitempty"`   // the last measure of those objects, when known
}

// IsZero says that nothing is kept: such a link is written as an empty string.
func (l AlertLink) IsZero() bool {
	return len(l.Brokers) == 0 && len(l.Channels) == 0 && l.Opened == 0 && l.Root == "" && l.Episode == 0 &&
		l.Touch == 0 && l.Of == 0 && l.At == 0 && len(l.Held) == 0 && len(l.HeldMore) == 0 && l.Heard == nil &&
		l.Seen == 0 && l.Stop == 0 && l.Mute == 0 && !l.MuteAll && l.MuteAt == 0
}

func (l AlertLink) encode() (string, error) {
	if l.IsZero() {
		return "", nil
	}
	b, err := json.Marshal(l)
	return string(b), err
}

// Diagnosis is what Koncierge knows of an alert when it opens, without a model:
// one line, the figures behind it and the screens to look at. Paths are those of
// the web interface.
type Diagnosis struct {
	Summary string `json:"summary,omitempty"`
	Facts   []Fact `json:"facts,omitempty"`
	Links   []Link `json:"links,omitempty"`
	// Unavailable says that the diagnosis did not finish in time: the alert was
	// notified without it.
	Unavailable bool `json:"unavailable,omitempty"`
	// Plain is, for a threshold that is crossed, what the clear text of a message says in its place: the summary and the
	// figures in the words and the formats of the mail, without the rule. Not kept.
	Plain *Plain `json:"-"`
}

// Plain is the summary and the figures of a diagnosis, said for people (see Diagnosis.Plain).
type Plain struct {
	Summary string `json:"summary,omitempty"`
	Facts   []Fact `json:"facts,omitempty"`
}

// Fact is a labelled figure of a diagnosis, with the screen it comes from.
type Fact struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Link  string `json:"link,omitempty"`
}

// Link is a screen of the web interface.
type Link struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

// Comment is what the assistant said of an alert: its text in Markdown, whose
// links lead to screens, the model that wrote it and when. Pending says that it
// is being written.
type Comment struct {
	Text    string `json:"text,omitempty"`
	Model   string `json:"model"`
	At      int64  `json:"at,omitempty"`
	Links   []Link `json:"links,omitempty"`
	Pending bool   `json:"pending,omitempty"`
}

// Told is what the notifications of an alert said: what goes beyond it rings.
// Teams are those that heard a start, which hear the end and the comment too,
// whatever the objects left in the alert by then.
type Told struct {
	Severity string   `json:"severity"`
	Total    int      `json:"total"`
	Items    []string `json:"items,omitempty"`
	Teams    []string `json:"teams,omitempty"`
}

// Alerts lists the alerts of a cluster, or of every cluster, oldest first.
func (s *Store) Alerts(ctx context.Context, cluster string) ([]Alert, error) {
	q := `SELECT cluster, id, kind, severity, subject, coalesce(items, ''), total, since, notified, gone, coalesce(told, ''), worse,
		coalesce(diagnosis, ''), coalesce(comment, ''), coalesce(link, '') FROM alert`
	var args []any
	if cluster != "" {
		q += ` WHERE cluster = ?`
		args = append(args, cluster)
	}
	out := []Alert{}
	err := queryRows(ctx, s.rdb, q+` ORDER BY since, id`, args, func(r *sql.Rows) error {
		var a Alert
		var items, told, diagnosis, comment, link string
		if err := r.Scan(&a.Cluster, &a.ID, &a.Kind, &a.Severity, &a.Subject, &items, &a.Total, &a.Since, &a.Notified, &a.Gone, &told, &a.Worse, &diagnosis, &comment, &link); err != nil {
			return err
		}
		if items != "" {
			if err := json.Unmarshal([]byte(items), &a.Items); err != nil {
				return err
			}
		}
		if told != "" {
			if err := json.Unmarshal([]byte(told), &a.Told); err != nil {
				return err
			}
		}
		if diagnosis != "" {
			if err := json.Unmarshal([]byte(diagnosis), &a.Diagnosis); err != nil {
				return err
			}
		}
		if comment != "" {
			if err := json.Unmarshal([]byte(comment), &a.Comment); err != nil {
				return err
			}
		}
		if link != "" {
			if err := json.Unmarshal([]byte(link), &a.Link); err != nil {
				return err
			}
		}
		out = append(out, a)
		return nil
	})
	return out, err
}

// execer runs a statement on the database or in a transaction.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// PutAlert creates or updates an alert. Its diagnosis is written with it; its
// comment is not: the assistant writes it on its own time, and an update of the
// alert read before must not take it back (SetComment).
func (s *Store) PutAlert(ctx context.Context, a Alert) error { return putAlert(ctx, s.Meta, a) }

func putAlert(ctx context.Context, x execer, a Alert) error {
	items, err := json.Marshal(a.Items)
	if err != nil {
		return err
	}
	told, err := json.Marshal(a.Told)
	if err != nil {
		return err
	}
	link, err := a.Link.encode()
	if err != nil {
		return err
	}
	var diagnosis any
	if a.Diagnosis != nil {
		b, err := json.Marshal(a.Diagnosis)
		if err != nil {
			return err
		}
		diagnosis = string(b)
	}
	_, err = x.ExecContext(ctx, `INSERT INTO alert(cluster, id, kind, severity, subject, items, total, since, notified, gone, told, worse, diagnosis, link) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT (cluster, id) DO UPDATE SET severity = excluded.severity, subject = excluded.subject, items = excluded.items,
		total = excluded.total, notified = excluded.notified, gone = excluded.gone, told = excluded.told, worse = excluded.worse,
		diagnosis = excluded.diagnosis, link = excluded.link`,
		a.Cluster, a.ID, a.Kind, a.Severity, a.Subject, string(items), a.Total, a.Since, a.Notified, a.Gone, string(told), a.Worse, diagnosis, link)
	return err
}

// SetComment writes the comment of an alert, or takes it away with nil. The
// alert is the one first seen at since: one that ended, or ended and began again,
// is not commented. It says whether the comment was written.
func (s *Store) SetComment(ctx context.Context, cluster, id string, since int64, c *Comment) (bool, error) {
	var comment any
	if c != nil {
		b, err := json.Marshal(c)
		if err != nil {
			return false, err
		}
		comment = string(b)
	}
	res, err := s.Meta.ExecContext(ctx, `UPDATE alert SET comment = ? WHERE cluster = ? AND id = ? AND since = ?`, comment, cluster, id, since)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ClearPendingComments forgets the comments that were being written: a restart
// leaves none to finish them.
func (s *Store) ClearPendingComments(ctx context.Context) error {
	_, err := s.Meta.ExecContext(ctx, `UPDATE alert SET comment = NULL WHERE json_extract(comment, '$.pending') = 1`)
	return err
}

// DeleteAlert forgets an alert.
func (s *Store) DeleteAlert(ctx context.Context, cluster, id string) error {
	return deleteAlert(ctx, s.Meta, cluster, id, s.clock.Now().UnixMilli())
}

// ClosedByRuleCut is the closed_by of an episode whose rule was cut while it was going on.
const ClosedByRuleCut = "rule_cut"

// ClosedByEndUnknown is the closed_by of an episode whose problem went away while Koncierge was stopped: its end is somewhere
// between its last pass and the first one after the stop, and the episode closes at the first date.
const ClosedByEndUnknown = "end_unknown"

// RetireAlert forgets an alert whose rule was cut, and closes its episode as such (ClosedByRuleCut), in
// one transaction that puts nothing in the outbox: no channel hears of it, not even the end of a problem
// whose start was told. It says whether there was an alert.
func (s *Store) RetireAlert(ctx context.Context, cluster, id string) (bool, error) {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM alert WHERE cluster = ? AND id = ?`, cluster, id).Scan(&n); err != nil {
		return false, err
	}
	if err := closeAlert(ctx, tx, cluster, id, s.clock.Now().UnixMilli(), ClosedByRuleCut); err != nil {
		return false, err
	}
	return n > 0, tx.Commit()
}

// deleteAlert forgets an alert and closes its episode, in the same statements: the episode keeps what the
// row held (objects, count, diagnosis, comment) and closes when the problem was first seen absent, or at
// now. A comment still being written is not kept.
func deleteAlert(ctx context.Context, x execer, cluster, id string, now int64) error {
	return closeAlert(ctx, x, cluster, id, now, "")
}

// closeAlert is deleteAlert, the episode saying how it closed.
func closeAlert(ctx context.Context, x execer, cluster, id string, now int64, closedBy string) error {
	if _, err := x.ExecContext(ctx, `UPDATE alert_episode SET
			closed_by = ?,
			closed_ms = max(opened_ms, coalesce((SELECT nullif(gone, 0) FROM alert WHERE cluster = ? AND id = ?), ?)),
			items = coalesce((SELECT items FROM alert WHERE cluster = ? AND id = ?), items),
			total = coalesce((SELECT total FROM alert WHERE cluster = ? AND id = ?), 0),
			diagnosis = coalesce((SELECT diagnosis FROM alert WHERE cluster = ? AND id = ?), diagnosis),
			comment = coalesce((SELECT CASE WHEN json_extract(comment, '$.pending') = 1 THEN NULL ELSE comment END FROM alert WHERE cluster = ? AND id = ?), comment)
		WHERE cluster = ? AND alert = ? AND closed_ms = 0`,
		closedBy, cluster, id, now, cluster, id, cluster, id, cluster, id, cluster, id, cluster, id); err != nil {
		return err
	}
	_, err := x.ExecContext(ctx, `DELETE FROM alert WHERE cluster = ? AND id = ?`, cluster, id)
	return err
}

// Silence stops the notifications of a cluster until a date, or of one kind
// of problem or one object of it.
type Silence struct {
	ID      int64  `json:"id"`
	Cluster string `json:"cluster"`
	Object  string `json:"object,omitempty"`
	Until   int64  `json:"until"`
	Author  string `json:"author"`
	Reason  string `json:"reason,omitempty"`
	Created int64  `json:"created"`
}

// Silences lists the silences still running at now, of a cluster or of all.
func (s *Store) Silences(ctx context.Context, cluster string, now int64) ([]Silence, error) {
	q := `SELECT id, cluster, object, until, author, reason, created FROM alert_silence WHERE until > ?`
	args := []any{now}
	if cluster != "" {
		q += ` AND cluster = ?`
		args = append(args, cluster)
	}
	out := []Silence{}
	err := queryRows(ctx, s.rdb, q+` ORDER BY until`, args, func(r *sql.Rows) error {
		var v Silence
		if err := r.Scan(&v.ID, &v.Cluster, &v.Object, &v.Until, &v.Author, &v.Reason, &v.Created); err != nil {
			return err
		}
		out = append(out, v)
		return nil
	})
	return out, err
}

// AddSilence records a silence and gives its id.
func (s *Store) AddSilence(ctx context.Context, v Silence) (int64, error) {
	res, err := s.Meta.ExecContext(ctx, `INSERT INTO alert_silence(cluster, object, until, author, reason, created) VALUES (?,?,?,?,?,?)`,
		v.Cluster, v.Object, v.Until, v.Author, v.Reason, s.clock.Now().UnixMilli())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// SilenceCluster says which cluster a silence is on, ErrNotFound when it is gone.
func (s *Store) SilenceCluster(ctx context.Context, id int64) (string, error) {
	var cluster string
	err := s.rdb.QueryRowContext(ctx, `SELECT cluster FROM alert_silence WHERE id = ?`, id).Scan(&cluster)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return cluster, err
}

// LiftSilence ends a running silence now: it stays in the history until the retention forgets it.
// ErrNotFound when it is gone or already over.
func (s *Store) LiftSilence(ctx context.Context, id int64) error {
	now := s.clock.Now().UnixMilli()
	res, err := s.Meta.ExecContext(ctx, `UPDATE alert_silence SET until = ? WHERE id = ? AND until > ?`, now, id, now)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

// SilencesBetween lists the silences that ran at some instant of the period from..to (ms), over or not, of the
// clusters (all when none is named), oldest first.
func (s *Store) SilencesBetween(ctx context.Context, clusters []string, from, to int64) ([]Silence, error) {
	f, args := clusterFilter(clusters)
	out := []Silence{}
	err := queryRows(ctx, s.rdb, `SELECT e.id, e.cluster, e.object, e.until, e.author, e.reason, e.created FROM alert_silence e WHERE `+f+
		` AND e.until > ? AND e.created < ? ORDER BY e.created, e.id`, append(args, from, to), func(r *sql.Rows) error {
		var v Silence
		if err := r.Scan(&v.ID, &v.Cluster, &v.Object, &v.Until, &v.Author, &v.Reason, &v.Created); err != nil {
			return err
		}
		out = append(out, v)
		return nil
	})
	return out, err
}

// Outgoing is a notification waiting to be sent on one channel.
type Outgoing struct {
	ID      int64
	Channel string
	Payload []byte
	Tries   int
	Held    bool  // kept by the cap (set by TakeCapped only)
	NextAt  int64 // the end of the hour of a kept line (set by TakeCapped only)
}

// Notify records a phase of an alert in the journal the export reads, and adds
// the notification for each channel, in one transaction: with no channel the
// phase is still journaled, and a failure leaves neither behind.
func (s *Store) Notify(ctx context.Context, cluster string, channels []string, payload []byte, at int64) error {
	return s.notify(ctx, cluster, channels, payload, at, nil)
}

// Enqueue adds a notification to the outbox of each channel, with nothing in the journal that the export
// reads: for a message that is about no alert (a request of approval).
func (s *Store) Enqueue(ctx context.Context, channels []string, payload []byte, at int64) error {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, ch := range channels {
		if _, err := tx.ExecContext(ctx, `INSERT INTO alert_outbox(channel, payload, next_at) VALUES (?,?,?)`, ch, string(payload), at); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// NotifyAlert is Notify and the write of the alert the phase is about (PutAlert),
// in the same transaction: a stop between the two would either send the phase
// again, the alert not being marked told, or mark it told without the phase.
func (s *Store) NotifyAlert(ctx context.Context, a Alert, channels []string, payload []byte, at int64) error {
	return s.notify(ctx, a.Cluster, channels, payload, at, func(tx *sql.Tx) error {
		if err := putAlert(ctx, tx, a); err != nil {
			return err
		}
		// The first start of an episode says when its first message was queued: not while everything is held
		// (a linked alert with a channel held and none served; with no channel configured, nothing is held).
		if len(channels) == 0 && a.Link.Root != "" && len(a.Link.Held) > 0 {
			return nil
		}
		return markNotified(ctx, tx, a.Cluster, a.ID, at)
	})
}

func markNotified(ctx context.Context, x execer, cluster, id string, at int64) error {
	_, err := x.ExecContext(ctx, `UPDATE alert_episode SET notified_ms = ? WHERE cluster = ? AND alert = ? AND closed_ms = 0 AND notified_ms = 0`, at, cluster, id)
	return err
}

// ReleaseAlert queues, on channels, the start of an alert that was held, and writes the alert (its link
// changed), in one transaction. Nothing is added to the journal that the export reads: the alert was
// written there when it opened. The episode dates its first message if it had none.
func (s *Store) ReleaseAlert(ctx context.Context, a Alert, channels []string, payload []byte, at int64) error {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, ch := range channels {
		if _, err := tx.ExecContext(ctx, `INSERT INTO alert_outbox(channel, payload, next_at) VALUES (?,?,?)`, ch, string(payload), at); err != nil {
			return err
		}
	}
	if err := putAlert(ctx, tx, a); err != nil {
		return err
	}
	if len(channels) > 0 {
		if err := markNotified(ctx, tx, a.Cluster, a.ID, at); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// StartStands says whether the start of an episode is received on a channel, or still waits in its queue.
// A start kept by the cap stands in the digest that took it, while that digest is queued. A start given up
// (tries spent, refused for good) or dropped with its channel is neither. An empty channel asks about any.
func (s *Store) StartStands(ctx context.Context, episode int64, channel string) (bool, error) {
	var n int
	err := s.rdb.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM alert_delivery WHERE episode = ?1 AND (?2 = '' OR channel = ?2) AND first_ms != 0) +
		(SELECT count(*) FROM alert_episode e JOIN alert_outbox o ON (?2 = '' OR o.channel = ?2)
			AND json_extract(o.payload, '$.cluster') = e.cluster AND json_extract(o.payload, '$.id') = e.alert
			WHERE e.id = ?1 AND json_extract(o.payload, '$.phase') = 'start'
			AND coalesce(json_extract(o.payload, '$.episode'), e.id) = e.id) +
		(SELECT count(*) FROM alert_outbox o JOIN alert_episode e ON e.id = ?1 WHERE (?2 = '' OR o.channel = ?2)
			AND json_extract(o.payload, '$.cluster') = e.cluster AND json_extract(o.payload, '$.id') = 'digest'
			AND json_extract(o.payload, '$.phase') = 'digest'
			AND EXISTS (SELECT 1 FROM json_each(o.payload, '$.digest.list') j WHERE json_extract(j.value, '$.episode') = ?1))`, episode, channel).Scan(&n)
	return n > 0, err
}

// NotifyEnd is Notify and the removal of the alert whose end it tells (DeleteAlert),
// in the same transaction, for the same reason.
func (s *Store) NotifyEnd(ctx context.Context, cluster, id string, channels []string, payload []byte, at int64) error {
	return s.NotifyEndAs(ctx, cluster, id, channels, payload, at, "")
}

// NotifyEndAs is NotifyEnd, the episode saying how it closed (ClosedByEndUnknown).
func (s *Store) NotifyEndAs(ctx context.Context, cluster, id string, channels []string, payload []byte, at int64, closedBy string) error {
	return s.notify(ctx, cluster, channels, payload, at, func(tx *sql.Tx) error { return closeAlert(ctx, tx, cluster, id, at, closedBy) })
}

func (s *Store) notify(ctx context.Context, cluster string, channels []string, payload []byte, at int64, with func(*sql.Tx) error) error {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // no effect after the commit
	if _, err := tx.ExecContext(ctx, `INSERT INTO alert_event(ts, cluster, payload) VALUES (?,?,?)`, at, cluster, string(payload)); err != nil {
		return err
	}
	for _, ch := range channels {
		if _, err := tx.ExecContext(ctx, `INSERT INTO alert_outbox(channel, payload, next_at) VALUES (?,?,?)`, ch, string(payload), at); err != nil {
			return err
		}
	}
	if with != nil {
		if err := with(tx); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// dueQuery is the reading of Due: the earlier notifications of an alert on
// a channel are found through alert_outbox_alert, whose expressions it names
// as the index does.
const dueQuery = `SELECT id, channel, payload, tries FROM (SELECT o.id, o.channel, o.payload, o.tries, ROW_NUMBER() OVER (PARTITION BY o.channel ORDER BY o.id) AS rn FROM alert_outbox o WHERE next_at <= ? AND NOT EXISTS (
		SELECT 1 FROM alert_outbox w WHERE w.channel = o.channel
			AND json_extract(w.payload, '$.cluster') = json_extract(o.payload, '$.cluster')
			AND json_extract(w.payload, '$.id') = json_extract(o.payload, '$.id')
			AND w.id < o.id AND w.next_at > ?
			AND NOT (w.held = 1 AND json_extract(o.payload, '$.severity') = 'severe' AND json_extract(o.payload, '$.phase') IN ('end', 'event')) -- a severe end or event does not wait for the end of the hour; a start or a comment keeps the order
	)) WHERE rn <= ? ORDER BY id`

// Due lists what is to be sent at now, oldest first, at most limit lines by channel. A notification waiting for
// its next try holds the later ones of its alert: a channel gets them in order.
func (s *Store) Due(ctx context.Context, now int64, limit int) ([]Outgoing, error) {
	var out []Outgoing
	err := queryRows(ctx, s.rdb, dueQuery, []any{now, now, limit}, func(r *sql.Rows) error {
		var o Outgoing
		var payload string
		if err := r.Scan(&o.ID, &o.Channel, &payload, &o.Tries); err != nil {
			return err
		}
		o.Payload = []byte(payload)
		out = append(out, o)
		return nil
	})
	return out, err
}

// ChannelsWaiting lists the channels that have a line in the outbox, due or not.
func (s *Store) ChannelsWaiting(ctx context.Context) ([]string, error) {
	var out []string
	err := queryRows(ctx, s.rdb, `SELECT DISTINCT channel FROM alert_outbox ORDER BY channel`, nil, func(r *sql.Rows) error {
		var c string
		if err := r.Scan(&c); err != nil {
			return err
		}
		out = append(out, c)
		return nil
	})
	return out, err
}

// ChannelLines returns every line of a channel, due or not, by id.
func (s *Store) ChannelLines(ctx context.Context, channel string) ([]Outgoing, error) {
	var out []Outgoing
	err := queryRows(ctx, s.rdb, `SELECT id, channel, payload, tries FROM alert_outbox WHERE channel = ? ORDER BY id`, []any{channel}, func(r *sql.Rows) error {
		var o Outgoing
		var payload string
		if err := r.Scan(&o.ID, &o.Channel, &payload, &o.Tries); err != nil {
			return err
		}
		o.Payload = []byte(payload)
		out = append(out, o)
		return nil
	})
	return out, err
}

// DroppedLine is one line of the journal that the removal of lines of a channel writes.
type DroppedLine struct {
	Target  string
	Details any
}

// DropLinesSaying writes the lines of the journal and removes the lines of the channel up to an id in one transaction:
// a failure writes nothing and removes nothing, a stop between the two cannot repeat a line.
func (s *Store) DropLinesSaying(ctx context.Context, actor, action, channel string, upTo int64, said []DroppedLine) error {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, l := range said {
		if err := s.auditOn(ctx, tx, actor, action, l.Target, l.Details); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM alert_outbox WHERE channel = ? AND id <= ?`, channel, upTo); err != nil {
		return err
	}
	return tx.Commit()
}

// Postpone keeps a notification for another try.
func (s *Store) Postpone(ctx context.Context, id int64, tries int, next int64) error {
	_, err := s.Meta.ExecContext(ctx, `UPDATE alert_outbox SET tries = ?, next_at = ? WHERE id = ?`, tries, next, id)
	return err
}

// Sent forgets a notification.
func (s *Store) Sent(ctx context.Context, id int64) error {
	_, err := s.Meta.ExecContext(ctx, `DELETE FROM alert_outbox WHERE id = ?`, id)
	return err
}

// LostMessage is a message that no alert keeps the failure of (an approval, an event) and that was given up.
type LostMessage struct {
	Cluster string
	Kind    string // approval or event
	Title   string
	Channel string
	At      int64
	Reason  string // the class of the failure
	Tries   int
	// Approval names the request of a message of kind approval; absent for an event and for the abandons written before it was kept.
	Approval *LostApproval
}

// LostApproval is the request that a message given up was about.
type LostApproval struct {
	ID     int64  `json:"id"`
	State  string `json:"state"`
	Kind   string `json:"kind"`
	Target string `json:"target"`
	// Unknown: Kafka did not answer on a request that was run; absent when false and for the abandons written before it was kept.
	Unknown bool `json:"unknown,omitempty"`
}

func approvalOf(raw string) *LostApproval {
	if raw == "" {
		return nil
	}
	var a LostApproval
	if json.Unmarshal([]byte(raw), &a) != nil {
		return nil
	}
	return &a
}

// LostMessages lists the messages given up in the period for the clusters named, the last first, limit at most; none
// named reads nothing. The trail of the audit keeps them: only a failure that gave up says what was lost.
func (s *Store) LostMessages(ctx context.Context, clusters []string, from, to int64, limit int) ([]LostMessage, error) {
	out := []LostMessage{}
	if len(clusters) == 0 {
		return out, nil
	}
	args := []any{}
	for _, c := range clusters {
		args = append(args, c)
	}
	args = append(args, from, to, limit)
	err := queryRows(ctx, s.rdb, `SELECT cluster, ts, json_extract(details, '$.lost'), coalesce(json_extract(details, '$.title'), ''),
			coalesce(json_extract(details, '$.channel'), ''), coalesce(json_extract(details, '$.reason'), ''), coalesce(json_extract(details, '$.tries'), 0),
			coalesce(json_extract(details, '$.approval'), '')
		FROM audit
		WHERE cluster IN (?`+strings.Repeat(",?", len(clusters)-1)+`) AND ts >= ? AND ts < ? AND action = 'alert.failed'
			AND json_valid(details) AND json_extract(details, '$.lost') IS NOT NULL
		ORDER BY ts DESC, id DESC LIMIT ?`, args, func(r *sql.Rows) error {
		var m LostMessage
		var approval string
		err := r.Scan(&m.Cluster, &m.At, &m.Kind, &m.Title, &m.Channel, &m.Reason, &m.Tries, &approval)
		if err == nil {
			m.Approval = approvalOf(approval)
			out = append(out, m)
		}
		return err
	})
	return out, err
}

// LostChannel is what a channel gave up in the period: how many messages, and the last of them.
type LostChannel struct {
	LostMessage
	N int
}

// LostByChannel counts the messages given up in the period by channel, whatever the list of LostMessages cuts.
func (s *Store) LostByChannel(ctx context.Context, clusters []string, from, to int64) (map[string]LostChannel, error) {
	out := map[string]LostChannel{}
	if len(clusters) == 0 {
		return out, nil
	}
	args := []any{}
	for _, c := range clusters {
		args = append(args, c)
	}
	args = append(args, from, to)
	// The columns that max() does not name are those of the row of the max: the last message of the channel.
	err := queryRows(ctx, s.rdb, `SELECT coalesce(json_extract(details, '$.channel'), '') AS channel, count(*), max(ts), cluster,
			json_extract(details, '$.lost'), coalesce(json_extract(details, '$.title'), ''), coalesce(json_extract(details, '$.reason'), ''),
			coalesce(json_extract(details, '$.tries'), 0), coalesce(json_extract(details, '$.approval'), '')
		FROM audit
		WHERE cluster IN (?`+strings.Repeat(",?", len(clusters)-1)+`) AND ts >= ? AND ts < ? AND action = 'alert.failed'
			AND json_valid(details) AND json_extract(details, '$.lost') IS NOT NULL
		GROUP BY channel`, args, func(r *sql.Rows) error {
		var c LostChannel
		var approval string
		if err := r.Scan(&c.Channel, &c.N, &c.At, &c.Cluster, &c.Kind, &c.Title, &c.Reason, &c.Tries, &approval); err != nil {
			return err
		}
		c.Approval = approvalOf(approval)
		out[c.Channel] = c
		return nil
	})
	return out, err
}
