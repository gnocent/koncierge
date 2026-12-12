package alerts

import (
	"context"

	"koncierge/internal/store"
)

// buildDigest is buildDigestErr for the tests that do not look at the error.
func (e *Engine) buildDigest(ctx context.Context, channel, cluster string, lines []store.Outgoing, now int64) Notification {
	n, _ := e.buildDigestErr(ctx, channel, cluster, lines, now)
	return n
}
