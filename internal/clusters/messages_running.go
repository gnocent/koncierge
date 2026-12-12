package clusters

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"koncierge/internal/api"
)

// errStopped is the cause of the end of a reading that its author stopped: the page it was reading is given
// with what it found, stopped: "stopped".
var errStopped = errors.New("the reading was stopped by its author")

// maxRunning bounds the readings that are in progress, all authors together: each holds a state in memory.
const maxRunning = 256

// runIDPattern is what a caller may name its reading with.
var runIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// partCounters count what the reading of a partition has done, for the screen that watches it.
type partCounters struct {
	scanned, kept, bytes atomic.Int64
	// todo is the offsets that the window holds, -1 when it is not known.
	todo atomic.Int64
	done atomic.Bool
}

// running is a reading in progress that its author named: the counters of its partitions and the way to stop
// it. Kept in memory from the start of the reading to its end, bound to its author.
type running struct {
	id, owner, cluster, topic string
	began                     time.Time
	stop                      context.CancelCauseFunc

	mu    sync.Mutex
	parts map[int32]*partCounters
}

// part gives the counters of a partition, made on the first ask.
func (r *running) part(id int32) *partCounters {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.parts == nil {
		r.parts = map[int32]*partCounters{}
	}
	pc := r.parts[id]
	if pc == nil {
		pc = &partCounters{}
		pc.todo.Store(-1)
		r.parts[id] = pc
	}
	return pc
}

// runs are the readings in progress, by author and name.
type runs struct {
	mu sync.Mutex
	by map[string]*running
}

func runKey(owner, id string) string { return owner + "\x00" + id }

// begin registers a reading; false when the name is taken by a reading of the same author that goes on, or
// when there are too many.
func (rs *runs) begin(r *running) bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.by == nil {
		rs.by = map[string]*running{}
	}
	k := runKey(r.owner, r.id)
	if rs.by[k] != nil || len(rs.by) >= maxRunning {
		return false
	}
	rs.by[k] = r
	return true
}

func (rs *runs) end(r *running) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.by[runKey(r.owner, r.id)] == r {
		delete(rs.by, runKey(r.owner, r.id))
	}
}

func (rs *runs) find(owner, cluster, topic, id string) *running {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if r := rs.by[runKey(owner, id)]; r != nil && r.cluster == cluster && r.topic == topic {
		return r
	}
	return nil
}

// watch makes a reading that names itself (the parameter id) stoppable and watchable: it gives the context of the
// reading, whose cause says when its author stopped it, the reading registered (nil when it has no id) and what
// ends it. A name that is not valid, or taken, is a 400.
func (h *handlers) watch(w http.ResponseWriter, r *http.Request, c *Cluster, topic string, ctx context.Context) (context.Context, *running, func(), bool) {
	ctx, stop := context.WithCancelCause(ctx)
	id := r.URL.Query().Get("id")
	if id == "" {
		return ctx, nil, func() { stop(nil) }, true
	}
	if !runIDPattern.MatchString(id) {
		stop(nil)
		h.s.Fail(w, r, api.BadRequest("id is 1 to 64 letters, digits, - or _"))
		return nil, nil, nil, false
	}
	run := &running{id: id, owner: h.s.User(r).Name, cluster: c.Cfg.ID, topic: topic, began: time.Now(), stop: stop}
	if !h.runs.begin(run) {
		stop(nil)
		h.s.Fail(w, r, api.Error(http.StatusConflict, "reading_exists", "a reading of yours has this id, or there are too many readings"))
		return nil, nil, nil, false
	}
	return ctx, run, func() { h.runs.end(run); stop(nil) }, true
}

// stoppedByAuthor says that the reading of ctx ended because its author stopped it.
func stoppedByAuthor(ctx context.Context) bool { return errors.Is(context.Cause(ctx), errStopped) }

type progressPart struct {
	Partition int32 `json:"partition"`
	Scanned   int64 `json:"scanned"`
	Kept      int64 `json:"kept"`
	Bytes     int64 `json:"bytes"`
	// Todo is the offsets that the window of the partition holds, absent when it is not known (a window by dates).
	Todo *int64 `json:"todo,omitempty"`
	Done bool   `json:"done"`
}

// progress tells how far a reading of the caller is, by partition: counts and sizes only, never a content. A
// reading that is over, or is not the caller's, is a 404.
func (h *handlers) progress(w http.ResponseWriter, r *http.Request) {
	c, topic, ok := h.messageAccess(w, r)
	if !ok {
		return
	}
	run := h.runs.find(h.s.User(r).Name, c.Cfg.ID, topic, r.URL.Query().Get("id"))
	if run == nil {
		h.s.Fail(w, r, api.NotFound("no such reading in progress"))
		return
	}
	out := struct {
		ID         string         `json:"id"`
		ElapsedMS  int64          `json:"elapsed_ms"`
		Scanned    int64          `json:"scanned"`
		Kept       int64          `json:"kept"`
		Bytes      int64          `json:"bytes"`
		Partitions []progressPart `json:"partitions"`
	}{ID: run.id, ElapsedMS: time.Since(run.began).Milliseconds(), Partitions: []progressPart{}}
	run.mu.Lock()
	for id, pc := range run.parts {
		p := progressPart{Partition: id, Scanned: pc.scanned.Load(), Kept: pc.kept.Load(), Bytes: pc.bytes.Load(), Done: pc.done.Load()}
		if t := pc.todo.Load(); t >= 0 {
			p.Todo = &t
		}
		out.Partitions = append(out.Partitions, p)
		out.Scanned, out.Kept, out.Bytes = out.Scanned+p.Scanned, out.Kept+p.Kept, out.Bytes+p.Bytes
	}
	run.mu.Unlock()
	sortProgress(out.Partitions)
	api.WriteJSON(w, http.StatusOK, out)
}

func sortProgress(ps []progressPart) {
	for i := 1; i < len(ps); i++ {
		for j := i; j > 0 && ps[j].Partition < ps[j-1].Partition; j-- {
			ps[j], ps[j-1] = ps[j-1], ps[j]
		}
	}
}

// stopReading ends a reading of the caller: the request that runs it gives back its page with what it found
// (stopped: "stopped"). A reading that is over, or is not the caller's, is a 404.
func (h *handlers) stopReading(w http.ResponseWriter, r *http.Request) {
	c, topic, ok := h.messageAccess(w, r)
	if !ok {
		return
	}
	run := h.runs.find(h.s.User(r).Name, c.Cfg.ID, topic, r.PathValue("run"))
	if run == nil {
		h.s.Fail(w, r, api.NotFound("no such reading in progress"))
		return
	}
	run.stop(errStopped)
	w.WriteHeader(http.StatusNoContent)
}
