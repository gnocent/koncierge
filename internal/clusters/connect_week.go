package clusters

import (
	"cmp"
	"context"
	"slices"

	"koncierge/internal/connect"
	connecthistory "koncierge/internal/connect/history"
	"koncierge/internal/store"
)

// weekSpan is the window of the small frise of a line of the list.
const weekSpan = int64(7 * 24 * 3600 * 1000)

// weekSegment is a segment of the frise of a connector, without its worker and its tasks: State is FAILED as soon as the
// connector or one of its tasks is.
type weekSegment struct {
	From  int64  `json:"from"`
	To    int64  `json:"to"`
	Kind  string `json:"kind"`
	State string `json:"state,omitempty"`
}

// weekOf gives the last 7 days of the connectors named, of one Connect cluster, as their history builds them, with one
// reading of the journal for all of them. Nil when it was not wholly read.
func (c *Cluster) weekOf(ctx context.Context, cc *connectCluster, names []string) map[string][]weekSegment {
	// The states first, then the end of the window, then its events: a reading written meanwhile is in the events, never in
	// a state that they do not explain.
	rows, read, _, err := c.hist.ConnectStates(ctx, cc.cfg.Name)
	if err != nil {
		return nil
	}
	to := c.clk.Now().UnixMilli()
	from := to - weekSpan
	types := append(slices.Clone(connectorEventTypes), store.EvConnectGap)
	evs, _, err := c.hist.SearchEvents(ctx, from, to, store.EventFilter{Types: types, Subject: cc.cfg.Name}, historyEventsMax+1, nil)
	if err != nil || len(evs) > historyEventsMax {
		return nil
	}
	journalFrom, _, err := c.hist.OldestEvent(ctx, store.EventFilter{Types: connectorEventTypes, Subject: cc.cfg.Name})
	if err != nil {
		return nil
	}
	by := map[string][]store.Event{} // by subject, newest first as read
	var gaps []connectGapOut
	for _, e := range evs {
		if e.Type == store.EvConnectGap {
			gaps = append(gaps, connectGapOf(e))
		} else {
			by[e.Subject] = append(by[e.Subject], e)
		}
	}
	if gap, ok := c.liveGap(cc, read, to); ok {
		gaps = append(gaps, gap)
	}
	slices.SortFunc(gaps, func(a, b connectGapOut) int { return cmp.Compare(a.From, b.From) })
	out := make(map[string][]weekSegment, len(names))
	for _, name := range names {
		i := slices.IndexFunc(rows, func(r store.ConnectState) bool { return r.Name == name })
		var row store.ConnectState
		if i >= 0 {
			row = rows[i]
		}
		subject := cc.cfg.Name + "/" + name
		in := segInput{From: from, To: to, JournalFrom: journalFrom, CompleteFrom: read.SinceMs, Gaps: gaps}
		own := by[subject]
		for k := len(own) - 1; k >= 0; k-- {
			in.Events = append(in.Events, segEventOf(own[k]))
		}
		slices.SortStableFunc(in.Events, func(a, b segEvent) int { return cmp.Compare(a.ReadHi, b.ReadHi) })
		// With no event in the window the state has not moved since before it: the last reading gives it, and the journal
		// is not asked for each connector.
		p, err := connecthistory.Decode(row)
		if len(own) == 0 && i >= 0 && err == nil && row.FirstMs <= from {
			in.Initial = &p.After
		} else {
			var before []store.Event
			if len(own) > 0 {
				before, _, err = c.hist.SearchEvents(ctx, 0, from-1, store.EventFilter{Types: connectorEventTypes, Subject: subject}, 1, nil)
				if err != nil {
					continue
				}
			}
			seedSegments(&in, row, i >= 0, before)
		}
		out[name] = weekSegments(buildSegments(in))
	}
	return out
}

// weekSegments keeps of the segments what the small frise draws, the neighbours that then look alike made one.
func weekSegments(segs []connectSegment) []weekSegment {
	out := []weekSegment{}
	for _, s := range segs {
		w := weekSegment{From: s.From, To: s.To, Kind: s.Kind, State: s.State}
		if (connecthistory.After{State: s.State, Tasks: s.Tasks}).Failed() {
			w.State = connect.Failed
		} else if s.State == connect.Running {
			// Running while a task waits or restarts is not running.
			for _, k := range s.Tasks {
				if k.State == connect.Unassigned || k.State == restarting && w.State == connect.Running {
					w.State = k.State
				}
			}
		}
		if n := len(out) - 1; n >= 0 && out[n].Kind == w.Kind && out[n].State == w.State {
			out[n].To = w.To
			continue
		}
		out = append(out, w)
	}
	return out
}
