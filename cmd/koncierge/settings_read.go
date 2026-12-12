package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// configSource says what a configuration read for check, user and the like was made of.
type configSource struct {
	// Version is the version of the settings of the database that it was made of, 0 for the file alone.
	Version int64
	// FromDatabase are the sections that come from that version; Ignored those of the file that it
	// overrides; KeptInFile those that the file keeps because they write a secret inline.
	FromDatabase, Ignored, KeptInFile []string
	// Fallback says that the latest version of the database is not valid: Version is then the latest
	// one that a start confirmed, which is the one a start would use, and Invalid and InvalidErr are
	// the version that is not valid and why.
	Fallback   bool
	Invalid    int64
	InvalidErr error
}

// readMergedConfig reads the configuration as serve would start with it: the file (server, auth) and the
// current version of the settings of the database. Unlike serve it writes nothing: a file that holds
// sections and no version is read as it is, not imported, and a version that does not validate falls back to
// the latest confirmed one without a line of audit. The error is that of config.Load for the file alone.
func readMergedConfig(ctx context.Context, path string) (*config.Config, configSource, error) {
	var src configSource
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, src, err
	}
	file := string(raw)
	alone := func() (*config.Config, configSource, error) {
		cfg, err := config.Load(path)
		return cfg, configSource{}, err
	}
	dir, err := config.DataDir(file)
	if err != nil {
		return alone()
	}
	if _, err := os.Stat(filepath.Join(dir, "meta.db")); err != nil {
		return alone()
	}
	st, err := store.Open(ctx, dir, clock.Real{})
	if err != nil {
		return nil, src, err
	}
	defer st.Close()
	cur, err := st.CurrentSetting(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return alone()
	}
	if err != nil {
		return nil, src, err
	}
	compose := func(v store.SettingVersion) (*config.Config, config.Merged, error) {
		o := config.Options{ReadSecrets: true, CheckFiles: v.Source != store.SettingMigration}
		if o.CheckFiles {
			o.Previous = previousSettings(ctx, st, v)
		}
		return config.Compose(file, v.YAML, o)
	}
	used := cur
	cfg, merged, err := compose(cur)
	if err != nil {
		conf, cerr := st.LastConfirmedSetting(ctx)
		if cerr != nil || conf.ID >= cur.ID {
			return nil, src, fmt.Errorf("%s: version %d of the settings in the database is not valid and no earlier version was confirmed by a start: %w", path, cur.ID, err)
		}
		var err2 error
		if cfg, merged, err2 = compose(conf); err2 != nil {
			return nil, src, fmt.Errorf("%s: version %d of the settings in the database is not valid (%v) and neither is version %d, the latest that a start confirmed: %w", path, cur.ID, err, conf.ID, err2)
		}
		src.Fallback, src.Invalid, src.InvalidErr, used = true, cur.ID, err, conf
	}
	parts, _ := config.SplitSettings(used.YAML)
	for _, p := range parts {
		src.FromDatabase = append(src.FromDatabase, p.Key)
	}
	src.Version, src.Ignored, src.KeptInFile = used.ID, merged.Ignored, merged.KeptInFile
	return cfg, src, nil
}

// say writes what the configuration was made of: nothing for a file alone, so that the output of check for a
// file that holds the whole configuration is what it was before the settings were in the database.
func (s configSource) say(w io.Writer) {
	if s.Version == 0 {
		return
	}
	if s.Fallback {
		fmt.Fprintf(w, "warning: version %d of the settings in the database is not valid (%v): a start would fall back to version %d, the latest that a start confirmed\n",
			s.Invalid, s.InvalidErr, s.Version)
	}
	if len(s.FromDatabase) == 0 {
		fmt.Fprintf(w, "settings: version %d of the database, which holds no section: the configuration is the file\n", s.Version)
	} else {
		fmt.Fprintf(w, "settings: from the database (version %d): %s; from the file: server, auth%s\n", s.Version, strings.Join(s.FromDatabase, ", "), keptNote(s.KeptInFile))
	}
	if len(s.Ignored) > 0 {
		fmt.Fprintf(w, "warning: sections of the file ignored, the database is used: %s\n", strings.Join(s.Ignored, ", "))
	}
}

func keptNote(kept []string) string {
	if len(kept) == 0 {
		return ""
	}
	return ", " + strings.Join(kept, ", ") + " (they write a secret inline)"
}
