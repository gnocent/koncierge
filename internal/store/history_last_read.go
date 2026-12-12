package store

import "context"

// LastReadCapture returns the last capture that read the cluster (status ok or partial: not a failed attempt), nil when
// there is none: the cluster was never joined, as far as the history knows.
func (h *History) LastReadCapture(ctx context.Context) (*Capture, error) {
	c, _, err := h.lastCapture(ctx, 1<<62, " AND status != '"+CaptureFailed+"'")
	return c, err
}
