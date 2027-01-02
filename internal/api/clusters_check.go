package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"gopkg.in/yaml.v3"

	"koncierge/internal/clustercheck"
	"koncierge/internal/config"
)

// clusterCheckTimeout bounds one call of the check of a candidate cluster.
const clusterCheckTimeout = 30 * time.Second

// handleClusterCheck runs one step of the check of a cluster that is not saved yet (the assistant
// "Add a cluster"). The cluster comes in the JSON keys of the configuration; nothing is written.
func (s *Server) handleClusterCheck(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Step    string          `json:"step"`
		Cluster json.RawMessage `json:"cluster"`
		// CurrentPassword is asked when the check would send a secret where the settings do not send it.
		CurrentPassword string `json:"current_password"`
	}
	if err := decodeSettingsBody(r, &body); err != nil {
		s.Fail(w, r, err)
		return
	}
	switch body.Step {
	case "addresses", "security", "rights", "metrics", "commands":
	default:
		s.Fail(w, r, BadRequest(`step must be one of "addresses", "security", "rights", "metrics", "commands"`))
		return
	}
	if len(bytes.TrimSpace(body.Cluster)) == 0 || bytes.Equal(bytes.TrimSpace(body.Cluster), []byte("null")) {
		s.Fail(w, r, BadRequest("cluster is required"))
		return
	}
	var cfg config.Cluster
	dec := yaml.NewDecoder(bytes.NewReader(body.Cluster))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		s.Fail(w, r, BadRequest("cluster: "+err.Error()))
		return
	}
	if body.Step == "commands" {
		// It opens no file and joins nobody, so it needs no current password, and it writes nothing, so it leaves no audit.
		res, err := clustercheck.Commands(cfg)
		if err != nil {
			s.Fail(w, r, BadRequest("cluster: "+err.Error()))
			return
		}
		WriteJSON(w, http.StatusOK, res)
		return
	}
	dir := s.secretsDir()
	if body.Step != "addresses" {
		// A file out of server.secrets_dir is never opened, at any step: the answer is the one of the security step.
		if out := clustercheck.OutsideFiles(cfg, dir); len(out) > 0 {
			WriteJSON(w, http.StatusOK, clustercheck.SecurityResult{Files: out})
			return
		}
		v, err := s.loadSettings(r.Context())
		if err != nil {
			s.Fail(w, r, err)
			return
		}
		weaker, err := config.AddClusterWeakenings(v.prev, cfg)
		if err != nil {
			s.log.Error("clusters: the settings cannot be compared", "err", err)
			s.Fail(w, r, err)
			return
		}
		if slices.ContainsFunc(weaker, func(x config.Weakening) bool { return x.NeedsPassword }) {
			if body.CurrentPassword == "" {
				writeProblem(w, http.StatusUnprocessableEntity, settingsProblem{Error: "this cluster would send a secret where the settings do not send one yet: it needs the current password (current_password) of whoever checks", Code: codePasswordNeeded})
				return
			}
			if !s.confirmCurrent(w, r, body.CurrentPassword) {
				return
			}
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), clusterCheckTimeout)
	defer cancel()
	var out any
	switch body.Step {
	case "addresses":
		out = clustercheck.Addresses(ctx, cfg.Bootstrap)
	case "security":
		out = clustercheck.Security(ctx, cfg, dir)
	case "rights":
		out = clustercheck.Rights(ctx, cfg)
	case "metrics":
		sec := clustercheck.Security(ctx, cfg, dir)
		out = clustercheck.Metrics(ctx, cfg, sec.Brokers)
	}
	WriteJSON(w, http.StatusOK, out)
}

// secretsDir is server.secrets_dir, empty when it is not set.
func (s *Server) secretsDir() string {
	s.settings.mu.RLock()
	defer s.settings.mu.RUnlock()
	if s.settings.bootstrap == nil {
		return ""
	}
	return s.settings.bootstrap.Server.SecretsDir
}
