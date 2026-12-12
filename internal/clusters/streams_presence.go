package clusters

import (
	"context"

	"koncierge/internal/store"
	"koncierge/internal/streams"
)

// streamsPresenceOf is the presence of the instances of an application over the 7 days that end at now, from the intervals of
// its group in the history. nil with a code of reason (no_history, history_unreadable, too_many_changes; the screen has a text for each) when the history cannot say: not kept, unreadable, or too many intervals to be trusted.
func (c *Cluster) streamsPresenceOf(ctx context.Context, app string, now int64) (*streams.PresenceSeries, string) {
	if c.hist == nil {
		return nil, "no_history"
	}
	spans, truncated, err := c.hist.GroupMembersOver(ctx, app, now-streams.PresenceWindow, now)
	if err != nil {
		return nil, "history_unreadable"
	}
	if truncated {
		return nil, "too_many_changes"
	}
	first, err := c.hist.FirstCapture(ctx)
	if err != nil {
		return nil, "history_unreadable"
	}
	return streamsPresenceFrom(spans, first, now), ""
}

// streamsPresenceFrom turns the intervals of a group into its presence. An interval whose protocol type is empty is unknown
// (the group was listed but not described): it is no presence, and no rebalance is told across it. first is the date of the
// oldest capture kept, 0 when there is none.
func streamsPresenceFrom(spans []store.GroupSpan, first, now int64) *streams.PresenceSeries {
	ivs := make([]streams.GroupInterval, 0, len(spans))
	for _, s := range spans {
		iv := streams.GroupInterval{From: s.From, To: s.To}
		if s.ProtocolType != "" {
			iv.Members = streamsMembersOf(s.Members)
		} else {
			iv.Unknown = true
		}
		ivs = append(ivs, iv)
	}
	p := streams.PresenceOf(ivs, now, first)
	return &p
}
