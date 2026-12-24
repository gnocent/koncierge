package clusters

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/masking"
	"koncierge/internal/replay"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The jobs of replays of a cluster, and what an operator asks of them.

// registerReplays adds the routes of the jobs of replays.
func registerReplays(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/replays", api.Reader, h.replayJobs)
	s.Handle("GET /api/v1/clusters/{id}/replays/{job}", api.Reader, h.replayJob)
	s.Handle("POST /api/v1/clusters/{id}/replays/{job}/pause", api.Operator, h.replayCommand("pause"))
	s.Handle("POST /api/v1/clusters/{id}/replays/{job}/resume", api.Operator, s.WhenMaskingHolds(h.replayCommand("resume")))
	s.Handle("POST /api/v1/clusters/{id}/replays/{job}/cancel", api.Operator, h.replayCommand("cancel"))
}

// runReplays gives every opened cluster what runs its replays.
func (r *Registry) runReplays(st *store.Store) {
	for _, c := range r.list {
		if c.coll != nil {
			c.replays = replay.New(c.Cfg.ID, c.src, st, c.matches, c.clk, r.log)
			c.replays.MaskedFilter(r.maskedMatches(c))
			c.replays.ToClusters(r.replayTarget)
			c.replays.GuardChange(r.clusterChanged)
			c.replays.GuardStart(r.awaiting)
		}
	}
}

// openCluster gives the cluster that a replay of another writes to, or says why it cannot: it is no longer
// configured, did not start, or is closed to actions (a restart can change all three).
func (r *Registry) openCluster(id string) (*Cluster, error) {
	c, ok := r.Get(id)
	switch {
	case !ok:
		return nil, errors.New("it is not in the configuration")
	case c.err != nil || c.coll == nil:
		return nil, errors.New("it is not started")
	case !c.Cfg.Actions.Enabled:
		return nil, errors.New("it is closed to actions")
	}
	return c, nil
}

// openProducing is openCluster for a cluster that is written to: the door of message.produce must be open too
// (it can be closed again after the replay was planned).
func (r *Registry) openProducing(id string) (*Cluster, error) {
	c, err := r.openCluster(id)
	if err == nil && !c.Cfg.Actions.Produce {
		return nil, errors.New("it is closed to producing messages")
	}
	return c, err
}

// clusterChanged says that the cluster of that id answers for another Kafka cluster id than the one its history
// keeps. One that is not open says nothing: the replay fails on it as ever.
func (r *Registry) clusterChanged(id string) error {
	if c, ok := r.Get(id); ok {
		return c.changedNow()
	}
	return nil
}

// awaiting says that the cluster of that id has not had its first verdict of the guard of the collector (see changedNow). One
// that is not open says nothing, as for clusterChanged.
func (r *Registry) awaiting(id string) bool {
	if c, ok := r.Get(id); ok {
		return c.awaiting()
	}
	return false
}

// replayTarget is the source of that cluster, found at each lot: what is wrong with it is told, and the
// lot fails with it, never a panic.
func (r *Registry) replayTarget(id string) (source.Source, error) {
	c, err := r.openProducing(id)
	if err != nil {
		return nil, err
	}
	return c.src, nil
}

// maskedMatches is the filter of the replays that were started by an account that does
// not read the masked fields in the clear: it judges the message on what the rules of
// the configuration leave of it. The rules are read when a message is judged, and the
// masking of the topic is kept while the topic stays the same, which it does for a job.
func (r *Registry) maskedMatches(c *Cluster) replay.Filter {
	var mu sync.Mutex
	var topic string
	var masker *masking.Masker
	var mv *maskView
	return func(ctx context.Context, name string, rec source.Record, wantKey, wantValue string) (bool, error) {
		mu.Lock()
		if cur := r.maskerNow(); masker != cur || topic != name {
			masker, topic = cur, name
			mv = maskViewOf(masker.For(name))
		}
		view := mv
		mu.Unlock()
		return c.judge(ctx, name, rec, wantKey, wantValue, view)
	}
}

// messagesOpen checks that the caller of a replay reads the messages of the
// cluster: a replay reads them, and writes them again where it is told.
func (h *handlers) messagesOpen(w http.ResponseWriter, r *http.Request, c *Cluster, kind string) bool {
	if kind != actTopicReplay {
		return true
	}
	if !c.Cfg.MessagesEnabled() {
		h.s.Fail(w, r, api.Error(http.StatusForbidden, "messages_disabled", "reading messages is disabled on this cluster"))
		return false
	}
	if !h.canRead(r, c) {
		h.s.Fail(w, r, api.Error(http.StatusForbidden, "forbidden", "a replay needs the operator role"))
		return false
	}
	return true
}

func (h *handlers) replayID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("job"), 10, 64)
	if err != nil {
		h.s.Fail(w, r, api.BadRequest("a replay is a number"))
		return 0, false
	}
	return id, true
}

// heldReplays gives the jobs the state they have in memory: a pause that the base could not take (a full disk) is told all the same.
func heldReplays(c *Cluster, jobs ...*store.ReplayJob) {
	if c.replays == nil {
		return
	}
	for _, job := range jobs {
		c.replays.Show(job)
	}
}

// hide takes the filters out of a job for a caller who does not read the
// messages: what they look for says what is in them.
func (h *handlers) hide(r *http.Request, c *Cluster, jobs ...*store.ReplayJob) {
	if h.canRead(r, c) {
		return
	}
	for _, j := range jobs {
		j.Spec.Key, j.Spec.Value = "", ""
	}
}

func (h *handlers) replayJobs(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	jobs, err := h.s.Store().ReplayJobs(r.Context(), c.Cfg.ID, jobsListed)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	for i := range jobs {
		heldReplays(c, &jobs[i])
		h.hide(r, c, &jobs[i])
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Items []store.ReplayJob `json:"items"`
	}{jobs})
}

func (h *handlers) replayJob(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	id, ok := h.replayID(w, r)
	if !ok {
		return
	}
	job, err := h.s.Store().ReplayJobByID(r.Context(), c.Cfg.ID, id)
	if errors.Is(err, store.ErrNotFound) {
		h.s.Fail(w, r, api.NotFound("unknown replay"))
		return
	}
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	heldReplays(c, &job)
	h.hide(r, c, &job)
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	if limit <= 0 || limit > store.MaxAuditPage {
		limit = 200
	}
	items, err := h.s.Store().ReplayItems(r.Context(), id, limit, max(offset, 0))
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Job   store.ReplayJob    `json:"job"`
		Items []store.ReplayItem `json:"items"`
	}{job, items})
}

// resumeBlock says why the caller cannot resume a replay that writes to another cluster, "" when
// they can: the replay goes on writing there, so it asks what starting it asked, that the caller
// operates that cluster and that it is still configured, started and open to actions. A replay on
// the same cluster, or that is unknown (the runner says so), is never blocked here. A replay that
// cannot be read is an error, never a pass: what it writes to is not known, so what the caller may
// do to it is not either.
func (h *handlers) resumeBlock(r *http.Request, c *Cluster, id int64) (string, error) {
	job, err := h.s.Store().ReplayJobByID(r.Context(), c.Cfg.ID, id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return "", nil
	case err != nil:
		return "", err
	}
	return h.resumeWhy(c.Cfg.ID, job, func(id string) bool { return h.s.User(r).RoleOn(id) == auth.RoleOperator }), nil
}

// resumeWhy is the part of resumeBlock that judges the job: operates says whether the caller operates a cluster.
func (h *handlers) resumeWhy(from string, job store.ReplayJob, operates func(string) bool) string {
	// A masked job copies what Kafka holds: the target must still hide what the source hides, the rules
	// being those of the configuration now.
	if job.Spec.Masked {
		m := h.reg.maskerNow()
		if bare := uncoveredFields(m.For(job.Source), m.For(job.Target)); len(bare) > 0 {
			return "the target " + job.Target + " does not mask " + strings.Join(bare, ", ") + " as the source does: the replay cannot go on"
		}
	}
	if job.TargetCluster == "" || job.TargetCluster == from {
		return ""
	}
	to, found := h.reg.Get(job.TargetCluster)
	switch {
	case !operates(job.TargetCluster):
		return "resuming needs the operator role on " + job.TargetCluster + ", which the replay writes to"
	case !found:
		return "the cluster " + job.TargetCluster + ", which the replay writes to, is no longer in the configuration"
	case to.err != nil || to.coll == nil:
		return "the cluster " + job.TargetCluster + ", which the replay writes to, is not started"
	case !to.Cfg.Actions.Enabled:
		return "the cluster " + job.TargetCluster + ", which the replay writes to, is closed to actions"
	case !to.Cfg.Actions.Produce:
		return "the cluster " + job.TargetCluster + ", which the replay writes to, is closed to producing messages"
	}
	return ""
}

// replayCommand runs what an operator asks of a replay. A pause and a resume need
// a cluster open to actions, and a resume the messages to be readable; a cancel
// only stops, and goes through on a cluster closed again to actions.
func (h *handlers) replayCommand(what string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var c *Cluster
		var ok bool
		if what == "cancel" {
			c, ok = h.cluster(w, r)
			ok = ok && h.notChanged(w, r, c)
		} else {
			c, ok = h.readyToWrite(w, r)
		}
		if !ok {
			return
		}
		if what == "resume" && !c.Cfg.MessagesEnabled() {
			h.s.Fail(w, r, api.Error(http.StatusForbidden, "messages_disabled", "reading messages is disabled on this cluster"))
			return
		}
		id, ok := h.replayID(w, r)
		if !ok {
			return
		}
		if what == "resume" {
			why, err := h.resumeBlock(r, c, id)
			if err != nil {
				h.s.Fail(w, r, err)
				return
			}
			if why != "" {
				h.s.Fail(w, r, api.Error(http.StatusConflict, "replay_target_cluster", why))
				return
			}
		}
		do := map[string]func(*replay.Runner, context.Context, string, int64) error{
			"pause": (*replay.Runner).Pause, "resume": (*replay.Runner).Resume, "cancel": (*replay.Runner).Cancel,
		}[what]
		switch err := do(c.replays, r.Context(), h.s.User(r).Name, id); {
		case err == nil:
			w.WriteHeader(http.StatusNoContent)
		case errors.Is(err, store.ErrNotFound):
			h.s.Fail(w, r, api.NotFound("unknown replay"))
		case errors.Is(err, replay.ErrState):
			h.s.Fail(w, r, api.Error(http.StatusConflict, "replay_state", err.Error()))
		default:
			h.s.Fail(w, r, api.Error(http.StatusBadGateway, "action_failed", err.Error()))
		}
	}
}
