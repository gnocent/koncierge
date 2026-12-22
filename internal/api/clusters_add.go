package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
	"gopkg.in/yaml.v3"

	"koncierge/internal/config"
	"koncierge/internal/store"
)

const (
	codeOperationRunning = "operation_running" // 409: a move or a replay runs on a cluster
	codeSecretInline     = "secret_inline"     // 422: the cluster writes a secret in its definition
	codeOutsideSecrets   = "outside_secrets_dir"
	// idMax is the longest id of a cluster (config: ^[a-z0-9][a-z0-9-]{0,62}$).
	idMax = 63
)

var idRun = regexp.MustCompile(`[^a-z0-9]+`)

// clusterID draws the id of a cluster from its name: accents dropped (Démo gives demo), lowercase letters and
// digits, the rest a dash (none at the ends), and -2, -3... when the id is taken.
func clusterID(name string, taken []string) string {
	plain := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, norm.NFD.String(name))
	base := strings.Trim(idRun.ReplaceAllString(strings.ToLower(plain), "-"), "-")
	if base == "" {
		base = "cluster"
	}
	cut := func(s string, n int) string { return strings.TrimRight(s[:min(len(s), n)], "-") }
	id := cut(base, idMax)
	for n := 2; slices.Contains(taken, id); n++ {
		suffix := fmt.Sprintf("-%d", n)
		id = cut(base, idMax-len(suffix)) + suffix
	}
	return id
}

// refuseCluster answers 422 for a cluster that writes a secret in its definition, or names a file out of
// server.secrets_dir, and says whether it did: both refusals hold for the trial (dry_run) as for the write.
func (s *Server) refuseCluster(w http.ResponseWriter, cfg config.Cluster) bool {
	files, inline := config.ClusterReferences(cfg)
	if len(inline) > 0 {
		writeProblem(w, http.StatusUnprocessableEntity, settingsProblem{Error: "the cluster writes a secret in its definition (" + strings.Join(inline, ", ") +
			"): put it in a file under server.secrets_dir and name the file", Code: codeSecretInline, Section: "clusters", Fields: inline})
		return true
	}
	dir := s.secretsDir()
	var out []string
	for _, f := range files {
		if f.Path != "" && config.FileUnderSecretsDir(dir, f.Path) != nil {
			out = append(out, f.Field)
		}
	}
	if len(out) > 0 {
		msg := "a file is not under server.secrets_dir (" + dir + "): " + strings.Join(out, ", ")
		if dir == "" {
			msg = "server.secrets_dir is not set: " + strings.Join(out, ", ")
		}
		writeProblem(w, http.StatusUnprocessableEntity, settingsProblem{Error: msg, Code: codeOutsideSecrets, Section: "clusters", Fields: out})
		return true
	}
	return false
}

// operationRunning says which cluster a move or a replay runs on ("" when none does).
func (s *Server) operationRunning(ctx context.Context, ids []string) (string, error) {
	for _, id := range ids {
		if j, err := s.store.ActiveMoveJob(ctx, id); err != nil || j != nil {
			return id, err
		}
		if j, err := s.store.ActiveReplayJob(ctx, id); err != nil || j != nil {
			return id, err
		}
	}
	return "", nil
}

// handleClustersAdd adds the cluster of the assistant "Add a cluster" to the section clusters. With dry_run
// it says what the add would do (the id drawn, what it weakens, whether it needs the current password) and
// writes nothing.
func (s *Server) handleClustersAdd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Cluster json.RawMessage `json:"cluster"`
		DryRun  bool            `json:"dry_run"`
		weakerConfirmation
		ldapProof
	}
	if err := decodeSettingsBody(r, &body); err != nil {
		s.Fail(w, r, err)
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
	if s.refuseInRepair(w) || s.refuseCluster(w, cfg) {
		return
	}
	v, err := s.loadSettings(r.Context())
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	if fields, held := v.heldBack["clusters"]; held {
		writeProblem(w, http.StatusUnprocessableEntity, settingsProblem{Error: "clusters is kept in the configuration file, because it writes a secret inline; it cannot be changed from the settings",
			Code: codeKeptInFile, Section: "clusters", Fields: fields})
		return
	}
	var cur struct {
		Clusters []struct {
			ID string `yaml:"id"`
		} `yaml:"clusters"`
	}
	if err := yaml.Unmarshal([]byte(v.prev), &cur); err != nil {
		s.log.Error("clusters: the settings cannot be read", "err", err)
		s.Fail(w, r, err)
		return
	}
	var ids []string
	for _, c := range cur.Clusters {
		ids = append(ids, c.ID)
	}
	if busy, err := s.operationRunning(r.Context(), ids); err != nil {
		s.Fail(w, r, err)
		return
	} else if busy != "" {
		writeProblem(w, http.StatusConflict, busyProblem(busy))
		return
	}
	name := cfg.Name
	if name == "" {
		name = cfg.ID
	}
	cfg.ID = clusterID(name, ids)
	weaker, err := config.AddClusterWeakenings(v.prev, cfg)
	if err != nil {
		s.log.Error("clusters: the settings cannot be compared", "err", err)
		s.Fail(w, r, err)
		return
	}
	if weaker == nil {
		weaker = []config.Weakening{}
	}
	if !body.DryRun {
		s.addCluster(w, r, v, body.Cluster, cfg.ID, ids, body.weakerConfirmation, body.ldapProof)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{
		"id":             cfg.ID,
		"weaker":         weaker,
		"needs_password": slices.ContainsFunc(weaker, func(x config.Weakening) bool { return x.NeedsPassword }),
	})
}

// addCluster saves the section clusters with the cluster added, through the write of the settings (the same
// checks, codes and versions as a save of the section), then asks for the restart that puts it in force.
func (s *Server) addCluster(w http.ResponseWriter, r *http.Request, v settingsView, raw json.RawMessage, id string, ids []string, c weakerConfirmation, proof ldapProof) {
	var cand map[string]any
	if err := json.Unmarshal(raw, &cand); err != nil {
		s.Fail(w, r, BadRequest("cluster: "+err.Error()))
		return
	}
	cand["id"] = id
	have, err := config.SectionValue(v.prev, "clusters")
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	list, _ := have.([]any)
	value, err := json.Marshal(append(slices.Clone(list), cand))
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	text, err := config.SectionFromValue(v.prev, "clusters", value)
	if err == nil {
		text, err = config.ReplaceSection(v.prev, "clusters", text)
	}
	if err != nil {
		if errors.Is(err, config.ErrBadValue) {
			s.Fail(w, r, BadRequest(err.Error()))
			return
		}
		writeProblem(w, http.StatusUnprocessableEntity, invalidProblem(err, "clusters"))
		return
	}
	s.commit(w, r, write{source: store.SettingUI, text: text, base: v.cur.ID, comment: "add the cluster " + id,
		guard: func() *settingsProblem {
			// Under the lock of the settings, just before the write: a move that started since the first look is not cut by the restart.
			busy, err := s.operationRunning(r.Context(), ids)
			if err != nil {
				return &settingsProblem{Error: "internal error", Code: "internal"}
			}
			if busy != "" {
				p := busyProblem(busy)
				return &p
			}
			return nil
		}, confirmed: c.list(), proof: proof,
		done: func(store.SettingVersion) (int, any, func()) {
			if s.restart == nil {
				return http.StatusAccepted, map[string]any{"id": id, "restart": false}, nil
			}
			return http.StatusAccepted, map[string]any{"id": id, "restart": true}, func() { s.restartWhenIdle(ids) }
		}})
}

// The wait of the restart for a move or a replay that started after the guard: the poll, and the bound after which it goes anyway.
var (
	restartPoll = time.Second
	restartWait = 30 * time.Second
)

// restartWhenIdle asks for the restart once no move or replay runs: one may have started between the guard (under the lock
// of the settings) and the restart, as the creation of a move does not take that lock, and the restart would cut it.
// It waits, bounded, then goes anyway (the restart is already announced and the configuration is saved).
func (s *Server) restartWhenIdle(ids []string) {
	busy, err := s.operationRunning(context.Background(), ids)
	if err == nil && busy == "" {
		s.RequestRestart()
		return
	}
	s.log.Warn("clusters: the restart waits for a move or a replay to end", "cluster", busy, "err", err)
	go func() {
		deadline := time.Now().Add(restartWait)
		for time.Now().Before(deadline) {
			time.Sleep(restartPoll)
			if busy, err := s.operationRunning(context.Background(), ids); err == nil && busy == "" {
				s.RequestRestart()
				return
			}
		}
		s.log.Warn("clusters: the restart goes on though a move or a replay still runs", "cluster", busy)
		s.RequestRestart()
	}()
}

func busyProblem(id string) settingsProblem {
	return settingsProblem{Error: fmt.Sprintf("a move or a replay is running on the cluster %s: wait for it to end", id), Code: codeOperationRunning}
}
