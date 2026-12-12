package clusters

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"context"
	"encoding/json"
	"koncierge/internal/api"
	"koncierge/internal/auth"

	"koncierge/internal/operations"
	"koncierge/internal/store"
)

// Around states, as the detail of an operation says them.
const (
	aroundPending     = "pending"      // ended, not worked out yet: DueAt says when
	aroundDone        = "done"         // worked out
	aroundNotComputed = "not_computed" // an operation: never worked out, and no longer will be; a job or a group seen: not worked out in time, ask again later
)

// aroundLineOut is a line of what happened near an operation as it is served: the numbers of the entries of the journal of audit
// (Via) never leave, only the names they stand for, and only to an operator of the cluster (By, AuditIDs).
type aroundLineOut struct {
	operations.Line
	Via      []int64  `json:"via,omitempty"` // shadows Line.Via and stays empty
	By       []string `json:"by,omitempty"`
	AuditIDs []int64  `json:"audit_ids,omitempty"`
}

// aroundOut is the DTO of what happened near an operation; the column itself is never served.
type aroundOut struct {
	State    string           `json:"state"`
	DueAt    int64            `json:"due_at,omitempty"` // pending: when it is worked out
	Grouped  []aroundLineOut  `json:"grouped,omitempty"`
	Head     []aroundLineOut  `json:"head,omitempty"`
	Rest     []aroundLineOut  `json:"rest,omitempty"`
	Jobs     []int64          `json:"jobs,omitempty"`
	RestMore int              `json:"rest_more,omitempty"`
	Gaps     []operations.Gap `json:"gaps,omitempty"`
	Missing  bool             `json:"missing,omitempty"`
}

// aroundView is the around of an operation that ended: nil for one that did not start or end. operator says who may see the names
// drawn from the journal of audit and its entry numbers.
func (h *handlers) aroundView(ctx context.Context, c *Cluster, op store.Operation, operator bool) *aroundOut {
	if op.Started == 0 || op.Ended == 0 {
		return nil
	}
	if len(op.Around) == 0 {
		now := c.clk.Now().UnixMilli()
		if now-op.Ended > operations.AroundGiveUp.Milliseconds() {
			return &aroundOut{State: aroundNotComputed}
		}
		due, _ := c.aroundDueAt(op)
		return &aroundOut{State: aroundPending, DueAt: due}
	}
	var a operations.Around
	if err := json.Unmarshal(op.Around, &a); err != nil {
		return &aroundOut{State: aroundNotComputed}
	}
	return h.aroundDTO(ctx, a, operator)
}

// aroundDTO turns a worked out around into what is served.
func (h *handlers) aroundDTO(ctx context.Context, a operations.Around, operator bool) *aroundOut {
	lines := func(in []operations.Line) []aroundLineOut {
		var out []aroundLineOut
		for _, l := range in {
			o := aroundLineOut{Line: l}
			if operator {
				for _, id := range l.Via {
					if e, err := h.s.Store().AuditByID(ctx, id); err == nil {
						o.By, o.AuditIDs = append(o.By, e.Actor), append(o.AuditIDs, id)
					}
				}
			}
			out = append(out, o)
		}
		return out
	}
	return &aroundOut{State: aroundDone, Grouped: lines(a.Grouped), Head: lines(a.Head), Rest: lines(a.Rest), Jobs: a.Jobs,
		RestMore: a.RestMore, Gaps: a.Gaps, Missing: a.Missing}
}

// operationAroundJob serves GET .../operations/around?job=: what happened near a job of moves that finished, worked out when it is
// read (same wait, same budget as an operation, nothing kept). A job that did not finish is a conflict.
func (h *handlers) operationAroundJob(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	if r.URL.Query().Get("seen") != "" {
		h.operationAroundSeen(w, r, c)
		return
	}
	id, err := strconv.ParseInt(r.URL.Query().Get("job"), 10, 64)
	if err != nil {
		h.s.Fail(w, r, api.BadRequest("job is the number of a job of moves"))
		return
	}
	ctx := r.Context()
	job, err := h.s.Store().MoveJobByID(ctx, c.Cfg.ID, id)
	if errors.Is(err, store.ErrNotFound) {
		h.s.Fail(w, r, api.NotFound("unknown job"))
		return
	}
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if job.Ended == 0 {
		h.s.Fail(w, r, api.Error(http.StatusConflict, "job_not_finished", "the job is not finished: nothing is said of what happened near it"))
		return
	}
	now := c.clk.Now().UnixMilli()
	due, paced := c.aroundDueAt(store.Operation{Ended: job.Ended})
	if now < due {
		api.WriteJSON(w, http.StatusOK, &aroundOut{State: aroundPending, DueAt: due})
		return
	}
	a, err := readAround(ctx, newAroundSources(c.Cfg.ID, c.hist, h.s.Store()), job.Brokers, job.Created, job.Ended, now, due, time.Duration(paced)*time.Millisecond)
	if err != nil {
		api.WriteJSON(w, http.StatusOK, &aroundOut{State: aroundNotComputed})
		return
	}
	api.WriteJSON(w, http.StatusOK, h.aroundDTO(ctx, a, h.s.User(r).RoleOn(c.Cfg.ID) == auth.RoleOperator))
}

// operationAroundSeen serves GET .../operations/around?seen=: what happened near a group of restarts that no operation declared,
// named by the date of its first departure (ms); worked out when it is read, as for a job. A group still open is a conflict.
func (h *handlers) operationAroundSeen(w http.ResponseWriter, r *http.Request, c *Cluster) {
	down, err := strconv.ParseInt(r.URL.Query().Get("seen"), 10, 64)
	if err != nil || down <= 0 {
		h.s.Fail(w, r, api.BadRequest("seen is the date, in milliseconds, of the first departure of a group of restarts"))
		return
	}
	ctx := r.Context()
	span := int64(13 * time.Hour / time.Millisecond) // a group lasts 12 h at most, and a departure joins one 15 min after a return
	ops, err := h.s.Store().Operations(ctx, c.Cfg.ID, down-span, down+span)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	groups, _, _, err := h.seenGroups(ctx, c, ops, down-span, down+span)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// The key is the first departure as the list gave it; the journal may have moved it by a few seconds since (the tolerance).
	tol := max(60_000, c.seenEvery())
	var found *seenGroupOut
	best := tol + 1
	for i := range groups {
		for _, x := range groups[i].Restarts {
			if d := abs64(x.Down - down); d <= tol && d < best {
				best, found = d, &groups[i]
			}
		}
	}
	if found == nil {
		h.s.Fail(w, r, api.NotFound("unknown group of restarts"))
		return
	}
	if found.To == 0 {
		h.s.Fail(w, r, api.Error(http.StatusConflict, "seen_not_finished", "a broker of the group is still away: nothing is said of what happened near it"))
		return
	}
	now := c.clk.Now().UnixMilli()
	due, paced := c.aroundDueAt(store.Operation{Ended: found.To})
	if now < due {
		api.WriteJSON(w, http.StatusOK, &aroundOut{State: aroundPending, DueAt: due})
		return
	}
	var brokers []int32
	for _, x := range found.Restarts {
		brokers = append(brokers, x.Broker)
	}
	a, err := readAround(ctx, newAroundSources(c.Cfg.ID, c.hist, h.s.Store()), brokers, found.From, found.To, now, due, time.Duration(paced)*time.Millisecond)
	if err != nil {
		api.WriteJSON(w, http.StatusOK, &aroundOut{State: aroundNotComputed})
		return
	}
	api.WriteJSON(w, http.StatusOK, h.aroundDTO(ctx, a, h.s.User(r).RoleOn(c.Cfg.ID) == auth.RoleOperator))
}
