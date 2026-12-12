package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"

	"koncierge/internal/api"
	"koncierge/internal/diag"
	"koncierge/internal/operations"
	"koncierge/internal/store"
)

const (
	maxOperationHours = 12
	maxOperationAhead = 30 * 24 * 3600_000 // a window is programmed at 30 days at most
)

// operationBody is what a person declares: the brokers resolved by the screen (a machine or a rack named picks theirs), the unit
// they restart by, how many at a time, when it starts (0: now) and for how many hours.
type operationBody struct {
	Kind     string  `json:"kind"`
	Brokers  []int32 `json:"brokers"`
	Rack     string  `json:"rack,omitempty"`
	Machine  string  `json:"machine,omitempty"`
	Unit     string  `json:"unit"`
	Parallel int     `json:"parallel"`
	Start    int64   `json:"start"`
	Hours    int     `json:"hours"`
	Note     string  `json:"note"`
}

// operationPlan is a declaration checked against the latest capture: its units and its window.
type operationPlan struct {
	In         diag.Input
	Defs       []operations.UnitDef
	Start, End int64
	Brokers    []int32
}

// plan checks a declaration. It reads the collection only.
func (h *handlers) operationPlan(r *http.Request, c *Cluster, b operationBody) (operationPlan, error) {
	var p operationPlan
	switch b.Kind {
	case store.OperationRollingRestart, store.OperationSystemPatches, store.OperationVersionUpgrade:
	default:
		return p, api.BadRequest("an operation is a rolling restart, patches of the systems or an upgrade")
	}
	switch b.Unit {
	case diag.ScopeBroker, diag.ScopeMachine, diag.ScopeRack:
	default:
		return p, api.BadRequest("the unit is a broker, a machine or a rack")
	}
	if b.Parallel < 1 || b.Parallel > 2 || (b.Parallel == 2 && b.Unit == diag.ScopeRack) {
		return p, api.BadRequest("one unit at a time, or two in the same rack (not for a rack)")
	}
	if b.Hours < 1 || b.Hours > maxOperationHours {
		return p, api.BadRequest("an operation lasts from 1 to 12 hours")
	}
	now := h.reg.clk.Now().UnixMilli()
	p.Start = b.Start
	if p.Start <= 0 {
		p.Start = now
	}
	if p.Start < now-60_000 || p.Start > now+maxOperationAhead {
		return p, api.BadRequest("an operation starts now or later, within 30 days")
	}
	p.End = p.Start + int64(b.Hours)*3600_000
	if len(b.Brokers) == 0 {
		return p, api.BadRequest("name the brokers of the operation")
	}
	in, ok := c.operationInput(r.Context())
	if !ok {
		return p, api.Error(http.StatusServiceUnavailable, "not_started", "no capture of the cluster yet")
	}
	known := map[int32]bool{}
	for _, br := range in.Topology.Brokers {
		known[br.ID] = true
	}
	for id := range in.Known {
		known[id] = true
	}
	p.Brokers = slices.Clone(b.Brokers)
	slices.Sort(p.Brokers)
	p.Brokers = slices.Compact(p.Brokers)
	for _, id := range p.Brokers {
		if !known[id] {
			return p, api.BadRequest("broker " + strconv.Itoa(int(id)) + " is not one of the cluster")
		}
	}
	p.In, p.Defs = in, operations.Units(in, b.Unit, p.Brokers)
	if len(p.Defs) == 0 {
		return p, api.BadRequest("no unit in this scope")
	}
	return p, nil
}

type previewUnit struct {
	Unit        string  `json:"unit"`
	Brokers     []int32 `json:"brokers"`
	Rack        string  `json:"rack"`
	Machine     string  `json:"machine,omitempty"`
	Expected    bool    `json:"expected"` // the alert of its loss will be expected: nothing sent
	Offline     int     `json:"offline"`
	UnderMinISR int     `json:"under_min_isr"`
	Structural  int     `json:"structural"`
	Safe        bool    `json:"safe"`
}

type structuralTopic struct {
	Name       string `json:"name"`
	Partitions int    `json:"partitions"`
}

// operationPreviewOut is what the declaration would do, before any click: the units, for each one whether the alert of its loss
// will be expected or will go out and what it puts under its minimum, the topics whose minimum equals their factor, the state of the
// cluster at the start, the usual duration of a unit. Nothing is written, nothing is read from the cluster.
type operationPreviewOut struct {
	Start, End int64                   `json:"-"`
	Units      []previewUnit           `json:"units"`
	Structural []structuralTopic       `json:"structural"`
	Safe       bool                    `json:"safe"`
	Before     operations.ClusterState `json:"before"`
	// UsualMs is the usual time of a unit from its stop to its replicas back in the ISR, from the operations that ended; 0: none yet.
	UsualMs int64 `json:"usual_ms"`
	// Overlap is the operation whose window this one meets; the declaration would be refused (409).
	Overlap *store.Operation `json:"overlap,omitempty"`
	From    int64            `json:"from"`
	To      int64            `json:"to"`
}

func (h *handlers) operationPreview(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	var body operationBody
	if err := api.DecodeJSON(r, &body); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	p, err := h.operationPlan(r, c, body)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	out := operationPreviewOut{From: p.Start, To: p.End, Units: []previewUnit{}, Structural: []structuralTopic{}, Safe: true}
	for i, cand := range operations.Evaluate(p.In, p.Defs) {
		d := p.Defs[i]
		out.Units = append(out.Units, previewUnit{Unit: d.ID, Brokers: d.Brokers, Rack: d.Rack, Machine: d.Machine,
			Expected: cand.Offline == 0 && cand.UnderMinISR == 0, Offline: cand.Offline, UnderMinISR: cand.UnderMinISR, Structural: cand.Structural, Safe: cand.Safe})
		out.Safe = out.Safe && cand.Safe
	}
	for i := range p.In.Topology.Topics {
		tp := &p.In.Topology.Topics[i]
		if len(tp.Partitions) > 0 && int(max(tp.MinISR, 1)) >= len(tp.Partitions[0].Replicas) {
			out.Structural = append(out.Structural, structuralTopic{tp.Name, len(tp.Partitions)})
		}
	}
	out.Before = operations.TakeSnapshot(p.In, nil).Cluster
	if o, over, err := h.s.Store().OverlappingOperation(ctx, c.Cfg.ID, p.Start, p.End); err != nil {
		h.s.Fail(w, r, err)
		return
	} else if over {
		o.Before, o.Expected, o.Report = nil, nil, nil
		out.Overlap = &o
	}
	out.UsualMs = h.usualUnitTime(ctx, c.Cfg.ID)
	api.WriteJSON(w, http.StatusOK, out)
}

// usualUnitTime is the mean time a unit took, from its stop to its replicas back in the ISR, in the operations of the cluster that
// ended (0: none).
func (h *handlers) usualUnitTime(ctx context.Context, cluster string) int64 {
	ops, err := h.s.Store().Operations(ctx, cluster, 0, 0)
	if err != nil {
		return 0
	}
	var sum, n int64
	for _, o := range ops {
		if o.Ended == 0 {
			continue
		}
		us, err := h.s.Store().OperationUnits(ctx, o.ID)
		if err != nil {
			continue
		}
		for _, u := range us {
			if u.Down > 0 && u.Synced > u.Down && !u.Deduced {
				sum, n = sum+u.Synced-u.Down, n+1
			}
		}
	}
	if n == 0 {
		return 0
	}
	return sum / n
}

func (h *handlers) operationDeclare(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	var body operationBody
	if err := api.DecodeJSON(r, &body); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	p, err := h.operationPlan(r, c, body)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	if o, over, err := h.s.Store().OverlappingOperation(ctx, c.Cfg.ID, p.Start, p.End); err != nil {
		h.s.Fail(w, r, err)
		return
	} else if over {
		h.s.Fail(w, r, api.Error(http.StatusConflict, "operation_overlap", "an operation is already declared on this cluster for that period (number "+strconv.FormatInt(o.ID, 10)+"): end it or cancel it first"))
		return
	}
	scope, _ := json.Marshal(operations.Scope{Brokers: p.Brokers, Rack: body.Rack, Machine: body.Machine})
	var ids []string
	for _, d := range p.Defs {
		ids = append(ids, d.ID)
	}
	note := body.Note
	if r := []rune(note); len(r) > 500 {
		note = string(r[:500])
	}
	user := h.s.User(r).Name
	id, err := h.s.Store().AddOperation(ctx, store.Operation{Cluster: c.Cfg.ID, Kind: body.Kind, Scope: scope, Unit: body.Unit, Parallel: body.Parallel,
		Start: p.Start, End: p.End, Author: user, Note: note}, ids)
	var over *store.OverlapError
	if errors.As(err, &over) { // another declaration came in between the check and the insert
		h.s.Fail(w, r, api.Error(http.StatusConflict, "operation_overlap", "an operation is already declared on this cluster for that period (number "+strconv.FormatInt(over.With.ID, 10)+"): end it or cancel it first"))
		return
	}
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	h.s.Audit(r, "operation.declare", c.Cfg.ID+"/"+strconv.FormatInt(id, 10), map[string]any{"kind": body.Kind, "unit": body.Unit, "units": len(ids), "parallel": body.Parallel, "start": p.Start, "end": p.End})
	if c.ops != nil {
		_ = c.ops.Step(ctx) // starts it at once when it is for now
	}
	api.WriteJSON(w, http.StatusCreated, struct {
		ID    int64 `json:"id"`
		Start int64 `json:"start"`
		End   int64 `json:"end"`
	}{id, p.Start, p.End})
}

func (h *handlers) operationEnd(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	id, ok := h.operationID(w, r)
	if !ok {
		return
	}
	if c.ops == nil {
		h.s.Fail(w, r, api.Error(http.StatusServiceUnavailable, "not_started", "cluster not started"))
		return
	}
	done, err := c.ops.End(r.Context(), id, h.s.User(r).Name)
	if errors.Is(err, store.ErrNotFound) {
		h.s.Fail(w, r, api.NotFound("unknown operation"))
		return
	}
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if !done {
		h.s.Fail(w, r, api.Error(http.StatusConflict, "operation_not_active", "the operation is not in progress"))
		return
	}
	h.s.Audit(r, "operation.end", c.Cfg.ID+"/"+strconv.FormatInt(id, 10), nil)
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) operationCancel(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	id, ok := h.operationID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	if _, err := h.s.Store().Operation(ctx, c.Cfg.ID, id); errors.Is(err, store.ErrNotFound) {
		h.s.Fail(w, r, api.NotFound("unknown operation"))
		return
	} else if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	user := h.s.User(r).Name
	done, err := h.s.Store().EndOperation(ctx, id, h.reg.clk.Now().UnixMilli(), store.OperationEndedByCancelled, user, nil)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if !done {
		h.s.Fail(w, r, api.Error(http.StatusConflict, "operation_started", "only an operation that has not started can be cancelled"))
		return
	}
	h.s.Audit(r, "operation.cancel", c.Cfg.ID+"/"+strconv.FormatInt(id, 10), nil)
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) operationMark(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	id, ok := h.operationID(w, r)
	if !ok {
		return
	}
	if c.ops == nil {
		h.s.Fail(w, r, api.Error(http.StatusServiceUnavailable, "not_started", "cluster not started"))
		return
	}
	unit := r.PathValue("unit")
	err := c.ops.Mark(r.Context(), id, unit, h.s.User(r).Name)
	switch {
	case errors.Is(err, store.ErrNotFound):
		h.s.Fail(w, r, api.NotFound("unknown operation or unit"))
		return
	case errors.Is(err, operations.ErrNotActive):
		h.s.Fail(w, r, api.Error(http.StatusConflict, "operation_not_active", "the operation is not in progress"))
		return
	case err != nil:
		h.s.Fail(w, r, err)
		return
	}
	h.s.Audit(r, "operation.mark", c.Cfg.ID+"/"+strconv.FormatInt(id, 10)+"/"+unit, nil)
	w.WriteHeader(http.StatusNoContent)
}
