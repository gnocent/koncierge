package clusters

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"koncierge/internal/api"
)

// schemaRefreshEvery is the least time between two "try again" of a cluster: the pass reads the registry, which a hand that
// presses the button over and over must not hammer.
const schemaRefreshEvery = 10 * time.Second

// schemaRefreshMax bounds a pass that a "try again" makes.
const schemaRefreshMax = 2 * time.Minute

func registerSchemaRefresh(s *api.Server, h *handlers) {
	// A reading, not a change: nothing is written to the registry, so a reader may ask.
	s.Handle("POST /api/v1/clusters/{id}/schemas/refresh", api.Reader, h.schemaRefresh)
}

// schemaRefreshOut says when the pass that was asked for is done, and how the collection stands after it.
type schemaRefreshOut struct {
	DoneAt int64 `json:"done_at"`
	collected
}

// schemaRefresh makes a pass over the registry now, and has the reader of its topic look again. One per ten seconds and per cluster: a
// second call within them answers 429 with how long to wait.
func (h *handlers) schemaRefresh(w http.ResponseWriter, r *http.Request) {
	c, ok := h.schemaCluster(w, r)
	if !ok {
		return
	}
	now := c.clk.Now()
	c.schemaSt.mu.Lock()
	last := time.UnixMilli(c.schemaSt.refreshedMs)
	wait := schemaRefreshEvery - now.Sub(last)
	if c.schemaSt.refreshedMs == 0 || wait <= 0 {
		c.schemaSt.refreshedMs, wait = now.UnixMilli(), 0
	}
	c.schemaSt.mu.Unlock()
	if wait > 0 {
		secs := int(wait.Seconds()) + 1
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		api.WriteJSON(w, http.StatusTooManyRequests, struct {
			Error        string `json:"error"`
			Code         string `json:"code"`
			RetryAfterMs int64  `json:"retry_after_ms"`
		}{"the registry was just read again", "throttled", wait.Milliseconds()})
		return
	}
	c.schemaHist.mu.Lock()
	rd := c.schemaHist.reader
	c.schemaHist.mu.Unlock()
	if rd != nil {
		rd.Wake()
	}
	// The pass is not the client's: one that leaves in the middle must not have the registry marked as down, nor leave the
	// reading half done. It runs on its own, bounded, and the answer waits for it.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), schemaRefreshMax)
	defer cancel()
	if err := c.probeRegistry(ctx); err != nil {
		c.failSchemaPass(ctx, err)
	} else {
		c.schemaPass(ctx)
	}
	snap := c.schemaSnapshot()
	api.WriteJSON(w, http.StatusOK, schemaRefreshOut{DoneAt: c.clk.Now().UnixMilli(), collected: snap.collected(snap.ListedMs)})
}
