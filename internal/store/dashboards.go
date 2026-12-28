package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
)

// KeepDashboardVersions is the number of versions kept for one person and scope.
const KeepDashboardVersions = 50

// DashboardAuditAction is the audit action of a dashboard save.
const DashboardAuditAction = "dashboard.save"

var dashboardSources = map[string]bool{"assistant": true, "mcp": true, "ui": true, "undo": true}

// DashboardVersion is one saved version of a dashboard document (JSON bytes the store does not read).
type DashboardVersion struct {
	ID     int64
	User   string
	Scope  string // '' for the global board, else a cluster id
	Ts     int64
	Actor  string
	Source string
	Batch  string
	Undoes string
	Parent int64
	Doc    []byte
	Bytes  int
	SHA    string
}

// DashboardWrite says who writes, for which person and scope.
type DashboardWrite struct {
	User, Scope, Actor, Source, Batch string
}

func scanDashboard(r interface{ Scan(...any) error }) (DashboardVersion, error) {
	var v DashboardVersion
	err := r.Scan(&v.ID, &v.User, &v.Scope, &v.Ts, &v.Actor, &v.Source, &v.Batch, &v.Undoes, &v.Parent, &v.Doc, &v.Bytes, &v.SHA)
	return v, err
}

const dashboardCols = `id, user, scope, ts, actor, source, batch, undoes, coalesce(parent, 0), doc, bytes, sha`

// CurrentDashboard returns the newest version for a person and scope: ErrNotFound for none.
func (s *Store) CurrentDashboard(ctx context.Context, user, scope string) (DashboardVersion, error) {
	v, err := scanDashboard(s.rdb.QueryRowContext(ctx, `SELECT `+dashboardCols+` FROM dashboard_version WHERE user = ? AND scope = ? ORDER BY id DESC LIMIT 1`, user, scope))
	if errors.Is(err, sql.ErrNoRows) {
		return DashboardVersion{}, ErrNotFound
	}
	return v, err
}

// UpdateDashboard reads the current document (nil when none), gives it to fn and writes what fn returns as a new version, with its
// audit line, in one transaction (the writer has one connection: concurrent updates run one after the other and lose nothing).
// It then keeps only the newest KeepDashboardVersions versions of the person and scope. An error from fn writes nothing.
func (s *Store) UpdateDashboard(ctx context.Context, w DashboardWrite, fn func(cur []byte) ([]byte, error)) (DashboardVersion, error) {
	return s.writeDashboard(ctx, w, func(_ context.Context, _ *sql.Tx, _ int64, cur []byte) ([]byte, string, error) {
		doc, err := fn(cur)
		return doc, "", err
	})
}

// ErrNothingToUndo says the stack of batches to undo is empty, or that the state before the newest one is no longer kept.
var ErrNothingToUndo = errors.New("nothing to undo")

// UndoDashboard undoes the newest run of contiguous versions of one batch (a version with no batch is a batch of its own). In the
// sequence of versions of the person and scope, an undo version covers the ids first-last it notes in undoes. The top is the newest
// version that is neither an undo nor covered; its run goes down while the previous version is not an undo, not covered and of the
// same batch. The undo writes a new version, source undo, that copies the document of the version before the run (an empty one when
// the run starts the sequence). ErrNothingToUndo, writing nothing, when nothing is left or the version before the run was purged.
func (s *Store) UndoDashboard(ctx context.Context, w DashboardWrite) (DashboardVersion, error) {
	w.Source = "undo"
	return s.writeDashboard(ctx, w, func(ctx context.Context, tx *sql.Tx, parent int64, cur []byte) ([]byte, string, error) {
		rows, err := tx.QueryContext(ctx, `SELECT id, source, batch, undoes, coalesce(parent, 0) FROM dashboard_version WHERE user = ? AND scope = ? ORDER BY id`, w.User, w.Scope)
		if err != nil {
			return nil, "", err
		}
		type ver struct {
			id, parent            int64
			source, batch, undoes string
		}
		var vs []ver
		for rows.Next() {
			var v ver
			if err := rows.Scan(&v.id, &v.source, &v.batch, &v.undoes, &v.parent); err != nil {
				rows.Close()
				return nil, "", err
			}
			vs = append(vs, v)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, "", err
		}
		covered := func(id int64) bool {
			for _, u := range vs {
				var lo, hi int64
				if u.source == "undo" {
					if _, err := fmt.Sscanf(u.undoes, "%d-%d", &lo, &hi); err == nil && id >= lo && id <= hi {
						return true
					}
				}
			}
			return false
		}
		free := func(v ver) bool { return v.source != "undo" && !covered(v.id) }
		top := len(vs) - 1
		for top >= 0 && !free(vs[top]) {
			top--
		}
		if top < 0 {
			return nil, "", ErrNothingToUndo
		}
		first := top
		for first > 0 && free(vs[first-1]) && vs[top].batch != "" && vs[first-1].batch == vs[top].batch {
			first--
		}
		note := fmt.Sprintf("%d-%d", vs[first].id, vs[top].id)
		if first == 0 {
			if vs[0].parent != 0 { // the version before the run was purged
				return nil, "", ErrNothingToUndo
			}
			return []byte{}, note, nil
		}
		var before []byte
		if err := tx.QueryRowContext(ctx, `SELECT doc FROM dashboard_version WHERE id = ?`, vs[first-1].id).Scan(&before); err != nil {
			return nil, "", err
		}
		if before == nil { // an empty document scans as nil, and the column is NOT NULL
			before = []byte{}
		}
		return before, note, nil
	})
}

func (s *Store) writeDashboard(ctx context.Context, w DashboardWrite, fn func(ctx context.Context, tx *sql.Tx, parent int64, cur []byte) ([]byte, string, error)) (DashboardVersion, error) {
	if !dashboardSources[w.Source] {
		return DashboardVersion{}, fmt.Errorf("dashboard source %q: expected assistant, mcp, ui or undo", w.Source)
	}
	if w.User == "" || w.Actor == "" {
		return DashboardVersion{}, errors.New("dashboard version: the user and the actor are required")
	}
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return DashboardVersion{}, err
	}
	defer tx.Rollback() // no effect after the commit
	var parent int64
	var cur []byte
	err = tx.QueryRowContext(ctx, `SELECT id, doc FROM dashboard_version WHERE user = ? AND scope = ? ORDER BY id DESC LIMIT 1`, w.User, w.Scope).Scan(&parent, &cur)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return DashboardVersion{}, err
	}
	doc, undoes, err := fn(ctx, tx, parent, cur)
	if err != nil {
		return DashboardVersion{}, err
	}
	sum := sha256.Sum256(doc)
	v := DashboardVersion{User: w.User, Scope: w.Scope, Ts: s.clock.Now().UnixMilli(), Actor: w.Actor, Source: w.Source, Batch: w.Batch, Undoes: undoes,
		Parent: parent, Doc: doc, Bytes: len(doc), SHA: hex.EncodeToString(sum[:])}
	res, err := tx.ExecContext(ctx, `INSERT INTO dashboard_version(user, scope, ts, actor, source, batch, undoes, parent, doc, bytes, sha) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		v.User, v.Scope, v.Ts, v.Actor, v.Source, v.Batch, v.Undoes, nullInt(parent), v.Doc, v.Bytes, v.SHA)
	if err != nil {
		return DashboardVersion{}, err
	}
	if v.ID, err = res.LastInsertId(); err != nil {
		return DashboardVersion{}, err
	}
	details := map[string]any{"version": v.ID, "source": v.Source, "bytes": v.Bytes}
	if v.Batch != "" {
		details["batch"] = v.Batch
	}
	target := v.Scope
	if target != "" {
		target += "/" // the cluster of an entry is read from what its target holds before the slash
	}
	if err := s.auditOn(ctx, tx, v.Actor, DashboardAuditAction, target, details); err != nil {
		return DashboardVersion{}, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM dashboard_version WHERE user = ? AND scope = ? AND id NOT IN
		(SELECT id FROM dashboard_version WHERE user = ? AND scope = ? ORDER BY id DESC LIMIT ?)`,
		v.User, v.Scope, v.User, v.Scope, KeepDashboardVersions); err != nil {
		return DashboardVersion{}, err
	}
	if err := tx.Commit(); err != nil {
		return DashboardVersion{}, err
	}
	return v, nil
}

// DashboardScopes lists the scopes where a person has a dashboard, in order (” first).
func (s *Store) DashboardScopes(ctx context.Context, user string) ([]string, error) {
	rows, err := s.rdb.QueryContext(ctx, `SELECT DISTINCT scope FROM dashboard_version WHERE user = ? ORDER BY scope`, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var sc string
		if err := rows.Scan(&sc); err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}
