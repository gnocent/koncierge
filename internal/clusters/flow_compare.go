package clusters

import (
	"context"
	"net/http"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/diag"
	"koncierge/internal/model"
)

// The comparison of the flow (vs=<ms>): what the flow of a date has changed against the flow of an older one, both read from the
// history alone, so that it needs no branch for the present. The newer side is the date asked (at) or, live, the last slice of 5
// minutes that is finished, or, when the collection has been silent since before that slice, the last reading that was collected (and
// the answer says so); the older is vs. The flow served is the newer one, and compare says what differs. Nothing that is live
// only is in the answer (the usual values and what is set against them, the last writes, the producers counted), and the rates are
// those of the slice of 5 minutes of each side.

// maxFlowChanges bounds the changes of each list of a comparison.
var maxFlowChanges = 200 // a variable so that a test lowers it

// flowCompare is a comparison under way: the older date, the view of it (none when the history has nothing there), and why.
type flowCompare struct {
	vs          int64
	old         *view
	none        string
	historyFrom int64
	lastRead    int64
}

// collectSilentAfter is how long the collection may be silent for the last reading to stand for the present: past it, the newer side
// would be the past, and the comparison is refused (collect_silent).
const collectSilentAfter = time.Hour

// flowCompareOut is the compare field of the answer: the dates of the two sides, then either why there is no comparison or its changes.
type flowCompareOut struct {
	Vs   int64  `json:"vs"`
	At   int64  `json:"at"`
	None string `json:"none,omitempty"`
	// HistoryFrom is, with no_history, the date of the first reading that is kept.
	HistoryFrom int64 `json:"history_from,omitempty"`
	// LastRead is the date of the last reading that was collected. It is set when the newer side is that reading and not a finished
	// slice (the collection stopped before the last slice ended), and with collect_silent (no comparison: the collection has been
	// silent for more than an hour, the flow served is the live one).
	LastRead int64 `json:"last_read,omitempty"`
	*diag.FlowDiff
}

// pastView is the view of the history at a date, nil when it holds nothing there.
func (c *Cluster) pastView(ctx context.Context, at int64) (*view, error) {
	topo, cap, err := c.hist.StateAt(ctx, at)
	if err != nil || topo == nil {
		return nil, err
	}
	return &view{At: at, Topology: topo, Capture: cap}, nil
}

// flowCompareViews reads vs. Without it the view stays as resolved and the comparison is nil. With it the view becomes the newer side,
// read from the history, and the older one is read too; a vs that is not before the newer side is refused, and a newer side that the
// history does not hold answers like any date it does not hold.
func (h *handlers) flowCompareViews(w http.ResponseWriter, r *http.Request, c *Cluster, v *view) (*flowCompare, *view, bool) {
	if r.URL.Query().Get("vs") == "" {
		return nil, v, true
	}
	t, err := h.s.TimeParam(r, "vs")
	if err != nil {
		h.s.Fail(w, r, err)
		return nil, nil, false
	}
	vs := t.UnixMilli()
	recent, lastRead := v.At, int64(0)
	if v.Live {
		// The newer side is the last slice of 5 minutes that is finished; when the collection stopped before its end, it is the last
		// reading that was really collected, and the answer says its date. Silent for more than an hour, there is nothing recent to
		// compare: not a flow where everything would be gone.
		now := c.clk.Now().UnixMilli()
		slice := int64(5 * time.Minute / time.Millisecond)
		recent = now / slice * slice
		last, err := c.pastView(r.Context(), now)
		if err != nil {
			h.s.Fail(w, r, err)
			return nil, nil, false
		}
		if last == nil {
			h.s.Fail(w, r, api.Error(http.StatusNotFound, "no_data", "no reading of this cluster at that date"))
			return nil, nil, false
		}
		if last.Capture != nil && last.Capture.TS < recent {
			recent, lastRead = last.Capture.TS, last.Capture.TS
		}
		if last.Capture != nil && now-last.Capture.TS > collectSilentAfter.Milliseconds() {
			return &flowCompare{vs: vs, none: "collect_silent", lastRead: last.Capture.TS}, v, true
		}
	}
	if vs >= recent {
		h.s.Fail(w, r, api.BadRequest("vs must be before the date compared with it"))
		return nil, nil, false
	}
	if v.Live {
		past, err := c.pastView(r.Context(), recent)
		if err != nil {
			h.s.Fail(w, r, err)
			return nil, nil, false
		}
		if past == nil {
			h.s.Fail(w, r, api.Error(http.StatusNotFound, "no_data", "no reading of this cluster at that date"))
			return nil, nil, false
		}
		v = past
	}
	cmp := &flowCompare{vs: vs, lastRead: lastRead}
	old, err := c.pastView(r.Context(), vs)
	if err != nil {
		h.s.Fail(w, r, err)
		return nil, nil, false
	}
	cmp.old = old
	if old == nil {
		cmp.none = "no_history"
		if first, err := c.hist.FirstCapture(r.Context()); err == nil {
			cmp.historyFrom = first
		}
	}
	return cmp, v, true
}

// out gives the compare field for the newer flow f (built from in), the older one being built the way it was (same zoom, same search).
// The filter is not part of the comparison: both sides are compared whole, then the filter applies to what is shown (a group that is no
// longer in trouble is not gone).
func (cmp *flowCompare) out(ctx context.Context, c *Cluster, v *view, in diag.Input, f diag.Flow, q diag.FlowQuery) (*flowCompareOut, error) {
	out := &flowCompareOut{Vs: cmp.vs, At: v.At, None: cmp.none, HistoryFrom: cmp.historyFrom, LastRead: cmp.lastRead}
	if cmp.old == nil {
		return out, nil
	}
	inOld, err := c.input(ctx, cmp.old)
	if err != nil {
		return nil, err
	}
	// A date the history has a state for and no aggregate: nothing was read there, and every node would look new.
	if len(inOld.Lags) == 0 && len(inOld.Rates) == 0 {
		out.None = "no_history"
		if first, err := c.hist.FirstCapture(ctx); err == nil {
			out.HistoryFrom = first
		}
		return out, nil
	}
	fam := model.NewFamilies(c.Cfg.Families)
	q.Series, q.PartRate, q.LagOf, q.ReadOf = false, nil, nil, nil
	// A topic that changed of leader is neither gone from the broker asked nor new to it.
	moved := q.View == diag.ViewPhysical && q.Broker != ""
	if moved {
		q.BrokerTopics = diag.LedBy(q.Broker, inOld.Topology, in.Topology)
	}
	whole := q
	whole.Trouble = false
	oldFlow, nowFlow := diag.BuildFlow(inOld, fam, whole), f
	if q.Trouble || moved {
		nowFlow = diag.BuildFlow(in, fam, whole)
	}
	d := diag.CompareFlows(oldFlow, nowFlow)
	if q.Trouble {
		d.Within(diag.BuildFlow(inOld, fam, q), f)
	}
	d.Cap(maxFlowChanges)
	out.FlowDiff = &d
	return out, nil
}
