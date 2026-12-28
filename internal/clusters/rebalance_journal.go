package clusters

import (
	"context"
	"maps"

	"koncierge/internal/diag"
)

// journalKey is a span of the journal read for the rebalances, [from, to) in ms, from rounded to the minute so that the reads of a
// minute are one.
type journalKey struct{ from, to int64 }

// journalRebalances is what the journal counts as rebalances over a span, by group; whole says the span was read whole (not cut, and
// kept that far back).
type journalRebalances struct {
	dates map[string][]int64
	whole bool
}

// journalOf reads the rebalances that the journal counts in [from, to), for the whole cluster in one read of events.
func (c *Cluster) journalOf(ctx context.Context, from, to int64) (journalRebalances, error) {
	from -= from % 60_000
	return c.rebalanceJournal.get(ctx, journalKey{from, to}, c.memoKept(), func(ctx context.Context) (journalRebalances, error) {
		first, err := c.hist.FirstCapture(ctx)
		if err != nil {
			return journalRebalances{}, err
		}
		dates, cut, err := c.hist.RebalanceDates(ctx, from, to)
		if err != nil {
			return journalRebalances{}, err
		}
		return journalRebalances{dates: dates, whole: !cut && first > 0 && first <= from}, nil
	})
}

// completeRebalancing gives the hour of the groups what the memory of the collection lacks, from the journal: after a start of
// Koncierge or a loss of the stream (the part of the hour before CoveredFrom), and for a date in the past (the whole hour, which
// no memory holds; only a group that the journal shows rebalancing is then known). A span the journal does not tell leaves the
// count a minimum (diag.RebalanceSummary.AtLeast). The map of the collection is not changed.
func (c *Cluster) completeRebalancing(ctx context.Context, in *diag.Input, live bool, at int64) {
	if at <= 0 {
		return
	}
	cut := at - diag.RebalanceWindow.Milliseconds()
	if !live {
		j, err := c.journalOf(ctx, cut, at+1)
		if err != nil {
			return
		}
		in.Rebalancing = make(map[string]diag.GroupRebalancing, len(j.dates))
		for g, d := range j.dates {
			in.Rebalancing[g] = diag.GroupRebalancing{Source: diag.RebalanceJournal, Journal: d, JournalRead: j.whole}
		}
		return
	}
	var upTo int64
	for _, r := range in.Rebalancing {
		if r.Source != diag.RebalanceEpoch && r.CoveredFrom > cut {
			upTo = max(upTo, r.CoveredFrom)
		}
	}
	if upTo == 0 {
		return
	}
	j, err := c.journalOf(ctx, cut, upTo)
	if err != nil {
		return
	}
	out := maps.Clone(in.Rebalancing)
	for g, r := range out {
		if r.Source == diag.RebalanceEpoch || r.CoveredFrom <= cut {
			continue
		}
		// A group whose coverage starts earlier than upTo reads only the dates before its own.
		r.Journal, r.JournalRead = j.dates[g], j.whole && r.CoveredFrom <= upTo
		out[g] = r
	}
	in.Rebalancing = out
}
