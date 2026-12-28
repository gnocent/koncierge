package clusters

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"sync"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// The bodies of the blocks of the home screen. The page asks for those that are in view, never all of them: this is
// where the line of the problems, the summary and the band of the health are served, and what it serves is the memo
// and the history, never a cluster.

const (
	// maxBlocks bounds the identifiers of one request.
	maxBlocks = 60
	// bandWindow and bandBuckets are the band of the health that a block draws: 24 hours in half-hours.
	bandWindow  = 24 * time.Hour
	bandBuckets = 48
	// bandKeep is how long a band is kept before the history is asked again.
	bandKeep = 60 * time.Second
)

// bandMemo keeps the band of a cluster for bandKeep.
type bandMemo struct {
	mu    sync.Mutex
	at    int64
	items []store.Bucket
}

// band gives the 24 hours of health of the cluster, from the history, read again after a minute at most.
func (c *Cluster) band(ctx context.Context) []store.Bucket {
	if c.hist == nil {
		return nil
	}
	now := c.clk.Now().UnixMilli()
	c.bands.mu.Lock()
	defer c.bands.mu.Unlock()
	if c.bands.at != 0 && now-c.bands.at < bandKeep.Milliseconds() && now >= c.bands.at {
		return c.bands.items
	}
	items, err := c.hist.Timeline(ctx, now-bandWindow.Milliseconds(), now, bandBuckets)
	if err != nil {
		return c.bands.items // the last one stands
	}
	c.bands.at, c.bands.items = now, items
	return items
}

// FleetBlock is the body of one block.
type FleetBlock struct {
	ID string `json:"id"`
	// Lines are the problems and the risks to come of an ok cluster, in the order of pointsOf: the first is the cause of the
	// level. The operations
	// (a reassignment) and the lags in resorption are not lines: they have their own list.
	Lines []FleetIssue `json:"lines"`
	// Operations are the reassignment under way and the throttles of the brokers.
	Operations []FleetOperation `json:"operations"`
	Summary    FleetSummary     `json:"summary"`
	// SummaryAt is, for a cluster that is not ok, the date of the reading that summary comes from (Unix ms).
	SummaryAt int64 `json:"summary_at,omitempty"`
	// Band is the health of the last 24 hours, in half-hours, from the history.
	Band []store.Bucket `json:"band"`
	// Rates are the flow over the span asked (msg/s); RatesState says why they are absent.
	Rates      *FleetRates `json:"rates,omitempty"`
	RatesState string      `json:"rates_state,omitempty"`
	// Topology is the racks, hosts and brokers of the last reading; absent before a first one.
	Topology *FleetTopology `json:"topology,omitempty"`
}

// withoutLinePaths takes the path of the data directory out of the lines, as withoutPaths does for the problems of
// /issues: a reader is told the room left, never the path. The memo is shared: the lines that change are copied.
func withoutLinePaths(lines []FleetIssue, operator bool) []FleetIssue {
	if operator || !slices.ContainsFunc(lines, func(l FleetIssue) bool { return l.Disk != nil }) {
		return lines
	}
	out := slices.Clone(lines)
	for i := range out {
		if out[i].Disk != nil {
			d := *out[i].Disk
			d.Path = ""
			out[i].Disk = &d
		}
	}
	return out
}

// blockOf is blockOver the 24 hours.
func (c *Cluster) blockOf(ctx context.Context, operator bool) FleetBlock {
	return c.blockOver(ctx, operator, "24h")
}

// blockOver is the body of a block, its rates over span; operator says whether the caller operates the cluster (the
// paths are for them).
func (c *Cluster) blockOver(ctx context.Context, operator bool, span string) FleetBlock {
	b := FleetBlock{ID: c.Cfg.ID, Lines: []FleetIssue{}, Operations: []FleetOperation{}, Band: c.band(ctx)}
	if b.Band == nil {
		b.Band = []store.Bucket{}
	}
	if m := c.fleetNow(); m != nil && c.err == nil {
		b.Summary = m.Summary.served()
		if m.State != StateOK {
			b.SummaryAt = m.SummaryAt
		}
		if m.Operations != nil {
			b.Operations = m.Operations
		}
		b.Lines = append(b.Lines, pointsOf(m.Issues)...)
		b.Lines = withoutLinePaths(b.Lines, operator)
		b.Rates, b.RatesState = c.ratesStated(span)
		b.Topology = c.topologyWith(ctx)
	}
	return b
}

// fleetBlocks serves the bodies of the blocks of the clusters asked, in the order asked. The role is checked on each
// identifier: one that is unknown, or on which the caller has no role, is left out of the answer without a word, so
// that the answer does not tell which clusters exist.
func (h *handlers) fleetBlocks(w http.ResponseWriter, r *http.Request) {
	ids := api.ListParam(r, "ids")
	if len(ids) == 0 {
		h.s.Fail(w, r, api.BadRequest("ids is the list of the clusters, separated by commas"))
		return
	}
	if len(ids) > maxBlocks {
		h.s.Fail(w, r, api.BadRequest("at most 60 blocks at once"))
		return
	}
	span := cmp.Or(r.URL.Query().Get("span"), "24h")
	if _, ok := levelSpans[span]; !ok {
		h.s.Fail(w, r, api.BadRequest("span must be 24h or 7d"))
		return
	}
	me := h.s.User(r)
	out := make([]FleetBlock, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		c, ok := h.reg.Get(id)
		if !ok || seen[id] || me.RoleOn(id) == auth.RoleNone {
			continue
		}
		seen[id] = true
		out = append(out, c.blockOver(r.Context(), me.RoleOn(id) == auth.RoleOperator, span))
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Blocks []FleetBlock `json:"blocks"`
	}{out})
}
