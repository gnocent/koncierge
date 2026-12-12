package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/operations"
	"koncierge/internal/store"
)

// registerOperations adds the routes of the operations declared on a cluster (v31, F2): the reads here, the writes in
// operations_write.go. None of them writes to the cluster, and none reads it: they answer from the collection and the base.
func registerOperations(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/operations", api.Reader, h.operationList)
	s.Handle("GET /api/v1/clusters/{id}/operations/around", api.Reader, h.operationAroundJob)
	s.Handle("GET /api/v1/clusters/{id}/operations/current", api.Reader, h.operationCurrent)
	s.Handle("GET /api/v1/clusters/{id}/operations/{operation}", api.Reader, h.operationGet)
	s.Handle("POST /api/v1/clusters/{id}/operations/preview", api.Operator, h.operationPreview)
	s.Handle("POST /api/v1/clusters/{id}/operations", api.Operator, h.operationDeclare)
	s.Handle("POST /api/v1/clusters/{id}/operations/{operation}/end", api.Operator, h.operationEnd)
	s.Handle("POST /api/v1/clusters/{id}/operations/{operation}/cancel", api.Operator, h.operationCancel)
	s.Handle("POST /api/v1/clusters/{id}/operations/{operation}/units/{unit}/mark", api.Operator, h.operationMark)
}

// OutsideBar is a stretch of changes of replicas that no job of Koncierge explains: a bar "outside Koncierge" of the frieze.
type OutsideBar struct {
	From  int64 `json:"from"`
	To    int64 `json:"to"`
	Count int   `json:"count"`
}

// outsideBarGap is the silence that ends a stretch of changes of replicas that no job explains.
const outsideBarGap = 5 * time.Minute

// outsideBars gives the bars outside Koncierge of a period of a cluster: the changes of replicas that MatchMoveJobs ties to no job of
// Koncierge, joined in stretches (v31, F1b matching, read from the history of the cluster: nothing is read from the cluster itself).
// missing is true when the history could not be read: no bar then does not mean nothing outside.
func (h *handlers) outsideBars(ctx context.Context, c *Cluster, from, to int64) (bars []OutsideBar, missing bool, err error) {
	interval := func(string) time.Duration { return captureInterval(c.Cfg.Collect) }
	return outsideBarsRead(ctx, h.reg.ChangeSources([]string{c.Cfg.ID}), h.s.Store(), interval, from, to)
}

// outsideBarsOf reads every page of the changes of replicas of the period (the cursor is followed to the end) and joins in bars
// those that no job ties. The clusters whose history cannot be read (page.Missing) are left out, as this route does not say so yet.
func outsideBarsOf(ctx context.Context, sources []ChangeSource, jobs JobReader, interval func(string) time.Duration, from, to int64) ([]OutsideBar, error) {
	bars, _, err := outsideBarsRead(ctx, sources, jobs, interval, from, to)
	return bars, err
}

// outsideBarsRead is outsideBarsOf that also says whether a history could not be read.
func outsideBarsRead(ctx context.Context, sources []ChangeSource, jobs JobReader, interval func(string) time.Duration, from, to int64) ([]OutsideBar, bool, error) {
	var missing bool
	var changes []Change
	var after *ChangeCursor
	for {
		page, err := ReadChanges(ctx, sources, ChangeQuery{Families: []string{store.FamilyMoves}, From: from, To: to, Limit: 5000, After: after})
		if err != nil {
			return nil, false, err
		}
		missing = missing || len(page.Missing) > 0
		changes = append(changes, page.Changes...)
		if page.Cursor == nil {
			break
		}
		after = page.Cursor
	}
	tied, err := MatchMoveJobs(ctx, jobs, changes, interval)
	if err != nil {
		return nil, false, err
	}
	var at []int64
	for _, ch := range changes {
		if ch.Type == store.EvReplicasChanged {
			if _, ok := tied[ch.ID]; !ok {
				at = append(at, ch.TsHi)
			}
		}
	}
	return joinOutside(at), missing, nil
}

// joinOutside joins in bars the dates of the changes that no job explains, a silence of outsideBarGap ending a bar.
func joinOutside(at []int64) []OutsideBar {
	slices.Sort(at)
	out := []OutsideBar{}
	for _, t := range at {
		if n := len(out); n > 0 && t-out[n-1].To <= outsideBarGap.Milliseconds() {
			out[n-1].To, out[n-1].Count = t, out[n-1].Count+1
			continue
		}
		out = append(out, OutsideBar{From: t, To: t, Count: 1})
	}
	return out
}

// operationOut is an operation as the list shows it: what it holds without its state before, and its units counted by state.
type operationOut struct {
	store.Operation
	State    string         `json:"state"` // programmed, active, ended
	Units    map[string]int `json:"units"`
	Reported bool           `json:"reported,omitempty"` // a report was frozen at its end
}

func operationStateOf(o store.Operation) string {
	switch {
	case o.Ended > 0:
		return "ended"
	case o.Started > 0:
		return "active"
	}
	return "programmed"
}

func (h *handlers) operationList(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	from, to, err := periodOf(r)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	ops, err := h.s.Store().Operations(ctx, c.Cfg.ID, from, to)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	items := make([]operationOut, len(ops))
	for i, o := range ops {
		units, err := h.s.Store().OperationUnits(ctx, o.ID)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		items[i] = operationOut{Operation: o, State: operationStateOf(o), Units: map[string]int{}, Reported: len(o.Report) > 0}
		items[i].Before, items[i].Expected, items[i].Report = nil, nil, nil
		for _, u := range units {
			items[i].Units[u.State]++
		}
	}
	jobs, err := h.s.Store().MoveJobs(ctx, c.Cfg.ID, jobsListed)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	upper := to
	if upper <= 0 {
		upper = 1<<62 - 1
	}
	oldestListed := int64(1<<62 - 1)
	if len(jobs) > 0 {
		oldestListed = jobs[len(jobs)-1].Created // before the filter: jobs[:0] below rewrites the array
	}
	inPeriod := jobs[:0]
	for _, j := range jobs {
		end := j.Ended
		if end == 0 {
			end = 1<<62 - 1
		}
		if j.Created < upper && end > from {
			inPeriod = append(inPeriod, j)
		}
	}
	// outside=0: the bands do not read the history for the bars outside Koncierge.
	outside, outsideMissing := []OutsideBar{}, false
	if r.URL.Query().Get("outside") != "0" {
		if outside, outsideMissing, err = h.outsideBars(ctx, c, from, to); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	seen, seenMore, seenMissing, err := h.seenGroups(ctx, c, ops, from, to)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// jobs_more: the list holds the last jobsListed jobs only; if it is full and the oldest starts after the period began, older
	// ones may be missing.
	jobsMore := len(jobs) >= jobsListed && oldestListed > from
	api.WriteJSON(w, http.StatusOK, struct {
		Operations         []operationOut  `json:"operations"`
		Jobs               []store.MoveJob `json:"jobs"`
		Outside            []OutsideBar    `json:"outside"`
		OutsideMissing     bool            `json:"outside_missing,omitempty"`
		JobsMore           bool            `json:"jobs_more,omitempty"`
		Seen               []seenGroupOut  `json:"seen"`
		SeenMore           int             `json:"seen_more,omitempty"`
		SeenJournalMissing bool            `json:"seen_journal_missing,omitempty"`
	}{items, inPeriod, outside, outsideMissing, jobsMore, seen, seenMore, seenMissing})
}

// periodOf reads from and to (ms) of a query; to absent or 0 is no end.
func periodOf(r *http.Request) (from, to int64, err error) {
	for _, p := range []struct {
		name string
		dst  *int64
	}{{"from", &from}, {"to", &to}} {
		if v := r.URL.Query().Get(p.name); v != "" {
			if *p.dst, err = strconv.ParseInt(v, 10, 64); err != nil || *p.dst < 0 {
				return 0, 0, api.BadRequest(p.name + " is a date in milliseconds")
			}
		}
	}
	return from, to, nil
}

func (h *handlers) operationID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("operation"), 10, 64)
	if err != nil {
		h.s.Fail(w, r, api.BadRequest("an operation is a number"))
		return 0, false
	}
	return id, true
}

// operationDetail is one operation with its units, its advice while it is in progress, what it expected and its report.
type operationDetail struct {
	Operation store.Operation       `json:"operation"`
	State     string                `json:"state"`
	Units     []store.OperationUnit `json:"units"`
	Defs      []operations.UnitDef  `json:"defs"`
	Advice    *operations.Advice    `json:"advice,omitempty"`
	Within    []string              `json:"within,omitempty"`
	Beyond    []string              `json:"beyond,omitempty"`
	// Expected are the alerts that the operation expected: nothing was sent for them.
	Expected json.RawMessage `json:"expected,omitempty"`
	Before   json.RawMessage `json:"before,omitempty"`
	Report   json.RawMessage `json:"report,omitempty"`
	// Around is what happened near it, once it ended (absent before).
	Around *aroundOut `json:"around,omitempty"`
}

func (h *handlers) operationGet(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	id, ok := h.operationID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	op, err := h.s.Store().Operation(ctx, c.Cfg.ID, id)
	if errors.Is(err, store.ErrNotFound) {
		h.s.Fail(w, r, api.NotFound("unknown operation"))
		return
	}
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	units, err := h.s.Store().OperationUnits(ctx, id)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	out := operationDetail{Operation: op, State: operationStateOf(op), Units: units, Expected: op.Expected, Before: op.Before, Report: op.Report}
	out.Operation.Before, out.Operation.Expected, out.Operation.Report = nil, nil, nil
	if c.ops != nil && op.Active() {
		if st, ok := c.ops.Current(); ok && st.Op.ID == id {
			out.Defs, out.Within, out.Beyond = st.Defs, st.Within, st.Beyond
			out.Units = st.Units
			if st.At > 0 {
				out.Advice = &st.Advice
			}
		}
	}
	if out.Defs == nil {
		var scope operations.Scope
		_ = json.Unmarshal(op.Scope, &scope)
		if in, ok := c.operationInput(ctx); ok {
			out.Defs = operations.Units(in, op.Unit, scope.Brokers)
		}
	}
	out.Around = h.aroundView(ctx, c, op, h.s.User(r).RoleOn(c.Cfg.ID) == auth.RoleOperator)
	api.WriteJSON(w, http.StatusOK, out)
}

// operationCurrent says the operation declared and in progress, for the line at the top of the pages: answered from the engine, it
// reads nothing of the cluster. Absent (null) when none is in progress.
func (h *handlers) operationCurrent(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Current *FleetOperation `json:"current"`
	}{c.declaredOf()})
}
