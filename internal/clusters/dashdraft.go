package clusters

import (
	"errors"
	"net/http"

	"koncierge/internal/api"
	"koncierge/internal/dashboard"
	"koncierge/internal/store"
)

// draftCell is the cell of a block on the board as it would be.
type draftCell struct {
	ID  string `json:"id"`
	Col int    `json:"col"`
	Row int    `json:"row"`
	W   int    `json:"w"`
	H   int    `json:"h"`
}

type draftError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// draftAnswer is the answer of the block being composed: what the PUT would do, nothing written. Block, Cells,
// Shortened and Data are absent when the validation refuses the block; Cells and Shortened when the place cannot be made
// (Refuse says why: blocks or rows).
type draftAnswer struct {
	Verdicts  []dashboard.Verdict `json:"verdicts"`
	Count     int                 `json:"count"`
	Refuse    string              `json:"refuse,omitempty"`
	Block     *dashboard.Block    `json:"block,omitempty"`
	Cells     []draftCell         `json:"cells,omitempty"`
	Shortened []string            `json:"shortened,omitempty"`
	Data      *blockData          `json:"data,omitempty"`
	Error     *draftError         `json:"error,omitempty"`
}

// dashboardDraft takes the block of a PUT (without the id of the path) and answers what the PUT would do on the
// current board: the verdict of every form, the count of objects, the place of the blocks, the data of the preview.
func (h *handlers) dashboardDraft(w http.ResponseWriter, r *http.Request) {
	scope, ok := h.dashScope(w, r)
	if !ok {
		return
	}
	if h.s.User(r).Platform != "" { // as the PUT: a platform access reads only
		h.s.Fail(w, r, api.Error(http.StatusForbidden, "forbidden", "a platform access cannot change a dashboard"))
		return
	}
	var body struct {
		dashboard.Block
		Col *int `json:"col"`
		Row *int `json:"row"`
	}
	if err := api.DecodeJSON(r, &body); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	b := body.Block
	if b.ID == "" {
		b.ID = "draft"
	}
	pos, err := cellOf(body.Col, body.Row)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// The visibility comes first: no name of a cluster the caller does not see comes out of a resolution.
	if err := h.hiddenCluster(r, scope, b); err != nil {
		h.dashboardFail(w, r, err)
		return
	}
	ctx := r.Context()
	out := draftAnswer{Verdicts: dashboard.Verdicts(h.checkFor(ctx, scope), b)}
	// The count is told even when the block is refused: it is what the selection finds, whatever the form.
	raw := b
	if len(raw.Clusters) == 0 && scope != "" {
		raw.Clusters = []string{scope}
	}
	// Only what the PUT could accept: every cluster of the block visible and within the scope of the board.
	inScope := true
	for _, cl := range raw.Clusters {
		if !h.visible(r, cl) || (scope != "" && cl != scope) {
			inScope = false
		}
	}
	if inScope {
		out.Count, _, _ = h.countOf(ctx, raw)
	}
	nb, err := h.prepareBlock(ctx, scope, b)
	if err != nil && dashboard.CodeOf(err).Code == dashboard.CodeMeasure && b.Measure != "" && bareForm(out.Verdicts, b.Form) {
		// The form draws no measure: the preview and the place are those of the block without it, as it will be kept.
		b.Measure = ""
		raw.Measure = ""
		nb, err = h.prepareBlock(ctx, scope, b)
	}
	if err != nil {
		ref := dashboard.CodeOf(err)
		out.Error = &draftError{Code: ref.Code, Message: err.Error()}
		api.WriteJSON(w, http.StatusOK, out)
		return
	}
	out.Count, _, _ = h.countOf(ctx, nb)
	if d, err := h.dataOf(r, scope, nb); err == nil {
		out.Data = &d
	}
	v, err := h.s.Store().CurrentDashboard(ctx, h.s.User(r).Name, scope)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		h.dashboardFail(w, r, err)
		return
	}
	doc, err := decodeDashboard(v.Doc)
	if err != nil {
		h.dashboardFail(w, r, err)
		return
	}
	placed, err := placeDraft(doc.Blocks, nb, pos, b.W != 0 || b.H != 0)
	switch {
	case err == nil:
	case errors.Is(err, dashboard.ErrTooManyBlocks):
		out.Refuse, out.Block = "blocks", &nb
		api.WriteJSON(w, http.StatusOK, out)
		return
	case errors.Is(err, dashboard.ErrTooTall), errors.Is(err, dashboard.ErrNoRoom):
		out.Refuse, out.Block = "rows", &nb
		api.WriteJSON(w, http.StatusOK, out)
		return
	default:
		h.dashboardFail(w, r, gestureErr(err, nb.ID))
		return
	}
	if err := dashboard.CheckCells(placed); err != nil {
		out.Refuse, out.Block = "rows", &nb
		api.WriteJSON(w, http.StatusOK, out)
		return
	}
	before := map[string]int{}
	for _, o := range doc.Blocks {
		before[o.ID] = o.H
	}
	for _, p := range placed {
		out.Cells = append(out.Cells, draftCell{p.ID, p.Col, p.Row, p.W, p.H})
		if p.ID == nb.ID {
			p := p
			out.Block = &p
		} else if h0, ok := before[p.ID]; ok && p.H < h0 {
			out.Shortened = append(out.Shortened, p.ID)
		}
	}
	api.WriteJSON(w, http.StatusOK, out)
}

func bareForm(vs []dashboard.Verdict, form string) bool {
	for _, v := range vs {
		if v.Form == form {
			return v.Bare
		}
	}
	return false
}

// placeDraft is the change of the PUT on a copy of the board: Insert for an id the board does not know, else Replace
// (which keeps the size of the block when none was asked).
func placeDraft(blocks []dashboard.Block, nb dashboard.Block, pos *dashboard.Pos, sized bool) ([]dashboard.Block, error) {
	if indexOfBlock(blocks, nb.ID) < 0 {
		return dashboard.Insert(blocks, nb, pos)
	}
	if !sized {
		nb.W, nb.H = 0, 0
	}
	return dashboard.Replace(blocks, nb, pos)
}
