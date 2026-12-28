package clusters

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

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

// topology is that of the last reading, nil with none.
func (c *Cluster) topology() *source.Topology {
	if c.coll == nil {
		return nil
	}
	return c.coll.Latest().Topology
}

// speed adds how fast a job that runs goes, and when it would end at that speed.
func speed(c *Cluster, job *store.ReplayJob) {
	if c.replays == nil {
		return
	}
	// A pause that the base could not take (a full disk) is told all the same.
	if c.replays.Show(job); job.State != store.ReplayRunning {
		return
	}
	rate, ok := c.replays.Rate(job.ID)
	if !ok {
		return
	}
	job.RateNow = rate
	job.EndsAt = endsAt(c.clk.Now(), rate, *job)
}

// endsAt is when what is left is produced at that rate (Unix ms); 0 when nothing is left, or when the bound of the job
// stops it before.
func endsAt(now time.Time, rate float64, job store.ReplayJob) int64 {
	left := job.LeftMessages
	if rate <= 0 || left <= 0 || job.Spec.Limit > 0 && left > int64(job.Spec.Limit)-job.DoneMessages {
		return 0
	}
	return now.Add(time.Duration(float64(left) / rate * float64(time.Second))).UnixMilli()
}

// keptUntil is until when the retention of the source keeps what a job has left to replay: the oldest date of the
// range plus retention.ms, which holds for all of them; -1 when nothing expires. 0 when that cannot be said: no
// reading, a size limit or a compaction that may take messages at any time, or a range given without a date.
func keptUntil(topo *source.Topology, job store.ReplayJob) int64 {
	if topo == nil || job.LeftMessages <= 0 || job.State != store.ReplayRunning && job.State != store.ReplayPaused {
		return 0
	}
	i := slices.IndexFunc(topo.Topics, func(t source.Topic) bool { return t.Name == job.Source })
	if i < 0 {
		return 0
	}
	t := topo.Topics[i]
	switch {
	case !t.RetentionRead || t.RetentionBytes > 0 || strings.Contains(t.CleanupPolicy, "compact"):
		return 0
	case t.RetentionMs < 0:
		return -1
	case job.Spec.Since <= 0:
		return 0
	}
	return job.Spec.Since + t.RetentionMs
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
	topo := c.topology()
	for i := range jobs {
		jobs[i].KeptUntil = keptUntil(topo, jobs[i])
		h.hide(r, c, &jobs[i])
		speed(c, &jobs[i])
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
	job.KeptUntil = keptUntil(c.topology(), job)
	h.hide(r, c, &job)
	speed(c, &job)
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
	view := replayDetail{Job: job, Items: items}
	if job.Partitions > rowsShown {
		all, err := h.s.Store().ReplayItems(r.Context(), id, 1<<30, 0)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		view.Progress = progressOf(all)
	}
	h.replayTargetOf(r, c, job, &view)
	api.WriteJSON(w, http.StatusOK, view)
}

// rowsShown is how many partitions a screen draws one by one; beyond, the progress comes in three rows.
const rowsShown = 14

type replayDetail struct {
	Job      store.ReplayJob    `json:"job"`
	Items    []store.ReplayItem `json:"items"`
	Progress *replayProgress    `json:"progress,omitempty"`
	// TargetPartitions and TargetReaders come from the last reading of the target cluster: absent when the
	// caller does not see it or when the reading does not say.
	TargetPartitions int      `json:"target_partitions,omitempty"`
	TargetReaders    []string `json:"target_readers,omitzero"`
}

// replayRows adds up the partitions of one row of the progress.
type replayRows struct {
	Partitions int   `json:"partitions"`
	Messages   int64 `json:"messages"`
	Done       int64 `json:"done"`
}

func (g *replayRows) add(it store.ReplayItem) {
	g.Partitions++
	g.Messages += it.Messages
	g.Done += it.DoneMessages
}

// replayProgress is the job in three rows: the partitions before the one being read, that one, and those after.
type replayProgress struct {
	Before  replayRows `json:"before"`
	Current replayRows `json:"current"`
	After   replayRows `json:"after"`
}

// progressOf splits the partitions, in the order the job reads them, at the first one not read to its end.
func progressOf(items []store.ReplayItem) *replayProgress {
	k := slices.IndexFunc(items, func(it store.ReplayItem) bool { return !it.Finished() })
	if k < 0 {
		k = len(items)
	}
	out := &replayProgress{}
	for i, it := range items {
		switch {
		case i < k:
			out.Before.add(it)
		case i == k:
			out.Current.add(it)
		default:
			out.After.add(it)
		}
	}
	return out
}

// replayTargetOf adds what the last reading of the target cluster says of the target topic.
func (h *handlers) replayTargetOf(r *http.Request, c *Cluster, job store.ReplayJob, view *replayDetail) {
	to := c
	if job.TargetCluster != "" && job.TargetCluster != c.Cfg.ID {
		var ok bool
		if to, ok = h.reg.Get(job.TargetCluster); !ok || !h.visible(r, job.TargetCluster) || to.coll == nil {
			return
		}
	}
	snap := to.coll.Latest()
	if snap.Topology == nil {
		return
	}
	for _, t := range snap.Topology.Topics {
		if t.Name == job.Target {
			view.TargetPartitions = len(t.Partitions)
		}
	}
	if view.TargetPartitions == 0 || snap.Offsets == nil {
		return
	}
	readers := readersOf(snap.Topology.Groups, snap.Offsets, job.Target)
	// A coordinator that did not answer hides groups: none found is then not none.
	if len(readers) > 0 || !snap.Topology.GroupsIncomplete {
		view.TargetReaders = readers
	}
}

// readersOf are the consumer groups that will read what comes on the topic: they have a position on it, or members
// that are assigned some of it. Never nil.
func readersOf(groups []source.Group, offs *source.OffsetsSample, topic string) []string {
	readers := map[string]bool{}
	if offs != nil {
		for group, topics := range offs.Commits {
			if _, ok := topics[topic]; ok {
				readers[group] = true
			}
		}
	}
	for _, g := range groups {
		for _, m := range g.Members {
			if _, ok := m.Assigned[topic]; ok {
				readers[g.Name] = true
			}
		}
	}
	return append([]string{}, slices.Sorted(maps.Keys(readers))...)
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
