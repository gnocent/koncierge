package api

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"koncierge/internal/config"
)

// What the screen of the settings shows of the configuration file, read only: the values the server
// read when it started (the file may have changed since), and for each secret the one word that it is
// set or not. No value, no fingerprint, no length of a secret is ever in these answers.
// The path of a file (tls.key_file, secrets_dir) is shown as a path: it is where the secret is, not the secret,
// and the file is never opened for this answer. Nothing else of the configuration is copied here (no
// password, no token, no LDAP key): bootstrapView lists every field that can leave.

// secretState is how a secret is shown: set or not, nothing else.
type secretState struct {
	Set bool `json:"set"`
}

// bootstrapView is GET /settings/bootstrap.
type bootstrapView struct {
	// Path is the configuration file, made absolute; ReadAt is when the server read it (Unix ms).
	Path   string `json:"path"`
	ReadAt int64  `json:"read_at"`
	Server struct {
		Listen     string `json:"listen"`
		DataDir    string `json:"data_dir"`
		SecretsDir string `json:"secrets_dir"`
		TLS        struct {
			Enabled  bool   `json:"enabled"`
			CertFile string `json:"cert_file"`
			KeyFile  string `json:"key_file"`
		} `json:"tls"`
	} `json:"server"`
	Auth struct {
		Mode        string   `json:"mode"`
		SuperAdmins []string `json:"super_admins"`
		Session     struct {
			IdleSeconds int64 `json:"idle_seconds"`
			MaxSeconds  int64 `json:"max_seconds"`
		} `json:"session"`
		AllowUnauthenticatedNetwork bool `json:"allow_unauthenticated_network"`
		// BootstrapPassword is the variable KONCIERGE_BOOTSTRAP_PASSWORD, which opens the account admin.
		BootstrapPassword secretState `json:"bootstrap_password"`
	} `json:"auth"`
}

// SetBootstrap tells the server what it read of the bootstrap keys of the configuration file, and whether
// the variable of the bootstrap password was set. Called once at the start; what is kept is copied, and holds
// no secret.
func (s *Server) SetBootstrap(cfg *config.Config, passwordSet bool) {
	var b bootstrapView
	b.Path, b.ReadAt = cfg.Settings.Path, s.started.UnixMilli()
	b.Server.Listen, b.Server.DataDir, b.Server.SecretsDir = cfg.Server.Listen, cfg.Server.DataDir, cfg.Server.SecretsDir
	b.Server.TLS.Enabled = cfg.Server.TLS.CertFile != ""
	b.Server.TLS.CertFile, b.Server.TLS.KeyFile = cfg.Server.TLS.CertFile, cfg.Server.TLS.KeyFile
	b.Auth.Mode, b.Auth.SuperAdmins = cfg.Auth.Mode, nonNil(slices.Clone(cfg.Auth.SuperAdmins))
	b.Auth.Session.IdleSeconds, b.Auth.Session.MaxSeconds = int64(cfg.Auth.Session.Idle.Seconds()), int64(cfg.Auth.Session.Max.Seconds())
	b.Auth.AllowUnauthenticatedNetwork = cfg.Auth.AllowUnauthenticatedNetwork
	b.Auth.BootstrapPassword = secretState{Set: passwordSet}
	s.settings.mu.Lock()
	defer s.settings.mu.Unlock()
	s.settings.bootstrap = &b
}

// handleSettingsBootstrap serves what the server read of the bootstrap keys.
func (s *Server) handleSettingsBootstrap(w http.ResponseWriter, r *http.Request) {
	s.settings.mu.RLock()
	b := s.settings.bootstrap
	s.settings.mu.RUnlock()
	if b == nil {
		b = &bootstrapView{}
		b.Auth.SuperAdmins = []string{}
	}
	WriteJSON(w, http.StatusOK, b)
}

const (
	// maxSecretNames bounds the answer; maxSecretWalk bounds the entries that are looked at.
	maxSecretNames = 500
	maxSecretWalk  = 20000
)

// handleSettingsSecrets lists the ordinary files of server.secrets_dir, by their name under it, sorted:
// the files that a form may name as a file of a secret. A link is listed only when it leads to an ordinary
// file inside the folder; no link is followed out of it, and no folder that is a link is entered.
func (s *Server) handleSettingsSecrets(w http.ResponseWriter, r *http.Request) {
	s.settings.mu.RLock()
	dir := ""
	if s.settings.bootstrap != nil {
		dir = s.settings.bootstrap.Server.SecretsDir
	}
	s.settings.mu.RUnlock()
	files, truncated := secretFiles(dir)
	WriteJSON(w, http.StatusOK, map[string]any{"files": files, "truncated": truncated})
}

func secretFiles(dir string) (files []string, truncated bool) {
	files = []string{}
	if dir == "" {
		return files, false
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return files, false
	}
	seen := 0
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if seen++; seen > maxSecretWalk {
			truncated = true
			return fs.SkipAll
		}
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir // a folder that cannot be read
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil || !secretName(rel) {
			return nil
		}
		ok := d.Type().IsRegular()
		if !ok && d.Type()&fs.ModeSymlink != 0 {
			target, err := filepath.EvalSymlinks(p)
			if err != nil {
				return nil
			}
			if inside, err := filepath.Rel(root, target); err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
				return nil
			}
			fi, err := os.Stat(target)
			ok = err == nil && fi.Mode().IsRegular()
		}
		if !ok {
			return nil
		}
		if len(files) == maxSecretNames {
			truncated = true
			return fs.SkipAll
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	slices.Sort(files)
	return files, truncated
}

// secretName says that a name can be shown and written back in a document: text, with no control character.
func secretName(rel string) bool {
	return utf8.ValidString(rel) && strings.IndexFunc(rel, unicode.IsControl) < 0
}
