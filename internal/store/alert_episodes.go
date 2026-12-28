package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// Episode is one opening of an alert: from the moment the problem had lasted long enough to the moment
// it was told over (or was seen absent). The live row of the alert is deleted at the end; the episode
// stays 365 days, with what it held.
type Episode struct {
	ID        int64    `json:"id"`
	Cluster   string   `json:"cluster"`
	Alert     string   `json:"alert"`
	Kind      string   `json:"kind"`
	Severity  string   `json:"severity"` // the worst it reached
	Subject   string   `json:"subject,omitempty"`
	Items     []string `json:"items,omitempty"`
	Total     int      `json:"total"`
	TotalPeak int      `json:"total_peak"`
	Opened    int64    `json:"opened"`
	Notified  int64    `json:"notified,omitempty"` // 0: nothing was sent
	Closed    int64    `json:"closed,omitempty"`   // 0: going on
	// Root is the episode of the alert that it was linked to (0: none), RootTouch of RootOf of its objects touching it.
	Root      int64 `json:"root,omitempty"`
	RootTouch int   `json:"root_touch,omitempty"`
	RootOf    int   `json:"root_of,omitempty"`
	// ClosedBy is empty when the problem was no longer there, ClosedByRuleCut when its rule was cut.
	ClosedBy  string `json:"closed_by,omitempty"`
	TakenBy   string `json:"taken_by,omitempty"`
	Taken     int64  `json:"taken,omitempty"`
	TakenNote string `json:"taken_note,omitempty"`
	// Diagnosis and Comment are those of the alert, kept when it closed.
	Diagnosis *Diagnosis `json:"diagnosis,omitempty"`
	Comment   *Comment   `json:"comment,omitempty"`
	// Measures is the worst the episode measured (KeepMeasures), as JSON; nil when nothing was.
	Measures json.RawMessage `json:"measures,omitempty"`
}

// severityRank is the SQL of the rank of a severity, the lower the worse.
func severityRank(col string) string {
	return fmt.Sprintf("(CASE %s WHEN 'severe' THEN 0 WHEN 'warn' THEN 1 ELSE 2 END)", col)
}

// EnsureEpisode makes sure that an alert that has lasted has an open episode, and gives its id. Played at
// each cycle: it opens the episode once, raises the worst severity and the biggest count of objects, and
// gives an episode to an alert opened before the update. a.Since is when the problem was first seen, a.Notified
// when its start was sent (an alert of before the update has it).
func (s *Store) EnsureEpisode(ctx context.Context, a Alert) (int64, error) {
	items, err := json.Marshal(a.Items)
	if err != nil {
		return 0, err
	}
	// A linked alert held on a channel has sent nothing yet: its first message dates the episode (NotifyAlert, ReleaseAlert).
	notified := a.Notified
	if a.Link.Root != "" && len(a.Link.Held) > 0 {
		notified = 0
	}
	var id int64
	err = s.Meta.QueryRowContext(ctx, `INSERT INTO alert_episode(cluster, alert, kind, severity, subject, items, total_peak, opened_ms, notified_ms, root, root_touch, root_of)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT (cluster, alert) WHERE closed_ms = 0 DO UPDATE SET
			severity = CASE WHEN `+severityRank("excluded.severity")+` < `+severityRank("alert_episode.severity")+` THEN excluded.severity ELSE alert_episode.severity END,
			subject = excluded.subject,
			total_peak = max(alert_episode.total_peak, excluded.total_peak),
			root = CASE WHEN excluded.root != 0 THEN excluded.root ELSE alert_episode.root END,
			root_touch = CASE WHEN excluded.root != 0 THEN excluded.root_touch ELSE alert_episode.root_touch END,
			root_of = CASE WHEN excluded.root != 0 THEN excluded.root_of ELSE alert_episode.root_of END
		RETURNING id`, a.Cluster, a.ID, a.Kind, a.Severity, a.Subject, string(items), a.Total, a.Since, notified, a.Link.Episode, a.Link.Touch, a.Link.Of).Scan(&id)
	return id, err
}

// KeepMeasures writes what worse makes of the figures that an episode holds (nil: none), when that changes
// them, the reading and the writing in one transaction.
func (s *Store) KeepMeasures(ctx context.Context, episode int64, worse func(old []byte) []byte) error {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var old string
	if err := tx.QueryRowContext(ctx, `SELECT measures FROM alert_episode WHERE id = ?`, episode).Scan(&old); err != nil {
		return err
	}
	var had []byte
	if old != "" {
		had = []byte(old)
	}
	now := worse(had)
	if string(now) == old {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE alert_episode SET measures = ? WHERE id = ?`, string(now), episode); err != nil {
		return err
	}
	return tx.Commit()
}

// EpisodeOf gives the id of the open episode of an alert, 0 when there is none.
func (s *Store) EpisodeOf(ctx context.Context, cluster, alert string) (int64, error) {
	var id int64
	err := s.rdb.QueryRowContext(ctx, `SELECT id FROM alert_episode WHERE cluster = ? AND alert = ? AND closed_ms = 0`, cluster, alert).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}
