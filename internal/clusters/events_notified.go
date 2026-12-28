package clusters

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

	"koncierge/internal/store"
)

// channelOut is a channel a notification went to, as the journal tells it: the kind (webhook or
// mail) and, for a team's own channel, the team.
type channelOut struct {
	Kind string `json:"kind"`
	Team string `json:"team,omitempty"`
}

// notifiedOut says that a rule of alerts.events notified for an event, and where.
type notifiedOut struct {
	Rule     string       `json:"rule"`
	Channels []channelOut `json:"channels"`
	// Events is, on a line that sums up events, how many of them the rule notified for.
	Events int `json:"events,omitempty"`
}

// eventGroupOut is a line of the summed-up journal, with the rules that notified for its events.
type eventGroupOut struct {
	store.EventGroup
	Level    string        `json:"level"`
	Expected int           `json:"expected,omitempty"`
	Notified []notifiedOut `json:"notified,omitempty"`
}

// eventOut is an event of the journal as the API gives it: Notified is left out for an event that
// notified nothing, so the journal of a cluster without rules reads as before.
type eventOut struct {
	store.Event
	Notified []notifiedOut `json:"notified,omitempty"`
}

func channelsOf(names []string) []channelOut {
	out := make([]channelOut, 0, len(names))
	for _, c := range names {
		out = append(out, channelOf(c))
	}
	return out
}

// channelOf reads a channel of the send queue: "webhook", "mail", "team:<team>:webhook" or
// "team:<team>:mail". The team may hold a colon: the kind is what follows the last one.
func channelOf(name string) channelOut {
	rest, ok := strings.CutPrefix(name, "team:")
	if !ok {
		return channelOut{Kind: name}
	}
	i := strings.LastIndex(rest, ":")
	if i < 0 {
		return channelOut{Kind: rest}
	}
	return channelOut{Kind: rest[i+1:], Team: rest[:i]}
}

// withNotified adds to a page of events what notified for them, with one read for the whole page.
func withNotified(ctx context.Context, st *store.Store, cluster string, items []store.Event) ([]eventOut, error) {
	out := make([]eventOut, len(items))
	for i, ev := range items {
		out[i].Event = ev
	}
	if st == nil || len(items) == 0 {
		return out, nil
	}
	from, to := items[0].TsHi, items[0].TsHi
	for _, ev := range items {
		from, to = min(from, ev.TsHi), max(to, ev.TsHi)
	}
	notified, err := st.NotifiedBetween(ctx, cluster, from, to)
	if err != nil || len(notified) == 0 {
		return out, err
	}
	for i, ev := range items {
		for _, n := range notified[store.EventKey{TS: ev.TsHi, ID: ev.ID}] {
			out[i].Notified = append(out[i].Notified, notifiedOut{Rule: n.Rule, Channels: channelsOf(n.Channels)})
		}
	}
	return out, nil
}

// groupsWithNotified marks the lines of the summed-up journal whose events notified: a line is the
// events of one type at one capture, or of one second for those that carry their own date, and
// each rule that notified for some of them is told with how many. One read for the whole page.
func groupsWithNotified(ctx context.Context, st *store.Store, cluster string, groups []store.EventGroup, from, to int64) ([]eventGroupOut, error) {
	out := make([]eventGroupOut, len(groups))
	for i, g := range groups {
		out[i].EventGroup = g
	}
	if st == nil || len(groups) == 0 {
		return out, nil
	}
	rows, err := st.NotifiedEvents(ctx, cluster, from, to+999)
	if err != nil || len(rows) == 0 {
		return out, err
	}
	for i, g := range groups {
		own := g.TsLo == g.TsHi && g.TsLo != 0
		lo, hi := g.TsHi, g.TsHi
		if own {
			lo = g.TsHi - g.TsHi%1000
			hi = lo + 999
		}
		at := map[string]int{}
		for _, n := range rows {
			if n.Type != g.Type || n.Own != own || n.TS < lo || n.TS > hi {
				continue
			}
			j, ok := at[n.Rule]
			if !ok {
				j = len(out[i].Notified)
				at[n.Rule] = j
				out[i].Notified = append(out[i].Notified, notifiedOut{Rule: n.Rule, Channels: channelsOf(n.Channels)})
			}
			out[i].Notified[j].Events++
		}
	}
	return out, nil
}

// withoutAuditID takes the entry of the audit trail (audit_id) out of the details of the events that carry one
// (offsets_rewound, offsets_removed, acl_added, acl_removed, connector.*): who did it is for everyone with a role, the entry is for an
// operator. The events are copied, the ones that are served stay as they are.
func withoutAuditID(items []store.Event) []store.Event {
	out := make([]store.Event, len(items))
	copy(out, items)
	for i, ev := range out {
		if !bytes.Contains(ev.Details, []byte(`"audit_id"`)) {
			continue
		}
		var d map[string]json.RawMessage
		if json.Unmarshal(ev.Details, &d) != nil {
			continue
		}
		delete(d, "audit_id")
		if b, err := json.Marshal(d); err == nil {
			out[i].Details = b
		}
	}
	return out
}
