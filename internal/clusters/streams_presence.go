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
	p := streamsPresenceFrom(spans, first, now)
	p.CountedAt = c.countedRebalancesOf(ctx, app, p.From, now)
	return p, ""
}

// countedRebalancesOf are the dates of the rebalances that the journal of a group counts in [from, to], oldest first; nil when
// the journal has none for the group, cannot be read or was cut (a count that may be short is not told).
func (c *Cluster) countedRebalancesOf(ctx context.Context, group string, from, to int64) []int64 {
	evs, next, err := c.hist.SearchEvents(ctx, from, to, store.EventFilter{Types: []string{store.EvGroupRebalanced}, Subject: group}, presenceEventsMax, nil)
	if err != nil || next != nil {
		return nil
	}
	return countedDates(evs)
}

// countedDates are the dates of the events that count as a rebalance, oldest first, from a list newest first; nil for an empty list
// (the journal says nothing), an empty slice when it has events and none counts.
func countedDates(evs []store.Event) []int64 {
	if len(evs) == 0 {
		return nil
	}
	at := []int64{}
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Counted() {
			at = append(at, evs[i].TsHi)
		}
	}
	return at
}

// presenceEventsMax bounds the rebalance events read for a week of one group.
const presenceEventsMax = 5000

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
