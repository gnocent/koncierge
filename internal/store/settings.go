package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Sources of a version of the settings: what wrote it.
const (
	SettingUI        = "ui"
	SettingImport    = "import"
	SettingRollback  = "rollback"
	SettingMigration = "migration"
)

// SettingsSystem is the actor of a version that nobody saved: the migration of a configuration file.
const SettingsSystem = "system"

// MaxSettingComment bounds the comment of a version, in characters.
const MaxSettingComment = 500

// settingAudit is the action recorded with a version of each source.
var settingAudit = map[string]string{
	SettingUI:        "settings.save",
	SettingImport:    "settings.import",
	SettingRollback:  "settings.rollback",
	SettingMigration: "settings.migrate",
}

// SettingsAuditTarget is the target of the audit lines of the settings: no cluster, so that only
// those who read what has no cluster read them.
const SettingsAuditTarget = "settings"

// SettingVersion is one save of the settings: the text of the YAML of the sections kept in the
// database, as it was written. The text is never a structure written back, so no secret is in it.
type SettingVersion struct {
	ID    int64  `json:"id"`
	Ts    int64  `json:"ts"` // ms
	Actor string `json:"actor"`
	// Source is ui, import, rollback or migration.
	Source string `json:"source"`
	// Parent is the version it was made from (the one a rollback copies), 0 for none.
	Parent int64 `json:"parent,omitempty"`
	// YAML is empty in the lists (SettingVersions): see Bytes.
	YAML      string `json:"yaml,omitempty"`
	Bytes     int    `json:"bytes"`
	SHA       string `json:"sha"`
	Comment   string `json:"comment,omitempty"`
	Confirmed bool   `json:"confirmed"`
}

// ErrSettingConflict is what SaveSetting returns, as a *SettingConflict, when the version the
// caller edited is no longer the current one: a conflict, not a failure.
var ErrSettingConflict = errors.New("the settings were saved by someone else meanwhile")

// SettingConflict says which version is the current one, and who saved it.
type SettingConflict struct {
	Current int64
	By      string
	Ts      int64
}

func (c *SettingConflict) Error() string {
	return fmt.Sprintf("%s: version %d, saved by %s", ErrSettingConflict, c.Current, c.By)
}

// Is makes errors.Is(err, ErrSettingConflict) true.
func (c *SettingConflict) Is(target error) bool { return target == ErrSettingConflict }

// SettingWrite is a version to save.
type SettingWrite struct {
	// YAML is the document, complete: the sections kept in the database as they are written.
	YAML   string
	Actor  string
	Source string
	// BaseVersion is the version the caller worked from: the save fails with a conflict unless
	// it is still the current one (0: there was none).
	BaseVersion int64
	// Parent is the version the new one is made from; BaseVersion when 0. A rollback gives the
	// version it copies.
	Parent  int64
	Comment string
	// Sections are the names of the sections that the version changes: they go to the audit line,
	// with the number of the version, its parent and its hash. Nothing else does: neither the text
	// nor a difference, since every operator reads the audit trail.
	Sections []string
	// Weakened are the kinds of weakening that the save went through with (see config.Weakening): the
	// names of the kinds, never what they are about. They go to the audit line.
	Weakened []string
}

// SaveSetting writes a version of the settings and its line of audit in one transaction: either
// both are there, or neither. It returns ErrSettingConflict (a *SettingConflict) when the current
// version is not w.BaseVersion.
func (s *Store) SaveSetting(ctx context.Context, w SettingWrite) (SettingVersion, error) {
	action, ok := settingAudit[w.Source]
	if !ok {
		return SettingVersion{}, fmt.Errorf("setting source %q: expected ui, import, rollback or migration", w.Source)
	}
	switch {
	case w.Actor == "":
		return SettingVersion{}, errors.New("setting version: the actor is required")
	case !utf8.ValidString(w.YAML) || strings.ContainsRune(w.YAML, 0):
		return SettingVersion{}, errors.New("setting version: the document is not text")
	case utf8.RuneCountInString(w.Comment) > MaxSettingComment:
		return SettingVersion{}, fmt.Errorf("setting version: the comment is longer than %d characters", MaxSettingComment)
	case strings.IndexFunc(w.Comment, unicode.IsControl) >= 0:
		return SettingVersion{}, errors.New("setting version: the comment has a control character")
	}
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return SettingVersion{}, err
	}
	defer tx.Rollback() // no effect after the commit
	var cur int64
	if err := tx.QueryRowContext(ctx, `SELECT coalesce(max(id), 0) FROM setting_version`).Scan(&cur); err != nil {
		return SettingVersion{}, err
	}
	if cur != w.BaseVersion {
		c := &SettingConflict{Current: cur}
		if err := tx.QueryRowContext(ctx, `SELECT actor, ts FROM setting_version WHERE id = ?`, cur).Scan(&c.By, &c.Ts); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return SettingVersion{}, err
		}
		return SettingVersion{}, c
	}
	parent := w.Parent
	if parent == 0 {
		parent = w.BaseVersion
	}
	if parent != 0 {
		var one int
		if err := tx.QueryRowContext(ctx, `SELECT 1 FROM setting_version WHERE id = ?`, parent).Scan(&one); errors.Is(err, sql.ErrNoRows) {
			return SettingVersion{}, fmt.Errorf("setting version: the parent %d does not exist", parent)
		} else if err != nil {
			return SettingVersion{}, err
		}
	}
	sum := sha256.Sum256([]byte(w.YAML))
	v := SettingVersion{ID: cur + 1, Ts: s.clock.Now().UnixMilli(), Actor: w.Actor, Source: w.Source, Parent: parent,
		YAML: w.YAML, Bytes: len(w.YAML), SHA: hex.EncodeToString(sum[:]), Comment: w.Comment}
	if _, err := tx.ExecContext(ctx, `INSERT INTO setting_version(id, ts, actor, source, parent, yaml, sha, comment) VALUES (?,?,?,?,?,?,?,?)`,
		v.ID, v.Ts, v.Actor, v.Source, nullInt(parent), v.YAML, v.SHA, v.Comment); err != nil {
		return SettingVersion{}, err
	}
	details := map[string]any{"version": v.ID, "sha": v.SHA}
	if parent != 0 {
		details["parent"] = parent
	}
	if len(w.Sections) > 0 {
		details["sections"] = w.Sections
	}
	if len(w.Weakened) > 0 {
		details["weakened"] = w.Weakened
	}
	if err := s.auditOn(ctx, tx, v.Actor, action, SettingsAuditTarget, details); err != nil {
		return SettingVersion{}, err
	}
	if err := tx.Commit(); err != nil {
		return SettingVersion{}, err
	}
	return v, nil
}

func nullInt(n int64) any {
	if n == 0 {
		return nil
	}
	return n
}

const settingCols = `id, ts, actor, source, coalesce(parent, 0), yaml, length(CAST(yaml AS BLOB)), sha, comment, confirmed`

// settingColsList is settingCols without the text, which a list does not carry.
const settingColsList = `id, ts, actor, source, coalesce(parent, 0), '', length(CAST(yaml AS BLOB)), sha, comment, confirmed`

func scanSetting(r interface{ Scan(...any) error }) (SettingVersion, error) {
	var v SettingVersion
	err := r.Scan(&v.ID, &v.Ts, &v.Actor, &v.Source, &v.Parent, &v.YAML, &v.Bytes, &v.SHA, &v.Comment, &v.Confirmed)
	return v, err
}

// CurrentSetting returns the current version, the one with the highest id: ErrNotFound when
// nothing was ever saved.
func (s *Store) CurrentSetting(ctx context.Context) (SettingVersion, error) {
	return s.oneSetting(ctx, `SELECT `+settingCols+` FROM setting_version ORDER BY id DESC LIMIT 1`)
}

// LastConfirmedSetting returns the latest version that a start accepted: ErrNotFound for none.
func (s *Store) LastConfirmedSetting(ctx context.Context) (SettingVersion, error) {
	return s.oneSetting(ctx, `SELECT `+settingCols+` FROM setting_version WHERE confirmed = 1 ORDER BY id DESC LIMIT 1`)
}

// ConfirmedSettingsBefore returns the versions that a start accepted, with their text, older than
// the version before (0: all of them), newest first: what a start falls back to, one after the
// other, until one holds.
func (s *Store) ConfirmedSettingsBefore(ctx context.Context, before int64) ([]SettingVersion, error) {
	q, args := `SELECT `+settingCols+` FROM setting_version WHERE confirmed = 1`, []any{}
	if before > 0 {
		q += ` AND id < ?`
		args = append(args, before)
	}
	q += ` ORDER BY id DESC`
	var out []SettingVersion
	err := queryRows(ctx, s.rdb, q, args, func(r *sql.Rows) error {
		v, err := scanSetting(r)
		out = append(out, v)
		return err
	})
	return out, err
}

// Setting returns one version, ErrNotFound when there is none of that id.
func (s *Store) Setting(ctx context.Context, id int64) (SettingVersion, error) {
	return s.oneSetting(ctx, `SELECT `+settingCols+` FROM setting_version WHERE id = ?`, id)
}

func (s *Store) oneSetting(ctx context.Context, q string, args ...any) (SettingVersion, error) {
	v, err := scanSetting(s.rdb.QueryRowContext(ctx, q, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	return v, err
}

// MaxSettingsPage bounds the limit of SettingVersions.
const MaxSettingsPage = 200

// SettingVersions lists up to limit versions, newest first, older than the version before (0:
// from the current one). The text is left out (see Bytes): read a version with Setting.
func (s *Store) SettingVersions(ctx context.Context, limit int, before int64) ([]SettingVersion, error) {
	if limit <= 0 || limit > MaxSettingsPage {
		limit = MaxSettingsPage
	}
	q, args := `SELECT `+settingColsList+` FROM setting_version`, []any{}
	if before > 0 {
		q += ` WHERE id < ?`
		args = append(args, before)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	out := []SettingVersion{}
	err := queryRows(ctx, s.rdb, q, args, func(r *sql.Rows) error {
		v, err := scanSetting(r)
		out = append(out, v)
		return err
	})
	return out, err
}

// ConfirmSetting marks a version as accepted by a start: ErrNotFound for an unknown one.
func (s *Store) ConfirmSetting(ctx context.Context, id int64) error {
	res, err := s.Meta.ExecContext(ctx, `UPDATE setting_version SET confirmed = 1 WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
