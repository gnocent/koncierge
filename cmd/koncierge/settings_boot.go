package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"koncierge/internal/auth"
	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// The configuration that serve starts with is the file (server and auth, which it alone holds) and
// the settings of the database (see internal/config/settings.go). Reading it takes the database
// before the rest of the configuration is known, so the file is read as text, the database opened to
// read the current version, and the two composed.

// loadServeConfig reads the configuration for serve. The function it returns, which is nil when the
// configuration is the file alone, is to be called once the server has started: it confirms the
// version of the settings that the server applied. fromYAML is the flag -settings-from-yaml: the
// file is the whole configuration and the database is not read.
//
//   - No version in the database, nothing in the file for it: the file is the configuration, as it
//     was before the settings were in the database.
//   - No version, and sections in the file: they are imported once, as written, as version 1
//     (source migration, actor system, with its line of audit); a section that writes a secret inline
//     cannot be kept in the database and stays in the file, with a warning.
//   - A version: the sections of the file that it overrides are ignored, with a warning at each start;
//     a section of the file that the version has not, that no version ever held and that holds no secret
//     (one that was kept in the file for a secret that the administrator has since removed, or one added
//     to the file later) is imported as a new version (source migration, actor system, audited), once.
//     When that version does not give a valid configuration (a file of a secret that is gone, a
//     validation that a release hardened) the start goes back through the versions that a start
//     confirmed, from the newest, to the first that holds, and says loudly which it refused and why
//     (journal, audit settings.fallback, and the state that the settings route serves), instead of
//     failing again at each restart.
//   - No confirmed version holds: the repair mode. The server starts on the file alone: its bootstrap
//     and the sections that it keeps for a secret written in it, and NOTHING that the database owns
//     (the sections of the file are the text of before the migration: their masking rules and approval
//     families may be behind), with an error in the journal and the same state. When the masking is
//     among what the database owns, it is not loaded and the messages and the actions are closed (see
//     config.SettingsOrigin.MaskingClosed). Somebody must still be able to sign in: local mode, or
//     directory mode with the rescue account open (bootstrapPassword is the value of
//     KONCIERGE_BOOTSTRAP_PASSWORD). Otherwise the start is refused, with what to do.
//   - -settings-from-yaml: the same start on the file alone when the database holds a version; over an
//     installation that was never migrated the file is the whole configuration.
func loadServeConfig(ctx context.Context, path string, fromYAML bool, bootstrapPassword string, log *slog.Logger) (*config.Config, func(context.Context, *store.Store), error) {
	invalid := func(err error) error { return fmt.Errorf("invalid configuration: %s: %w", path, err) }
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid configuration: %w", err)
	}
	file := string(raw)
	// The configuration keeps what it was made of: the routes of the settings validate against the
	// same file, and tell which version is in force.
	origin := func(cfg *config.Config, applied int64) *config.Config {
		cfg.Settings = config.SettingsOrigin{File: file, Applied: applied, FromYAML: fromYAML}
		return cfg
	}
	fileOnly := func() (*config.Config, func(context.Context, *store.Store), error) {
		cfg, err := config.Parse(raw)
		if err != nil {
			return nil, nil, invalid(err)
		}
		return origin(cfg, 0), nil, nil
	}
	dir, derr := config.DataDir(file)
	if derr != nil && !fromYAML {
		return nil, nil, invalid(derr)
	}
	var st *store.Store
	defer func() {
		if st != nil {
			st.Close()
		}
	}()
	open := func() error {
		if st != nil {
			return nil
		}
		s, err := store.Open(ctx, dir, clock.Real{})
		if err != nil {
			return openFailure(dir, err)
		}
		st = s
		return nil
	}
	var cur store.SettingVersion
	haveCur := false
	if _, err := os.Stat(filepath.Join(dir, "meta.db")); derr == nil && err == nil {
		if err := open(); err != nil {
			return nil, nil, err
		}
		if cur, err = st.CurrentSetting(ctx); err == nil {
			haveCur = true
		} else if !errors.Is(err, store.ErrNotFound) {
			return nil, nil, err
		}
	}
	if fromYAML {
		if haveCur {
			return fileOnlyStart(ctx, st, file, bootstrapPassword, log, origin)
		}
		log.Warn("-settings-from-yaml: the configuration file is the whole configuration, the settings kept in the database are not read")
		cfg, err := config.Parse(raw)
		if err != nil {
			if _, e2 := config.ParseWithoutDirectory(raw); e2 == nil {
				// Only the directory is missing: the one section that the bootstrap file does not carry.
				return nil, nil, fmt.Errorf("invalid configuration: %s: %w (with -settings-from-yaml the file is the whole configuration, and in directory mode it must carry auth.ldap: "+
					"write the directory under auth in the file)", path, err)
			}
			return nil, nil, invalid(err)
		}
		if cfg.Auth.Mode == "ldap" {
			log.Info("-settings-from-yaml: auth.ldap of the file is the directory in force, the one of the database is not read")
		}
		return origin(cfg, 0), nil, nil
	}
	confirm := func(id int64) func(context.Context, *store.Store) {
		return func(ctx context.Context, st *store.Store) {
			if err := st.ConfirmSetting(ctx, id); err != nil {
				log.Warn("the version of the settings could not be marked as confirmed", "version", id, "err", err)
			}
		}
	}

	if !haveCur {
		ext, err := config.ExtractSettings(file)
		if err != nil {
			return nil, nil, invalid(err)
		}
		for _, h := range ext.HeldBack {
			log.Warn("section of the configuration file kept in the file, not imported into the database: it writes a secret inline; "+
				"put the secret in a file (…_file) under server.secrets_dir, then import the section", "section", h.Section, "fields", strings.Join(h.Fields, ", "))
		}
		if ext.Text == "" {
			return fileOnly()
		}
		// Valid as a whole before anything is written, and before the data directory is touched.
		cfg, _, err := config.Compose(file, ext.Text, config.Options{ReadSecrets: true})
		if err != nil {
			return nil, nil, invalid(err)
		}
		if err := open(); err != nil {
			return nil, nil, err
		}
		v, err := st.SaveSetting(ctx, store.SettingWrite{YAML: ext.Text, Actor: store.SettingsSystem, Source: store.SettingMigration,
			Comment: "imported once from the configuration file", Sections: ext.Sections})
		switch {
		case err == nil:
			log.Info("the sections of the configuration file were imported into the database, once; from now on they are read from there and the file's are ignored",
				"version", v.ID, "sections", strings.Join(ext.Sections, ", "))
			for _, s := range ext.Sections {
				log.Warn("section of the configuration file ignored: the settings of the database are used", "section", s, "version", v.ID)
			}
			return origin(cfg, v.ID), confirm(v.ID), nil
		case errors.Is(err, store.ErrSettingConflict):
			// Another start imported them first.
			if cur, err = st.CurrentSetting(ctx); err != nil {
				return nil, nil, err
			}
		default:
			return nil, nil, err
		}
	}

	compose := func(v store.SettingVersion) (*config.Config, config.Merged, error) {
		o := config.Options{ReadSecrets: true, CheckFiles: v.Source != store.SettingMigration}
		if o.CheckFiles {
			o.Previous = previousSettings(ctx, st, v)
		}
		return config.Compose(file, v.YAML, o)
	}
	applied := cur
	cfg, merged, err := compose(cur)
	var fb *config.SettingsFallback
	if err != nil {
		fb = &config.SettingsFallback{Refused: []config.RefusedSetting{refusedVersion(cur, err)}}
		older, qerr := st.ConfirmedSettingsBefore(ctx, cur.ID)
		if qerr != nil {
			return nil, nil, qerr
		}
		found := false
		for _, c := range older {
			cfg2, merged2, err2 := compose(c)
			if err2 != nil {
				fb.Refused = append(fb.Refused, refusedVersion(c, err2))
				continue
			}
			cfg, merged, applied, found = cfg2, merged2, c, true
			break
		}
		for _, r := range fb.Refused {
			log.Error("SETTINGS VERSION REFUSED at start: it does not give a valid configuration", "version", r.Version, "saved_by", r.Actor, "err", r.Reason)
		}
		ids := refusedIDs(fb.Refused)
		if !found {
			return degradedStart(ctx, st, raw, path, cur, fb, bootstrapPassword, log, origin)
		}
		lost, _ := config.ChangedSections(applied.YAML, cur.YAML)
		fb.Applied = applied.ID
		log.Error("SETTINGS FALL BACK: the latest version of the settings is not valid, the latest confirmed version that holds is applied and what was saved since is NOT in force",
			"invalid_version", cur.ID, "invalid_saved_by", cur.Actor, "err", fb.Refused[0].Reason, "applied_version", applied.ID,
			"refused_versions", strings.Join(ids, ","), "sections_not_applied", strings.Join(lost, ", "))
		if aerr := st.Audit(ctx, store.SettingsSystem, "settings.fallback", store.SettingsAuditTarget,
			map[string]any{"version": cur.ID, "applied": applied.ID, "sections": lost, "refused": refusedNumbers(fb.Refused)}); aerr != nil {
			log.Warn("the fall back could not be recorded in the audit trail", "err", aerr)
		}
	}
	if fb == nil {
		// A section that the file kept for a secret and that no secret keeps any more is neither kept nor
		// in the database: it would vanish. It is imported, once, like the sections of a first migration.
		if v, c2, m2, ok := importLeftInFile(ctx, st, file, cur, log); ok {
			applied, cfg, merged = v, c2, m2
		}
	}
	for _, s := range merged.Ignored {
		log.Warn("section of the configuration file ignored: the settings of the database are used (remove it from the file, or change it from the settings)", "section", s, "version", applied.ID)
	}
	for _, s := range merged.KeptInFile {
		log.Warn("section kept in the configuration file: it writes a secret inline, which the database does not hold; it cannot be changed from the settings", "section", s, "version", applied.ID)
	}
	cfg = origin(cfg, applied.ID)
	cfg.Settings.Fallback = fb
	return cfg, confirm(applied.ID), nil
}

// previousSettings is the text of the version that a version follows, which the check of its files is made
// against: its PARENT (the version it was made from, the one in force when it was saved), not the one that
// has the number before it. A version that replaced one the start refused has the version in force as its
// parent; the numbered one before it is the refused text, which would make every file that the earlier
// versions inherited out of server.secrets_dir look new. A parent that does not read (config.Readable) gives
// way to its own parent, up to the first that does; none: the empty text, against which a version is checked
// as a first one is.
func previousSettings(ctx context.Context, st *store.Store, v store.SettingVersion) string {
	for p := v.Parent; p > 0 && p < v.ID; {
		parent, err := st.Setting(ctx, p)
		if err != nil {
			return ""
		}
		if config.Readable(parent.YAML) {
			return parent.YAML
		}
		p = parent.Parent
	}
	return ""
}

// importLeftInFile imports, as a new version of the database, the sections that the file still has, that
// no version of the database ever held and that no secret keeps in the file any more (a section is kept
// in the file for a secret written in it: once the administrator cleaned it, a normal start would neither
// keep it nor find it in the database, and the section would vanish). The version is the one that the
// start applies: source migration, actor system, audited, and said in the journal. A section that the
// database holds, or held and dropped, is never imported: the file's text is that of before. It returns the
// version that the start goes on with when something was imported.
func importLeftInFile(ctx context.Context, st *store.Store, file string, cur store.SettingVersion, log *slog.Logger) (store.SettingVersion, *config.Config, config.Merged, bool) {
	skip := func(msg string, err error) (store.SettingVersion, *config.Config, config.Merged, bool) {
		log.Warn("sections of the configuration file that no secret keeps any more could not be imported: "+msg, "err", err)
		return store.SettingVersion{}, nil, config.Merged{}, false
	}
	ext, err := config.ExtractSettings(file)
	if err != nil {
		return skip("the file", err)
	}
	parts, err := config.SplitSettings(ext.Text)
	if err != nil {
		return skip("the file", err)
	}
	// The sections that the file has and the current version has not: usually none, and then the versions
	// are not read.
	inCurrent := config.HeldSections(cur.YAML)
	var candidates []config.Section
	for _, p := range parts {
		if !slices.Contains(inCurrent, p.Key) {
			candidates = append(candidates, p)
		}
	}
	if len(candidates) == 0 {
		return store.SettingVersion{}, nil, config.Merged{}, false
	}
	owned, err := databaseOwns(ctx, st)
	if err != nil {
		return skip("the versions", err)
	}
	parts = candidates
	text, added := cur.YAML, []string(nil)
	for _, p := range parts {
		if slices.Contains(owned, p.Key) {
			continue
		}
		if text, err = config.ReplaceSection(text, p.Key, p.Text); err != nil {
			return skip("section "+p.Key, err)
		}
		added = append(added, p.Key)
	}
	if len(added) == 0 {
		return store.SettingVersion{}, nil, config.Merged{}, false
	}
	// Valid as a whole, files of secrets read, before anything is written; the paths are the file's, as at a
	// first migration (no new file is asked to be under secrets_dir).
	cfg, merged, err := config.Compose(file, text, config.Options{ReadSecrets: true})
	if err != nil {
		return skip("the text would not be valid", err)
	}
	v, err := st.SaveSetting(ctx, store.SettingWrite{YAML: text, Actor: store.SettingsSystem, Source: store.SettingMigration, BaseVersion: cur.ID, Parent: cur.ID,
		Comment: "sections left in the configuration file, imported once", Sections: added})
	if err != nil {
		// Another start imported them first, or the database is unwell: this start goes on with its version.
		return skip("the save", err)
	}
	log.Info("sections of the configuration file that no secret keeps any more were imported into the database, once; from now on they are read from there and the file's are ignored",
		"version", v.ID, "sections", strings.Join(added, ", "), "previous_version", cur.ID)
	return v, cfg, merged, true
}

// maxReason bounds the reason of a refused version, which the settings route serves.
const maxReason = 400

// refusedVersion is what is kept of a version that a start refused: the message of the analysis,
// which names a field and a file and never holds a secret (a section of the database writes none),
// bounded, and its place in the text when it has one.
func refusedVersion(v store.SettingVersion, err error) config.RefusedSetting {
	r := config.RefusedSetting{Version: v.ID, Actor: v.Actor, Ts: v.Ts, Reason: err.Error()}
	if utf8.RuneCountInString(r.Reason) > maxReason {
		r.Reason = string([]rune(r.Reason)[:maxReason]) + "…"
	}
	var loc *config.Located
	if errors.As(err, &loc) {
		r.Section, r.Line = loc.Section, loc.Line
	}
	return r
}

func refusedNumbers(l []config.RefusedSetting) []int64 {
	out := make([]int64, 0, len(l))
	for _, r := range l {
		out = append(out, r.Version)
	}
	return out
}

func refusedIDs(l []config.RefusedSetting) []string {
	var out []string
	for _, n := range refusedNumbers(l) {
		out = append(out, strconv.FormatInt(n, 10))
	}
	return out
}

// degradedStart is the repair mode: no version of the database gives a valid configuration. The file
// alone is the configuration, if somebody can still sign in with it: any mode but ldap, ldap with the
// directory in the file, or ldap with the rescue account open. The others are refused, with what to do.
func degradedStart(ctx context.Context, st *store.Store, raw []byte, path string, cur store.SettingVersion, fb *config.SettingsFallback,
	bootstrapPassword string, log *slog.Logger, origin func(*config.Config, int64) *config.Config) (*config.Config, func(context.Context, *store.Store), error) {
	var tried []string
	for _, r := range fb.Refused {
		tried = append(tried, fmt.Sprintf("version %d: %s", r.Version, r.Reason))
	}
	refused := strings.Join(tried, "; ")
	owned, err := databaseOwns(ctx, st)
	if err != nil {
		return nil, nil, err
	}
	cfg, merged, perr := config.ComposeFileOnly(string(raw), owned, false)
	if perr != nil {
		rescued, _, werr := config.ComposeFileOnly(string(raw), owned, true)
		if werr != nil {
			return nil, nil, fmt.Errorf("invalid configuration: no version of the settings holds (%s) and the configuration file alone is not valid either: %w", refused, perr)
		}
		// Only the directory is missing: the rescue account is the one way in.
		if rerr := auth.RescueUsable(ctx, st, bootstrapPassword); rerr != nil {
			return nil, nil, fmt.Errorf("invalid configuration: no version of the settings in the database gives a valid configuration (%s), and the configuration file alone cannot let anybody sign in: "+
				"auth.mode is ldap and the file has no directory of its own (the sections of the database are not taken from it), and the rescue account is not open (%v). "+
				"Restart with KONCIERGE_BOOTSTRAP_PASSWORD set to a password of %d characters or more, which opens the rescue account (admin, to be named in auth.super_admins) "+
				"to repair the settings from the screen", refused, rerr, auth.MinPasswordLen)
		}
		cfg, fb.RescueOnly = rescued, true
	}
	reportFileOnly(log, merged, owned)
	fb.Degraded = true
	log.Error("SETTINGS NOT APPLIED: no version of the settings in the database gives a valid configuration, the server runs on the configuration file alone, "+
		"WITHOUT the sections of the database (clusters, teams, alerts, masking...), and without those of the file, until the settings are repaired; import a valid text from the settings screen",
		"current_version", cur.ID, "refused_versions", strings.Join(refusedIDs(fb.Refused), ","), "refused", refused)
	if fb.RescueOnly {
		log.Error("only the rescue account (admin) can sign in: the file has no directory (auth.ldap) and the one of the database does not hold; repair the settings, then restart without KONCIERGE_BOOTSTRAP_PASSWORD")
	}
	if aerr := st.Audit(ctx, store.SettingsSystem, "settings.fallback", store.SettingsAuditTarget,
		map[string]any{"version": cur.ID, "applied": 0, "degraded": true, "refused": refusedNumbers(fb.Refused)}); aerr != nil {
		log.Warn("the degraded start could not be recorded in the audit trail", "err", aerr)
	}
	cfg = origin(cfg, 0)
	cfg.Settings.Fallback = fb
	cfg.Settings.MaskingClosed = slices.Contains(owned, "masking")
	return cfg, nil, nil
}

// databaseOwns names the sections of the database that some version of it holds (all the versions, the
// refused ones and the removed sections included): they are never taken from the configuration file, which
// is the text of before the migration. A section that the database owns and that the start does not load is
// absent: no clusters, no teams, no alerts of it.
func databaseOwns(ctx context.Context, st *store.Store) ([]string, error) {
	seen := map[string]bool{}
	var before int64
	for {
		list, err := st.SettingVersions(ctx, store.MaxSettingsPage, before)
		if err != nil {
			return nil, err
		}
		for _, v := range list {
			full, err := st.Setting(ctx, v.ID)
			if err != nil {
				return nil, err
			}
			for _, k := range config.HeldSections(full.YAML) {
				seen[k] = true
			}
		}
		if len(list) < store.MaxSettingsPage {
			break
		}
		before = list[len(list)-1].ID
	}
	return slices.Sorted(maps.Keys(seen)), nil
}

// reportFileOnly says, in the journal, what a start on the file alone left out, and that the messages are
// closed when the masking is among it.
func reportFileOnly(log *slog.Logger, m config.Merged, owned []string) {
	for _, s := range m.Ignored {
		log.Warn("section of the configuration file ignored: it is not taken from the file when the settings are not in force", "section", s)
	}
	for _, s := range m.KeptInFile {
		log.Warn("section kept in the configuration file: it writes a secret inline, which the database does not hold", "section", s)
	}
	if slices.Contains(owned, "masking") {
		log.Error("MASKING NOT LOADED: the database owns the masking rules and they are not in force, so reading, tailing, exporting and writing messages, and the actions, are CLOSED for everybody until the settings are repaired and the server restarted")
	}
}

// fileOnlyStart is -settings-from-yaml over a database that holds versions: the file gives the bootstrap
// and the sections that it keeps for a secret, and nothing that the database owns, whatever the file still
// says of it (it is the text of before the migration: its masking rules and its approval families may be
// behind). Over an installation that was never migrated the flag keeps its first meaning (the file is the
// whole configuration).
func fileOnlyStart(ctx context.Context, st *store.Store, file, bootstrapPassword string, log *slog.Logger,
	origin func(*config.Config, int64) *config.Config) (*config.Config, func(context.Context, *store.Store), error) {
	log.Warn("-settings-from-yaml over a database that holds settings: the file gives its bootstrap and the sections it keeps for a secret; " +
		"the sections that the database owns are NOT taken from it, whatever it says")
	owned, err := databaseOwns(ctx, st)
	if err != nil {
		return nil, nil, err
	}
	var fb *config.SettingsFallback
	cfg, merged, err := config.ComposeFileOnly(file, owned, false)
	if err != nil {
		rescued, _, werr := config.ComposeFileOnly(file, owned, true)
		if werr != nil {
			return nil, nil, fmt.Errorf("invalid configuration: %w", err)
		}
		if rerr := auth.RescueUsable(ctx, st, bootstrapPassword); rerr != nil {
			return nil, nil, fmt.Errorf("invalid configuration: %w (with -settings-from-yaml over a database the directory, auth.ldap, is not taken from the file: "+
				"restart with KONCIERGE_BOOTSTRAP_PASSWORD set to a password of %d characters or more, which opens the rescue account, or without the flag; %v)", err, auth.MinPasswordLen, rerr)
		}
		cfg = rescued
		fb = &config.SettingsFallback{Refused: []config.RefusedSetting{}, Degraded: true, RescueOnly: true}
	}
	reportFileOnly(log, merged, owned)
	cfg = origin(cfg, 0)
	cfg.Settings.Fallback = fb
	cfg.Settings.MaskingClosed = slices.Contains(owned, "masking")
	return cfg, nil, nil
}
