package clusters

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/dashboard"
	"koncierge/internal/store"
)

// registerDashboards adds the routes of the dashboard of the caller for one cluster. They act only on the board of the person
// signed in, whatever their role: a reader writes their own board.
func registerDashboards(s *api.Server, h *handlers) {
	// The global dashboard has the same routes without {id}: its scope is "" and the visibility of the clusters of its
	// blocks is checked by hand (see dashScope).
	for _, base := range []string{"/api/v1/clusters/{id}/dashboard", "/api/v1/dashboard"} {
		s.Handle("GET "+base, api.Reader, h.dashboardGet)
		s.Handle("GET "+base+"/blocks/{bid}/data", api.Reader, h.dashboardData)
		s.Handle("PUT "+base+"/blocks/{bid}", api.Reader, h.dashboardPut)
		s.Handle("DELETE "+base+"/blocks/{bid}", api.Reader, h.dashboardDelete)
		s.Handle("POST "+base+"/blocks/{bid}/move", api.Reader, h.dashboardMove)
		s.Handle("POST "+base+"/blocks/{bid}/resize", api.Reader, h.dashboardResize)
		s.Handle("POST "+base+"/undo", api.Reader, h.dashboardUndo)
		s.Handle("GET "+base+"/catalogue", api.Reader, h.dashboardCatalogue)
		s.Handle("POST "+base+"/draft", api.Reader, h.dashboardDraft)
	}
	s.Handle("GET /api/v1/dashboard/scopes", api.Reader, h.dashboardScopes)
}

// dashScope is the scope of the dashboard a route is about: the cluster {id} (which the caller must see) or "" for the
// global one.
func (h *handlers) dashScope(w http.ResponseWriter, r *http.Request) (string, bool) {
	if r.PathValue("id") == "" {
		return "", true
	}
	// The board of a cluster is read and written even if the cluster did not start: it needs the registry and the
	// visibility, not a collection.
	id := r.PathValue("id")
	c, ok := h.reg.Get(id)
	if !ok || h.s.User(r).RoleOn(id) == auth.RoleNone {
		h.s.Fail(w, r, api.NotFound("unknown cluster"))
		return "", false
	}
	return c.Cfg.ID, true
}

// dashboardScopes lists the scopes where the caller has a dashboard, "" (the global one) included, without those of a
// cluster they no longer see.
func (h *handlers) dashboardScopes(w http.ResponseWriter, r *http.Request) {
	all, err := h.s.Store().DashboardScopes(r.Context(), h.s.User(r).Name)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	out := []string{}
	for _, sc := range all {
		if sc == "" || h.visible(r, sc) {
			out = append(out, sc)
		}
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Scopes []string `json:"scopes"`
	}{out})
}

type dashboardPos struct {
	Col int `json:"col"`
	Row int `json:"row"`
}

type dashboardForm struct {
	Name    string        `json:"name"`
	Min     dashboardSize `json:"min"`
	Default dashboardSize `json:"default"`
	Max     dashboardSize `json:"max"`
}

type dashboardSize struct {
	W int `json:"w"`
	H int `json:"h"`
}

// inaccessibleBlock is what a block of the global dashboard becomes for a person who no longer sees one of its clusters:
// its place, nothing of what it showed.
type inaccessibleBlock struct {
	ID           string `json:"id"`
	Form         string `json:"form"`
	W            int    `json:"w"`
	H            int    `json:"h"`
	Col          int    `json:"col"`
	Row          int    `json:"row"`
	Inaccessible bool   `json:"inaccessible"`
}

type dashboardView struct {
	Version int64           `json:"version"`
	Blocks  []any           `json:"blocks"` // dashboard.Block, or inaccessibleBlock
	Layout  []dashboardPos  `json:"layout"`
	Rows    int             `json:"rows"`
	Forms   []dashboardForm `json:"forms"`
	// Proposal is set by the read of the board of a cluster without any block: blocks ready to add, with their data.
	Proposal []dashProposal `json:"proposal,omitempty"`
}

// dashboardViewOf shows a version; visible, when given, says which clusters the caller sees: a block using another is reduced.
func dashboardViewOf(v store.DashboardVersion, visible func(cluster string) bool) (dashboardView, error) {
	d, err := decodeDashboard(v.Doc)
	if err != nil {
		return dashboardView{}, err
	}
	out := dashboardView{Version: v.ID, Blocks: make([]any, len(d.Blocks)), Rows: dashboard.Rows(d.Blocks), Layout: make([]dashboardPos, len(d.Blocks)), Forms: make([]dashboardForm, 0, len(dashboard.Forms))}
	for i, b := range d.Blocks {
		out.Blocks[i] = b
		if visible == nil {
			continue
		}
		if b.Form == "cluster_state" {
			// Kept while one cluster is seen, with the seen ones only (a copy: the stored document keeps all).
			var seen []string
			for _, cl := range b.Clusters {
				if visible(cl) {
					seen = append(seen, cl)
				}
			}
			if len(seen) > 0 {
				b.Clusters = seen
				out.Blocks[i] = b
				continue
			}
			out.Blocks[i] = inaccessibleBlock{ID: b.ID, Form: b.Form, W: b.W, H: b.H, Col: b.Col, Row: b.Row, Inaccessible: true}
			continue
		}
		for _, cl := range b.Clusters {
			if !visible(cl) {
				out.Blocks[i] = inaccessibleBlock{ID: b.ID, Form: b.Form, W: b.W, H: b.H, Col: b.Col, Row: b.Row, Inaccessible: true}
				break
			}
		}
	}
	for i, b := range d.Blocks {
		out.Layout[i] = dashboardPos{b.Col, b.Row}
	}
	for _, f := range dashboard.Forms {
		out.Forms = append(out.Forms, dashboardForm{f.Name, dashboardSize(f.Min), dashboardSize(f.Default), dashboardSize(f.Max)})
	}
	return out, nil
}

// decodeDashboard reads a stored document: none (or an empty one) is a dashboard without blocks.
func decodeDashboard(raw []byte) (dashboard.Doc, error) {
	d := dashboard.Doc{Schema: 1}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &d); err != nil {
			return d, err
		}
	}
	if d.Blocks == nil {
		d.Blocks = []dashboard.Block{}
	}
	dashboard.Upgrade(&d) // a document in schema 1 gets its cells, in memory; it is written back at the next write
	return d, nil
}

// countOf is the number of objects a block shows: the objects its selection resolves to (see resolveBlock, a top
// included: it is ranked, so it is refused on a cluster with no object of its type).
func (h *handlers) countOf(ctx context.Context, b dashboard.Block) (int, bool, error) {
	names, known, err := h.resolveBlock(ctx, b)
	return len(names), known, err
}

// prepareBlock checks the block written, outside the transaction: the catalogue, the resolution and the window of its cluster,
// and returns it normalised. The other blocks of the document are neither read nor checked again.
func (h *handlers) prepareBlock(ctx context.Context, scope string, b dashboard.Block) (dashboard.Block, error) {
	nb, err := h.checkFor(ctx, scope).Block(b, nil)
	if err != nil {
		return b, &dashboardRefusal{err}
	}
	return nb, nil
}

// hiddenCluster refuses, on the global dashboard, a block that uses a cluster the caller does not see. It runs before any
// resolution, so that no name of such a cluster comes out of a message.
func (h *handlers) hiddenCluster(r *http.Request, scope string, b dashboard.Block) error {
	for _, cl := range b.Clusters {
		if scope == "" && !h.visible(r, cl) {
			return &dashboardRefusal{errors.New("the cluster " + cl + " is not accessible")}
		}
	}
	return nil
}

// checkFor is the validation of a block of the dashboard of a scope: the resolution of its objects and the retention of its cluster.
func (h *handlers) checkFor(ctx context.Context, scope string) dashboard.Check {
	return dashboard.Check{Scope: scope, AgentsOn: func(cl string) (bool, bool) {
		if c, ok := h.reg.Get(cl); ok {
			if c.coll == nil { // a cluster that did not start: no agent to ask
				return false, false
			}
			a := c.coll.Agents()
			return a.BrokersOn, a.HostsOn
		}
		return true, true // a cluster that is gone: the visibility says no, not the agent
	}, Count: func(b dashboard.Block) (int, bool, error) { return h.countOf(ctx, b) }, MaxWindow: func(cl string) time.Duration {
		if c, ok := h.reg.Get(cl); ok {
			return c.Cfg.Retention.Aggregates
		}
		return 15 * 24 * time.Hour // a cluster that is gone: the visibility says no, not the window
	}}
}

// settle checks what belongs to the document only: the unicity of the ids, the number of blocks, the cells and the height.
func settle(blocks []dashboard.Block) ([]dashboard.Block, error) {
	if err := dashboard.CheckCells(blocks); err != nil {
		return nil, &dashboardRefusal{err}
	}
	return blocks, nil
}

// dashboardRefusal is a document that the catalogue refuses: its message is for the caller, a person or a model.
type dashboardRefusal struct{ err error }

func (e *dashboardRefusal) Error() string { return e.err.Error() }
func (e *dashboardRefusal) Unwrap() error { return e.err }

func (h *handlers) dashboardFail(w http.ResponseWriter, r *http.Request, err error) {
	var refused *dashboardRefusal
	switch {
	case errors.As(err, &refused):
		h.s.Fail(w, r, api.BadRequest(refused.Error()))
	case errors.Is(err, store.ErrNothingToUndo):
		h.s.Fail(w, r, api.Error(http.StatusConflict, "nothing_to_undo", "nothing to undo"))
	default:
		h.s.Fail(w, r, err)
	}
}

func (h *handlers) dashboardSend(w http.ResponseWriter, r *http.Request, scope string, v store.DashboardVersion, propose bool) {
	var visible func(string) bool
	if scope == "" {
		visible = func(cl string) bool { return h.visible(r, cl) }
	}
	out, err := dashboardViewOf(v, visible)
	if err != nil {
		h.dashboardFail(w, r, err)
		return
	}
	if propose && scope != "" && len(out.Blocks) == 0 {
		out.Proposal = h.proposalFor(r.Context(), scope)
	}
	api.WriteJSON(w, http.StatusOK, out)
}

func (h *handlers) dashboardGet(w http.ResponseWriter, r *http.Request) {
	scope, ok := h.dashScope(w, r)
	if !ok {
		return
	}
	v, err := h.s.Store().CurrentDashboard(r.Context(), h.s.User(r).Name, scope)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		h.dashboardFail(w, r, err)
		return
	}
	h.dashboardSend(w, r, scope, v, true)
}

// errUnchanged stops a write whose result is the document already stored.
var errUnchanged = errors.New("the dashboard does not change")

// editFn is a change of the blocks of a document.
type editFn func(blocks []dashboard.Block) ([]dashboard.Block, error)

// direct is a change that has nothing to prepare.
func direct(f editFn) func(string) (editFn, error) {
	return func(string) (editFn, error) { return f, nil }
}

// dashboardEdit runs one change of the document under the write rules: a platform access reads only. prep checks and
// normalises the block written, before the transaction; the change inserts it and the document is checked for what
// belongs to it (ids, count, height). It is saved with the batch and the source of the request.
func (h *handlers) dashboardEdit(w http.ResponseWriter, r *http.Request, prep func(scope string) (editFn, error)) {
	scope, ok := h.dashScope(w, r)
	if !ok {
		return
	}
	u := h.s.User(r)
	if u.Platform != "" { // the guard lets a platform access write the routes of a reader
		h.s.Fail(w, r, api.Error(http.StatusForbidden, "forbidden", "a platform access cannot change a dashboard"))
		return
	}
	change, err := prep(scope)
	if err != nil {
		h.dashboardFail(w, r, err)
		return
	}
	batch, source := api.BatchOf(r)
	v, err := h.s.Store().UpdateDashboard(r.Context(), store.DashboardWrite{User: u.Name, Scope: scope, Actor: u.Name, Source: source, Batch: batch}, func(cur []byte) ([]byte, error) {
		d, err := decodeDashboard(cur)
		if err != nil {
			return nil, err
		}
		blocks, err := change(d.Blocks)
		if err != nil {
			return nil, err
		}
		if blocks, err = settle(blocks); err != nil {
			return nil, err
		}
		doc, err := json.Marshal(dashboard.Doc{Schema: dashboard.SchemaCurrent, Blocks: blocks})
		if err != nil {
			return nil, err
		}
		if before, err := json.Marshal(dashboard.Doc{Schema: dashboard.SchemaCurrent, Blocks: d.Blocks}); err == nil && len(cur) > 0 && bytes.Equal(before, doc) {
			return nil, errUnchanged // nothing changes: no version, so an undo does not find an empty step
		}
		return doc, nil
	})
	if errors.Is(err, errUnchanged) {
		v, err = h.s.Store().CurrentDashboard(r.Context(), u.Name, scope)
	}
	if err != nil {
		h.dashboardFail(w, r, err)
		return
	}
	h.dashboardSend(w, r, scope, v, false)
}

func indexOfBlock(blocks []dashboard.Block, id string) int {
	for i, b := range blocks {
		if b.ID == id {
			return i
		}
	}
	return -1
}

func unknownBlock(id string) error {
	return api.NotFound("no block " + id + " in this dashboard")
}

// gestureErr turns the refusal of a gesture into an answer: an unknown block is a 404, the others are refusals (400).
func gestureErr(err error, id string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, dashboard.ErrUnknownBlock):
		return unknownBlock(id)
	case errors.Is(err, dashboard.ErrOutOfGrid), errors.Is(err, dashboard.ErrTooTall), errors.Is(err, dashboard.ErrTooManyBlocks),
		errors.Is(err, dashboard.ErrNoRoom), errors.Is(err, dashboard.ErrDuplicateBlock):
		return &dashboardRefusal{err}
	}
	return err
}

// cellOf reads the optional cell of a request: both col and row, or none.
func cellOf(col, row *int) (*dashboard.Pos, error) {
	if col == nil && row == nil {
		return nil, nil
	}
	if col == nil || row == nil {
		return nil, api.BadRequest("col and row go together: give both or none")
	}
	return &dashboard.Pos{Col: *col, Row: *row}, nil
}

func (h *handlers) dashboardPut(w http.ResponseWriter, r *http.Request) {
	var body struct {
		dashboard.Block
		Col *int `json:"col"` // the cell asked, facultative (the stored block carries ints)
		Row *int `json:"row"`
	}
	if err := api.DecodeJSON(r, &body); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	b := body.Block
	id := r.PathValue("bid")
	if b.ID != "" && b.ID != id {
		h.s.Fail(w, r, api.BadRequest("the id of the block ("+b.ID+") is not the one of the path ("+id+")"))
		return
	}
	b.ID = id
	pos, err := cellOf(body.Col, body.Row)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	sized := b.W != 0 || b.H != 0
	h.dashboardEdit(w, r, func(scope string) (editFn, error) {
		if err := h.hiddenCluster(r, scope, b); err != nil {
			return nil, err
		}
		nb, err := h.prepareBlock(r.Context(), scope, b)
		if err != nil {
			return nil, err
		}
		return func(blocks []dashboard.Block) ([]dashboard.Block, error) {
			i := indexOfBlock(blocks, id)
			if i < 0 {
				out, err := dashboard.Insert(blocks, nb, pos)
				return out, gestureErr(err, id)
			}
			if scope == "" && blocks[i].Form == "cluster_state" && nb.Form == "cluster_state" {
				// the caller wrote what the view showed: the clusters it does not see stay in the stored block
				for _, cl := range blocks[i].Clusters {
					if !h.visible(r, cl) && !slices.Contains(nb.Clusters, cl) {
						nb.Clusters = append(nb.Clusters, cl)
					}
				}
			}
			if !sized { // no size asked: the block keeps its own
				nb.W, nb.H = 0, 0
			}
			out, err := dashboard.Replace(blocks, nb, pos)
			return out, gestureErr(err, id)
		}, nil
	})
}

func (h *handlers) dashboardDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("bid")
	h.dashboardEdit(w, r, direct(func(blocks []dashboard.Block) ([]dashboard.Block, error) {
		out, err := dashboard.Remove(blocks, id)
		return out, gestureErr(err, id)
	}))
}

// dashboardMove takes {col, row}, the cell of the block; both are required.
func (h *handlers) dashboardMove(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Col *int `json:"col"`
		Row *int `json:"row"`
	}
	if err := api.DecodeJSON(r, &body); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	pos, err := cellOf(body.Col, body.Row)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if pos == nil {
		h.s.Fail(w, r, api.BadRequest("col and row are the new cell of the block"))
		return
	}
	id := r.PathValue("bid")
	h.dashboardEdit(w, r, direct(func(blocks []dashboard.Block) ([]dashboard.Block, error) {
		if indexOfBlock(blocks, id) < 0 {
			return nil, unknownBlock(id)
		}
		out, err := dashboard.MoveTo(blocks, id, pos.Col, pos.Row)
		return out, gestureErr(err, id)
	}))
}

// dashboardResize gives the block the size asked, brought back inside the bounds of its form and of the grid.
func (h *handlers) dashboardResize(w http.ResponseWriter, r *http.Request) {
	var body struct {
		W, H int
	}
	if err := api.DecodeJSON(r, &body); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	id := r.PathValue("bid")
	h.dashboardEdit(w, r, direct(func(blocks []dashboard.Block) ([]dashboard.Block, error) {
		out, err := dashboard.ResizeTo(blocks, id, body.W, body.H)
		return out, gestureErr(err, id)
	}))
}

func (h *handlers) dashboardUndo(w http.ResponseWriter, r *http.Request) {
	scope, ok := h.dashScope(w, r)
	if !ok {
		return
	}
	u := h.s.User(r)
	if u.Platform != "" {
		h.s.Fail(w, r, api.Error(http.StatusForbidden, "forbidden", "a platform access cannot change a dashboard"))
		return
	}
	batch, source := api.BatchOf(r)
	v, err := h.s.Store().UndoDashboard(r.Context(), store.DashboardWrite{User: u.Name, Scope: scope, Actor: u.Name, Source: source, Batch: batch})
	if err != nil {
		h.dashboardFail(w, r, err)
		return
	}
	h.dashboardSend(w, r, scope, v, false)
}
