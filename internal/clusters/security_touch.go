package clusters

import (
	"context"
	"time"

	"koncierge/internal/collector"
)

// touchPeriod is the fixed period of the "touch ≈" of a principal.
const touchPeriod = 24 * time.Hour

// touchTable is what the collection says of the activity of the objects over
// [to − 24 h, to]: the topics written to, the groups that read, and the date
// of the last measure used (epoch ms; 0 when there is none). It reads the
// captures, never the cluster.
type touchTable struct {
	Written, Active map[string]bool
	Last            int64
}

func (c *Cluster) touchTable(ctx context.Context, to time.Time) (touchTable, error) {
	t := touchTable{Written: map[string]bool{}, Active: map[string]bool{}}
	toMs := to.UnixMilli()
	for _, kind := range []string{collector.KindTopicEnd, collector.KindGroupCommit} {
		totals, err := c.activityTotals(ctx, kind, toMs-touchPeriod.Milliseconds(), toMs, "", "")
		if err != nil {
			return touchTable{}, err
		}
		for name, o := range totals {
			t.Last = max(t.Last, o.To)
			switch {
			case o.Messages <= 0:
			case kind == collector.KindTopicEnd:
				t.Written[name] = true
			default:
				t.Active[name] = true
			}
		}
	}
	return t, nil
}
