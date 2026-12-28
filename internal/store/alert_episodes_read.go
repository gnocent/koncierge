package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"strings"
)

// EpisodeLimit bounds what EpisodesBetween gives.
const EpisodeLimit = 500

// episodeColumns reads an episode; the objects, the count, the diagnosis and the comment of one that is
// still going on are those of its live alert row (the row is joined as a).
const episodeColumns = `e.id, e.cluster, e.alert, e.kind, e.severity, e.subject,
	CASE WHEN e.closed_ms = 0 THEN coalesce(a.items, e.items, '') ELSE coalesce(e.items, '') END,
	CASE WHEN e.closed_ms = 0 THEN coalesce(a.total, 0) ELSE e.total END,
	e.total_peak, e.opened_ms, e.notified_ms, e.closed_ms, e.closed_by, e.root, e.root_touch, e.root_of, e.taken_by, e.taken_ms, e.taken_note,
	CASE WHEN e.closed_ms = 0 THEN coalesce(a.diagnosis, '') ELSE coalesce(e.diagnosis, '') END,
	CASE WHEN e.closed_ms = 0 THEN coalesce(a.comment, '') ELSE coalesce(e.comment, '') END,
	e.measures
	FROM alert_episode e LEFT JOIN alert a ON e.closed_ms = 0 AND a.cluster = e.cluster AND a.id = e.alert`

func scanEpisode(r *sql.Rows) (Episode, error) {
	var e Episode
	var items, diagnosis, comment, measures string
	if err := r.Scan(&e.ID, &e.Cluster, &e.Alert, &e.Kind, &e.Severity, &e.Subject, &items, &e.Total, &e.TotalPeak, &e.Opened, &e.Notified,
		&e.Closed, &e.ClosedBy, &e.Root, &e.RootTouch, &e.RootOf, &e.TakenBy, &e.Taken, &e.TakenNote, &diagnosis, &comment, &measures); err != nil {
		return e, err
	}
	if measures != "" {
		e.Measures = json.RawMessage(measures)
	}
	for _, f := range []struct {
		raw string
		to  any
	}{{items, &e.Items}, {diagnosis, &e.Diagnosis}, {comment, &e.Comment}} {
		if f.raw == "" || f.raw == "null" {
			continue
		}
		if err := json.Unmarshal([]byte(f.raw), f.to); err != nil {
			return e, err
		}
	}
	return e, nil
}

func (s *Store) episodes(ctx context.Context, where string, args []any, tail string) ([]Episode, error) {
	out := []Episode{}
	err := queryRows(ctx, s.rdb, `SELECT `+episodeColumns+` WHERE `+where+tail, args, func(r *sql.Rows) error {
		e, err := scanEpisode(r)
		if err == nil {
			out = append(out, e)
		}
		return err
	})
	return out, err
}

// clusterFilter is the SQL of a choice of clusters, none meaning all of them.
func clusterFilter(clusters []string) (string, []any) {
	if len(clusters) == 0 {
		return "1 = 1", nil
	}
	args := make([]any, len(clusters))
	for i, c := range clusters {
		args[i] = c
	}
	return "e.cluster IN (?" + strings.Repeat(",?", len(clusters)-1) + ")", args
}

// OpenEpisodes lists the episodes going on in the clusters (all when none is named), oldest first.
func (s *Store) OpenEpisodes(ctx context.Context, clusters []string) ([]Episode, error) {
	f, args := clusterFilter(clusters)
	return s.episodes(ctx, "e.closed_ms = 0 AND "+f, args, ` ORDER BY e.opened_ms, e.id`)
}

// EpisodesOpenAt lists the episodes of the clusters (all when none is named) that were going on at at (ms), the
// latest to open first, with no limit.
func (s *Store) EpisodesOpenAt(ctx context.Context, clusters []string, at int64) ([]Episode, error) {
	f, args := clusterFilter(clusters)
	args = append(args, at, at)
	return s.episodes(ctx, f+" AND e.opened_ms < ? AND (e.closed_ms = 0 OR e.closed_ms > ?)", args, ` ORDER BY e.opened_ms DESC, e.id DESC`)
}

// RootEpisodes lists, going on or closed, the episodes named by ids and those of the kinds that opened from..to
// (ms), in the clusters (all when none is named), oldest first.
func (s *Store) RootEpisodes(ctx context.Context, clusters []string, ids []int64, kinds []string, from, to int64) ([]Episode, error) {
	f, args := clusterFilter(clusters)
	var or []string
	if len(ids) > 0 {
		or = append(or, "e.id IN ("+placeholders(len(ids))+")")
		for _, id := range ids {
			args = append(args, id)
		}
	}
	if len(kinds) > 0 {
		or = append(or, "(e.kind IN ("+placeholders(len(kinds))+") AND e.opened_ms BETWEEN ? AND ?)")
		for _, k := range kinds {
			args = append(args, k)
		}
		args = append(args, from, to)
	}
	if len(or) == 0 {
		return []Episode{}, nil
	}
	return s.episodes(ctx, f+" AND ("+strings.Join(or, " OR ")+")", args, ` ORDER BY e.opened_ms, e.id`)
}

// EpisodesBetween lists the episodes that cover some of the period from..to (ms), going on or closed,
// the latest to open first, EpisodeLimit at most.
// EpisodesBetweenMost bounds the episodes of a window: a reading that reaches it may have left some out.
const EpisodesBetweenMost = 500

func (s *Store) EpisodesBetween(ctx context.Context, clusters []string, from, to int64) ([]Episode, error) {
	f, args := clusterFilter(clusters)
	args = append(args, to, from)
	return s.episodes(ctx, f+" AND e.opened_ms < ? AND (e.closed_ms = 0 OR e.closed_ms > ?)", args, ` ORDER BY e.opened_ms DESC, e.id DESC LIMIT `+strconv.Itoa(EpisodesBetweenMost))
}

// EpisodeByID gives an episode, ErrNotFound when there is none (or it was pruned).
func (s *Store) EpisodeByID(ctx context.Context, id int64) (Episode, error) {
	got, err := s.episodes(ctx, "e.id = ?", []any{id}, "")
	if err != nil {
		return Episode{}, err
	}
	if len(got) == 0 {
		return Episode{}, ErrNotFound
	}
	return got[0], nil
}

// EpisodesLinkedTo lists the episodes that were linked to one of the root episodes, oldest first.
func (s *Store) EpisodesLinkedTo(ctx context.Context, roots []int64) ([]Episode, error) {
	if len(roots) == 0 {
		return []Episode{}, nil
	}
	args := make([]any, len(roots))
	for i, id := range roots {
		args[i] = id
	}
	return s.episodes(ctx, "e.root IN (?"+strings.Repeat(",?", len(roots)-1)+")", args, ` ORDER BY e.opened_ms, e.id`)
}

// PruneEpisodes forgets the episodes closed before the date, with who saw them and what a channel
// received of them. It gives how many episodes went.
func (s *Store) PruneEpisodes(ctx context.Context, before int64) (int, error) {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	old := `(SELECT id FROM alert_episode WHERE closed_ms > 0 AND closed_ms < ?)`
	for _, tb := range []string{"alert_seen", "alert_delivery"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+tb+` WHERE episode IN `+old, before); err != nil {
			return 0, err
		}
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM alert_episode WHERE closed_ms > 0 AND closed_ms < ?`, before)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), tx.Commit()
}

// EpisodeDays counts, for each of the kinds, the episodes that opened on each of the days since from (ms), the
// oldest day first: days entries, a day being 24 hours from from. A kind with none has a line of zeros.
func (s *Store) EpisodeDays(ctx context.Context, cluster string, kinds []string, from int64, days int) (map[string][]int, error) {
	out := make(map[string][]int, len(kinds))
	for _, k := range kinds {
		out[k] = make([]int, days)
	}
	if len(kinds) == 0 || days <= 0 {
		return out, nil
	}
	const day = 24 * 3600 * 1000
	args := []any{cluster, from, from + int64(days)*day}
	for _, k := range kinds {
		args = append(args, k)
	}
	q := `SELECT kind, (opened_ms - ?) / 86400000 AS d, count(*) FROM alert_episode WHERE cluster = ? AND opened_ms >= ? AND opened_ms < ?
		AND kind IN (?` + strings.Repeat(",?", len(kinds)-1) + `) GROUP BY kind, d`
	args = append([]any{from}, args...)
	err := queryRows(ctx, s.rdb, q, args, func(r *sql.Rows) error {
		var kind string
		var d, n int
		if err := r.Scan(&kind, &d, &n); err != nil {
			return err
		}
		if d >= 0 && d < days {
			out[kind][d] = n
		}
		return nil
	})
	return out, err
}
