package clusters

import (
	"cmp"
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
	s.Handle("GET /api/v1/clusters/{id}/operations/live", api.Reader, h.operationsLive)
	s.Handle("GET /api/v1/clusters/{id}/operations/{operation}", api.Reader, h.operationGet)
	s.Handle("POST /api/v1/clusters/{id}/operations/preview", api.Operator, h.operationPreview)
	s.Handle("POST /api/v1/clusters/{id}/operations", api.Operator, h.operationDeclare)
	s.Handle("POST /api/v1/clusters/{id}/operations/{operation}/end", api.Operator, h.operationEnd)
	s.Handle("POST /api/v1/clusters/{id}/operations/{operation}/cancel", api.Operator, h.operationCancel)
	s.Handle("POST /api/v1/clusters/{id}/operations/{operation}/units/{unit}/mark", api.Operator, h.operationMark)
}

// OutsideBar is a stretch of changes of replicas that no job of Koncierge explains: a bar "outside Koncierge" of the frieze.
type OutsideBar struct {
	From       int64 `json:"from"`
	To         int64 `json:"to"`
	Count      int   `json:"count"`      // changes
	Partitions int   `json:"partitions"` // distinct partitions that changed
}

// outsideBarGap is the silence that ends a stretch of changes of replicas that no job explains.
const outsideBarGap = 5 * time.Minute

// outsideBars gives the bars outside Koncierge of a period of a cluster: the changes of replicas that MatchMoveJobs ties to no job of
// Koncierge, joined in stretches (v31, F1b matching, read from the history of the cluster: nothing is read from the cluster itself).
// missing is true when the history could not be read: no bar then does not mean nothing outside.
func (h *handlers) outsideBars(ctx context.Context, c *Cluster, from, to int64) (bars []OutsideBar, partitions int, missing bool, err error) {
	interval := func(string) time.Duration { return captureInterval(c.Cfg.Collect) }
	return outsideBarsRead(ctx, h.reg.ChangeSources([]string{c.Cfg.ID}), h.s.Store(), interval, from, to)
}

// outsideBarsOf reads every page of the changes of replicas of the period (the cursor is followed to the end) and joins in bars
// those that no job ties. The clusters whose history cannot be read (page.Missing) are left out, as this route does not say so yet.
func outsideBarsOf(ctx context.Context, sources []ChangeSource, jobs JobReader, interval func(string) time.Duration, from, to int64) ([]OutsideBar, error) {
	bars, _, _, err := outsideBarsRead(ctx, sources, jobs, interval, from, to)
	return bars, err
}

// outsideBarsRead is outsideBarsOf that also gives the partitions moved outside Koncierge, each counted once over the whole period
// (a partition in two bars is one), and says whether a history could not be read.
func outsideBarsRead(ctx context.Context, sources []ChangeSource, jobs JobReader, interval func(string) time.Duration, from, to int64) ([]OutsideBar, int, bool, error) {
	var missing bool
	var changes []Change
	var after *ChangeCursor
	for {
		page, err := ReadChanges(ctx, sources, ChangeQuery{Families: []string{store.FamilyMoves}, From: from, To: to, Limit: 5000, After: after})
		if err != nil {
			return nil, 0, false, err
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
		return nil, 0, false, err
	}
	var at []int64
	var alone []Change // those no job explains
	for _, ch := range changes {
		if ch.Type == store.EvReplicasChanged {
			if _, ok := tied[ch.ID]; !ok {
				at = append(at, ch.TsHi)
				alone = append(alone, ch)
			}
		}
	}
	bars := joinOutside(at)
	return bars, countPartitions(bars, alone), missing, nil
}

// countPartitions counts in each bar the distinct partitions of the changes that made it, and gives the distinct partitions of the
// whole period: one moved in two bars is two in the bars and one in the total.
func countPartitions(bars []OutsideBar, changes []Change) int {
	seen, all := map[string]bool{}, map[string]bool{}
	for _, ch := range changes {
		i, _ := slices.BinarySearchFunc(bars, ch.TsHi, func(b OutsideBar, t int64) int { return cmp.Compare(b.To, t) })
		all[ch.Cluster+" "+ch.Subject] = true
		if key := strconv.Itoa(i) + " " + ch.Cluster + " " + ch.Subject; !seen[key] {
			seen[key] = true
			bars[i].Partitions++
		}
	}
	return len(all)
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
	// From the report once ended, from the runner while in progress; absent when neither says it.
	Held         *int `json:"held,omitempty"`
	NotPreferred *int `json:"not_preferred,omitempty"`
	// NotPreferredWaiting is how many of NotPreferred wait for their preferred replica to be in the ISR; absent when 0 or not known.
	NotPreferredWaiting *int `json:"not_preferred_waiting,omitempty"`
	Restarts            *int `json:"restarts,omitempty"`
}

// tell fills what the report of an ended operation says, or the runner of the one in progress.
func (out *operationOut) tell(c *Cluster, o store.Operation) {
	if len(o.Report) > 0 {
		var rp struct {
			Expected     *[]json.RawMessage `json:"expected"`
			NotPreferred *int               `json:"not_preferred"`
			Waiting      *int               `json:"not_preferred_waiting"`
			Restarts     *int               `json:"restarts"`
		}
		if json.Unmarshal(o.Report, &rp) != nil {
			return
		}
		if rp.Expected != nil {
			n := len(*rp.Expected)
			out.Held = &n
		}
		out.NotPreferred, out.NotPreferredWaiting, out.Restarts = rp.NotPreferred, rp.Waiting, rp.Restarts
		return
	}
	if c.ops == nil || !o.Active() {
		return
	}
	st, ok := c.ops.Current()
	if !ok || st.Op.ID != o.ID || st.At == 0 {
		return
	}
	held, away, restarts := len(st.Held), operations.NotPreferred(st.Cur), 0
	for _, u := range st.Units {
		restarts += u.Restarts
	}
	out.Held, out.NotPreferred, out.Restarts = &held, &away, &restarts
	if w := operations.NotPreferredWaiting(st.Cur); w > 0 {
		out.NotPreferredWaiting = &w
	}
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
		items[i].tell(c, o)
		for _, u := range units {
			items[i].Units[u.State]++
		}
	}
	upper := to
	if upper <= 0 {
		upper = 1<<62 - 1
	}
	jobs, err := h.s.Store().MoveJobsNearCounted(ctx, c.Cfg.ID, from, upper)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// outside=0: the bands do not read the history for the bars outside Koncierge.
	outside, outsidePartitions, outsideMissing := []OutsideBar{}, 0, false
	if r.URL.Query().Get("outside") != "0" {
		if outside, outsidePartitions, outsideMissing, err = h.outsideBars(ctx, c, from, to); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	seen, seenMore, seenMissing, err := h.seenGroups(ctx, c, ops, from, to)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// jobs_more: as many jobs of the period as are read at most: older ones of the period may be missing.
	jobsMore := len(jobs) >= store.NearJobsMost
	api.WriteJSON(w, http.StatusOK, struct {
		Operations         []operationOut  `json:"operations"`
		Jobs               []store.MoveJob `json:"jobs"`
		Outside            []OutsideBar    `json:"outside"`
		OutsidePartitions  int             `json:"outside_partitions"`
		OutsideMissing     bool            `json:"outside_missing,omitempty"`
		JobsMore           bool            `json:"jobs_more,omitempty"`
		Seen               []seenGroupOut  `json:"seen"`
		SeenMore           int             `json:"seen_more,omitempty"`
		SeenJournalMissing bool            `json:"seen_journal_missing,omitempty"`
	}{items, jobs, outside, outsidePartitions, outsideMissing, jobsMore, seen, seenMore, seenMissing})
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
	// Course, Held and Forecast are told by the route of one operation; each is absent when it is not known.
	Course   *operations.Course         `json:"course,omitempty"`
	Held     []operations.ExpectedAlert `json:"held,omitempty"`
	Forecast *operations.ForecastResult `json:"forecast,omitempty"`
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
	out, err := h.detailOf(ctx, c, op)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if err := h.operationOutlook(ctx, c, op, &out); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	out.Around = h.aroundView(ctx, c, op, h.s.User(r).RoleOn(c.Cfg.ID) == auth.RoleOperator)
	api.WriteJSON(w, http.StatusOK, out)
}

// detailOf is an operation with its units and, when it is the one followed, what the runner knows of it.
func (h *handlers) detailOf(ctx context.Context, c *Cluster, op store.Operation) (operationDetail, error) {
	id := op.ID
	units, err := h.s.Store().OperationUnits(ctx, id)
	if err != nil {
		return operationDetail{}, err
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
	return out, nil
}

// operationOutlook adds what went and what is to come of one operation: its course, the alerts it holds back and its forecast.
func (h *handlers) operationOutlook(ctx context.Context, c *Cluster, op store.Operation, d *operationDetail) error {
	var ask *operations.CourseInput
	running := op.Ended == 0
	if running {
		in := liveInput{Now: c.clk.Now().UnixMilli(), EveryMs: c.seenEvery(), Operation: d}
		if di, ok := c.operationInput(ctx); ok {
			in.In = di
		}
		if c.ops != nil && op.Active() {
			if s, ok := c.ops.Current(); ok && s.Op.ID == op.ID {
				in.State = &s
			}
		}
		var err error
		if in.UsualOf, err = c.usualStops(ctx); err != nil {
			return err
		}
		if in.State != nil {
			if in.LedAt, err = c.ledSince(ctx, op.Started); err != nil {
				return err
			}
		}
		var live operationsLive
		live, ask = liveOf(in)
		d.Held, d.Forecast = live.Held, live.Forecast
	} else if op.Started > 0 {
		var expected []operations.ExpectedAlert
		_ = json.Unmarshal(op.Expected, &expected)
		var report operations.Report
		_ = json.Unmarshal(op.Report, &report)
		d.Held = operations.HeldOfReport(report.Expected, expected)
		var before operations.Snapshot
		_ = json.Unmarshal(op.Before, &before)
		ask = &operations.CourseInput{From: op.Started, To: op.Ended}
		if before.At > 0 {
			led, err := c.ledSince(ctx, op.Started)
			if err != nil {
				return err
			}
			ask.Stops = allLed(leaderStops(d.Defs, d.Units, before, led))
		}
	}
	if ask == nil || c.hist == nil {
		return nil
	}
	var err error
	d.Course, err = c.courseOf(ctx, *ask, running)
	return err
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
